package main

// Submissions: anyone signed in with a passkey may put an event,
// poster and all, to a group's open board. It waits in that board's
// queue until one of the group's organizers approves or declines it.
//
//	GET  /board/{gid}/submit       the form
//	POST /board/{gid}/submit       sends it to the queue
//	GET  /board/{gid}/queue        the queue (organizers)
//	POST /board/{gid}/queue/{id}   approve or decline (organizers)
//
// A submission is untrusted until approved, so it is kept beside the
// log, in <log>.submissions.jsonl, and never in it: nothing reaches
// the Matrix copy, a calendar or the fediverse before an organizer
// says yes. Approving writes an event.put in the organizer's name,
// the way an event of their own is put. The journal is a line per
// change; the last line for an id is where it stands.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// submissionsJournal is the file's ending, beside the log.
const submissionsJournal = ".submissions.jsonl"

// Where a submission stands.
const (
	subWaiting  = "waiting"
	subApproved = "approved"
	subDeclined = "declined"
)

// Limits on what one person may send.
const (
	maxWaiting = 3    // waiting at a time, per board
	maxTitle   = 200  // characters
	maxDesc    = 6000 // characters, as Red Calendar has it
)

// Submission is one event sent to a board. Event is the event as it
// will be put if approved; its UID is chosen when it is sent.
type Submission struct {
	ID        string    `json:"id"`
	Group     string    `json:"group"`
	By        string    `json:"by"`
	At        time.Time `json:"at"`
	Event     Event     `json:"event"`
	Status    string    `json:"status"`
	Reason    string    `json:"reason,omitempty"`
	DecidedBy string    `json:"decidedBy,omitempty"`
	DecidedAt time.Time `json:"decidedAt,omitzero"`
}

// Submissions is the journal, read whole at start and kept in memory.
type Submissions struct {
	mu    sync.Mutex
	file  *os.File // nil: kept in memory only
	all   map[string]Submission
	order []string // ids, oldest first

	// changed hears every change, outside the lock: the queue's
	// Matrix room (D) listens here.
	changed []func(Submission)
}

func newSubmissions(path string) (*Submissions, error) {
	s := &Submissions{all: map[string]Submission{}}
	if path == "" {
		return s, nil
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND,
		0o600)
	if err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var sub Submission
		if err := json.Unmarshal(sc.Bytes(), &sub); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		s.keep(sub)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	s.file = f
	return s, nil
}

// keep puts sub in memory. The caller holds mu, or is replaying.
func (s *Submissions) keep(sub Submission) {
	if _, ok := s.all[sub.ID]; !ok {
		s.order = append(s.order, sub.ID)
	}
	s.all[sub.ID] = sub
}

// put writes sub's new state to the journal, then keeps it.
func (s *Submissions) put(sub Submission) error {
	s.mu.Lock()
	if s.file != nil {
		b, err := json.Marshal(sub)
		if err == nil {
			_, err = s.file.Write(append(b, '\n'))
		}
		if err == nil {
			err = s.file.Sync()
		}
		if err != nil {
			s.mu.Unlock()
			return err
		}
	}
	s.keep(sub)
	hear := slices.Clone(s.changed)
	s.mu.Unlock()
	for _, f := range hear {
		f(sub)
	}
	return nil
}

// Listen adds f to those who hear every change.
func (s *Submissions) Listen(f func(Submission)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changed = append(s.changed, f)
}

func (s *Submissions) get(id string) (Submission, bool) {
	if s == nil {
		return Submission{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sub, ok := s.all[id]
	return sub, ok
}

// list gives those keep says yes to, newest first.
func (s *Submissions) list(keep func(Submission) bool) []Submission {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Submission
	for i := len(s.order) - 1; i >= 0; i-- {
		if sub := s.all[s.order[i]]; keep(sub) {
			out = append(out, sub)
		}
	}
	return out
}

// fileFor finds a poster in a submission the viewer may see (may).
func (s *Submissions) fileFor(href string,
	may func(Submission) bool) (Link, bool) {
	for _, sub := range s.list(may) {
		for _, l := range sub.Event.Links {
			if l.Href == href {
				return l, true
			}
		}
	}
	return Link{}, false
}

var (
	errNoTitle   = errors.New("Give the event a title.")
	errLongTitle = errors.New("Keep the title under 200 characters.")
	errLongDesc  = errors.New(
		"Keep the description under 6000 characters.")
	errWhen = errors.New(
		"Say when it starts: a day, and a time on the clock.")
	errPast    = errors.New("That time has passed.")
	errTooMany = errors.New("You have three events waiting here " +
		"already. Wait until the organizers have looked at them.")
	errDecided = errors.New("Someone has already answered that one.")
)

// draft is the event a submission form describes, checked as far as
// it can be without an organizer. Group and UID are set; the poster
// is not.
func draft(gid, title, date, clock string, minutes int, place,
	desc string, now time.Time) (Event, error) {
	title, place = strings.TrimSpace(title), strings.TrimSpace(place)
	desc = strings.TrimSpace(desc)
	switch {
	case title == "":
		return Event{}, errNoTitle
	case len([]rune(title)) > maxTitle:
		return Event{}, errLongTitle
	case len([]rune(desc)) > maxDesc:
		return Event{}, errLongDesc
	}
	if !slices.ContainsFunc(lengths, func(c choice) bool {
		return c.N == minutes && c.N > 0
	}) {
		minutes = 60
	}
	zone, _ := time.LoadLocation("Europe/Oslo")
	start, err := time.ParseInLocation("2006-01-02T15:04",
		date+"T"+clock, zone)
	if err != nil {
		return Event{}, errWhen
	}
	if start.Before(now) {
		return Event{}, errPast
	}
	return Event{
		UID:         newID("ev", 12),
		Group:       gid,
		Title:       title,
		Description: desc,
		Start:       start.Format("2006-01-02T15:04:05"),
		TimeZone:    "Europe/Oslo",
		Duration:    fmt.Sprintf("PT%dM", minutes),
		Location:    place,
		Status:      "confirmed",
		Privacy:     "public",
		JoinMode:    JoinFree,
	}, nil
}

// statusWords says where a submission stands, for its sender.
func statusWords(sub Submission) string {
	switch sub.Status {
	case subApproved:
		return "On the board."
	case subDeclined:
		if sub.Reason != "" {
			return "Declined: " + sub.Reason
		}
		return "Declined."
	}
	return "Waiting for the board's organizers."
}
