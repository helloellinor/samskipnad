package main

// The scheduler: what Samskipnad says on its own, at set times, as
// Spond's automatic reminders do. For each sitting of each event:
//
//   - the question (jobAsk), when the event is published; for a
//     weekly one, a week and a day before each sitting (askAhead).
//     In Matrix the bot asks in the event's room; by SMS each number
//     gets it.
//   - nudges (jobNudge) to those who have not answered, at the steps
//     in the event's Reminders.NeedsAction (by default 3 days and the
//     day before), and only where everyone is asked. A guardian hears
//     about each child of theirs who has not answered.
//   - a reminder (jobRemind), with the time and place, to those who
//     said yes before it came due, at Reminders.Accepted (by default
//     3 hours before). Not to those on the waiting list.
//
// Nudges and reminders go to Matrix from the bot, in the person's
// own room with it (where their linking code came), unless they
// chose texts only; and by SMS to people who want texts, said JA and
// not STOPP, within the outbox's rate and day cap (sms.go). Replying
// to either is an answer, as replying to the question is.
//
// Nothing about the schedule is kept: it is worked out from the log
// each minute, and whenever the log changes. What was sent is kept
// where it went: in the SMS journal (each text names its job), and in
// Matrix (each message carries its job, and the mirror reads them
// back after a restart: memo). So no job is done twice, and one that
// came due while Samskipnad was down is done late, unless its
// sitting has begun, or a later step of the same kind is due too.
// A step that came before the event was published is no step.
//
// Steps that would come in the night (22–08, Oslo) come at 21:00
// the evening before instead.

import (
	"sort"
	"sync/atomic"
	"time"
)

// The jobs. Each is also the word for it in the SMS journal.
const (
	jobAsk    = "invite"
	jobNudge  = "nudge"
	jobRemind = "remind"
)

// nudgeGap: a nudge comes at least this long after the question, or
// not at all.
const nudgeGap = 12 * time.Hour

// The night, in Oslo hours, and where a step in it goes instead.
const (
	nightFrom = 22
	nightTo   = 8
	eveningAt = 21
)

// job is one thing due about one sitting. Step is how long before the
// start, as written in Reminders ("P3D"); "" for the question.
type job struct {
	Kind string
	Step string
	Occ  Occurrence
	Due  time.Time
}

// Key names the job: the same on every run, and after a restart.
func (j job) Key() string { return jobKey(j.Kind, j.Step, j.Occ.Key()) }

func jobKey(kind, step, occ string) string {
	return kind + " " + step + " " + occ
}

// daytime moves a time in the night to the evening before.
func daytime(t time.Time) time.Time {
	l := t.In(oslo)
	switch h := l.Hour(); {
	case h >= nightFrom:
		return time.Date(l.Year(), l.Month(), l.Day(), eveningAt,
			0, 0, 0, oslo)
	case h < nightTo:
		return time.Date(l.Year(), l.Month(), l.Day()-1, eveningAt,
			0, 0, 0, oslo)
	}
	return t
}

// jobsFor lists every job of one sitting, due or not.
func jobsFor(st State, o Occurrence) []job {
	ev := o.Event
	published := st.Published[ev.UID]
	asked := published
	if len(ev.RecurrenceRules) > 0 {
		if t := o.Start.Add(-askAhead); t.After(asked) {
			asked = t
		}
	}
	out := []job{{Kind: jobAsk, Occ: o, Due: asked}}
	add := func(kind string, steps []string, after time.Time) {
		for _, s := range steps {
			d, err := parseDuration(s)
			if err != nil || d <= 0 {
				continue
			}
			due := daytime(o.Start.Add(-d))
			if due.Before(after) || !due.Before(o.Start) {
				continue
			}
			out = append(out, job{kind, s, o, due})
		}
	}
	r := st.remindersOf(ev)
	if ev.JoinMode == JoinInvite {
		add(jobNudge, r.NeedsAction, asked.Add(nudgeGap))
	}
	add(jobRemind, r.Accepted, published)
	return out
}

