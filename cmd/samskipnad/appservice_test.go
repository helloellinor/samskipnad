package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// Only the homeserver, holding hs_token, may push transactions.
func TestTransactionsNeedHsToken(t *testing.T) {
	m := newMirror("", "test", NewStore())
	m.hsToken = "secret"
	mux := http.NewServeMux()
	m.appRoutes(mux)
	for _, c := range []struct {
		auth string
		want int
	}{
		{"Bearer secret", 200},
		{"Bearer wrong", 403},
		{"", 403},
	} {
		r := httptest.NewRequest("PUT",
			"/_matrix/app/v1/transactions/1",
			strings.NewReader(`{"events":[]}`))
		if c.auth != "" {
			r.Header.Set("Authorization", c.auth)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%q: got %d, want %d", c.auth, w.Code, c.want)
		}
	}
}

// ---------- a homeserver, small enough to read ----------

// fakeHS answers the client-server calls the mirror makes, keeps each
// room's timeline, and remembers every call. It does not keep
// transaction ids, as a homeserver that restarted would not: the
// mirror must not say anything twice on its own.
//
// It refuses what Zendrite refuses: inviting someone who is in, and
// joining again a room with the "restricted" rule (the join is
// checked against the rule, which the bot does not meet).
type fakeHS struct {
	mu      sync.Mutex
	n       int
	aliases map[string]string // #alias -> !room
	rooms   map[string][]fakeEvent
	state   map[string]json.RawMessage // room type key -> content
	joined  map[string]bool            // room user
	calls   []string
	invites []string // room user, for every invite asked for
	uploads []string // content type, for every upload
}

type fakeEvent struct {
	ID      string         `json:"event_id"`
	Sender  string         `json:"sender"`
	Type    string         `json:"type"`
	Content map[string]any `json:"content"`
}

// Zendrite's words for the two refusals.
const (
	inAlready  = "user is already joined to room"
	notInSpace = "You are not joined to any matching rooms."
)

func newFakeHS() *fakeHS {
	return &fakeHS{aliases: map[string]string{},
		rooms:  map[string][]fakeEvent{},
		state:  map[string]json.RawMessage{},
		joined: map[string]bool{}}
}

