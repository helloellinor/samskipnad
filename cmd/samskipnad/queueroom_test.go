package main

// A board's queue room (queueroom.go): organizers only, each
// submission posted with its poster, answered by reaction or reply.

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// queueTest is the two-way copy with g12's board open, Kari's own
// account linked, and submissions going to the queue room.
type queueTest struct {
	*twoWay
	subs *Submissions
	app  *App // keeps posters
}

func newQueueTest(t *testing.T) *queueTest {
	x := newTwoWay(t)
	x.links.people["kari"] = link{MXID: "@kari:elsewhere.org"}
	subs, _ := newSubmissions("")
	files, err := newFiles(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	x.m.subs, x.m.files = subs, files
	subs.Listen(x.m.submitted)
	q := &queueTest{twoWay: x, subs: subs, app: &App{files: files}}
	q.group(func(g *Group) { g.Board = true })
	return q
}

// group changes g12 as Kari would on the web.
func (q *queueTest) group(change func(*Group)) {
	var g Group
	q.s.Read(func(st State, _ []Entry) { g = st.Groups["g12"] })
	change(&g)
	if err := q.s.Append("kari", OpGroup, g); err != nil {
		q.t.Fatal(err)
	}
	q.m.idle()
}

// send is Amir sending an event to g12's board, with a poster or not.
func (q *queueTest) send(title string, poster bool) Submission {
	day := time.Now().Add(48 * time.Hour).Format("2006-01-02")
	ev, err := draft("g12", title, day, "19:00", 90, "The library",
		"Bring a poem.", time.Now())
	if err != nil {
		q.t.Fatal(err)
	}
	if poster {
		copies, err := q.app.keepPoster(
			bytes.NewReader(pngOf(800, 1000)))
		if err != nil {
			q.t.Fatal(err)
		}
		for i := range copies {
			copies[i].Title = "Bars of colour."
		}
		ev.Links = copies
	}
	sub := Submission{ID: newID("s", 8), Group: "g12", By: "amir",
		At: time.Now().UTC(), Event: ev, Status: subWaiting}
	if err := q.subs.put(sub); err != nil {
		q.t.Fatal(err)
	}
	q.m.idle()
	return sub
}

// post finds the bot's post of a submission, and its answer if any.
func (q *queueTest) post(id string) (post, answer *fakeEvent) {
	room := q.hs.room(queueAlias("g12"))
	for _, ev := range q.hs.sent(room, "m.room.message") {
		if ev.Sender != "@samskipnad:test" ||
			ev.Content[matrixNS+".submission"] != id {
			continue
		}
		if _, ok := ev.Content[matrixNS+".answer"]; ok {
			answer = &ev
		} else {
			post = &ev
		}
	}
	return post, answer
}

func (q *queueTest) status(id string) Submission {
	s, _ := q.subs.get(id)
	return s
}

func (q *queueTest) count(room string) int {
	return len(q.hs.sent(room, "m.room.message")) +
		len(q.hs.sent(room, "m.reaction"))
}

func TestQueueRoom(t *testing.T) {
	q := newQueueTest(t)
	n := q.logLength()
	sub := q.send("Poetry night", true)
	room := q.hs.room(queueAlias("g12"))
	if room == "" {
		t.Fatal("no queue room")
	}
	// Kari's own account is asked in; Ola's and Nora's are not.
	if !slices.Contains(q.hs.invites, room+" @kari:elsewhere.org") {
		t.Errorf("kari not invited: %v", q.hs.invites)
	}
	for _, inv := range q.hs.invites {
		if strings.HasPrefix(inv, room+" ") &&
			!strings.HasSuffix(inv, " @kari:elsewhere.org") &&
			!strings.Contains(inv, "@samskipnad") {
			t.Errorf("invited to the queue: %s", inv)
		}
	}
	// Not in the Space: members never see it.
	if q.hs.called(`state/m.space.child/`+room) != 0 {
		t.Error("the queue is a child of the group's space")
	}
	// Posted once, as m.image, the event in words as the caption.
	post, _ := q.post(sub.ID)
	if post == nil {
		t.Fatal("not posted")
	}
	c := post.Content
	body, _ := c["body"].(string)
	url, _ := c["url"].(string)
	if c["msgtype"] != "m.image" || !strings.HasPrefix(url, "mxc://") ||
		!strings.Contains(body, "Poetry night") ||
		!strings.Contains(body, "[Poster: Bars of colour.]") ||
		!strings.Contains(body, "Amir (visitor) sent this") {
		t.Errorf("the post: %+v", c)
	}
	if len(q.hs.uploads) != 1 || q.hs.uploads[0] != "image/png" {
		t.Errorf("uploads: %v", q.hs.uploads)
	}
	// Waiting is not in the log, nor anywhere else in Matrix.
	if q.logLength() != n {
		t.Error("the log grew")
	}
	if q.hs.room("e_"+sub.Event.UID) != "" {
		t.Error("an event room for a waiting submission")
	}

	// Ola is no organizer: his ✓ (say he got in) is not taken.
	q.push("t1", q.event(room, "@ola:elsewhere.org", "m.reaction",
		react(post.ID, "✓")))
	if s := q.status(sub.ID); s.Status != subWaiting {
		t.Fatalf("ola answered: %+v", s)
	}
	said := false
	for _, ev := range q.hs.sent(room, "m.room.message") {
		b, _ := ev.Content["body"].(string)
		said = said || strings.HasPrefix(b, "Not taken: Only")
	}
	if !said {
		t.Error("ola is not told why")
	}

	// Kari's ✓ approves: in the log in her name, said under the post.
	q.push("t2", q.event(room, "@kari:elsewhere.org", "m.reaction",
		react(post.ID, "✔️")))
	s := q.status(sub.ID)
	if s.Status != subApproved || s.DecidedBy != "kari" {
		t.Fatalf("after ✓: %+v", s)
	}
	var ev Event
	q.s.Read(func(st State, _ []Entry) { ev = st.Events[sub.Event.UID] })
	if ev.Title != "Poetry night" {
		t.Error("not in the log")
	}
	_, answer := q.post(sub.ID)
	if answer == nil {
		t.Fatal("no answer under the post")
	}
	if b, _ := answer.Content["body"].(string); !strings.HasPrefix(b,
		"Approved by Kari") {
		t.Errorf("answer: %q", b)
	}
	if to := inReplyTo(answer.Content); to != post.ID {
		t.Errorf("the answer replies to %q", to)
	}
	// A second ✓ is nothing.
	before := q.count(room)
	q.push("t3", q.event(room, "@kari:elsewhere.org", "m.reaction",
		react(post.ID, "✅")))
	if q.count(room) != before {
		t.Error("said something about a second ✓")
	}

	// A reply "decline: why" declines, with the reason; the bot marks
	// the reply ✅.
	two := q.send("Board games", false)
	post2, _ := q.post(two.ID)
	if post2 == nil || post2.Content["msgtype"] != "m.text" {
		t.Fatalf("without a poster: %+v", post2)
	}
	reply := q.event(room, "@kari:elsewhere.org", "m.room.message",
		replyTo(post2.ID, "Decline: clashes with the match"))
	q.push("t4", reply)
	s = q.status(two.ID)
	if s.Status != subDeclined || s.Reason != "clashes with the match" {
		t.Fatalf("after decline: %+v", s)
	}
	marked := false
	for _, r := range q.hs.sent(room, "m.reaction") {
		rel, _ := r.Content["m.relates_to"].(map[string]any)
		marked = marked || rel["event_id"] == reply.EventID
	}
	if !marked {
		t.Error("the reply is not marked ✅")
	}
	_, answer = q.post(two.ID)
	if answer == nil || answer.Content["body"] !=
		"Declined by Kari (coach). Why: clashes with the match" {
		t.Errorf("decline answer: %+v", answer)
	}

	// Talk in the room is talk.
	three := q.send("Quiz", false)
	post3, _ := q.post(three.ID)
	q.push("t5", q.event(room, "@kari:elsewhere.org", "m.room.message",
		replyTo(post3.ID, "Looks fine, but who is hosting?")))
	if q.status(three.ID).Status != subWaiting {
		t.Error("talk answered")
	}
	// Answered on the web: said in the room as well.
	err := q.subs.decide(q.s, three.ID, "kari", "approve", "")
	if err != nil {
		t.Fatal(err)
	}
	q.m.idle()
	if _, a := q.post(three.ID); a == nil {
		t.Error("a web answer is not said in the room")
	}

	// A restart says nothing twice.
	before = q.count(room)
	m2 := q.mirror(q.m.base)
	m2.subs, m2.files = q.subs, q.m.files
	q.s.Listen(m2.Send)
	m2.idle()
	for _, sub := range q.subs.list(func(Submission) bool {
		return true
	}) {
		m2.submitted(sub)
	}
	m2.idle()
	if q.count(room) != before {
		t.Errorf("after a restart: %d said, was %d", q.count(room),
			before)
	}
}

// The room follows the organizers: a new one's account is asked in,
// a former one's taken out.
func TestQueueRoomFollowsOrganizers(t *testing.T) {
	q := newQueueTest(t)
	q.send("Poetry night", false)
	room := q.hs.room(queueAlias("g12"))
	q.links.people["ingrid"] = link{MXID: "@ingrid:elsewhere.org"}
	q.group(func(g *Group) {
		g.Organizers = []string{"kari", "ingrid"}
	})
	if !slices.Contains(q.hs.invites, room+" @ingrid:elsewhere.org") {
		t.Errorf("ingrid not invited: %v", q.hs.invites)
	}
	q.group(func(g *Group) { g.Organizers = []string{"ingrid"} })
	var was struct{ Membership string }
	q.hs.mu.Lock()
	json.Unmarshal(q.hs.state[room+" m.room.member @kari:elsewhere.org"],
		&was)
	q.hs.mu.Unlock()
	if was.Membership != "leave" {
		t.Errorf("kari, no longer an organizer: %q", was.Membership)
	}
}

func TestVerdictOf(t *testing.T) {
	for in, want := range map[string][2]string{
		"approve":                  {"approve", ""},
		"Approved!":                {"approve", ""},
		"✅":                        {"approve", ""},
		"decline":                  {"decline", ""},
		"Decline: too late":        {"decline", "too late"},
		"decline - clashes":        {"decline", "clashes"},
		"no idea who is driving":   {"", ""},
		"declined\nnot this week":  {"decline", "not this week"},
		"approve it, looks lovely": {"approve", ""},
	} {
		a, r := verdictOf(in)
		if a != want[0] || r != want[1] {
			t.Errorf("verdictOf(%q) = %q, %q", in, a, r)
		}
	}
}

func inReplyTo(c map[string]any) string {
	rel, _ := c["m.relates_to"].(map[string]any)
	irt, _ := rel["m.in_reply_to"].(map[string]any)
	s, _ := irt["event_id"].(string)
	return s
}
