package main

// The product, built the way kjernekraft builds a page: a greeting and
// one briefing sentence on top, and tiles under it (ruter.css). On
// your week you pick a clock mark, and the Answer tile beside the list
// fills with that event. The server draws everything and htmx swaps it
// in; an answer comes back as the whole page region it was sent from,
// so no part of the page is left telling the old story.
//
//	/               your week; ?vald={key} is the row picked
//	/groups         your groups; /g/{gid} is one of them
//	/g/{gid}/run    running it, for its organizers (rungroup.go)
//	/create         a new event: a title, and a sentence under it
//	/e/{key}        one event, with who's coming in tabs
//	/dokk/{key}     the dock, for a visitor who may answer
//	/answer         an answer; replies with what it was sent from
//	/join/{invite}  joining from a link
//
// The developer page is at /dev.

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

type App struct {
	s     *Store
	ses   *Sessions
	pk    *Passkeys
	sec   *Secrets // calendar links, recovery codes (secrets.go)
	files *Files
	dev   bool         // the developer shortcuts (-dev)
	links *Links       // members' own Matrix accounts
	mx    *Mirror      // nil: no homeserver, so nothing to link to
	sms   *SMS         // nil: no texts (sms.go)
	subs  *Submissions // events sent to boards (submit.go)

	sched *Schedule // nil: neither Matrix nor texts
	clock *devClock // moved only with -dev
}

// Plain words for the three ways of taking part: in a sentence, and
// on a switch.
var modes = []struct{ Mode, Name, Short string }{
	{JoinInvite, "Everyone is asked", "Asked"},
	{JoinRestricted, "People book a place", "Book a place"},
	{JoinFree, "Anyone can come", "Anyone"},
}

type choice struct {
	N    int
	Name string
}

// untilEnd is the length choice that asks for an end day instead:
// a camp, a tournament weekend, a trip.
const untilEnd = -1

// The choices inside the new-event sentence.
var (
	lengths = []choice{{30, "for 30 minutes"}, {45, "for 45 minutes"},
		{60, "for an hour"}, {90, "for an hour and a half"},
		{120, "for two hours"}, {180, "for three hours"},
		{untilEnd, "until"}}
	repeats = []choice{{1, "once"}, {4, "every week, 4 times"},
		{10, "every week, 10 times"}, {20, "every week, 20 times"},
		{40, "every week, 40 times"}}
)

// What people see when something is missing. They are sentences for
// people, so they start with a capital and end with a full stop.
var (
	errNoGroup = errors.New("Give the group a name.")
	errNoName  = errors.New("Tell us your name.")
	errNobody  = errors.New(
		"Tick yourself, or add a child, so someone takes part.")
)

// defaultMode is how a group's new events are joined. Groups made
// before groups had a default (the team in the seed, old logs) ask
// everyone, as a team does.
func defaultMode(g Group) string {
	if modeName(g.DefaultJoinMode) == "" {
		return JoinInvite
	}
	return g.DefaultJoinMode
}

func modeName(mode string) string {
	for _, m := range modes {
		if m.Mode == mode {
			return m.Name
		}
	}
	return ""
}

func (a *App) routes(mux *http.ServeMux) {
	h := mux.HandleFunc
	h("GET /{$}", a.home)
	h("POST /new", a.newGroup)
	h("GET /groups", a.groups)
	h("GET /g/{gid}", a.group)
	h("GET /g/{gid}/run", a.runGroup)
	h("POST /g/{gid}/run", a.saveGroup)
	h("GET /create", a.createForm)
	h("POST /create", a.create)
	h("GET /e/{key...}", a.event)
	h("GET /dokk/{key...}", a.dock)
	h("GET /join/{invite}", a.joinForm)
	h("POST /join/{invite}", a.join)
	h("POST /answer", a.answer)
	h("GET /you", a.you)
	h("POST /title/{key...}", a.title)
	h("POST /where/{key...}", a.where)
	h("POST /papers/{key...}", a.papers)
	h("POST /poster/{key...}", a.poster)
	h("POST /ask/{key...}", a.ask)
	h("POST /reminders/{key...}", a.reminders)
	h("POST /reply/{key...}", a.reply)
	h("GET /f/{sum}", a.serveFile)
	h("GET /ics/{key...}", a.eventCal)
	// The chat answers at both names, like recovery (recover.go).
	for _, p := range []string{"/chat", "/prat"} {
		h("GET "+p, a.chatLines)
		h("POST "+p, a.chatSay)
	}
	h("POST /you/matrix", a.linkMatrix)
	// The script that makes and uses passkeys (passkey.js).
	// Our own scripts: passkeys, and the section mark in the header.
	mux.Handle("GET /static/samskipnad/", http.StripPrefix(
		"/static/samskipnad/", http.FileServerFS(scripts)))
	if !a.dev {
		return
	}
	// A demo shortcut: be anyone in the log. Not for a real server.
	h("GET /dev/signin", func(w W, r R) {
		a.ses.Set(w, r.FormValue("as"))
		http.Redirect(w, r, onSite(r.FormValue("to")),
			http.StatusSeeOther)
	})
	// Another: any page in a phone-sized frame, for a laptop screen.
	h("GET /dev/phone", func(w W, r R) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		phone.Execute(w, onSite(r.FormValue("p")))
	})
}

var phone = template.Must(template.New("").Parse(`<!doctype html>
<body style="margin:0;background:gray">
<iframe src="{{.}}" style="border:0;width:390px;height:100vh;
display:block"></iframe>`))

// onSite keeps a redirect on this site.
func onSite(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") {
		return "/"
	}
	return p
}

// hx says whether htmx asked, so the answer can be a fragment.
func hx(r R) bool { return r.Header.Get("HX-Request") == "true" }

// me is the signed-in person, if the log still knows them.
func (a *App) me(r R) (Person, bool) {
	id := a.ses.Who(r)
	var p Person
	a.s.Read(func(st State, _ []Entry) { p = st.People[id] })
	return p, id != "" && p.ID == id
}

