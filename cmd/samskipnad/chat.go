package main

// The chat on an event's page, and on a group's. It is the same chat
// as the room in Matrix: what is written here goes there as the
// person who wrote it (mirror.go), and what members write there comes
// here (appservice.go).
//
//	GET  /chat?e={uid}   the lines
//	GET  /chat?g={gid}   the same, for a group's own chat
//	POST /chat?e={uid}   something said
//	     /prat           the same, under its Norwegian name
//
// The list asks again when the page's stream says there is a new line
// (live.go). The form is outside the list, so nobody loses what they
// are typing.

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// chatShown is how many of the newest lines a page shows, and how many
// more "Older" brings; chatMost is where that ends.
const (
	chatShown = 50
	chatMost  = 1000
)

// linesHeader is how a page says how many lines it shows by now, with
// whatever else it asks for (the template "linjetal").
const linesHeader = "X-Lines"

// chatLinesAsked is how many lines to show: ?n in the address, or what
// the page says it has.
func chatLinesAsked(r R) int {
	for _, s := range []string{r.FormValue("n"),
		r.Header.Get(linesHeader)} {
		if n, err := strconv.Atoi(s); err == nil {
			return min(max(n, chatShown), chatMost)
		}
	}
	return chatShown
}

type chatLine struct {
	Seq              int // its id on the page: the line you read stays put
	Name, Body, When string
	Matrix, SMS      bool
	by               string
	at               time.Time
}

// chatRun is lines from one person in a row, the way a chat app
// shows them: face, name and time once, the lines under. Day is set
// on the first run of a new day.
type chatRun struct {
	Day, Name, Initial, When string
	Mine                     bool
	Lines                    []chatLine
}

// runGap is how long a pause starts a new run from the same person.
const runGap = 10 * time.Minute

type chatData struct {
	E, G   string // the event, or the group with no event
	Lines  []chatLine
	Runs   []chatRun
	Live   string // what the stream calls this chat (live.go)
	N      int    // at most this many lines
	More   bool   // and there are older ones
	Older  string // the page with more of them, "" when that is all
	Region string // the part of the page that then comes back
	CanSay bool
	Note   note
	Row    bool   // the phone's row goes along, out of band
	CSRF   string // the form's token (guard.go)
}

// Grown: more lines than a page starts with.
func (c chatData) Grown() bool { return c.N > chatShown }

// on says which page the chat stands on: an event's or a group's, or
// the chat's own on a phone (alone).
func (c *chatData) on(page string, alone bool) {
	own := ""
	switch {
	case alone:
		c.Region, own = "#pratside", "chat&"
	case strings.HasPrefix(page, "/e/"):
		c.Region = "#hending"
	case strings.HasPrefix(page, "/g/"):
		c.Region = "#gruppe"
	default:
		return
	}
	if c.More && c.N < chatMost {
		c.Older = fmt.Sprintf("%s?%sn=%d", page, own, c.N+chatShown)
	}
}

// onItsPage is `on` for the chat fetched by itself: htmx says which
// page it is on.
func (c *chatData) onItsPage(r R) {
	u, err := url.Parse(r.Header.Get("HX-Current-URL"))
	if err != nil || !strings.HasPrefix(u.Path, "/e/") &&
		!strings.HasPrefix(u.Path, "/g/") {
		return
	}
	c.on(u.EscapedPath(), u.Query().Has("chat"))
}

// Latest is the newest line, for the chat's row on a phone; nil when
// nothing has been said.
func (c chatData) Latest() *chatLine {
	if len(c.Lines) == 0 {
		return nil
	}
	return &c.Lines[len(c.Lines)-1]
}

// runs groups lines into runs, as `me` sees them.
func runs(lines []chatLine, me string, now time.Time) []chatRun {
	var out []chatRun
	var prev chatLine
	for i, l := range lines {
		day := dayWord(l.at, now)
		newDay := i == 0 || day != dayWord(prev.at, now)
		if newDay || l.by != prev.by || l.at.Sub(prev.at) > runGap {
			out = append(out, newRun(l, me))
			if newDay {
				out[len(out)-1].Day = day
			}
		}
		out[len(out)-1].Lines = append(out[len(out)-1].Lines, l)
		prev = l
	}
	return out
}

