package main

// The passkey round trip, with a software key in the browser's place:
// make one, sign in with it, and see the refusals.

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testOrigin = "https://samskipnad.example"

type fakeBrowser struct {
	t      *testing.T
	app    *App
	srv    *httptest.Server
	key    *ecdsa.PrivateKey
	cookie *http.Cookie
}

func newTestApp(t *testing.T) *fakeBrowser {
	ses, _ := newSessions("")
	ses.Secure = true // as main sets it for an https:// -origin
	pk, _ := newPasskeys("", testOrigin)
	app := &App{s: NewStore(), ses: ses, pk: pk}
	mux := http.NewServeMux()
	app.routes(mux)
	app.passkeyRoutes(mux)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	return &fakeBrowser{t: t, app: app, srv: httptest.NewServer(mux),
		key: key}
}

// made is what navigator.credentials.create hands back, for Per.
func (b *fakeBrowser) made(challenge, user string) map[string]any {
	spki, _ := x509.MarshalPKIXPublicKey(&b.key.PublicKey)
	return map[string]any{"name": "Per", "user": user, "id": "cred-1",
		"key": enc(spki), "alg": -7, "clientDataJSON": enc(
			clientData("webauthn.create", challenge, testOrigin))}
}

var enc = base64.RawURLEncoding.EncodeToString

func (b *fakeBrowser) post(path string, body any) *http.Response {
	j, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", b.srv.URL+path, bytes.NewReader(j))
	if b.cookie != nil {
		req.AddCookie(b.cookie)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	for _, c := range res.Cookies() {
		if c.Name == cookieName {
			b.cookie = c
		}
	}
	return res
}

func (b *fakeBrowser) challenge() (c, user, rp string) {
	var out map[string]string
	json.NewDecoder(b.post("/passkey/challenge", nil).Body).Decode(&out)
	return out["challenge"], out["user"], out["rp"]
}

func clientData(kind, challenge, origin string) []byte {
	j, _ := json.Marshal(map[string]string{
		"type": kind, "challenge": challenge, "origin": origin})
	return j
}

// assertion is what navigator.credentials.get hands back.
func (b *fakeBrowser) assertion(user, origin string) map[string]string {
	c, _, rp := b.challenge()
	cd := clientData("webauthn.get", c, origin)
	rpHash := sha256.Sum256([]byte(rp))
	ad := append(rpHash[:], 0x05, 0, 0, 0, 0) // user present, verified
	cdHash := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, ad...), cdHash[:]...))
	sig, _ := ecdsa.SignASN1(rand.Reader, b.key, digest[:])
	return map[string]string{"id": "cred-1", "user": user,
		"clientDataJSON": enc(cd), "authenticatorData": enc(ad),
		"signature": enc(sig)}
}

// The address the sign-in limit counts: a client cannot name its own
// with X-Forwarded-For; only a proxy on this machine can, and only
// in the entry it adds last.
func TestClientAddr(t *testing.T) {
	for _, c := range []struct{ remote, fwd, want string }{
		{"203.0.113.7:5000", "", "203.0.113.7"},
		{"203.0.113.7:5000", "1.2.3.4", "203.0.113.7"},
		{"[2001:db8::1]:5000", "1.2.3.4", "2001:db8::1"},
		{"127.0.0.1:5000", "", "127.0.0.1"},
		{"127.0.0.1:5000", "198.51.100.9", "198.51.100.9"},
		{"127.0.0.1:5000", "1.2.3.4, 198.51.100.9", "198.51.100.9"},
		{"[::1]:5000", "1.2.3.4,198.51.100.9", "198.51.100.9"},
		{"127.0.0.1:5000", " , ", "127.0.0.1"},
	} {
		r := httptest.NewRequest("POST", "/account-recovery", nil)
		r.RemoteAddr = c.remote
		if c.fwd != "" {
			r.Header.Set("X-Forwarded-For", c.fwd)
		}
		if got := clientAddr(r); got != c.want {
			t.Errorf("%s + %q: %s, want %s", c.remote, c.fwd,
				got, c.want)
		}
	}
	// Two forwarded headers: the proxy's is the last line.
	r := httptest.NewRequest("POST", "/account-recovery", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Add("X-Forwarded-For", "1.2.3.4")
	r.Header.Add("X-Forwarded-For", "198.51.100.9")
	if got := clientAddr(r); got != "198.51.100.9" {
		t.Errorf("two headers: %s", got)
	}

	// A client from outside that names a new address each time is
	// still stopped after thirty.
	pk, _ := newPasskeys("", "")
	stopped := false
	for i := range 40 {
		r := httptest.NewRequest("POST", "/account-recovery", nil)
		r.RemoteAddr = "203.0.113.7:5000"
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("10.0.0.%d", i))
		stopped = stopped || !pk.allow(r)
	}
	if !stopped {
		t.Error("a made-up X-Forwarded-For got past the limit")
	}
}

func TestPasskeyRoundTrip(t *testing.T) {
	b := newTestApp(t)
	defer b.srv.Close()

	// Nothing is set before a passkey is made.
	c, user, rp := b.challenge()
	if b.cookie != nil {
		t.Fatal("a cookie before any passkey")
	}
	if rp != "samskipnad.example" {
		t.Fatalf("rp = %q", rp)
	}
	spki, _ := x509.MarshalPKIXPublicKey(&b.key.PublicKey)
	made := map[string]any{"name": "Per", "user": user, "id": "cred-1",
		"key": enc(spki), "alg": -7, "clientDataJSON": enc(
			clientData("webauthn.create", c, testOrigin))}
	if res := b.post("/passkey/new", made); res.StatusCode != 204 {
		t.Fatalf("new: %d", res.StatusCode)
	}
	if b.cookie == nil || !b.cookie.Secure {
		t.Fatal("no secure cookie after the passkey was made")
	}

	// The same challenge again is refused.
	if res := b.post("/passkey/new", made); res.StatusCode == 204 {
		t.Fatal("a challenge was used twice")
	}

	// Another browser signs in with it.
	b.cookie = nil
	sign := b.assertion(user, testOrigin)
	if res := b.post("/passkey/signin", sign); res.StatusCode != 204 {
		t.Fatalf("signin: %d", res.StatusCode)
	}
	if b.cookie == nil || !strings.HasPrefix(b.cookie.Value, user+".") {
		t.Fatal("signin gave no cookie for the person")
	}

	// Replayed, or signed for another site, or for someone else.
	b.cookie = nil
	if res := b.post("/passkey/signin", sign); res.StatusCode != 401 {
		t.Fatalf("replay: %d", res.StatusCode)
	}
	bad := b.assertion(user, "https://evil.example")
	if res := b.post("/passkey/signin", bad); res.StatusCode != 401 {
		t.Fatalf("other origin: %d", res.StatusCode)
	}
	other := b.assertion("p0000000000", testOrigin)
	if res := b.post("/passkey/signin", other); res.StatusCode != 401 {
		t.Fatalf("someone else: %d", res.StatusCode)
	}
	if b.cookie != nil {
		t.Fatal("a refusal set a cookie")
	}
}
