package main

// Submissions (submit.go, submitpage.go): sent by people with a
// passkey, kept beside the log until an organizer answers, never in
// it before.

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// sendEvent posts the submission form to g12's board. file nil sends
// none.
func (v *visitor) sendEvent(fields map[string]string,
	file []byte) (*http.Response, string) {
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	mw.WriteField("csrf", v.token())
	base := map[string]string{"title": "Open mic", "minutes": "90",
		"date": time.Now().Add(day).Format("2006-01-02"),
		"time": "19:00", "location": "The library"}
	for k, val := range fields {
		base[k] = val
	}
	for k, val := range base {
		mw.WriteField(k, val)
	}
	if file != nil {
		fw, _ := mw.CreateFormFile("file", "p.png")
		fw.Write(file)
	}
	mw.Close()
	req, _ := http.NewRequest("POST",
		v.site.srv.URL+"/board/g12/submit", &b)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return v.do(req)
}

func (st *site) subs() []Submission {
	return st.app.subs.list(func(Submission) bool { return true })
}

func (st *site) logLength() (n int) {
	st.app.s.Read(func(_ State, l []Entry) { n = len(l) })
	return n
}

// one is a form with one field set.
func one(k, v string) map[string]string { return map[string]string{k: v} }

func TestSubmissions(t *testing.T) {
	st := newSite(t)
	kari := st.visitor("kari")
	kari.setBoard("g12", true)
	st.app.pk.add("amir", credential{ID: "k1"})
	amir := st.visitor("amir")
	alt := "Open mic, a microphone on a red ground."

	// Signed out, or without a passkey: the form says how, and
	// nothing is kept.
	_, page := st.visitor("").get("/board/g12/submit")
	if !strings.Contains(page, "Sign in with your passkey first") {
		t.Error("no word to someone signed out")
	}
	_, page = st.visitor("ola").get("/board/g12/submit")
	if !strings.Contains(page, "Make a passkey first") {
		t.Error("no word to someone without a passkey")
	}
	st.visitor("").sendEvent(nil, nil)
	st.visitor("ola").sendEvent(nil, nil)
	if n := len(st.subs()); n != 0 {
		t.Fatalf("%d kept without a passkey", n)
	}
	// A board that is not open has no form.
	if res, _ := amir.get("/board/maallag/submit"); res.
		StatusCode != 404 {
		t.Errorf("a closed board's form: %d", res.StatusCode)
	}

	// Refused, with reasons.
	for want, c := range map[string]struct {
		f    map[string]string
		file []byte
	}{
		"Say in words":     {nil, pngOf(20, 30)},
		"Give the event":   {one("title", " "), nil},
		"That time has":    {one("date", "2020-01-01"), nil},
		"Say when it":      {one("time", "soon"), nil},
		"JPEG, PNG or GIF": {one("alt", alt), []byte("x")},
	} {
		_, body := amir.sendEvent(c.f, c.file)
		if !strings.Contains(body, want) {
			t.Errorf("no %q", want)
		}
	}
	if n := len(st.subs()); n != 0 {
		t.Fatalf("%d kept from refusals", n)
	}

	before := st.logLength()
	res, _ := amir.sendEvent(one("alt", alt), pngOf(900, 1200))
	if res.StatusCode != 303 || res.Header.Get("Location") !=
		"/you?sent=1#submissions" {
		t.Fatalf("sending: %d %s", res.StatusCode,
			res.Header.Get("Location"))
	}
	subs := st.subs()
	if len(subs) != 1 || subs[0].Status != "waiting" ||
		subs[0].By != "amir" || len(subs[0].Event.Links) != 2 {
		t.Fatalf("the submission: %+v", subs)
	}
	sub := subs[0]
	// Not in the log, not on the board.
	if st.logLength() != before {
		t.Error("the log grew")
	}
	if _, board := st.visitor("").get("/board/g12"); strings.
		Contains(board, "Open mic") {
		t.Error("on the board before an answer")
	}
	// Its poster: for amir and the organizer, nobody else.
	href := sub.Event.Links[1].Href
	for who, want := range map[string]int{"amir": 200, "kari": 200,
		"": 404, "ingrid": 404, "ola": 404} {
		if res, _ := st.visitor(who).get(href); res.
			StatusCode != want {
			t.Errorf("%q gets the waiting poster: %d", who,
				res.StatusCode)
		}
	}
	// Amir sees where it stands.
	_, you := amir.get("/you?sent=1")
	if !strings.Contains(you, "Open mic") || !strings.Contains(you,
		"Waiting for the board") {
		t.Error("amir does not see it waiting")
	}
	// The organizer sees the queue; a parent does not.
	if res, _ := st.visitor("ola").get("/board/g12/queue"); res.
		StatusCode != 404 {
		t.Errorf("a parent's queue: %d", res.StatusCode)
	}
	_, q := kari.get("/board/g12/queue")
	if !strings.Contains(q, "Open mic") || !strings.Contains(q,
		`Sent by <span lang="no">Amir`) || !strings.Contains(q,
		`alt="`+alt+`"`) {
		t.Errorf("the queue:\n%s", q)
	}
	_, g := kari.get("/g/g12")
	if !strings.Contains(g, "1 waiting for an answer") {
		t.Error("the group page does not say one waits")
	}

	// Three waiting at most.
	amir.sendEvent(one("title", "Two"), nil)
	amir.sendEvent(one("title", "Three"), nil)
	_, body := amir.sendEvent(one("title", "Four"), nil)
	if !strings.Contains(body, "three events waiting") ||
		len(st.subs()) != 3 {
		t.Errorf("a fourth: %d kept", len(st.subs()))
	}

	// Only an organizer answers.
	decide := func(v *visitor, id, answer, reason string) int {
		res, _ := v.post("/board/g12/queue/"+id, url.Values{
			"csrf": {v.token()}, "answer": {answer},
			"reason": {reason}})
		return res.StatusCode
	}
	if decide(amir, sub.ID, "approve", "") != 404 {
		t.Error("the sender approved their own")
	}
	if decide(kari, sub.ID, "approve", "") != 303 {
		t.Fatal("approving")
	}
	var ev Event
	var by string
	st.app.s.Read(func(s State, l []Entry) {
		ev = s.Events[sub.Event.UID]
		by = l[len(l)-1].By
	})
	if ev.Title != "Open mic" || by != "kari" ||
		ev.Privacy != "public" || len(ev.Links) != 2 {
		t.Fatalf("the event put: %+v by %s", ev, by)
	}
	if _, board := st.visitor("").get("/board/g12"); !strings.
		Contains(board, `href="/e/`+ev.UID+`"`) {
		t.Error("not on the board once approved")
	}
	// Twice is once.
	n := st.logLength()
	decide(kari, sub.ID, "approve", "")
	if st.logLength() != n {
		t.Error("approved twice")
	}
	// Declined, with a reason the sender reads.
	two := st.subs()[1] // newest first: Three, Two, Open mic
	decide(kari, two.ID, "decline", "Not our kind of thing.")
	_, you = amir.get("/you")
	for _, want := range []string{"On the board.",
		`href="/e/` + ev.UID + `"`,
		"Declined: Not our kind of thing."} {
		if !strings.Contains(you, want) {
			t.Errorf("amir's page has no %q", want)
		}
	}
	if st.logLength() != n {
		t.Error("declining wrote to the log")
	}
}

// The journal keeps what it was told across a restart, the last
// line for an id winning.
func TestSubmissionsJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.jsonl"+submissionsJournal)
	s, err := newSubmissions(path)
	if err != nil {
		t.Fatal(err)
	}
	a := Submission{ID: "s1", Group: "g", By: "p", Status: subWaiting,
		Event: Event{Title: "One"}}
	b := Submission{ID: "s2", Group: "g", By: "p", Status: subWaiting}
	s.put(a)
	s.put(b)
	a.Status, a.Reason = subDeclined, "No."
	s.put(a)
	again, err := newSubmissions(path)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := again.get("s1")
	if got.Status != subDeclined || got.Reason != "No." ||
		got.Event.Title != "One" {
		t.Errorf("after a restart: %+v", got)
	}
	all := again.list(func(Submission) bool { return true })
	if len(all) != 2 || all[0].ID != "s2" {
		t.Errorf("the order: %+v", all)
	}
}
