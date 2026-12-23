package main

// The stream (live.go): who hears of what, that it holds names and
// nothing else, and that a line that broke is caught up.

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// listen opens the stream as a visitor and hands over its lines.
func (v *visitor) listen(path, last string) (<-chan string, func()) {
	ctx, stop := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET",
		v.site.srv.URL+path, nil)
	if last != "" {
		req.Header.Set("Last-Event-ID", last)
	}
	res, err := v.c.Do(req)
	if err != nil {
		v.site.t.Fatal(err)
	}
	ct := res.Header.Get("Content-Type")
	if ct != "text/event-stream" {
		v.site.t.Fatalf("%s: %d, %s", path, res.StatusCode, ct)
	}
	lines := make(chan string, 100)
	go func() {
		defer close(lines)
		defer res.Body.Close()
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	return lines, stop
}

// heard is the events' names until it has been quiet a while.
func heard(t *testing.T, lines <-chan string) []string {
	var names []string
	quiet := time.NewTimer(300 * time.Millisecond)
	for {
		select {
		case l, open := <-lines:
			if !open {
				return names
			}
			field, value, _ := strings.Cut(l, ":")
			value = strings.TrimSpace(value)
			if field == "event" {
				names = append(names, value)
			}
			if field == "data" && value != "" {
				t.Errorf("more than a name: %q", l)
			}
		case <-quiet.C:
			slices.Sort(names)
			return names
		}
	}
}

// quickly lets the stream run at a test's pace. Call it before
// newSite: the server is shut before the times are put back.
func quickly(t *testing.T) {
	gather, rest, beat := liveGather, liveRest, liveBeat
	liveGather, liveRest = time.Millisecond, time.Millisecond
	liveBeat = 50 * time.Millisecond
	t.Cleanup(func() {
		liveGather, liveRest, liveBeat = gather, rest, beat
	})
}

func TestStream(t *testing.T) {
	quickly(t)
	st := newSite(t)
	s := st.app.s
	ola, stopOla := st.visitor("ola").listen("/live", "")
	defer stopOla()
	amir, stopAmir := st.visitor("amir").listen("/live", "")
	defer stopAmir()
	before := s.Seq()

	err := s.Append("kari", OpMessage,
		Message{Group: "g12", Event: "party", Body: "Cake?"})
	if err != nil {
		t.Fatal(err)
	}
	chat := []string{liveAny, liveChatName("g12", "party")}
	if got := heard(t, ola); !slices.Equal(got, chat) {
		t.Errorf("a line in the chat: %v", got)
	}
	err = s.Append("ola", OpRSVP, RSVP{Event: "match", For: "aksel",
		Status: "declined"})
	if err != nil {
		t.Fatal(err)
	}
	answer := []string{liveName(liveGroup, "g12"), liveAny, liveWeek}
	if got := heard(t, ola); !slices.Equal(got, answer) {
		t.Errorf("an answer: %v", got)
	}
	// Amir is not in that group, and does not hear that it stirs.
	if got := heard(t, amir); len(got) != 0 {
		t.Errorf("amir heard %v", got)
	}

	// A line that broke: what was missed comes at once, both ways of
	// saying where one was.
	n, now := strconv.Itoa(before), strconv.Itoa(s.Seq())
	both := append(slices.Clone(answer), chat[1])
	slices.Sort(both)
	for _, c := range [][2]string{
		{"/live?after=" + n, ""}, {"/live?after=" + now, n},
	} {
		again, stop := st.visitor("ola").listen(c[0], c[1])
		if got := heard(t, again); !slices.Equal(got, both) {
			t.Errorf("%v caught up with %v", c, got)
		}
		stop()
	}
}

func TestStreamNeedsSignIn(t *testing.T) {
	res, _ := newSite(t).visitor("").get("/live")
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("a stranger: %d", res.StatusCode)
	}
}

// What the page listens for is what the stream says.
func TestPagesListen(t *testing.T) {
	st := newSite(t)
	ola := st.visitor("ola")
	for path, name := range map[string]string{
		"/":        liveWeek,
		"/e/match": liveName(liveGroup, "g12"),
		"/g/g12":   liveName(liveGroup, "g12"),
	} {
		_, page := ola.get(path)
		if !strings.Contains(page, `hx-trigger="sse:`+name+`[`) ||
			!strings.Contains(page, `sse-connect="/live?after=`) {
			t.Errorf("%s does not listen for %s", path, name)
		}
	}
	_, front := st.visitor("").get("/")
	if strings.Contains(front, "sse-connect") {
		t.Error("a stranger's page opens the stream")
	}
}

// Every kind of entry has a place, or is left out on purpose.
func TestAboutWhat(t *testing.T) {
	st := State{
		Events: map[string]Event{"e": {UID: "e", Group: "g"}},
		Requests: map[string]PaymentRequest{
			"r": {ID: "r", Group: "g"}},
	}
	for op, v := range map[string]any{
		OpPerson:  Person{ID: "p"},
		OpGroup:   Group{ID: "g"},
		OpEvent:   Event{UID: "e", Group: "g"},
		OpRSVP:    RSVP{Event: "e"},
		OpAnswer:  Answer{Event: "e"},
		OpRequest: PaymentRequest{ID: "r", Group: "g"},
		OpSettle:  Settle{Request: "r"},
		OpJoin:    Join{Group: "g"},
		OpMessage: Message{Group: "g", Event: "e"},
	} {
		want := "g"
		if op == OpPerson {
			want = ""
		}
		data, _ := json.Marshal(v)
		gid, _ := aboutWhat(st, Entry{Op: op, Data: data})
		if gid != want {
			t.Errorf("%s is about %q", op, gid)
		}
	}
}
