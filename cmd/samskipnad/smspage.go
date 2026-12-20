package main

// The screens for texts: the number on /you, for you and each child
// you answer for, and with -dev the outbox page (/dev/sms), where a
// text can be "sent in" from any number, so it can all be tried
// without a phone.

import (
	"net/http"
	"net/url"
	"slices"
	"time"
)

func (a *App) smsRoutes(mux *http.ServeMux) {
	if a.sms == nil {
		return
	}
	mux.HandleFunc("POST /you/sms", a.setNumber)
	if !a.dev {
		return
	}
	mux.HandleFunc("GET /dev/sms", a.smsDev)
	mux.HandleFunc("POST /dev/sms", a.smsDevIn)
}

// smsForms is what /you shows: a form for me, and one for each child.
func (a *App) smsForms(me Person, kids []who) map[string]any {
	if a.sms == nil {
		return nil
	}
	views := []smsView{a.sms.View(me.ID)}
	views[0].Name = "My"
	for _, k := range kids {
		v := a.sms.View(k.ID)
		v.Name = firstName(k.Name) + "'s own"
		views = append(views, v)
	}
	return map[string]any{"People": views,
		"Number": showPhone(a.sms.Number)}
}

func (a *App) setNumber(w W, r R) {
	me, ok := a.me(r)
	if !ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	err := a.sms.SetNumber(me.ID, r.FormValue("person"),
		r.FormValue("phone"), r.FormValue("channel"))
	fail(w, r, "/you", err)
}

// smsLine is a text in or out, as the outbox page shows it.
type smsLine struct {
	At, To, Name, Why, Text, Status string
	Parts                           int
}

func (a *App) smsDev(w W, r R) {
	x := a.sms
	x.mu.Lock()
	var out, in []smsLine
	for _, o := range slices.Backward(x.outs) {
		out = append(out, smsLine{At: clock(o.At),
			To: showPhone(o.Phone), Name: o.Person, Why: o.Why,
			Text: o.Text, Status: o.Status, Parts: o.Parts})
	}
	for _, rec := range slices.Backward(x.recs) {
		if rec.Kind == "in" {
			in = append(in, smsLine{At: clock(rec.At),
				To: showPhone(rec.Phone), Name: rec.Person,
				Text: rec.Text, Status: rec.Status})
		}
	}
	x.mu.Unlock()
	a.s.Read(func(st State, _ []Entry) {
		for _, l := range [][]smsLine{out, in} {
			for i := range l {
				if p, ok := st.People[l[i].Name]; ok {
					l[i].Name = p.Name
				}
			}
		}
	})
	var devices []smsLine
	for d, t := range x.Seen() {
		seen := "never"
		if !t.IsZero() {
			seen = clock(t)
		}
		devices = append(devices, smsLine{Name: d, At: seen})
	}
	a.render(w, r, "smsdev", map[string]any{
		"Title": "Texts", "Out": out, "In": in, "Devices": devices,
		"Err": r.FormValue("err"), "From": r.FormValue("from")})
}

func clock(t time.Time) string {
	oslo, _ := time.LoadLocation("Europe/Oslo")
	return t.In(oslo).Format("Mon 2 Jan 15:04:05")
}

// smsDevIn is a text from any number, as if a phone sent it.
func (a *App) smsDevIn(w W, r R) {
	from := r.FormValue("from")
	_, err := a.sms.Receive("dev", InSMS{ID: newID("d", 6),
		From: from, Text: r.FormValue("text"),
		ReceivedAt: time.Now()})
	fail(w, r, "/dev/sms?from="+url.QueryEscape(from), err)
}