// render draws a whole page.
func (a *App) render(w W, r R, name string, d map[string]any) {
	me, ok := a.me(r)
	if r.Header.Get("HX-Preloaded") == "true" {
		// Fetched while the pointer rests on the link: kept just
		// long enough for the press that follows, and only while
		// nothing has changed (X-Nytt, from nytt.js).
		w.Header().Set("Cache-Control", "private, max-age=3")
		w.Header().Set("Vary", "HX-Boosted, X-Background, X-Nytt")
	}
	for k, v := range map[string]any{
		"Tab": "", "Err": "", "Me": me, "Host": r.Host,
		"Seq": a.s.Seq(), "Dock": dockData{},
		"SignedIn": ok, "Passkeys": a.pk.count(me.ID),
		"CSRF": a.ses.Token(r)} {
		if _, ok := d[k]; !ok {
			d[k] = v
		}
	}
	fragment(w, name, d)
}

// fragment draws one piece, for htmx to swap in.
func fragment(w W, name string, d any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := product.ExecuteTemplate(w, name, d); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}

func fail(w W, r R, to string, err error) {
	u := to
	if err != nil {
		sep := "?"
		if strings.Contains(to, "?") {
			sep = "&"
		}
		u += sep + "err=" + url.QueryEscape(err.Error())
	}
	http.Redirect(w, r, u, http.StatusSeeOther)
}

// signUp makes a new person from the form's name and signs them in.
func (a *App) signUp(w W, r R) (Person, error) {
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		return Person{}, errNoName
	}
	p := Person{ID: newID("p", 5), Name: name}
	if err := a.s.Append(p.ID, OpPerson, p); err != nil {
		return Person{}, err
	}
	a.ses.Set(w, p.ID)
	return p, nil
}

func firstName(name string) string {
	if f := strings.Fields(name); len(f) > 0 {
		return f[0]
	}
	return name
}

// who is a person as a list shows them.
type who struct {
	ID, Name, With string
}

func whoIs(st State, id string) who {
	p := st.People[id]
	w := who{ID: id, Name: p.Name}
	var gs []string
	for _, g := range p.Guardians {
		gs = append(gs, st.People[g].Name)
	}
	if len(gs) > 0 {
		w.With = "with " + strings.Join(gs, " and ")
	}
	return w
}

// ---------- start a group ----------

func (a *App) home(w W, r R) {
	me, ok := a.me(r)
	switch {
	case !ok && hx(r) && r.FormValue("vald") != "":
		// A row pressed on a week whose sign-in is gone: the front
		// page has no such part to give back.
		toSignIn(w, r)
	case !ok:
		a.render(w, r, "landing", map[string]any{
			"Title": "Samskipnad", "Modes": modes,
			"Samples": samples(), "Err": r.FormValue("err"),
		})
	case r.FormValue("start") != "":
		a.render(w, r, "start", map[string]any{
			"Title": "Start a group", "Modes": modes,
			"Err": r.FormValue("err"), "Tab": "start",
		})
	default:
		a.week(w, r, me, note{})
	}
}

// sample is a made-up event for the front page.
type sample struct {
	title, mode, where, wing string
	day                      time.Weekday
	hh, mm, min, taken, max  int
}

// samples are three made-up rows for the front page, one for each way
// of taking part, drawn with the same clock mark as a real week.
func samples() []weekCard {
	var out []weekCard
	for i, s := range []sample{
		{"Training", modes[0].Name, "Gym hall", "slag-reformer",
			time.Tuesday, 18, 0, 90, 0, 0},
		{"Morning yoga", modes[1].Name, "Studio 2", "slag-yoga",
			time.Wednesday, 7, 15, 60, 9, 12},
		{"Language café", modes[2].Name, "The library", "slag-fascia",
			time.Thursday, 19, 0, 120, 0, 0},
	} {
		out = append(out, s.card(fmt.Sprintf("prove%d", i)))
	}
	return out
}

func (s sample) card(ident string) weekCard {
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), s.hh, s.mm,
		0, 0, time.Local)
	for start.Weekday() != s.day || start.Before(now) {
		start = start.Add(day)
	}
	end := start.Add(time.Duration(s.min) * time.Minute)
	return weekCard{
		Title: s.title, Byline: s.mode, Where: s.where, Wing: s.wing,
		Length:    lengthWords(Occurrence{Start: start, End: end}),
		Clock:     start.Format("15:04"),
		DayAbbrev: strings.ToUpper(start.Format("Mon")[:2]),
		Label:     s.title + ", " + start.Format("Monday 15:04"),
		Form:      NewMark(ident, start, end, s.taken, s.max),
	}
}

// you is your own page: your passkeys, and signing out.
func (a *App) you(w W, r R) {
	me, ok := a.me(r)
	if !ok {
		toSignIn(w, r)
		return
	}
	var kids []who
	a.s.Read(func(st State, _ []Entry) {
		for _, id := range st.Children(me.ID) {
			kid := who{ID: id, Name: st.People[id].Name}
			kids = append(kids, kid)
		}
	})
	d := map[string]any{
		"Title": me.Name, "Kids": folkOf(kids), "Tab": "you",
		"Feed":  a.feedLink(r, personFeed(me.ID)),
		"Codes": a.sec.CodesLeft(me.ID),
		"Back":  r.FormValue("back") != "", "Err": r.FormValue("err"),
		"Sent": a.sentBy(me.ID), "JustSent": r.FormValue("sent") != ""}
	if t := a.smsForms(me, kids); t != nil {
		d["Texts"] = t
	}
	if a.mx != nil && a.links != nil {
		d["Matrix"] = map[string]any{
			"Linked":  a.links.Of(me.ID).MXID,
			"Waiting": a.links.Waiting(me.ID, time.Now()),
			"Bot":     a.mx.bot,
		}
	}
	a.render(w, r, "you", d)
}

