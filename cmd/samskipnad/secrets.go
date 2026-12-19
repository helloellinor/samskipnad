package main

// What is kept beside the log and never in it: the secret part of
// each calendar link, the hashes of each person's recovery codes, and
// how many times each person was signed out everywhere. The log is
// copied to Matrix and the fediverse; none of this may go with it.
//
// It lives in <log>.secrets.json, written beside itself and then put
// in its place, like the passkeys. Without -log it lives in memory.

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
)

type Secrets struct {
	file string // "" keeps them in memory
	mu   sync.Mutex
	d    secretsFile
}

type secretsFile struct {
	// The secret in each calendar link, by whose calendar it is:
	// "p:" and a person's id, or "g:" and a group's.
	Feeds map[string]string `json:"feeds"`
	// The sha256 of each recovery code not yet used, by person.
	Codes map[string][]string `json:"codes"`
	// How many times every browser a person was signed in on was
	// signed out (Sessions.sign).
	SignOuts map[string]int `json:"signOuts"`
}

func newSecrets(file string) (*Secrets, error) {
	s := &Secrets{file: file, d: secretsFile{
		Feeds: map[string]string{}, Codes: map[string][]string{},
		SignOuts: map[string]int{}}}
	if file == "" {
		return s, nil
	}
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	return s, json.Unmarshal(b, &s.d)
}

// save writes the file whole. The caller holds mu.
func (s *Secrets) save() error {
	if s.file == "" {
		return nil
	}
	b, err := json.MarshalIndent(s.d, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(s.file+".ny", b, 0o600); err != nil {
		return err
	}
	return os.Rename(s.file+".ny", s.file)
}

// ---------- calendar links ----------

func personFeed(id string) string { return "p:" + id }
func groupFeed(id string) string  { return "g:" + id }

// Feed is the secret in owner's calendar link, made the first time
// it is asked for.
func (s *Secrets) Feed(owner string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f, ok := s.d.Feeds[owner]; ok {
		return f, nil
	}
	return s.newFeed(owner)
}

// NewFeed gives owner a new calendar link. The old one stops working.
func (s *Secrets) NewFeed(owner string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.newFeed(owner)
}

func (s *Secrets) newFeed(owner string) (string, error) {
	b := make([]byte, 24)
	rand.Read(b)
	f := base64.RawURLEncoding.EncodeToString(b)
	s.d.Feeds[owner] = f
	return f, s.save()
}

// FeedOwner is whose calendar a link's secret opens. Every secret is
// compared in full, so the time it takes says nothing about how close
// a guess came.
func (s *Secrets) FeedOwner(secret string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := ""
	for owner, f := range s.d.Feeds {
		if subtle.ConstantTimeCompare([]byte(f), []byte(secret)) == 1 {
			found = owner
		}
	}
	return found, found != "" && secret != ""
}

// ---------- recovery codes ----------

// How many codes a person gets at a time, and how they look: twelve
// letters and digits in three groups, from Gehør's alphabet, which
// leaves out 0 o 1 l i so nothing is misread (gehoer/cmd/server).
const (
	codesAtOnce  = 8
	codeAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"
)

func newCode() string {
	var out strings.Builder
	b := make([]byte, 1)
	for n := 0; n < 12; {
		rand.Read(b)
		// 248 is the largest multiple of 31 under 256: past it, a
		// byte would favour the first letters.
		if b[0] >= 248 {
			continue
		}
		if n > 0 && n%4 == 0 {
			out.WriteByte('-')
		}
		out.WriteByte(codeAlphabet[int(b[0])%len(codeAlphabet)])
		n++
	}
	return out.String()
}

// codeHash is how a code is kept: its sha256, the code written as it
// may be typed (any case, with or without dashes and spaces). The
// codes are random enough that a slow hash would add nothing.
func codeHash(code string) string {
	code = strings.ToLower(
		strings.NewReplacer("-", "", " ", "").Replace(code))
	h := sha256.Sum256([]byte(code))
	return hex.EncodeToString(h[:])
}

// NewCodes gives person a fresh set of codes, to be shown once. Any
// codes they had before stop working.
func (s *Secrets) NewCodes(person string) ([]string, error) {
	codes := make([]string, codesAtOnce)
	hashes := make([]string, codesAtOnce)
	for i := range codes {
		codes[i] = newCode()
		hashes[i] = codeHash(codes[i])
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Codes[person] = hashes
	return codes, s.save()
}

// CodesLeft is how many of person's codes are still unused.
func (s *Secrets) CodesLeft(person string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.d.Codes[person])
}

// UseCode spends a code and says whose it was. The same moment, every
// browser that person was signed in on is signed out: whoever has the
// lost phone is not let in by its cookie.
func (s *Secrets) UseCode(code string) (string, error) {
	h := codeHash(code)
	s.mu.Lock()
	defer s.mu.Unlock()
	for person, hashes := range s.d.Codes {
		i := slices.Index(hashes, h)
		if i < 0 {
			continue
		}
		s.d.Codes[person] = slices.Delete(hashes, i, i+1)
		s.d.SignOuts[person]++
		return person, s.save()
	}
	return "", errNoCode
}

var errNoCode = errors.New("That code is not known here, or was used.")

// SignedOut is how many times person was signed out everywhere. A
// nil Secrets (in some tests) has signed nobody out.
func (s *Secrets) SignedOut(person string) int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.SignOuts[person]
}
