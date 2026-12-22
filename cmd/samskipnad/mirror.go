package main

// The mirror sends the log to a real Matrix homeserver (Zendrite in
// the sketch) as an application service. That is a role Matrix has
// for programs that sit beside a homeserver: the program may act as
// any user in its namespace.
//
// It matters for one rule above all. A homeserver refuses an RSVP
// that Ola writes under Emil's key. Samskipnad checks that Ola is
// Emil's guardian (Store.check does), then writes the RSVP as Emil.
// The homeserver accepts it, because the sender is Emil.
//
// The log stays the truth; Matrix is a copy that follows it. Every
// step is safe to repeat (rooms are found by alias, state is put, not
// added, and a message carries the log entry it came from), so the
// whole log is replayed at start.
//
// What members write in Matrix comes back the other way, through the
// application service's transactions (appservice.go). The two never
// chase each other: what came from Matrix is not sent back, and what
// we sent comes back with one of our own senders and is dropped.
//
// Who is who in Matrix:
//
//	@samskipnad:<server>          the bot; asks the questions
//	@samskipnad_<person>:<server> each person, as Samskipnad writes
//	                              for them (bridges call this a puppet)
//	the person's own account      linked on /you (link.go); invited
//	                              to their rooms, and what they write
//	                              there comes back into the log
//
// Rooms, by alias:
//
//	#samskipnad_g_<group>    the group, as a Space
//	#samskipnad_g_<group>_chat the group's own chat, in the Space
//	#samskipnad_e_<event>    one event (a weekly series is one), with
//	                         its chat and its questions
//
// One goroutine per group: a studio with 150 members booking classes
// does not hold up the football team. Order inside a group is kept.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// prefix is the namespace registered for the application service,
// in the way bridges name theirs (@whatsapp_…, @signal_…).
const prefix = "samskipnad_"

// Not log entries: work the mirror gives itself, on the group's own
// queue so it keeps its place in line.
const (
	opJob      = "mirror.job"        // a job of the scheduler's
	opWelcome  = "mirror.welcome"    // invite a linked account
	opFarewell = "mirror.farewell"   // take an unlinked one out
	opSub      = "mirror.submission" // to a board's queue room
)

// jobRef is a scheduler's job on a mirror's queue. The sitting is
// looked up again when its turn comes.
type jobRef struct {
	Event string    `json:"event"`
	RID   string    `json:"rid,omitempty"`
	Kind  string    `json:"kind"`
	Step  string    `json:"step,omitempty"`
	Due   time.Time `json:"due"`
}

// askAhead is how far ahead a weekly event's question is posted. A
// week and a day: next week's is there when this week's is done.
const askAhead = 8 * 24 * time.Hour

type Mirror struct {
	base, token, server string
	hsToken             string // the homeserver shows it to us
	bot                 string // the sender_localpart's user ID
	store               *Store
	links               *Links       // nil: nobody is linked
	subs                *Submissions // nil: no queue rooms
	files               *Files       // where posters are
	http                *http.Client
	now                 func() time.Time
	backoff             time.Duration // first wait for the homeserver

	// channel is how a person wants to hear (chanMatrix, chanSMS,
	// chanBoth); nil: Matrix for all.
	channel func(person string) string

	mu      sync.Mutex
	queues  map[string]chan Entry // group id -> its worker
	rooms   map[string]string     // alias -> room id
	users   map[string]bool
	joined  map[string]bool   // room + " " + user ("" is the bot)
	invited map[string]bool   // room + " " + linked user ID
	memos   map[string]*memo  // room -> what we have said in it
	asks    map[string]string // question's event ID -> occurrence
	posts   map[string]string // queue post's event ID -> submission
	notOurs map[string]bool   // rooms looked for and not found
	txns    map[string]bool   // transactions taken
	txnList []string          // the same, oldest first
	queued  map[string]bool   // jobs on a queue, by job key
	busy    sync.WaitGroup    // entries queued and not yet done
	inMu    sync.Mutex        // one transaction at a time

	Sent, Failed atomic.Int64
	// From Matrix: entries taken into the log, events dropped as our
	// own coming back, and events from accounts nobody linked.
	Taken, Echoes, Strangers atomic.Int64
	lastErr                  atomic.Value
}

// NewMirror reads the tokens and the bot's name from the
// registration file Zendrite loads.
func NewMirror(base, reg, server string, s *Store) (*Mirror, error) {
	f, err := os.Open(reg)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var token, hsToken string
	bot := "samskipnad"
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), ":")
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch {
		case !ok:
		case k == "as_token":
			token = v
		case k == "hs_token":
			hsToken = v
		case k == "sender_localpart":
			bot = v
		}
	}
	if token == "" {
		return nil, fmt.Errorf("%s: no as_token", reg)
	}
	m := newMirror(base, server, s)
	m.token, m.hsToken = token, hsToken
	m.bot = "@" + bot + ":" + server
	return m, nil
}

func newMirror(base, server string, s *Store) *Mirror {
	return &Mirror{
		base: strings.TrimRight(base, "/"), server: server,
		bot: "@samskipnad:" + server, store: s,
		http:    &http.Client{Timeout: 20 * time.Second},
		now:     time.Now,
		backoff: time.Second,
		queues:  map[string]chan Entry{},
		rooms:   map[string]string{},
		users:   map[string]bool{},
		joined:  map[string]bool{},
		invited: map[string]bool{},
		memos:   map[string]*memo{},
		asks:    map[string]string{},
		posts:   map[string]string{},
		notOurs: map[string]bool{},
		txns:    map[string]bool{},
		queued:  map[string]bool{},
	}
}

