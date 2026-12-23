package main

// Texts (sms.go, smsgateway.go), over the demo groups: Ola answers
// for Emil and Aksel on the team, and is in the language society.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	olaPhone   = "+4791234567"
	noraPhone  = "+4792345678"
	strangerNo = "+4799999999"
)

type texting struct {
	t   *testing.T
	s   *Store
	x   *SMS
	f   *fakeGateway
	now time.Time
	n   int
}

func newTexting(t *testing.T) *texting {
	s := NewStore()
	if err := seed(s); err != nil {
		t.Fatal(err)
	}
	tx := &texting{t: t, s: s, now: time.Now()}
	// The log keeps the same time as the texts.
	s.now = func() time.Time { return tx.now }
	tx.use(newSMS(s))
	return tx
}

func (tx *texting) use(x *SMS) {
	tx.x = x
	x.now = func() time.Time { return tx.now }
	tx.f = &fakeGateway{x: x}
}

// on gives a person a number, and the phone says yes to it.
func (tx *texting) on(person, phone string) {
	tx.t.Helper()
	err := tx.x.SetNumber(person, person, phone, chanSMS)
	if err != nil {
		tx.t.Fatal(err)
	}
	if got := tx.in(phone, "JA"); got != "start" {
		tx.t.Fatalf("consent from %s: %s", phone, got)
	}
}

// in is a text from phone; it says what became of it.
func (tx *texting) in(phone, text string) string {
	tx.t.Helper()
	tx.n++
	id := fmt.Sprint("in", tx.n)
	if _, err := tx.x.Receive("test", InSMS{ID: id, From: phone,
		Text: text}); err != nil {
		tx.t.Fatal(err)
	}
	tx.x.mu.Lock()
	defer tx.x.mu.Unlock()
	for _, r := range tx.x.recs {
		if r.Kind == "in" && r.ID == "test/"+id {
			return r.Status
		}
	}
	tx.t.Fatal("the text is not in the journal")
	return ""
}

// out is every text to a phone that is still to go or went, oldest
// first.
func (tx *texting) out(phone string) []string {
	tx.x.mu.Lock()
	defer tx.x.mu.Unlock()
	var texts []string
	for _, o := range tx.x.outs {
		if o.Phone == phone && o.Status != smsCancelled {
			texts = append(texts, o.Text)
		}
	}
	return texts
}

func (tx *texting) last(phone string) string {
	all := tx.out(phone)
	if len(all) == 0 {
		return ""
	}
	return all[len(all)-1]
}

func (tx *texting) reply(occ, who string) string {
	var r Reply
	tx.s.Read(func(st State, _ []Entry) { r = st.Replies[occ][who] })
	return r.Status
}

func (tx *texting) logLength() (n int) {
	tx.s.Read(func(_ State, l []Entry) { n = len(l) })
	return n
}

func TestPhoneNumbers(t *testing.T) {
	for in, want := range map[string]string{
		"912 34 567":        "+4791234567",
		"+47 912 34 567":    "+4791234567",
		"0047 91234567":     "+4791234567",
		"+46 70-123 45 67":  "+46701234567",
		"(+44) 7700 900123": "+447700900123",
		"9123456":           "",
		"+47 9123 4567 8":   "",
		"91234567x":         "",
		"+0123456789":       "",
		"":                  "",
	} {
		got, ok := normPhone(in)
		if got != want || ok != (want != "") {
			t.Errorf("normPhone(%q) = %q, %v; want %q",
				in, got, ok, want)
		}
	}
	if got := showPhone("+4791234567"); got != "+47 912 34 567" {
		t.Errorf("showPhone: %q", got)
	}
}

func TestSMSParts(t *testing.T) {
	for s, want := range map[string]int{
		strings.Repeat("æ", 160):         1,
		strings.Repeat("a", 161):         2,
		strings.Repeat("a", 306):         2,
		strings.Repeat("a", 307):         3,
		strings.Repeat("€", 80):          1, // two places each
		strings.Repeat("€", 81):          2,
		strings.Repeat("ł", 70):          1, // not GSM: UCS-2
		strings.Repeat("ł", 71):          2,
		"Ja 👍" + strings.Repeat("a", 65): 1, // 👍 takes two
		"Ja 👍" + strings.Repeat("a", 66): 2,
	} {
		if got := smsParts(s); got != want {
			t.Errorf("%.20q…: %d parts, want %d", s, got, want)
		}
	}
}

