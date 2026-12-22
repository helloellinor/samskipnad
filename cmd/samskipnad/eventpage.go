package main

// What an event page holds besides who is coming: where it is, the
// papers that go with it, and its form. An organizer changes the
// first three on the page itself; everyone fills in the form, for
// themselves and for each child they answer for.
//
//	/title/{key}   its title, written over where it stands
//	/where/{key}   the place: words, address, a pin pasted from a map
//	/papers/{key}  a file put on the event, or taken off
//	/ask/{key}     a question put on the form, or taken off
//	/reply/{key}   one person's answers to the form
//	/reminders/{key} when people hear again (remindpage.go)
//	/f/{sha256}    a paper
//	/ics/{key}     the event alone, for any calendar
//
// Each form posts with htmx and gets the event column back, drawn
// again with a word under the form that was sent.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// note is what a form says after it was sent. A refused form comes
// back with what was typed in it.
type note struct {
	Msg   string
	Bad   bool
	Typed url.Values // only when Bad
}

// typed is a field of a form: what was typed if the form was refused,
// else what the event has.
func (n note) typed(field, now string) string {
	if n.Bad && n.Typed.Has(field) {
		return n.Typed.Get(field)
	}
	return now
}

// ---------- what the page shows ----------

type formLine struct {
	Q     Question
	Value string
}

// personForm is the form for one person: you, or a child.
type personForm struct {
	ID    string // the form's element id
	Who   who
	Self  bool
	Lines []formLine
	Note  note
}

// formsFor gives a form to each person the viewer answers for, except
// those who said no. "During" questions wait for the day.
func formsFor(st State, o Occurrence, c weekCard,
	notes map[string]note) []personForm {
	ev := o.Event
	open := !time.Now().Before(o.Start.Add(-duringOpens))
	var out []personForm
	for _, row := range c.Rows {
		if row.Shown == "declined" {
			continue
		}
		f := personForm{ID: "skjema-" + row.Who.ID, Who: row.Who,
			Self: row.Self, Note: notes["skjema-"+row.Who.ID]}
		given := st.Answers[o.Key()][row.Who.ID]
		for _, q := range ev.Questions {
			if q.When == "during" && !open {
				continue
			}
			f.Lines = append(f.Lines, formLine{q, given[q.ID]})
		}
		if len(f.Lines) > 0 {
			out = append(out, f)
		}
	}
	return out
}

// editData is the organizer's side of the page.
type editData struct {
	Title               string
	Where, Address, Pin string
	Alt                 string // the poster's words
	Questions           []Question
	Papers              []paper
	Notes               map[string]note
	Remind              remindForm
}

func editFor(ev Event, notes map[string]note) editData {
	e := editData{Where: ev.Location, Address: ev.Address,
		Questions: ev.Questions, Papers: papersOf(ev), Notes: notes}
	if p := placeOf(ev); p.Pin {
		e.Pin = p.Lat + ", " + p.Lon
	}
	e.Title = oneLine(notes["tittel"].typed("title", ev.Title))
	place := notes["stad"]
	e.Where = place.typed("location", e.Where)
	e.Address = place.typed("address", e.Address)
	e.Pin = place.typed("pin", e.Pin)
	p, _ := posterOf(ev)
	e.Alt = notes["poster"].typed("alt", p.Alt)
	return e
}

// answered is one person's answers, as the organizer reads them.
type answered struct {
	Who   who
	Lines []formLine
}

func answersOf(st State, o Occurrence) []answered {
	var out []answered
	for id, given := range st.Answers[o.Key()] {
		a := answered{Who: whoIs(st, id)}
		for _, q := range o.Event.Questions {
			if v := given[q.ID]; v != "" {
				a.Lines = append(a.Lines, formLine{q, v})
			}
		}
		if len(a.Lines) > 0 {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Who.Name < out[j].Who.Name
	})
	return out
}

// ---------- changing the event ----------

// change lets an organizer change one event. The whole event is put
// again (event.put replaces by uid), so every reader of the log sees
// the new version.
func (a *App) change(w W, r R, form string, fn func(*Event) error) {
	me, ok := a.me(r)
	if !ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	key := r.PathValue("key")
	uid, _, _ := strings.Cut(key, "/")
	var ev Event
	found := false
	a.s.Read(func(st State, _ []Entry) {
		ev, found = st.Events[uid]
		found = found && st.organizes(ev.Group, me.ID)
	})
	if !found {
		http.NotFound(w, r)
		return
	}
	// The state's slices are not ours to change in place.
	ev.Links = slices.Clone(ev.Links)
	ev.Questions = slices.Clone(ev.Questions)
	err := fn(&ev)
	if err == nil {
		err = a.s.Append(me.ID, OpEvent, ev)
	}
	a.answerForm(w, r, key, form, err, "Saved.")
}

