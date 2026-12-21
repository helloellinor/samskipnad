package main

// Three readings of the same state. None of them owns the data; each is
// a translation of the log into a protocol other software already
// speaks.
//
//   iCalendar    every phone's calendar, today, with no app
//   ActivityPub  the public face: an open timetable people can follow
//   Matrix       the private core: the log itself, replicated

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
)

const day = 24 * time.Hour

// ---------- iCalendar (RFC 5545) ----------

type ics struct{ b strings.Builder }

func (c *ics) w(s string) { c.b.WriteString(fold(s)) }

func (c *ics) open(name string) {
	c.w("BEGIN:VCALENDAR")
	c.w("VERSION:2.0")
	c.w("PRODID:-//samskipnad//protocol demo//EN")
	c.w("X-WR-CALNAME:" + esc(name))
}

func (c *ics) about(ev Event, base string) {
	c.w("SUMMARY:" + esc(ev.Title))
	words := strings.Join(nonEmpty(ev.Location, ev.Address), ", ")
	if words != "" {
		c.w("LOCATION:" + esc(words))
	}
	// GEO is "lat;lon", a semicolon where geo: has a comma.
	if lat, lon, ok := parseGeo(ev.Coordinates); ok {
		c.w("GEO:" + deg(lat) + ";" + deg(lon))
	}
	if ev.Description != "" {
		c.w("DESCRIPTION:" + esc(ev.Description))
	}
	for _, l := range ev.Links {
		if l.Rel == relPoster {
			continue
		}
		c.w("ATTACH;FMTTYPE=" + l.ContentType + ":" + base + l.Href)
	}
	// The poster, as RFC 7986 has it. A calendar fetches it without
	// a cookie, so only a public event's: a private one's would not
	// open. iCalendar has no place for its words.
	if p, ok := posterOf(ev); ok && ev.Privacy == "public" {
		c.w("IMAGE;VALUE=URI;DISPLAY=GRAPHIC;FMTTYPE=" + p.Type +
			":" + base + p.Src)
	}
	if ev.Status == "cancelled" {
		c.w("STATUS:CANCELLED")
	} else {
		c.w("STATUS:CONFIRMED")
	}
}

// groupICS is a group's public timetable. A repeating event is one
// VEVENT with an RRULE, the way JSCalendar holds it too.
func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// eventICS is one occurrence, to put in any calendar by hand.
func eventICS(o Occurrence, base string) string {
	var c ics
	ev := o.Event
	c.open(ev.Title)
	c.w("BEGIN:VEVENT")
	c.w("UID:" + o.Key() + "@" + ev.Group)
	c.w("DTSTAMP:" + utc(time.Now()))
	c.w(local("DTSTART", o.Start, ev.TimeZone))
	c.w(local("DTEND", o.End, ev.TimeZone))
	c.about(ev, base)
	c.w("END:VEVENT")
	c.w("END:VCALENDAR")
	return c.b.String()
}

// With private, the group's private events are in it too: the
// members' feed, behind a secret link (feeds.go).
func groupICS(st State, gid, base string, private bool) string {
	var c ics
	c.open(st.Groups[gid].Name)
	for _, ev := range sortedEvents(st) {
		if ev.Group != gid || ev.Privacy != "public" && !private {
			continue
		}
		start, end, err := ev.Times()
		if err != nil {
			continue
		}
		c.w("BEGIN:VEVENT")
		c.w("UID:" + ev.UID + "@" + gid)
		c.w("DTSTAMP:" + utc(time.Now()))
		c.w(local("DTSTART", start, ev.TimeZone))
		c.w(local("DTEND", end, ev.TimeZone))
		for _, rr := range ev.RecurrenceRules {
			c.w(fmt.Sprintf("RRULE:FREQ=WEEKLY;COUNT=%d", rr.Count))
		}
		c.about(ev, base)
		c.w("END:VEVENT")
	}
	c.w("END:VCALENDAR")
	return c.b.String()
}

