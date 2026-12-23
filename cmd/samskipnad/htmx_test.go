package main

// What every htmx form on a page keeps to.

import (
	"regexp"
	"strings"
	"testing"
)

var formTag = regexp.MustCompile(`<form\b[^\n]*`)

// A form shuts its buttons while it is sent, so two presses are one,
// and can be sent without JavaScript too. The title has no button.
func TestFormsShutWhileSent(t *testing.T) {
	n := 0
	for _, f := range formTag.FindAllString(productHTML, -1) {
		if !strings.Contains(f, "hx-post=") {
			continue
		}
		n++
		if !strings.Contains(f, `method="post" `) ||
			!strings.Contains(f, ` action="`) {
			t.Errorf("needs JavaScript: %.150s", f)
		}
		if !strings.Contains(f, "hx-disabled-elt=") &&
			!strings.Contains(f, `id="tittel"`) {
			t.Errorf("can be sent twice: %.150s", f)
		}
	}
	if n < 10 {
		t.Errorf("only %d forms looked at", n)
	}
}

// New lines in the chat take the phone's row along, out of band. A
// page drawn whole has the row in its place, and nothing out of band.
func TestChatRowGoesAlong(t *testing.T) {
	st := newSite(t)
	kari := st.visitor("kari")
	const row = `id="prat-sist" hx-swap-oob="true"`
	_, page := kari.get("/e/match")
	if !strings.Contains(page, `id="prat-sist"`) ||
		strings.Contains(page, "hx-swap-oob") {
		t.Error("the page's own row")
	}
	f := answer(kari.token())
	f.Set("body", "On our way")
	_, said := kari.post("/chat?e=match", f, "HX-Request", "true")
	_, list := kari.get("/chat?e=match&after=0")
	for _, out := range []string{said, list} {
		if !strings.Contains(out, row) ||
			!strings.Contains(out, "Kari (coach): On our way") {
			t.Errorf("the row does not go along:\n%.300s", out)
		}
	}
}

// The list of people that was open stays open when a form on the page
// is sent.
func TestTabStays(t *testing.T) {
	st := newSite(t)
	ola := st.visitor("ola")
	f := answer(ola.token())
	f.Set("event", "camp")
	f.Set("for", "emil")
	f.Set("page", "event")
	_, page := ola.post("/answer", f, "HX-Request", "true",
		"HX-Current-URL", st.srv.URL+"/e/camp?fane=needs-action")
	if !strings.Contains(page, `id="lister-needs-action" `+
		`href="/e/camp?fane=needs-action" aria-current="page"`) {
		t.Error("back to the first list")
	}
}

// The poster is taken off by a form of its own, which asks first.
func TestPosterOffAsks(t *testing.T) {
	st := newSite(t)
	kari := st.visitor("kari")
	kari.sendPoster("match", map[string]string{"alt": "a ball"},
		pngOf(40, 30))
	_, page := kari.get("/e/match")
	for _, want := range []string{
		`<button class="btn" form="poster-av">`,
		`id="poster-av" method="post" action="/poster/match"`,
		`hx-confirm="Sure?"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %s", want)
		}
	}
}