func (m *Mirror) uid(id string) string {
	return "@" + prefix + id + ":" + m.server
}

// mx is the user ID Samskipnad writes as: a person's, or the bot's
// for "".
func (m *Mirror) mx(id string) string {
	if id == "" {
		return m.bot
	}
	return m.uid(id)
}

// ours says whether Samskipnad itself wrote as this user: the bot,
// or anyone in its namespace. Nobody else can write as them.
func (m *Mirror) ours(user string) bool {
	if user == m.bot {
		return true
	}
	local, ok := strings.CutPrefix(user, "@"+prefix)
	return ok && strings.HasSuffix(local, ":"+m.server)
}

func (m *Mirror) alias(local string) string {
	return "#" + prefix + local + ":" + m.server
}

// Send queues an entry on its group's worker.
func (m *Mirror) Send(e Entry) {
	g := m.groupOf(e)
	m.mu.Lock()
	q, ok := m.queues[g]
	if !ok {
		q = make(chan Entry, 4096)
		m.queues[g] = q
		go m.work(q)
	}
	m.mu.Unlock()
	m.busy.Add(1)
	q <- e
}

// work copies one group's entries, in order.
func (m *Mirror) work(q chan Entry) {
	for e := range q {
		err := m.patiently(e)
		m.busy.Done()
		if err == nil {
			continue
		}
		m.Failed.Add(1)
		m.lastErr.Store(fmt.Sprintf("entry %d: %v", e.Seq, err))
		log.Printf("matrix: entry %d (%s): %v", e.Seq, e.Op, err)
	}
}

// patiently applies an entry. While the homeserver does not answer
// (it starts after us, or restarts), the entry waits and is tried
// again, longer each time, and the group's later entries wait behind
// it: the copy goes on from where it got to, whichever started first.
func (m *Mirror) patiently(e Entry) error {
	err := m.apply(e)
	wait := m.backoff
	for unreachable(err) {
		log.Printf("matrix: entry %d waits %s: %v", e.Seq, wait, err)
		time.Sleep(wait)
		wait = min(2*wait, maxBackoff)
		if err = m.apply(e); err == nil {
			log.Printf("matrix: entry %d went through", e.Seq)
		}
	}
	return err
}

// idle waits until everything queued so far is done.
func (m *Mirror) idle() { m.busy.Wait() }

// self queues work the mirror gives itself.
func (m *Mirror) self(op string, v any) {
	b, _ := json.Marshal(v)
	m.Send(Entry{Op: op, Data: b})
}

// Do queues a scheduler's job (schedule.go) on its group's worker,
// unless the same job waits there already: while the homeserver is
// away, the scheduler's minute-by-minute asking adds nothing.
func (m *Mirror) Do(j job) {
	k := j.Key()
	m.mu.Lock()
	if m.queued[k] {
		m.mu.Unlock()
		return
	}
	m.queued[k] = true
	m.mu.Unlock()
	m.self(opJob, jobRef{Event: j.Occ.Event.UID, RID: j.Occ.RID,
		Kind: j.Kind, Step: j.Step, Due: j.Due})
}

// welcome invites a person's newly linked account into the rooms of
// every group they belong to.
func (m *Mirror) welcome(person string) {
	for _, gid := range m.groupsOf(person) {
		m.self(opWelcome, map[string]string{
			"person": person, "group": gid})
	}
}

// groupsOf lists the groups a person belongs to, or answers in.
func (m *Mirror) groupsOf(person string) []string {
	var gids []string
	m.store.Read(func(st State, _ []Entry) {
		for gid := range st.Groups {
			if st.Related(gid, person) {
				gids = append(gids, gid)
			}
		}
	})
	sort.Strings(gids)
	return gids
}

// LastError is the newest failure, for the page.
func (m *Mirror) LastError() string {
	s, _ := m.lastErr.Load().(string)
	return s
}

// groupOf finds which group an entry belongs to, so it lands on the
// right worker. People belong to no group: they share one worker.
func (m *Mirror) groupOf(e Entry) string {
	var v struct {
		ID, Group, Event, Request string
	}
	json.Unmarshal(e.Data, &v)
	var g string
	m.store.Read(func(st State, _ []Entry) {
		switch e.Op {
		case OpGroup:
			g = v.ID
		case OpEvent, OpRequest, OpJoin, OpMessage, opWelcome,
			opFarewell, opSub:
			g = v.Group
		case OpRSVP, opJob:
			g = st.Events[v.Event].Group
		case OpSettle:
			g = st.Requests[v.Request].Group
		}
	})
	return g
}

// ---------- one entry ----------

