package main

// When the sign-in is gone: the one place that decides what a request
// from nobody gets. Change it here, and every page follows.
//
//   - A browser on its own is sent to where one signs in.
//   - htmx is told to load that place whole (HX-Redirect). A plain
//     redirect would put the front page inside the page you are on.
//   - What a page fetches by itself (melding.js marks it) gets a 401
//     and leaves the page alone: you may be writing on it. The next
//     thing you do takes you to sign in.

import "net/http"

// signInAt is where one signs in.
const signInAt = "/"

// backgroundHeader marks what a page fetches without anyone asking.
const backgroundHeader = "X-Background"

func toSignIn(w W, r R) {
	switch {
	case r.Header.Get(backgroundHeader) != "":
		w.WriteHeader(http.StatusUnauthorized)
	case hx(r):
		w.Header().Set("HX-Redirect", signInAt)
	default:
		http.Redirect(w, r, signInAt, http.StatusSeeOther)
	}
}