func (a *App) newGroup(w W, r R) {
	const back = "/?start=1"
	name := oneLine(r.FormValue("group"))
	mode := r.FormValue("mode")
	if name == "" || modeName(mode) == "" {
		fail(w, r, back, errNoGroup)
		return
	}
	me, ok := a.me(r)
	if !ok {
		var err error
		if me, err = a.signUp(w, r); err != nil {
			fail(w, r, back, err)
			return
		}
	}
	g := Group{
		ID:              newID("g", 4),
		Name:            name,
		Organizers:      []string{me.ID},
		Members:         []string{},
		DefaultJoinMode: mode,
		Invite:          newID("", 9),
	}
	if err := a.s.Append(me.ID, OpGroup, g); err != nil {
		fail(w, r, back, err)
		return
	}
	http.Redirect(w, r, "/g/"+g.ID, http.StatusSeeOther)
}

// ---------- groups ----------

// A group's colour is the wing down the left edge of its rows: the
// mark kjernekraft gives a kind of class (.slag-*). Four of them,
// picked from the group's id.
var wings = []string{"slag-yoga", "slag-pilates", "slag-reformer",
	"slag-fascia"}

func wing(gid string) string {
	h := fnv.New32a()
	h.Write([]byte(gid))
	return wings[h.Sum32()%uint32(len(wings))]
}

type groupRow struct {
	G         Group
	Wing      string
	Count     int
	Organizer bool
}

func groupRows(st State, me string) []groupRow {
	var rows []groupRow
	for _, g := range st.Groups {
		if st.Related(g.ID, me) {
			rows = append(rows, groupRow{g, wing(g.ID),
				len(g.Members), st.organizes(g.ID, me)})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].G.Name < rows[j].G.Name
	})
	return rows
}

func (a *App) groups(w W, r R) {
	me, ok := a.me(r)
	if !ok {
		toSignIn(w, r)
		return
	}
	var rows []groupRow
	runs := 0
	a.s.Read(func(st State, _ []Entry) { rows = groupRows(st, me.ID) })
	for _, g := range rows {
		if g.Organizer {
			runs++
		}
	}
	a.render(w, r, "groups", map[string]any{
		"Title": "Groups", "Rows": rows, "Runs": runs, "Tab": "groups"})
}

func (a *App) group(w W, r R) {
	me, ok := a.me(r)
	gid := r.PathValue("gid")
	var d map[string]any
	seq := a.s.Seq()
	a.s.Read(func(st State, _ []Entry) {
		g, exists := st.Groups[gid]
		if !exists || !ok || !st.Related(gid, me.ID) {
			return
		}
		org := st.organizes(gid, me.ID)
		var people []who
		for _, id := range g.Members {
			people = append(people, whoIs(st, id))
		}
		byName(people)
		now := time.Now()
		var rows []weekCard
		for _, ev := range sortedEvents(st) {
			if ev.Group != gid {
				continue
			}
			// Two weeks here, so the date says which Tuesday;
			// the group's name would only repeat the title.
			for _, o := range ev.Between(now, now.Add(14*day)) {
				c := card(st, o, me.ID, org)
				c.Byline, c.Use = c.Date, "link"
				c.State, c.Asks = stateWords(c)
				rows = append(rows, c)
			}
		}
		sortCards(rows)
		d = map[string]any{
			"Title": g.Name, "G": g, "Wing": wing(g.ID),
			"Organizer": org, "Rows": rows,
			"People": folkOf(people),
			"Err":    r.FormValue("err"), "Tab": "groups",
			"Seq": seq, "Live": liveName(liveGroup, gid),
		}
		if len(rows) > 0 {
			d["Next"] = rows[0]
		}
		c, ok := chatFor(st, gid, "", me.ID, chatLinesAsked(r))
		if ok {
			c.CSRF = a.ses.Token(r)
			c.on("/g/"+gid, r.URL.Query().Has("chat"))
			d["Chat"] = c
			d["Back"], d["BackTo"] = "/g/"+gid, g.Name
		}
		if g.Board {
			d["Posters"] = boardPosters(boardWeek(st, gid, now), 2)
		}
		d["Asks"] = remindersInShort(g)
	})
	if d == nil {
		a.groupElsewhere(w, r, gid)
		return
	}
	// ?chat is the chat on a page of its own, for a phone.
	if _, ok := d["Chat"]; ok && r.URL.Query().Has("chat") {
		a.render(w, r, "pratside", d)
		return
	}
	d["Feed"] = a.feedLink(r, groupFeed(gid))
	d["Waiting"] = a.waitingFor(gid)
	a.render(w, r, "group", d)
}

// waitingFor counts the events sent to a group's board that nobody
// has answered.
func (a *App) waitingFor(gid string) int {
	return len(a.subs.list(func(s Submission) bool {
		return s.Group == gid && s.Status == subWaiting
	}))
}

// ---------- a new event ----------

// eventForm is what the form shows: the groups you may choose
// from, and whatever was typed, so a refusal keeps it.
type eventForm struct {
	Mine                     []Group
	G                        Group
	Title, Date, Time, Where string
	EndDate, EndTime         string // when Minutes is untilEnd
	Minutes, Times           int
	Max                      string
	Join, Err                string
	CSRF                     string // the form token (guard.go)
	Modes                    any
	Lengths, Repeats         []choice
}

func newEventForm(mine []Group, g Group) eventForm {
	return eventForm{
		Mine: mine, G: g, Minutes: 60, Times: 1,
		Date:    time.Now().Add(day).Format("2006-01-02"),
		Time:    "18:00",
		EndDate: time.Now().Add(3 * day).Format("2006-01-02"),
		EndTime: "15:00",
		Join:    defaultMode(g),
		Modes:   modes, Lengths: lengths, Repeats: repeats,
	}
}