func (m *Mirror) apply(e Entry) error {
	switch e.Op {
	case OpPerson:
		var p Person
		json.Unmarshal(e.Data, &p)
		if err := m.user(p.ID); err != nil {
			return err
		}
		return m.put(p.ID, "/profile/"+esc1(m.uid(p.ID))+
			"/displayname", map[string]any{"displayname": p.Name})
	case OpGroup:
		var g Group
		json.Unmarshal(e.Data, &g)
		return m.group(g)
	case OpJoin:
		var j Join
		json.Unmarshal(e.Data, &j)
		var owner string
		m.store.Read(func(st State, _ []Entry) {
			owner = st.Groups[j.Group].Organizers[0]
		})
		space, err := m.find("g_" + j.Group)
		if err != nil {
			return err
		}
		if err := m.join(space, owner, j.Person); err != nil {
			return err
		}
		var gs []string
		m.store.Read(func(st State, _ []Entry) {
			gs = st.People[j.Person].Guardians
		})
		for _, p := range append([]string{j.Person}, gs...) {
			if err := m.welcomeTo(p, j.Group, false); err != nil {
				return err
			}
		}
		return nil
	case OpEvent:
		var ev Event
		json.Unmarshal(e.Data, &ev)
		// Its question comes from the scheduler, behind this.
		return m.event(ev)
	case OpRSVP:
		var r RSVP
		json.Unmarshal(e.Data, &r)
		return m.rsvp(e.By, r)
	case OpMessage:
		var msg Message
		json.Unmarshal(e.Data, &msg)
		if msg.Matrix != "" {
			// Written in Matrix: it is there already.
			return nil
		}
		return m.say(e, msg)
	case opJob:
		var v jobRef
		json.Unmarshal(e.Data, &v)
		return m.job(v)
	case opWelcome:
		var v struct{ Person, Group string }
		json.Unmarshal(e.Data, &v)
		return m.welcomeTo(v.Person, v.Group, true)
	case opFarewell:
		var v struct{ User, Group string }
		json.Unmarshal(e.Data, &v)
		return m.farewellFrom(v.User, v.Group)
	case opSub:
		var v struct{ ID string }
		json.Unmarshal(e.Data, &v)
		return m.submission(v.ID)
	case OpRequest:
		var p PaymentRequest
		json.Unmarshal(e.Data, &p)
		return m.groupState(p.Group, matrixNS+".payment.request",
			p.ID, p)
	case OpSettle:
		var s Settle
		json.Unmarshal(e.Data, &s)
		var gid string
		m.store.Read(func(st State, _ []Entry) {
			gid = st.Requests[s.Request].Group
		})
		return m.groupState(gid, matrixNS+".payment.settled",
			s.Request+"/"+s.For, s)
	}
	return nil
}

func (m *Mirror) group(g Group) error {
	if len(g.Organizers) == 0 {
		return fmt.Errorf("group %s has no organizer", g.ID)
	}
	owner := g.Organizers[0]
	if err := m.user(owner); err != nil {
		return err
	}
	isSpace := map[string]any{"type": "m.space"}
	space, err := m.room(owner, "g_"+g.ID, map[string]any{
		"name":                         g.Name,
		"topic":                        g.Description,
		"preset":                       "private_chat",
		"creation_content":             isSpace,
		"power_level_content_override": m.power(g, nil),
	})
	if err != nil {
		return err
	}
	if err := m.named(owner, space, g.Name, g.Description); err != nil {
		return err
	}
	for _, id := range g.Members {
		if err := m.join(space, owner, id); err != nil {
			return err
		}
		var gs []string
		m.store.Read(func(st State, _ []Entry) {
			gs = st.People[id].Guardians
		})
		if len(gs) == 0 {
			continue
		}
		var ids []string
		for _, g := range gs {
			ids = append(ids, m.uid(g))
		}
		err := m.state(owner, space, matrixNS+".guardians", id,
			map[string]any{"guardians": ids})
		if err != nil {
			return err
		}
	}
	chat, err := m.groupChat(g, space)
	if err != nil {
		return err
	}
	var people []string
	m.store.Read(func(st State, _ []Entry) {
		people = relatedPeople(st, g.ID)
	})
	if err := m.inviteLinked(space, owner, people...); err != nil {
		return err
	}
	if err := m.inviteLinked(chat, owner, people...); err != nil {
		return err
	}
	// Organizers come and go: the queue room follows.
	_, err = m.queueRoom(g, false)
	return err
}

// groupChat is the group's own room for talk, in its Space. Anyone in
// the Space may join it (Matrix's "restricted" rule).
func (m *Mirror) groupChat(g Group, space string) (string, error) {
	owner := g.Organizers[0]
	room, err := m.room(owner, chatAlias(g.ID), map[string]any{
		"name":                         g.Name,
		"preset":                       "private_chat",
		"power_level_content_override": m.power(g, nil),
	})
	if err != nil {
		return "", err
	}
	if err := m.named(owner, room, g.Name, ""); err != nil {
		return "", err
	}
	via := map[string]any{"via": []string{m.server}}
	steps := []struct {
		in, typ, key string
		c            any
	}{
		{room, "m.room.join_rules", "",
			joinRule(JoinRestricted, space)},
		{room, "m.space.parent", space, via},
		{space, "m.space.child", room, via},
	}
	for _, s := range steps {
		if err := m.state(owner, s.in, s.typ, s.key, s.c); err != nil {
			return "", err
		}
	}
	return room, m.join(room, owner, "")
}

