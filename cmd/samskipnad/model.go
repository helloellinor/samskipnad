package main

// The model is a log. Every change anyone makes is one Entry, appended
// and never edited. The current state (who is coming on Thursday) is
// what you get by replaying the log from the top.
//
// That is the protocol idea in one file: two servers that hold the same
// log hold the same groups. Matrix rooms are exactly such a log, so the
// log can later live in a room instead of in a file.
//
// Nothing here knows what kind of group it is. A football team, a yoga
// studio and a language society differ in how their events are joined
// (Event.JoinMode), how often they repeat (RecurrenceRules) and who
// answers for whom (Person.Guardians). Field names follow JSCalendar
// (RFC 8984) and FEP-8a8e wherever they have one.

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// Entry is one line in the log. By is the person who made the change.
type Entry struct {
	Seq  int             `json:"seq"`
	At   time.Time       `json:"at"`
	By   string          `json:"by"`
	Op   string          `json:"op"`
	Data json.RawMessage `json:"data"`
}

// The operations. Small on purpose: every one of them must be
// expressible in Matrix, ActivityPub and iCalendar, or be kept local.
const (
	OpPerson  = "person.put"
	OpGroup   = "group.put"
	OpEvent   = "event.put"
	OpRSVP    = "rsvp"
	OpRequest = "payment.request"
	OpSettle  = "payment.settle"
	OpJoin    = "group.join"
	OpAnswer  = "form.answer"
	OpMessage = "message.post"
)

// errSeen: this Matrix event is in the log already. Zendrite sends a
// transaction again until we say we have it, so seeing one twice is
// normal and changes nothing.
var errSeen = errors.New("already in the log")

// Join: Person becomes a member of Group by its invite link. Invite
// must match the group's; the joiner is the person or their guardian.
type Join struct {
	Group  string `json:"group"`
	Person string `json:"person"`
	Invite string `json:"invite"`
}

// Person exists once, across every group they are in. Guardians is
// Spond's member.guardians: who may answer for this person.
type Person struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Guardians []string `json:"guardians,omitempty"`
}

type Group struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Organizers  []string `json:"organizers"`
	Members     []string `json:"members"`
	// DefaultJoinMode is what a new event starts with; each event
	// still carries its own. Invite is the secret in the join link.
	DefaultJoinMode string `json:"defaultJoinMode,omitempty"`
	Invite          string `json:"invite,omitempty"`
	// Reminders are what an event without its own has.
	Reminders *Reminders `json:"reminders,omitempty"`
	// Board: the group's public events are on a board anyone may
	// open, signed in or not (board.go). Its organizers turn it on.
	// Private events stay off it either way.
	Board bool `json:"board,omitempty"`
}

// Reminders says when Samskipnad writes to people about an event
// again, after its question (schedule.go). Each list is keyed by
// whom it is for, in JSCalendar's participationStatus words: those
// who have not answered (needs-action; only where everyone is asked)
// and those who said yes (accepted). Each step is how long before
// the start, as an ISO 8601 duration ("P3D", "PT3H"), as
// JSCalendar's OffsetTrigger gives an alert's. An empty list is off.
//
// On an event, nil means the group's; on a group, nil means
// defaultReminders.
type Reminders struct {
	NeedsAction []string `json:"needs-action,omitempty"`
	Accepted    []string `json:"accepted,omitempty"`
}

// defaultReminders: a few days before and the day before to those
// who have not answered, as Spond does, and a few hours before to
// those coming.
var defaultReminders = Reminders{
	NeedsAction: []string{"P3D", "P1D"},
	Accepted:    []string{"PT3H"},
}

// Steps are at most remindAhead before the start, at most maxSteps
// in a list.
const (
	remindAhead = 28 * day
	maxSteps    = 3
)

func (r *Reminders) check() error {
	if r == nil {
		return nil
	}
	for _, steps := range [][]string{r.NeedsAction, r.Accepted} {
		if len(steps) > maxSteps {
			return fmt.Errorf("at most %d reminders of a kind",
				maxSteps)
		}
		seen := map[string]bool{}
		for _, s := range steps {
			d, err := parseDuration(s)
			if err != nil || d <= 0 || d > remindAhead ||
				seen[s] {
				return fmt.Errorf("a reminder %q before "+
					"the start makes no sense", s)
			}
			seen[s] = true
		}
	}
	return nil
}

