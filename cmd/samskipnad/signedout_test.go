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
	res = get("/?vald=match", "HX-Request", "true")
	if res.Header.Get("HX-Redirect") != signInAt {
		t.Error("htmx, a row on the week: no HX-Redirect")
	}
	// What the page fetches by itself never moves it, also where a
	// stranger would get a page.
	for _, path := range []string{"/chat?e=match", "/", "/e/cafe"} {
		res = get(path, "HX-Request", "true", backgroundHeader, "1")
		if res.StatusCode != http.StatusUnauthorized ||
			res.Header.Get("HX-Redirect") != "" {
			t.Errorf("%s in the background: %d, HX-Redirect %q",
				path, res.StatusCode,
				res.Header.Get("HX-Redirect"))
		}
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

// Every page loads our own htmx, and it is there to load.
func TestOwnHtmx(t *testing.T) {
	v := newSite(t).visitor("")
	_, page := v.get("/")
	for _, f := range []string{"lib/htmx.min.js", "lib/preload.min.js",
		"lib/morph.min.js", "lib/sse.min.js",
		"utkast.js", "melding.js"} {
		src := "/static/samskipnad/" + f
		if !strings.Contains(page, `src="`+src+`"`) {
			t.Errorf("%s is not on the page", src)
		}
		if res, _ := v.get(src); res.StatusCode != http.StatusOK {
			t.Errorf("%s: %d", src, res.StatusCode)
		}
	}
}