// minutesUntil is the length of an event that ends on another day.
// Both ends are wall-clock times where the group is, so a camp over
// the night summer time starts is an hour shorter, as it really is.
func minutesUntil(start, end, zone string) (int, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return 0, err
	}
	const at = "2006-01-02T15:04"
	s, err1 := time.ParseInLocation(at, start, loc)
	e, err2 := time.ParseInLocation(at, end, loc)
	switch {
	case err1 != nil || err2 != nil:
		return 0, errors.New("Give the day and time it ends.")
	case !e.After(s):
		return 0, errors.New("It has to end after it starts.")
	}
	return int(e.Sub(s).Minutes()), nil
}

func (a *App) mine(me string) []Group {
	var mine []Group
	a.s.Read(func(st State, _ []Entry) {
		for _, g := range st.Groups {
			if st.organizes(g.ID, me) {
				mine = append(mine, g)
			}
		}
	})
	sort.Slice(mine, func(i, j int) bool {
		return mine[i].Name < mine[j].Name
	})
	return mine
}

func pick(mine []Group, gid string) Group {
	for _, g := range mine {
		if g.ID == gid {
			return g
		}
	}
	return mine[0]
}

func (a *App) createForm(w W, r R) {
	me, ok := a.me(r)
	if !ok {
		toSignIn(w, r)
		return
	}
	mine := a.mine(me.ID)
	if len(mine) == 0 {
		http.Redirect(w, r, "/?start=1", http.StatusSeeOther)
		return
	}
	g := pick(mine, r.FormValue("g"))
	f := newEventForm(mine, g)
	f.CSRF = a.ses.Token(r)
	a.render(w, r, "create", map[string]any{
		"Title": "New event", "Form": f, "Tab": "create",
	})
}

func (a *App) create(w W, r R) {
	me, ok := a.me(r)
	if !ok {
		toSignIn(w, r)
		return
	}
	mine := a.mine(me.ID)
	if len(mine) == 0 {
		http.Redirect(w, r, "/?start=1", http.StatusSeeOther)
		return
	}
	r.ParseForm()
	g := pick(mine, r.FormValue("g"))
	f := newEventForm(mine, g)
	f.CSRF = a.ses.Token(r)
	f.Title = oneLine(r.FormValue("title"))
	f.Date, f.Time = r.FormValue("date"), r.FormValue("time")
	f.Where, f.Max = r.FormValue("location"), r.FormValue("max")
	f.Join = r.FormValue("join")
	fmt.Sscan(r.FormValue("minutes"), &f.Minutes)
	fmt.Sscan(r.FormValue("times"), &f.Times)
	if d := r.FormValue("enddate"); d != "" {
		f.EndDate, f.EndTime = d, r.FormValue("endtime")
	}

	// eventFromForm reads the developer page's fields; this form
	// says the same things in fewer of them.
	r.Form.Set("g", g.ID)
	r.Form.Set("start", f.Date+"T"+f.Time)
	var err error
	if f.Minutes == untilEnd {
		var n int
		n, err = minutesUntil(f.Date+"T"+f.Time,
			f.EndDate+"T"+f.EndTime, "Europe/Oslo")
		r.Form.Set("minutes", fmt.Sprint(n))
	}
	if modeName(f.Join) == "" {
		r.Form.Set("join", defaultMode(g))
	}
	if f.Join == JoinFree {
		r.Form.Set("public", "on") // anyone can come: say so openly
	}
	var ev Event
	if err == nil {
		err = goodTitle(f.Title)
	}
	if err == nil {
		ev, err = eventFromForm(r)
	}
	if err == nil {
		err = a.s.Append(me.ID, OpEvent, ev)
	}
	switch {
	case err != nil && hx(r):
		f.Err = sentence(err.Error())
		fragment(w, "nyhending", f)
	case err != nil:
		fail(w, r, "/create?g="+url.QueryEscape(g.ID), err)
	default:
		moveTo(w, r, "/g/"+g.ID)
	}
}

// moveTo sends you on after a form. A browser on its own follows a
// redirect. htmx is told the address and goes there the way a boosted
// link would, also down to a #part, which a redirect loses.
func moveTo(w W, r R, path string) {
	if !hx(r) {
		http.Redirect(w, r, path, http.StatusSeeOther)
		return
	}
	show := "window:top"
	if strings.Contains(path, "#") {
		show = "none"
	}
	loc, _ := json.Marshal(map[string]string{"path": path,
		"target": "main", "select": "main",
		"swap": "outerHTML show:" + show})
	w.Header().Set("HX-Location", string(loc))
}

