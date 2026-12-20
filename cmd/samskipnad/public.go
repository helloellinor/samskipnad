package main

// The public face: what anyone may read about a group without
// signing in. Only public events are in it, never a name of a person.
//
//	GET /g/{gid}/calendar.ics   the group's public timetable
//	GET /.well-known/webfinger  finds a group's ActivityPub actor
//	GET /ap/g/{gid}             the group as an ActivityPub Group
//	GET /ap/g/{gid}/outbox      its public events, four weeks ahead
//	GET /ap/events/{key...}     one public event
//
// These are always there, with or without -dev. Addresses in them
// start with the site's own (-origin), since a proxy in front (the
// Funnel on heim) speaks https while the app hears plain http.

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func (a *App) publicRoutes(mux *http.ServeMux) {
	h := mux.HandleFunc
	h("GET /g/{gid}/calendar.ics", a.groupCal)
	h("GET /.well-known/webfinger", a.webfinger)
	h("GET /ap/g/{gid}", a.apGroup)
	h("GET /ap/g/{gid}/outbox", a.apGroupOutbox)
	h("GET /ap/events/{key...}", a.apEventPage)
}

// withGroup finds the group the path names, or answers 404.
func (a *App) withGroup(w W, r R, f func(State, string)) {
	gid := r.PathValue("gid")
	a.s.Read(func(st State, _ []Entry) {
		if _, ok := st.Groups[gid]; !ok {
			http.NotFound(w, r)
			return
		}
		f(st, gid)
	})
}

func (a *App) groupCal(w W, r R) {
	base := a.pk.originOf(r)
	a.withGroup(w, r, func(st State, gid string) {
		icsHeader(w)
		fmt.Fprint(w, groupICS(st, gid, base, false))
	})
}

func (a *App) webfinger(w W, r R) {
	base := a.pk.originOf(r)
	host := r.Host
	if u, err := url.Parse(base); err == nil && u.Host != "" {
		host = u.Host
	}
	acct := strings.TrimPrefix(r.FormValue("resource"), "acct:")
	gid, at, _ := strings.Cut(acct, "@")
	a.s.Read(func(st State, _ []Entry) {
		if _, ok := st.Groups[gid]; !ok || at != host {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, "application/jrd+json",
			webfinger(gid, host, base))
	})
}

func (a *App) apGroup(w W, r R) {
	base := a.pk.originOf(r)
	a.withGroup(w, r, func(st State, gid string) {
		writeJSON(w, apType, apActor(st, gid, base))
	})
}

func (a *App) apGroupOutbox(w W, r R) {
	base := a.pk.originOf(r)
	a.withGroup(w, r, func(st State, gid string) {
		writeJSON(w, apType, apOutbox(st, gid, base, time.Now()))
	})
}

func (a *App) apEventPage(w W, r R) {
	base := a.pk.originOf(r)
	a.s.Read(func(st State, _ []Entry) {
		o, ok := findOccurrence(st, r.PathValue("key"))
		if !ok || o.Event.Privacy != "public" {
			http.NotFound(w, r)
			return
		}
		obj := apEvent(o, base)
		obj["@context"] = asContext
		writeJSON(w, apType, obj)
	})
}