// remindersOf: the event's own, or else its group's, or else the
// default.
func (st *State) remindersOf(ev Event) Reminders {
	if ev.Reminders != nil {
		return *ev.Reminders
	}
	if r := st.Groups[ev.Group].Reminders; r != nil {
		return *r
	}
	return defaultReminders
}

// How an event is joined. The values are FEP-8a8e's joinMode.
//
//	invite      every member is asked and expected to answer (a team)
//	restricted  members book a place if they want one (a studio)
//	free        anyone may come, members or not (a language café)
const (
	JoinInvite     = "invite"
	JoinRestricted = "restricted"
	JoinFree       = "free"
)

// RecurrenceRule is JSCalendar's, cut down to what a timetable needs:
// weekly, a set number of times.
type RecurrenceRule struct {
	Type      string `json:"@type"`
	Frequency string `json:"frequency"`
	Count     int    `json:"count"`
}

// Event is a JSCalendar Event plus the group it belongs to.
// Start is a LocalDateTime ("2026-12-22T17:30:00") read in TimeZone
// (IANA, "Europe/Oslo"); Duration is ISO 8601 ("PT1H30M").
// Status is confirmed or cancelled; Privacy is public or private.
//
// MaxAttendees is not in JSCalendar. FEP-8a8e and Spond both have a
// capacity; when it is full, further "accepted" replies wait in line.
//
// Where it happens: Location is the place as people say it ("the
// hall"), Address is for strangers and taxis, and Coordinates is a
// geo: URI (RFC 5870), which every map reads. JSCalendar keeps the
// three in one Location object; one place per event is enough here.
//
// Links are JSCalendar's links: the papers that go with the event,
// each a file the group's server keeps (rel "enclosure"). Questions
// are ours: a form everyone who comes fills in.
type Event struct {
	UID             string           `json:"uid"`
	Group           string           `json:"group"`
	Title           string           `json:"title"`
	Description     string           `json:"description,omitempty"`
	Start           string           `json:"start"`
	TimeZone        string           `json:"timeZone"`
	Duration        string           `json:"duration"`
	RecurrenceRules []RecurrenceRule `json:"recurrenceRules,omitempty"`
	Location        string           `json:"location,omitempty"`
	Address         string           `json:"address,omitempty"`
	Coordinates     string           `json:"coordinates,omitempty"`
	Status          string           `json:"status"`
	Privacy         string           `json:"privacy"`
	JoinMode        string           `json:"joinMode"`
	MaxAttendees    int              `json:"maxAttendees,omitempty"`
	Links           []Link           `json:"links,omitempty"`
	Questions       []Question       `json:"questions,omitempty"`
	Reminders       *Reminders       `json:"reminders,omitempty"`
}