// sentence turns the log's terse refusals ("an event needs a title")
// into something said to a person.
func sentence(s string) string {
	if s == "" {
		return s
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

// ---------- one event ----------

type listTab struct {
	Key, Name, Href string
	N               int
	On              bool
}

// The lists on an event, by what Roster shows. Empty ones are left
// out, except the first.
var tabWords = map[string][]struct{ Key, Name string }{
	JoinInvite: {{"accepted", "Coming"}, {"waiting", "Waiting"},
		{"tentative", "Maybe"}, {"declined", "Not coming"},
		{"needs-action", "No answer"}},
	JoinRestricted: {{"accepted", "Booked"}, {"waiting", "Waiting"}},
	JoinFree:       {{"accepted", "Coming"}},
}

// see finds an occurrence the viewer may look at.
func see(st State, key, me string) (Occurrence, bool) {
	o, found := findOccurrence(st, key)
	ev := o.Event
	ok := found && (st.Related(ev.Group, me) || ev.Privacy == "public")
	return o, ok
}

func (a *App) event(w W, r R) {
	a.eventPage(w, r, r.PathValue("key"), nil)
}

// eventPage draws one event. notes are what the forms on it have to
// say after they were sent, by the form's id.
func (a *App) eventPage(w W, r R, key string, notes map[string]note) {
	me, ok := a.me(r)
	if !ok {
		// A visitor: an event on a board, or the way in.
		if r.Method == http.MethodGet &&
			a.visitorEvent(w, r, key, Person{}) {
			return
		}
		toSignIn(w, r)
		return
	}
	// Someone not in the group sees a public event as a visitor
	// does: never the names of the people coming.
	if a.visitorEvent(w, r, key, me) {
		return
	}
	var d map[string]any
	seq := a.s.Seq()
	a.s.Read(func(st State, _ []Entry) {
		o, ok := see(st, key, me.ID)
		if !ok {
			return
		}
		ev := o.Event
		by := map[string][]who{}
		count := map[string]int{}
		for _, l := range st.Roster(o) {
			p := whoIs(st, l.Person.ID)
			by[l.Shown] = append(by[l.Shown], p)
			count[l.Shown]++
		}
		words, known := tabWords[ev.JoinMode]
		if !known {
			words = tabWords[JoinFree]
		}
		chosen := shownTab(r)
		var tabs []listTab
		on := 0
		for i, t := range words {
			n := len(by[t.Key])
			if i > 0 && n == 0 {
				continue
			}
			if t.Key == chosen {
				on = len(tabs)
			}
			tabs = append(tabs, listTab{t.Key, t.Name,
				"/e/" + key + "?fane=" + t.Key, n, false})
		}
		tabs[on].On = true
		list := by[tabs[on].Key]
		if tabs[on].Key != "waiting" {
			byName(list)
		}
		// The answers are on the page itself (the Answer tile), so
		// the dock stays shut here.
		dock := dockFor(st, o, me.ID)
		org := st.organizes(ev.Group, me.ID)
		d = map[string]any{
			"Title": ev.Title, "C": dock.C,
			"SvarNote": notes["svar"],
			"Tabs":     tabs, "List": folkOf(list),
			"Summary": summary(ev.JoinMode, ev.MaxAttendees, count),
			"Tab":     "week", "Key": key, "Org": org,
			"Err": r.FormValue("err"),
			"Seq": seq, "Live": liveName(liveGroup, ev.Group),
			"Place":  placeOf(ev),
			"Papers": papersOf(ev),
			"Forms":  formsFor(st, o, dock.C, notes),
		}
		if p, ok := posterOf(ev); ok {
			d["Poster"] = p
		}
		c, ok := chatFor(st, ev.Group, ev.UID, me.ID,
			chatLinesAsked(r))
		if ok {
			c.CSRF = a.ses.Token(r)
			c.on("/e/"+key, r.URL.Query().Has("chat"))
			d["Chat"] = c
			d["Back"], d["BackTo"] = "/e/"+key, ev.Title
		}
		if org {
			e := editFor(ev, notes)
			e.Remind = eventRemindForm(st, ev, key)
			e.Remind.Note = notes["paaminning"]
			e.Remind.CSRF = a.ses.Token(r)
			d["Edit"] = e
			d["Answers"] = answersOf(st, o)
		}
	})
	if d == nil {
		http.NotFound(w, r)
		return
	}
	// ?chat is the chat on a page of its own, for a phone, where the
	// event page shows the chat as one row.
	if _, ok := d["Chat"]; ok && r.URL.Query().Has("chat") {
		a.render(w, r, "pratside", d)
		return
	}
	a.render(w, r, "event", d)
}

// shownTab is the list an event page shows: the one asked for, or,
// when a form on the page was sent, or the page asks again by itself
// (live.go), the one that was open then.
func shownTab(r R) string {
	t := r.FormValue("fane")
	asked := r.Method == "GET" && r.Header.Get(backgroundHeader) == ""
	if t != "" || asked {
		return t
	}
	u, err := url.Parse(r.Header.Get("HX-Current-URL"))
	if err != nil {
		return ""
	}
	return u.Query().Get("fane")
}

// ---------- the dock ----------

type dockButton struct {
	Label, Status, Class string
	Pressed              bool
}

// dockData is the dock for one occurrence: what it is, the seats, and
// a row of buttons for you and for each child you answer for.
type dockData struct {
	C     weekCard
	Day   string
	Open  bool
	Msg   string
	Bad   bool
	Seats []bool // one cell per place; lit is taken
	Taken int
	Max   int
	Line  string // where things stand, when nothing went wrong
	CSRF  string // the form token (guard.go)
}

func dockFor(st State, o Occurrence, me string) dockData {
	c := card(st, o, me, st.organizes(o.Event.Group, me))
	d := dockData{C: c, Day: o.Start.Format("Monday 2 January"),
		Max: o.Event.MaxAttendees, Taken: c.taken, Line: standing(c)}
	if c.Until != "" {
		d.Day = c.Date + " – " + c.Until
	}
	if d.Max > 0 && d.Max <= 40 {
		for i := range d.Max {
			d.Seats = append(d.Seats, i < d.Taken)
		}
	}
	return d
}

// standing says where each person in the dock stands, or for an
// organizer how the whole event stands.
func standing(c weekCard) string {
	if c.Organize {
		return c.Summary + "."
	}
	var parts []string
	for _, row := range c.Rows {
		switch row.Shown {
		case "accepted", "tentative", "declined", "waiting":
		default:
			continue
		}
		if row.Label == "" {
			continue
		}
		word := row.Label
		if word == "maybe" {
			word = "a maybe"
		}
		s := row.Who.Name + " is " + word
		if row.Self {
			s = "You're " + word
		}
		if row.Waiting > 0 {
			s += fmt.Sprintf(", number %d", row.Waiting)
		}
		parts = append(parts, s+".")
	}
	return strings.Join(parts, " ")
}

func (a *App) dock(w W, r R) {
	me, ok := a.me(r)
	key := r.PathValue("key")
	var d dockData
	found := false
	if ok && key != "" {
		a.s.Read(func(st State, _ []Entry) {
			var o Occurrence
			if o, found = see(st, key, me.ID); found {
				d = dockFor(st, o, me.ID)
				d.Open, d.CSRF = true, a.ses.Token(r)
			}
		})
	}
	if key != "" && !found {
		http.NotFound(w, r)
		return
	}
	fragment(w, "dokk", d) // an empty key closes it
}

// ---------- joining from a link ----------

func (a *App) byInvite(invite string) (Group, bool) {
	var g Group
	found := false
	a.s.Read(func(st State, _ []Entry) {
		for _, x := range st.Groups {
			if x.Invite != "" && x.Invite == invite {
				g, found = x, true
			}
		}
	})
	return g, found
}

func (a *App) joinForm(w W, r R) {
	g, ok := a.byInvite(r.PathValue("invite"))
	me, signedIn := a.me(r)
	d := map[string]any{"Title": "Join", "OK": ok,
		"Err": r.FormValue("err"), "SignedIn": signedIn}
	if ok {
		a.s.Read(func(st State, _ []Entry) {
			d["Inviter"] = st.People[g.Organizers[0]].Name
			d["Member"] = signedIn && st.isMember(g.ID, me.ID)
		})
		d["Title"] = "Join " + g.Name
		d["G"] = g
		d["Wing"] = wing(g.ID)
		d["Count"] = len(g.Members)
	}
	a.render(w, r, "join", d)
}

func (a *App) join(w W, r R) {
	invite := r.PathValue("invite")
	back := "/join/" + invite
	g, ok := a.byInvite(invite)
	if !ok {
		fail(w, r, back, nil)
		return
	}
	r.ParseForm()
	var kids []string
	for _, k := range r.Form["child"] {
		if k = strings.TrimSpace(k); k != "" {
			kids = append(kids, k)
		}
	}
	self := r.FormValue("self") != ""
	if !self && len(kids) == 0 {
		fail(w, r, back, errNobody)
		return
	}
	me, signedIn := a.me(r)
	if !signedIn {
		var err error
		if me, err = a.signUp(w, r); err != nil {
			fail(w, r, back, err)
			return
		}
	}
	var joiners []string
	if self {
		joiners = append(joiners, me.ID)
	}
	for _, k := range kids {
		child := Person{ID: newID("p", 5), Name: k,
			Guardians: []string{me.ID}}
		if err := a.s.Append(me.ID, OpPerson, child); err != nil {
			fail(w, r, back, err)
			return
		}
		joiners = append(joiners, child.ID)
	}
	for _, id := range joiners {
		j := Join{Group: g.ID, Person: id, Invite: invite}
		if err := a.s.Append(me.ID, OpJoin, j); err != nil {
			fail(w, r, back, err)
			return
		}
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// ---------- your week ----------

type answerRow struct {
	Who     who
	Self    bool
	Label   string
	Status  string // the answer given, or needs-action
	Shown   string // what the roster makes of it: waiting, say
	Waiting int
	Buttons []dockButton
	Switch  []dockButton // the event page's switch (answerSwitch)
}

// answerSwitch is one person's answer as a switch: every answer they
// can give, side by side, the one given pressed. Nothing is pressed
// until they answer.
func answerSwitch(mode, status, shown string) []dockButton {
	segs := []dockButton{{Label: "Coming", Status: "accepted"},
		{Label: "Not coming", Status: "declined"}}
	switch mode {
	case JoinInvite:
		segs = []dockButton{segs[0],
			{Label: "Maybe", Status: "tentative"}, segs[1]}
	case JoinRestricted:
		segs[0].Label, segs[1].Label = "Booked", "Not booked"
	}
	for i := range segs {
		segs[i].Pressed = segs[i].Status == status
		if segs[i].Status == "accepted" && shown == "waiting" {
			segs[i].Label = "Waiting"
		}
	}
	return segs
}

// weekCard is one occurrence as the viewer sees it.
type weekCard struct {
	Key, UID, RID, Anchor    string
	Title, Desc, Time, Where string
	Date                     string
	Group                    Group
	Wing                     string
	Seats, Summary           string
	Byline                   string // under the title in a row
	Rows                     []answerRow
	Organize                 bool
	Length                   string // "90 min", "3 days"
	Until                    string // the last day, if not the first
	UntilClock               string
	Place                    string // which list on the week
	// Use is what a row does: "pick" fills the Answer tile, "link"
	// opens the event, "" nothing. On is the row picked.
	Use            string
	On             bool
	State          string // where you stand, on the row
	Asks           bool   // State asks for your answer
	start          time.Time
	taken, missing int

	// kjernekraft's clock mark (dagmerke), by its own field names.
	Form             Mark
	DayAbbrev, Clock string
	Label            string
	IsToday          bool
}

type section struct {
	Title string
	Rows  []weekCard
}

// stateWords is what a row says about you and your children: who still
// has to answer, or where everyone stands, or the places left.
func stateWords(c weekCard) (words string, asks bool) {
	if c.Place == "ask" {
		var names []string
		for _, row := range c.Rows {
			switch {
			case row.Status != "needs-action":
			case row.Self:
				names = append([]string{"you"}, names...)
			default:
				names = append(names, firstName(row.Who.Name))
			}
		}
		if len(names) == 1 && names[0] == "you" {
			return "Answer", true
		}
		return "Answer for " + andList(names), true
	}
	if s := standing(c); s != "" {
		return upperFirst(s), false
	}
	return upperFirst(c.Seats), false
}

// answerTile is the Answer tile on the week, for the event picked.
type answerTile struct {
	C    weekCard
	Sum  string // how many are coming
	Idle bool   // nobody picked it: a phone keeps it shut
	Note note
	CSRF string // the form token (guard.go)
}

// tileFor draws the tile for one occurrence.
func tileFor(st State, o Occurrence, me string) answerTile {
	count := map[string]int{}
	for _, l := range st.Roster(o) {
		count[l.Shown]++
	}
	return answerTile{C: card(st, o, me, false),
		Sum: upperFirst(summary(o.Event.JoinMode,
			o.Event.MaxAttendees, count))}
}

// tile is the Answer tile for key, if me may see the event.
func (a *App) tile(r R, key, me string) (answerTile, bool) {
	var t answerTile
	found := false
	a.s.Read(func(st State, _ []Entry) {
		var o Occurrence
		if o, found = see(st, key, me); found {
			t = tileFor(st, o, me)
		}
	})
	t.CSRF = a.ses.Token(r)
	return t, found
}

// week draws your week. ?vald= is the row picked, and "shut" the cross
// on a phone: the same row, with the sheet away. said is what the
// Answer tile has to say after an answer.
func (a *App) week(w W, r R, me Person, said note) {
	lists := map[string][]weekCard{}
	var groups []groupRow
	seq := a.s.Seq()
	a.s.Read(func(st State, _ []Entry) {
		groups = groupRows(st, me.ID)
		now := time.Now()
		for _, ev := range sortedEvents(st) {
			if !st.Related(ev.Group, me.ID) {
				continue
			}
			org := st.organizes(ev.Group, me.ID)
			// Seven days, so no weekday comes twice: the mark
			// shows the day and nothing more.
			for _, o := range ev.Between(now, now.Add(7*day)) {
				c := card(st, o, me.ID, org)
				lists[c.Place] = append(lists[c.Place], c)
			}
		}
	})
	// One list in time order: what you answer for and what you are
	// on. Places you could take come after it.
	soon := append(append([]weekCard{}, lists["ask"]...),
		lists["coming"]...)
	sortCards(soon)
	sortCards(lists["ask"])
	sortCards(lists["free"])
	picked := pickRow(r.FormValue("vald"), lists["ask"], soon,
		lists["free"])
	var sections []section
	for _, s := range []section{
		{"This week", soon}, {"Free places", lists["free"]},
	} {
		if len(s.Rows) > 0 {
			markRows(s.Rows, picked)
			sections = append(sections, s)
		}
	}
	// The briefing: what is next, and how many answers are missing.
	missing := 0
	for _, c := range lists["ask"] {
		missing += c.missing
	}
	d := map[string]any{
		"Title": "Your week", "Hello": "Hi, " + firstName(me.Name),
		"Sections": sections, "Groups": groups, "Missing": missing,
		"Err": r.FormValue("err"), "Tab": "week",
		"Seq": seq, "Live": liveWeek,
	}
	if len(soon) > 0 {
		d["Next"] = soon[0]
	}
	if t, ok := a.tile(r, picked, me.ID); ok {
		t.Idle = r.FormValue("vald") != picked ||
			r.FormValue("shut") != ""
		t.Note = said
		d["Tile"] = t
	}
	a.render(w, r, "week", d)
}

// pickRow is the row the Answer tile starts on: the one asked for if
// it is there, or else the first that has one, in the lists' order.
func pickRow(want string, lists ...[]weekCard) string {
	first := ""
	for _, l := range lists {
		for _, c := range l {
			if c.Key == want {
				return want
			}
			if first == "" {
				first = c.Key
			}
		}
	}
	return first
}

// markRows readies rows for the week: they fill the Answer tile, say
// where you stand, and one of them is the one picked.
func markRows(rows []weekCard, picked string) {
	for i := range rows {
		rows[i].Use, rows[i].On = "pick", rows[i].Key == picked
		rows[i].State, rows[i].Asks = stateWords(rows[i])
	}
}

var anchorSafe = strings.NewReplacer("/", "-", ":", "")

// card builds a weekCard: the occurrence, the rows of buttons for
// you and your children, and where on the week it belongs.
func card(st State, o Occurrence, me string, org bool) weekCard {
	ev := o.Event
	c := weekCard{
		Key: o.Key(), UID: ev.UID, RID: o.RID,
		Anchor: anchorSafe.Replace(o.Key()),
		Title:  ev.Title,
		Desc:   ev.Description,
		Where:  ev.Location,
		Time:   o.Start.Format("15:04") + "–" + o.End.Format("15:04"),
		Date:   o.Start.Format("Mon 2 Jan"),
		Group:  st.Groups[ev.Group],
		Byline: st.Groups[ev.Group].Name,
		Wing:   wing(ev.Group),
		Length: lengthWords(o),
		start:  o.Start, Organize: org,
		Clock: o.Start.Format("15:04"),
		IsToday: o.Start.Format("2006-01-02") ==
			time.Now().Format("2006-01-02"),
		DayAbbrev: strings.ToUpper(o.Start.Format("Mon")[:2]),
	}
	lines := map[string]Line{}
	count := map[string]int{}
	for _, l := range st.Roster(o) {
		lines[l.Person.ID] = l
		count[l.Shown]++
	}
	c.taken = count["accepted"]
	c.Seats = seatsLeft(ev.MaxAttendees, count)
	// The dial holds twelve hours. Anything longer fills it.
	end := o.End
	if end.Sub(o.Start) > 12*time.Hour {
		end = o.Start.Add(12 * time.Hour)
	}
	c.Form = NewMark(c.Anchor, o.Start, end, c.taken, ev.MaxAttendees)
	if o.Days() > 1 {
		c.Until = o.End.Format("Mon 2 Jan")
		c.UntilClock = o.End.Format("15:04")
	}
	c.Label = fmt.Sprintf("%s, %s %s", ev.Title, c.Date, c.Clock)
	in := false
	for _, id := range append([]string{me}, st.Children(me)...) {
		if ev.JoinMode != JoinFree && !st.isMember(ev.Group, id) {
			continue
		}
		status := "needs-action"
		if rep, ok := st.Replies[o.Key()][id]; ok {
			status = rep.Status
		}
		shown, waiting := status, 0
		if l, ok := lines[id]; ok {
			shown, waiting = l.Shown, l.Waiting
		}
		if status == "needs-action" {
			c.missing++
		}
		if status == "accepted" || status == "tentative" ||
			status == "declined" && ev.JoinMode == JoinInvite {
			in = true
		}
		c.Rows = append(c.Rows, answerRow{
			Who: whoIs(st, id), Self: id == me,
			Status: status, Shown: shown, Waiting: waiting,
			Label:   statusWord(ev.JoinMode, shown),
			Buttons: dockButtons(ev.JoinMode, status),
			Switch:  answerSwitch(ev.JoinMode, status, shown),
		})
	}
	if org {
		c.Summary = summary(ev.JoinMode, ev.MaxAttendees, count)
	}
	full := ev.MaxAttendees > 0 && c.taken >= ev.MaxAttendees
	switch {
	case ev.JoinMode == JoinInvite && c.missing > 0:
		c.Place = "ask"
	case in || org:
		c.Place = "coming"
	case len(c.Rows) > 0 && !full:
		c.Place = "free"
	}
	return c
}

// lengthWords says how long an occurrence is, the way a row shows it:
// minutes for a class, hours for a long day, days for a camp.
func lengthWords(o Occurrence) string {
	d := o.End.Sub(o.Start)
	switch n := o.Days(); {
	case n > 1:
		return fmt.Sprintf("%d days", n)
	case d < 4*time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	}
	return fmt.Sprintf("%.0f h", d.Hours())
}

// dockButtons are the answers one person can give. A team asks yes,
// maybe or no; a class and a café have one thing to do, and undoing it
// is kjernekraft's red button.
func dockButtons(mode, status string) []dockButton {
	var out []dockButton
	for _, b := range buttons(mode, status) {
		class := "btn"
		switch {
		case mode != JoinInvite && b.Status == "accepted":
			class = "btn-primary"
		case mode != JoinInvite:
			class = "btn-danger"
		}
		out = append(out, dockButton{b.Label, b.Status, class,
			mode == JoinInvite && b.Status == status})
	}
	return out
}

func statusWord(mode, shown string) string {
	switch {
	case shown == "waiting":
		return "waiting"
	case mode == JoinRestricted && shown == "accepted":
		return "booked"
	case mode == JoinRestricted:
		return "not booked"
	case mode == JoinFree && shown != "accepted":
		return ""
	}
	return label(mode, shown)
}

func seatsLeft(seats int, n map[string]int) string {
	left := seats - n["accepted"]
	switch {
	case seats == 0:
		return ""
	case left == 1:
		return "1 place left"
	case left > 1:
		return fmt.Sprintf("%d places left", left)
	case n["waiting"] > 0:
		return fmt.Sprintf("full, %d waiting", n["waiting"])
	}
	return "full"
}

func summary(mode string, seats int, n map[string]int) string {
	var parts []string
	add := func(k, word string) {
		if n[k] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n[k], word))
		}
	}
	switch mode {
	case JoinInvite:
		add("accepted", "coming")
		add("waiting", "waiting")
		add("tentative", "maybe")
		add("declined", "not coming")
		add("needs-action", "not answered")
	case JoinRestricted:
		if seats > 0 {
			parts = append(parts, fmt.Sprintf("%d of %d booked",
				n["accepted"], seats))
		} else {
			add("accepted", "booked")
		}
		add("waiting", "waiting")
	default:
		add("accepted", "coming")
	}
	if len(parts) == 0 {
		return "no answers yet"
	}
	return strings.Join(parts, ", ")
}

func sortCards(cs []weekCard) {
	sort.SliceStable(cs, func(i, j int) bool {
		return cs[i].start.Before(cs[j].start)
	})
}

// answer records one answer. Asked by htmx, it replies with the page
// it was sent from as it now stands, or with a visitor's dock.
func (a *App) answer(w W, r R) {
	me, ok := a.me(r)
	if !ok {
		toSignIn(w, r)
		return
	}
	rsvp := RSVP{
		Event:        r.FormValue("event"),
		RecurrenceID: r.FormValue("rid"),
		For:          r.FormValue("for"),
		Status:       r.FormValue("status"),
	}
	err := a.s.Append(me.ID, OpRSVP, rsvp)
	if !hx(r) {
		back := onSite(r.FormValue("back"))
		if err != nil {
			fail(w, r, back, err)
			return
		}
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	key := occKey(rsvp.Event, rsvp.RecurrenceID)
	// From the event page's own switch: the page comes back whole,
	// with what went wrong under the switch.
	var bad note
	if err != nil {
		bad = note{Msg: sentence(err.Error()), Bad: true}
	}
	switch r.FormValue("page") {
	case "event":
		a.eventPage(w, r, key, map[string]note{"svar": bad})
		return
	case "week": // the Answer tile on the week
		r.Form.Set("vald", key)
		a.week(w, r, me, bad)
		return
	}
	var d dockData
	found := false
	a.s.Read(func(st State, _ []Entry) {
		var o Occurrence
		if o, found = see(st, key, me.ID); found {
			d = dockFor(st, o, me.ID)
			d.Open, d.CSRF = true, a.ses.Token(r)
		}
	})
	if !found {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		d.Msg, d.Bad = err.Error(), true
	}
	fragment(w, "dokk", d)
}

// ---------- templates ----------

// The templates live in product.html beside this file, so
// kjernekraft's markup can be copied in without rewrapping it.
//
//go:embed product.html
var productHTML string

// Our own scripts: making and using passkeys (passkey.js), marking
// the header link for pages below a section (seksjon.js), and the Copy
// buttons (kopi.js), titles you write in (tittel.js), drafts kept when
// a page is drawn again (utkast.js), what is said when a request
// fails (melding.js),
// what shows while one is on its way (ventar.js), the second press
// (stadfest.js), news that came while a page was on its way (nytt.js),
// and htmx itself (lib/README.md).
//
//go:embed passkey.js seksjon.js kopi.js tittel.js utkast.js melding.js
//go:embed ventar.js stadfest.js nytt.js
//go:embed lib/*.js
//go:embed board.css ruter.css
var scripts embed.FS

var product = template.Must(template.New("").Funcs(template.FuncMap{
	// The clock mark's shared parts, as kjernekraft names them.
	// dict hands a small template several things: dict "A" 1 "B" 2.
	"dict": func(kv ...any) map[string]any {
		m := map[string]any{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	},
	"upperFirst":     upperFirst,
	"markIndex":      SkiveIndeks,
	"markSliceCount": SkiveTal,
	"markSilhouette": SilhouettePath,
	"markDayTab":     DayTabPath,
	"markGauge": func() map[string]float64 {
		x, y, r := GaugeCenter()
		return map[string]float64{"X": x, "Y": y, "R": r}
	},
}).Parse(productHTML))
