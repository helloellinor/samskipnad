package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// A group from before groups had a default way of taking part (the
// team, g12) still gets new events, asked the team's way, when the
// form sends no way or an unknown one.
func TestCreateInOldGroup(t *testing.T) {
	st := newSite(t)
	kari := st.visitor("kari")
	if _, page := kari.get("/create?g=g12"); !strings.Contains(page,
		`<option value="invite" selected>`) {
		t.Error("the sentence does not start at Everyone is asked")
	}
	for i, join := range []string{"", "nonsense"} {
		title := []string{"Extra training", "Cup final"}[i]
		form := url.Values{"csrf": {kari.token()}, "g": {"g12"},
			"title": {title}, "date": {"2027-01-05"},
			"time": {"18:00"}, "minutes": {"60"}, "times": {"1"}}
		if join != "" {
			form.Set("join", join)
		}
		res, _ := kari.post("/create", form)
		if res.StatusCode != http.StatusSeeOther ||
			res.Header.Get("Location") != "/g/g12" {
			t.Fatalf("join %q: %d %s", join, res.StatusCode,
				res.Header.Get("Location"))
		}
		var mode string
		st.app.s.Read(func(s State, _ []Entry) {
			for _, ev := range s.Events {
				if ev.Title == title {
					mode = ev.JoinMode
				}
			}
		})
		if mode != JoinInvite {
			t.Errorf("join %q made %q", join, mode)
		}
	}
}
