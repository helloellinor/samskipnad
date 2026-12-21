package main

// The pages for submissions (submit.go): the form on a board, the
// organizers' queue, and the answer.

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

func (a *App) submitRoutes(mux *http.ServeMux) {
	h := mux.HandleFunc
	h("GET /board/{gid}/submit", a.submitForm)
	h("POST /board/{gid}/submit", a.submit)
	h("GET /board/{gid}/queue", a.queue)
	h("POST /board/{gid}/queue/{id}", a.decideForm)
}

// submitData is the form, as typed, so a refusal keeps it.
type submitData struct {
	G                        Group
	Title, Date, Time, Where string
	Desc, Alt, Err, CSRF     string
	Minutes                  int
	Lengths                  []choice
	SignedIn, CanSend        bool
}

// openBoard is the group whose board is open, by id.
func (a *App) openBoard(gid string) (Group, bool) {
	var g Group
	a.s.Read(func(st State, _ []Entry) { g = st.Groups[gid] })
	return g, g.ID != "" && g.Board
}

func (a *App) newSubmitData(r R, g Group) submitData {
	me, ok := a.me(r)
	return submitData{G: g, Minutes: 120, Time: "19:00",
		Date:     time.Now().Add(day).Format("2006-01-02"),
		Lengths:  lengths[:len(lengths)-1], // all but "until"
		SignedIn: ok, CanSend: ok && a.pk.count(me.ID) > 0,
		CSRF: a.ses.Token(r)}
}

