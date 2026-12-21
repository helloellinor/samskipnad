package main

// Public boards (board.go): a group's public events for anyone, once
// its organizers turn the board on; nothing for a group without one.

import (
	"net/url"
	"strings"
	"testing"
)

// setBoard has who press the board's button on the group page.
func (v *visitor) setBoard(gid string, on bool) int {
	f := url.Values{"csrf": {v.token()}}
	if on {
		f.Set("board", "on")
	}
	res, _ := v.post("/g/"+gid+"/board", f)
	return res.StatusCode
}

// The names of people on the match: never on a visitor's page.
var matchNames = []string{"Liv", "Emil", "Sofie", "Aksel", "Kari"}

func TestBoardOffStaysPrivate(t *testing.T) {
	st := newSite(t)
	anon := st.visitor("")
	for p, want := range map[string]int{
		"/board/g12":   404,
		"/board/none":  404,
		"/g/g12":       404,
		"/e/match":     303, // to the front page, to sign in
		"/e/camp":      303,
		"/e/no-such-1": 303,
	} {
		res, _ := anon.get(p)
		if res.StatusCode != want {
			t.Errorf("%s: %d, want %d", p, res.StatusCode, want)
		}
		if want == 303 && res.Header.Get("Location") != "/" {
			t.Errorf("%s goes to %s", p, res.Header.Get("Location"))
		}
	}
	// A signed-in stranger does not get it either.
	if res, _ := st.visitor("ingrid").get("/board/g12"); res.
		StatusCode != 404 {
		t.Errorf("a stranger signed in: %d", res.StatusCode)
	}
}

func TestBoardOn(t *testing.T) {
	st := newSite(t)
	// Only an organizer turns it on.
	if code := st.visitor("ola").setBoard("g12", true); code != 404 {
		t.Errorf("a parent turned the board on: %d", code)
	}
	kari := st.visitor("kari")
	_, page := kari.get("/g/g12")
	if !strings.Contains(page, "Open the board") {
		t.Fatal("no button on the organizer's group page")
	}
	if code := kari.setBoard("g12", true); code != 303 {
		t.Fatalf("turning it on: %d", code)
	}

	anon := st.visitor("")
	res, board := anon.get("/board/g12")
	if res.StatusCode != 200 {
		t.Fatalf("the board: %d", res.StatusCode)
	}
	for _, want := range []string{"Example IL", "Away match",
		"Training", `href="/e/match"`,
		"webcal://", "/g/g12/calendar.ics"} {
		if !strings.Contains(board, want) {
			t.Errorf("the board has no %q", want)
		}
	}
	for _, not := range append([]string{"Training camp",
		"End-of-season party", "/e/camp", "/e/party"},
		matchNames...) {
		if strings.Contains(board, not) {
			t.Errorf("the board shows %q", not)
		}
	}

	res, ev := anon.get("/e/match")
	if res.StatusCode != 200 || !strings.Contains(ev, "Away match") ||
		!strings.Contains(ev, "Example Arena, pitch 2") ||
		!strings.Contains(ev, `href="/board/g12"`) {
		t.Fatalf("the match for a visitor: %d\n%s", res.StatusCode, ev)
	}
	for _, name := range matchNames {
		if strings.Contains(ev, ">"+name) {
			t.Errorf("a visitor sees %s", name)
		}
	}
	// Private events stay private, and the group page sends a
	// visitor to the board.
	if res, _ := anon.get("/e/camp"); res.StatusCode != 303 ||
		res.Header.Get("Location") != "/" {
		t.Errorf("the camp: %d", res.StatusCode)
	}
	if res, _ := anon.get("/g/g12"); res.Header.
		Get("Location") != "/board/g12" {
		t.Errorf("the group page: %d %s", res.StatusCode,
			res.Header.Get("Location"))
	}
	// Its calendar opens without a cookie.
	if res, _ := anon.get("/ics/match"); res.StatusCode != 200 {
		t.Errorf("the match's .ics: %d", res.StatusCode)
	}
	// A member still gets the full page at the same address.
	if _, p := st.visitor("ola").get("/e/match"); !strings.
		Contains(p, "Emil") {
		t.Error("ola does not see his son on the match")
	}

	// Closed again, it is gone.
	if code := kari.setBoard("g12", false); code != 303 {
		t.Fatalf("turning it off: %d", code)
	}
	if res, _ := anon.get("/board/g12"); res.StatusCode != 404 {
		t.Errorf("a closed board: %d", res.StatusCode)
	}
	if res, _ := anon.get("/e/match"); res.StatusCode != 303 {
		t.Errorf("the match on a closed board: %d", res.StatusCode)
	}
}
