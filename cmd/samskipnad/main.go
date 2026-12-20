// Command samskipnad keeps several kinds of group (a children's
// team, a large yoga studio, a language society) as one log, and
// reads the same log out as iCalendar, ActivityPub and Matrix. The
// web page is just one more reader.
//
//	go run ./cmd/samskipnad -addr 127.0.0.1:8101
//	go run ./cmd/samskipnad -log /tmp/groups.jsonl   # keeps the log
//
// Standard library only. See README.md beside this file.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Short names for the handler signature, so routes fit on a line.
type (
	W = http.ResponseWriter
	R = *http.Request
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8101", "listen address")
	path := flag.String("log", "", "JSON-lines log file (empty: memory)")
	hs := flag.String("matrix", "", "homeserver URL (empty: dry run)")
	reg := flag.String("matrix-registration", "",
		"application service registration file (has as_token)")
	server := flag.String("matrix-server", "localhost",
		"the homeserver's server_name")
	home, _ := os.UserHomeDir()
	style := flag.String("style", home+"/kjernekraft",
		"kjernekraft checkout, for its stylesheet and fonts")
	origin := flag.String("origin", "",
		"the address people use, e.g. https://example.org; passkeys "+
			"belong to it (empty: the address a request came to)")
	dev := flag.Bool("dev", false,
		"the developer page and shortcuts: be anyone, see the log. "+
			"Never on a server others can reach")
	backupDir := flag.String("backup", "",
		"a folder for a daily copy of the log and what is kept "+
			"beside it (backup.go); needs -log")
	smsMode := flag.String("sms", "",
		`texts: "phone" (the gateway app, docs/sms-gateway.md), `+
			`"fake" (sent nowhere; see /dev/sms), or "" for none `+
			`(with -dev: fake)`)
	smsRate := flag.String("sms-rate", "30/30m",
		"at most this many texts to the gateway in this time; "+
			"Android asks before its 31st in 30 minutes")
	smsCap := flag.Int("sms-day-cap", 200,
		"at most this many SMS parts a day (160 characters each, "+
			"70 with letters outside GSM); 0: no cap")
	smsNumber := flag.String("sms-number", "",
		"the gateway phone's own number, shown on /you")
	addDevice := flag.String("sms-add-device", "",
		"make a token for a gateway phone of this name, print it, "+
			"and stop; needs -log")
	codesForID := flag.String("recovery-codes-for", "",
		"print fresh recovery codes for the person with this id, and "+
			"stop (recover.go); needs -log and the server stopped")
	flag.Parse()
	if *backupDir != "" && *path == "" {
		log.Fatal("-backup needs -log: a log in memory has no copy")
	}
	if *smsMode == "" && *dev {
		*smsMode = "fake"
	}

	s := NewStore()
	if err := open(s, *path); err != nil {
		log.Fatal(err)
	}
	if *codesForID != "" {
		err := codesFor(s, *path, *addr, *codesForID, os.Stdout)
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	texts, gateway, err := openTexts(s, *path, *smsMode, *smsRate,
		*smsCap, *addDevice)
	if err != nil {
		log.Fatal(err)
	}
	if *addDevice != "" {
		return
	}
	// One clock for the scheduler and all it uses (schedule.go).
	clock := &devClock{}
	if texts != nil {
		texts.Number, _ = normPhone(*smsNumber)
		texts.now = clock.Now
	}
	// Members' own Matrix accounts sit beside the log (link.go).
	linkPath := ""
	if *path != "" {
		linkPath = *path + ".matrix.json"
	}
	links, err := newLinks(linkPath)
	if err != nil {
		log.Fatal(err)
	}
	if *hs != "" {
		m, err := NewMirror(*hs, *reg, *server, s)
		if err != nil {
			log.Fatal(err)
		}
		m.links = links
		m.now = clock.Now
		mirror = m
		s.Listen(m.Send)
		log.Printf("mirroring to %s as an application service", *hs)
	}
	log.Printf("listening on http://%s", *addr)
	keyPath, pkPath, secPath := "", "", ""
	if *path != "" {
		keyPath, pkPath = *path+".key", *path+".passkeys.json"
		secPath = *path + ".secrets.json"
	}
	ses, err := newSessions(keyPath)
	if err != nil {
		log.Fatal(err)
	}
	sec, err := newSecrets(secPath)
	if err != nil {
		log.Fatal(err)
	}
	ses.Secure = strings.HasPrefix(*origin, "https://")
	ses.sec = sec
	pk, err := newPasskeys(pkPath, strings.TrimSuffix(*origin, "/"))
	if err != nil {
		log.Fatal(err)
	}
	pk.sayElsewhere()
	// Papers live beside the log; a log in memory gets a temporary
	// folder.
	filesDir := filepath.Join(os.TempDir(), "samskipnad-files")
	if *path != "" {
		filesDir = *path + ".files"
	}
	files, err := newFiles(filesDir)
	if err != nil {
		log.Fatal(err)
	}
	if *backupDir != "" {
		go backupDaily(s, *path, *backupDir)
	}
	mux := routes(s, *dev, ses)
	styleRoutes(mux, *style)
	app := &App{s: s, ses: ses, pk: pk, sec: sec, files: files,
		dev: *dev, links: links, mx: mirror, sms: texts,
		clock: clock}
	// The question, nudges and reminders (schedule.go).
	if mirror != nil || texts != nil {
		app.sched = newSchedule(s, mirror, texts)
		app.sched.now = clock.Now
		if mirror != nil && texts != nil {
			mirror.channel = texts.Channel
		}
	}
	app.allRoutes(mux)
	if mirror != nil {
		mirror.appRoutes(mux)
	}
	if gateway != nil {
		gateway.Routes(mux)
		go gateway.Run(context.Background())
		log.Printf("texts through the %s gateway", *smsMode)
	}
	if app.sched != nil {
		s.Listen(app.sched.onEntry)
		go app.sched.Run(time.Minute)
	}
	guard := &Guard{ses: ses, origin: pk.origin, next: mux}
	log.Fatal(http.ListenAndServe(*addr, guard))
}

// allRoutes are the product's routes: the screens, passkeys, calendar
// links and recovery codes.
func (a *App) allRoutes(mux *http.ServeMux) {
	a.routes(mux)
	a.passkeyRoutes(mux)
	a.feedRoutes(mux)
	a.recoverRoutes(mux)
	a.smsRoutes(mux)
}

// open replays the log file if there is one, or seeds the demo.
func open(s *Store, path string) error {
	if path == "" {
		return seed(s)
	}
	flags := os.O_RDWR | os.O_CREATE | os.O_APPEND
	f, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return err
	}
	var entries []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var e Entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		entries = append(entries, e)
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if err := s.Replay(entries); err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	s.persist = func(e Entry) error { return enc.Encode(e) }
	if len(entries) == 0 {
		return seed(s)
	}
	return nil
}

