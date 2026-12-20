package main

// Passkeys, the way Gehør has them (gehoer/cmd/server/main.go, copied
// and cut down 2026-12-18). Change the checks there first.
//
// Nobody is remembered until they ask to be. The cookie that says who
// you are is set at one moment only: when you make a passkey, or sign
// in with one. Before that the server keeps nothing about a visitor.
// The passkey itself lives in the phone's or computer's keychain, which
// brings it to the person's other devices; that is how they get back
// in anywhere, with no password.
//
//	POST /passkey/challenge  something to sign, and who a new passkey
//	                         would be for
//	POST /passkey/new        a new passkey: for a new person (with the
//	                         name they wrote), or one more for you
//	POST /passkey/signin     a signed challenge: the cookie
//	POST /signout            the cookie is gone
//
// The public keys are kept beside the log (<log>.passkeys.json), never
// in it: the log is copied to Matrix and the fediverse, and a passkey
// belongs to one site name. A group that moves keeps its passkeys only
// if it keeps its name (README, "Passkeys and moving").

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

type credential struct {
	ID   string    `json:"id"`  // the credential's id, base64url
	Key  string    `json:"key"` // its public key, SPKI DER, base64url
	Alg  int       `json:"alg"` // COSE: -7 ES256, -8 EdDSA, -257 RS256
	Made time.Time `json:"made"`
	// RP is the site name it was made for. Only there will a browser
	// offer it; those made before 2026-12-20 have none written.
	RP string `json:"rp,omitempty"`
}

// What a person is told when a passkey does not let them in: plain
// words, and what to do next. A browser offers a passkey only at the
// address it was made at, so one made at an old address is never
// offered here; that is the first thing to say.
const (
	saidUnknown = "This site does not know that passkey. A passkey " +
		"works only at the address where it was made. If you made " +
		"yours somewhere else, make a new one here."
	saidElsewhere = "That passkey belongs to another address. Make " +
		"a new one here."
	saidTooLate = "That took too long. Try again."
	saidNoMatch = "That passkey did not work here. Try again, or " +
		"make a new one."
	saidTooMany  = "Too many tries. Wait a minute."
	saidNotKept  = "The passkey could not be kept. Try again later."
	saidNotKnown = "This kind of passkey does not work here. Try " +
		"another device."
)

// Why clientData refuses, for the log and for the words above.
var (
	errTooLate   = errors.New("challenge unknown, used or too old")
	errElsewhere = errors.New("made for another origin")
	errKind      = errors.New("not the act asked for")
)

type issued struct {
	user  string // the person a new passkey may be made for
	until time.Time
}

type Passkeys struct {
	file   string // "" keeps them in memory
	origin string // the page passkeys are used from; "" = the request's
	mu     sync.Mutex
	creds  map[string][]credential // by person id
	issued map[string]issued       // challenges handed out
	hits   map[string][]time.Time  // requests by address, last minute
}

var personRE = regexp.MustCompile(`^p[0-9a-f]{10}$`)

func newPasskeys(file, origin string) (*Passkeys, error) {
	p := &Passkeys{file: file, origin: origin,
		creds:  map[string][]credential{},
		issued: map[string]issued{}, hits: map[string][]time.Time{}}
	if file == "" {
		return p, nil
	}
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	return p, json.Unmarshal(b, &p.creds)
}