// Nothing but the request for consent goes to a number before it
// says yes; then the questions come.
func TestConsent(t *testing.T) {
	tx := newTexting(t)
	x := tx.x
	err := x.SetNumber("ola", "ola", "912 34 567", chanSMS)
	if err != nil {
		t.Fatal(err)
	}
	x.AskAll()
	got := tx.out(olaPhone)
	if len(got) != 1 || !strings.Contains(got[0], "Reply JA") {
		t.Fatalf("before consent: %q", got)
	}
	// Saving again within the hour does not ask again.
	x.SetNumber("ola", "ola", "91234567", chanSMS)
	if n := len(tx.out(olaPhone)); n != 1 {
		t.Errorf("asked %d times", n)
	}
	if v := x.View("ola"); v.State != "asked" {
		t.Errorf("state %q", v.State)
	}
	tx.in(olaPhone, "ja")
	if v := x.View("ola"); v.State != "on" {
		t.Errorf("state after JA: %q", v.State)
	}
	x.AskAll()
	party := ""
	for _, s := range tx.out(olaPhone) {
		if strings.HasPrefix(s, "End-of-season party") {
			party = s
		}
	}
	code := x.codes["party"]
	want := "Aksel and Emil: coming? Reply JA, NEI or KANSKJE " +
		code + "."
	if !strings.Contains(party, want) || smsParts(party) != 1 {
		t.Errorf("the party's question: %q", party)
	}
	// Asked once, however often it runs.
	n := len(tx.out(olaPhone))
	x.AskAll()
	if len(tx.out(olaPhone)) != n {
		t.Error("asked twice")
	}

	// Only you, or a guardian for a child.
	if x.SetNumber("nora", "emil", noraPhone, chanSMS) == nil {
		t.Error("Nora set Emil's number")
	}
	if err := x.SetNumber("nora", "liv", noraPhone, chanSMS); err != nil {
		t.Error(err)
	}
	if !strings.Contains(tx.last(noraPhone), "texts for Liv") {
		t.Errorf("Liv's request: %q", tx.last(noraPhone))
	}
	// Matrix only: a number, but nothing sent.
	x.SetNumber("mari", "mari", "+4793333333", chanMatrix)
	if got := tx.out("+4793333333"); len(got) != 0 {
		t.Errorf("Matrix only, texted: %q", got)
	}
}

// Kari puts Ola's number on her own account. The phone never says
// yes for her, so she gets nothing through it, and what it sends
// stays Ola's.
func TestSomeoneElsesNumber(t *testing.T) {
	tx := newTexting(t)
	tx.on("ola", olaPhone)
	tx.x.SetNumber("kari", "kari", olaPhone, chanSMS)
	if !strings.Contains(tx.last(olaPhone), "Kari (coach) asked") {
		t.Errorf("no request named Kari: %q", tx.last(olaPhone))
	}
	if v := tx.x.View("kari"); v.State != "asked" {
		t.Errorf("Kari's number is %q", v.State)
	}
	tx.x.AskAll()
	code := tx.x.codes["party"]
	if got := tx.in(olaPhone, "nei "+code+" emil"); got !=
		"answer declined" {
		t.Fatalf("Ola's answer: %s", got)
	}
	var r Reply
	tx.s.Read(func(st State, _ []Entry) {
		r = st.Replies["party"]["emil"]
	})
	if r.By != "ola" {
		t.Errorf("answered by %q", r.By)
	}
}

