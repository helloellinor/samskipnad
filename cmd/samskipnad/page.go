package main

// The web page. It reads the same state as the feeds and writes only
// through Store.Append, like any other client would.
//
// What the page shows depends on the event's joinMode, never on what
// kind of group it is:
//
//	invite      the whole roster, to everyone in the group
//	restricted  a count; your own booking; names only to organizers
//	free        a count; your own answer; names only to organizers

import (
	"fmt"
	"html/template"
	"slices"
	"sort"
	"strings"
	"time"
)

type pageButton struct{ Label, Status string }

type pageLine struct {
	Line
	Mark, Label string
	ByOther     string
	Buttons     []pageButton
}

type pageOcc struct {
	Occurrence
	When, Mode     string
	Repeats        bool
	Lines          []pageLine
	Going, Waiting int
	Others         int // on the list, but not shown to this viewer
}

type pagePay struct {
	Person Person
	Paid   bool
	Method string
}

type pageRequest struct {
	PaymentRequest
	Kroner string
	Rows   []pagePay
}

type pageGroup struct {
	Group
	Mine bool // viewer is related to it
}

type pageData struct {
	As        string
	Viewer    Person
	People    []Person
	Groups    []pageGroup
	G         Group
	Organizer bool
	Occs      []pageOcc
	Requests  []pageRequest
	Err       string
	LogLen    int
	Matrix    string // live mirror status, empty when off
	CSRF      string // the form token (guard.go)
}

// The marks are kjernekraft's booking forms (BLUEPRINT §4.3):
// filled for a place, open ring for waiting.
var marks = map[string]string{
	"accepted":     "●",
	"waiting":      "○",
	"tentative":    "◐",
	"declined":     "–",
	"needs-action": "·",
}

func label(mode, shown string) string {
	switch shown {
	case "accepted":
		if mode == JoinRestricted {
			return "booked"
		}
		return "coming"
	case "waiting":
		return "waiting"
	case "tentative":
		return "maybe"
	case "declined":
		return "not coming"
	}
	if mode == JoinRestricted {
		return "not booked"
	}
	return "no answer"
}

func buttons(mode, status string) []pageButton {
	in := status == "accepted"
	switch mode {
	case JoinInvite:
		return []pageButton{{"Yes", "accepted"},
			{"Maybe", "tentative"}, {"No", "declined"}}
	case JoinRestricted:
		if in {
			return []pageButton{{"Cancel", "declined"}}
		}
		return []pageButton{{"Book", "accepted"}}
	default:
		if in {
			return []pageButton{{"Not coming", "declined"}}
		}
		return []pageButton{{"I'm coming", "accepted"}}
	}
}

func page(s *Store, ses *Sessions, w W, r R) {
	var d pageData
	s.Read(func(st State, l []Entry) { d = build(st, l, r) })
	d.CSRF = ses.Token(r)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.Execute(w, d); err != nil {
		fmt.Fprintln(w, err)
	}
}