// personalICS is one person's calendar across every group they are
// in, with their children's events too: what a parent subscribes to.
// Only occurrences the person (or child) is on, eight weeks ahead.
func personalICS(st State, who, base string, from time.Time) string {
	var c ics
	c.open(st.People[who].Name)
	people := append([]string{who}, st.Children(who)...)
	to := from.Add(8 * 7 * day)
	for _, ev := range sortedEvents(st) {
		for _, o := range ev.Between(from, to) {
			var mine []Line
			for _, l := range st.Roster(o) {
				if slices.Contains(people, l.Person.ID) {
					mine = append(mine, l)
				}
			}
			if len(mine) == 0 {
				continue
			}
			c.w("BEGIN:VEVENT")
			c.w("UID:" + o.Key() + "@" + ev.Group)
			c.w("DTSTAMP:" + utc(time.Now()))
			c.w(local("DTSTART", o.Start, ev.TimeZone))
			c.w(local("DTEND", o.End, ev.TimeZone))
			c.about(ev, base)
			for _, l := range mine {
				c.w(attendee(l, base))
			}
			c.w("END:VEVENT")
		}
	}
	c.w("END:VCALENDAR")
	return c.b.String()
}

// local writes a wall-clock time with its zone, so a weekly class
// stays at 07:00 when summer time starts. RFC 5545 wants a VTIMEZONE
// block for the TZID; calendars accept IANA names without one, and
// this sketch leans on that.
func local(prop string, t time.Time, tz string) string {
	return prop + ";TZID=" + tz + ":" + t.Format("20060102T150405")
}

func attendee(l Line, base string) string {
	return fmt.Sprintf("ATTENDEE;CN=%s;PARTSTAT=%s:%s",
		param(l.Person.Name), partstat(l.Shown),
		base+"/people/"+l.Person.ID)
}

// partstat: iCalendar has no "waiting", so a place in line is
// TENTATIVE there. Lossy, and said so in the README.
func partstat(s string) string {
	if s == "waiting" {
		return "TENTATIVE"
	}
	return strings.ToUpper(s)
}

func utc(t time.Time) string { return t.UTC().Format("20060102T150405Z") }

func esc(s string) string {
	r := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\n", `\n`)
	return r.Replace(s)
}

func param(s string) string {
	if strings.ContainsAny(s, ";:,") {
		return `"` + strings.ReplaceAll(s, `"`, "") + `"`
	}
	return s
}

// fold breaks lines at 75 octets, as RFC 5545 §3.1 asks, without
// cutting a UTF-8 character in half.
func fold(line string) string {
	var b strings.Builder
	n := 0
	for _, r := range line {
		size := len(string(r))
		if n+size > 75 {
			b.WriteString("\r\n ")
			n = 1
		}
		b.WriteRune(r)
		n += size
	}
	b.WriteString("\r\n")
	return b.String()
}

// ---------- ActivityPub (+ FEP-8a8e for events) ----------

// Each group is a Group actor. Its outbox holds a Create for every
// public occurrence in the next four weeks; ActivityPub has no settled
// way to say "every Thursday", so each week is its own Event. Private
// events and every name stay home.

const asContext = "https://www.w3.org/ns/activitystreams"

func apActor(st State, gid, base string) map[string]any {
	g := st.Groups[gid]
	id := base + "/ap/g/" + gid
	a := map[string]any{
		"@context":          asContext,
		"type":              "Group",
		"id":                id,
		"preferredUsername": gid,
		"name":              g.Name,
		"inbox":             id + "/inbox",
		"outbox":            id + "/outbox",
		"upcomingEvents":    id + "/outbox",
	}
	if g.Description != "" {
		a["summary"] = g.Description
	}
	return a
}

func apEvent(o Occurrence, base string) map[string]any {
	ev := o.Event
	status := "EventScheduled"
	if ev.Status == "cancelled" {
		status = "EventCancelled"
	}
	obj := map[string]any{
		"type":         "Event",
		"id":           base + "/ap/events/" + o.Key(),
		"attributedTo": base + "/ap/g/" + ev.Group,
		"name":         ev.Title,
		"startTime":    o.Start.Format(time.RFC3339),
		"endTime":      o.End.Format(time.RFC3339),
		"timezone":     ev.TimeZone,
		"eventStatus":  status,
		"joinMode":     ev.JoinMode,
		"to":           []string{asContext + "#Public"},
	}
	// A Place as ActivityStreams has it: a name, the address in
	// schema.org's words (Mobilizon and Gancio read it), the pin.
	p := placeOf(ev)
	if p.Any() {
		loc := map[string]any{"type": "Place", "name": p.Name}
		if p.Address != "" {
			loc["address"] = p.Address
		}
		if lat, lon, ok := parseGeo(ev.Coordinates); ok {
			loc["latitude"], loc["longitude"] = lat, lon
		}
		obj["location"] = loc
	}
	var papers []any
	for _, l := range ev.Links {
		if l.Rel == relPoster {
			continue
		}
		papers = append(papers, map[string]any{
			"type": "Document", "name": l.Title,
			"mediaType": l.ContentType, "url": base + l.Href})
	}
	if papers != nil {
		obj["attachment"] = papers
	}
	// The poster as an Image, its words as name: Mastodon shows
	// that as the picture's description.
	if p, ok := posterOf(ev); ok {
		obj["image"] = map[string]any{
			"type": "Image", "url": base + p.Src, "name": p.Alt,
			"mediaType": p.Type,
			"width":     p.Width, "height": p.Height}
	}
	if ev.Description != "" {
		obj["content"] = ev.Description
	}
	if ev.MaxAttendees > 0 {
		obj["maximumAttendeeCapacity"] = ev.MaxAttendees
	}
	return obj
}

