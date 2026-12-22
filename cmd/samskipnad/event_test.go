package main

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestReadPin(t *testing.T) {
	const lat, lon = 59.9139, 10.7522
	for _, s := range []string{
		"59.9139, 10.7522",
		"59.9139 10.7522",
		"geo:59.9139,10.7522",
		"geo:59.9139,10.7522;u=35",
		"https://www.google.com/maps/place/X/@59.9139,10.7522,17z",
		"https://maps.google.com/?q=59.9139,10.7522",
		"https://maps.apple.com/?ll=59.9139,10.7522&q=Pin",
		"https://www.openstreetmap.org/?mlat=59.9139&mlon=10.7522",
		"https://www.openstreetmap.org/#map=17/59.9139/10.7522",
	} {
		x, y, ok := readPin(s)
		if !ok || x != lat || y != lon {
			t.Errorf("%s: %v %v %v", s, x, y, ok)
		}
	}
	for _, s := range []string{"the hall", "91, 10", "59.9, 181", "",
		"https://example.org/"} {
		if _, _, ok := readPin(s); ok {
			t.Errorf("%q read as a pin", s)
		}
	}
	if _, _, ok := parseGeo("59.9139, 10.7522"); ok {
		t.Error("the log takes geo: URIs only")
	}
}

func TestMultiDay(t *testing.T) {
	oslo, _ := time.LoadLocation("Europe/Oslo")
	camp := Event{UID: "c", Start: "2027-01-08T17:00:00",
		TimeZone: "Europe/Oslo", Duration: "P1DT22H"}
	o := camp.all()[0]
	if o.Days() != 3 || lengthWords(o) != "3 days" {
		t.Errorf("camp: %d days, %q", o.Days(), lengthWords(o))
	}
	// Saturday's week still has the camp that began on Friday.
	sat := time.Date(2027, 1, 9, 12, 0, 0, 0, oslo)
	if len(camp.Between(sat, sat.Add(day))) != 1 {
		t.Error("a running camp left out")
	}
	if len(camp.Between(o.End, o.End.Add(day))) != 0 {
		t.Error("a finished camp kept")
	}
	late := Event{UID: "l", Start: "2027-01-08T20:00:00",
		TimeZone: "Europe/Oslo", Duration: "PT4H"}
	if d := late.all()[0].Days(); d != 1 {
		t.Errorf("ending at midnight: %d days", d)
	}
	n, err := minutesUntil("2027-01-08T17:00", "2027-01-10T15:00",
		"Europe/Oslo")
	if err != nil || n != 46*60 {
		t.Errorf("until Sunday: %d, %v", n, err)
	}
	// The night summer time starts is an hour short.
	n, _ = minutesUntil("2027-03-27T12:00", "2027-03-28T12:00",
		"Europe/Oslo")
	if n != 23*60 {
		t.Errorf("over summer time: %d", n)
	}
	if _, err := minutesUntil("2027-01-08T17:00", "2027-01-08T16:00",
		"Europe/Oslo"); err == nil {
		t.Error("an end before the start")
	}
}

func TestFormAnswers(t *testing.T) {
	s := NewStore()
	if err := seed(s); err != nil {
		t.Fatal(err)
	}
	emil := func(q, v string) Answer {
		return Answer{"camp", "", "emil", q, v}
	}
	if err := s.Append("ola", OpAnswer, emil("q1", "yes")); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		by string
		a  Answer
	}{
		"not his parent": {"nora", emil("q1", "yes")},
		"not yes or no":  {"ola", emil("q1", "hm")},
		"before the day": {"ola", emil("q3", "Ola")},
		"no question":    {"ola", emil("q9", "x")},
	} {
		if err := s.Append(c.by, OpAnswer, c.a); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	s.Read(func(st State, _ []Entry) {
		if v := st.Answers["camp"]["emil"]["q1"]; v != "yes" {
			t.Errorf("answer = %q", v)
		}
	})
}

