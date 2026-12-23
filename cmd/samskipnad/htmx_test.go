package main

// What every htmx form on a page keeps to.

import (
	"fmt"
	"net/http"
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

var (
	openTag = regexp.MustCompile(
		`<(a|form|button|div)\b([^>"']|"[^"]*"|'[^']*')*>`)
	hxRequest = regexp.MustCompile(` hx-(get|post)=`)
)

// <main> boosts what is in it. What asks by itself says where the
// answer goes, or it would take <main>'s place; and what is no page,
// or changes who is signed in, is left to the browser.
func TestBoost(t *testing.T) {
	whole := []string{" download", ".Webcal}}", "data-passkey=\"new\"",
		`action="/signout"`, `action="{{.Action}}" hx-boost`}
	n := 0
	for _, tag := range openTag.FindAllString(productHTML, -1) {
		if hxRequest.MatchString(tag) {
			for _, a := range []string{"hx-target=", "hx-select="} {
				if !strings.Contains(tag, a) {
					t.Errorf("no %s: %.150s", a, tag)
				}
			}
		}
		for _, w := range whole {
			if !strings.Contains(tag, w) {
				continue
			}
			n++
			if !strings.Contains(tag, `hx-boost="false"`) {
				t.Errorf("htmx would take this: %.150s", tag)
			}
		}
	}
	if n < 8 {
		t.Errorf("only %d tags for the browser itself", n)
	}
}

// Fetched ahead, a page is kept for a moment; otherwise never.
func TestPreloadIsKept(t *testing.T) {
	ola := newSite(t).visitor("ola")
	res, _ := ola.get("/groups")
	if got := res.Header.Get("Cache-Control"); got != "" {
		t.Errorf("a page: %q", got)
	}
	req, _ := http.NewRequest("GET", ola.site.srv.URL+"/groups", nil)
	req.Header.Set("HX-Preloaded", "true")
	res, _ = ola.do(req)
	if got := res.Header.Get("Cache-Control"); !strings.HasPrefix(got,
		"private, max-age=") {
		t.Errorf("fetched ahead: %q", got)
	}
}

// Fifty lines, and more by the link; what the page then asks for
// brings as many.
func TestOlderLines(t *testing.T) {
	st := newSite(t)
	for i := range 120 {
		err := st.app.s.Append("kari", OpMessage, Message{Group: "g12",
			Event: "match", Body: fmt.Sprintf("line %d.", i)})
		if err != nil {
			t.Fatal(err)
		}
	}
	ola := st.visitor("ola")
	lines := func(page string) int {
		return strings.Count(page, `class="prat-line"`)
	}
	for _, c := range []struct {
		path, older string
		n           int
	}{
		{"/e/match", "/e/match?n=100", 50},
		{"/e/match?n=100", "/e/match?n=150", 100},
		{"/e/match?chat", "/e/match?chat&amp;n=100", 50},
	} {
		_, page := ola.get(c.path)
		if lines(page) != c.n ||
			!strings.Contains(page, `href="`+c.older+`"`) {
			t.Errorf("%s: %d lines, or no link to %s", c.path,
				lines(page), c.older)
		}
	}
	_, page := ola.get("/e/match?n=1000")
	if lines(page) < 120 || strings.Contains(page, `id="eldre"`) {
		t.Errorf("all of them: %d, or still a link", lines(page))
	}
	f := answer(ola.token())
	f.Set("body", "One more")
	_, said := ola.post("/chat?e=match", f, "HX-Request", "true",
		linesHeader, "100", "HX-Current-URL",
		st.srv.URL+"/e/match?chat")
	if lines(said) != 100 ||
		!strings.Contains(said, `href="/e/match?chat&amp;n=150"`) {
		t.Errorf("after a new line: %d lines", lines(said))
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
	_, list := kari.get("/chat?e=match")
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
