package main

// Signing in fails out loud (2026-12-20). A passkey made at the old
// address (matrix.tail3b07b9.ts.net:10000) could never sign in at the
// new one: a browser offers a passkey only where it was made. The
// header's "Sign in" then failed with nothing on the page, and the
// server's log had nothing either. These tests hold the three things
// that were missing.

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Every "Sign in" button on a page has a place beside it for what
// went wrong, before its box ends.
var signInButton = regexp.MustCompile(
	`data-passkey="signin"[^>]*>[^<]*</button>(.*?)</div>`)

func TestSignInButtonsHaveAPlaceToSay(t *testing.T) {
	st := newSite(t)
	kari := st.visitor("kari")
	kari.post("/new", url.Values{"csrf": {kari.token()},
		"group": {"Badminton"}, "mode": {JoinInvite}})
	var invite string
	st.app.s.Read(func(s State, _ []Entry) {
		for _, g := range s.Groups {
			if g.Name == "Badminton" {
				invite = g.Invite
			}
		}
	})
	v := st.visitor("")
	buttons := 0
	for _, p := range []string{"/", "/?start=1", "/account-recovery",
		"/gjenoppretting", "/join/" + invite} {
		_, body := v.get(p)
		body = strings.ReplaceAll(body, "\n", " ")
		for _, m := range signInButton.FindAllStringSubmatch(body, -1) {
			buttons++
			if !strings.Contains(m[1], `class="fylgja`) {
				t.Errorf("%s: nowhere to say what went "+
					"wrong:\n%.200s", p, m[0])
			}
		}
	}
	if buttons < 5 {
		t.Errorf("only %d sign-in buttons looked at", buttons)
	}
}

// What a person is told carries no codes or the protocol's words.
var protocolWords = regexp.MustCompile(
	`(?i)challenge|origin|credential|webauthn|\brp\b|rp ?id|` +
		`assertion|client ?data|token|\b[45]\d\d\b|error`)

func plainWords(t *testing.T, what, said string) {
	t.Helper()
	said = strings.TrimSpace(said)
	if said == "" {
		t.Errorf("%s: nothing said", what)
	}
	if w := protocolWords.FindString(said); w != "" {
		t.Errorf("%s: %q says %q", what, said, w)
	}
}

func TestSaidPlainly(t *testing.T) {
	for _, s := range []string{saidUnknown, saidElsewhere, saidTooLate,
		saidNoMatch, saidTooMany, saidNotKept, saidNotKnown} {
		plainWords(t, "message", s)
	}
	js, err := os.ReadFile("passkey.js")
	if err != nil {
		t.Fatal(err)
	}
	// The browser's "not allowed" on signing in says where a passkey
	// works.
	if !bytes.Contains(js, []byte("works only at the address")) {
		t.Error("passkey.js does not say a passkey belongs to an " +
			"address")
	}
}

// logged catches what the server writes in its log while f runs.
func logged(f func()) string {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	f()
	return buf.String()
}

// A passkey made at the old address: the server says so plainly to
// the person, writes why in its log, and says at start how many such
// passkeys it keeps.
func TestPasskeyFromTheOldAddress(t *testing.T) {
	const old = "https://matrix.example:10000"
	b := newTestApp(t)
	defer b.srv.Close()

	// Made here, it is kept with this site's name.
	c, user, _ := b.challenge()
	res := b.post("/passkey/new", b.made(c, user))
	if res.StatusCode != 204 {
		t.Fatalf("new: %d", res.StatusCode)
	}
	if got, _ := b.app.pk.find(user, "cred-1"); got.RP !=
		"samskipnad.example" {
		t.Errorf("kept for %q", got.RP)
	}

	// signIn signs as user at origin, with a fresh browser, and gives
	// the answer, its words and the log.
	signIn := func(user, origin string) (*http.Response, string,
		string) {
		b.cookie = nil
		var said bytes.Buffer
		var res *http.Response
		out := logged(func() {
			res = b.post("/passkey/signin",
				b.assertion(user, origin))
			said.ReadFrom(res.Body)
		})
		return res, strings.TrimSpace(said.String()), out
	}

	// Signed at the old address, by a browser that still has it.
	res, said, out := signIn(user, old)
	if res.StatusCode != 401 || b.cookie != nil {
		t.Fatalf("old address: %d, cookie %v", res.StatusCode,
			b.cookie != nil)
	}
	if said != saidElsewhere {
		t.Errorf("old address said %q", said)
	}
	plainWords(t, "old address", said)
	if !strings.Contains(out, "sign-in refused") ||
		!strings.Contains(out, "matrix.example") {
		t.Errorf("the log says %q", out)
	}

	// A passkey this site never kept: its words say what to do.
	res, said, out = signIn("p0000000000", testOrigin)
	if res.StatusCode != 401 || said != saidUnknown {
		t.Errorf("unknown: %d %q", res.StatusCode, said)
	}
	if !strings.Contains(out, "no such passkey") {
		t.Errorf("the log says %q", out)
	}

	// The right one still works.
	if res, _, _ := signIn(user, testOrigin); res.StatusCode != 204 {
		t.Errorf("here: %d", res.StatusCode)
	}

	// At start: the passkeys kept here that belong to another name.
	f := filepath.Join(t.TempDir(), "log.passkeys.json")
	j, _ := json.Marshal(map[string][]credential{
		"pbf8a6d5602": {{ID: "a", Key: "k", Alg: -7,
			Made: time.Now(), RP: "matrix.example"}},
		"p0000000001": {{ID: "b", Key: "k", Alg: -7,
			Made: time.Now(), RP: "samskipnad.example"}},
	})
	os.WriteFile(f, j, 0o600)
	pk, err := newPasskeys(f, testOrigin)
	if err != nil {
		t.Fatal(err)
	}
	out = logged(pk.sayElsewhere)
	if !strings.Contains(out, "1 passkeys here were made for "+
		"matrix.example, not samskipnad.example") {
		t.Errorf("at start the log says %q", out)
	}
	if out := logged(b.app.pk.sayElsewhere); out != "" {
		t.Errorf("all from here, yet the log says %q", out)
	}
}