func TestStopStart(t *testing.T) {
	tx := newTexting(t)
	x := tx.x
	tx.on("ola", olaPhone)
	x.AskAll()
	if sent := tx.f.step(); len(sent) < 3 {
		t.Fatalf("the welcome and the questions: %v", sent)
	}
	// A cup, put on just before he says STOPP: its question is still
	// waiting to go.
	oslo, _ := time.LoadLocation("Europe/Oslo")
	err := tx.s.Append("kari", OpEvent, Event{UID: "cup", Group: "g12",
		Title: "Cup", Start: tx.now.Add(72 * time.Hour).In(oslo).
			Format(localLayout), TimeZone: "Europe/Oslo",
		Duration: "PT2H", Status: "confirmed", Privacy: "private",
		JoinMode: JoinInvite})
	if err != nil {
		t.Fatal(err)
	}
	x.AskAll()
	cup := x.codes["cup"]
	if cup == "" || !strings.Contains(tx.last(olaPhone), cup) {
		t.Fatal("no question about the cup")
	}
	if got := tx.in(olaPhone, "Stopp"); got != "stop" {
		t.Fatalf("STOPP: %s", got)
	}
	// The question is taken back; only the confirmation goes.
	sent := tx.f.step()
	if len(sent) != 1 || !strings.Contains(sent[0].Text, "START") {
		t.Fatalf("after STOPP: %v", sent)
	}
	if v := x.View("ola"); v.State != "stopped" {
		t.Errorf("state %q", v.State)
	}
	x.AskAll()
	if got := tx.f.step(); len(got) != 0 {
		t.Errorf("texted after STOPP: %v", got)
	}
	// A second STOPP gets nothing back.
	tx.in(olaPhone, "STOP")
	if got := tx.f.step(); len(got) != 0 {
		t.Errorf("a second STOPP answered: %v", got)
	}
	// An answer still counts, quietly.
	code := x.codes["camp"]
	tx.in(olaPhone, "ja "+code)
	if tx.reply("camp", "emil") != "accepted" {
		t.Error("the answer after STOPP was not taken")
	}
	if got := tx.f.step(); len(got) != 0 {
		t.Errorf("answered a stopped number: %v", got)
	}
	// START: on again, and the question that never went comes now;
	// those he had already are not asked again.
	if got := tx.in(olaPhone, "start"); got != "start" {
		t.Fatalf("START: %s", got)
	}
	x.AskAll()
	sent = tx.f.step()
	if len(sent) != 2 || !strings.Contains(sent[0].Text, "STOPP") ||
		!strings.Contains(sent[1].Text, cup) {
		t.Fatalf("after START: %v", sent)
	}
	// One number's STOPP is everyone's on it.
	x.SetNumber("ola", "emil", olaPhone, chanSMS)
	tx.in(olaPhone, "STOPP")
	if v := x.View("emil"); v.State != "stopped" {
		t.Errorf("Emil on the same phone: %q", v.State)
	}
}

func TestTextedRSVP(t *testing.T) {
	tx := newTexting(t)
	x := tx.x
	tx.on("ola", olaPhone)
	x.AskAll()
	tx.f.step()
	party, camp := x.codes["party"], x.codes["camp"]
	training := x.codes["training"]
	if party == "" || camp == "" || training == "" || party == camp {
		t.Fatalf("codes: %v", x.codes)
	}
	// Several open: which one?
	before := tx.logLength()
	if got := tx.in(olaPhone, "ja"); got != "answer, which one" {
		t.Errorf("ja alone: %s", got)
	}
	if !strings.HasPrefix(tx.last(olaPhone), "Which one?") ||
		tx.logLength() != before {
		t.Errorf("ja alone: %q", tx.last(olaPhone))
	}
	// A code and a child's name.
	got := tx.in(olaPhone, "Ja "+strings.ToLower(party)+" Emil")
	if got != "answer accepted" {
		t.Errorf("ja %s Emil: %s", party, got)
	}
	if tx.reply("party", "emil") != "accepted" ||
		tx.reply("party", "aksel") != "" {
		t.Error("not Emil alone")
	}
	if got := tx.last(olaPhone); !strings.HasPrefix(got,
		"OK: Emil, coming to End-of-season party, ") {
		t.Errorf("the reply: %q", got)
	}
	// The code anywhere, no name: all his children.
	tx.in(olaPhone, camp+" nei")
	if tx.reply("camp", "emil") != "declined" ||
		tx.reply("camp", "aksel") != "declined" {
		t.Error("NEI for the camp did not take both")
	}
	// KANSKJE, for one week of a weekly event.
	var occ string
	x.mu.Lock()
	for _, o := range x.outs {
		if o.Event == "training" && o.Person == "ola" {
			occ = o.Occ
		}
	}
	x.mu.Unlock()
	tx.in(olaPhone, "kanskje "+training+" aksel")
	if tx.reply(occ, "aksel") != "tentative" {
		t.Errorf("KANSKJE for %s: %q", occ, tx.reply(occ, "aksel"))
	}
	// The language society's café is a drop-in: no maybe.
	if c := x.codes["cafe"]; c != "" {
		tx.in(olaPhone, "kanskje "+c)
		if !strings.HasPrefix(tx.last(olaPhone), "Not taken") {
			t.Errorf("maybe at a drop-in: %q", tx.last(olaPhone))
		}
	}

	// Other words: the chat of what he was asked about, marked SMS.
	if got := tx.in(olaPhone, party+" We bring a cake"); got != "chat" {
		t.Fatalf("chat: %s", got)
	}
	var said []Said
	var d chatData
	tx.s.Read(func(st State, _ []Entry) {
		said = st.Chat[chatKey("g12", "party")]
		d, _ = chatFor(st, "g12", "party", "ola", chatShown)
	})
	if len(said) != 1 || said[0].Body != "We bring a cake" ||
		said[0].SMS == "" || said[0].By != "ola" {
		t.Errorf("the party's chat: %+v", said)
	}
	if len(d.Lines) != 1 || !d.Lines[0].SMS {
		t.Error("the chat line is not marked SMS")
	}
}

