package main

// Recovery codes: a way back in for someone who lost every device
// their passkey was on. On their own page a person asks for a set of
// codes and writes them down; the codes are shown that once and kept
// only as hashes (secrets.go). Each code works one time. Using one
// signs the person in on this browser and out on every other, so a
// lost phone's cookie stops working too.
//
//	POST /you/recovery-codes a new set of codes, shown once; old die
//	GET  /account-recovery   the form for a code
//	POST /account-recovery   a code: signed in, everywhere else out
//	     /gjenoppretting     the same page under its Norwegian name
//
// The page has a name in each language, chosen with the user on
// 2026-12-19. Both addresses serve the same page and take the same
// post; only the title follows the address. Tries from both count
// against one limit, since it is kept by address (Passkeys.allow).

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// codesFor is the server's own way to hand someone codes (the flag
// -recovery-codes-for): for a person who has no passkey that works
// here any more and no codes, as after the move on 2026-12-19. It
// prints a fresh set, as /you would show them, and any codes the
// person had stop working.
//
// The running server keeps the codes in memory and writes them whole,
// so it would write over these: it must be stopped first. If
// something answers at addr, nothing is made.
func codesFor(s *Store, logPath, addr, person string,
	out io.Writer) error {
	if logPath == "" {
		return errors.New(
			"-recovery-codes-for needs -log, to keep them")
	}
	if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		c.Close()
		return fmt.Errorf("something answers at %s: stop the server "+
			"first, or it writes over the codes", addr)
	}
	var who Person
	s.Read(func(st State, _ []Entry) { who = st.People[person] })
	if who.ID == "" {
		return fmt.Errorf("nobody has the id %q", person)
	}
	sec, err := newSecrets(logPath + ".secrets.json")
	if err != nil {
		return err
	}
	codes, err := sec.NewCodes(person)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Recovery codes for %s (%s), shown once. Each "+
		"works one time, at /account-recovery or /gjenoppretting:"+
		"\n\n", who.Name, who.ID)
	for _, c := range codes {
		fmt.Fprintf(out, "\t%s\n", c)
	}
	return nil
}

// recovery is the recovery page under one of its names.
type recovery struct {
	path, title, lang string
}

var recoveries = []recovery{
	{"/account-recovery", "Account recovery", "en"},
	{"/gjenoppretting", "Gjenoppretting", "nb"},
}

func (a *App) recoverRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /you/recovery-codes", a.newCodes)
	for _, p := range recoveries {
		mux.HandleFunc("GET "+p.path, func(w W, r R) {
			a.recoverForm(w, r, p)
		})
		mux.HandleFunc("POST "+p.path, func(w W, r R) {
			a.recover(w, r, p)
		})
	}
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

func (a *App) recoverForm(w W, r R, p recovery) {
	a.render(w, r, "recover", map[string]any{
		"Title": p.title, "Lang": p.lang, "Action": p.path,
		"Err": r.FormValue("err")})
}

func (a *App) recover(w W, r R, p recovery) {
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
		fail(w, r, p.path, err)
		return
	}
	a.ses.Set(w, person)
	http.Redirect(w, r, "/you?back=1", http.StatusSeeOther)
}
