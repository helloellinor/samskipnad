package main

// The scheduler (schedule.go) on a clock of its own. One team, one
// away match on Saturday 16 January 2027 at 11:00, published on
// Monday the 4th at 10:00. Ola answers for Emil and Aksel, Nora for
// Sofie. With the default reminders:
//
//	invite  Mon 4.1. 10:00   (published)
//	nudge   Wed 13.1. 11:00  (P3D)
//	nudge   Fri 15.1. 11:00  (P1D)
//	remind  Sat 16.1. 08:00  (PT3H)

import (
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// AskAll does what the scheduler would do now, by SMS alone, at the
// texts' own clock. For the older tests in sms_test.go.
func (x *SMS) AskAll() {
	sc := newSchedule(x.store, nil, x)
	sc.now = x.now
	sc.Step()
}

func at(month time.Month, day, hour, min int) time.Time {
	return time.Date(2027, month, day, hour, min, 0, 0, oslo)
}

var (
	published = at(1, 4, 10, 0)
	matchAt   = at(1, 16, 11, 0)
)

type world struct {
	t   *testing.T
	s   *Store
	x   *SMS
	f   *fakeGateway
	mx  *twoWay
	now time.Time
	n   int
}

func (w *world) clock() time.Time { return w.now }

// newWorld makes the team and the match, at the time it is
// published.
func newWorld(t *testing.T) *world {
	w := &world{t: t, now: published.Add(-time.Hour)}
	w.s = NewStore()
	w.s.now = w.clock
	person := func(id, name string, gs ...string) {
		w.must("kari", OpPerson, Person{ID: id, Name: name,
			Guardians: gs})
	}
	person("kari", "Kari")
	w.must("kari", OpGroup, Group{ID: "g12", Name: "Boys and girls 12",
		Organizers: []string{"kari"},
		Members:    []string{"emil", "aksel", "sofie"}})
	person("ola", "Ola")
	person("nora", "Nora")
	person("emil", "Emil", "ola")
	person("aksel", "Aksel", "ola")
	person("sofie", "Sofie", "nora")
	w.now = published
	w.must("kari", OpEvent, match(JoinInvite))
	return w
}

func match(mode string) Event {
	return Event{UID: "match", Group: "g12", Title: "Away match",
		Start: "2027-01-16T11:00:00", TimeZone: "Europe/Oslo",
		Duration: "PT1H30M", Location: "Example Arena",
		Address: "Arenaveien 1", Status: "confirmed",
		Privacy: "private", JoinMode: mode}
}

func (w *world) must(by, op string, v any) {
	w.t.Helper()
	if err := w.s.Append(by, op, v); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) answer(by, who, status string) {
	w.t.Helper()
	w.must(by, OpRSVP, RSVP{Event: "match", For: who, Status: status})
}

// texts turns on texts for Ola and Nora, as they would on /you.
func (w *world) texts(x *SMS) {
	w.x = x
	x.now = w.clock
	w.f = &fakeGateway{x: x}
	for _, p := range [][2]string{{"ola", olaPhone},
		{"nora", noraPhone}} {
		if err := x.SetNumber(p[0], p[0], p[1], chanSMS); err != nil {
			w.t.Fatal(err)
		}
		if got := w.in(p[1], "JA"); got != "start" {
			w.t.Fatalf("consent from %s: %s", p[1], got)
		}
	}
}

func (w *world) in(phone, text string) string {
	w.t.Helper()
	w.n++
	id := "w" + strings.Repeat("i", w.n)
	if _, err := w.x.Receive("test", InSMS{ID: id, From: phone,
		Text: text}); err != nil {
		w.t.Fatal(err)
	}
	w.x.mu.Lock()
	defer w.x.mu.Unlock()
	return w.x.recs[len(w.x.recs)-1].Status
}

// step runs the scheduler once at w.now, through whatever is on.
func (w *world) step() {
	var m *Mirror
	if w.mx != nil {
		m = w.mx.m
		m.now = w.clock
	}
	sc := newSchedule(w.s, m, w.x)
	sc.now = w.clock
	sc.Step()
	if m != nil {
		m.idle()
	}
}

// sent lists the texts of one kind to a phone, not cancelled.
func (w *world) sent(phone, why string) []*smsOut {
	w.x.mu.Lock()
	defer w.x.mu.Unlock()
	var out []*smsOut
	for _, o := range w.x.outs {
		if o.Phone == phone && o.Why == why &&
			o.Status != smsCancelled {
			out = append(out, o)
		}
	}
	return out
}

func (w *world) status(who string) string {
	var s string
	w.s.Read(func(st State, _ []Entry) {
		s = st.Replies["match"][who].Status
	})
	return s
}

func (w *world) occurrence() Occurrence {
	var o Occurrence
	w.s.Read(func(st State, _ []Entry) {
		o, _ = st.Events["match"].occurrence("")
	})
	return o
}

// ---------- when ----------

func TestScheduleSteps(t *testing.T) {
	w := newWorld(t)
	var got []string
	o := w.occurrence()
	w.s.Read(func(st State, _ []Entry) {
		for _, j := range jobsFor(st, o) {
			got = append(got, j.Kind+" "+j.Step+" "+
				j.Due.In(oslo).Format("2.1. 15:04"))
		}
	})
	want := []string{"invite  4.1. 10:00", "nudge P3D 13.1. 11:00",
		"nudge P1D 15.1. 11:00", "remind PT3H 16.1. 08:00"}
	if !slices.Equal(got, want) {
		t.Errorf("jobs:\n%q\nwant\n%q", got, want)
	}

	due := func(now time.Time) (out []string) {
		w.s.Read(func(st State, _ []Entry) {
			for _, j := range dueJobs(st, now) {
				out = append(out, j.Kind+" "+j.Step)
			}
		})
		return out
	}
	for now, want := range map[time.Time][]string{
		published.Add(-time.Minute): nil,
		published:                   {"invite "},
		at(1, 13, 10, 59):           {"invite "},
		at(1, 13, 11, 0):            {"invite ", "nudge P3D"},
		// Down from Tuesday to Friday noon: the latest only.
		at(1, 15, 12, 0):  {"invite ", "nudge P1D"},
		at(1, 16, 8, 0):   {"invite ", "nudge P1D", "remind PT3H"},
		at(1, 16, 10, 59): {"invite ", "nudge P1D", "remind PT3H"},
		// Begun: too late for anything.
		matchAt: nil,
	} {
		if got := due(now); !slices.Equal(got, want) {
			t.Errorf("due at %s: %q, want %q",
				now.Format("2.1. 15:04"), got, want)
		}
	}
}

// Steps in the night come at nine the evening before.
func TestNight(t *testing.T) {
	for in, want := range map[time.Time]time.Time{
		at(1, 16, 4, 0):   at(1, 15, 21, 0),
		at(1, 16, 0, 0):   at(1, 15, 21, 0),
		at(1, 15, 22, 30): at(1, 15, 21, 0),
		at(1, 16, 8, 0):   at(1, 16, 8, 0),
		at(1, 15, 21, 59): at(1, 15, 21, 59),
	} {
		if got := daytime(in); !got.Equal(want) {
			t.Errorf("daytime(%s) = %s", in, got)
		}
	}
}

// What is set on the event, or the group, is what happens. Nudges
// only where everyone is asked; nothing that would have come before
// the event was published.
func TestReminderSettings(t *testing.T) {
	w := newWorld(t)
	kinds := func() (out []string) {
		w.s.Read(func(st State, _ []Entry) {
			o, _ := st.Events["match"].occurrence("")
			for _, j := range jobsFor(st, o) {
				out = append(out, j.Kind+" "+j.Step)
			}
		})
		return out
	}
	ev := match(JoinInvite)
	ev.Reminders = &Reminders{}
	w.must("kari", OpEvent, ev)
	if got := kinds(); !slices.Equal(got, []string{"invite "}) {
		t.Errorf("all off: %q", got)
	}

	ev.Reminders = nil
	w.must("kari", OpEvent, ev)
	w.must("kari", OpGroup, Group{ID: "g12", Name: "Boys and girls 12",
		Organizers: []string{"kari"},
		Members:    []string{"emil", "aksel", "sofie"},
		Reminders: &Reminders{NeedsAction: []string{"P2D"},
			Accepted: []string{"P1D", "PT1H"}}})
	want := []string{"invite ", "nudge P2D", "remind P1D",
		"remind PT1H"}
	if got := kinds(); !slices.Equal(got, want) {
		t.Errorf("the group's: %q", got)
	}

	w.must("kari", OpEvent, match(JoinRestricted))
	want = []string{"invite ", "remind P1D", "remind PT1H"}
	if got := kinds(); !slices.Equal(got, want) {
		t.Errorf("a booking: %q", got)
	}

	// Put in on Thursday: the 3-day nudge never was; the next
	// one comes at least half a day after the question.
	w2 := newWorld(t)
	w2.s.Read(func(st State, _ []Entry) {
		st.Published["match"] = at(1, 14, 23, 30)
		o, _ := st.Events["match"].occurrence("")
		var got []string
		for _, j := range jobsFor(st, o) {
			got = append(got, j.Kind+" "+j.Step)
		}
		want := []string{"invite ", "remind PT3H"}
		if !slices.Equal(got, want) {
			t.Errorf("late: %q", got)
		}
	})

	for _, bad := range []*Reminders{
		{NeedsAction: []string{"P3D", "P3D"}},
		{Accepted: []string{"PT0H"}},
		{Accepted: []string{"P60D"}},
		{Accepted: []string{"soon"}},
		{NeedsAction: []string{"P1D", "P2D", "P3D", "P4D"}},
	} {
		ev := match(JoinInvite)
		ev.Reminders = bad
		if err := w.s.Append("kari", OpEvent, ev); err == nil {
			t.Errorf("%+v taken", *bad)
		}
	}
}

// ---------- by SMS ----------

// The question, two nudges and a reminder, each to the right
// guardian about the right children, each once.
func TestNudgesAndRemindersBySMS(t *testing.T) {
	w := newWorld(t)
	w.texts(newSMS(w.s))
	w.step()
	if q := w.sent(olaPhone, whyInvite); len(q) != 1 ||
		!strings.Contains(q[0].Text, "Aksel and Emil: coming?") ||
		!strings.Contains(q[0].Text, "Sat 16.1. 11:00") {
		t.Fatalf("Ola's question: %+v", q)
	}
	if got := w.in(olaPhone, "nei emil"); got != "answer declined" {
		t.Fatalf("Ola's answer: %s", got)
	}

	// Wednesday: Ola about Aksel alone, Nora about Sofie.
	w.now = at(1, 13, 11, 0)
	w.step()
	n := w.sent(olaPhone, whyNudge)
	if len(n) != 1 || n[0].Text != "No answer yet: Away match, "+
		"Sat 16.1. 11:00, Example Arena. Aksel: coming? Reply "+
		"JA, NEI or KANSKJE A1." {
		t.Fatalf("Ola's nudge: %+v", n)
	}
	if len(w.sent(noraPhone, whyNudge)) != 1 {
		t.Fatal("Nora got no nudge")
	}
	if got := w.in(noraPhone, "ja"); got != "answer accepted" {
		t.Fatalf("Nora's answer: %s", got)
	}

	// Friday: only Ola is still waited for. JA alone is for whom
	// the nudge was about: Aksel, not Emil.
	w.now = at(1, 15, 11, 0)
	w.step()
	if len(w.sent(olaPhone, whyNudge)) != 2 ||
		len(w.sent(noraPhone, whyNudge)) != 1 {
		t.Fatal("Friday's nudges went wrong")
	}
	w.in(olaPhone, "JA")
	if w.status("aksel") != "accepted" ||
		w.status("emil") != "declined" {
		t.Errorf("Aksel %s, Emil %s", w.status("aksel"),
			w.status("emil"))
	}

	// Saturday morning: the reminder, with time and place.
	w.now = at(1, 16, 8, 0)
	for range 3 {
		w.step()
	}
	r := w.sent(olaPhone, whyRemind)
	if len(r) != 1 || r[0].Text != "Reminder: Away match, "+
		"Sat 16.1. 11:00, Example Arena. Aksel is coming. Not "+
		"after all? Reply NEI A1." {
		t.Fatalf("Ola's reminder: %+v", r)
	}
	if r := w.sent(noraPhone, whyRemind); len(r) != 1 ||
		!strings.Contains(r[0].Text, "Sofie is coming") {
		t.Fatalf("Nora's reminder: %+v", r)
	}
	// Nothing twice, nothing after the start.
	before := len(w.x.outs)
	w.now = at(1, 16, 10, 0)
	w.step()
	w.now = at(1, 16, 11, 30)
	w.step()
	if len(w.x.outs) != before {
		t.Errorf("%d more texts", len(w.x.outs)-before)
	}
	// NEI to the reminder takes Aksel off.
	w.now = at(1, 16, 9, 0)
	if got := w.in(olaPhone, "nei"); got != "answer declined" ||
		w.status("aksel") != "declined" {
		t.Errorf("NEI to the reminder: %s, %s", got,
			w.status("aksel"))
	}
}

// A restart forgets nothing: the schedule comes from the log, and
// what went is in the SMS journal. What came due while the app was
// down goes late, the latest of each kind only, and not once the
// match has begun.
func TestRemindersSurviveRestart(t *testing.T) {
	w := newWorld(t)
	journal := t.TempDir() + "/groups.jsonl" + smsJournal
	x, err := openSMS(w.s, journal)
	if err != nil {
		t.Fatal(err)
	}
	w.texts(x)
	w.step()
	w.answer("ola", "emil", "accepted")

	restart := func() {
		t.Helper()
		var entries []Entry
		w.s.Read(func(_ State, l []Entry) {
			entries = slices.Clone(l)
		})
		s := NewStore()
		s.now = w.clock
		if err := s.Replay(entries); err != nil {
			t.Fatal(err)
		}
		w.s = s
		x, err := openSMS(s, journal)
		if err != nil {
			t.Fatal(err)
		}
		w.x = x
		x.now = w.clock
	}
	restart()
	w.step()
	if q := w.sent(olaPhone, whyInvite); len(q) != 1 {
		t.Fatalf("asked %d times after a restart", len(q))
	}

	// Down from Monday to Friday noon.
	w.now = at(1, 15, 12, 0)
	restart()
	w.step()
	n := w.sent(olaPhone, whyNudge)
	if len(n) != 1 || n[0].Step != "P1D" ||
		!strings.Contains(n[0].Text, "Aksel: coming?") {
		t.Fatalf("late nudges: %+v", n)
	}
	restart()
	w.step()
	if len(w.sent(olaPhone, whyNudge)) != 1 {
		t.Fatal("a nudge twice after a restart")
	}

	// Down over the reminder, up after the start: no reminder.
	w.now = at(1, 16, 11, 5)
	restart()
	w.step()
	if r := w.sent(olaPhone, whyRemind); len(r) != 0 {
		t.Errorf("a reminder after the start: %+v", r)
	}
	// Down over the reminder, up before the start: it goes late.
	w.now = at(1, 16, 10, 30)
	restart()
	w.step()
	if r := w.sent(olaPhone, whyRemind); len(r) != 1 ||
		!strings.Contains(r[0].Text, "Emil is coming") {
		t.Errorf("a late reminder: %+v", r)
	}
}

// STOPP stops nudges and reminders too, also one already queued;
// START brings back what is still due.
func TestRemindersAndStop(t *testing.T) {
	w := newWorld(t)
	w.texts(newSMS(w.s))
	w.step()
	w.now = at(1, 13, 11, 0)
	w.step()
	if len(w.sent(olaPhone, whyNudge)) != 1 {
		t.Fatal("no nudge to Ola")
	}
	if got := w.in(olaPhone, "STOPP"); got != "stop" {
		t.Fatalf("STOPP: %s", got)
	}
	if n := w.sent(olaPhone, whyNudge); len(n) != 0 {
		t.Errorf("a queued nudge after STOPP: %+v", n)
	}
	w.now = at(1, 15, 11, 0)
	w.step()
	if n := w.sent(olaPhone, whyNudge); len(n) != 0 {
		t.Errorf("a nudge after STOPP: %+v", n)
	}
	if len(w.sent(noraPhone, whyNudge)) != 2 {
		t.Error("Nora's nudges stopped too")
	}
	w.in(olaPhone, "START")
	w.step()
	if n := w.sent(olaPhone, whyNudge); len(n) != 1 ||
		n[0].Step != "P1D" {
		t.Errorf("after START: %+v", n)
	}
}

// Reminders count against the day's cap, and go before nudges and
// questions. What the cap holds back past the start never goes.
func TestRemindersAndTheCap(t *testing.T) {
	w := newWorld(t)
	w.texts(newSMS(w.s))
	w.x.DayCap = 2
	w.answer("ola", "emil", "accepted")
	w.answer("nora", "sofie", "accepted")
	// Up for the first time on Saturday morning.
	w.now = at(1, 16, 8, 30)
	w.step()
	if len(w.sent(olaPhone, whyNudge)) != 1 ||
		len(w.sent(olaPhone, whyInvite)) != 0 {
		t.Fatal("Ola should have the nudge alone, not the question")
	}
	out := w.f.step()
	var whys []string
	for _, o := range out {
		whys = append(whys, w.x.byID[o.ID].Why)
	}
	if !slices.Equal(whys, []string{whyRemind, whyRemind}) {
		t.Fatalf("handed out first: %q", whys)
	}
	if got := w.f.step(); len(got) != 0 {
		t.Fatalf("past the cap: %+v", got)
	}
	w.now = matchAt.Add(time.Minute)
	if got := w.f.step(); len(got) != 0 {
		t.Fatalf("after the start: %+v", got)
	}
	if n := w.sent(olaPhone, whyNudge); n[0].Status != smsExpired {
		t.Errorf("the nudge is %s", n[0].Status)
	}
}

// ---------- in Matrix ----------

// matrix copies the world to a fake homeserver, with Ola's and
// Nora's own accounts linked.
func (w *world) matrix() {
	hs := newFakeHS()
	srv := httptest.NewServer(hs)
	w.t.Cleanup(srv.Close)
	links, _ := newLinks("")
	links.people["ola"] = link{MXID: "@ola:elsewhere.org"}
	links.people["nora"] = link{MXID: "@nora:elsewhere.org"}
	x := &twoWay{t: w.t, s: w.s, hs: hs, links: links}
	x.m = x.mirror(srv.URL)
	x.m.now = w.clock
	w.s.Listen(x.m.Send)
	x.m.idle()
	w.mx = x
}

// dms lists what the bot said to someone in its room with them.
func (w *world) dms(person string) []fakeEvent {
	room := w.mx.links.Of(person).DM
	if room == "" {
		return nil
	}
	var out []fakeEvent
	for _, ev := range w.mx.hs.sent(room, "m.room.message") {
		if ev.Content[matrixNS+".job"] != nil {
			out = append(out, ev)
		}
	}
	return out
}

// Nudges and reminders come to Matrix in the bot's own room with
// each person. Replying there answers. A restart says nothing twice;
// someone who chose texts only hears nothing there.
func TestRemindersInMatrix(t *testing.T) {
	w := newWorld(t)
	w.matrix()
	w.step()
	if _, occ := w.mx.question(w.mx.hs.room("e_match")); occ != "match" {
		t.Fatalf("the question is about %q", occ)
	}
	if len(w.dms("ola")) != 0 {
		t.Fatal("a nudge before its time")
	}

	w.now = at(1, 13, 11, 0)
	w.step()
	d := w.dms("ola")
	want := "No answer yet for Aksel and Emil: Away match, " +
		"Saturday 16.1. at 11:00, Example Arena, Arenaveien 1. " +
		"Coming? Reply yes, no or maybe to this, or react 👍, 👎 " +
		"or 🤔. For a child, add their name after it."
	if len(d) != 1 || d[0].Content["body"] != want {
		t.Fatalf("Ola's nudge: %+v", d)
	}
	if len(w.dms("nora")) != 1 {
		t.Fatal("Nora got no nudge")
	}

	// Ola replies "yes" to it: for Aksel and Emil.
	dm := w.mx.links.Of("ola").DM
	w.mx.push("t1", w.mx.event(dm, "@ola:elsewhere.org",
		"m.room.message", replyTo(d[0].ID, "yes")))
	if w.status("emil") != "accepted" ||
		w.status("aksel") != "accepted" {
		t.Fatalf("Emil %s, Aksel %s", w.status("emil"),
			w.status("aksel"))
	}

	// A restart: a new mirror reads back what it said.
	w.mx.m = w.mx.mirror(w.mx.m.base)
	w.s.Listen(w.mx.m.Send)
	w.mx.m.idle()
	w.step()
	if len(w.dms("ola")) != 1 || len(w.dms("nora")) != 1 {
		t.Fatal("said twice after a restart")
	}

	// Nora wants texts only.
	w.mx.m.channel = func(p string) string {
		if p == "nora" {
			return chanSMS
		}
		return chanMatrix
	}
	w.now = at(1, 15, 11, 0)
	w.step()
	if len(w.dms("nora")) != 1 || len(w.dms("ola")) != 1 {
		t.Error("Friday's nudge went to Matrix")
	}

	w.now = at(1, 16, 8, 0)
	w.step()
	d = w.dms("ola")
	want = "Reminder: Away match, Saturday 16.1. at 11:00, " +
		"Example Arena, Arenaveien 1. Aksel and Emil are " +
		"coming. Not after all? Reply no to this."
	if len(d) != 2 || d[1].Content["body"] != want {
		t.Fatalf("Ola's reminder: %+v", d[len(d)-1].Content["body"])
	}
	// A 👎 to it, for both.
	w.mx.push("t2", w.mx.event(dm, "@ola:elsewhere.org",
		"m.reaction", react(d[1].ID, "👎")))
	if w.status("emil") != "declined" {
		t.Errorf("👎 to the reminder: Emil %s", w.status("emil"))
	}
}

// ---------- the organizer's say ----------

func TestReminderForms(t *testing.T) {
	st := newSite(t)
	kari := st.visitor("kari")
	tok := kari.token()
	of := func() (ev *Reminders, g *Reminders) {
		st.app.s.Read(func(s State, _ []Entry) {
			ev = s.Events["match"].Reminders
			g = s.Groups["g12"].Reminders
		})
		return ev, g
	}
	_, page := kari.get("/e/match")
	if !strings.Contains(page, `id="paaminning"`) ||
		!strings.Contains(page,
			`<option value="P3D" selected>3 days before`) ||
		strings.Contains(page, "Use the group's") {
		i := strings.Index(page, `id="paaminning"`)
		t.Fatalf("no reminders on the match's page:\n%s",
			page[max(i, 0):min(len(page), max(i, 0)+1500)])
	}
	post := func(v *visitor, path string, f url.Values) int {
		f.Set("csrf", v.token())
		res, _ := v.post(path, f, "HX-Request", "true")
		return res.StatusCode
	}
	post(kari, "/reminders/match", url.Values{"nudge1": {"P1D"},
		"nudge2": {"P7D"}, "remind": {"PT1H"}})
	ev, _ := of()
	if ev == nil || !slices.Equal(ev.NeedsAction,
		[]string{"P7D", "P1D"}) ||
		!slices.Equal(ev.Accepted, []string{"PT1H"}) {
		t.Fatalf("the match's own: %+v", ev)
	}
	if _, page := kari.get("/e/match"); !strings.Contains(page,
		"Use the group's") {
		t.Error("no way back to the group's reminders")
	}
	post(kari, "/reminders/match", url.Values{"nudge1": {"P9D"},
		"remind": {""}})
	if ev2, _ := of(); !slices.Equal(ev2.Accepted, ev.Accepted) {
		t.Error("a time not on the list was taken")
	}
	post(kari, "/reminders/match", url.Values{"group": {"1"}})
	if ev, _ := of(); ev != nil {
		t.Errorf("back to the group's: %+v", ev)
	}
	// The group's: nothing but one nudge, the day before.
	f := url.Values{"csrf": {tok}, "nudge1": {"P1D"},
		"nudge2": {"P1D"}, "remind": {""}}
	if res, _ := kari.post("/g/g12/reminders", f); res.StatusCode != 303 {
		t.Fatalf("the group's: %d", res.StatusCode)
	}
	if _, g := of(); g == nil ||
		!slices.Equal(g.NeedsAction, []string{"P1D"}) ||
		len(g.Accepted) != 0 {
		t.Fatalf("the group's: %+v", g)
	}
	// Only an organizer.
	ola := st.visitor("ola")
	if code := post(ola, "/reminders/match",
		url.Values{"remind": {""}}); code != 404 {
		t.Errorf("Ola changed the match: %d", code)
	}
	if code := post(ola, "/g/g12/reminders",
		url.Values{"remind": {""}}); code != 404 {
		t.Errorf("Ola changed the group: %d", code)
	}
}