const apType = "application/activity+json"

// mirror is the live Matrix copy, or nil when only the dry run runs.
var mirror *Mirror

func routes(s *Store, dev bool, ses *Sessions) *http.ServeMux {
	mux := http.NewServeMux()
	read := s.Read
	// The developer page acts as anyone (?as=) and shows the whole
	// log, so its routes exist only with -dev. The feeds below them
	// are the public face and are always there.
	nop := func(string, func(W, R)) {}
	h := nop
	if dev {
		h = mux.HandleFunc
	}

	h("GET /dev", func(w W, r R) { page(s, ses, w, r) })

	h("POST /rsvp", func(w W, r R) {
		err := s.Append(r.FormValue("as"), OpRSVP, RSVP{
			Event:        r.FormValue("event"),
			RecurrenceID: r.FormValue("rid"),
			For:          r.FormValue("for"),
			Status:       r.FormValue("status"),
		})
		back(w, r, err)
	})

	h("POST /settle", func(w W, r R) {
		err := s.Append(r.FormValue("as"), OpSettle, Settle{
			Request: r.FormValue("request"),
			For:     r.FormValue("for"),
			Method:  r.FormValue("method"),
		})
		back(w, r, err)
	})

	h("POST /event", func(w W, r R) {
		ev, err := eventFromForm(r)
		if err == nil {
			err = s.Append(r.FormValue("as"), OpEvent, ev)
		}
		back(w, r, err)
	})

	h("GET /log", func(w W, r R) {
		read(func(_ State, l []Entry) { writeJSON(w, "", l) })
	})

	// One person's calendar, across all their groups.
	h("GET /calendar.ics", func(w W, r R) {
		icsHeader(w)
		who := r.FormValue("who")
		read(func(st State, _ []Entry) {
			fmt.Fprint(w, personalICS(st, who, baseURL(r),
				time.Now()))
		})
	})

	// A group's public timetable.
	h("GET /g/{gid}/calendar.ics", func(w W, r R) {
		read(func(st State, _ []Entry) {
			gid := r.PathValue("gid")
			if _, ok := st.Groups[gid]; !ok {
				http.NotFound(w, r)
				return
			}
			icsHeader(w)
			fmt.Fprint(w, groupICS(st, gid, baseURL(r), false))
		})
	})

	h("GET /.well-known/webfinger", func(w W, r R) {
		read(func(st State, _ []Entry) {
			res := r.FormValue("resource")
			acct := strings.TrimPrefix(res, "acct:")
			gid, host, _ := strings.Cut(acct, "@")
			if _, ok := st.Groups[gid]; !ok || host != r.Host {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, "application/jrd+json",
				webfinger(gid, r.Host, baseURL(r)))
		})
	})

	h("GET /ap/g/{gid}", func(w W, r R) {
		read(func(st State, _ []Entry) {
			gid := r.PathValue("gid")
			if _, ok := st.Groups[gid]; !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, apType, apActor(st, gid, baseURL(r)))
		})
	})

	h("GET /ap/g/{gid}/outbox", func(w W, r R) {
		read(func(st State, _ []Entry) {
			gid := r.PathValue("gid")
			if _, ok := st.Groups[gid]; !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, apType,
				apOutbox(st, gid, baseURL(r), time.Now()))
		})
	})

	h("GET /ap/events/{key...}", func(w W, r R) {
		read(func(st State, _ []Entry) {
			o, ok := findOccurrence(st, r.PathValue("key"))
			if !ok || o.Event.Privacy != "public" {
				http.NotFound(w, r)
				return
			}
			obj := apEvent(o, baseURL(r))
			obj["@context"] = asContext
			writeJSON(w, apType, obj)
		})
	})

	h("GET /matrix", func(w W, r R) {
		read(func(st State, l []Entry) {
			writeJSON(w, "", matrixDryRun(st, l))
		})
	})

	h("GET /people/{id}", func(w W, r R) {
		read(func(st State, _ []Entry) {
			p, ok := st.People[r.PathValue("id")]
			if !ok {
				http.NotFound(w, r)
				return
			}
			writeJSON(w, "", p)
		})
	})
	return mux
}

