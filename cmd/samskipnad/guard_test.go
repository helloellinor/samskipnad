package main

// The guard against forged requests (guard.go), tried the way a
// browser meets it: through the whole server, guard in front.

import (
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// site is the whole server, as main puts it together, over the seed.
type site struct {
	t   *testing.T
	app *App
	srv *httptest.Server
}

func newSite(t *testing.T) *site {
	s := NewStore()
	if err := seed(s); err != nil {
		t.Fatal(err)
	}
	ses, _ := newSessions("")
	sec, _ := newSecrets("")
	ses.sec = sec
	pk, _ := newPasskeys("", "")
	files, _ := newFiles(t.TempDir())
	subs, _ := newSubmissions("")
	app := &App{s: s, ses: ses, pk: pk, sec: sec, files: files,
		sms: newSMS(s), subs: subs}
	mux := routes(s, false, ses)
	app.allRoutes(mux)
	srv := httptest.NewServer(&Guard{ses: ses, next: mux})
	t.Cleanup(srv.Close)
	return &site{t, app, srv}
}

// visitor is one browser, with its own cookies.
type visitor struct {
	site *site
	c    *http.Client
}

func (st *site) visitor(who string) *visitor {
	jar, _ := cookiejar.New(nil)
	v := &visitor{st, &http.Client{Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}}
	if who != "" {
		u, _ := url.Parse(st.srv.URL)
		jar.SetCookies(u, []*http.Cookie{{Name: cookieName,
			Value: who + "." + st.app.ses.sign(who)}})
	}
	return v
}

func (v *visitor) do(req *http.Request) (*http.Response, string) {
	res, err := v.c.Do(req)
	if err != nil {
		v.site.t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	return res, string(b)
}

func (v *visitor) get(path string) (*http.Response, string) {
	req, _ := http.NewRequest("GET", v.site.srv.URL+path, nil)
	return v.do(req)
}

// post sends a form, with the headers given ("Sec-Fetch-Site",
// "Origin", ...) set on it.
func (v *visitor) post(path string, form url.Values,
	headers ...string) (*http.Response, string) {
	req, _ := http.NewRequest("POST", v.site.srv.URL+path,
		strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	return v.do(req)
}

// paper puts a picture on the camp, as the form on its page does.
func (v *visitor) paper(tok string) int {
	var b strings.Builder
	mw := multipart.NewWriter(&b)
	mw.WriteField("csrf", tok)
	mw.WriteField("title", "Map")
	fw, _ := mw.CreateFormFile("file", "map.png")
	fw.Write([]byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 64)))
	mw.Close()
	req, _ := http.NewRequest("POST", v.site.srv.URL+"/papers/camp",
		strings.NewReader(b.String()))
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("HX-Request", "true")
	res, _ := v.do(req)
	return res.StatusCode
}

var metaToken = regexp.MustCompile(`<meta name="csrf" content="(\w+)">`)

// token is the one a page drawn for this visitor carries.
func (v *visitor) token() string {
	_, body := v.get("/")
	m := metaToken.FindStringSubmatch(body)
	if m == nil {
		v.site.t.Fatal("no token on the page")
	}
	return m[1]
}

// answer is kari's yes to the match, with tok as the token.
func answer(tok string) url.Values {
	return url.Values{"csrf": {tok}, "status": {"accepted"},
		"event": {"match"}, "for": {"kari"}}
}

// Every route that changes something refuses a request without the
// token, or with someone else's.
func TestGuardWantsToken(t *testing.T) {
	st := newSite(t)
	kari, ola := st.visitor("kari"), st.visitor("ola")
	kariTok, olaTok := kari.token(), ola.token()
	if kariTok == olaTok || kariTok == st.visitor("").token() {
		t.Fatal("two people share a token")
	}
	routes := []string{"/answer", "/create", "/new", "/signout",
		"/where/camp", "/papers/camp", "/ask/camp", "/reply/camp",
		"/join/x", "/you/ical", "/you/recovery-codes", "/g/g12/ical",
		"/g/g12/run",
		"/account-recovery", "/gjenoppretting", "/passkey/challenge",
		"/passkey/new", "/passkey/signin", "/chat?e=match",
		"/prat?e=match"}
	for _, path := range routes {
		for name, tok := range map[string]string{
			"no": "", "ola's": olaTok, "a made-up": "abc"} {
			res, _ := kari.post(path, answer(tok))
			if res.StatusCode != http.StatusForbidden {
				t.Errorf("%s with %s token: %d", path, name,
					res.StatusCode)
			}
		}
	}
	// The same with the right token goes through.
	res, body := kari.post("/answer", answer(kariTok))
	if res.StatusCode >= 400 {
		t.Fatalf("answer with the token: %d %s", res.StatusCode, body)
	}
	// As a header, the way passkey.js sends it.
	res, _ = kari.post("/passkey/challenge", nil, tokenHeader, kariTok)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("challenge with the header: %d", res.StatusCode)
	}
}