// Link is JSCalendar's Link. Href is "/f/" and the file's sha256, so
// the same paper has the same name on every server that holds it, and
// a group that moves takes its files along without renaming them.
//
// The poster is a Link too (poster.go): rel "icon" and display
// "graphic", as RFC 8984 has it for an event's picture. Its Title is
// the poster said in words, for anyone who cannot see it (JSCalendar
// calls a link's title its plain-text description). Width and
// Height are not JSCalendar's: they let a page keep the poster's
// room before it loads.
type Link struct {
	Href        string `json:"href"`
	Title       string `json:"title"`
	ContentType string `json:"contentType,omitempty"`
	Size        int64  `json:"size,omitempty"`
	Rel         string `json:"rel"`
	Display     string `json:"display,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
}

// Question is one line of an event's form. Kind is "text" or "yesno".
// When is "before" (filled in ahead: consent, allergies) or "during"
// (filled in at the event: a check-in, a score, how it went), which
// opens an hour before the start.
type Question struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Kind string `json:"kind"`
	When string `json:"when"`
}

// Answer is one person's answer to one question, for one occurrence.
// Answers stay on the group's own server, as money does: they say
// things (an allergy, a phone number) that are nobody else's business.
// The Matrix mirror leaves them out.
type Answer struct {
	Event        string `json:"event"`
	RecurrenceID string `json:"recurrenceId,omitempty"`
	For          string `json:"for"`
	Question     string `json:"question"`
	Value        string `json:"value"`
}

// duringOpens is how long before the start "during" questions open.
const duringOpens = time.Hour

// Question finds one of the event's questions by its id.
func (ev Event) Question(id string) (Question, bool) {
	for _, q := range ev.Questions {
		if q.ID == id {
			return q, true
		}
	}
	return Question{}, false
}

// RSVP: Status is JSCalendar's participationStatus (needs-action,
// accepted, tentative, declined), which is also iCalendar's PARTSTAT.
// RecurrenceID picks one occurrence of a repeating event, in
// JSCalendar's form: the occurrence's own LocalDateTime.
//
// Matrix is the Matrix event the answer came from, when it was given
// in a Matrix client; see Message.
type RSVP struct {
	Event        string `json:"event"`
	RecurrenceID string `json:"recurrenceId,omitempty"`
	For          string `json:"for"`
	Status       string `json:"status"`
	Matrix       string `json:"matrix,omitempty"`
}

// Message is one thing said in an event's chat, or in the group's
// own chat when Event is empty. A chat belongs to the event, not to
// one week of it: a weekly class has one.
//
// Matrix is the id of the Matrix event it came from, when someone
// wrote it in a Matrix client. It is already in Matrix then, so the
// mirror does not send it back (no echo), and the same Matrix event
// cannot come into the log twice.
//
// SMS is the same for a text from a member's phone (sms.go): the
// gateway's id for it, so a text sent in twice is said once. The
// phone number stays out of the log.
type Message struct {
	Group  string `json:"group"`
	Event  string `json:"event,omitempty"`
	Body   string `json:"body"`
	Matrix string `json:"matrix,omitempty"`
	SMS    string `json:"sms,omitempty"`
}

// maxMessage is long for a chat and short for a letter.
const maxMessage = 4000

// Said is a message as the state holds it.
type Said struct {
	Message
	By  string
	At  time.Time
	Seq int
}

func chatKey(group, event string) string { return group + "/" + event }

// PaymentRequest has no counterpart in any of the three protocols.
// Money stays on the group's own server; only the request travels.
// Amount is in øre.
type PaymentRequest struct {
	ID       string   `json:"id"`
	Group    string   `json:"group"`
	Title    string   `json:"title"`
	Amount   int      `json:"amount"`
	Currency string   `json:"currency"`
	For      []string `json:"for"`
}

// Settle marks a request paid. Method: vipps, bank or cash.
type Settle struct {
	Request string `json:"request"`
	For     string `json:"for"`
	Method  string `json:"method"`
}

// Reply is an answer as the state holds it. By is who answered (the
// person or a guardian); Seq is log order, which decides the line.
//
// Matrix is the Matrix event the answer came from, if any: taking
// that event back (removing the reaction) takes back the answer, as
// long as it is still the newest one. At is when it was given, kept
// as Seq is: the first "accepted" of several.
type Reply struct {
	Status string
	By     string
	Seq    int
	Matrix string
	At     time.Time
}

// State is what the log folds into.
type State struct {
	People   map[string]Person
	Groups   map[string]Group
	Events   map[string]Event
	Replies  map[string]map[string]Reply // occurrence -> person
	Requests map[string]PaymentRequest
	Paid     map[string]map[string]Settle // request -> person
	// occurrence -> person -> question -> value
	Answers map[string]map[string]map[string]string
	Chat    map[string][]Said // chatKey -> oldest first
	// Matrix events already in the log: the event id, and for an
	// answer also who it was for (one "yes" can answer for two
	// children).
	FromMatrix map[string]bool
	// Texts already in the log, by the gateway's id (Message.SMS).
	FromSMS map[string]bool
	// When each event was first put in the log: its question goes
	// out then (schedule.go).
	Published map[string]time.Time
}

type Store struct {
	mu      sync.Mutex
	log     []Entry
	state   State
	persist func(Entry) error      // nil: memory only
	after   []func(Entry)          // told of each new entry
	now     func() time.Time       // nil: time.Now; a test's clock
	watch   map[chan struct{}]bool // open pages (live.go)
}

// Watch gives a bell that rings when the log has grown, and how to
// take it down. It rings once for many entries nobody has looked at.
func (s *Store) Watch() (<-chan struct{}, func()) {
	bell := make(chan struct{}, 1)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watch == nil {
		s.watch = map[chan struct{}]bool{}
	}
	s.watch[bell] = true
	return bell, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.watch, bell)
	}
}

// Seq is the number of the newest entry.
func (s *Store) Seq() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.log) == 0 {
		return 0
	}
	return s.log[len(s.log)-1].Seq
}

// Listen replays the log so far to fn, then tells it of each new
// entry. Used by the Matrix mirror and by SMS.
func (s *Store) Listen(fn func(Entry)) {
	s.mu.Lock()
	old := slices.Clone(s.log)
	s.after = append(s.after, fn)
	s.mu.Unlock()
	for _, e := range old {
		fn(e)
	}
}

func NewStore() *Store {
	return &Store{state: State{
		People:   map[string]Person{},
		Groups:   map[string]Group{},
		Events:   map[string]Event{},
		Replies:  map[string]map[string]Reply{},
		Requests: map[string]PaymentRequest{},
		Paid:     map[string]map[string]Settle{},
		Answers:  map[string]map[string]map[string]string{},
		Chat:     map[string][]Said{},

		FromMatrix: map[string]bool{},
		FromSMS:    map[string]bool{},
		Published:  map[string]time.Time{},
	}}
}

// Append checks an operation against the current state, and if it is
// allowed, writes it to the log and applies it.
func (s *Store) Append(by, op string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	now := time.Now
	if s.now != nil {
		now = s.now
	}
	s.mu.Lock()
	// One more than the last, not the count: a line taken out of the
	// log leaves a gap, and a number is never used twice (the Matrix
	// copy knows each message by it).
	seq := 1
	if n := len(s.log); n > 0 {
		seq = s.log[n-1].Seq + 1
	}
	e := Entry{
		Seq:  seq,
		At:   now().UTC(),
		By:   by,
		Op:   op,
		Data: data,
	}
	if err := s.state.check(e); err != nil {
		s.mu.Unlock()
		return err
	}
	if s.persist != nil {
		if err := s.persist(e); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	s.log = append(s.log, e)
	s.state.apply(e)
	after := s.after
	for bell := range s.watch {
		select {
		case bell <- struct{}{}:
		default: // rung already
		}
	}
	s.mu.Unlock()
	// Outside the lock: a listener may read the state.
	for _, fn := range after {
		fn(e)
	}
	return nil
}

// Replay loads entries written earlier. Each one is checked again: a
// log from somewhere else is not trusted just because it is a log.
func (s *Store) Replay(entries []Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range entries {
		if err := s.state.check(e); err != nil {
			return fmt.Errorf("entry %d: %w", e.Seq, err)
		}
		s.log = append(s.log, e)
		s.state.apply(e)
	}
	return nil
}

// Read gives fn the state and log under the lock.
func (s *Store) Read(fn func(State, []Entry)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(s.state, s.log)
}

// ---------- who is who ----------

func (st *State) organizes(group, id string) bool {
	return slices.Contains(st.Groups[group].Organizers, id)
}

func (st *State) organizesAny(id string) bool {
	for _, g := range st.Groups {
		if slices.Contains(g.Organizers, id) {
			return true
		}
	}
	return false
}

func (st *State) isMember(group, id string) bool {
	return slices.Contains(st.Groups[group].Members, id)
}

// Children lists the people id is guardian of.
func (st *State) Children(id string) []string {
	var out []string
	for _, p := range st.People {
		if slices.Contains(p.Guardians, id) {
			out = append(out, p.ID)
		}
	}
	sort.Strings(out)
	return out
}

// Related: organizer, member, or guardian of a member. Related people
// see the group's private events.
func (st *State) Related(group, id string) bool {
	if st.organizes(group, id) || st.isMember(group, id) {
		return true
	}
	return slices.ContainsFunc(st.Children(id), func(c string) bool {
		return st.isMember(group, c)
	})
}

// CanAnswerFor: yourself, a child you are guardian of, or anyone in a
// group you organize. Parents answering for children is the rule Spond
// users lean on most, and the one Matrix cannot express on its own;
// see README, "Open questions".
func (st *State) CanAnswerFor(group, by, who string) bool {
	return by == who || st.organizes(group, by) ||
		slices.Contains(st.People[who].Guardians, by)
}

// ---------- checking and applying ----------

func (st *State) check(e Entry) error {
	switch e.Op {
	case OpPerson:
		var p Person
		if err := json.Unmarshal(e.Data, &p); err != nil {
			return err
		}
		// Anyone may put themselves in (a guest at the café);
		// organizers may put in others; a parent may add a new
		// child, or change one they are already guardian of.
		old, exists := st.People[p.ID]
		ok := p.ID == e.By || st.organizesAny(e.By) ||
			(!exists && slices.Contains(p.Guardians, e.By)) ||
			(exists && slices.Contains(old.Guardians, e.By))
		if p.ID == "" || !ok {
			return fmt.Errorf("%s may not add %q", e.By, p.ID)
		}
	case OpJoin:
		var j Join
		if err := json.Unmarshal(e.Data, &j); err != nil {
			return err
		}
		g, ok := st.Groups[j.Group]
		switch {
		case !ok:
			return fmt.Errorf("no group %q", j.Group)
		case g.Invite == "" || j.Invite != g.Invite:
			return fmt.Errorf("that invite link is not valid")
		case st.People[j.Person].ID == "":
			return fmt.Errorf("no person %q", j.Person)
		case !st.CanAnswerFor(j.Group, e.By, j.Person):
			return fmt.Errorf("%s may not join for %s",
				e.By, j.Person)
		}
	case OpGroup:
		var g Group
		if err := json.Unmarshal(e.Data, &g); err != nil {
			return err
		}
		_, exists := st.Groups[g.ID]
		switch {
		case g.ID == "":
			return fmt.Errorf("a group needs an id")
		case exists && !st.organizes(g.ID, e.By):
			return fmt.Errorf("%s does not organize %s", e.By, g.ID)
		case !exists && !slices.Contains(g.Organizers, e.By):
			return fmt.Errorf("a new group's maker organizes it")
		}
		return g.Reminders.check()
	case OpEvent:
		var ev Event
		if err := json.Unmarshal(e.Data, &ev); err != nil {
			return err
		}
		return st.checkEvent(e.By, ev)
	case OpRSVP:
		var r RSVP
		if err := json.Unmarshal(e.Data, &r); err != nil {
			return err
		}
		return st.checkRSVP(e.By, r)
	case OpAnswer:
		var a Answer
		if err := json.Unmarshal(e.Data, &a); err != nil {
			return err
		}
		return st.checkAnswer(e, a)
	case OpMessage:
		var m Message
		if err := json.Unmarshal(e.Data, &m); err != nil {
			return err
		}
		return st.checkMessage(e.By, m)
	case OpRequest:
		var p PaymentRequest
		if err := json.Unmarshal(e.Data, &p); err != nil {
			return err
		}
		if !st.organizes(p.Group, e.By) {
			return fmt.Errorf("%s does not organize %s",
				e.By, p.Group)
		}
	case OpSettle:
		var s Settle
		if err := json.Unmarshal(e.Data, &s); err != nil {
			return err
		}
		if !st.organizes(st.Requests[s.Request].Group, e.By) {
			return fmt.Errorf("only an organizer marks payments")
		}
	default:
		return fmt.Errorf("unknown op %q", e.Op)
	}
	return nil
}

func (st *State) checkEvent(by string, ev Event) error {
	if _, ok := st.Groups[ev.Group]; !ok {
		return fmt.Errorf("no group %q", ev.Group)
	}
	if !st.organizes(ev.Group, by) {
		return fmt.Errorf("%s does not organize %s", by, ev.Group)
	}
	switch ev.JoinMode {
	case JoinInvite, JoinRestricted, JoinFree:
	default:
		return fmt.Errorf("unknown joinMode %q", ev.JoinMode)
	}
	for _, rr := range ev.RecurrenceRules {
		if rr.Frequency != "weekly" || rr.Count < 1 {
			return fmt.Errorf("only weekly with a count, for now")
		}
	}
	if c := ev.Coordinates; c != "" {
		if _, _, ok := parseGeo(c); !ok {
			return fmt.Errorf("%q is not a geo: URI", c)
		}
	}
	for _, l := range ev.Links {
		if !fileHref.MatchString(l.Href) {
			return fmt.Errorf("%q is not a kept file", l.Href)
		}
		if l.Rel == relPoster && strings.TrimSpace(l.Title) == "" {
			return errNoAlt
		}
	}
	seen := map[string]bool{}
	for _, q := range ev.Questions {
		switch {
		case q.ID == "" || seen[q.ID]:
			return fmt.Errorf("each question needs its own id")
		case strings.TrimSpace(q.Text) == "":
			return fmt.Errorf("a question needs words")
		case q.Kind != "text" && q.Kind != "yesno":
			return fmt.Errorf("unknown kind of question %q", q.Kind)
		case q.When != "before" && q.When != "during":
			return fmt.Errorf("a question is for before or during")
		}
		seen[q.ID] = true
	}
	if err := ev.Reminders.check(); err != nil {
		return err
	}
	start, end, err := ev.Times()
	if err == nil && !end.After(start) {
		err = fmt.Errorf("an event must end after it starts")
	}
	return err
}

func (st *State) checkAnswer(e Entry, a Answer) error {
	ev, ok := st.Events[a.Event]
	if !ok {
		return fmt.Errorf("no event %q", a.Event)
	}
	o, ok := ev.occurrence(a.RecurrenceID)
	if !ok {
		return fmt.Errorf("%s has no occurrence %q",
			ev.Title, a.RecurrenceID)
	}
	q, ok := ev.Question(a.Question)
	switch {
	case !ok:
		return fmt.Errorf("%s asks no question %q",
			ev.Title, a.Question)
	case st.People[a.For].ID == "":
		return fmt.Errorf("no person %q", a.For)
	case !st.CanAnswerFor(ev.Group, e.By, a.For):
		return fmt.Errorf("%s may not answer for %s", e.By, a.For)
	case ev.JoinMode != JoinFree && !st.isMember(ev.Group, a.For):
		return fmt.Errorf("%s is not a member of %s",
			a.For, ev.Group)
	case len(a.Value) > 2000:
		return fmt.Errorf("that answer is too long")
	case q.Kind == "yesno" && a.Value != "yes" && a.Value != "no" &&
		a.Value != "":
		return fmt.Errorf("answer yes or no")
	case q.When == "during" && e.At.Before(o.Start.Add(-duringOpens)):
		return fmt.Errorf("that question opens on the day")
	}
	return nil
}

// checkMessage: whoever belongs to the group may talk in its chats,
// and anyone may at an event that is open to all.
func (st *State) checkMessage(by string, m Message) error {
	if m.Matrix != "" && st.FromMatrix[m.Matrix] ||
		m.SMS != "" && st.FromSMS[m.SMS] {
		return errSeen
	}
	if _, ok := st.Groups[m.Group]; !ok {
		return fmt.Errorf("no group %q", m.Group)
	}
	open := false
	if m.Event != "" {
		ev, ok := st.Events[m.Event]
		if !ok || ev.Group != m.Group {
			return fmt.Errorf("no event %q in %s", m.Event, m.Group)
		}
		open = ev.JoinMode == JoinFree && ev.Privacy == "public"
	}
	switch {
	case strings.TrimSpace(m.Body) == "":
		return fmt.Errorf("say something")
	case len(m.Body) > maxMessage:
		return fmt.Errorf("that is too long for a chat")
	case st.People[by].ID == "":
		return fmt.Errorf("no person %q", by)
	case !open && !st.Related(m.Group, by):
		return fmt.Errorf("%s is not in %s", by, m.Group)
	}
	return nil
}

func (st *State) checkRSVP(by string, r RSVP) error {
	if r.Matrix != "" && st.FromMatrix[r.Matrix+"/"+r.For] {
		return errSeen
	}
	ev, ok := st.Events[r.Event]
	if !ok {
		return fmt.Errorf("no event %q", r.Event)
	}
	if !ev.HasOccurrence(r.RecurrenceID) {
		return fmt.Errorf("%s has no occurrence %q",
			ev.Title, r.RecurrenceID)
	}
	if _, ok := st.People[r.For]; !ok {
		return fmt.Errorf("no person %q", r.For)
	}
	switch {
	case r.Status == "accepted" || r.Status == "declined":
	case ev.JoinMode == JoinInvite &&
		(r.Status == "tentative" || r.Status == "needs-action"):
	default:
		return fmt.Errorf("%q does not fit a %s event",
			r.Status, ev.JoinMode)
	}
	if ev.JoinMode != JoinFree && !st.isMember(ev.Group, r.For) {
		return fmt.Errorf("%s is not a member of %s",
			r.For, ev.Group)
	}
	if !st.CanAnswerFor(ev.Group, by, r.For) {
		return fmt.Errorf("%s may not answer for %s", by, r.For)
	}
	return nil
}

func (st *State) apply(e Entry) {
	switch e.Op {
	case OpPerson:
		var p Person
		json.Unmarshal(e.Data, &p)
		st.People[p.ID] = p
	case OpGroup:
		var g Group
		json.Unmarshal(e.Data, &g)
		st.Groups[g.ID] = g
	case OpJoin:
		var j Join
		json.Unmarshal(e.Data, &j)
		g := st.Groups[j.Group]
		if !slices.Contains(g.Members, j.Person) {
			g.Members = append(slices.Clone(g.Members), j.Person)
			st.Groups[j.Group] = g
		}
	case OpEvent:
		var ev Event
		json.Unmarshal(e.Data, &ev)
		st.Events[ev.UID] = ev
		if _, ok := st.Published[ev.UID]; !ok {
			st.Published[ev.UID] = e.At
		}
	case OpRSVP:
		var r RSVP
		json.Unmarshal(e.Data, &r)
		k := occKey(r.Event, r.RecurrenceID)
		if st.Replies[k] == nil {
			st.Replies[k] = map[string]Reply{}
		}
		prev, had := st.Replies[k][r.For]
		seq, from, at := e.Seq, r.Matrix, e.At
		// Saying "accepted" twice keeps your place in line, and
		// the answer stays the first one's: taking back the
		// second takes back nothing.
		if had && prev.Status == r.Status {
			seq, from, at = prev.Seq, prev.Matrix, prev.At
		}
		st.Replies[k][r.For] = Reply{r.Status, e.By, seq, from, at}
		if r.Matrix != "" {
			st.FromMatrix[r.Matrix+"/"+r.For] = true
		}
	case OpMessage:
		var m Message
		json.Unmarshal(e.Data, &m)
		k := chatKey(m.Group, m.Event)
		st.Chat[k] = append(st.Chat[k], Said{m, e.By, e.At, e.Seq})
		if m.Matrix != "" {
			st.FromMatrix[m.Matrix] = true
		}
		if m.SMS != "" {
			st.FromSMS[m.SMS] = true
		}
	case OpAnswer:
		var a Answer
		json.Unmarshal(e.Data, &a)
		k := occKey(a.Event, a.RecurrenceID)
		if st.Answers[k] == nil {
			st.Answers[k] = map[string]map[string]string{}
		}
		if st.Answers[k][a.For] == nil {
			st.Answers[k][a.For] = map[string]string{}
		}
		st.Answers[k][a.For][a.Question] = a.Value
	case OpRequest:
		var p PaymentRequest
		json.Unmarshal(e.Data, &p)
		st.Requests[p.ID] = p
	case OpSettle:
		var s Settle
		json.Unmarshal(e.Data, &s)
		if st.Paid[s.Request] == nil {
			st.Paid[s.Request] = map[string]Settle{}
		}
		st.Paid[s.Request][s.For] = s
	}
}

// ---------- occurrences ----------

const localLayout = "2006-01-02T15:04:05"

// Occurrence is one sitting of an event: the event itself if it does
// not repeat (RID ""), or one week of a repeating one.
type Occurrence struct {
	Event      Event
	RID        string
	Start, End time.Time
}

func occKey(uid, rid string) string {
	if rid == "" {
		return uid
	}
	return uid + "/" + rid
}

func (o Occurrence) Key() string { return occKey(o.Event.UID, o.RID) }

// all lists every occurrence. Counts are bounded by the rule, so this
// stays small; a rule without an end would need a window instead.
func (ev Event) all() []Occurrence {
	start, end, err := ev.Times()
	if err != nil {
		return nil
	}
	if len(ev.RecurrenceRules) == 0 {
		return []Occurrence{{ev, "", start, end}}
	}
	length := end.Sub(start)
	var out []Occurrence
	for i := range ev.RecurrenceRules[0].Count {
		// AddDate keeps the wall clock across summer time.
		s := start.AddDate(0, 0, 7*i)
		out = append(out, Occurrence{
			ev, s.Format(localLayout), s, s.Add(length)})
	}
	return out
}

// Between lists the occurrences that run at some point in [from, to):
// a camp that began on Friday is still there on Saturday's week.
func (ev Event) Between(from, to time.Time) []Occurrence {
	var out []Occurrence
	for _, o := range ev.all() {
		if o.End.After(from) && o.Start.Before(to) {
			out = append(out, o)
		}
	}
	return out
}

func (ev Event) HasOccurrence(rid string) bool {
	_, ok := ev.occurrence(rid)
	return ok
}

func (ev Event) occurrence(rid string) (Occurrence, bool) {
	for _, o := range ev.all() {
		if o.RID == rid {
			return o, true
		}
	}
	return Occurrence{}, false
}

// Days says whether the occurrence runs past the day it starts on.
// Ending at midnight still counts as one day.
func (o Occurrence) Days() int {
	last := o.End.Add(-time.Nanosecond)
	a := time.Date(o.Start.Year(), o.Start.Month(), o.Start.Day(),
		0, 0, 0, 0, time.UTC)
	b := time.Date(last.Year(), last.Month(), last.Day(),
		0, 0, 0, 0, time.UTC)
	return int(b.Sub(a)/day) + 1
}

// ---------- the roster ----------

// Line is one person's place on an occurrence. Shown is "waiting" when
// accepted beyond capacity; Waiting is then the place in line, from 1.
type Line struct {
	Person  Person
	Status  string
	Shown   string
	By      string
	Waiting int
}

// Roster lists who is on an occurrence. For an invite event that is
// every member, answered or not. For a booking it is only those who
// booked. Accepted replies are taken in log order and those past
// MaxAttendees wait; the log decides the order, so every server that
// holds the log agrees on who is next.
func (st *State) Roster(o Occurrence) []Line {
	replies := st.Replies[o.Key()]
	var ids []string
	if o.Event.JoinMode == JoinInvite {
		ids = st.Groups[o.Event.Group].Members
	} else {
		for id, r := range replies {
			if r.Status == "accepted" {
				ids = append(ids, id)
			}
		}
	}
	var lines []Line
	for _, id := range ids {
		r, ok := replies[id]
		status := "needs-action"
		if ok {
			status = r.Status
		}
		lines = append(lines, Line{
			Person: st.People[id],
			Status: status,
			Shown:  status,
			By:     r.By,
		})
	}
	seq := func(l Line) int { return replies[l.Person.ID].Seq }
	if o.Event.JoinMode != JoinInvite {
		sort.Slice(lines, func(a, b int) bool {
			return seq(lines[a]) < seq(lines[b])
		})
	}
	var accepted []*Line
	for i := range lines {
		if lines[i].Status == "accepted" {
			accepted = append(accepted, &lines[i])
		}
	}
	sort.SliceStable(accepted, func(a, b int) bool {
		return seq(*accepted[a]) < seq(*accepted[b])
	})
	if seats := o.Event.MaxAttendees; seats > 0 {
		for i, l := range accepted {
			if i >= seats {
				l.Shown = "waiting"
				l.Waiting = i - seats + 1
			}
		}
	}
	return lines
}

// ---------- time ----------

// Times turns JSCalendar's start + timeZone + duration into instants.
func (ev Event) Times() (start, end time.Time, err error) {
	loc, err := time.LoadLocation(ev.TimeZone)
	if err != nil {
		return
	}
	start, err = time.ParseInLocation(localLayout, ev.Start, loc)
	if err != nil {
		return
	}
	d, err := parseDuration(ev.Duration)
	return start, start.Add(d), err
}

// parseDuration reads the subset of ISO 8601 durations a timetable
// uses: PT1H, PT90M, PT1H30M, P1D.
func parseDuration(s string) (time.Duration, error) {
	if !strings.HasPrefix(s, "P") {
		return 0, fmt.Errorf("bad duration %q", s)
	}
	var d time.Duration
	n := 0
	inTime := false
	for _, c := range s[1:] {
		switch {
		case c >= '0' && c <= '9':
			n = n*10 + int(c-'0')
		case c == 'T':
			inTime = true
		case c == 'D' && !inTime:
			d += time.Duration(n) * 24 * time.Hour
			n = 0
		case c == 'H' && inTime:
			d += time.Duration(n) * time.Hour
			n = 0
		case c == 'M' && inTime:
			d += time.Duration(n) * time.Minute
			n = 0
		default:
			return 0, fmt.Errorf("bad duration %q", s)
		}
	}
	return d, nil
}