// named keeps a room's name and topic as the group's are now. room
// gives them only when it makes one, so a new name goes here. What
// already stands is left alone, so the timeline gets no line that
// says nothing new.
func (m *Mirror) named(as, room, name, topic string) error {
	for _, s := range []struct{ typ, field, want string }{
		{"m.room.name", "name", name},
		{"m.room.topic", "topic", topic},
	} {
		var now map[string]any
		err := m.get(as, statePath(room, s.typ, ""), &now)
		if unreachable(err) {
			return err
		}
		if is, _ := now[s.field].(string); is == s.want {
			continue
		}
		err = m.state(as, room, s.typ, "",
			map[string]any{s.field: s.want})
		if err != nil {
			return err
		}
	}
	return nil
}

// chatAlias is the local alias of a group's chat room, beside its
// Space's g_<gid>.
func chatAlias(gid string) string { return "g_" + gid + "_chat" }

// chatOf reads a group's id back out of chatAlias.
func chatOf(local string) (string, bool) {
	g, ok := strings.CutPrefix(local, "g_")
	if !ok {
		return "", false
	}
	return strings.CutSuffix(g, "_chat")
}

// relatedPeople: everyone who sees a group's rooms. Organizers,
// members, and the guardians of members.
func relatedPeople(st State, gid string) []string {
	g := st.Groups[gid]
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, id := range g.Organizers {
		add(id)
	}
	for _, id := range g.Members {
		add(id)
		for _, p := range st.People[id].Guardians {
			add(p)
		}
	}
	return out
}

func (m *Mirror) event(ev Event) error {
	var g Group
	var people []string
	m.store.Read(func(st State, _ []Entry) {
		g = st.Groups[ev.Group]
		people = relatedPeople(st, ev.Group)
	})
	owner := g.Organizers[0]
	space, err := m.find("g_" + ev.Group)
	if err != nil {
		return err
	}
	rsvp := map[string]int{matrixNS + ".rsvp": 0}
	room, err := m.room(owner, "e_"+ev.UID, map[string]any{
		"name":                         ev.Title,
		"preset":                       "private_chat",
		"power_level_content_override": m.power(g, rsvp),
	})
	if err != nil {
		return err
	}
	if err := m.named(owner, room, ev.Title, ""); err != nil {
		return err
	}
	via := map[string]any{"via": []string{m.server}}
	steps := []struct {
		in, typ, key string
		c            any
	}{
		{room, "m.room.join_rules", "", joinRule(ev.JoinMode, space)},
		{room, "m.space.parent", space, via},
		{space, "m.space.child", room, via},
		{room, matrixNS + ".event", "", ev},
	}
	for _, s := range steps {
		if err := m.state(owner, s.in, s.typ, s.key, s.c); err != nil {
			return err
		}
	}
	// The bot asks the questions in the room.
	if err := m.join(room, owner, ""); err != nil {
		return err
	}
	// Everyone is asked: everyone's own account is invited. At a
	// booking or a drop-in, only those who say yes (rsvp, below).
	if ev.JoinMode == JoinInvite {
		return m.inviteLinked(room, owner, people...)
	}
	return nil
}

// enter puts a person's puppet in an event's room, or in a group's
// chat (mode restricted, gid the group).
func (m *Mirror) enter(room, gid, mode, owner, who string) error {
	switch mode {
	case JoinRestricted:
		// Joining the space first is what lets Matrix's own
		// "restricted" rule admit them to the class.
		space, err := m.find("g_" + gid)
		if err != nil {
			return err
		}
		if err := m.join(space, owner, who); err != nil {
			return err
		}
		return m.join(room, "", who)
	case JoinFree:
		return m.join(room, "", who)
	}
	return m.join(room, owner, who)
}

// rsvp: Store.check has already decided who may answer for whom; here
// the answer is written as the participant, so the homeserver's own
// rule (only you write your key) holds as well.
func (m *Mirror) rsvp(by string, r RSVP) error {
	var ev Event
	var owner string
	var gs []string
	m.store.Read(func(st State, _ []Entry) {
		ev = st.Events[r.Event]
		owner = st.Groups[ev.Group].Organizers[0]
		gs = st.People[r.For].Guardians
	})
	room, err := m.find("e_" + ev.UID)
	if err != nil {
		return err
	}
	err = m.enter(room, ev.Group, ev.JoinMode, owner, r.For)
	if err != nil {
		return err
	}
	if r.Status == "accepted" {
		err := m.inviteLinked(room, owner,
			append([]string{r.For, by}, gs...)...)
		if err != nil {
			return err
		}
	}
	typ, key := matrixNS+".rsvp", m.uid(r.For)
	c := map[string]any{}
	if r.RecurrenceID == "" {
		c["participationStatus"] = r.Status
	} else {
		// One key per person holds every week (README, question 2).
		weeks := map[string]string{}
		var old struct {
			Overrides map[string]string `json:"recurrenceOverrides"`
		}
		if m.get(r.For, statePath(room, typ, key), &old) == nil {
			maps.Copy(weeks, old.Overrides)
		}
		weeks[r.RecurrenceID] = r.Status
		c["recurrenceOverrides"] = weeks
	}
	return m.state(r.For, room, typ, key, c)
}