func (f *fakeHS) ServeHTTP(w W, r R) {
	f.mu.Lock()
	defer f.mu.Unlock()
	user := r.URL.Query().Get("user_id")
	if user == "" {
		user = "@samskipnad:test"
	}
	var parts []string
	for p := range strings.SplitSeq(strings.TrimPrefix(
		r.URL.EscapedPath(), "/_matrix/client/v3/"), "/") {
		u, _ := url.PathUnescape(p)
		parts = append(parts, u)
	}
	f.calls = append(f.calls, r.Method+" "+strings.Join(parts, "/")+
		" "+user)
	body, _ := io.ReadAll(r.Body)
	ok := func(v any) { json.NewEncoder(w).Encode(v) }
	notFound := func() {
		w.WriteHeader(404)
		ok(map[string]string{"errcode": "M_NOT_FOUND"})
	}
	no := func(why string) {
		w.WriteHeader(403)
		ok(map[string]string{"errcode": "M_FORBIDDEN", "error": why})
	}
	newID := func(p string) string {
		f.n++
		return fmt.Sprintf("%s%d:test", p, f.n)
	}
	switch {
	case r.URL.Path == "/_matrix/media/v3/upload":
		f.uploads = append(f.uploads, r.Header.Get("Content-Type"))
		ok(map[string]string{"content_uri": newID("mxc://test/m")})
	case parts[0] == "directory":
		id, found := f.aliases[parts[2]]
		if !found {
			notFound()
			return
		}
		ok(map[string]string{"room_id": id})
	case parts[0] == "createRoom":
		var spec struct {
			Alias string `json:"room_alias_name"`
			Name  string `json:"name"`
			Topic string `json:"topic"`
		}
		json.Unmarshal(body, &spec)
		id := newID("!r")
		f.state[id+" m.room.name "], _ = json.Marshal(
			map[string]string{"name": spec.Name})
		f.state[id+" m.room.topic "], _ = json.Marshal(
			map[string]string{"topic": spec.Topic})
		if spec.Alias != "" {
			f.aliases["#"+spec.Alias+":test"] = id
		}
		f.rooms[id] = nil
		f.member(id, user, "join")
		ok(map[string]string{"room_id": id})
	case parts[0] == "rooms" && len(parts) >= 3:
		room := parts[1]
		switch parts[2] {
		case "send":
			var c map[string]any
			json.Unmarshal(body, &c)
			ev := fakeEvent{newID("$e"), user, parts[3], c}
			f.rooms[room] = append(f.rooms[room], ev)
			ok(map[string]string{"event_id": ev.ID})
		case "state":
			k := room + " " + strings.Join(parts[3:], " ")
			if r.Method == "GET" {
				if c, found := f.state[k]; found {
					w.Write(c)
					return
				}
				notFound()
				return
			}
			f.state[k] = body
			ok(map[string]string{"event_id": newID("$s")})
		case "messages":
			var chunk []fakeEvent
			tl := f.rooms[room]
			for i := len(tl) - 1; i >= 0; i-- {
				if tl[i].Type == "m.room.message" {
					chunk = append(chunk, tl[i])
				}
			}
			ok(map[string]any{"chunk": chunk})
		case "event":
			for _, ev := range f.rooms[room] {
				if ev.ID == parts[3] {
					ok(ev)
					return
				}
			}
			notFound()
		case "invite":
			var who struct {
				User string `json:"user_id"`
			}
			json.Unmarshal(body, &who)
			f.invites = append(f.invites, room+" "+who.User)
			if f.joined[room+" "+who.User] {
				no(inAlready)
				return
			}
			f.member(room, who.User, "invite")
			ok(map[string]any{})
		case "members":
			type member struct {
				User    string          `json:"state_key"`
				Content json.RawMessage `json:"content"`
			}
			var chunk []member
			for k, c := range f.state {
				u, found := strings.CutPrefix(k,
					room+" m.room.member ")
				if found {
					chunk = append(chunk, member{u, c})
				}
			}
			ok(map[string]any{"chunk": chunk})
		case "kick":
			var who struct {
				User string `json:"user_id"`
			}
			json.Unmarshal(body, &who)
			f.member(room, who.User, "leave")
			ok(map[string]any{})
		case "leave":
			f.member(room, user, "leave")
			ok(map[string]any{})
		case "join":
			var rule struct {
				Rule  string `json:"join_rule"`
				Allow []struct {
					Room string `json:"room_id"`
				} `json:"allow"`
			}
			json.Unmarshal(f.state[room+" m.room.join_rules "],
				&rule)
			if f.joined[room+" "+user] &&
				rule.Rule == "restricted" &&
				!f.joined[rule.Allow[0].Room+" "+user] {
				no(notInSpace)
				return
			}
			f.member(room, user, "join")
			ok(map[string]any{})
		default:
			ok(map[string]any{})
		}
	default: // register, profile
		ok(map[string]any{})
	}
}

// member sets someone's membership of a room, as state and in the
// joined set. The caller holds f.mu.
func (f *fakeHS) member(room, user, m string) {
	f.joined[room+" "+user] = m == "join"
	f.state[room+" m.room.member "+user] = json.RawMessage(
		`{"membership":"` + m + `"}`)
}

// leave is someone leaving a room in their own client.
func (f *fakeHS) leave(room, user string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.member(room, user, "leave")
}

// sent lists the timeline events of one type in a room.
func (f *fakeHS) sent(room, typ string) []fakeEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeEvent
	for _, ev := range f.rooms[room] {
		if ev.Type == typ {
			out = append(out, ev)
		}
	}
	return out
}

func (f *fakeHS) room(alias string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.aliases["#"+prefix+alias+":test"]
}

func (f *fakeHS) called(pattern string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	re := regexp.MustCompile(pattern)
	n := 0
	for _, c := range f.calls {
		if re.MatchString(c) {
			n++
		}
	}
	return n
}

// ---------- the two-way copy ----------

type twoWay struct {
	t     *testing.T
	s     *Store
	hs    *fakeHS
	m     *Mirror
	links *Links
	mux   *http.ServeMux
	txn   int
}

// newTwoWay seeds the demo, links Ola's and Nora's own accounts, and
// copies the whole log to a fake homeserver.
func newTwoWay(t *testing.T) *twoWay {
	s := NewStore()
	if err := seed(s); err != nil {
		t.Fatal(err)
	}
	hs := newFakeHS()
	srv := httptest.NewServer(hs)
	t.Cleanup(srv.Close)
	links, _ := newLinks("")
	links.people["ola"] = link{MXID: "@ola:elsewhere.org"}
	links.people["nora"] = link{MXID: "@nora:elsewhere.org"}
	x := &twoWay{t: t, s: s, hs: hs, links: links}
	x.m = x.mirror(srv.URL)
	s.Listen(x.m.Send)
	x.m.idle()
	x.tick(x.m)
	if n := x.m.Failed.Load(); n != 0 {
		t.Fatalf("%d entries failed: %s", n, x.m.LastError())
	}
	return x
}

