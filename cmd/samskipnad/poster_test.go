package main

// Posters (poster.go): optional, always with words, kept beside the
// log, checked for type and size.

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

// pngOf is a real PNG, w by h, in one colour.
func pngOf(w, h int) []byte {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range m.Pix {
		m.Pix[i] = 200
	}
	m.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	png.Encode(&b, m)
	return b.Bytes()
}

// pngHeader is the start of a PNG that says it is w by h, and no
// more: what a small file with a huge picture in it looks like.
func pngHeader(w, h int) []byte {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], uint32(w))
	binary.BigEndian.PutUint32(ihdr[4:], uint32(h))
	ihdr[8], ihdr[9] = 8, 2 // 8 bits, RGB
	chunk := append([]byte("IHDR"), ihdr...)
	binary.Write(&b, binary.BigEndian, uint32(len(ihdr)))
	b.Write(chunk)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

// sendPoster posts the poster form on an event, as htmx does. A nil
// file sends the form without a picture.
func (v *visitor) sendPoster(key string, fields map[string]string,
	file []byte) (int, string) {
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	mw.WriteField("csrf", v.token())
	for k, val := range fields {
		mw.WriteField(k, val)
	}
	if file != nil {
		fw, _ := mw.CreateFormFile("file", "poster.png")
		fw.Write(file)
	}
	mw.Close()
	req, _ := http.NewRequest("POST", v.site.srv.URL+"/poster/"+key,
		&b)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("HX-Request", "true")
	res, body := v.do(req)
	return res.StatusCode, body
}

// A poster too large is said in plain words, whichever way the form
// was sent: by htmx, with the token as a header, the page says it
// under the form; without script, the guard says it.
func TestPosterTooBig(t *testing.T) {
	st := newSite(t)
	kari := st.visitor("kari")
	tok := kari.token()
	send := func(size int, header bool) (int, string) {
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		if !header {
			mw.WriteField("csrf", tok)
		}
		mw.WriteField("alt", "Big.")
		fw, _ := mw.CreateFormFile("file", "big.png")
		fw.Write(pngOf(4, 4))
		fw.Write(make([]byte, size))
		mw.Close()
		req, _ := http.NewRequest("POST",
			st.srv.URL+"/poster/match", &b)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		if header {
			req.Header.Set("HX-Request", "true")
			req.Header.Set("X-CSRF-Token", tok)
		}
		res, body := kari.do(req)
		return res.StatusCode, body
	}
	for _, c := range []struct {
		size   int
		header bool
		code   int
	}{
		{12 << 20, true, 200},   // past the body's cap
		{10<<20 + 9, true, 200}, // under it, but the file is over
		{12 << 20, false, 413},  // no script
	} {
		code, body := send(c.size, c.header)
		said := strings.Contains(body, "bigger than 10 MB")
		if code != c.code || !said ||
			strings.Contains(body, "too old") {
			t.Errorf("%d bytes, header %v: %d\n%.300s", c.size,
				c.header, code, body)
		}
		if l := st.links("match"); len(l) != 0 {
			t.Fatalf("kept: %+v", l)
		}
	}
	// A wrong token in the header: the guard still says no.
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	fw, _ := mw.CreateFormFile("file", "x.png")
	fw.Write(pngOf(4, 4))
	mw.Close()
	req, _ := http.NewRequest("POST", st.srv.URL+"/poster/match", &b)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-CSRF-Token", "wrong")
	if res, _ := kari.do(req); res.StatusCode != 403 {
		t.Errorf("a wrong token: %d", res.StatusCode)
	}
}

func (st *site) links(uid string) (l []Link) {
	st.app.s.Read(func(s State, _ []Entry) { l = s.Events[uid].Links })
	return l
}

func TestPoster(t *testing.T) {
	st := newSite(t)
	kari := st.visitor("kari")
	alt := "Away match, Saturday at 11. Example Arena, pitch 2."

	// Refused, each with a reason, and nothing kept.
	for name, c := range map[string]struct {
		alt  string
		file []byte
		want string
	}{
		"no words":   {"", pngOf(30, 40), "Say in words"},
		"no picture": {alt, nil, "Choose a picture"},
		"a PDF":      {alt, []byte("%PDF-1.4\n"), "JPEG, PNG or GIF"},
		"too many pixels": {alt, pngHeader(20000, 300),
			"too many pixels"},
		"too long": {strings.Repeat("x", 1001), pngOf(3, 4),
			"under 1000"},
	} {
		code, body := kari.sendPoster("match",
			map[string]string{"alt": c.alt}, c.file)
		if code != 200 || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d, no %q", name, code, c.want)
		}
		if len(st.links("match")) != 0 {
			t.Fatalf("%s: kept %+v", name, st.links("match"))
		}
	}
	// A parent may not.
	if code, _ := st.visitor("ola").sendPoster("match",
		map[string]string{"alt": alt}, pngOf(30, 40)); code != 404 {
		t.Errorf("a parent put a poster on: %d", code)
	}

	code, body := kari.sendPoster("match",
		map[string]string{"alt": alt}, pngOf(30, 40))
	l := st.links("match")
	if code != 200 || len(l) != 1 {
		t.Fatalf("the poster: %d %+v\n%s", code, l, body)
	}
	p := l[0]
	if p.Rel != "icon" || p.Display != "graphic" || p.Title != alt ||
		p.Width != 30 || p.Height != 40 ||
		p.ContentType != "image/png" || !fileHref.MatchString(p.Href) {
		t.Errorf("the link: %+v", p)
	}
	img := `<img src="` + p.Href + `" alt="` + alt +
		`" width="30" height="40">`
	if !strings.Contains(body, img) {
		t.Errorf("no %s on the page", img)
	}
	// Not a paper.
	if strings.Contains(body, `target="_blank">`+alt) {
		t.Error("the poster is listed with the papers")
	}

	// New words, the same picture.
	kari.sendPoster("match", map[string]string{"alt": "Match!"}, nil)
	if l := st.links("match"); len(l) != 1 || l[0].Title != "Match!" ||
		l[0].Href != p.Href {
		t.Errorf("new words: %+v", l)
	}
	// A new picture takes the old one's place.
	kari.sendPoster("match", map[string]string{"alt": alt},
		pngOf(50, 20))
	if l := st.links("match"); len(l) != 1 || l[0].Width != 50 {
		t.Errorf("a new poster: %+v", l)
	}

	// On a board, a visitor sees it, and may fetch it.
	kari.setBoard("g12", true)
	anon := st.visitor("")
	_, page := anon.get("/e/match")
	href := st.links("match")[0].Href
	if !strings.Contains(page, `<img src="`+href+`" alt="`+alt) {
		t.Errorf("a visitor gets no poster:\n%s", page)
	}
	res, _ := anon.get(href)
	if res.StatusCode != 200 ||
		res.Header.Get("Content-Type") != "image/png" {
		t.Errorf("the poster for a visitor: %d", res.StatusCode)
	}

	// Taken off.
	kari.sendPoster("match", map[string]string{"remove": "1"}, nil)
	if l := st.links("match"); len(l) != 0 {
		t.Errorf("not taken off: %+v", l)
	}

	// The log refuses a poster without words, whoever writes it.
	st.app.s.Read(func(s State, _ []Entry) {
		ev := s.Events["match"]
		ev.Links = []Link{{Href: p.Href, Rel: "icon", Title: " "}}
		if err := s.checkEvent("kari", ev); err == nil {
			t.Error("the log took a poster without words")
		}
	})
}
