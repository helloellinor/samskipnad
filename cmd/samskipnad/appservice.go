package main

// The homeserver's side of the application service. With a real `url`
// in the registration, the homeserver pushes every event in our
// namespace here as a transaction. The copy is one way for now, so a
// transaction is only acknowledged; nothing comes back into the log.
// Answering 200 keeps the homeserver from queueing and retrying.
//
// These paths are for the homeserver on the same machine. On heim the
// public /_matrix goes to Zendrite, never here.

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

func (m *Mirror) appRoutes(mux *http.ServeMux) {
	ok := func(w W, r R) {
		if !m.fromHomeserver(r) {
			w.WriteHeader(http.StatusForbidden)
			writeJSON(w, "", map[string]string{
				"errcode": "M_FORBIDDEN",
				"error":   "wrong hs_token",
			})
			return
		}
		writeJSON(w, "", struct{}{})
	}
	mux.HandleFunc("PUT /_matrix/app/v1/transactions/{txn}", ok)
	mux.HandleFunc("POST /_matrix/app/v1/ping", ok)
}

func (m *Mirror) fromHomeserver(r R) bool {
	got, found := strings.CutPrefix(r.Header.Get("Authorization"),
		"Bearer ")
	if !found || m.hsToken == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got),
		[]byte(m.hsToken)) == 1
}