// originOf is the page a passkey may be used from: the -origin flag,
// or the address the request came to.
func (p *Passkeys) originOf(r R) string {
	if p.origin != "" {
		return p.origin
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// rpID is the site name passkeys belong to: the origin's host, no port.
func (p *Passkeys) rpID(r R) string {
	u, err := url.Parse(p.originOf(r))
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func (p *Passkeys) count(person string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.creds[person])
}

func (p *Passkeys) find(person, id string) (credential, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.creds[person] {
		if c.ID == id {
			return c, true
		}
	}
	return credential{}, false
}

func (p *Passkeys) add(person string, c credential) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.creds[person] = append(p.creds[person], c)
	if p.file == "" {
		return nil
	}
	b, err := json.MarshalIndent(p.creds, "", "  ")
	if err != nil {
		return err
	}
	// written beside it, then put in its place: never half a file
	if err := os.WriteFile(p.file+".ny", b, 0o600); err != nil {
		return err
	}
	return os.Rename(p.file+".ny", p.file)
}

func (p *Passkeys) issue(user string) string {
	b := make([]byte, 32)
	rand.Read(b)
	c := base64.RawURLEncoding.EncodeToString(b)
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for k, v := range p.issued {
		if now.After(v.until) {
			delete(p.issued, k)
		}
	}
	p.issued[c] = issued{user, now.Add(5 * time.Minute)}
	return c
}

// clientData checks what the browser says it signed: the kind of act,
// a challenge handed out here and not used before, and the page it was
// asked from. It gives the person the challenge was handed out for.
func (p *Passkeys) clientData(r R, raw []byte, kind string) (string, error) {
	var cd struct {
		Type      string `json:"type"`
		Challenge string `json:"challenge"`
		Origin    string `json:"origin"`
	}
	if json.Unmarshal(raw, &cd) != nil {
		return "", errKind
	}
	p.mu.Lock()
	is, ok := p.issued[cd.Challenge]
	delete(p.issued, cd.Challenge)
	p.mu.Unlock()
	switch {
	case cd.Origin != p.originOf(r):
		return "", fmt.Errorf("%w: %q", errElsewhere, cd.Origin)
	case cd.Type != kind:
		return "", errKind
	case !ok || time.Now().After(is.until):
		return "", errTooLate
	}
	return is.user, nil
}

// sayElsewhere writes in the log, at start, how many passkeys kept
// here were made under another site name (a move, or a new -origin).
// Nobody can sign in with those here; they need new ones.
func (p *Passkeys) sayElsewhere() {
	if p.origin == "" {
		return // the site name is known only from each request
	}
	u, err := url.Parse(p.origin)
	if err != nil {
		return
	}
	if n, names := p.elsewhere(u.Hostname()); n > 0 {
		log.Printf("%d passkeys here were made for %s, not %s: "+
			"they cannot sign in here; their people need new ones",
			n, strings.Join(names, ", "), u.Hostname())
	}
}

// said is what a person is told when clientData refuses.
func said(err error) string {
	switch {
	case errors.Is(err, errElsewhere):
		return saidElsewhere
	case errors.Is(err, errTooLate):
		return saidTooLate
	}
	return saidNoMatch
}

// elsewhere counts the passkeys kept here that were made for another
// site name than this one's: no browser will offer them here. main
// says so when it starts.
func (p *Passkeys) elsewhere(rp string) (n int, names []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	seen := map[string]bool{}
	for _, cs := range p.creds {
		for _, c := range cs {
			if c.RP != "" && c.RP != rp {
				n++
				if !seen[c.RP] {
					seen[c.RP] = true
					names = append(names, c.RP)
				}
			}
		}
	}
	return n, names
}

// allow counts a request from the address and says whether it is
// within thirty a minute.
func (p *Passkeys) allow(r R) bool {
	addr := clientAddr(r)
	now := time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	recent := p.hits[addr][:0]
	for _, t := range p.hits[addr] {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	p.hits[addr] = recent
	if len(recent) >= 30 {
		return false
	}
	p.hits[addr] = append(recent, now)
	return true
}

// clientAddr is the address a request came from. X-Forwarded-For is
// believed only when the connection itself comes from this machine (a
// proxy in front, like Tailscale Funnel on heim), and then only its
// last entry: the one that proxy added. Anything before it the client
// wrote itself, and a client that may name any address is never
// counted twice.
func clientAddr(r R) string {
	addr, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		addr = r.RemoteAddr
	}
	ip := net.ParseIP(addr)
	fwd := r.Header.Values("X-Forwarded-For")
	if ip == nil || !ip.IsLoopback() || len(fwd) == 0 {
		return addr
	}
	hops := strings.Split(fwd[len(fwd)-1], ",")
	if last := strings.TrimSpace(hops[len(hops)-1]); last != "" {
		return last
	}
	return addr
}

// verifyAssertion checks a signature made with the passkey: over the
// authenticator's data and the hash of what the browser signed, for
// this site, with the person present.
func verifyAssertion(c credential, rpID string,
	authData, clientData, sig []byte) error {
	if len(authData) < 37 {
		return errors.New("authenticatorData")
	}
	want := sha256.Sum256([]byte(rpID))
	if subtle.ConstantTimeCompare(authData[:32], want[:]) != 1 {
		return errors.New("another site's passkey")
	}
	if authData[32]&0x01 == 0 {
		return errors.New("nobody was present")
	}
	keyDER, err := base64.RawURLEncoding.DecodeString(c.Key)
	if err != nil {
		return err
	}
	pub, err := x509.ParsePKIXPublicKey(keyDER)
	if err != nil {
		return err
	}
	cdHash := sha256.Sum256(clientData)
	signed := append(append([]byte{}, authData...), cdHash[:]...)
	digest := sha256.Sum256(signed)
	switch k := pub.(type) {
	case *ecdsa.PublicKey:
		if ecdsa.VerifyASN1(k, digest[:], sig) {
			return nil
		}
	case *rsa.PublicKey:
		if rsa.VerifyPKCS1v15(k, crypto.SHA256, digest[:], sig) == nil {
			return nil
		}
	case ed25519.PublicKey:
		if ed25519.Verify(k, signed, sig) {
			return nil
		}
	}
	return errors.New("the signature does not match")
}

// The sign counter (authData[33:37]) is not kept: synced passkeys
// leave it at 0.

// ---------- the routes ----------

func (a *App) passkeyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /passkey/challenge", a.pkChallenge)
	mux.HandleFunc("POST /passkey/new", a.pkNew)
	mux.HandleFunc("POST /passkey/signin", a.pkSignIn)
	mux.HandleFunc("POST /signout", func(w W, r R) {
		a.ses.Clear(w)
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
}

func readBody(w W, r R, v any) bool {
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(v) != nil {
		http.Error(w, "That was not understood.", http.StatusBadRequest)
		return false
	}
	return true
}

func (a *App) pkChallenge(w W, r R) {
	if !a.pk.allow(r) {
		http.Error(w, saidTooMany, http.StatusTooManyRequests)
		return
	}
	me, ok := a.me(r)
	user := me.ID
	if !ok {
		user = newID("p", 5) // who a new passkey would make
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"challenge": a.pk.issue(user), "user": user,
		"rp": a.pk.rpID(r), "name": me.Name,
	})
}

func (a *App) pkNew(w W, r R) {
	var in struct {
		Name, User, ID, Key string
		Alg                 int
		ClientDataJSON      string `json:"clientDataJSON"`
	}
	if !readBody(w, r, &in) {
		return
	}
	cd, err1 := base64.RawURLEncoding.DecodeString(in.ClientDataJSON)
	key, err2 := base64.RawURLEncoding.DecodeString(in.Key)
	if err1 != nil || err2 != nil || in.ID == "" {
		http.Error(w, "That was not understood.", http.StatusBadRequest)
		return
	}
	user, err := a.pk.clientData(r, cd, "webauthn.create")
	if err == nil && user != in.User {
		err = errTooLate
	}
	if err != nil {
		log.Printf("passkey not made: %v", err)
		http.Error(w, said(err), http.StatusBadRequest)
		return
	}
	if _, err := x509.ParsePKIXPublicKey(key); err != nil {
		log.Printf("passkey not made: alg %d: %v", in.Alg, err)
		http.Error(w, saidNotKnown, http.StatusBadRequest)
		return
	}
	me, signedIn := a.me(r)
	if !signedIn {
		name := strings.TrimSpace(in.Name)
		if name == "" {
			http.Error(w, errNoName.Error(), http.StatusBadRequest)
			return
		}
		taken := false
		a.s.Read(func(st State, _ []Entry) {
			taken = st.People[user].ID != ""
		})
		if taken || !personRE.MatchString(user) {
			http.Error(w, "Try again.", http.StatusConflict)
			return
		}
		me = Person{ID: user, Name: name}
		if err := a.s.Append(me.ID, OpPerson, me); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	c := credential{ID: in.ID, Key: in.Key, Alg: in.Alg,
		Made: time.Now(), RP: a.pk.rpID(r)}
	if err := a.pk.add(me.ID, c); err != nil {
		log.Printf("passkey for %s not kept: %v", me.ID, err)
		http.Error(w, saidNotKept, http.StatusInternalServerError)
		return
	}
	a.signedIn(w, me.ID)
}

func (a *App) pkSignIn(w W, r R) {
	var in struct {
		ID, User          string
		ClientDataJSON    string `json:"clientDataJSON"`
		AuthenticatorData string `json:"authenticatorData"`
		Signature         string
	}
	if !readBody(w, r, &in) {
		return
	}
	// Every refusal goes in the log with its reason: the person sees
	// only plain words, and the log is where to look afterwards.
	refuse := func(why error, words string) {
		log.Printf("passkey sign-in refused (person %q): %v",
			in.User, why)
		http.Error(w, words, http.StatusUnauthorized)
	}
	cred, known := a.pk.find(in.User, in.ID)
	cd, e1 := base64.RawURLEncoding.DecodeString(in.ClientDataJSON)
	ad, e2 := base64.RawURLEncoding.DecodeString(in.AuthenticatorData)
	sig, e3 := base64.RawURLEncoding.DecodeString(in.Signature)
	if err := errors.Join(e1, e2, e3); err != nil {
		refuse(err, saidNoMatch)
		return
	}
	if _, err := a.pk.clientData(r, cd, "webauthn.get"); err != nil {
		refuse(err, said(err))
		return
	}
	if !known {
		refuse(errors.New("no such passkey kept here"), saidUnknown)
		return
	}
	if err := verifyAssertion(cred, a.pk.rpID(r), ad, cd, sig); err != nil {
		refuse(err, saidNoMatch)
		return
	}
	a.signedIn(w, in.User)
}

// signedIn sets the cookie, and hands passkey.js the form token that
// goes with it: a form drawn before (joining, starting a group) is
// sent right after, now as someone signed in.
func (a *App) signedIn(w W, id string) {
	w.Header().Set(tokenHeader, a.ses.tokenFor(a.ses.Set(w, id)))
	w.WriteHeader(http.StatusNoContent)
}
