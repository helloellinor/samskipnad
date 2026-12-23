package main

// News while a page is open. One stream per page tells it that
// something changed, and never what: the page then asks for its own
// part again, as itself, through the same handlers and rights as
// always.
//
//	GET /live?after={seq}   server-sent events, for someone signed in
//
// An event's name is a kind and what it is about (liveName):
//
//	vike             something on your week
//	gruppe-{hash}    anything but chat in that group
//	prat-{hash}      a new line in that chat
//	nytt             any of these: what the newest number is (nytt.js)
//
// The template names them in hx-trigger="sse:…". Every event's id is
// the newest log entry it covers, so a browser that lost the line says
// where it was (Last-Event-ID) and hears what it missed.

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	liveWeek  = "vike"
	liveGroup = "gruppe"
	liveChat  = "prat"
	liveAny   = "nytt"
)

// How the stream keeps time. Variables, so a test need not wait.
var (
	// liveGather lets what belongs together arrive together, and the
	// answer to your own press get home before the news of it.
	liveGather = 250 * time.Millisecond
	// liveRest is the least time between two rounds of news.
	liveRest = time.Second
	// liveBeat keeps the line open through proxies, and is how often
	// a quiet stream checks that you are still signed in.
	liveBeat = 25 * time.Second
)

// liveName names what a page listens for. An id may hold commas and
// spaces, which hx-trigger reads as its own; a hash never does.
func liveName(kind, id string) string {
	h := fnv.New64a()
	h.Write([]byte(id))
	return fmt.Sprintf("%s-%x", kind, h.Sum64())
}

// liveChatName is the name for an event's chat, or a group's own.
func liveChatName(gid, uid string) string {
	return liveName(liveChat, chatKey(gid, uid))
}

// newsFor is what `me` should hear of the entries after a number.
func newsFor(st State, log []Entry, me string, after int) []string {
	var out []string
	tell := func(name string) {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for i := len(log) - 1; i >= 0 && log[i].Seq > after; i-- {
		gid, uid := aboutWhat(st, log[i])
		if gid == "" || !st.Related(gid, me) {
			continue
		}
		tell(liveAny)
		if log[i].Op == OpMessage {
			tell(liveChatName(gid, uid))
			continue
		}
		tell(liveName(liveGroup, gid))
		tell(liveWeek)
	}
	return out
}

// aboutWhat is the group, and the event if any, an entry is about. A
// person on their own (person.put) is about no group.
func aboutWhat(st State, e Entry) (gid, uid string) {
	var d struct {
		ID, Group, Event, Request string
	}
	if json.Unmarshal(e.Data, &d) != nil {
		return "", ""
	}
	switch {
	case e.Op == OpPerson:
		return "", ""
	case e.Op == OpGroup:
		return d.ID, ""
	case e.Op == OpSettle:
		return st.Requests[d.Request].Group, ""
	case d.Group == "":
		return st.Events[d.Event].Group, d.Event
	}
	return d.Group, d.Event
}

func (a *App) liveRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /live", a.live)
}

func (a *App) live(w W, r R) {
	if _, ok := a.me(r); !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	news, stop := a.s.Watch()
	defer stop()
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // nginx: pass it on at once
	last := liveFrom(r, a.s.Seq())
	send := func(text string) bool {
		c := http.NewResponseController(w)
		// A reader that is gone must not hold us; not every
		// writer can be told, and then we do without.
		c.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_, err := w.Write([]byte(text))
		return err == nil && c.Flush() == nil
	}
	// An id alone is no event, but the browser remembers it.
	if !send(fmt.Sprintf("retry: 2000\nid: %d\n\n", last)) {
		return
	}
	beat := time.NewTicker(liveBeat)
	defer beat.Stop()
	for {
		me, ok := a.me(r)
		if !ok {
			return // signed out since
		}
		var names []string
		a.s.Read(func(st State, log []Entry) {
			names = newsFor(st, log, me.ID, last)
			if n := len(log); n > 0 {
				last = max(last, log[n-1].Seq)
			}
		})
		if len(names) > 0 {
			var b strings.Builder
			for _, n := range names {
				fmt.Fprintf(&b, "event: %s\nid: %d\ndata: \n\n",
					n, last)
			}
			if !send(b.String()) || !rest(r, liveRest) {
				return
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-news:
			if !rest(r, liveGather) {
				return
			}
		case <-beat.C:
			if !send(":\n\n") {
				return
			}
		}
	}
}

// liveFrom is the last entry the page knows of: what the browser
// remembers, else what the page was drawn with, else now.
func liveFrom(r R, now int) int {
	for _, s := range []string{r.Header.Get("Last-Event-ID"),
		r.FormValue("after")} {
		if n, err := strconv.Atoi(s); err == nil && n >= 0 {
			return min(n, now)
		}
	}
	return now
}

// rest waits, and says whether the reader is still there.
func rest(r R, d time.Duration) bool {
	select {
	case <-r.Context().Done():
		return false
	case <-time.After(d):
		return true
	}
}