// tick runs the scheduler once through a mirror, at its clock, and
// waits for the mirror.
func (x *twoWay) tick(m *Mirror) {
	sc := newSchedule(x.s, m, nil)
	sc.now = m.now
	sc.Step()
	m.idle()
}

func (x *twoWay) mirror(base string) *Mirror {
	m := newMirror(base, "test", x.s)
	m.hsToken = "hs"
	m.links = x.links
	x.mux = http.NewServeMux()
	m.appRoutes(x.mux)
	return m
}

// push sends events to the mirror as one transaction, the way
// Zendrite does, and waits for the mirror to finish what follows.
func (x *twoWay) push(txn string, evs ...mxEvent) int {
	b, _ := json.Marshal(map[string]any{"events": evs})
	r := httptest.NewRequest("PUT",
		"/_matrix/app/v1/transactions/"+txn,
		strings.NewReader(string(b)))
	r.Header.Set("Authorization", "Bearer hs")
	w := httptest.NewRecorder()
	x.mux.ServeHTTP(w, r)
	x.m.idle()
	return w.Code
}

// event makes a Matrix event as a client would send it.
func (x *twoWay) event(room, sender, typ string, content any) mxEvent {
	x.txn++
	c, _ := json.Marshal(content)
	return mxEvent{Type: typ, RoomID: room, Sender: sender,
		EventID: fmt.Sprintf("$in%d:elsewhere.org", x.txn), Content: c}
}

func (x *twoWay) logLength() (n int) {
	x.s.Read(func(_ State, l []Entry) { n = len(l) })
	return n
}

func (x *twoWay) chat(gid, uid string) (out []Said) {
	x.s.Read(func(st State, _ []Entry) {
		out = st.Chat[chatKey(gid, uid)]
	})
	return out
}

func (x *twoWay) reply(occ, who string) Reply {
	var r Reply
	x.s.Read(func(st State, _ []Entry) {
		uid, rid, _ := strings.Cut(occ, "/")
		r = st.Replies[occKey(uid, rid)][who]
	})
	return r
}

// question finds the bot's question in a room, and the sitting it is
// about.
func (x *twoWay) question(room string) (id, occ string) {
	for _, ev := range x.hs.sent(room, "m.room.message") {
		k, _ := ev.Content[matrixNS+".occurrence"].(string)
		if ev.Sender == "@samskipnad:test" && k != "" {
			return ev.ID, k
		}
	}
	x.t.Fatalf("no question in %s", room)
	return "", ""
}

func text(body string) map[string]any {
	return map[string]any{"msgtype": "m.text", "body": body}
}

func replyTo(id, body string) map[string]any {
	return map[string]any{"msgtype": "m.text",
		"body": "> <@samskipnad:test> Away match…\n\n" + body,
		"m.relates_to": map[string]any{
			"m.in_reply_to": map[string]any{"event_id": id}}}
}

func react(id, key string) map[string]any {
	return map[string]any{"m.relates_to": map[string]any{
		"rel_type": "m.annotation", "event_id": id, "key": key}}
}

// What a linked member writes in an event's room is the event's chat,
// under their name; it is not sent back to Matrix.
func TestInboundMessage(t *testing.T) {
	x := newTwoWay(t)
	room := x.hs.room("e_match")
	msg := x.event(room, "@ola:elsewhere.org", "m.room.message",
		text("Who drives on Saturday?"))
	if code := x.push("t1", msg); code != 200 {
		t.Fatalf("transaction: %d", code)
	}
	said := x.chat("g12", "match")
	if len(said) != 1 || said[0].By != "ola" ||
		said[0].Body != "Who drives on Saturday?" ||
		said[0].Matrix == "" {
		t.Fatalf("chat = %+v", said)
	}
	// No echo: the mirror does not say it again as Ola's puppet.
	if n := x.hs.called(`send/m.room.message/.* @samskipnad_ola:`); n != 0 {
		t.Errorf("sent back to Matrix %d times", n)
	}
	// The group's own chat room works the same way.
	gchat := x.hs.room("g_g12_chat")
	x.push("t2", x.event(gchat, "@nora:elsewhere.org",
		"m.room.message", text("Kit wash rota is up.")))
	if said := x.chat("g12", ""); len(said) != 1 || said[0].By != "nora" {
		t.Errorf("group chat = %+v", said)
	}
	// Pictures and edits wait for later; the Space is no chat.
	n := x.logLength()
	x.push("t3",
		x.event(room, "@ola:elsewhere.org", "m.room.message",
			map[string]any{"msgtype": "m.image", "body": "x.jpg"}),
		x.event(x.hs.room("g_g12"), "@ola:elsewhere.org",
			"m.room.message", text("in the space")))
	if x.logLength() != n {
		t.Error("a picture or a space message came into the log")
	}
}

