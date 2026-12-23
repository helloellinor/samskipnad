package main

// The look is kjernekraft's: its stylesheet, fonts and images, read
// from a kjernekraft checkout at request time, the same way
// kjernekraft serves them itself. Nothing is copied, so a change in
// kjernekraft's Arket shows here on reload. One house style, one
// place to change it.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func styleRoutes(mux *http.ServeMux, dir string) {
	static := filepath.Join(dir, "static")
	parts := filepath.Join(static, "css", "deler")
	// Many files on disk, one stylesheet to the browser, in filename
	// order (Arket, "Canonical sources").
	mux.HandleFunc("GET /static/css/kjernekraft.css", func(w W, r R) {
		files, _ := filepath.Glob(filepath.Join(parts, "*.css"))
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		for _, f := range files {
			if b, err := os.ReadFile(f); err == nil {
				w.Write(b)
				w.Write([]byte("\n"))
			}
		}
	})
	// One script too, the way kjernekraft serves it (skriptet.go), but
	// only the parts that work without kjernekraft's server: the
	// header's light band and sticky layers, and the page change that
	// moves aria-current. The dock is drawn by this server, so dokk.js
	// stays out. htmx is our own copy (lib/), and so is what is said
	// when a request fails (melding.js).
	mux.HandleFunc("GET /static/js/kjernekraft.js", func(w W, r R) {
		w.Header().Set("Content-Type",
			"text/javascript; charset=utf-8")
		for _, f := range []string{"ljosband.js", "klistrelag.js",
			"sideskift.js"} {
			b, err := os.ReadFile(filepath.Join(static, "js", f))
			if err == nil {
				w.Write(b)
				w.Write([]byte("\n;\n"))
			}
		}
	})
	for _, sub := range []string{"fonts", "img", "js"} {
		fs := http.FileServer(http.Dir(filepath.Join(static, sub)))
		prefix := "/static/" + sub + "/"
		mux.Handle("GET "+prefix, http.StripPrefix(prefix, fs))
	}
}

// ---------- who you are ----------

// Sessions is a signed cookie holding a person id. It is set when you
// make a passkey or sign in with one (passkey.go), and on a browser
// without passkeys when you join or start a group.
type Sessions struct {
	key    []byte
	Secure bool // HTTPS only; set when the site is served over HTTPS
	// How often each person was signed out everywhere; nil: never.
	sec *Secrets
}

const cookieName = "who"

// newSessions keeps its key in path, so a restart keeps everyone in.
// An empty path gives a key that lasts as long as the process.
func newSessions(path string) (*Sessions, error) {
	if path != "" {
		if b, err := os.ReadFile(path); err == nil && len(b) >= 32 {
			return &Sessions{key: b}, nil
		}
	}
	key := make([]byte, 32)
	rand.Read(key)
	if path != "" {
		if err := os.WriteFile(path, key, 0o600); err != nil {
			return nil, err
		}
	}
	return &Sessions{key: key}, nil
}

// sign signs a person's id. Once they have been signed out everywhere
// (a recovery code does that), the count is signed with it, so every
// cookie made before stops working. Until then it is the id alone, as
// it always was, so cookies already out there still work.
func (s *Sessions) sign(id string) string {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(id))
	if n := s.sec.SignedOut(id); n > 0 {
		mac.Write([]byte("\x00" + strconv.Itoa(n)))
	}
	return hex.EncodeToString(mac.Sum(nil))
}

// Set signs id in on this browser, and gives the cookie's value.
func (s *Sessions) Set(w W, id string) string {
	v := id + "." + s.sign(id)
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    v,
		Path:     "/",
		MaxAge:   365 * 24 * 3600,
		HttpOnly: true,
		Secure:   s.Secure,
		SameSite: http.SameSiteLaxMode,
	})
	return v
}

// Clear forgets who you are on this browser.
func (s *Sessions) Clear(w W) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "",
		Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.Secure})
}

// Who is the signed-in person's id, or "".
func (s *Sessions) Who(r R) string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return s.check(c.Value)
}

// check is the id a cookie's value was signed for, or "".
func (s *Sessions) check(v string) string {
	id, sig, ok := strings.Cut(v, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(s.sign(id))) {
		return ""
	}
	return id
}

// Token is what a form on this browser carries to show it was drawn
// here (guard.go): the sign-in cookie, signed once more. Someone not
// signed in gets the token everyone not signed in gets, since nothing
// about them is kept; their forms rest on the browser's word alone.
func (s *Sessions) Token(r R) string {
	v := ""
	c, err := r.Cookie(cookieName)
	if err == nil && s.check(c.Value) != "" {
		v = c.Value
	}
	return s.tokenFor(v)
}

// tokenFor is the form token that goes with a sign-in cookie's value.
func (s *Sessions) tokenFor(cookie string) string {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte("form\x00" + cookie))
	return hex.EncodeToString(mac.Sum(nil))
}

func newID(prefix string, n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return prefix + hex.EncodeToString(b)
}