// say sends a message written on the web into Matrix, as the person
// who wrote it. It carries its log entry's number, so a restart that
// replays the log does not say it twice (memo, below).
func (m *Mirror) say(e Entry, msg Message) error {
	var g Group
	var ev Event
	m.store.Read(func(st State, _ []Entry) {
		g = st.Groups[msg.Group]
		ev = st.Events[msg.Event]
	})
	owner := g.Organizers[0]
	local, mode := chatAlias(g.ID), JoinRestricted
	if msg.Event != "" {
		local, mode = "e_"+msg.Event, ev.JoinMode
	}
	room, err := m.find(local)
	if err != nil {
		return err
	}
	if err := m.enter(room, g.ID, mode, owner, e.By); err != nil {
		return err
	}
	said, err := m.memo(room)
	if err != nil {
		return err
	}
	if said.entries[e.Seq] {
		return nil
	}
	body := msg.Body
	if msg.SMS != "" {
		// Sent from a phone by SMS: said so, as bridges do.
		body = "(SMS) " + body
	}
	err = m.send(e.By, room, "m.room.message", fmt.Sprint("e", e.Seq),
		map[string]any{"msgtype": "m.text", "body": body,
			matrixNS + ".entry": e.Seq})
	if err == nil {
		said.entries[e.Seq] = true
	}
	return err
}

// job does a scheduler's job, when its turn on the queue comes: the
// question in the event's room, or a nudge or a reminder to each
// person it is for. The sitting is looked up again, so one that has
// begun, been cancelled or moved meanwhile is let be.
func (m *Mirror) job(v jobRef) error {
	j := job{Kind: v.Kind, Step: v.Step, Due: v.Due}
	var owner string
	var about map[string][]string
	names := map[string]string{}
	ok := false
	m.store.Read(func(st State, _ []Entry) {
		ev := st.Events[v.Event]
		if g := st.Groups[ev.Group]; len(g.Organizers) > 0 {
			owner = g.Organizers[0]
		}
		j.Occ, ok = ev.occurrence(v.RID)
		if !ok || owner == "" || ev.Status == "cancelled" {
			ok = false
			return
		}
		if j.Kind != jobAsk {
			about = forWhom(st, j)
			for _, ps := range about {
				for _, p := range ps {
					names[p] = firstName(st.People[p].Name)
				}
			}
		}
	})
	defer func() {
		m.mu.Lock()
		delete(m.queued, jobKey(v.Kind, v.Step,
			occKey(v.Event, v.RID)))
		m.mu.Unlock()
	}()
	if !ok || !j.Occ.Start.After(m.now()) {
		return nil
	}
	if j.Kind == jobAsk {
		return m.ask(j.Occ, owner)
	}
	people := make([]string, 0, len(about))
	for p := range about {
		people = append(people, p)
	}
	sort.Strings(people)
	for _, p := range people {
		if m.channel != nil && m.channel(p) == chanSMS {
			continue
		}
		var others []string
		for _, c := range about[p] {
			if c != p {
				others = append(others, names[c])
			}
		}
		self := slices.Contains(about[p], p)
		err := m.dm(p, j, about[p], others, self)
		if err != nil {
			return err
		}
	}
	return nil
}

// ask posts the bot's question about one sitting in the event's
// room. A reply or a reaction to it is an answer (appservice.go). It
// carries the sitting it asks about, so it is asked once however
// often this runs, also after a restart (memo).
func (m *Mirror) ask(o Occurrence, owner string) error {
	room, err := m.find("e_" + o.Event.UID)
	if err != nil {
		return err
	}
	if err := m.join(room, owner, ""); err != nil {
		return err
	}
	said, err := m.memo(room)
	if err != nil {
		return err
	}
	if said.asked[o.Key()] {
		return nil
	}
	err = m.send("", room, "m.room.message", "q."+o.Key(),
		map[string]any{"msgtype": "m.text",
			"body":                   question(o),
			matrixNS + ".occurrence": o.Key()})
	if err == nil {
		said.asked[o.Key()] = true
	}
	return err
}

// dm sends a nudge or a reminder to a person's own account, in the
// room the bot has with them (where their linking code came). It
// carries its job, so it is sent once (memo), and the sitting and
// whom it is about, so a reply to it is an answer for them. Someone
// who left that room is not asked back in by a reminder.
func (m *Mirror) dm(person string, j job, about, others []string,
	self bool) error {
	if m.links == nil {
		return nil
	}
	l := m.links.Of(person)
	if l.MXID == "" {
		return nil
	}
	room := l.DM
	if room == "" {
		var out struct {
			RoomID string `json:"room_id"`
		}
		err := m.call("POST", "", "/createRoom", map[string]any{
			"preset": "trusted_private_chat", "is_direct": true,
			"invite": []string{l.MXID}, "name": "Samskipnad",
		}, &out)
		if err != nil {
			return err
		}
		room = out.RoomID
		m.links.keepDM(person, room)
	}
	said, err := m.memo(room)
	if err != nil {
		return err
	}
	k := j.Key()
	if said.jobs[k] {
		return nil
	}
	ev := j.Occ.Event
	place := ev.Location
	if ev.Address != "" && place != "" {
		place += ", " + ev.Address
	}
	c := map[string]any{"msgtype": "m.text",
		"body": dmText(j.Kind, ev.JoinMode, ev.Title, place,
			j.Occ.Start, others, self),
		"m.mentions": map[string]any{
			"user_ids": []string{l.MXID}},
		matrixNS + ".occurrence": j.Occ.Key(),
		matrixNS + ".about":      about,
		matrixNS + ".job":        k}
	err = m.send("", room, "m.room.message", "j."+k, c)
	if refused(err) {
		// The bot is no longer in it: let be.
		log.Printf("matrix: %s to %s: %v", k, l.MXID, err)
		err = nil
	}
	if err == nil {
		said.jobs[k] = true
	}
	return err
}

