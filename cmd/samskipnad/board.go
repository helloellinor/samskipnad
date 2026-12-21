package main

// A group's public board: its public events for the next week, for
// anyone with the link, signed in or not. The group's organizers turn
// it on (Group.Board). A group without a board stays as private as it
// was: a visitor finds nothing, the same as for a group that does not
// exist.
//
//	GET  /board/{gid}  the board
//	POST /g/{gid}/board  on or off (organizers)
//	GET  /e/{key}      one event on a board, for a visitor
//
// A visitor sees what an event is, when and where, its papers and
// the group: never a name of anyone coming. A signed-in member of
// the group gets the usual event page at the same address.

import (
	"net/http"
	"slices"
	"time"
)

// boardDays is how far ahead a board looks.
const boardDays = 7

func (a *App) boardRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /board/{gid}", a.board)
	mux.HandleFunc("POST /g/{gid}/board", a.setBoard)
}

// onBoard: anyone may see this occurrence, signed in or not.
func onBoard(st State, ev Event) bool {
	return st.Groups[ev.Group].Board && ev.Privacy == "public"
}

// boardCard is one occurrence as the board shows it.
type boardCard struct {
	Key, Title, Clock, Until, Where, Length string
	Cancelled                               bool
	Poster                                  *poster // nil: a text card
	start                                   time.Time
}

// boardDay is one day on the board.
type boardDay struct {
	Name, Date string // "Tuesday", "22 December"
	Today      bool
	Cards      []boardCard
}

func newBoardCard(o Occurrence) boardCard {
	c := boardCard{
		Key: o.Key(), Title: o.Event.Title,
		Clock:     o.Start.Format("15:04"),
		Where:     o.Event.Location,
		Length:    lengthWords(o),
		Cancelled: o.Event.Status == "cancelled",
		start:     o.Start,
	}
	if o.Days() > 1 {
		c.Until = o.End.Format("Mon 2 Jan")
	}
	if p, ok := posterOf(o.Event); ok {
		c.Poster = &p
	}
	return c
}

// boardWeek is the board's days from now on, each in time order. A
// day with nothing on it is left out.
func boardWeek(st State, gid string, now time.Time) []boardDay {
	var days []boardDay
	at := map[string]int{}
	for _, ev := range sortedEvents(st) {
		if ev.Group != gid || !onBoard(st, ev) {
			continue
		}
		to := now.Add(boardDays * day)
		for _, o := range ev.Between(now, to) {
			k := o.Start.Format("2006-01-02")
			i, ok := at[k]
			if !ok {
				i = len(days)
				at[k] = i
				days = append(days, boardDay{
					Name:  o.Start.Format("Monday"),
					Date:  o.Start.Format("2 January"),
					Today: k == now.Format("2006-01-02"),
				})
			}
			days[i].Cards = append(days[i].Cards, newBoardCard(o))
		}
	}
	slices.SortFunc(days, func(x, y boardDay) int {
		return x.Cards[0].start.Compare(y.Cards[0].start)
	})
	for _, d := range days {
		slices.SortStableFunc(d.Cards, func(x, y boardCard) int {
			return x.start.Compare(y.start)
		})
	}
	return days
}

func (a *App) board(w W, r R) {
	gid := r.PathValue("gid")
	me, _ := a.me(r) // before Read: it takes the same lock
	var d map[string]any
	a.s.Read(func(st State, _ []Entry) {
		g, ok := st.Groups[gid]
		if !ok || !g.Board {
			return
		}
		d = map[string]any{
			"Title": g.Name, "G": g, "Tab": "board",
			"Days":   boardWeek(st, gid, time.Now()),
			"Member": me.ID != "" && st.Related(gid, me.ID),
		}
	})
	if d == nil {
		http.NotFound(w, r)
		return
	}
	base := a.pk.originOf(r)
	g := d["G"].(Group)
	og := openGraph{Title: g.Name, Description: g.Description,
		URL: base + "/board/" + gid}
	for _, day := range d["Days"].([]boardDay) {
		for _, c := range day.Cards {
			if c.Poster != nil && og.Image == "" {
				og.picture(base, *c.Poster)
			}
		}
	}
	d["OG"], d["Sheet"] = og, boardSheet
	d["Cal"] = a.boardCal(r, gid)
	a.render(w, r, "board", d)
}

