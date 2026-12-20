package main

// The organizer's say over reminders (schedule.go): on the event
// page for one event, and on the group page for every event without
// its own. Both are one sentence: "Ask those who have not answered
// again [3 days before] and [the day before], and remind those coming
// [3 hours before]."
//
//	/reminders/{key}   one event's ("group" puts back the group's)
//	/g/{gid}/reminders the group's

import (
	"errors"
	"net/http"
	"slices"
	"time"
)

// stepChoice is one option in a reminder's list.
type stepChoice struct {
	Step, Name string
}

var (
	nudgeChoices = []stepChoice{{"", "never"},
		{"P7D", "a week before"}, {"P3D", "3 days before"},
		{"P2D", "2 days before"}, {"P1D", "the day before"},
		{"PT3H", "3 hours before"}}
	remindChoices = []stepChoice{{"", "never"},
		{"P1D", "the day before"}, {"PT6H", "6 hours before"},
		{"PT3H", "3 hours before"}, {"PT2H", "2 hours before"},
		{"PT1H", "an hour before"}}
)

// remindForm is the sentence, as the page draws it.
type remindForm struct {
	Action        string
	Asked         bool // everyone is asked, so there are nudges
	Own           bool // the event has its own; false: the group's
	Event         bool // on an event's page
	Nudge1        string
	Nudge2        string
	Remind        string
	Nudges, Ahead []stepChoice
	Note          note
	CSRF          string
}

// withStep adds a step set some other way (in the log) to the
// choices, so the form shows what is set.
func withStep(cs []stepChoice, step string) []stepChoice {
	for _, c := range cs {
		if c.Step == step {
			return cs
		}
	}
	return append(slices.Clone(cs), stepChoice{step, step + " before"})
}

func newRemindForm(r Reminders, asked bool) remindForm {
	f := remindForm{Asked: asked, Nudges: nudgeChoices,
		Ahead: remindChoices}
	if len(r.NeedsAction) > 0 {
		f.Nudge1 = r.NeedsAction[0]
	}
	if len(r.NeedsAction) > 1 {
		f.Nudge2 = r.NeedsAction[1]
	}
	if len(r.Accepted) > 0 {
		f.Remind = r.Accepted[0]
	}
	f.Nudges = withStep(withStep(f.Nudges, f.Nudge1), f.Nudge2)
	f.Ahead = withStep(f.Ahead, f.Remind)
	return f
}

func eventRemindForm(st State, ev Event, key string) remindForm {
	f := newRemindForm(st.remindersOf(ev), ev.JoinMode == JoinInvite)
	f.Action, f.Own, f.Event = "/reminders/"+key, ev.Reminders != nil,
		true
	return f
}

var errStep = errors.New("Pick a time from the list.")

// readReminders reads the sentence. Nudges come earliest first; the
// same one twice is one. keep is what stays where the form has no
// say (nudges, at a booking).
func readReminders(r R, keep Reminders, asked bool) (*Reminders,
	error) {
	known := func(cs []stepChoice, s string) bool {
		if s == "" {
			return true
		}
		for _, c := range cs {
			if c.Step == s {
				return true
			}
		}
		// What was set before stays settable.
		return slices.Contains(keep.NeedsAction, s) ||
			slices.Contains(keep.Accepted, s)
	}
	out := &Reminders{NeedsAction: keep.NeedsAction}
	if asked {
		out.NeedsAction = nil
		for _, s := range []string{r.FormValue("nudge1"),
			r.FormValue("nudge2")} {
			if !known(nudgeChoices, s) {
				return nil, errStep
			}
			if s != "" && !slices.Contains(out.NeedsAction, s) {
				out.NeedsAction = append(out.NeedsAction, s)
			}
		}
		slices.SortFunc(out.NeedsAction, func(a, b string) int {
			da, _ := parseDuration(a)
			db, _ := parseDuration(b)
			return int((db - da) / time.Minute)
		})
	}
	s := r.FormValue("remind")
	if !known(remindChoices, s) {
		return nil, errStep
	}
	if s != "" {
		out.Accepted = []string{s}
	}
	return out, nil
}

// reminders is the event's sentence posted.
func (a *App) reminders(w W, r R) {
	var keep Reminders
	a.change(w, r, "paaminning", func(ev *Event) error {
		if r.FormValue("group") != "" {
			ev.Reminders = nil
			return nil
		}
		a.s.Read(func(st State, _ []Entry) {
			keep = st.remindersOf(*ev)
		})
		got, err := readReminders(r, keep,
			ev.JoinMode == JoinInvite)
		if err != nil {
			return err
		}
		ev.Reminders = got
		return nil
	})
}

// groupReminders is the group's sentence posted.
func (a *App) groupReminders(w W, r R) {
	me, ok := a.me(r)
	if !ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	gid := r.PathValue("gid")
	var g Group
	found := false
	a.s.Read(func(st State, _ []Entry) {
		g, found = st.Groups[gid]
		found = found && st.organizes(gid, me.ID)
	})
	if !found {
		http.NotFound(w, r)
		return
	}
	keep := defaultReminders
	if g.Reminders != nil {
		keep = *g.Reminders
	}
	got, err := readReminders(r, keep, true)
	if err == nil {
		g.Organizers = slices.Clone(g.Organizers)
		g.Members = slices.Clone(g.Members)
		g.Reminders = got
		err = a.s.Append(me.ID, OpGroup, g)
	}
	fail(w, r, "/g/"+gid, err)
}

// groupRemindForm is the group's sentence, for an organizer.
func groupRemindForm(g Group) remindForm {
	r := defaultReminders
	if g.Reminders != nil {
		r = *g.Reminders
	}
	f := newRemindForm(r, true)
	f.Action, f.Own = "/g/"+g.ID+"/reminders", g.Reminders != nil
	return f
}