// The working names from before the user chose are gone: a post to
// them, token and all, finds nothing.
func TestOldRouteNamesGone(t *testing.T) {
	st := newSite(t)
	kari := st.visitor("kari")
	for _, p := range []string{"/you/feed", "/g/g12/feed", "/you/codes",
		"/recover"} {
		res, _ := kari.post(p, url.Values{"csrf": {kari.token()}})
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.StatusCode)
		}
	}
}

// Another site cannot send a form, even one carrying a good token.
func TestGuardRefusesOtherSites(t *testing.T) {
	st := newSite(t)
	kari := st.visitor("kari")
	form := answer(kari.token())
	host := strings.TrimPrefix(st.srv.URL, "http://")
	for _, h := range [][]string{
		{"Sec-Fetch-Site", "cross-site"},
		{"Sec-Fetch-Site", "same-site"},
		{"Origin", "https://evil.example"},
		{"Origin", "null"},
	} {
		res, _ := kari.post("/answer", form, h...)
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("%v: %d", h, res.StatusCode)
		}
	}
	for _, h := range [][]string{
		{"Sec-Fetch-Site", "same-origin"},
		{"Origin", "http://" + host},
	} {
		res, _ := kari.post("/answer", form, h...)
		if res.StatusCode >= 400 {
			t.Errorf("%v refused: %d", h, res.StatusCode)
		}
	}
	// With -origin set, only that origin counts.
	g := &Guard{ses: st.app.ses, origin: "https://club.example"}
	req := httptest.NewRequest("POST", "/answer", nil)
	req.Header.Set("Origin", "https://club.example")
	if !g.sameSite(req) {
		t.Error("the site's own origin refused")
	}
	req.Header.Set("Origin", "http://club.example")
	if g.sameSite(req) {
		t.Error("the same host over http let through")
	}
}

// A paper is sent as multipart; its token is read from the parts.
func TestGuardMultipart(t *testing.T) {
	st := newSite(t)
	kari := st.visitor("kari")
	if c := kari.paper("wrong"); c != http.StatusForbidden {
		t.Errorf("wrong token: %d", c)
	}
	if c := kari.paper(kari.token()); c != http.StatusOK {
		t.Errorf("right token: %d", c)
	}
	var links []Link
	st.app.s.Read(func(s State, _ []Entry) {
		links = s.Events["camp"].Links
	})
	if len(links) != 1 || links[0].Title != "Map" {
		t.Errorf("the paper is not on the event: %+v", links)
	}
}

var (
	postForm  = regexp.MustCompile(`(?s)<form[^>]*method="post".*?</form>`)
	tokenSent = regexp.MustCompile(`name="csrf" value="(\w+)"`)
)

