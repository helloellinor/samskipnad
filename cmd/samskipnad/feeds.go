package main

// Calendar links. Each person, and each group, has a secret link a
// phone's calendar can subscribe to. Anyone holding the link reads the
// calendar, so it is long and random, and its owner can make a new one
// that kills the old (a link pasted in the wrong chat). The secrets
// are kept beside the log (secrets.go), never in it.
//
//	GET  /feed/{secret}.ics  the calendar a secret opens
//	POST /you/feed           a new link for your own calendar
//	POST /g/{gid}/feed       a new link for a group's (organizers)
//
// A person's calendar is every event they or their children are on;
// a group's is all its events, private ones too, for its members.

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (a *App) feedRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /feed/{file}", a.feed)
	mux.HandleFunc("POST /you/feed", a.newPersonFeed)
	mux.HandleFunc("POST /g/{gid}/feed", a.newGroupFeed)
}

// feedLink is the address of owner's calendar.
func (a *App) feedLink(r R, owner string) string {
	f, err := a.sec.Feed(owner)
	if err != nil {
		return ""
	}
	return a.pk.originOf(r) + "/feed/" + f + ".ics"
}

func (a *App) feed(w W, r R) {
	secret, ok := strings.CutSuffix(r.PathValue("file"), ".ics")
	owner, known := a.sec.FeedOwner(secret)
	if !ok || !known {
		http.NotFound(w, r)
		return
	}
	kind, id, _ := strings.Cut(owner, ":")
	base := a.pk.originOf(r)
	var body string
	a.s.Read(func(st State, _ []Entry) {
		switch {
		case kind == "p" && st.People[id].ID != "":
			body = personalICS(st, id, base, time.Now())
		case kind == "g" && st.Groups[id].ID != "":
			body = groupICS(st, id, base, true)
		}
	})
	if body == "" {
		http.NotFound(w, r)
		return
	}
	icsHeader(w)
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("X-Robots-Tag", "noindex")
	fmt.Fprint(w, body)
}

func (a *App) newPersonFeed(w W, r R) {
	me, ok := a.me(r)
	if !ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	_, err := a.sec.NewFeed(personFeed(me.ID))
	fail(w, r, "/you", err)
}

func (a *App) newGroupFeed(w W, r R) {
	me, ok := a.me(r)
	gid := r.PathValue("gid")
	org := false
	a.s.Read(func(st State, _ []Entry) {
		org = ok && st.organizes(gid, me.ID)
	})
	if !org {
		http.NotFound(w, r)
		return
	}
	_, err := a.sec.NewFeed(groupFeed(gid))
	fail(w, r, "/g/"+gid, err)
}