func apOutbox(st State, gid, base string, from time.Time) map[string]any {
	var items []any
	for _, ev := range sortedEvents(st) {
		if ev.Group != gid || ev.Privacy != "public" {
			continue
		}
		for _, o := range ev.Between(from, from.Add(28*day)) {
			obj := apEvent(o, base)
			items = append(items, map[string]any{
				"type":   "Create",
				"id":     obj["id"].(string) + "#create",
				"actor":  base + "/ap/g/" + gid,
				"object": obj,
			})
		}
	}
	return map[string]any{
		"@context":     asContext,
		"type":         "OrderedCollection",
		"id":           base + "/ap/g/" + gid + "/outbox",
		"totalItems":   len(items),
		"orderedItems": items,
	}
}

// findOccurrence reads "uid" or "uid/recurrenceId".
func findOccurrence(st State, key string) (Occurrence, bool) {
	uid, rid, _ := strings.Cut(key, "/")
	return st.Events[uid].occurrence(rid)
}

func webfinger(gid, host, base string) map[string]any {
	return map[string]any{
		"subject": "acct:" + gid + "@" + host,
		"links": []any{map[string]any{
			"rel":  "self",
			"type": "application/activity+json",
			"href": base + "/ap/g/" + gid,
		}},
	}
}

// ---------- Matrix (dry run) ----------

// matrixNS is the prefix of Samskipnad's own Matrix event types. The
// spec asks for a reverse-domain name the project owns; this is the
// homeserver's own name, samskipnad.tail3b07b9.ts.net, turned round.
// Types are read by every client that ever sees them, so it stays
// even if Samskipnad later gets a domain of its own.
const matrixNS = "net.ts.tail3b07b9.samskipnad"

func mxid(id string) string { return "@" + id + ":example.org" }

// MatrixEvent is what one log entry becomes when the log lives in
// rooms. Nothing is sent: this is a dry run, the same habit as
// hent-timeplan in kjernekraft. Refused is set when a homeserver
// would refuse the event as written.
type MatrixEvent struct {
	Seq      int    `json:"seq"`
	Room     string `json:"room"`
	Sender   string `json:"sender"`
	Type     string `json:"type"`
	StateKey string `json:"state_key"`
	Content  any    `json:"content"`
	Refused  string `json:"refused,omitempty"`
}

const refusedProxy = "state_key starts with @ and is not the " +
	"sender: a parent cannot write a child's key (room auth rules)"

// joinRule maps joinMode onto Matrix join rules. It fits closely:
// Matrix's "restricted" means "members of this space may join", which
// is exactly a studio class.
func joinRule(mode, space string) map[string]any {
	switch mode {
	case JoinFree:
		return map[string]any{"join_rule": "public"}
	case JoinRestricted:
		return map[string]any{
			"join_rule": "restricted",
			"allow": []any{map[string]any{
				"type": "m.room_membership", "room_id": space}},
		}
	default:
		return map[string]any{"join_rule": "invite"}
	}
}

type matrixOut struct{ events []MatrixEvent }

func (m *matrixOut) add(e Entry, rm, typ, key string, c any) *MatrixEvent {
	m.events = append(m.events, MatrixEvent{
		Seq: e.Seq, Room: rm, Sender: mxid(e.By),
		Type: typ, StateKey: key, Content: c,
	})
	return &m.events[len(m.events)-1]
}

func space(gid string) string { return "!" + gid + ":example.org" }
func room(uid string) string  { return "!" + uid + ":example.org" }

// power gives organizers 50; extra lowers single event types.
func power(g Group, extra map[string]int) map[string]any {
	users := map[string]int{}
	for _, o := range g.Organizers {
		users[mxid(o)] = 50
	}
	return map[string]any{
		"users": users, "state_default": 50, "events": extra}
}