// boardSheet is the board's own few rules on top of kjernekraft's
// sheet: the page quiet and grey, so the posters carry the colour.
const boardSheet = "/static/samskipnad/board.css"

// openGraph is what a shared link shows (ogp.me): a title, a line,
// and the poster, at an address that works from anywhere.
type openGraph struct {
	Title, Description, URL string
	Image, Alt, Type        string
	Width, Height           int
}

func (og *openGraph) picture(base string, p poster) {
	og.Image, og.Alt, og.Type = base+p.Src, p.Alt, p.Type
	og.Width, og.Height = p.Width, p.Height
}

// boardCal is the board's open calendar, to subscribe to.
func (a *App) boardCal(r R, gid string) *calLink {
	return webcalOf(a.pk.originOf(r) + "/g/" + gid + "/calendar.ics")
}

// setBoard turns a group's board on or off.
func (a *App) setBoard(w W, r R) {
	me, ok := a.me(r)
	gid := r.PathValue("gid")
	var g Group
	found := false
	a.s.Read(func(st State, _ []Entry) {
		g, found = st.Groups[gid]
		found = found && ok && st.organizes(gid, me.ID)
	})
	if !found {
		http.NotFound(w, r)
		return
	}
	var err error
	if on := r.FormValue("board") == "on"; on != g.Board {
		g.Organizers = slices.Clone(g.Organizers)
		g.Members = slices.Clone(g.Members)
		g.Board = on
		err = a.s.Append(me.ID, OpGroup, g)
	}
	fail(w, r, "/g/"+gid, err)
}

// groupElsewhere answers for a group page the viewer is not in: its
// board if it has one, or nothing.
func (a *App) groupElsewhere(w W, r R, gid string) {
	board := false
	a.s.Read(func(st State, _ []Entry) { board = st.Groups[gid].Board })
	if board && r.Method == http.MethodGet {
		http.Redirect(w, r, "/board/"+gid, http.StatusSeeOther)
		return
	}
	http.NotFound(w, r)
}

// visitorEvent draws a public event for someone who is not in its
// group. It says false if they may not see it this way.
//
// me is who is looking: nobody (signed out), who sees only events on
// a board, or someone signed in who is not in the group, who sees any
// public event this way, and answers it in the dock if they may (a
// café anyone can come to). Either way, no names of people coming.
func (a *App) visitorEvent(w W, r R, key string, me Person) bool {
	base := a.pk.originOf(r)
	var d map[string]any
	a.s.Read(func(st State, _ []Entry) {
		o, found := findOccurrence(st, key)
		if !found {
			return
		}
		ev := o.Event
		switch {
		case me.ID == "" && !onBoard(st, ev):
			return
		case me.ID != "" && (ev.Privacy != "public" ||
			st.Related(ev.Group, me.ID)):
			return
		}
		g := st.Groups[ev.Group]
		c := newBoardCard(o)
		d = map[string]any{
			"Title": ev.Title, "G": g, "Key": key, "Tab": "board",
			"C": c, "Desc": ev.Description,
			"Date":   o.Start.Format("Monday 2 January"),
			"Place":  placeOf(ev),
			"Papers": papersOf(ev),
			"Free":   ev.JoinMode == JoinFree,
		}
		if c.Until != "" {
			d["UntilClock"] = o.End.Format("15:04")
		}
		og := openGraph{Title: ev.Title,
			Description: o.Start.Format("Monday 2 January, 15:04") +
				", " + g.Name,
			URL: base + "/e/" + key}
		if c.Where != "" {
			og.Description += ", " + c.Where
		}
		if p, ok := posterOf(ev); ok {
			d["Poster"] = p
			og.picture(base, p)
		}
		d["OG"], d["Sheet"] = og, boardSheet
		if me.ID == "" {
			return
		}
		// The dock holds only the viewer and their children.
		dock := dockFor(st, o, me.ID)
		if len(dock.C.Rows) > 0 {
			dock.Open, dock.CSRF = true, a.ses.Token(r)
			d["Dock"] = dock
		}
	})
	if d == nil {
		return false
	}
	a.render(w, r, "visitor", d)
	return true
}
