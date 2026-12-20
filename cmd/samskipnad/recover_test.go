package main

// Recovery codes (recover.go): shown once, kept hashed, each good
// for one sign-in, and using one signs every other browser out.

import (
	"fmt"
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

	res, body := phone.post("/you/recovery-codes",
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
	res, _ = laptop.post("/account-recovery",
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

	// A refusal goes back to the page it was sent from.
	refused := func(code string) bool {
		ok := true
		for _, p := range recoveries {
			v := st.visitor("")
			res, _ := v.post(p.path,
				url.Values{"csrf": {v.token()}, "code": {code}})
			loc := res.Header.Get("Location")
			ok = ok && strings.HasPrefix(loc, p.path+"?err=")
		}
		return ok
	}
	if !refused(codes[0][1]) {
		t.Error("a used code worked twice")
	}
	if !refused("aaaa-bbbb-cccc") {
		t.Error("a made-up code worked")
	}
	// New codes, and the rest of the old ones die.
	laptop.post("/you/recovery-codes",
		url.Values{"csrf": {laptop.token()}})
	if !refused(codes[1][1]) {
		t.Error("an old code still works after new ones were made")
	}
}

// The page under both its names: the same form, each with its own
// title, each posting to itself. The old working name is gone.
func TestRecoveryNames(t *testing.T) {
	st := newSite(t)
	v := st.visitor("")
	const h1 = `<h1 class="page-title" lang="%s">%s</h1>`
	for _, p := range recoveries {
		res, body := v.get(p.path)
		title := fmt.Sprintf(h1, p.lang, p.title)
		if res.StatusCode != 200 || !strings.Contains(body, title) ||
			!strings.Contains(body, `action="`+p.path+`"`) ||
			!strings.Contains(body, `name="code"`) {
			t.Errorf("%s: %d, title or form missing", p.path,
				res.StatusCode)
		}
	}
	if recoveries[0].title != "Account recovery" ||
		recoveries[1].title != "Gjenoppretting" {
		t.Error("the titles are not the chosen words")
	}
	if res, _ := v.get("/recover"); res.StatusCode != 404 {
		t.Errorf("/recover: %d", res.StatusCode)
	}
	// Both names are linked from the sign-in box and from /you.
	for who, page := range map[string]string{"": "/", "ola": "/you"} {
		_, body := st.visitor(who).get(page)
		for _, p := range recoveries {
			if !strings.Contains(body, `href="`+p.path+`"`) {
				t.Errorf("%s has no link to %s", page, p.path)
			}
		}
	}
	// A code works under the Norwegian name as under the English.
	codes, _ := st.app.sec.NewCodes("nora")
	res, _ := v.post("/gjenoppretting",
		url.Values{"csrf": {v.token()}, "code": {codes[0]}})
	if res.Header.Get("Location") != "/you?back=1" {
		t.Errorf("a code at /gjenoppretting: %d %s", res.StatusCode,
			res.Header.Get("Location"))
	}
}

// Guessing is slow: thirty tries a minute from one address, counted
// across both names of the page.
func TestRecoveryRateLimit(t *testing.T) {
	st := newSite(t)
	v := st.visitor("")
	tok := v.token()
	for i := range 40 {
		p := recoveries[i%len(recoveries)].path
		res, _ := v.post(p, url.Values{"csrf": {tok},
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

// The server's own codes (-recovery-codes-for): for someone with no
// passkey that works here, made while the server is stopped, used on
// the page as any other code.
func TestCodesFor(t *testing.T) {
	st := newSite(t)
	logPath := t.TempDir() + "/grupper.jsonl"
	free := "127.0.0.1:1" // nothing answers there

	var out strings.Builder
	if err := codesFor(st.app.s, "", free, "ola", &out); err == nil {
		t.Error("made codes with no log to keep them beside")
	}
	if err := codesFor(st.app.s, logPath, free, "nobody",
		&out); err == nil {
		t.Error("made codes for nobody")
	}
	// A server that runs would write over them.
	busy := strings.TrimPrefix(st.srv.URL, "http://")
	if err := codesFor(st.app.s, logPath, busy, "ola",
		&out); err == nil || !strings.Contains(err.Error(), "stop") {
		t.Errorf("made codes with the server running: %v", err)
	}
	if _, err := os.Stat(logPath + ".secrets.json"); err == nil {
		t.Fatal("a refusal wrote the codes file")
	}

	if err := codesFor(st.app.s, logPath, free, "ola",
		&out); err != nil {
		t.Fatal(err)
	}
	codes := regexp.MustCompile(codeRE).FindAllString(out.String(), -1)
	if len(codes) != codesAtOnce ||
		!strings.Contains(out.String(), "(ola)") {
		t.Fatalf("printed:\n%s", out.String())
	}

	// The server starts again, reads them, and one lets Ola in.
	sec, err := newSecrets(logPath + ".secrets.json")
	if err != nil {
		t.Fatal(err)
	}
	st.app.sec, st.app.ses.sec = sec, sec
	laptop := st.visitor("")
	res, _ := laptop.post("/account-recovery",
		url.Values{"csrf": {laptop.token()}, "code": {codes[3]}})
	if res.StatusCode != http.StatusSeeOther ||
		res.Header.Get("Location") != "/you?back=1" {
		t.Fatalf("recover: %d %s", res.StatusCode,
			res.Header.Get("Location"))
	}
	if sec.CodesLeft("ola") != codesAtOnce-1 {
		t.Errorf("%d codes left", sec.CodesLeft("ola"))
	}
}