// The layout: each group is a Space; each event (a series counts as
// one) is a room inside it. A room per event gives each event its own
// chat, as Spond does, and lets an RSVP be a state event keyed by the
// person's own Matrix ID, which the homeserver protects for free.
func matrixDryRun(st State, log []Entry) []MatrixEvent {
	var m matrixOut
	seen := map[string]bool{}
	// One state key holds every week of a series; see README.
	weeks := map[string]map[string]string{}
	rsvpType := matrixNS + ".rsvp"
	empty := map[string]any{}
	for _, e := range log {
		switch e.Op {
		case OpPerson:
			// A person is a Matrix account on any server; the
			// account's owner sets its name. Nothing to send.
		case OpGroup:
			var g Group
			json.Unmarshal(e.Data, &g)
			sp := space(g.ID)
			if !seen[sp] {
				seen[sp] = true
				m.add(e, sp, "m.room.create", "",
					map[string]any{"type": "m.space"})
			}
			m.add(e, sp, "m.room.name", "",
				map[string]any{"name": g.Name})
			m.add(e, sp, "m.room.power_levels", "", power(g, nil))
			for _, id := range g.Members {
				m.add(e, sp, "m.room.member", mxid(id),
					map[string]any{"membership": "invite"})
				gs := st.People[id].Guardians
				if len(gs) == 0 {
					continue
				}
				var ids []string
				for _, g := range gs {
					ids = append(ids, mxid(g))
				}
				// Key without "@": only power 50 may set it.
				m.add(e, sp, matrixNS+".guardians", id,
					map[string]any{"guardians": ids})
			}
		case OpJoin:
			var j Join
			json.Unmarshal(e.Data, &j)
			joined := map[string]any{"membership": "join"}
			m.add(e, space(j.Group), "m.room.member",
				mxid(j.Person), joined)
		case OpEvent:
			var ev Event
			json.Unmarshal(e.Data, &ev)
			r, sp := room(ev.UID), space(ev.Group)
			if !seen[r] {
				seen[r] = true
				g := st.Groups[ev.Group]
				open := map[string]int{rsvpType: 0}
				m.add(e, r, "m.room.create", "", empty)
				m.add(e, r, "m.room.power_levels", "",
					power(g, open))
				m.add(e, r, "m.space.parent", sp,
					map[string]any{"canonical": true})
				m.add(e, sp, "m.space.child", r, empty)
			}
			m.add(e, r, "m.room.join_rules", "",
				joinRule(ev.JoinMode, sp))
			jc := map[string]any{"@type": "Event"}
			b, _ := json.Marshal(ev)
			json.Unmarshal(b, &jc)
			m.add(e, r, matrixNS+".event", "", jc)
		case OpRSVP:
			var v RSVP
			json.Unmarshal(e.Data, &v)
			r, key := room(v.Event), mxid(v.For)
			c := map[string]any{}
			if v.RecurrenceID == "" {
				c["participationStatus"] = v.Status
			} else {
				k := r + key
				if weeks[k] == nil {
					weeks[k] = map[string]string{}
				}
				weeks[k][v.RecurrenceID] = v.Status
				c["recurrenceOverrides"] = maps.Clone(weeks[k])
			}
			me := m.add(e, r, rsvpType, key, c)
			if v.For != e.By {
				me.Refused = refusedProxy
			}
		case OpMessage:
			var v Message
			json.Unmarshal(e.Data, &v)
			if v.Matrix != "" {
				continue // written in Matrix; it is there
			}
			rm := room(v.Event)
			if v.Event == "" {
				rm = "!" + chatAlias(v.Group) + ":example.org"
			}
			m.add(e, rm, "m.room.message", "", map[string]any{
				"msgtype": "m.text", "body": v.Body,
				matrixNS + ".entry": e.Seq})
		case OpRequest:
			var p PaymentRequest
			json.Unmarshal(e.Data, &p)
			m.add(e, space(p.Group), matrixNS+".payment.request",
				p.ID, p)
		case OpSettle:
			var s Settle
			json.Unmarshal(e.Data, &s)
			gid := st.Requests[s.Request].Group
			m.add(e, space(gid), matrixNS+".payment.settled",
				s.Request+"/"+s.For, s)
		}
	}
	return m.events
}

// ---------- helpers ----------

func sortedEvents(st State) []Event {
	var evs []Event
	for _, ev := range st.Events {
		evs = append(evs, ev)
	}
	sort.Slice(evs, func(i, j int) bool {
		return evs[i].Start < evs[j].Start
	})
	return evs
}

func baseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
