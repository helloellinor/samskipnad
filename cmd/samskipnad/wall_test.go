package main

// The poster wall (board.go, board.css) and the poster in the feeds:
// iCalendar's IMAGE, ActivityPub's image, OpenGraph's og:image.

import (
	"os"
	"strings"
	"testing"
	"time"
)

// unfold joins iCalendar's folded lines again.
func unfold(s string) string { return strings.ReplaceAll(s, "\r\n ", "") }

func TestWall(t *testing.T) {
	st := newSite(t)
	st.app.pk.origin = "https://club.example"
	kari := st.visitor("kari")
	kari.setBoard("g12", true)
	alt := "A red sun over a blue sea. Away match, Saturday at 11."
	if code, _ := kari.sendPoster("match", map[string]string{
		"alt": alt}, pngOf(900, 1200)); code != 200 {
		t.Fatalf("the poster: %d", code)
	}
	// A second event on the match's day, earlier, put in later.
	var match Event
	st.app.s.Read(func(s State, _ []Entry) { match = s.Events["match"] })
	day, _, _ := strings.Cut(match.Start, "T")
	err := st.app.s.Append("kari", OpEvent, Event{
		UID: "warmup", Group: "g12", Title: "Warm-up run",
		Start: day + "T09:00:00", TimeZone: "Europe/Oslo",
		Duration: "PT30M", Status: "confirmed", Privacy: "public",
		JoinMode: JoinFree})
	if err != nil {
		t.Fatal(err)
	}

	anon := st.visitor("")
	_, wall := anon.get("/board/g12")
	href := st.links("match")[1].Href // the 1200-wide copy
	for _, want := range []string{
		`<div class="wall">`,
		`<img src="` + href + `" alt="` + alt + `"`,
		`width="900" height="1200" loading="lazy"`,
		` 600w, ` + href + ` 900w"`,
		`<a class="wall-card wall-text" href="/e/warmup">`,
		`<link rel="stylesheet" href="/static/samskipnad/board.css">`,
		`<meta property="og:image" content="https://club.example` +
			href + `">`,
	} {
		if !strings.Contains(wall, want) {
			t.Errorf("the wall has no %s", want)
		}
	}
	// In time order: the warm-up, then the match, the same day.
	w, m := strings.Index(wall, "/e/warmup"), strings.Index(wall,
		`href="/e/match"`)
	if w < 0 || m < 0 || w > m {
		t.Errorf("warm-up at %d, match at %d", w, m)
	}
	// The days in order too.
	var last time.Time
	st.app.s.Read(func(s State, _ []Entry) {
		for _, d := range boardWeek(s, "g12", time.Now()) {
			if d.Cards[0].start.Before(last) {
				t.Errorf("%s comes too late", d.Name)
			}
			last = d.Cards[0].start
		}
	})

	// The visitor's page shares the poster.
	_, page := anon.get("/e/match")
	for _, want := range []string{
		`<meta property="og:title" content="Away match">`,
		`<meta property="og:image" content="https://club.example` +
			href + `">`,
		`<meta property="og:image:alt" content="` + alt + `">`,
		`<meta property="og:image:width" content="900">`,
		`<meta property="og:url" content="https://club.example` +
			`/e/match">`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the event page has no %s", want)
		}
	}

	// The calendars, RFC 7986.
	image := "IMAGE;VALUE=URI;DISPLAY=GRAPHIC;FMTTYPE=image/png:" +
		"https://club.example" + href
	_, ics := anon.get("/g/g12/calendar.ics")
	if !strings.Contains(unfold(ics), image+"\r\n") {
		t.Errorf("no IMAGE in the group's calendar:\n%s", ics)
	}
	_, one := anon.get("/ics/match")
	if !strings.Contains(unfold(one), image) {
		t.Errorf("no IMAGE in the match's own file")
	}
	// ActivityPub.
	_, ap := anon.get("/ap/events/match")
	for _, want := range []string{`"type": "Image"`,
		`"name": "` + alt + `"`, `"url": "https://club.example` + href,
		`"width": 900`} {
		if !strings.Contains(ap, want) {
			t.Errorf("the AP event has no %s:\n%s", want, ap)
		}
	}

	// A private event's poster stays out of the calendar: a
	// calendar has no cookie to fetch it with.
	kari.sendPoster("camp", map[string]string{"alt": "Tents."},
		pngOf(20, 20))
	_, camp := kari.get("/ics/camp")
	if strings.Contains(camp, "IMAGE") {
		t.Error("a private poster in a calendar")
	}

	// The sheet is served, and never changes a poster.
	res, css := anon.get("/static/samskipnad/board.css")
	if res.StatusCode != 200 || !strings.HasPrefix(
		res.Header.Get("Content-Type"), "text/css") {
		t.Fatalf("board.css: %d", res.StatusCode)
	}
	src, _ := os.ReadFile("board.css")
	if css != string(src) {
		t.Error("board.css served is not the file")
	}
	for _, never := range []string{"filter", "object-fit", "blend",
		"opacity", "sepia", "hue-rotate", "aspect-ratio",
		"max-height"} {
		if strings.Contains(css, never+":") {
			t.Errorf("board.css changes posters: %s", never)
		}
	}
}