func build(st State, l []Entry, r R) pageData {
	as := r.FormValue("as")
	if _, ok := st.People[as]; !ok {
		as = "kari"
	}
	d := pageData{
		As:     as,
		Viewer: st.People[as],
		Err:    r.FormValue("err"),
		LogLen: len(l),
	}
	for _, p := range st.People {
		crowd := strings.HasPrefix(p.ID, crowdPrefix)
		if !crowd || p.ID == crowdPrefix+"001" {
			d.People = append(d.People, p)
		}
	}
	sort.Slice(d.People, func(i, j int) bool {
		return d.People[i].Name < d.People[j].Name
	})

	// Groups: the viewer's own first, then the rest.
	gid := r.FormValue("g")
	for _, g := range st.Groups {
		d.Groups = append(d.Groups,
			pageGroup{g, st.Related(g.ID, as)})
	}
	sort.Slice(d.Groups, func(i, j int) bool {
		a, b := d.Groups[i], d.Groups[j]
		if a.Mine != b.Mine {
			return a.Mine
		}
		return a.Name < b.Name
	})
	if _, ok := st.Groups[gid]; !ok {
		gid = d.Groups[0].ID
	}
	d.G = st.Groups[gid]
	d.Organizer = st.organizes(gid, as)
	related := st.Related(gid, as)

	// The people this viewer answers for: themselves and children.
	mine := append([]string{as}, st.Children(as)...)
	now := time.Now()
	for _, ev := range sortedEvents(st) {
		if ev.Group != gid {
			continue
		}
		if ev.Privacy != "public" && !related {
			continue
		}
		for _, o := range ev.Between(now, now.Add(14*day)) {
			d.Occs = append(d.Occs, occurrence(st, o, as, mine,
				related, d.Organizer))
		}
	}
	sort.SliceStable(d.Occs, func(i, j int) bool {
		return d.Occs[i].Start.Before(d.Occs[j].Start)
	})

	d.Requests = requests(st, gid, mine, d.Organizer)
	if mirror != nil {
		d.Matrix = fmt.Sprintf("Matrix: %d requests sent, %d entries "+
			"failed", mirror.Sent.Load(), mirror.Failed.Load())
		if e := mirror.LastError(); e != "" {
			d.Matrix += ". Last: " + e
		}
	}
	return d
}

func occurrence(st State, o Occurrence, as string, mine []string,
	related, organizer bool) pageOcc {
	ev := o.Event
	po := pageOcc{
		Occurrence: o,
		When:       o.Start.Format("Mon 2 Jan, 15:04"),
		Mode:       ev.JoinMode,
		Repeats:    len(ev.RecurrenceRules) > 0,
	}
	line := func(l Line) pageLine {
		pl := pageLine{Line: l,
			Mark:  marks[l.Shown],
			Label: label(ev.JoinMode, l.Shown)}
		if l.By != "" && l.By != l.Person.ID {
			pl.ByOther = st.People[l.By].Name
		}
		if st.CanAnswerFor(ev.Group, as, l.Person.ID) {
			pl.Buttons = buttons(ev.JoinMode, l.Status)
		}
		return pl
	}
	shown := map[string]bool{}
	for _, l := range st.Roster(o) {
		switch l.Shown {
		case "accepted":
			po.Going++
		case "waiting":
			po.Waiting++
		}
		visible := organizer ||
			(ev.JoinMode == JoinInvite && related) ||
			slices.Contains(mine, l.Person.ID)
		if !visible {
			po.Others++
			continue
		}
		po.Lines = append(po.Lines, line(l))
		shown[l.Person.ID] = true
	}
	// Bookings and drop-ins list only those who said yes; add a row
	// for the viewer (and children) so they have a button to press.
	if ev.JoinMode == JoinInvite {
		return po
	}
	for _, id := range mine {
		if shown[id] {
			continue
		}
		if ev.JoinMode != JoinFree && !st.isMember(ev.Group, id) {
			continue
		}
		po.Lines = append(po.Lines, line(Line{
			Person: st.People[id],
			Status: "needs-action", Shown: "needs-action",
		}))
	}
	return po
}

func requests(st State, gid string, mine []string,
	organizer bool) []pageRequest {
	var reqs []PaymentRequest
	for _, p := range st.Requests {
		if p.Group == gid {
			reqs = append(reqs, p)
		}
	}
	sort.Slice(reqs, func(i, j int) bool {
		return reqs[i].ID < reqs[j].ID
	})
	var out []pageRequest
	for _, p := range reqs {
		pr := pageRequest{
			PaymentRequest: p,
			Kroner:         fmt.Sprintf("%d kr", p.Amount/100),
		}
		for _, id := range p.For {
			if !organizer && !slices.Contains(mine, id) {
				continue
			}
			s, paid := st.Paid[p.ID][id]
			pr.Rows = append(pr.Rows,
				pagePay{st.People[id], paid, s.Method})
		}
		if len(pr.Rows) > 0 {
			out = append(out, pr)
		}
	}
	return out
}

