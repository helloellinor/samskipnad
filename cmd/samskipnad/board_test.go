package main

// Public boards (board.go): a group's public events for anyone, once
// its organizers turn the board on; nothing for a group without one.

import (
	"strings"
	"testing"
)

// setBoard has who turn the board on or off, on the Run page.
func (v *visitor) setBoard(gid string, on bool) int {
	board := "off"
	if on {
		board = "on"
	}
	res, _ := v.saveRun(gid, map[string]string{"board": board})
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

// Someone signed in who is not in the group sees a public event the
// way a visitor does, board or not: no names. They still answer a
// café anyone can come to, for themselves.
func TestStrangerSeesNoNames(t *testing.T) {
	st := newSite(t)
	var cafe string
	st.app.s.Read(func(s State, _ []Entry) {
		cafe = s.Events["cafe"].all()[0].Key()
	})
	// Amir comes to the café; so does Ola, a member.
	res, page := st.visitor("amir").get("/e/" + cafe)
	if res.StatusCode != 200 || !strings.Contains(page,
		"Language café") {
		t.Fatalf("the café for amir: %d", res.StatusCode)
	}
	if strings.Contains(page, ">Ola") {
		t.Error("amir sees ola on the café")
	}
	if !strings.Contains(page, `hx-post="/answer"`) ||
		!strings.Contains(page, `name="for" value="amir"`) {
		t.Error("amir cannot answer the café")
	}
	if strings.Contains(page, `href="/board/maallag"`) {
		t.Error("a link to a board that is not open")
	}
	// A stranger on the team's public match: no children's names,
	// and nothing to answer.
	_, page = st.visitor("ingrid").get("/e/match")
	for _, name := range matchNames {
		if strings.Contains(page, ">"+name) {
			t.Errorf("ingrid sees %s", name)
		}
	}
	if strings.Contains(page, `hx-post="/answer"`) {
		t.Error("ingrid may answer the match")
	}
	// Members still see who is coming.
	if _, p := st.visitor("ragnhild").get("/e/" + cafe); !strings.
		Contains(p, "Amir") {
		t.Error("the organizer does not see amir")
	}
	// Private stays private to a stranger.
	if res, _ := st.visitor("ingrid").get("/e/camp"); res.
		StatusCode != 404 {
		t.Errorf("the camp for a stranger: %d", res.StatusCode)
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
	if !strings.Contains(page, `href="/g/g12/run#board"`) ||
		strings.Contains(page, "Open the board") {
		t.Fatal("the organizer's group page does not say it is off")
	}
	if code := kari.setBoard("g12", true); code != 303 {
		t.Fatalf("turning it on: %d", code)
	}
	if _, page := kari.get("/g/g12"); !strings.Contains(page,
		"Open the board") {
		t.Error("no way to the board from the group page")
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