// A number nobody confirmed gets nothing back and changes nothing.
func TestUnknownNumbers(t *testing.T) {
	tx := newTexting(t)
	tx.on("ola", olaPhone)
	tx.x.AskAll()
	tx.x.SetNumber("nora", "nora", noraPhone, chanSMS) // not yet yes
	before, out := tx.logLength(), len(tx.x.outs)
	for phone, text := range map[string]string{
		strangerNo:     "ja " + tx.x.codes["party"],
		"+46701234567": "hei, er dette fotballen?",
		noraPhone:      "nei " + tx.x.codes["party"],
	} {
		got := tx.in(phone, text)
		if got != "unknown number" && got != "unconfirmed number" {
			t.Errorf("%s: %s", phone, got)
		}
	}
	tx.in(strangerNo, "STOPP")
	if got := tx.in("not a number", "ja"); got != "not a number" {
		t.Errorf("a sender that is no number: %s", got)
	}
	if tx.logLength() != before || len(tx.x.outs) != out {
		t.Error("an unknown number changed something")
	}
	if _, ok := tx.x.stopped[strangerNo]; ok {
		t.Error("a stranger's STOPP was kept")
	}
	// And what is kept of them is no more than the number.
	for _, r := range tx.x.recs {
		if r.Kind == "in" && r.Phone == strangerNo && r.Text != "" {
			t.Errorf("a stranger's words kept: %q", r.Text)
		}
	}
}

// The same text twice, the same report twice, a restart in between:
// nothing happens twice.
func TestTextsTwice(t *testing.T) {
	file := filepath.Join(t.TempDir(), "log"+smsJournal)
	s := NewStore()
	if err := seed(s); err != nil {
		t.Fatal(err)
	}
	x, err := openSMS(s, file)
	if err != nil {
		t.Fatal(err)
	}
	tx := &texting{t: t, s: s, now: time.Now()}
	tx.use(x)
	tx.on("ola", olaPhone)
	x.AskAll()
	party := x.codes["party"]
	chat := InSMS{ID: "abc", From: olaPhone, Text: party + " Late!"}
	if dup, _ := x.Receive("phone", chat); dup {
		t.Fatal("new text taken as a duplicate")
	}
	if dup, _ := x.Receive("phone", chat); !dup {
		t.Error("the same text twice is no duplicate")
	}
	sent := tx.f.step()
	id := sent[0].ID
	for _, st := range []string{smsSent, smsDelivered, smsSent} {
		if err := x.Report("phone", id, st, ""); err != nil {
			t.Error(err)
		}
	}
	if x.byID[id].Status != smsDelivered {
		t.Errorf("late 'sent' won: %s", x.byID[id].Status)
	}
	if err := x.Report("phone", "nope", smsSent, ""); err != errNoText {
		t.Errorf("unknown id: %v", err)
	}
	// Restart: the journal is read again.
	y, err := openSMS(s, file)
	if err != nil {
		t.Fatal(err)
	}
	tx.use(y)
	if dup, _ := y.Receive("phone", chat); !dup {
		t.Error("after a restart, the same text came in again")
	}
	var said []Said
	s.Read(func(st State, _ []Entry) {
		said = st.Chat[chatKey("g12", "party")]
	})
	if len(said) != 1 {
		t.Errorf("said %d times", len(said))
	}
	if y.View("ola").State != "on" || y.codes["party"] != party ||
		y.byID[id].Status != smsDelivered {
		t.Error("the journal did not come back whole")
	}
	n := len(y.outs)
	y.AskAll()
	if len(y.outs) != n {
		t.Error("asked again after a restart")
	}
	// Also in the log itself: the same id is refused.
	err = s.Append("ola", OpMessage, Message{Group: "g12",
		Event: "party", Body: "again", SMS: "phone/abc"})
	if err != errSeen {
		t.Errorf("the log took a text twice: %v", err)
	}
}

