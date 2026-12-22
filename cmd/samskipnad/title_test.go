package main

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// An event's title is a field for its organizers, and only theirs.
func TestTitleInPlace(t *testing.T) {
	st := newSite(t)
	kari, ola := st.visitor("kari"), st.visitor("ola")
	const field = `class="tittelfelt"`
	if _, page := kari.get("/e/camp"); !strings.Contains(page, field) {
		t.Error("the coach cannot write in the title")
	}
	if _, page := ola.get("/e/camp"); strings.Contains(page, field) {
		t.Error("a parent can")
	}
	title := func() (s string) {
		st.app.s.Read(func(x State, _ []Entry) {
			s = x.Events["camp"].Title
		})
		return s
	}
	rename := func(v *visitor, to string) (int, string) {
		form := url.Values{"csrf": {v.token()}, "title": {to}}
		res, page := v.post("/title/camp", form,
			"HX-Request", "true")
		return res.StatusCode, page
	}
	// One line, however it was typed or pasted.
	if code, _ := rename(kari, " Winter\r\n camp "); code != 200 ||
		title() != "Winter camp" {
		t.Errorf("renamed: %d %q", code, title())
	}
	// Refused: the reason, and what was typed.
	long := strings.Repeat("a", maxTitle+1)
	for to, says := range map[string]string{
		"  ": "Give the event a title.",
		long: "Keep the title under 200 characters.",
	} {
		_, page := rename(kari, to)
		if !strings.Contains(page, says) ||
			!strings.Contains(page, ">"+oneLine(to)+"</textarea>") {
			t.Errorf("%.5q is not refused with %q", to, says)
		}
	}
	if code, _ := rename(ola, "Ola's camp"); code != 404 {
		t.Errorf("a parent renamed it: %d", code)
	}
	if title() != "Winter camp" {
		t.Errorf("after refusals: %q", title())
	}
}

// Eight are names; nine fold, with faces from the whole list.
func TestFolk(t *testing.T) {
	var all []who
	for i := range 48 {
		name := fmt.Sprintf("%c Berg", 'A'+i/2)
		all = append(all, who{Name: name})
	}
	if f := folkOf(all[:fewPeople]); f.Words != "" || f.Faces != nil {
		t.Errorf("eight fold: %+v", f)
	}
	f := folkOf(all)
	if f.Words != "A, D, G and 45 more" ||
		strings.Join(f.Faces, "") != "ADGKNRU" || len(f.All) != 48 {
		t.Errorf("48: %q %v", f.Words, f.Faces)
	}
	if f = folkOf(all[:9]); len(f.Faces) != faceCount {
		t.Errorf("nine: %v", f.Faces)
	}
}

// A new title goes to the event's room in Matrix.
func TestEventRenameInMatrix(t *testing.T) {
	x := newTwoWay(t)
	var ev Event
	x.s.Read(func(st State, _ []Entry) { ev = st.Events["cafe"] })
	ev.Title = "Språkkafé"
	if err := x.s.Append("ragnhild", OpEvent, ev); err != nil {
		t.Fatal(err)
	}
	x.m.idle()
	key := x.hs.room("e_cafe") + " m.room.name "
	x.hs.mu.Lock()
	defer x.hs.mu.Unlock()
	if got := string(x.hs.state[key]); got != `{"name":"Språkkafé"}` {
		t.Errorf("the room is called %s", got)
	}
}