// Every form that posts, on every page, carries the page's token.
func TestEveryFormHasToken(t *testing.T) {
	st := newSite(t)
	// A paper and a question on the camp, so the crosses that take
	// them off are drawn for the organizer.
	kari := st.visitor("kari")
	kari.post("/ask/camp", url.Values{"csrf": {kari.token()},
		"text": {"Allergies?"}, "kind": {"text"}, "when": {"before"}})
	kari.paper(kari.token())
	// A group with an invite link, for the join page.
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
	pages := map[string][]string{
		"": {"/", "/?start=1", "/account-recovery",
			"/gjenoppretting", "/join/" + invite},
		"kari": {"/", "/groups", "/g/g12", "/create", "/you",
			"/e/camp", "/dokk/match", "/g/g12/run"},
		"ola": {"/", "/you", "/e/camp", "/dokk/camp", "/g/g12",
			"/?vald=camp"},
		"ingrid": {"/g/studio"},
	}
	forms := 0
	for who, paths := range pages {
		v := st.visitor(who)
		want := v.token()
		for _, p := range paths {
			res, body := v.get(p)
			if res.StatusCode != 200 {
				t.Errorf("%s as %q: %d", p, who, res.StatusCode)
			}
			for _, f := range postForm.FindAllString(body, -1) {
				forms++
				m := tokenSent.FindStringSubmatch(f)
				if m == nil || m[1] != want {
					t.Errorf("%s as %q, no token:\n%.120s",
						p, who, f)
				}
			}
		}
	}
	// The codes page, drawn as the answer to a post.
	tok := kari.token()
	_, body := kari.post("/you/recovery-codes",
		url.Values{"csrf": {tok}})
	if !strings.Contains(body, tok) {
		t.Error("the codes page has no token")
	}
	if forms < 20 {
		t.Errorf("only %d forms looked at", forms)
	}
}

// Signing in with a passkey hands the page the new token, so a form
// drawn before (joining, starting a group) goes through after.
func TestTokenAfterSignIn(t *testing.T) {
	b := newTestApp(t)
	defer b.srv.Close()
	c, user, _ := b.challenge()
	res := b.post("/passkey/new", b.made(c, user))
	if res.StatusCode != 204 {
		t.Fatalf("new: %d", res.StatusCode)
	}
	got := res.Header.Get(tokenHeader)
	if got == "" || got != b.app.ses.tokenFor(b.cookie.Value) {
		t.Fatal("no token for the new cookie")
	}
}

// The homeserver's pushes carry no form token; its hs_token decides,
// in the handler, as before the guard stood in front.
func TestGuardLetsHomeserverThrough(t *testing.T) {
	ses, _ := newSessions("")
	mux := http.NewServeMux()
	m := newMirror("", "test", NewStore())
	m.hsToken = "secret"
	m.appRoutes(mux)
	g := &Guard{ses: ses, next: mux}
	for auth, want := range map[string]int{
		"Bearer secret": 200, "Bearer wrong": 403, "": 403} {
		r := httptest.NewRequest("PUT",
			"/_matrix/app/v1/transactions/1",
			strings.NewReader(`{"events":[]}`))
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		if w.Code != want || !strings.Contains(w.Body.String(),
			map[int]string{200: "{}", 403: "M_FORBIDDEN"}[want]) {
			t.Errorf("%q: %d %s", auth, w.Code, w.Body)
		}
	}
	// Anything else is still guarded.
	r := httptest.NewRequest("PUT", "/_matrix/client/v3/x", nil)
	w := httptest.NewRecorder()
	g.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("another PUT: %d", w.Code)
	}
}

func TestGuardHeaders(t *testing.T) {
	st := newSite(t)
	res, _ := st.visitor("").get("/")
	for k, v := range map[string]string{
		"X-Frame-Options":        "SAMEORIGIN",
		"Referrer-Policy":        "same-origin",
		"X-Content-Type-Options": "nosniff",
	} {
		if res.Header.Get(k) != v {
			t.Errorf("%s: %q", k, res.Header.Get(k))
		}
	}
}
