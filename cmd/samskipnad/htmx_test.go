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