// A reply to the bot's question answers it; names pick children; a
// reaction answers too; the bot marks a reply it took with ✅.
func TestInboundRSVP(t *testing.T) {
	x := newTwoWay(t)
	room := x.hs.room("e_match")
	q, occ := x.question(room)
	if occ != "match" {
		t.Fatalf("question about %q", occ)
	}

	// 👎 with no name: Ola does not play, so both his children.
	x.push("t1", x.event(room, "@ola:elsewhere.org", "m.reaction",
		react(q, "👎🏽")))
	for _, kid := range []string{"emil", "aksel"} {
		if r := x.reply(occ, kid); r.Status != "declined" {
			t.Errorf("%s after 👎: %+v", kid, r)
		}
	}

	// "Yes Emil": Emil only.
	x.push("t2", x.event(room, "@ola:elsewhere.org",
		"m.room.message", replyTo(q, "Yes Emil!")))
	if r := x.reply(occ, "emil"); r.Status != "accepted" || r.By != "ola" {
		t.Errorf("emil: %+v", r)
	}
	if r := x.reply(occ, "aksel"); r.Status != "declined" {
		t.Errorf("aksel answered too: %+v", r)
	}
	marks := x.hs.sent(room, "m.reaction")
	if len(marks) != 1 || marks[0].Sender != "@samskipnad:test" {
		t.Errorf("bot's marks: %+v", marks)
	}
	if len(x.chat("g12", "match")) != 0 {
		t.Error("an answer went into the chat as well")
	}

	// A long reply is talk, not an answer.
	long := replyTo(q, "no idea who is driving, anyone?")
	x.push("t3", x.event(room, "@ola:elsewhere.org",
		"m.room.message", long))
	if len(x.chat("g12", "match")) != 1 {
		t.Error("a long reply was not taken as chat")
	}

	// A weekly event: the question names its week.
	troom := x.hs.room("e_training")
	tq, tocc := x.question(troom)
	if !strings.HasPrefix(tocc, "training/") {
		t.Fatalf("training question about %q", tocc)
	}
	x.push("t4", x.event(troom, "@nora:elsewhere.org",
		"m.room.message", replyTo(tq, "ja liv og sofie")))
	for _, kid := range []string{"liv", "sofie"} {
		if r := x.reply(tocc, kid); r.Status != "accepted" {
			t.Errorf("%s at training: %+v", kid, r)
		}
	}

	// A refusal is answered by the bot, and nothing is written.
	vroom := x.hs.room("e_vinyasa")
	vq, vocc := x.question(vroom)
	n := x.logLength()
	x.push("t5", x.event(vroom, "@nora:elsewhere.org",
		"m.room.message", replyTo(vq, "maybe")))
	if x.logLength() != n || x.reply(vocc, "nora").Status != "accepted" {
		t.Error("maybe taken for a booking")
	}
	notes := x.hs.sent(vroom, "m.room.message")
	last := notes[len(notes)-1]
	if last.Content["msgtype"] != "m.notice" ||
		!strings.Contains(last.Content["body"].(string), "Not taken") {
		t.Errorf("no word from the bot: %+v", last)
	}
}

// Strangers, and members whose account nobody linked, change nothing;
// nor does a linked account where its person has no business.
func TestInboundUnknownSenders(t *testing.T) {
	x := newTwoWay(t)
	room := x.hs.room("e_match")
	q, _ := x.question(room)
	n := x.logLength()
	x.push("t1",
		x.event(room, "@mallory:evil.org", "m.room.message",
			text("buy cheap watches")),
		x.event(room, "@mallory:evil.org", "m.reaction",
			react(q, "👍")),
		x.event(room, "@kari:elsewhere.org", "m.room.message",
			replyTo(q, "yes")))
	if x.logLength() != n {
		t.Errorf("%d entries from strangers", x.logLength()-n)
	}
	if got := x.m.Strangers.Load(); got != 3 {
		t.Errorf("strangers counted: %d", got)
	}
	// Ola is in the language society, not the studio.
	x.push("t2", x.event(x.hs.room("g_studio_chat"),
		"@ola:elsewhere.org", "m.room.message", text("hello")))
	if x.logLength() != n {
		t.Error("Ola wrote in the studio's chat")
	}
	// A room that is none of ours.
	x.push("t3", x.event("!other:elsewhere.org", "@ola:elsewhere.org",
		"m.room.message", text("hello")))
	if x.logLength() != n {
		t.Error("a message from a room that is not ours")
	}
}

