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
// added), so the whole log is replayed at start.
//
// One goroutine per group: a studio with 150 members booking classes
// does not hold up the football team. Order inside a group is kept.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// prefix is the namespace registered for the application service.
// A placeholder, like matrixNS; see README, "Names".
const prefix = "demo_"

type Mirror struct {
	base, token, server string
	hsToken             string // the homeserver shows it to us
	store               *Store
	http                *http.Client

	mu     sync.Mutex
	queues map[string]chan Entry // group id -> its worker
	rooms  map[string]string     // alias -> room id
	users  map[string]bool
	joined map[string]bool // room + " " + user

	Sent, Failed atomic.Int64
	lastErr      atomic.Value
}

// NewMirror reads as_token from the registration file Zendrite loads.
func NewMirror(base, reg, server string, s *Store) (*Mirror, error) {
	f, err := os.Open(reg)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var token, hsToken string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), ":")
		if ok && k == "as_token" {
			token = strings.TrimSpace(v)
		}
		if ok && k == "hs_token" {
			hsToken = strings.TrimSpace(v)
		}
	}
	if token == "" {
		return nil, fmt.Errorf("%s: no as_token", reg)
	}
	return &Mirror{
		base: strings.TrimRight(base, "/"), token: token,
		hsToken: hsToken, server: server, store: s,
		http:   &http.Client{Timeout: 20 * time.Second},
		queues: map[string]chan Entry{},
		rooms:  map[string]string{},
		users:  map[string]bool{},
		joined: map[string]bool{},
	}, nil
}

func (m *Mirror) uid(id string) string {
	return "@" + prefix + id + ":" + m.server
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
	q <- e
}

func (m *Mirror) work(q chan Entry) {
	for e := range q {
		err := m.apply(e)
		if err == nil {
			continue
		}
		m.Failed.Add(1)
		m.lastErr.Store(fmt.Sprintf("entry %d: %v", e.Seq, err))
		log.Printf("matrix: entry %d (%s): %v", e.Seq, e.Op, err)
	}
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
		case OpEvent, OpRequest:
			g = v.Group
		case OpRSVP:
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
		return m.join(space, owner, j.Person)
	case OpEvent:
		var ev Event
		json.Unmarshal(e.Data, &ev)
		return m.event(ev)
	case OpRSVP:
		var r RSVP
		json.Unmarshal(e.Data, &r)
		return m.rsvp(r)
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
	return nil
}

func (m *Mirror) event(ev Event) error {
	var g Group
	m.store.Read(func(st State, _ []Entry) { g = st.Groups[ev.Group] })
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
	return nil
}

// rsvp: Store.check has already decided who may answer for whom; here
// the answer is written as the participant, so the homeserver's own
// rule (only you write your key) holds as well.
func (m *Mirror) rsvp(r RSVP) error {
	var ev Event
	var owner string
	m.store.Read(func(st State, _ []Entry) {
		ev = st.Events[r.Event]
		owner = st.Groups[ev.Group].Organizers[0]
	})
	room, err := m.find("e_" + ev.UID)
	if err != nil {
		return err
	}
	switch ev.JoinMode {
	case JoinRestricted:
		// Joining the space first is what lets Matrix's own
		// "restricted" rule admit them to the class.
		space, err := m.find("g_" + ev.Group)
		if err != nil {
			return err
		}
		if err := m.join(space, owner, r.For); err != nil {
			return err
		}
		err = m.join(room, "", r.For)
	case JoinFree:
		err = m.join(room, "", r.For)
	default:
		err = m.join(room, owner, r.For)
	}
	if err != nil {
		return err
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
	if id, err := m.find(local); err == nil {
		return id, nil
	}
	spec["room_alias_name"] = prefix + local
	var out struct {
		RoomID string `json:"room_id"`
	}
	err := m.call("POST", owner, "/createRoom", spec, &out)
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

// join puts who in room; inviter (if any) invites first.
func (m *Mirror) join(room, inviter, who string) error {
	k := room + " " + who
	m.mu.Lock()
	done := m.joined[k]
	m.mu.Unlock()
	if done {
		return nil
	}
	if err := m.user(who); err != nil {
		return err
	}
	if inviter != "" && inviter != who {
		err := m.call("POST", inviter, "/rooms/"+esc1(room)+"/invite",
			map[string]any{"user_id": m.uid(who)}, nil)
		if err != nil && !alreadyIn(err) {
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

// call makes one client-server request, as user `as` (by identity
// assertion) or as the application service itself when as is "".
func (m *Mirror) call(method, as, path string, body, out any) error {
	u := m.base + "/_matrix/client/v3" + path
	if as != "" {
		u += "?user_id=" + url.QueryEscape(m.uid(as))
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
		code, b, err := m.once(method, u, payload)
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
			return fmt.Errorf("%s %s: %d %s", method, path,
				code, bytes.TrimSpace(b))
		}
		m.Sent.Add(1)
		if out != nil {
			return json.Unmarshal(b, out)
		}
		return nil
	}
}

func (m *Mirror) once(method, u string, payload []byte) (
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
	req.Header.Set("Content-Type", "application/json")
	res, err := m.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return res.StatusCode, b, err
}

func esc1(s string) string { return url.PathEscape(s) }