// dueJobs lists what is due now: for each sitting not yet begun, the
// latest due job of each kind. Events in uid order, sittings in time
// order.
func dueJobs(st State, now time.Time) []job {
	uids := make([]string, 0, len(st.Events))
	for uid := range st.Events {
		uids = append(uids, uid)
	}
	sort.Strings(uids)
	var out []job
	for _, uid := range uids {
		ev := st.Events[uid]
		if ev.Status == "cancelled" {
			continue
		}
		for _, o := range ev.all() {
			if !o.Start.After(now) {
				continue
			}
			latest := map[string]job{}
			for _, j := range jobsFor(st, o) {
				l, ok := latest[j.Kind]
				if !j.Due.After(now) &&
					(!ok || j.Due.After(l.Due)) {
					latest[j.Kind] = j
				}
			}
			for _, k := range []string{jobAsk, jobNudge,
				jobRemind} {
				if j, ok := latest[k]; ok {
					out = append(out, j)
				}
			}
		}
	}
	return out
}

// forWhom says whom a job is for, and about whom: each person it
// fits (for the question and nudges, those who take part and have
// not answered; for a reminder, those who said yes before it came
// due and have a place), and each of their guardians.
func forWhom(st State, j job) map[string][]string {
	o := j.Occ
	ev := o.Event
	replies := st.Replies[o.Key()]
	var part []string
	switch j.Kind {
	case jobRemind:
		for _, l := range st.Roster(o) {
			r := replies[l.Person.ID]
			if l.Shown == "accepted" && !r.At.After(j.Due) {
				part = append(part, l.Person.ID)
			}
		}
	default:
		if ev.JoinMode == JoinInvite {
			part = st.Groups[ev.Group].Members
		} else {
			// Bookings and drop-ins: those who said yes before,
			// as only they are in the event's Matrix room.
			for id := range st.People {
				if (ev.JoinMode == JoinFree ||
					st.isMember(ev.Group, id)) &&
					saidYes(st, ev, []string{id}) {
					part = append(part, id)
				}
			}
		}
		var open []string
		for _, p := range part {
			r, ok := replies[p]
			if !ok || r.Status == "needs-action" {
				open = append(open, p)
			}
		}
		part = open
	}
	about := map[string][]string{}
	for _, p := range part {
		about[p] = append(about[p], p)
		for _, g := range st.People[p].Guardians {
			about[g] = append(about[g], p)
		}
	}
	for id := range about {
		sort.Strings(about[id])
	}
	return about
}

// devClock is the time, moved ahead with -dev (/dev/sms) to try
// nudges and reminders without waiting days for them. Without -dev
// nothing moves it. A nil one is the real time.
type devClock struct{ ahead atomic.Int64 }

func (c *devClock) Ahead() time.Duration {
	if c == nil {
		return 0
	}
	return time.Duration(c.ahead.Load())
}

func (c *devClock) Now() time.Time { return time.Now().Add(c.Ahead()) }

// Schedule does the jobs as they come due, through Matrix, SMS or
// both.
type Schedule struct {
	store *Store
	mx    *Mirror // nil: no Matrix
	sms   *SMS    // nil: no texts
	now   func() time.Time
	kick  chan struct{}
}

func newSchedule(s *Store, mx *Mirror, sms *SMS) *Schedule {
	return &Schedule{store: s, mx: mx, sms: sms, now: time.Now,
		kick: make(chan struct{}, 1)}
}

// onEntry is told of each new log entry. Never waits.
func (sc *Schedule) onEntry(Entry) {
	select {
	case sc.kick <- struct{}{}:
	default:
	}
}

// Run does what is due, each `every` and whenever the log or a
// number changes.
func (sc *Schedule) Run(every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	var numbers chan struct{} // nil: never
	if sc.sms != nil {
		numbers = sc.sms.kick
	}
	for {
		sc.Step()
		select {
		case <-sc.kick:
		case <-numbers:
		case <-t.C:
		}
	}
}

// Step does every job due now. A text that asks again holds the
// question too, so a number due both gets only the nudge.
func (sc *Schedule) Step() {
	now := sc.now()
	var due []job
	sc.store.Read(func(st State, _ []Entry) {
		due = dueJobs(st, now)
	})
	nudged := map[string]bool{}
	for _, j := range due {
		if j.Kind == jobNudge {
			nudged[j.Occ.Key()] = true
		}
	}
	for _, j := range due {
		if sc.mx != nil {
			sc.mx.Do(j)
		}
		if sc.sms != nil &&
			(j.Kind != jobAsk || !nudged[j.Occ.Key()]) {
			sc.sms.Do(j)
		}
	}
}
