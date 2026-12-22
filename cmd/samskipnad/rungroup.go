package main

// Running a group: everything an organizer sets for it, on one page
// with one Save. The whole page is one form, and a save is at most one
// entry in the log.
//
//	GET  /g/{gid}/run  the page
//	POST /g/{gid}/run  Save changes
//
// "New link" for the calendar is in the same form but posts to
// /g/{gid}/ical (feeds.go). Anyone but an organizer finds nothing.

import (
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
)

var errMode = errors.New("Pick how people take part.")

// runForm is the page, as saved or as typed.
type runForm struct {
	G      Group // Name, Description, DefaultJoinMode and Board
	Mode   string
	Remind remindForm
	Err    string
	Invite string // the whole link
	Feed   *calLink
}

// organized finds a group the viewer organizes.
func (a *App) organized(r R) (g Group, me Person, ok bool) {
	me, in := a.me(r)
	a.s.Read(func(st State, _ []Entry) {
		gid := r.PathValue("gid")
		g, ok = st.Groups[gid]
		ok = ok && in && st.organizes(gid, me.ID)
	})
	return g, me, ok
}

func (a *App) runGroup(w W, r R) {
	g, _, ok := a.organized(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	a.runPage(w, r, g.Name, runForm{G: g, Mode: defaultMode(g),
		Remind: groupRemindForm(g), Err: r.FormValue("err")})
}

// runPage draws the page. name is the group's as saved, whatever is
// typed in the field.
func (a *App) runPage(w W, r R, name string, f runForm) {
	if f.G.Invite != "" {
		f.Invite = baseURL(r) + "/join/" + f.G.Invite
	}
	f.Feed = a.feedLink(r, groupFeed(f.G.ID))
	a.render(w, r, "rungroup", map[string]any{
		"Title": "Run the group", "Tab": "groups", "F": f,
		"Name": name, "Modes": modes})
}

func (a *App) saveGroup(w W, r R) {
	old, me, ok := a.organized(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	g := old
	g.Organizers = slices.Clone(g.Organizers)
	g.Members = slices.Clone(g.Members)
	g.Name = strings.TrimSpace(r.FormValue("name"))
	g.Description = strings.TrimSpace(r.FormValue("description"))
	g.Board = r.FormValue("board") == "on"
	mode := r.FormValue("mode")
	// What a group never set stays unset while it is the default.
	if mode != defaultMode(old) {
		g.DefaultJoinMode = mode
	}
	keep := groupReminders(old)
	rem, err := readReminders(r, keep, true)
	if err == nil && !sameReminders(*rem, keep) {
		g.Reminders = rem
	}
	switch {
	case err != nil:
	case g.Name == "":
		err = errNoGroup
	case modeName(mode) == "":
		err = errMode
	case !reflect.DeepEqual(g, old):
		err = a.s.Append(me.ID, OpGroup, g)
	}
	if err != nil {
		f := runForm{G: g, Mode: mode, Remind: groupRemindForm(g),
			Err: sentence(err.Error())}
		a.runPage(w, r, old.Name, f)
		return
	}
	http.Redirect(w, r, "/g/"+g.ID, http.StatusSeeOther)
}

func sameReminders(a, b Reminders) bool {
	return slices.Equal(a.NeedsAction, b.NeedsAction) &&
		slices.Equal(a.Accepted, b.Accepted)
}