// welcomeTo invites a person's own account to a group's rooms: the
// Space, its chat, every event where everyone is asked, and the
// others where they or a child said yes. again: they just linked, so
// rooms they left before are offered again.
func (m *Mirror) welcomeTo(person, gid string, again bool) error {
	if m.links == nil || m.links.Of(person).MXID == "" {
		return nil
	}
	var g Group
	var owner string
	var events []string
	m.store.Read(func(st State, _ []Entry) {
		g = st.Groups[gid]
		owner = g.Organizers[0]
		mine := append([]string{person}, st.Children(person)...)
		for _, ev := range st.Events {
			if ev.Group != gid {
				continue
			}
			if ev.JoinMode == JoinInvite ||
				saidYes(st, ev, mine) {
				events = append(events, ev.UID)
			}
		}
	})
	for _, local := range append([]string{"g_" + gid, chatAlias(gid)},
		prefixed("e_", events)...) {
		room, err := m.find(local)
		if err != nil {
			return err
		}
		if err := m.invite(room, owner, again, person); err != nil {
			return err
		}
	}
	// An organizer's account is asked into the board's queue too.
	_, err := m.queueRoom(g, false)
	return err
}

func prefixed(p string, ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = p + s
	}
	return out
}

// saidYes: one of these people said yes to some sitting of ev.
func saidYes(st State, ev Event, people []string) bool {
	for _, o := range ev.all() {
		for _, p := range people {
			if st.Replies[o.Key()][p].Status == "accepted" {
				return true
			}
		}
	}
	return false
}

// inviteLinked asks people's own Matrix accounts into a room. A
// refusal never stops the copy: it is only written down. A homeserver
// that does not answer does: the entry waits and is tried again.
func (m *Mirror) inviteLinked(room, inviter string,
	people ...string) error {
	return m.invite(room, inviter, false, people...)
}

// invite asks the room first what it knows of each account. In, or
// invited, or banned: nothing to do. Left, or said no to the invite:
// they stay out, so a restart that replays the log does not ask them
// again. Only linking anew (again) asks them back in.
func (m *Mirror) invite(room, inviter string, again bool,
	people ...string) error {
	if m.links == nil {
		return nil
	}
	for _, p := range people {
		user := m.links.Of(p).MXID
		if user == "" {
			continue
		}
		k := room + " " + user
		m.mu.Lock()
		done := m.invited[k]
		m.mu.Unlock()
		if done && !again {
			continue
		}
		was, err := m.membership(room, inviter, user)
		if unreachable(err) {
			return err
		}
		if err != nil {
			log.Printf("matrix: %s in %s: %v", user, room, err)
			continue
		}
		if was == "join" || was == "invite" || was == "ban" ||
			was == "leave" && !again {
			m.mu.Lock()
			m.invited[k] = true
			m.mu.Unlock()
			continue
		}
		err = m.call("POST", inviter, "/rooms/"+esc1(room)+"/invite",
			map[string]any{"user_id": user}, nil)
		if unreachable(err) {
			return err
		}
		if err != nil && !alreadyIn(err) {
			log.Printf("matrix: inviting %s: %v", user, err)
			continue
		}
		m.mu.Lock()
		m.invited[k] = true
		m.mu.Unlock()
	}
	return nil
}

// membership is what a room says of a user: join, invite, leave,
// ban, or "" when they were never there.
func (m *Mirror) membership(room, as, user string) (string, error) {
	var c struct {
		Membership string `json:"membership"`
	}
	err := m.get(as, statePath(room, "m.room.member", user), &c)
	if refused(err) {
		return "", nil
	}
	return c.Membership, err
}

// farewell takes an unlinked account out of the rooms of every group
// the person belongs to.
func (m *Mirror) farewell(person, user string) {
	for _, gid := range m.groupsOf(person) {
		m.self(opFarewell, map[string]string{
			"person": person, "group": gid, "user": user})
	}
}

// farewellFrom takes an account out of a group's rooms: the Space,
// its chat and every event. Kicking someone who is not there is
// refused, and that is fine.
func (m *Mirror) farewellFrom(user, gid string) error {
	var owner string
	var locals []string
	m.store.Read(func(st State, _ []Entry) {
		owner = st.Groups[gid].Organizers[0]
		locals = []string{"g_" + gid, chatAlias(gid),
			queueAlias(gid)}
		for _, ev := range st.Events {
			if ev.Group == gid {
				locals = append(locals, "e_"+ev.UID)
			}
		}
	})
	sort.Strings(locals)
	for _, local := range locals {
		room, err := m.find(local)
		if refused(err) {
			continue
		}
		if err != nil {
			return err
		}
		err = m.call("POST", owner, "/rooms/"+esc1(room)+"/kick",
			map[string]any{"user_id": user,
				"reason": "Unlinked from Samskipnad"}, nil)
		if err != nil && !refused(err) {
			return err
		}
		m.mu.Lock()
		delete(m.invited, room+" "+user)
		m.mu.Unlock()
	}
	return nil
}

