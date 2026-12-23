package main

// The Run page (rungroup.go), and your week's Answer tile.

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func (st *site) group(gid string) Group {
	var g Group
	st.app.s.Read(func(s State, _ []Entry) { g = s.Groups[gid] })
	return g
}

// saveRun has who save a group's Run page: the form as it stands,
// with some fields changed.
func (v *visitor) saveRun(gid string, change map[string]string) (
	*http.Response, string) {
	g := v.site.group(gid)
	r := groupRemindForm(g)
	f := url.Values{"name": {g.Name}, "description": {g.Description},
		"mode": {defaultMode(g)}, "board": {"off"},
		"nudge1": {r.Nudge1}, "nudge2": {r.Nudge2},
		"remind": {r.Remind}, "csrf": {v.token()}}
	if g.Board {
		f.Set("board", "on")
	}
	for k, val := range change {
		f.Set(k, val)
	}
	return v.post("/g/"+gid+"/run", f)
}

func TestRunGroup(t *testing.T) {
	st := newSite(t)
	kari, ola := st.visitor("kari"), st.visitor("ola")
	_, page := kari.get("/g/g12/run")
	for _, want := range []string{
		`>Example IL, boys and girls 12</textarea></h1>`,
		`name="mode" value="invite" checked`,
		`name="board" value="off" checked`,
		`<option value="P3D" selected>3 days before`,
		`formaction="/g/g12/ical"`, "Save changes",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the Run page has no %s", want)
		}
	}

	// Saving with nothing changed says nothing in the log, and a
	// group that never chose keeps its defaults open.
	before := st.logLength()
	if res, _ := kari.saveRun("g12", nil); res.StatusCode != 303 ||
		res.Header.Get("Location") != "/g/g12" {
		t.Fatalf("saving: %d %s", res.StatusCode,
			res.Header.Get("Location"))
	}
	if n := st.logLength(); n != before {
		t.Errorf("%d entries for no change", n-before)
	}

	// Several changes are one entry, and nobody falls out.
	was := st.group("g12")
	kari.saveRun("g12", map[string]string{"name": " Example IL G12 ",
		"mode": JoinRestricted, "board": "on", "nudge1": "P7D"})
	g := st.group("g12")
	if g.Name != "Example IL G12" || !g.Board ||
		g.DefaultJoinMode != JoinRestricted || g.Reminders == nil ||
		g.Reminders.NeedsAction[0] != "P7D" {
		t.Errorf("saved: %+v", g)
	}
	if !slices.Equal(g.Members, was.Members) ||
		!slices.Equal(g.Organizers, was.Organizers) {
		t.Error("the people changed")
	}
	if n := st.logLength(); n != before+1 {
		t.Errorf("%d entries for one save", n-before)
	}

	// Refused: the page comes back with what was typed, unsaved.
	for _, bad := range []struct{ field, value, says string }{
		{"name", "  ", "Give the group a name."},
		{"mode", "nonsense", "Pick how people take part."},
		{"nudge1", "P9D", "Pick a time from the list."},
	} {
		res, page := kari.saveRun("g12", map[string]string{
			"description": "Typed & kept", bad.field: bad.value})
		if res.StatusCode != 200 ||
			!strings.Contains(page, bad.says) ||
			!strings.Contains(page, "Typed &amp; kept") {
			t.Errorf("a bad %s: %d", bad.field, res.StatusCode)
		}
	}
	if n := st.logLength(); n != before+1 {
		t.Error("a refusal was saved")
	}

	// Only an organizer.
	if res, _ := ola.get("/g/g12/run"); res.StatusCode != 404 {
		t.Errorf("a parent's Run page: %d", res.StatusCode)
	}
	if res, _ := ola.saveRun("g12", map[string]string{
		"name": "Ola's"}); res.StatusCode != 404 {
		t.Errorf("a parent saved: %d", res.StatusCode)
	}
	if _, page := ola.get("/g/g12"); strings.Contains(page,
		"Run the group") {
		t.Error("a parent is shown the way to it")
	}
}