// The same transaction twice, or the same event in two transactions,
// changes nothing.
func TestInboundDuplicates(t *testing.T) {
	x := newTwoWay(t)
	room := x.hs.room("e_match")
	q, _ := x.question(room)
	msg := x.event(room, "@ola:elsewhere.org", "m.room.message",
		text("See you there"))
	yes := x.event(room, "@ola:elsewhere.org", "m.room.message",
		replyTo(q, "yes"))
	x.push("t1", msg, yes)
	n := x.logLength()
	if code := x.push("t1", msg, yes); code != 200 {
		t.Errorf("again: %d", code)
	}
	x.push("t2", yes, msg)
	// Forgotten transaction ids too (a restart): the log remembers.
	x.m.txns = map[string]bool{}
	x.push("t1", msg, yes)
	if x.logLength() != n {
		t.Errorf("%d entries from duplicates", x.logLength()-n)
	}
	if marks := x.hs.sent(room, "m.reaction"); len(marks) != 1 {
		t.Errorf("the bot marked the answer %d times", len(marks))
	}
}

// What we send comes back in transactions and is dropped. What is
// said on the web goes to Matrix once, as the person, also after a
// restart that replays the whole log.
func TestEchoes(t *testing.T) {
	x := newTwoWay(t)
	room := x.hs.room("e_match")
	err := x.s.Append("nora", OpMessage, Message{Group: "g12",
		Event: "match", Body: "Sofie has the cones."})
	if err != nil {
		t.Fatal(err)
	}
	x.m.idle()
	var out []fakeEvent
	for _, ev := range x.hs.sent(room, "m.room.message") {
		if ev.Sender == "@samskipnad_nora:test" {
			out = append(out, ev)
		}
	}
	if len(out) != 1 || out[0].Content["body"] != "Sofie has the cones." {
		t.Fatalf("sent = %+v", out)
	}
	// It comes back, with everything else we wrote.
	n := x.logLength()
	back := mxEvent{Type: "m.room.message", RoomID: room,
		Sender: out[0].Sender, EventID: out[0].ID}
	back.Content, _ = json.Marshal(out[0].Content)
	q, _ := x.question(room)
	x.push("t1", back,
		x.event(room, "@samskipnad:test", "m.room.message",
			replyTo(q, "yes")),
		x.event(room, "@samskipnad_kari:test", "m.reaction",
			react(q, "👍")))
	if x.logLength() != n {
		t.Errorf("%d echoes taken", x.logLength()-n)
	}
	if x.m.Echoes.Load() != 3 {
		t.Errorf("echoes counted: %d", x.m.Echoes.Load())
	}

	// A restart: a new mirror replays the log. Nothing is said or
	// asked twice, though the homeserver forgot the txn ids.
	messages := len(x.hs.sent(room, "m.room.message"))
	m2 := x.mirror(x.m.base)
	x.s.Listen(m2.Send)
	m2.idle()
	x.tick(m2)
	if got := len(x.hs.sent(room, "m.room.message")); got != messages {
		t.Errorf("after a restart %d messages, before %d",
			got, messages)
	}
	if n := m2.Failed.Load(); n != 0 {
		t.Errorf("%d entries failed after a restart: %s", n,
			m2.LastError())
	}
}

// Questions: one per sitting, a week or so ahead for a weekly event,
// and none for a cancelled one.
func TestQuestions(t *testing.T) {
	x := newTwoWay(t)
	n := len(x.hs.sent(x.hs.room("e_training"), "m.room.message"))
	if n < 1 || n > 2 {
		t.Errorf("%d training questions asked ahead", n)
	}
	// Two weeks on, the next ones come due.
	x.m.now = func() time.Time { return time.Now().Add(15 * day) }
	x.tick(x.m)
	m := len(x.hs.sent(x.hs.room("e_training"), "m.room.message"))
	if m <= n {
		t.Errorf("no new questions two weeks on: %d, %d", n, m)
	}
	if got := question(Occurrence{Event: Event{Title: "Yin",
		JoinMode: JoinRestricted}}); !strings.Contains(got, "book") {
		t.Errorf("a booking asked as %q", got)
	}
}

// ---------- linking ----------

