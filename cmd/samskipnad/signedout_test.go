package main

// A sign-in that has run out while a page was open (signedout.go).

import (
	"net/http"
	"strings"
	"testing"
)

// expired is a browser whose page was drawn for kari, and whose
// cookie is gone since. It gives the token still on that page.
func expired(st *site) (*visitor, string) {
	tok := st.visitor("kari").token()
	return st.visitor(""), tok
}

func TestSignInGone(t *testing.T) {
	st := newSite(t)
	v, tok := expired(st)

	res, _ := v.post("/answer", answer(tok), "HX-Request", "true",
		tokenHeader, tok)
	if got := res.Header.Get("HX-Redirect"); got != signInAt {
		t.Errorf("htmx, an answer: HX-Redirect %q", got)
	}
	if res.StatusCode >= 300 {
		t.Errorf("htmx, an answer: status %d", res.StatusCode)
	}

	get := func(path string, headers ...string) *http.Response {
		req, _ := http.NewRequest("GET", st.srv.URL+path, nil)
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		res, _ := v.do(req)
		return res
	}
	res = get("/groups", "HX-Request", "true")
	if res.Header.Get("HX-Redirect") != signInAt {
		t.Error("htmx, a page: no HX-Redirect")
	}
	res = get("/groups")
	if res.StatusCode != http.StatusSeeOther ||
		res.Header.Get("Location") != signInAt {
		t.Errorf("a browser on its own: %d to %q", res.StatusCode,
			res.Header.Get("Location"))
	}
	// What the page fetches by itself never moves it.
	res = get("/chat?e=match", "HX-Request", "true",
		backgroundHeader, "1")
	if res.StatusCode != http.StatusUnauthorized ||
		res.Header.Get("HX-Redirect") != "" {
		t.Errorf("in the background: %d, HX-Redirect %q",
			res.StatusCode, res.Header.Get("HX-Redirect"))
	}
}

// Someone signed in with another page's token is still refused.
func TestWrongTokenIsStillRefused(t *testing.T) {
	st := newSite(t)
	_, tok := expired(st)
	res, _ := st.visitor("ragnhild").post("/answer", answer(tok),
		"HX-Request", "true", tokenHeader, tok)
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("status %d", res.StatusCode)
	}
}

// The chat's field is kept while the page around it is drawn again,
// and comes back new, and so empty, only when a message was sent.
func TestChatFieldIsKept(t *testing.T) {
	st := newSite(t)
	v := st.visitor("kari")
	_, page := v.get("/e/match")
	const field = `id="prat-felt-match" hx-preserve`
	if !strings.Contains(page, field) {
		t.Error("the field is not kept on the page")
	}
	tok := v.token()
	say := func(body string) string {
		f := answer(tok)
		f.Set("body", body)
		_, out := v.post("/chat?e=match", f, "HX-Request", "true",
			tokenHeader, tok)
		return out
	}
	if out := say("On our way"); strings.Contains(out, field) ||
		!strings.Contains(out, "On our way") {
		t.Error("sent: the field should come back new")
	}
	if out := say("  "); !strings.Contains(out, field) {
		t.Error("refused: the field should be kept")
	}
}

// Every page loads our own htmx, and it is there to load.
func TestOwnHtmx(t *testing.T) {
	v := newSite(t).visitor("")
	_, page := v.get("/")
	for _, f := range []string{"lib/htmx.min.js", "lib/preload.min.js",
		"melding.js"} {
		src := "/static/samskipnad/" + f
		if !strings.Contains(page, `src="`+src+`"`) {
			t.Errorf("%s is not on the page", src)
		}
		if res, _ := v.get(src); res.StatusCode != http.StatusOK {
			t.Errorf("%s: %d", src, res.StatusCode)
		}
	}
}
