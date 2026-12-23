package main

// Calendar links (feeds.go): secret, per person and per group, and
// a new one kills the old.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

var (
	feedOnPage = regexp.MustCompile(
		`value="(http://[^"]+/ical/[\w-]+\.ics)"`)
	webcalOnPage = regexp.MustCompile(
		`<a class="btn" href="(webcal://[^"]+)" hx-boost="false">`)
)

// feedOn is the calendar link a page shows, as a path on the site.
// The button beside it is the same address as webcal://.
func (v *visitor) feedOn(page string) string {
	_, body := v.get(page)
	m := feedOnPage.FindStringSubmatch(body)
	b := webcalOnPage.FindStringSubmatch(body)
	if m == nil || b == nil {
		v.site.t.Fatalf("no calendar link or button on %s", page)
	}
	if b[1] != "webcal://"+strings.TrimPrefix(m[1], "http://") {
		v.site.t.Fatalf("the button %s is not the link %s", b[1], m[1])
	}
	return strings.TrimPrefix(m[1], v.site.srv.URL)
}

// The links say https:// and webcal:// when the site is https.
func TestFeedLinkSchemes(t *testing.T) {
	st := newSite(t)
	st.app.pk.origin = "https://club.example"
	l := st.app.feedLink(httptest.NewRequest("GET", "/you", nil),
		personFeed("ola"))
	if !strings.HasPrefix(l.Web, "https://club.example/ical/") ||
		string(l.Webcal) != "webcal://"+
			strings.TrimPrefix(l.Web, "https://") {
		t.Errorf("links: %s %s", l.Web, l.Webcal)
	}
}

func TestPersonalFeed(t *testing.T) {
	st := newSite(t)
	ola := st.visitor("ola")
	link := ola.feedOn("/you")
	if len(link) < len("/ical/.ics")+32 {
		t.Fatalf("a short secret: %s", link)
	}
	if again := ola.feedOn("/you"); again != link {
		t.Fatal("the link changed by itself")
	}
	// Anyone holding it reads it, no cookie needed: a phone's
	// calendar has none.
	res, body := st.visitor("").get(link)
	if res.StatusCode != 200 ||
		!strings.HasPrefix(res.Header.Get("Content-Type"),
			"text/calendar") ||
		!strings.Contains(body, "BEGIN:VCALENDAR") ||
		!strings.Contains(body, "Training camp") {
		t.Fatalf("ola's calendar: %d\n%s", res.StatusCode, body)
	}
	// Others have their own.
	if st.visitor("nora").feedOn("/you") == link {
		t.Fatal("two people share a link")
	}
	// The old way, a name in the address, is gone without -dev.
	if res, _ := st.visitor("").get("/calendar.ics?who=ola"); res.
		StatusCode != 404 {
		t.Errorf("calendar by name: %d", res.StatusCode)
	}
	// Guesses, and the secret without .ics, find nothing.
	// So does the secret under the old working word, /feed/.
	for _, p := range []string{"/ical/x.ics", "/ical/.ics",
		strings.TrimSuffix(link, ".ics"),
		strings.Replace(link, "/ical/", "/feed/", 1)} {
		if res, _ := st.visitor("").get(p); res.StatusCode != 404 {
			t.Errorf("%s: %d", p, res.StatusCode)
		}
	}

	// A new link, and the old one stops working.
	res, _ = ola.post("/you/ical", url.Values{"csrf": {ola.token()}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("new link: %d", res.StatusCode)
	}
	fresh := ola.feedOn("/you")
	if fresh == link {
		t.Fatal("the same link after asking for a new one")
	}
	if res, _ := st.visitor("").get(link); res.StatusCode != 404 {
		t.Errorf("the old link still works: %d", res.StatusCode)
	}
	if res, _ := st.visitor("").get(fresh); res.StatusCode != 200 {
		t.Errorf("the new link: %d", res.StatusCode)
	}
}

func TestGroupFeed(t *testing.T) {
	st := newSite(t)
	kari, ola := st.visitor("kari"), st.visitor("ola")
	link := kari.feedOn("/g/g12")
	if ola.feedOn("/g/g12") != link {
		t.Fatal("members see another link than the organizer")
	}
	// The members' feed has the private events too; the public
	// timetable does not.
	_, body := st.visitor("").get(link)
	if !strings.Contains(body, "End-of-season party") {
		t.Errorf("no private event in the members' feed:\n%s", body)
	}
	var open string
	st.app.s.Read(func(s State, _ []Entry) {
		open = groupICS(s, "g12", "", false)
	})
	if strings.Contains(open, "End-of-season party") {
		t.Error("a private event in the public timetable")
	}
	// Someone outside the group sees no link at all.
	if res, _ := st.visitor("ingrid").get("/g/g12"); res.StatusCode !=
		404 {
		t.Errorf("an outsider's group page: %d", res.StatusCode)
	}

	// Only an organizer makes a new link.
	res, _ := ola.post("/g/g12/ical", url.Values{"csrf": {ola.token()}})
	if res.StatusCode != 404 || kari.feedOn("/g/g12") != link {
		t.Fatalf("a member renewed the link: %d", res.StatusCode)
	}
	res, _ = kari.post("/g/g12/ical",
		url.Values{"csrf": {kari.token()}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("new link: %d", res.StatusCode)
	}
	if res, _ := st.visitor("").get(link); res.StatusCode != 404 {
		t.Errorf("the old link still works: %d", res.StatusCode)
	}
	if res, _ := st.visitor("").get(kari.feedOn("/g/g12")); res.
		StatusCode != 200 {
		t.Errorf("the new link: %d", res.StatusCode)
	}
}

// The secrets survive a restart, and are kept beside the log only.
func TestSecretsKept(t *testing.T) {
	path := t.TempDir() + "/groups.jsonl.secrets.json"
	a, _ := newSecrets(path)
	f, _ := a.Feed(personFeed("ola"))
	codes, _ := a.NewCodes("ola")
	b, err := newSecrets(path)
	if err != nil {
		t.Fatal(err)
	}
	if owner, ok := b.FeedOwner(f); !ok || owner != "p:ola" {
		t.Errorf("feed after restart: %q %v", owner, ok)
	}
	if b.CodesLeft("ola") != len(codes) {
		t.Errorf("codes after restart: %d", b.CodesLeft("ola"))
	}
}