func TestLinkCodes(t *testing.T) {
	l, _ := newLinks(t.TempDir() + "/matrix.json")
	now := time.Now()
	none := func(string) bool { return false }
	if _, _, err := l.start("ola", "ola", now, none); err != errNotMXID {
		t.Errorf("no @: %v", err)
	}
	ours := func(u string) bool { return strings.HasPrefix(u, "@sk") }
	if _, _, err := l.start("ola", "@sk_x:t", now, ours); err != errOurs {
		t.Errorf("a puppet: %v", err)
	}
	code, _, err := l.start("ola", "@ola:elsewhere.org", now, none)
	if err != nil || len(code) != 6 {
		t.Fatalf("code %q: %v", code, err)
	}
	if _, _, err := l.start("ola", "@ola:elsewhere.org", now,
		none); err != errTooSoon {
		t.Errorf("again at once: %v", err)
	}
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if _, err := l.confirm("ola", wrong, now); err != errBadCode {
		t.Errorf("wrong code: %v", err)
	}
	if _, err := l.confirm("nora", code, now); err != errNoLink {
		t.Errorf("someone else's code: %v", err)
	}
	if _, err := l.confirm("ola", code, now); err != nil {
		t.Fatal(err)
	}
	if p, ok := l.Who("@ola:elsewhere.org"); !ok || p != "ola" {
		t.Errorf("Who = %q %v", p, ok)
	}
	// Kept beside the log, and read again.
	l2, err := newLinks(l.file)
	if err != nil || l2.Of("ola").MXID != "@ola:elsewhere.org" {
		t.Errorf("read again: %+v %v", l2.Of("ola"), err)
	}
	// Taken by Ola, so not Nora's.
	if _, _, err := l.start("nora", "@ola:elsewhere.org", now,
		none); err != errTaken {
		t.Errorf("Ola's account for Nora: %v", err)
	}
	// Guessing: five tries, then the code is gone.
	code, _, _ = l.start("nora", "@nora:elsewhere.org", now, none)
	for range codeTries {
		l.confirm("nora", wrong+"9", now)
	}
	if _, err := l.confirm("nora", code, now); err != errOldCode {
		t.Errorf("after guessing: %v", err)
	}
	// Too old.
	code, _, _ = l.start("nora", "@nora:elsewhere.org",
		now.Add(time.Hour), none)
	if _, err := l.confirm("nora", code,
		now.Add(2*time.Hour)); err != errOldCode {
		t.Errorf("an hour later: %v", err)
	}
}

// Linking on /you: the code goes to the account in a room of the
// bot's, and once typed back the account is invited to Ola's rooms.
func TestLinkOnYourPage(t *testing.T) {
	x := newTwoWay(t)
	delete(x.links.people, "ola")
	ses, _ := newSessions("")
	pk, _ := newPasskeys("", "")
	app := &App{s: x.s, ses: ses, pk: pk, links: x.links, mx: x.m}
	mux := http.NewServeMux()
	app.routes(mux)
	post := func(v url.Values) string {
		r := httptest.NewRequest("POST", "/you/matrix",
			strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type",
			"application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: cookieName,
			Value: "ola." + ses.sign("ola")})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Header().Get("Location")
	}
	if to := post(url.Values{"do": {"send"},
		"mxid": {"@ola:elsewhere.org"}}); to != "/you" {
		t.Fatalf("send: %s", to)
	}
	dm := x.links.wait["ola"].DM
	msgs := x.hs.sent(dm, "m.room.message")
	if len(msgs) != 1 {
		t.Fatalf("code messages: %+v", msgs)
	}
	code := regexp.MustCompile(`\d{6}`).FindString(
		msgs[0].Content["body"].(string))
	if x.hs.called(`createRoom @samskipnad:test`) == 0 {
		t.Error("the bot did not make the room")
	}
	if to := post(url.Values{"do": {"confirm"}, "code": {code}}); to !=
		"/you" {
		t.Fatalf("confirm: %s", to)
	}
	x.m.idle()
	if x.links.Of("ola").MXID != "@ola:elsewhere.org" {
		t.Fatal("not linked")
	}
	// Invited to the team's Space, its chat and its events, and to
	// the language society's.
	for _, alias := range []string{"g_g12", "g_g12_chat", "e_match",
		"g_maallag", "e_agm"} {
		want := "rooms/" + regexp.QuoteMeta(x.hs.room(alias)) +
			"/invite "
		if x.hs.called(want) == 0 {
			t.Errorf("not invited to %s", alias)
		}
	}
	if to := post(url.Values{"do": {"unlink"}}); to != "/you" ||
		x.links.Of("ola").MXID != "" {
		t.Errorf("unlink: %s", to)
	}
	// Unlinked: out of every room it was invited to.
	x.m.idle()
	for _, alias := range []string{"g_g12", "g_g12_chat", "e_match",
		"g_maallag", "e_agm"} {
		room := x.hs.room(alias)
		if x.hs.called("rooms/"+regexp.QuoteMeta(room)+"/kick ") == 0 {
			t.Errorf("not kicked from %s", alias)
		}
		k := room + " m.room.member @ola:elsewhere.org"
		x.hs.mu.Lock()
		st := string(x.hs.state[k])
		x.hs.mu.Unlock()
		if !strings.Contains(st, `"leave"`) {
			t.Errorf("%s: %s", alias, st)
		}
	}
	if n := x.m.Failed.Load(); n != 0 {
		t.Errorf("%d failed: %s", n, x.m.LastError())
	}
}