func icsHeader(w W) {
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
}

func writeJSON(w W, typ string, v any) {
	if typ == "" {
		typ = "application/json"
	}
	w.Header().Set("Content-Type", typ+"; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	enc.Encode(v)
}

// back returns to the page as the same person in the same group,
// carrying any refusal.
func back(w W, r R, err error) {
	q := url.Values{"as": {r.FormValue("as")}, "g": {r.FormValue("g")}}
	if err != nil {
		q.Set("err", err.Error())
	}
	http.Redirect(w, r, "/dev?"+q.Encode(), http.StatusSeeOther)
}

func eventFromForm(r R) (Event, error) {
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		return Event{}, fmt.Errorf("an event needs a title")
	}
	// datetime-local sends "2026-12-22T17:30".
	start := r.FormValue("start")
	if _, err := time.Parse("2006-01-02T15:04", start); err != nil {
		return Event{}, fmt.Errorf("start time: %w", err)
	}
	mins, err := strconv.Atoi(r.FormValue("minutes"))
	if err != nil || mins <= 0 {
		return Event{}, fmt.Errorf("length in minutes, please")
	}
	seats, _ := strconv.Atoi(r.FormValue("max"))
	times, _ := strconv.Atoi(r.FormValue("times"))
	privacy := "private"
	if r.FormValue("public") == "on" {
		privacy = "public"
	}
	ev := Event{
		UID:          fmt.Sprintf("ev%d", time.Now().UnixNano()),
		Group:        r.FormValue("g"),
		Title:        title,
		Description:  strings.TrimSpace(r.FormValue("description")),
		Start:        start + ":00",
		TimeZone:     "Europe/Oslo",
		Duration:     fmt.Sprintf("PT%dM", mins),
		Location:     strings.TrimSpace(r.FormValue("location")),
		Status:       "confirmed",
		Privacy:      privacy,
		JoinMode:     r.FormValue("join"),
		MaxAttendees: seats,
	}
	if times > 1 {
		ev.RecurrenceRules = []RecurrenceRule{weekly(times)}
	}
	return ev, nil
}

func weekly(n int) RecurrenceRule {
	return RecurrenceRule{"RecurrenceRule", "weekly", n}
}