func (a *App) submitForm(w W, r R) {
	g, ok := a.openBoard(r.PathValue("gid"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	a.renderSubmit(w, r, a.newSubmitData(r, g))
}

func (a *App) renderSubmit(w W, r R, f submitData) {
	a.render(w, r, "submit", map[string]any{
		"Title": "An event for " + f.G.Name, "F": f,
		"Tab": "board", "Sheet": boardSheet})
}

func (a *App) submit(w W, r R) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	g, ok := a.openBoard(r.PathValue("gid"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	me, _ := a.me(r)
	f := a.newSubmitData(r, g)
	err := r.ParseMultipartForm(1 << 20)
	if err != nil && !errors.Is(err, http.ErrNotMultipart) {
		f.Err = errPosterBig.Error()
		a.renderSubmit(w, r, f)
		return
	}
	f.Title, f.Where = r.FormValue("title"), r.FormValue("location")
	f.Date, f.Time = r.FormValue("date"), r.FormValue("time")
	f.Desc, f.Alt = r.FormValue("description"), r.FormValue("alt")
	f.Minutes, _ = strconv.Atoi(r.FormValue("minutes"))
	if !f.CanSend {
		f.Err = "Sign in with a passkey first."
		a.renderSubmit(w, r, f)
		return
	}
	sub, err := a.newSubmission(r, g.ID, me.ID, f)
	if err == nil {
		err = a.subs.put(sub)
	}
	if err != nil {
		f.Err = sentence(err.Error())
		a.renderSubmit(w, r, f)
		return
	}
	http.Redirect(w, r, "/you?sent=1#submissions", http.StatusSeeOther)
}

// newSubmission makes a waiting submission of what the form says,
// with copies of its poster kept.
func (a *App) newSubmission(r R, gid, by string, f submitData) (
	Submission, error) {
	mine := a.subs.list(func(s Submission) bool {
		return s.By == by && s.Group == gid && s.Status == subWaiting
	})
	if len(mine) >= maxWaiting {
		return Submission{}, errTooMany
	}
	ev, err := draft(gid, f.Title, f.Date, f.Time, f.Minutes, f.Where,
		f.Desc, time.Now())
	if err != nil {
		return Submission{}, err
	}
	file, _, err := r.FormFile("file")
	if err == nil {
		defer file.Close()
		alt := strings.TrimSpace(f.Alt)
		switch {
		case alt == "":
			return Submission{}, errNoAlt
		case len([]rune(alt)) > maxAlt:
			return Submission{}, errLongAlt
		}
		copies, err := a.keepPoster(file)
		if err != nil {
			return Submission{}, err
		}
		for i := range copies {
			copies[i].Title = alt
		}
		ev.Links = copies
	}
	return Submission{ID: newID("s", 8), Group: gid, By: by,
		At: time.Now().UTC(), Event: ev, Status: subWaiting}, nil
}

// ---------- the queue ----------

// queued is one submission as the queue shows it.
type queued struct {
	S                    Submission
	Who, When, Words, By string
	Poster               *poster
}

func (a *App) queue(w W, r R) {
	me, ok := a.me(r)
	gid := r.PathValue("gid")
	var g Group
	org := false
	a.s.Read(func(st State, _ []Entry) {
		g = st.Groups[gid]
		org = ok && st.organizes(gid, me.ID)
	})
	if !org {
		http.NotFound(w, r)
		return
	}
	var waiting, done []queued
	subs := a.subs.list(func(s Submission) bool { return s.Group == gid })
	a.s.Read(func(st State, _ []Entry) {
		for _, s := range subs {
			q := queued{S: s, Who: st.People[s.By].Name,
				When:  whenWords(s.Event),
				Words: statusWords(s),
				By:    st.People[s.DecidedBy].Name}
			if p, ok := posterOf(s.Event); ok {
				q.Poster = &p
			}
			if s.Status == subWaiting {
				waiting = append(waiting, q)
			} else if len(done) < 20 {
				done = append(done, q)
			}
		}
	})
	// The oldest waiting first: it has waited longest.
	for i, j := 0, len(waiting)-1; i < j; i, j = i+1, j-1 {
		waiting[i], waiting[j] = waiting[j], waiting[i]
	}
	a.render(w, r, "queue", map[string]any{
		"Title": "Waiting for " + g.Name, "G": g,
		"Waiting": waiting, "Done": done, "Tab": "groups",
		"Err": r.FormValue("err"), "Sheet": boardSheet})
}

// whenWords is when an event starts, said plainly.
func whenWords(ev Event) string {
	start, end, err := ev.Times()
	if err != nil {
		return ev.Start
	}
	return start.Format("Monday 2 January, 15:04") + "–" +
		end.Format("15:04")
}

func (a *App) decideForm(w W, r R) {
	me, ok := a.me(r)
	gid := r.PathValue("gid")
	org := false
	a.s.Read(func(st State, _ []Entry) {
		org = ok && st.organizes(gid, me.ID)
	})
	sub, found := a.subs.get(r.PathValue("id"))
	if !org || !found || sub.Group != gid {
		http.NotFound(w, r)
		return
	}
	err := a.subs.decide(a.s, sub.ID, me.ID, r.FormValue("answer"),
		r.FormValue("reason"))
	fail(w, r, "/board/"+gid+"/queue", err)
}

// deciding lets one answer through at a time, so a submission is
// never put twice.
var deciding sync.Mutex

var (
	errAnswer       = errors.New("Approve or decline.")
	errNotOrganizer = errors.New(
		"Only the board's organizers answer what is sent to it.")
)

// decide approves or declines a waiting submission, as by, who must
// organize its board: on the web and in Matrix (queueroom.go) alike.
// Approving puts its event in the log in by's name.
func (s *Submissions) decide(store *Store, id, by, answer,
	reason string) error {
	deciding.Lock()
	defer deciding.Unlock()
	sub, ok := s.get(id)
	if !ok || sub.Status != subWaiting {
		return errDecided
	}
	org := false
	store.Read(func(st State, _ []Entry) {
		org = st.organizes(sub.Group, by)
	})
	if !org {
		return errNotOrganizer
	}
	switch answer {
	case "approve":
		err := store.Append(by, OpEvent, sub.Event)
		if err != nil {
			return err
		}
		sub.Status = subApproved
	case "decline":
		sub.Status = subDeclined
		sub.Reason = strings.TrimSpace(reason)
		if r := []rune(sub.Reason); len(r) > 500 {
			sub.Reason = string(r[:500])
		}
	default:
		return errAnswer
	}
	sub.DecidedBy, sub.DecidedAt = by, time.Now().UTC()
	return s.put(sub)
}

// ---------- on /you ----------

// sent is one of your submissions, as /you shows it.
type sent struct {
	Title, Board, BoardID, When, Words, Key string
	Status                                  string
}

func (a *App) sentBy(me string) []sent {
	subs := a.subs.list(func(s Submission) bool { return s.By == me })
	var out []sent
	a.s.Read(func(st State, _ []Entry) {
		for _, s := range subs {
			x := sent{Title: s.Event.Title, BoardID: s.Group,
				Board:  st.Groups[s.Group].Name,
				When:   whenWords(s.Event),
				Words:  statusWords(s),
				Status: s.Status}
			_, put := st.Events[s.Event.UID]
			if put && s.Status == subApproved {
				x.Key = s.Event.UID
			}
			out = append(out, x)
		}
	})
	return out
}