// Someone who left a room stays out: a restart replays the log, and
// no member's own account is invited anywhere again.
func TestLeftStaysOut(t *testing.T) {
	x := newTwoWay(t)
	room := x.hs.room("e_match")
	x.hs.leave(room, "@ola:elsewhere.org")
	x.hs.mu.Lock()
	before := len(x.hs.invites)
	x.hs.mu.Unlock()
	m2 := x.mirror(x.m.base)
	x.s.Listen(m2.Send)
	m2.idle()
	x.hs.mu.Lock()
	for _, inv := range x.hs.invites[before:] {
		if strings.HasSuffix(inv, ":elsewhere.org") {
			t.Errorf("invited again: %s", inv)
		}
	}
	x.hs.mu.Unlock()
	if n := m2.Failed.Load(); n != 0 {
		t.Errorf("%d failed: %s", n, m2.LastError())
	}
}

// Taking back a reaction takes back its answer; a later answer stays.
func TestTakeBack(t *testing.T) {
	x := newTwoWay(t)
	const ola = "@ola:elsewhere.org"
	room := x.hs.room("e_match")
	q, occ := x.question(room)
	no := x.event(room, ola, "m.reaction", react(q, "👎"))
	x.push("t1", no)
	// Emil's answer is replaced; Aksel's is still the 👎.
	x.push("t2", x.event(room, ola, "m.room.message",
		replyTo(q, "yes Emil")))
	undo := x.event(room, ola, "m.room.redaction",
		map[string]any{"redacts": no.EventID})
	x.push("t3", undo)
	if r := x.reply(occ, "emil"); r.Status != "accepted" {
		t.Errorf("emil: %+v", r)
	}
	if r := x.reply(occ, "aksel"); r.Status != "needs-action" {
		t.Errorf("aksel: %+v", r)
	}
	// Again, or once more under another id: nothing more.
	n := x.logLength()
	x.push("t3", undo)
	again := x.event(room, ola, "m.room.redaction", nil)
	again.Redacts = no.EventID // older rooms keep it outside
	x.push("t4", again)
	if x.logLength() != n {
		t.Errorf("%d entries from a second take-back", x.logLength()-n)
	}
	// A free event has no "not answered": back to not coming.
	croom := x.hs.room("e_cafe")
	cq, cocc := x.question(croom)
	// Ola had said yes on the web; 👎 then 👍 makes the yes Matrix's.
	x.push("t5", x.event(croom, ola, "m.reaction", react(cq, "👎")))
	yes := x.event(croom, ola, "m.reaction", react(cq, "👍"))
	x.push("t6", yes)
	if r := x.reply(cocc, "ola"); r.Matrix != yes.EventID {
		t.Fatalf("café: %+v", r)
	}
	x.push("t7", x.event(croom, ola, "m.room.redaction",
		map[string]any{"redacts": yes.EventID}))
	if r := x.reply(cocc, "ola"); r.Status != "declined" {
		t.Errorf("café taken back: %+v", r)
	}
}

// ---------- the chat on the page ----------

