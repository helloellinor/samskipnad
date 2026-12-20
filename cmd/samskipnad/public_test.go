package main

// The public face (public.go) is there without -dev, and holds only
// public events.

import (
	"strings"
	"testing"
)

func TestPublicFaceWithoutDev(t *testing.T) {
	st := newSite(t) // as a real server: no -dev
	st.app.pk.origin = "https://club.example"
	anon := st.visitor("")
	pages := map[string]string{
		"/g/g12/calendar.ics":    "text/calendar",
		"/ap/g/g12":              apType,
		"/ap/g/g12/outbox":       apType,
		"/ap/events/match":       apType,
		"/.well-known/webfinger": "application/jrd+json",
	}
	for p, typ := range pages {
		if p == "/.well-known/webfinger" {
			p += "?resource=acct:g12@club.example"
		}
		res, body := anon.get(p)
		ct := res.Header.Get("Content-Type")
		if res.StatusCode != 200 || !strings.HasPrefix(ct, typ) {
			t.Errorf("%s: %d %s", p, res.StatusCode, ct)
			continue
		}
		// Addresses in it are the site's own, https.
		if strings.Contains(body, st.srv.URL) {
			t.Errorf("%s names the address it was asked at", p)
		}
		// Private events stay home.
		for _, word := range []string{"Training camp",
			"End-of-season party", "camp", "party"} {
			if strings.Contains(body, word) {
				t.Errorf("%s shows the private %q", p, word)
			}
		}
	}
	_, ics := anon.get("/g/g12/calendar.ics")
	if !strings.Contains(ics, "SUMMARY:Away match") {
		t.Errorf("the public match is not in the calendar:\n%s", ics)
	}
	_, out := anon.get("/ap/g/g12/outbox")
	if !strings.Contains(out, "https://club.example/ap/events/") {
		t.Errorf("the outbox has no public event:\n%s", out)
	}
	// A private event, a group nobody made, a host that is not ours.
	for _, p := range []string{"/ap/events/camp", "/ap/g/nobody",
		"/g/nobody/calendar.ics", "/ap/g/nobody/outbox",
		"/.well-known/webfinger?resource=acct:g12@elsewhere.example",
	} {
		if res, _ := anon.get(p); res.StatusCode != 404 {
			t.Errorf("%s: %d, want 404", p, res.StatusCode)
		}
	}
}