// sendCode sends a linking code to a Matrix account, in a room of the
// bot's and theirs. dm is that room from last time, if any.
func (m *Mirror) sendCode(user, dm, code string) (string, error) {
	if dm == "" {
		var out struct {
			RoomID string `json:"room_id"`
		}
		err := m.call("POST", "", "/createRoom", map[string]any{
			"preset": "trusted_private_chat", "is_direct": true,
			"invite": []string{user}, "name": "Samskipnad",
		}, &out)
		if err != nil {
			return "", err
		}
		dm = out.RoomID
	} else {
		// They may have left it since.
		err := m.call("POST", "", "/rooms/"+esc1(dm)+"/invite",
			map[string]any{"user_id": user}, nil)
		if err != nil && !alreadyIn(err) {
			return "", err
		}
	}
	err := m.send("", dm, "m.room.message", "code."+code+"."+
		fmt.Sprint(m.now().UnixNano()),
		map[string]any{"msgtype": "m.text", "body": codeText(code)})
	return dm, err
}

// ---------- what we have said ----------

// memo is what Samskipnad has already said in a room: the log entries
// sent as messages, the questions asked, and the scheduler's jobs
// done. Read once from the room's history, then kept up to date.
type memo struct {
	entries map[int]bool
	asked   map[string]bool
	jobs    map[string]bool
	// In a queue room: each submission's post (its event ID), and
	// those whose answer was said.
	posts    map[string]string
	answered map[string]bool
}

func (m *Mirror) memo(room string) (*memo, error) {
	m.mu.Lock()
	x := m.memos[room]
	m.mu.Unlock()
	if x != nil {
		return x, nil
	}
	x = &memo{entries: map[int]bool{}, asked: map[string]bool{},
		jobs: map[string]bool{}, posts: map[string]string{},
		answered: map[string]bool{}}
	filter := url.QueryEscape(`{"types":["m.room.message"]}`)
	from := ""
	for range 1000 {
		q := "?dir=b&limit=100&filter=" + filter
		if from != "" {
			q += "&from=" + url.QueryEscape(from)
		}
		var page struct {
			Chunk []struct {
				ID      string         `json:"event_id"`
				Sender  string         `json:"sender"`
				Content map[string]any `json:"content"`
			} `json:"chunk"`
			End string `json:"end"`
		}
		err := m.get("", "/rooms/"+esc1(room)+"/messages"+q, &page)
		if err != nil {
			return nil, err
		}
		for _, ev := range page.Chunk {
			if !m.ours(ev.Sender) {
				continue
			}
			c := ev.Content
			if n, ok := c[matrixNS+".entry"].(float64); ok {
				x.entries[int(n)] = true
			}
			if k, ok := c[matrixNS+".occurrence"].(string); ok {
				x.asked[k] = true
			}
			if k, ok := c[matrixNS+".job"].(string); ok {
				x.jobs[k] = true
			}
			id, _ := c[matrixNS+".submission"].(string)
			_, answer := c[matrixNS+".answer"]
			switch {
			case id == "":
			case answer:
				x.answered[id] = true
			default:
				x.posts[id] = ev.ID
			}
		}
		if len(page.Chunk) == 0 || page.End == "" || page.End == from {
			break
		}
		from = page.End
	}
	m.mu.Lock()
	m.memos[room] = x
	m.mu.Unlock()
	return x, nil
}

func (m *Mirror) groupState(gid, typ, key string, c any) error {
	var owner string
	m.store.Read(func(st State, _ []Entry) {
		owner = st.Groups[gid].Organizers[0]
	})
	space, err := m.find("g_" + gid)
	if err != nil {
		return err
	}
	return m.state(owner, space, typ, key, c)
}

// ---------- building blocks ----------

func (m *Mirror) power(g Group, events map[string]int) map[string]any {
	users := map[string]int{}
	for _, o := range g.Organizers {
		users[m.uid(o)] = 100
	}
	return map[string]any{"users": users, "events": events,
		"state_default": 50, "invite": 50}
}

// user registers a user in the namespace; already there is fine.
func (m *Mirror) user(id string) error {
	m.mu.Lock()
	done := m.users[id]
	m.mu.Unlock()
	if done {
		return nil
	}
	err := m.call("POST", "", "/register", map[string]any{
		"type":          "m.login.application_service",
		"username":      prefix + id,
		"inhibit_login": true,
	}, nil)
	if err != nil && !strings.Contains(err.Error(), "M_USER_IN_USE") {
		return err
	}
	m.mu.Lock()
	m.users[id] = true
	m.mu.Unlock()
	return nil
}

// room finds a room by alias, or has owner create it.
func (m *Mirror) room(owner, local string, spec map[string]any) (
	string, error) {
	// Made only when the homeserver says there is none: a lookup that
	// went unanswered is no reason to make a second one.
	id, err := m.find(local)
	if !refused(err) {
		return id, err
	}
	spec["room_alias_name"] = prefix + local
	var out struct {
		RoomID string `json:"room_id"`
	}
	err = m.call("POST", owner, "/createRoom", spec, &out)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	m.rooms[local] = out.RoomID
	m.joined[out.RoomID+" "+owner] = true
	m.mu.Unlock()
	return out.RoomID, nil
}