// answerForm ends a post from one of the page's forms: the column
// again for htmx, or the page for a browser on its own.
func (a *App) answerForm(w W, r R, key, form string, err error,
	done string) {
	if !hx(r) {
		fail(w, r, "/e/"+key, err)
		return
	}
	n := note{Msg: done}
	if err != nil {
		n = note{sentence(err.Error()), true, r.Form}
	}
	a.eventPage(w, r, key, map[string]note{form: n})
}

// title renames the event: its title on the page is the field.
func (a *App) title(w W, r R) {
	a.change(w, r, "tittel", func(ev *Event) error {
		ev.Title = oneLine(r.FormValue("title"))
		return goodTitle(ev.Title)
	})
}

func goodTitle(s string) error {
	switch {
	case s == "":
		return errNoTitle
	case len([]rune(s)) > maxTitle:
		return errLongTitle
	}
	return nil
}

var errNoPin = errors.New(
	"No coordinates in that. Paste a link from a map, or two numbers.")

func (a *App) where(w W, r R) {
	a.change(w, r, "stad", func(ev *Event) error {
		ev.Location = strings.TrimSpace(r.FormValue("location"))
		ev.Address = strings.TrimSpace(r.FormValue("address"))
		pin := strings.TrimSpace(r.FormValue("pin"))
		if pin == "" {
			ev.Coordinates = ""
			return nil
		}
		lat, lon, ok := readPin(pin)
		if !ok {
			return errNoPin
		}
		ev.Coordinates = geoURI(lat, lon)
		return nil
	})
}

func (a *App) papers(w W, r R) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	a.change(w, r, "papir", func(ev *Event) error {
		err := r.ParseMultipartForm(1 << 20)
		if err != nil && !errors.Is(err, http.ErrNotMultipart) {
			return errors.New("That file is bigger than 10 MB.")
		}
		if gone := r.FormValue("remove"); gone != "" {
			drop := func(l Link) bool {
				return l.Href == gone && l.Rel != relPoster
			}
			ev.Links = slices.DeleteFunc(ev.Links, drop)
			return nil
		}
		file, head, err := r.FormFile("file")
		if err != nil {
			return errors.New("Choose a file.")
		}
		defer file.Close()
		sniff := make([]byte, 512)
		n, _ := io.ReadFull(file, sniff)
		kind := paperType(sniff[:n])
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return err
		}
		href, size, err := a.files.keep(file)
		if err != nil {
			return err
		}
		for _, l := range ev.Links {
			if l.Href == href && l.Rel != relPoster {
				return errors.New("That file is here already.")
			}
		}
		title := strings.TrimSpace(r.FormValue("title"))
		if title == "" {
			title = head.Filename
			if kindWord(kind) != "file" {
				ext := filepath.Ext(title)
				title = strings.TrimSuffix(title, ext)
			}
		}
		ev.Links = append(ev.Links, Link{Href: href, Title: title,
			ContentType: kind, Size: size, Rel: "enclosure"})
		return nil
	})
}

func (a *App) ask(w W, r R) {
	a.change(w, r, "sporsmal", func(ev *Event) error {
		if gone := r.FormValue("remove"); gone != "" {
			drop := func(q Question) bool { return q.ID == gone }
			ev.Questions = slices.DeleteFunc(ev.Questions, drop)
			return nil
		}
		q := Question{ID: newID("q", 4),
			Text: strings.TrimSpace(r.FormValue("text")),
			Kind: r.FormValue("kind"), When: r.FormValue("when")}
		if q.Text == "" {
			return errors.New("Write the question.")
		}
		ev.Questions = append(ev.Questions, q)
		return nil
	})
}

// reply keeps one person's answers. Only what changed is written, so
// sending the same form twice adds nothing to the log.
func (a *App) reply(w W, r R) {
	me, ok := a.me(r)
	if !ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	key := r.PathValue("key")
	uid, rid, _ := strings.Cut(key, "/")
	r.ParseForm()
	person := r.FormValue("for")
	var ev Event
	var given map[string]string
	a.s.Read(func(st State, _ []Entry) {
		ev = st.Events[uid]
		given = st.Answers[key][person]
	})
	var err error
	for _, q := range ev.Questions {
		sent, ok := r.Form["q-"+q.ID]
		if !ok {
			continue
		}
		v := strings.TrimSpace(sent[0])
		if v == given[q.ID] {
			continue
		}
		err = a.s.Append(me.ID, OpAnswer,
			Answer{uid, rid, person, q.ID, v})
		if err != nil {
			break
		}
	}
	a.answerForm(w, r, key, "skjema-"+person, err, "Sent.")
}

// eventCal is the event alone, as a file any calendar opens.
func (a *App) eventCal(w W, r R) {
	me, _ := a.me(r)
	key := r.PathValue("key")
	var body string
	base := a.pk.originOf(r)
	a.s.Read(func(st State, _ []Entry) {
		if o, ok := see(st, key, me.ID); ok {
			body = eventICS(o, base)
		}
	})
	if body == "" {
		http.NotFound(w, r)
		return
	}
	icsHeader(w)
	w.Header().Set("Content-Disposition",
		`attachment; filename="event.ics"`)
	fmt.Fprint(w, body)
}