func TestChatOnThePage(t *testing.T) {
	s := NewStore()
	if err := seed(s); err != nil {
		t.Fatal(err)
	}
	ses, _ := newSessions("")
	pk, _ := newPasskeys("", "")
	app := &App{s: s, ses: ses, pk: pk}
	mux := http.NewServeMux()
	app.routes(mux)
	do := func(who, method, path string, v url.Values) (int, string) {
		r := httptest.NewRequest(method, path,
			strings.NewReader(v.Encode()))
		r.Header.Set("HX-Request", "true")
		r.Header.Set("Content-Type",
			"application/x-www-form-urlencoded")
		r.AddCookie(&http.Cookie{Name: cookieName,
			Value: who + "." + ses.sign(who)})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	_, page := do("ola", "GET", "/e/match", nil)
	if !strings.Contains(page, `id="pratliste"`) ||
		!strings.Contains(page, `hx-trigger="every 3s"`) {
		t.Fatal("no live chat on the event page")
	}
	// Nothing new: 204, and htmx leaves the list alone.
	if code, _ := do("ola", "GET", "/chat?e=match&after=0",
		nil); code != 204 {
		t.Errorf("nothing new: %d", code)
	}
	code, body := do("ola", "POST", "/chat?e=match",
		url.Values{"body": {"Who brings the ball?"}})
	if code != 200 || !strings.Contains(body, "Who brings the ball?") {
		t.Fatalf("say: %d %s", code, body)
	}
	// Then something from Matrix arrives, and the list shows it.
	var last int
	s.Read(func(_ State, l []Entry) { last = len(l) })
	s.Append("nora", OpMessage, Message{Group: "g12", Event: "match",
		Body: "Sofie does.", Matrix: "$x:elsewhere.org"})
	code, body = do("ola", "GET",
		fmt.Sprintf("/chat?e=match&after=%d", last), nil)
	if code != 200 || !strings.Contains(body, "Sofie does.") ||
		!strings.Contains(body, "Matrix") {
		t.Errorf("after: %d %s", code, body)
	}
	// The party is private: Amir sees no chat, and cannot post.
	if code, _ := do("amir", "GET", "/chat?e=party", nil); code != 404 {
		t.Errorf("amir reads the party chat: %d", code)
	}
	do("amir", "POST", "/chat?e=party", url.Values{"body": {"hi"}})
	if code, _ := do("amir", "GET", "/chat?e=cafe", nil); code != 200 {
		t.Errorf("amir and the café: %d", code)
	}
	s.Read(func(st State, _ []Entry) {
		if len(st.Chat[chatKey("g12", "party")]) != 0 {
			t.Error("amir wrote in the party chat")
		}
	})
	// /prat is the same chat under its Norwegian name: the same
	// lines, the same rules, no redirect.
	_, chat := do("ola", "GET", "/chat?e=match", nil)
	code, prat := do("ola", "GET", "/prat?e=match", nil)
	if code != 200 || prat != chat {
		t.Errorf("/prat reads otherwise: %d", code)
	}
	code, body = do("ola", "POST", "/prat?e=match",
		url.Values{"body": {"Takk, Sofie."}})
	if code != 200 || !strings.Contains(body, "Takk, Sofie.") {
		t.Errorf("say at /prat: %d", code)
	}
	if code, _ := do("amir", "GET", "/prat?e=party", nil); code != 404 {
		t.Errorf("amir reads the party chat at /prat: %d", code)
	}
	// On a phone the chat is a page of its own; your lines are a run
	// marked as yours.
	code, alone := do("ola", "GET", "/e/match?chat", nil)
	if code != 200 || !strings.Contains(alone, `class="pratside"`) ||
		!strings.Contains(alone, `prat-run mi`) {
		t.Errorf("the chat's own page: %d", code)
	}
	// The event page's switch answers and gets the page back, the
	// answer given pressed; what went wrong shows under the switch.
	answer := func(who string) string {
		code, body := do("ola", "POST", "/answer", url.Values{
			"event": {"match"}, "for": {who},
			"status": {"declined"}, "page": {"event"}})
		if code != 200 || !strings.Contains(body, `id="hending"`) {
			t.Errorf("answer for %s: %d", who, code)
		}
		return body
	}
	if !strings.Contains(answer("emil"),
		`value="declined" aria-pressed="true"`) {
		t.Error("emil's answer is not pressed")
	}
	if !strings.Contains(answer("ola"), "not a member") {
		t.Error("no word for an answer that went wrong")
	}
}

func TestParseAnswer(t *testing.T) {
	for in, want := range map[string]string{
		"yes": "accepted", "Ja!": "accepted", "👍️": "accepted",
		"nei": "declined", "No.": "declined",
		"kanskje": "tentative",
	} {
		if got, _, ok := parseAnswer(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	if _, names, _ := parseAnswer("yes Emil, and Aksel"); strings.Join(
		names, " ") != "emil aksel" {
		t.Errorf("names: %q", names)
	}
	for _, in := range []string{"", "never", "no idea who is driving"} {
		if _, _, ok := parseAnswer(in); ok {
			t.Errorf("%q read as an answer", in)
		}
	}
	if got := stripReply("> <@a:b> question\n> more\n\nyes"); got !=
		"yes" {
		t.Errorf("stripReply: %q", got)
	}
	if got := stripReply("> quoted on purpose"); got !=
		"> quoted on purpose" {
		t.Errorf("a quote alone: %q", got)
	}
}