// A new name goes to the group's rooms in Matrix, once.
func TestRenameInMatrix(t *testing.T) {
	x := newTwoWay(t)
	names := `^PUT rooms/.*/state/m.room.(name|topic)`
	if n := x.hs.called(names); n != 0 {
		t.Fatalf("%d names set on rooms just made with them", n)
	}
	var g Group
	x.s.Read(func(st State, _ []Entry) { g = st.Groups["maallag"] })
	g.Name, g.Description = "Mållaget", "Prat."
	if err := x.s.Append("ragnhild", OpGroup, g); err != nil {
		t.Fatal(err)
	}
	x.m.idle()
	space, chat := x.hs.room("g_maallag"), x.hs.room("g_maallag_chat")
	x.hs.mu.Lock()
	for key, want := range map[string]string{
		space + " m.room.name ":  `{"name":"Mållaget"}`,
		space + " m.room.topic ": `{"topic":"Prat."}`,
		chat + " m.room.name ":   `{"name":"Mållaget"}`,
	} {
		if got := string(x.hs.state[key]); got != want {
			t.Errorf("%s: %s", key, got)
		}
	}
	x.hs.mu.Unlock()
	if n := x.hs.called(names); n != 3 {
		t.Errorf("%d names set, want 3", n)
	}
}

var toGive = regexp.MustCompile(`You have <b class="tal">(\d+)</b>`)

// answersToGive is what the week's head says is missing.
func answersToGive(week string) string {
	if m := toGive.FindStringSubmatch(week); m != nil {
		return m[1]
	}
	return ""
}

func TestAnswerTile(t *testing.T) {
	st := newSite(t)
	ola := st.visitor("ola")
	marked := func(page string) int {
		return strings.Count(page,
			`aria-pressed="true" class="dagmerke`)
	}
	// The week starts on the first that asks, shut on a phone.
	_, week := ola.get("/")
	if !strings.Contains(week, `er-framlegg" id="svar"`) ||
		marked(week) != 1 {
		t.Error("the week does not start with one row picked")
	}
	if !strings.Contains(week, "Answer for Aksel") {
		t.Error("the row does not say who has not answered")
	}
	const tileOf = `<a class="btn" href="/e/match">Open the event`
	const mark = `id="merke-match" aria-pressed="true"`
	// Picking a row opens the tile, and marks that row and no other.
	_, week = ola.get("/?vald=match")
	if marked(week) != 1 || !strings.Contains(week, mark) {
		t.Error("the row picked is not the one marked")
	}
	if !strings.Contains(week, tileOf) ||
		strings.Contains(week, "er-framlegg") {
		t.Error("the tile for the match is not there, or shut")
	}
	_, week = ola.get("/?vald=match&shut=1")
	if !strings.Contains(week, "er-framlegg") {
		t.Error("the cross does not shut it")
	}
	// An answer brings the whole week as it now stands: the tile,
	// the row, and how many answers are missing in the head.
	_, week = ola.get("/")
	missing := answersToGive(week)
	const camp = `id="merke-camp" aria-pressed="true"`
	f := url.Values{"csrf": {ola.token()}, "event": {"camp"},
		"for": {"emil"}, "status": {"declined"}, "page": {"week"}}
	_, week = ola.post("/answer", f, "HX-Request", "true")
	if !strings.Contains(week, `value="declined" aria-pressed="true"`) ||
		!strings.Contains(week, camp) ||
		strings.Contains(week, "er-framlegg") {
		t.Error("the answer is not in the tile")
	}
	if missing == "" || answersToGive(week) == missing {
		t.Errorf("answers to give: %q, then %q", missing,
			answersToGive(week))
	}
	// A refusal says why in the tile.
	f.Set("status", "nonsense")
	_, week = ola.post("/answer", f, "HX-Request", "true")
	if !strings.Contains(week, `class="fylgja gale"`) {
		t.Error("a refused answer says nothing")
	}
	// Someone outside the group, and someone signed out, get none.
	for _, who := range []string{"ragnhild", ""} {
		_, page := st.visitor(who).get("/?vald=camp")
		if strings.Contains(page, "Training camp") {
			t.Errorf("%q sees the camp", who)
		}
	}
}
