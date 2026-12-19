package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// gate stands in front of a homeserver that is not there yet, or goes
// away for a moment: the connection is closed without an answer.
type gate struct {
	h        http.Handler
	down     atomic.Bool
	n, tried atomic.Int64
	blipAt   int64 // this request finds it gone for a moment
}

func (g *gate) ServeHTTP(w W, r R) {
	if g.n.Add(1) == g.blipAt {
		g.down.Store(true)
		time.AfterFunc(30*time.Millisecond,
			func() { g.down.Store(false) })
	}
	if g.down.Load() {
		g.tried.Add(1)
		c, _, _ := w.(http.Hijacker).Hijack()
		c.Close()
		return
	}
	g.h.ServeHTTP(w, r)
}

// copyTo mirrors the demo log to a fake homeserver behind a gate, and
// waits until it is done.
func copyTo(t *testing.T, g *gate, hs *fakeHS, up func()) *Mirror {
	s := NewStore()
	if err := seed(s); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	links, _ := newLinks("")
	links.people["ola"] = link{MXID: "@ola:elsewhere.org"}
	m := newMirror(srv.URL, "test", s)
	m.links = links
	m.backoff = 5 * time.Millisecond
	s.Listen(m.Send)
	up()
	m.idle()
	if n := m.Failed.Load(); n != 0 {
		t.Fatalf("%d entries failed: %s", n, m.LastError())
	}
	return m
}

// what sums up a homeserver: rooms by alias, messages, state, and
// who was invited where. An entry tried again may ask an invite
// twice, which changes nothing, so invites count once.
func (f *fakeHS) what() [4]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	msgs := 0
	for _, tl := range f.rooms {
		msgs += len(tl)
	}
	invited := map[string]bool{}
	for _, k := range f.invites {
		invited[k] = true
	}
	return [4]int{len(f.aliases), msgs, len(f.state), len(invited)}
}

// The registration heim's install.sh writes gives Samskipnad the
// users and rooms it makes: the namespace in the template is the one
// in the code.
func TestRegistrationTemplate(t *testing.T) {
	b, err := os.ReadFile(
		"../../deploy/heim/samskipnad-appservice.yaml.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	const server = "samskipnad.tail3b07b9.ts.net"
	m := newMirror("", server, nil)
	want := []string{m.uid("ola"), m.alias(chatAlias("g12"))}
	var got []*regexp.Regexp
	for line := range strings.Lines(string(b)) {
		q, ok := strings.CutPrefix(strings.TrimSpace(line), "regex: ")
		if !ok {
			continue
		}
		s, err := strconv.Unquote(q)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		got = append(got, regexp.MustCompile("^"+s+"$"))
	}
	if len(got) != len(want) {
		t.Fatalf("%d namespaces in the template", len(got))
	}
	for i, re := range got {
		if !re.MatchString(want[i]) {
			t.Errorf("%s does not cover %s", re, want[i])
		}
	}
}

// The homeserver starts after the app, and later goes away for a
// moment: the copy waits for it each time and goes on from where it
// got to. It ends where a copy with the homeserver up all along ends.
func TestHomeserverLate(t *testing.T) {
	want := newFakeHS()
	copyTo(t, &gate{h: want}, want, func() {})

	got := newFakeHS()
	g := &gate{h: got, blipAt: 150}
	g.down.Store(true)
	copyTo(t, g, got, func() {
		// Up once the app has knocked a few times.
		for g.tried.Load() < 3 {
			time.Sleep(time.Millisecond)
		}
		g.down.Store(false)
	})
	if g.tried.Load() < 4 {
		t.Errorf("the gap midway was not met: %d", g.tried.Load())
	}
	if w, h := want.what(), got.what(); w != h {
		t.Errorf("rooms, messages, state, invites: %v, want %v", h, w)
	}
}