func TestRateAndCap(t *testing.T) {
	tx := newTexting(t)
	x := tx.x
	queue := func(n int) {
		x.mu.Lock()
		for i := range n {
			x.reply(olaPhone, "ola", whyReply, fmt.Sprint("t", i))
		}
		x.mu.Unlock()
	}
	x.Rate, x.Window = 2, time.Minute
	queue(5)
	if got := tx.f.step(); len(got) != 2 {
		t.Fatalf("first: %d", len(got))
	}
	out, wait := x.take("p", 10)
	if len(out) != 0 || wait <= 0 || wait > time.Minute+time.Second {
		t.Errorf("over the rate: %d, wait %v", len(out), wait)
	}
	tx.now = tx.now.Add(61 * time.Second)
	if got := tx.f.step(); len(got) != 2 {
		t.Errorf("a minute on: %d", len(got))
	}

	// The cap counts parts, in Oslo's day.
	x.Rate, x.DayCap = 0, 6
	tx.now = time.Date(2027, 1, 5, 12, 0, 0, 0, time.UTC)
	x.mu.Lock()
	x.reply(olaPhone, "ola", whyReply, strings.Repeat("x", 300))
	x.mu.Unlock()
	queue(6)
	// The one left from before is too old by now. Then 2 parts and
	// six of 1: a cap of 6 parts takes the first 5 texts.
	if got := tx.f.step(); len(got) != 5 {
		t.Errorf("under a cap of 6 parts: %d sent", len(got))
	}
	_, wait = x.take("p", 10)
	if wait < 10*time.Hour || wait > 12*time.Hour {
		t.Errorf("wait for tomorrow: %v", wait)
	}
	tx.now = tx.now.Add(12 * time.Hour)
	if got := tx.f.step(); len(got) != 2 {
		t.Errorf("the next day: %d", len(got))
	}

	// A question too late to matter never goes.
	x.DayCap = 0
	x.mu.Lock()
	x.queue(smsRec{Why: whyInvite, Phone: olaPhone, Text: "old",
		Until: tx.now.Add(-time.Minute)})
	x.mu.Unlock()
	if got := tx.f.step(); len(got) != 0 {
		t.Errorf("sent too late: %v", got)
	}
}

