package main

// A member's own Matrix account, linked to their person here. Only a
// linked account can change anything from Matrix: what anyone else
// writes in a room (a stranger in a federated room, a visitor at the
// café) stays in Matrix and never reaches the log.
//
// Linking proves two things. The web session says who the person is.
// A code, sent from Samskipnad's bot to the Matrix account in a room
// of its own and typed back on /you, says the person holds that
// account. Nobody can link an account they cannot read.
//
// The links sit beside the log (<log>.matrix.json), never in it, as
// passkeys do: the log is copied to Matrix and the fediverse, and
// which account a member has elsewhere is their own business. It
// also keeps the rule out of reach of person.put, which an organizer
// may write for anyone.

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

type link struct {
	MXID string `json:"mxid"`
	DM   string `json:"dm,omitempty"` // the bot's room with them
}

// pending is a code on its way to an account.
type pending struct {
	link
	code  string
	sent  time.Time
	tries int
}

type Links struct {
	file string // "": memory only
	mu   sync.Mutex
	// person -> account
	people map[string]link
	wait   map[string]*pending
}

// How long a code lasts, how often one may be asked for, and how many
// guesses it takes.
const (
	codeLasts = 30 * time.Minute
	codeEvery = time.Minute
	codeTries = 5
)

var (
	errNotMXID = errors.New(
		"That is not a Matrix ID. It looks like @name:server.org.")
	errTaken = errors.New(
		"That Matrix account is linked to someone else.")
	errOurs = errors.New(
		"That account is one Samskipnad makes itself. " +
			"Use your own.")
	errTooSoon = errors.New(
		"A code is on its way. Wait a minute to ask for another.")
	errNoLink = errors.New(
		"Ask for a code first.")
	errBadCode = errors.New(
		"That is not the code. Look again at the message.")
	errOldCode = errors.New(
		"That code is too old, or guessed at too often. " +
			"Ask for a new one.")
)

// mxidRe is the grammar of a user ID, a little wider in the local
// part than new accounts get, since old ones may be.
var mxidRe = regexp.MustCompile(
	`^@[A-Za-z0-9._=/+-]+:[A-Za-z0-9.-]+(:[0-9]{1,5})?$`)

func newLinks(file string) (*Links, error) {
	l := &Links{file: file, people: map[string]link{},
		wait: map[string]*pending{}}
	if file == "" {
		return l, nil
	}
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &l.people); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return l, nil
}

// save writes the file whole, through a temporary one, so a crash
// leaves the old links or the new ones, never half.
func (l *Links) save() error {
	if l.file == "" {
		return nil
	}
	b, err := json.MarshalIndent(l.people, "", "  ")
	if err != nil {
		return err
	}
	tmp := l.file + ".ny"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.file)
}

// Who finds the person a Matrix account is linked to.
func (l *Links) Who(mxid string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for p, k := range l.people {
		if k.MXID == mxid {
			return p, true
		}
	}
	return "", false
}

// Of is the account a person linked, if any.
func (l *Links) Of(person string) link {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.people[person]
}

// Waiting is the account a code went to, while it lasts.
func (l *Links) Waiting(person string, now time.Time) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.wait[person]
	if w == nil || now.Sub(w.sent) > codeLasts {
		return ""
	}
	return w.MXID
}

// start makes a code for person to prove mxid with. ours says which
// accounts are Samskipnad's own. The caller sends the code; dm is
// the room it went to last time, if any.
func (l *Links) start(person, mxid string, now time.Time,
	ours func(string) bool) (code, dm string, err error) {
	mxid = strings.TrimSpace(mxid)
	if !mxidRe.MatchString(mxid) || len(mxid) > 255 {
		return "", "", errNotMXID
	}
	if ours(mxid) {
		return "", "", errOurs
	}
	if p, ok := l.Who(mxid); ok && p != person {
		return "", "", errTaken
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if w := l.wait[person]; w != nil && now.Sub(w.sent) < codeEvery {
		return "", "", errTooSoon
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", "", err
	}
	code = fmt.Sprintf("%06d", n.Int64())
	if old := l.people[person]; old.MXID == mxid {
		dm = old.DM
	}
	if w := l.wait[person]; w != nil && w.MXID == mxid {
		dm = w.DM
	}
	l.wait[person] = &pending{link{mxid, dm}, code, now, 0}
	return code, dm, nil
}

// sentTo notes the room a code went to, so the next one goes there
// too and the link keeps it.
func (l *Links) sentTo(person, dm string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w := l.wait[person]; w != nil {
		w.DM = dm
	}
}

// keepDM notes the bot's room with a linked account, made for a
// reminder (mirror.go, dm).
func (l *Links) keepDM(person, dm string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	k, ok := l.people[person]
	if !ok {
		return
	}
	k.DM = dm
	l.people[person] = k
	if err := l.save(); err != nil {
		log.Printf("links: %v", err)
	}
}

// drop forgets a code that could not be sent.
func (l *Links) drop(person string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.wait, person)
}

// confirm links the account when the code is right.
func (l *Links) confirm(person, code string, now time.Time) (
	string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.wait[person]
	switch {
	case w == nil:
		return "", errNoLink
	case now.Sub(w.sent) > codeLasts || w.tries >= codeTries:
		delete(l.wait, person)
		return "", errOldCode
	case strings.TrimSpace(code) != w.code:
		w.tries++
		return "", errBadCode
	}
	for p, k := range l.people {
		if k.MXID == w.MXID && p != person {
			return "", errTaken
		}
	}
	delete(l.wait, person)
	old := l.people[person]
	l.people[person] = w.link
	if err := l.save(); err != nil {
		l.people[person] = old
		return "", err
	}
	return w.MXID, nil
}

// unlink forgets a person's account, and says which it was.
func (l *Links) unlink(person string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.wait, person)
	old, ok := l.people[person]
	if !ok {
		return "", nil
	}
	delete(l.people, person)
	if err := l.save(); err != nil {
		l.people[person] = old
		return "", err
	}
	return old.MXID, nil
}

// ---------- the form on /you ----------

// linkMatrix is the three buttons in the Matrix part of /you: send a
// code, type it in, or let go of the account.
func (a *App) linkMatrix(w W, r R) {
	me, ok := a.me(r)
	if !ok || a.links == nil || a.mx == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	now := time.Now()
	var err error
	switch r.FormValue("do") {
	case "send":
		var code, dm string
		code, dm, err = a.links.start(me.ID, r.FormValue("mxid"),
			now, a.mx.ours)
		if err != nil {
			break
		}
		mxid := a.links.Waiting(me.ID, now)
		dm, err = a.mx.sendCode(mxid, dm, code)
		if err != nil {
			a.links.drop(me.ID)
			err = fmt.Errorf("The code could not be sent to %s. "+
				"Is the ID right?", mxid)
			break
		}
		a.links.sentTo(me.ID, dm)
	case "confirm":
		_, err = a.links.confirm(me.ID, r.FormValue("code"), now)
		if err == nil {
			a.mx.welcome(me.ID)
		}
	case "unlink":
		var gone string
		gone, err = a.links.unlink(me.ID)
		if gone != "" {
			a.mx.farewell(me.ID, gone)
		}
	}
	fail(w, r, "/you", err)
}
