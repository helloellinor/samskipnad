package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Only the homeserver, holding hs_token, may push transactions.
func TestTransactionsNeedHsToken(t *testing.T) {
	m := &Mirror{hsToken: "secret"}
	mux := http.NewServeMux()
	m.appRoutes(mux)
	for _, c := range []struct {
		auth string
		want int
	}{
		{"Bearer secret", 200},
		{"Bearer wrong", 403},
		{"", 403},
	} {
		r := httptest.NewRequest("PUT",
			"/_matrix/app/v1/transactions/1",
			strings.NewReader(`{"events":[]}`))
		if c.auth != "" {
			r.Header.Set("Authorization", c.auth)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%q: got %d, want %d", c.auth, w.Code, c.want)
		}
	}
}
