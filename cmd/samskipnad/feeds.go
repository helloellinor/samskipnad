package main

// Calendar links. Each person, and each group, has a secret link a
// phone's calendar can subscribe to. Anyone holding the link reads the
// calendar, so it is long and random, and its owner can make a new one
// that kills the old (a link pasted in the wrong chat). The secrets
// are kept beside the log (secrets.go), never in it.
//
//	GET  /ical/{secret}.ics  the calendar a secret opens
//	POST /you/ical           a new link for your own calendar
//	POST /g/{gid}/ical       a new link for a group's (organizers)
//
// The word in the link is the format's, iCalendar (RFC 5545), chosen
// with the user on 2026-12-19. A page offers each link twice: as
// webcal://, which a phone's calendar subscribes to in one tap, and
// as plain https:// to copy, which Google Calendar's "From URL" needs.
//
// A person's calendar is every event they or their children are on;
// a group's is all its events, private ones too, for its members.

import (
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"
)

func (a *App) feedRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /ical/{file}", a.feed)
	mux.HandleFunc("POST /you/ical", a.newPersonFeed)
	mux.HandleFunc("POST /g/{gid}/ical", a.newGroupFeed)
}

// calLink is a calendar link the two ways a page offers it.
type calLink struct {
	Web    string       // https://…/ical/….ics, to copy
	Webcal template.URL // webcal://…/ical/….ics, to tap
}

// feedLink is the address of owner's calendar, or nothing.
func (a *App) feedLink(r R, owner string) *calLink {
	f, err := a.sec.Feed(owner)
	if err != nil {
		return nil
	}
	return webcalOf(a.pk.originOf(r) + "/ical/" + f + ".ics")
}

// webcalOf offers a calendar's address both ways.
func webcalOf(web string) *calLink {
	_, rest, _ := strings.Cut(web, "://")
	// html/template lets only http, https and mailto through as
	// links; this one is made here, from the site's own address and
	// a secret of [A-Za-z0-9_-] or a group's id, so it is safe to
	// say so.
	return &calLink{Web: web, Webcal: template.URL("webcal://" + rest)}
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
	fail(w, r, "/g/"+gid+"/run", err)
}