var tmpl = template.Must(template.New("page").Funcs(template.FuncMap{
	"soon": func() string {
		return time.Now().Add(day).Format("2006-01-02") + "T18:00"
	},
}).Parse(pageHTML))

const pageHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.G.Name}}</title>
<style>
body { font: 17px/1.45 system-ui, sans-serif; max-width: 46rem;
  margin: 2rem auto; padding: 0 1rem; color: #1d1d1f; }
h1 { font-size: 1.5rem; margin: 1rem 0 .1rem; }
h2 { font-size: 1.1rem; margin: 2rem 0 .5rem; }
.sub, .meta, .by { color: #6e6e73; }
.by { font-size: .85rem; }
.err { background: #fde8e8; padding: .5rem .75rem; border-radius: 6px; }
nav a { margin-right: .9rem; text-decoration: none; color: #0066cc; }
nav a.here { color: #1d1d1f; font-weight: 600; }
nav a.other { color: #8e8e93; }
.card { border: 1px solid #d2d2d7; border-radius: 10px;
  padding: .75rem 1rem; margin: .75rem 0; }
.card h3 { margin: 0; font-size: 1.05rem; }
table { width: 100%; border-collapse: collapse; margin-top: .5rem; }
td { padding: .2rem 0; vertical-align: middle; }
td.mark { width: 1.5rem; font-size: 1.1rem; }
td.act { text-align: right; white-space: nowrap; }
button { font: inherit; font-size: .85rem; padding: .1rem .5rem;
  border: 1px solid #d2d2d7; background: #fff; border-radius: 5px; }
button:hover { background: #f2f2f7; }
.tag { font-size: .75rem; border: 1px solid #d2d2d7;
  border-radius: 4px; padding: 0 .3rem; color: #6e6e73;
  font-weight: normal; }
footer { margin: 3rem 0; font-size: .9rem; }
footer a { display: inline-block; margin-right: 1rem; }
form.inline { display: inline; }
label { display: block; margin: .3rem 0; }
</style></head><body>

<form method="get" class="sub">
<input type="hidden" name="g" value="{{.G.ID}}">
You are <select name="as" onchange="this.form.submit()">
{{range .People}}<option value="{{.ID}}"
{{if eq .ID $.As}}selected{{end}}>{{.Name}}</option>{{end}}
</select>
<noscript><button>Switch</button></noscript>
· platform fee: 0 kr</form>

<nav>{{range .Groups}}<a href="/dev?as={{$.As}}&g={{.ID}}"
class="{{if eq .ID $.G.ID}}here{{else if not .Mine}}other{{end}}"
>{{.Name}}</a>{{end}}</nav>

<h1>{{.G.Name}}</h1>
<div class="sub">{{.G.Description}}</div>

{{with .Err}}<p class="err">Refused: {{.}}</p>{{end}}

<h2>The next two weeks</h2>
{{range $o := .Occs}}
<div class="card">
<h3>{{.Event.Title}}
<span class="tag">{{.Mode}}</span>
<span class="tag">{{.Event.Privacy}}</span>
{{if .Repeats}}<span class="tag">weekly</span>{{end}}</h3>
<div class="meta">{{.When}}{{with .Event.Location}} · {{.}}{{end}}
{{if .Event.MaxAttendees}} · {{.Going}} of {{.Event.MaxAttendees}}
{{- else}} · {{.Going}} coming{{end}}
{{- if .Waiting}}, {{.Waiting}} waiting{{end}}</div>
{{with .Event.Description}}<div>{{.}}</div>{{end}}
{{if .Lines}}<table>
{{range .Lines}}<tr>
<td class="mark" title="{{.Label}}">{{.Mark}}</td>
<td>{{.Person.Name}}
<span class="by">{{.Label}}{{if .Waiting}} (#{{.Waiting}}){{end}}
{{with .ByOther}} · answered by {{.}}{{end}}</span></td>
<td class="act">{{if .Buttons}}
<form method="post" action="/rsvp" class="inline">
<input type="hidden" name="csrf" value="{{$.CSRF}}">
<input type="hidden" name="as" value="{{$.As}}">
<input type="hidden" name="g" value="{{$.G.ID}}">
<input type="hidden" name="event" value="{{$o.Event.UID}}">
<input type="hidden" name="rid" value="{{$o.RID}}">
<input type="hidden" name="for" value="{{.Person.ID}}">
{{range .Buttons}}<button name="status" value="{{.Status}}"
>{{.Label}}</button> {{end}}
</form>{{end}}</td>
</tr>{{end}}
</table>{{end}}
{{if .Others}}<div class="by">and {{.Others}} more
you can't see by name</div>{{end}}
</div>
{{else}}<p class="sub">Nothing on.</p>
{{end}}

{{if .Requests}}<h2>Payments</h2>{{end}}
{{range $rq := .Requests}}
<div class="card">
<h3>{{.Title}} · {{.Kroner}}</h3>
<table>
{{range .Rows}}<tr>
<td class="mark">{{if .Paid}}●{{else}}○{{end}}</td>
<td>{{.Person.Name}} <span class="by">{{if .Paid}}paid by
{{.Method}}{{else}}not paid{{end}}</span></td>
<td class="act">{{if and $.Organizer (not .Paid)}}
<form method="post" action="/settle" class="inline">
<input type="hidden" name="csrf" value="{{$.CSRF}}">
<input type="hidden" name="as" value="{{$.As}}">
<input type="hidden" name="g" value="{{$.G.ID}}">
<input type="hidden" name="request" value="{{$rq.ID}}">
<input type="hidden" name="for" value="{{.Person.ID}}">
<button name="method" value="vipps">Vipps</button>
<button name="method" value="bank">Bank</button>
<button name="method" value="cash">Cash</button>
</form>{{end}}</td>
</tr>{{end}}
</table>
</div>
{{end}}

{{if .Organizer}}
<h2>New event</h2>
<form method="post" action="/event" class="card">
<input type="hidden" name="csrf" value="{{.CSRF}}">
<input type="hidden" name="as" value="{{.As}}">
<input type="hidden" name="g" value="{{.G.ID}}">
<label>Title <input name="title" required></label>
<label>Starts <input type="datetime-local" name="start"
 value="{{soon}}" required></label>
<label>Minutes <input type="number" name="minutes" value="60"
 min="1"></label>
<label>Weeks <input type="number" name="times" value="1" min="1">
 <span class="by">1 = once</span></label>
<label>Who joins <select name="join">
<option value="invite">everyone in the group is asked</option>
<option value="restricted">members book a place</option>
<option value="free">anyone may come</option>
</select></label>
<label>Places <input type="number" name="max" value="0" min="0">
 <span class="by">0 = no limit</span></label>
<label>Place <input name="location"></label>
<label><input type="checkbox" name="public"> Public (shows on the
 fediverse and in the open calendar)</label>
<button>Add</button>
</form>
{{end}}

<footer>
<p>The same {{.LogLen}} log entries, read five ways:</p>
<a href="/log">the log</a>
<a href="/g/{{.G.ID}}/calendar.ics">{{.G.Name}}: open calendar</a>
<a href="/calendar.ics?who={{.As}}">{{.Viewer.Name}}'s calendar</a>
<a href="/ap/g/{{.G.ID}}/outbox">ActivityPub outbox</a>
<a href="/matrix">Matrix (dry run)</a>
{{with .Matrix}}<p class="by">{{.}}</p>{{end}}
</footer>
</body></html>`