func (m *Mirror) find(local string) (string, error) {
	m.mu.Lock()
	id, ok := m.rooms[local]
	m.mu.Unlock()
	if ok {
		return id, nil
	}
	var out struct {
		RoomID string `json:"room_id"`
	}
	err := m.call("GET", "", "/directory/room/"+esc1(m.alias(local)),
		nil, &out)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	m.rooms[local] = out.RoomID
	m.mu.Unlock()
	return out.RoomID, nil
}

// join puts who in room; inviter (if any) invites first. who "" is
// the bot.
func (m *Mirror) join(room, inviter, who string) error {
	k := room + " " + who
	m.mu.Lock()
	done := m.joined[k]
	m.mu.Unlock()
	if done {
		return nil
	}
	if who != "" {
		if err := m.user(who); err != nil {
			return err
		}
	}
	if inviter != "" && inviter != who {
		err := m.call("POST", inviter, "/rooms/"+esc1(room)+"/invite",
			map[string]any{"user_id": m.mx(who)}, nil)
		if alreadyIn(err) {
			// In already. Joining again would be checked
			// against a "restricted" rule, which the bot,
			// outside the Space, does not meet.
			m.mu.Lock()
			m.joined[k] = true
			m.mu.Unlock()
			return nil
		}
		// Any other no (invited already, by a try that the
		// homeserver went away in the middle of): the join
		// decides.
		if err != nil && !refused(err) {
			return err
		}
	}
	err := m.call("POST", who, "/rooms/"+esc1(room)+"/join",
		map[string]any{}, nil)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.joined[k] = true
	m.mu.Unlock()
	return nil
}

func alreadyIn(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "already in the room") ||
		strings.Contains(s, "already joined")
}

func statePath(room, typ, key string) string {
	return "/rooms/" + esc1(room) + "/state/" + esc1(typ) + "/" +
		esc1(key)
}

func (m *Mirror) state(as, room, typ, key string, c any) error {
	return m.put(as, statePath(room, typ, key), c)
}

func (m *Mirror) put(as, path string, body any) error {
	return m.call("PUT", as, path, body, nil)
}

func (m *Mirror) get(as, path string, out any) error {
	return m.call("GET", as, path, nil, out)
}

// send puts one event in a room's timeline. txn makes it safe to
// repeat: the homeserver keeps the first and returns it again.
func (m *Mirror) send(as, room, typ, txn string, c any) error {
	return m.put(as, "/rooms/"+esc1(room)+"/send/"+esc1(typ)+"/"+
		esc1(txn), c)
}

// mxError is the homeserver saying no.
type mxError struct {
	Method, Path string
	Code         int
	Body         []byte
}

func (e *mxError) Error() string {
	return fmt.Sprintf("%s %s: %d %s", e.Method, e.Path, e.Code,
		bytes.TrimSpace(e.Body))
}

// unreachable: the homeserver did not answer (not started, or gone
// for a moment), or the proxy in front of it says it is away. Waiting
// helps. An answer, even a 500, is not this.
func unreachable(err error) bool {
	var ue *url.Error
	if errors.As(err, &ue) {
		return true
	}
	var e *mxError
	return errors.As(err, &e) && (e.Code == http.StatusBadGateway ||
		e.Code == http.StatusServiceUnavailable ||
		e.Code == http.StatusGatewayTimeout)
}

// maxBackoff is the longest a waiting entry sleeps between tries.
const maxBackoff = time.Minute

// refused: the homeserver answered, and the answer was no. Anything
// else (it did not answer, or failed itself) may go better later.
func refused(err error) bool {
	var e *mxError
	return errors.As(err, &e) && e.Code >= 400 && e.Code < 500
}

// call makes one client-server request, as user `as` (by identity
// assertion) or as the application service itself when as is "".
func (m *Mirror) call(method, as, path string, body, out any) error {
	u := m.base + "/_matrix/client/v3" + path
	if as != "" {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		u += sep + "user_id=" + url.QueryEscape(m.uid(as))
	}
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	// A homeserver that says "too many requests" says how long to
	// wait. Wait that long and try again, for up to about a minute.
	for try := 0; ; try++ {
		code, b, err := m.once(method, u, "application/json",
			payload)
		if err != nil {
			return err
		}
		if code == http.StatusTooManyRequests && try < 60 {
			var e struct {
				RetryAfter int `json:"retry_after_ms"`
			}
			json.Unmarshal(b, &e)
			wait := time.Duration(max(e.RetryAfter, 200)) *
				time.Millisecond
			time.Sleep(min(wait, 10*time.Second))
			continue
		}
		if code >= 300 {
			return &mxError{method, path, code, b}
		}
		m.Sent.Add(1)
		if out != nil {
			return json.Unmarshal(b, out)
		}
		return nil
	}
}

func (m *Mirror) once(method, u, typ string, payload []byte) (
	int, []byte, error) {
	var rd io.Reader
	if payload != nil {
		rd = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, u, rd)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+m.token)
	req.Header.Set("Content-Type", typ)
	res, err := m.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return res.StatusCode, b, err
}

func esc1(s string) string { return url.PathEscape(s) }
