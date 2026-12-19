package main

// Recovery codes (recover.go): shown once, kept hashed, each good
// for one sign-in, and using one signs every other browser out.

import (
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
)

const codeRE = `[a-z2-9]{4}-[a-z2-9]{4}-[a-z2-9]{4}`

var codeOnPage = regexp.MustCompile(
	`<code class="koordinatar">(` + codeRE + `)</code>`)

func TestRecoveryCodes(t *testing.T) {
	st := newSite(t)
	dir := t.TempDir()
	st.app.sec.file = dir + "/secrets.json"
	phone := st.visitor("ola") // the phone that will be lost

	res, body := phone.post("/you/codes",
		url.Values{"csrf": {phone.token()}})
	codes := codeOnPage.FindAllStringSubmatch(body, -1)
	if res.StatusCode != 200 || len(codes) != codesAtOnce {
		t.Fatalf("codes: %d, %d of them", res.StatusCode, len(codes))
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Error("the codes may be cached")
	}
	// Kept as hashes only.
	kept, _ := os.ReadFile(st.app.sec.file)
	for _, c := range codes {
		if strings.Contains(string(kept), c[1]) ||
			!strings.Contains(string(kept), codeHash(c[1])) {
			t.Fatalf("code %s is not kept as its hash", c[1])
		}
	}
	// Shown once: the page says how many, never which.
	if _, you := phone.get("/you"); codeOnPage.MatchString(you) ||
		!strings.Contains(you, "<b class=\"tal\">8</b> unused") {
		t.Error("/you shows the codes, or not how many")
	}

	// The phone is lost. On a new laptop, a code, typed loosely.
	laptop := st.visitor("")
	typed := strings.ToUpper(strings.ReplaceAll(codes[0][1], "-", " "))
	res, _ = laptop.post("/recover",
		url.Values{"csrf": {laptop.token()}, "code": {typed}})
	if res.StatusCode != http.StatusSeeOther ||
		res.Header.Get("Location") != "/you?back=1" {
		t.Fatalf("recover: %d %s", res.StatusCode,
			res.Header.Get("Location"))
	}
	if _, you := laptop.get("/you?back=1"); !strings.Contains(you,
		"You're back in") || !strings.Contains(you,
		"<b class=\"tal\">7</b> unused") {
		t.Fatal("the laptop is not signed in as ola")
	}
	// The lost phone is signed out.
	res, _ = phone.get("/you")
	if res.StatusCode != http.StatusSeeOther {
		t.Errorf("the lost phone is still signed in: %d",
			res.StatusCode)
	}

	refused := func(code string) bool {
		v := st.visitor("")
		res, _ := v.post("/recover",
			url.Values{"csrf": {v.token()}, "code": {code}})
		loc := res.Header.Get("Location")
		return strings.HasPrefix(loc, "/recover?err=")
	}
	if !refused(codes[0][1]) {
		t.Error("a used code worked twice")
	}
	if !refused("aaaa-bbbb-cccc") {
		t.Error("a made-up code worked")
	}
	// New codes, and the rest of the old ones die.
	laptop.post("/you/codes", url.Values{"csrf": {laptop.token()}})
	if !refused(codes[1][1]) {
		t.Error("an old code still works after new ones were made")
	}
}

// Guessing is slow: thirty tries a minute from one address.
func TestRecoveryRateLimit(t *testing.T) {
	st := newSite(t)
	v := st.visitor("")
	tok := v.token()
	for i := range 40 {
		res, _ := v.post("/recover", url.Values{"csrf": {tok},
			"code": {"aaaa-bbbb-cccc"}})
		if res.StatusCode == http.StatusTooManyRequests {
			return
		}
		if i == 39 {
			t.Error("forty guesses in a row, none refused")
		}
	}
}

// A cookie made before anyone was signed out everywhere still works:
// the ones already out there are not lost with this change.
func TestOldCookiesStillWork(t *testing.T) {
	ses, _ := newSessions("")
	before := "ola." + ses.sign("ola") // no Secrets yet, as before
	sec, _ := newSecrets("")
	ses.sec = sec
	if ses.check(before) != "ola" {
		t.Fatal("an old cookie is refused")
	}
	sec.d.SignOuts["ola"]++
	if ses.check(before) != "" {
		t.Fatal("an old cookie works after signing out everywhere")
	}
}

func TestCodeShape(t *testing.T) {
	shape := regexp.MustCompile(`^` + codeRE + `$`)
	seen := map[string]bool{}
	for range 200 {
		c := newCode()
		if !shape.MatchString(c) || strings.ContainsAny(c, "01ilo") {
			t.Fatalf("code %q", c)
		}
		if seen[c] {
			t.Fatalf("code %q twice", c)
		}
		seen[c] = true
	}
}