func newRun(l chatLine, me string) chatRun {
	return chatRun{Name: l.Name, Mine: l.by == me,
		Initial: initial(l.Name), When: l.at.Format("15:04")}
}

// dayWord names a day the way a chat does: today, yesterday, a date.
func dayWord(t, now time.Time) string {
	switch t.Format("2006-01-02") {
	case now.Format("2006-01-02"):
		return "Today"
	case now.AddDate(0, 0, -1).Format("2006-01-02"):
		return "Yesterday"
	}
	return t.Format("Monday 2 January")
}

// initial is the first letter of a name, for the face.
func initial(name string) string {
	for _, r := range name {
		return strings.ToUpper(string(r))
	}
	return "?"
}

// chatFor is the chat of an event (uid) or of a group (uid ""), as
// `me` sees it, the newest n lines. ok is false when me may not see
// it.
func chatFor(st State, gid, uid, me string, n int) (chatData, bool) {
	d := chatData{E: uid, Live: liveChatName(gid, uid), N: n}
	if uid == "" {
		d.G = gid
	}
	ev, isEvent := st.Events[uid]
	switch {
	case uid != "" && !isEvent:
		return d, false
	case uid != "" && ev.Group != gid:
		return d, false
	case uid == "" && !st.Related(gid, me):
		return d, false
	case uid != "" && !st.Related(gid, me) && ev.Privacy != "public":
		return d, false
	}
	d.CanSay = st.checkMessage(me, Message{Group: gid, Event: uid,
		Body: "."}) == nil
	all := st.Chat[chatKey(gid, uid)]
	if len(all) > n {
		all, d.More = all[len(all)-n:], true
	}
	oslo, _ := time.LoadLocation("Europe/Oslo")
	now := time.Now().In(oslo)
	today := now.Format("2006-01-02")
	for _, s := range all {
		at := s.At.In(oslo)
		when := at.Format("15:04")
		if at.Format("2006-01-02") != today {
			when = at.Format("Mon 2 Jan 15:04")
		}
		d.Lines = append(d.Lines, chatLine{Seq: s.Seq,
			Name: st.People[s.By].Name, Body: s.Body,
			When: when, Matrix: s.Matrix != "",
			SMS: s.SMS != "", by: s.By, at: at})
	}
	d.Runs = runs(d.Lines, me, now)
	return d, true
}

// chatPlace reads which chat a request is about.
func chatPlace(st State, r R) (gid, uid string) {
	if uid = r.FormValue("e"); uid != "" {
		return st.Events[uid].Group, uid
	}
	return r.FormValue("g"), ""
}

func (a *App) chatLines(w W, r R) {
	me, ok := a.me(r)
	if !ok {
		toSignIn(w, r)
		return
	}
	var d chatData
	a.s.Read(func(st State, _ []Entry) {
		gid, uid := chatPlace(st, r)
		d, ok = chatFor(st, gid, uid, me.ID, chatLinesAsked(r))
	})
	if !ok {
		http.NotFound(w, r)
		return
	}
	d.Row = true
	d.onItsPage(r)
	fragment(w, "pratliste", d)
}

func (a *App) chatSay(w W, r R) {
	me, ok := a.me(r)
	if !ok {
		toSignIn(w, r)
		return
	}
	var gid, uid string
	a.s.Read(func(st State, _ []Entry) {
		gid, uid = chatPlace(st, r)
	})
	body := strings.TrimSpace(r.FormValue("body"))
	err := a.s.Append(me.ID, OpMessage,
		Message{Group: gid, Event: uid, Body: body})
	back := "/g/" + gid
	if uid != "" {
		back = "/e/" + uid
	}
	if !hx(r) {
		fail(w, r, back, err)
		return
	}
	var d chatData
	a.s.Read(func(st State, _ []Entry) {
		d, ok = chatFor(st, gid, uid, me.ID, chatLinesAsked(r))
	})
	if !ok {
		http.NotFound(w, r)
		return
	}
	d.Row = true
	d.onItsPage(r)
	if err != nil {
		d.Note = note{Msg: sentence(err.Error()), Bad: true}
	}
	d.CSRF = a.ses.Token(r)
	fragment(w, "prat", d)
}