// The phone's side, through the guard, as the gateway app sees it.
func TestGatewayAPI(t *testing.T) {
	tx := newTexting(t)
	x := tx.x
	tok, err := x.AddDevice("pixel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := x.AddDevice("pixel"); err == nil {
		t.Error("two devices of one name")
	}
	mux := http.NewServeMux()
	phoneGateway{x}.Routes(mux)
	ses, _ := newSessions("")
	srv := httptest.NewServer(&Guard{ses: ses, next: mux})
	defer srv.Close()
	call := func(method, path, token, body string) (int, string) {
		req, _ := http.NewRequest(method, srv.URL+smsAPIPrefix+path,
			strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, _ := call("GET", "outbox?wait=0", "", ""); code != 401 {
		t.Errorf("no token: %d", code)
	}
	code, _ := call("GET", "outbox?wait=0", "sgw_wrong", "")
	if code != 401 {
		t.Errorf("wrong token: %d", code)
	}
	// Nothing to send: the poll waits, then answers empty.
	start := time.Now()
	code, body := call("GET", "outbox?wait=1", tok, "")
	if code != 200 || !strings.Contains(body, `"messages": []`) ||
		time.Since(start) < 900*time.Millisecond {
		t.Errorf("empty poll: %d %s after %v", code, body,
			time.Since(start))
	}
	// A text queued while it waits ends the wait.
	go func() {
		time.Sleep(100 * time.Millisecond)
		x.SetNumber("ola", "ola", olaPhone, chanSMS)
	}()
	start = time.Now()
	code, body = call("GET", "outbox?wait=20&max=5", tok, "")
	var got struct{ Messages []OutSMS }
	json.Unmarshal([]byte(body), &got)
	if code != 200 || len(got.Messages) != 1 ||
		time.Since(start) > 5*time.Second {
		t.Fatalf("long poll: %d %s", code, body)
	}
	m := got.Messages[0]
	if m.To != olaPhone || m.Parts != 1 || m.ID == "" {
		t.Errorf("the text: %+v", m)
	}
	// Handed out once, until its lease runs out.
	_, body = call("GET", "outbox?wait=0", tok, "")
	if strings.Contains(body, m.ID) {
		t.Error("handed out twice at once")
	}
	tx.now = tx.now.Add(leaseFor + time.Minute)
	_, body = call("GET", "outbox?wait=0", tok, "")
	if !strings.Contains(body, m.ID) {
		t.Error("not handed out again after the lease")
	}
	path := "outbox/" + m.ID + "/status"
	for _, b := range []string{`{"status":"sent"}`,
		`{"status":"delivered"}`, `{"status":"delivered"}`} {
		if code, body := call("POST", path, tok, b); code != 200 {
			t.Errorf("%s: %d %s", b, code, body)
		}
	}
	code, _ = call("POST", path, tok, `{"status":"lost"}`)
	if code != 400 {
		t.Errorf("a status that is none: %d", code)
	}
	code, _ = call("POST", "outbox/nope/status", tok, `{"status":"sent"}`)
	if code != 404 {
		t.Errorf("unknown text: %d", code)
	}
	in := `{"id":"42","from":"+47 912 34 567","text":"JA",` +
		`"receivedAt":"2026-12-19T18:00:00+01:00"}`
	for i, want := range []string{`"duplicate": false`,
		`"duplicate": true`} {
		code, body := call("POST", "inbox", tok, in)
		if code != 200 || !strings.Contains(body, want) {
			t.Errorf("inbox, time %d: %d %s", i+1, code, body)
		}
	}
	if x.View("ola").State != "on" {
		t.Error("the JA through the API did not count")
	}
	code, _ = call("POST", "inbox", tok, `{"from":"+4791234567"}`)
	if code != 400 {
		t.Errorf("no id: %d", code)
	}
	if code, _ := call("POST", "inbox", "", in); code != 401 {
		t.Errorf("inbox without a token: %d", code)
	}
	if x.Seen()["pixel"].IsZero() {
		t.Error("the device was not seen")
	}
}

// /you sets a number; the outbox page shows it going out and a JA
// coming back.
func TestTextPages(t *testing.T) {
	st := newSite(t)
	ola := st.visitor("ola")
	_, page := ola.get("/you")
	if !strings.Contains(page, `action="/you/sms"`) ||
		!strings.Contains(page, "Emil&#39;s own mobile number") {
		t.Fatal("no number form on /you")
	}
	// One form for all three; only Ola's own number is filled in.
	form := url.Values{"csrf": {ola.token()},
		"person":    {"ola", "aksel", "emil"},
		"phone-ola": {"912 34 567"}, "channel-ola": {chanBoth},
		"phone-aksel": {""}, "channel-aksel": {chanMatrix},
		"phone-emil": {""}, "channel-emil": {chanMatrix}}
	res, _ := ola.post("/you/sms", form)
	if res.StatusCode != http.StatusSeeOther ||
		res.Header.Get("Location") != "/you" {
		t.Fatalf("saving: %d %s", res.StatusCode,
			res.Header.Get("Location"))
	}
	_, page = ola.get("/you")
	if !strings.Contains(page,
		"Waiting for JA from &#43;47 912 34 567") {
		t.Error("no word of the text that went")
	}
	// A bad number says whose it is, and Ola's own stands.
	form.Set("phone-ola", st.app.sms.View("ola").Phone)
	form.Set("phone-emil", "12")
	form.Set("channel-emil", chanSMS)
	res, _ = ola.post("/you/sms", form)
	if !strings.Contains(res.Header.Get("Location"), "err=Emil") {
		t.Errorf("a bad number: %s", res.Header.Get("Location"))
	}
	if v := st.app.sms.View("ola"); v.Channel != chanBoth {
		t.Errorf("Ola's own changed: %+v", v)
	}
	// A child who is not Ola's is refused, without a name.
	res, _ = ola.post("/you/sms", url.Values{"csrf": {ola.token()},
		"person": {"sofie"}, "phone-sofie": {"912 34 569"},
		"channel-sofie": {chanSMS}})
	if l := res.Header.Get("Location"); !strings.Contains(l, "err=") ||
		strings.Contains(l, "Sofie") ||
		st.app.sms.View("sofie").Phone != "" {
		t.Errorf("Nora's child: %s", l)
	}

	a := st.app
	a.dev = true
	mux := http.NewServeMux()
	a.smsRoutes(mux)
	req := httptest.NewRequest("POST", "/dev/sms", strings.NewReader(
		url.Values{"from": {"+4791234567"}, "text": {"ja"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	mux.ServeHTTP(httptest.NewRecorder(), req)
	a.sms.AskAll()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/dev/sms", nil))
	for _, want := range []string{"Reply JA to agree", "start",
		"End-of-season party", "queued"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("the outbox page has no %q", want)
		}
	}
}
