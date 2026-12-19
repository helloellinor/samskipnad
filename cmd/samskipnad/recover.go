package main

// Recovery codes: a way back in for someone who lost every device
// their passkey was on. On their own page a person asks for a set of
// codes and writes them down; the codes are shown that once and kept
// only as hashes (secrets.go). Each code works one time. Using one
// signs the person in on this browser and out on every other, so a
// lost phone's cookie stops working too.
//
//	POST /you/codes  a new set of codes, shown once; old ones die
//	GET  /recover    the form for a code
//	POST /recover    a code: signed in, everywhere else signed out

import (
	"net/http"
	"strings"
)

func (a *App) recoverRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /you/codes", a.newCodes)
	mux.HandleFunc("GET /recover", a.recoverForm)
	mux.HandleFunc("POST /recover", a.recover)
}

func (a *App) newCodes(w W, r R) {
	me, ok := a.me(r)
	if !ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	codes, err := a.sec.NewCodes(me.ID)
	if err != nil {
		fail(w, r, "/you", err)
		return
	}
	// Shown this once: no copy kept by the browser or on the way.
	w.Header().Set("Cache-Control", "no-store")
	a.render(w, r, "codes", map[string]any{
		"Title": "Recovery codes", "Codes": codes, "Tab": "you"})
}

func (a *App) recoverForm(w W, r R) {
	a.render(w, r, "recover", map[string]any{
		"Title": "Use a recovery code", "Err": r.FormValue("err")})
}

func (a *App) recover(w W, r R) {
	if !a.pk.allow(r) {
		http.Error(w, "Too many tries. Wait a minute.",
			http.StatusTooManyRequests)
		return
	}
	code := strings.TrimSpace(r.FormValue("code"))
	person, err := a.sec.UseCode(code)
	if err == nil {
		known := false
		a.s.Read(func(st State, _ []Entry) {
			known = st.People[person].ID != ""
		})
		if !known {
			err = errNoCode
		}
	}
	if err != nil {
		fail(w, r, "/recover", err)
		return
	}
	a.ses.Set(w, person)
	http.Redirect(w, r, "/you?back=1", http.StatusSeeOther)
}