// TestEventPage drives the event page as kari (the coach) and ola
// (a parent): a paper, a pin, the form, and the calendar file.
func TestEventPage(t *testing.T) {
	s := NewStore()
	if err := seed(s); err != nil {
		t.Fatal(err)
	}
	ses, _ := newSessions("")
	pk, _ := newPasskeys("", "")
	files, _ := newFiles(t.TempDir())
	app := &App{s: s, ses: ses, pk: pk, files: files}
	mux := http.NewServeMux()
	app.routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	do := func(who, method, path, ctype string, body io.Reader) (
		*http.Response, string) {
		req, _ := http.NewRequest(method, srv.URL+path, body)
		req.Header.Set("HX-Request", "true")
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		if who != "" {
			req.AddCookie(&http.Cookie{Name: cookieName,
				Value: who + "." + ses.sign(who)})
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		return res, string(b)
	}
	form := func(who, path string, v url.Values) string {
		res, body := do(who, "POST", path,
			"application/x-www-form-urlencoded",
			strings.NewReader(v.Encode()))
		if res.StatusCode != 200 {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
		return body
	}
	upload := func(name, title, content string) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		mw.WriteField("title", title)
		fw, _ := mw.CreateFormFile("file", name)
		fw.Write([]byte(content))
		mw.Close()
		res, _ := do("kari", "POST", "/papers/camp",
			mw.FormDataContentType(), &buf)
		if res.StatusCode != 200 {
			t.Fatalf("upload: %d", res.StatusCode)
		}
	}
	links := func() (l []Link) {
		s.Read(func(st State, _ []Entry) {
			l = st.Events["camp"].Links
		})
		return l
	}
	logLength := func() (n int) {
		s.Read(func(_ State, es []Entry) { n = len(es) })
		return n
	}

	// A paper, put on by the coach, read by a parent.
	upload("samtykke.pdf", "Consent form", "%PDF-1.4\nnot much\n")
	l := links()
	if len(l) != 1 || l[0].ContentType != "application/pdf" {
		t.Fatalf("links = %+v", l)
	}
	href := l[0].Href
	res, _ := do("ola", "GET", href, "", nil)
	if res.StatusCode != 200 ||
		res.Header.Get("Content-Type") != "application/pdf" ||
		res.Header.Get("Content-Security-Policy") != "sandbox" ||
		!strings.HasPrefix(res.Header.Get("Content-Disposition"),
			"inline") {
		t.Errorf("paper: %d %v", res.StatusCode, res.Header)
	}
	// The camp is private: nobody else gets the paper.
	if res, _ := do("", "GET", href, "", nil); res.StatusCode != 404 {
		t.Errorf("signed out: %d", res.StatusCode)
	}
	// A page that could run is only ever downloaded.
	upload("x.html", "", "<html><script>alert(1)</script>")
	res, _ = do("ola", "GET", links()[1].Href, "", nil)
	if how := res.Header.Get("Content-Disposition"); !strings.HasPrefix(
		how, "attachment") {
		t.Errorf("html served %q", how)
	}
	// Taken off again.
	form("kari", "/papers/camp", url.Values{"remove": {links()[1].Href}})
	if len(links()) != 1 {
		t.Errorf("not taken off: %d", len(links()))
	}

	// A pin, pasted as a Google Maps link.
	body := form("kari", "/where/camp", url.Values{
		"location": {"Example Leirskole"},
		"pin": {"https://www.google.com/maps/" +
			"@59.9139,10.7522,17z"}})
	if !strings.Contains(body, "geo:59.9139,10.7522") {
		t.Error("no map-app link after the pin")
	}
	// A refused form keeps what was typed; the event keeps its place.
	body = form("kari", "/where/camp", url.Values{
		"location": {"The barn"}, "address": {"Farm road 2"},
		"pin": {"somewhere"}})
	if !strings.Contains(body, "No coordinates in that.") {
		t.Error("a bad pin said nothing")
	}
	for _, typed := range []string{"The barn", "Farm road 2",
		"somewhere"} {
		if !strings.Contains(body, `value="`+typed+`"`) {
			t.Errorf("%q is gone from the form", typed)
		}
	}
	if _, again := do("kari", "GET", "/e/camp", "", nil); strings.
		Contains(again, "The barn") {
		t.Error("a refused place was kept")
	}

	// Ola fills in the form for Emil. "During" waits for the day.
	page := form("ola", "/reply/camp", url.Values{"for": {"emil"},
		"q-q1": {"no"}, "q-q2": {"Nuts"}})
	if strings.Contains(page, "Picked up on Sunday by") {
		t.Error("a during question before the day")
	}
	if !strings.Contains(page, `value="Nuts"`) {
		t.Error("the answer is not in the form")
	}
	if !strings.Contains(page, `name="q-q1" value="no" checked`) {
		t.Error("the yes or no is not on what was answered")
	}
	// Two children, two forms: every field has its own label.
	for _, id := range []string{"aksel-q2", "emil-q2"} {
		if strings.Count(page, `for="skjema-`+id+`"`) != 1 ||
			strings.Count(page, `id="skjema-`+id+`"`) != 1 {
			t.Error("no label of its own:", id)
		}
	}
	n := logLength()
	form("ola", "/reply/camp", url.Values{"for": {"emil"},
		"q-q1": {"no"}, "q-q2": {"Nuts"}})
	if logLength() != n {
		t.Error("the same answers written twice")
	}
	_, coach := do("kari", "GET", "/e/camp", "", nil)
	if !strings.Contains(coach, "<b>Nuts</b>") {
		t.Error("the coach does not see the answers")
	}
	_, parent := do("ola", "GET", "/e/camp", "", nil)
	if strings.Contains(parent, `id="sporsmal"`) {
		t.Error("a parent can change the form")
	}

	// The calendar file has the pin and the paper.
	_, cal := do("ola", "GET", "/ics/camp", "", nil)
	for _, want := range []string{"GEO:59.9139;10.7522", "ATTACH;",
		"DTEND;TZID=Europe/Oslo"} {
		if !strings.Contains(cal, want) {
			t.Errorf("calendar file lacks %s", want)
		}
	}
}
