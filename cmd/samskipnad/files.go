package main

// Papers that go with an event: a consent form, a packing list, a
// map of the camp. Each is kept in a folder beside the log, named by
// its sha256, so moving a group is copying the log and the folder.
// The event points at a file by that name (Event.Links).
//
// A paper is shown to whoever may see an event that links it, and to
// nobody else. It is served so a browser cannot run it: only PDFs and
// pictures open in the tab; anything else is downloaded.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// maxPaper is the largest file an organizer may put on an event.
const maxPaper = 10 << 20

var fileHref = regexp.MustCompile(`^/f/[0-9a-f]{64}$`)

type Files struct{ dir string }

func newFiles(dir string) (*Files, error) {
	return &Files{dir}, os.MkdirAll(dir, 0o755)
}

// keep stores what r holds and names it. The same file twice is kept
// once.
func (f *Files) keep(r io.Reader) (href string, size int64, err error) {
	tmp, err := os.CreateTemp(f.dir, ".incoming-*")
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	size, err = io.Copy(io.MultiWriter(tmp, h), r)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", 0, err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if err := os.Rename(tmp.Name(), f.path(sum)); err != nil {
		return "", 0, err
	}
	return "/f/" + sum, size, nil
}

func (f *Files) path(sum string) string {
	return filepath.Join(f.dir, sum)
}

// paperType says what an upload is, by its first bytes. A name ending
// in .pdf does not make a file a PDF.
func paperType(head []byte) string {
	t := http.DetectContentType(head)
	t, _, _ = mime.ParseMediaType(t)
	return t
}

// opensInTab: types a browser shows without running anything.
func opensInTab(t string) bool {
	switch t {
	case "application/pdf", "image/png", "image/jpeg", "image/gif",
		"image/webp":
		return true
	}
	return false
}

// paper is one file as the event page lists it.
type paper struct {
	Href, Title, Kind, Size string
}

func papersOf(ev Event) []paper {
	var out []paper
	for _, l := range ev.Links {
		if l.Rel == relPoster {
			continue // the poster has its own place (poster.go)
		}
		out = append(out, paper{l.Href, l.Title,
			kindWord(l.ContentType), sizeWords(l.Size)})
	}
	return out
}

func kindWord(t string) string {
	switch {
	case t == "application/pdf":
		return "PDF"
	case strings.HasPrefix(t, "image/"):
		return "picture"
	case strings.HasPrefix(t, "text/"):
		return "text"
	}
	return "file"
}

func sizeWords(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d bytes", n)
	case n < 1000*1000:
		return fmt.Sprintf("%d kB", (n+500)/1000)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1e6)
}

// serveFile hands out a paper to someone who may see an event that
// links it. Signed out, that is a public event.
func (a *App) serveFile(w W, r R) {
	href := "/f/" + r.PathValue("sum")
	if !fileHref.MatchString(href) {
		http.NotFound(w, r)
		return
	}
	me, _ := a.me(r)
	var link Link
	found := false
	a.s.Read(func(st State, _ []Entry) {
		for _, ev := range st.Events {
			seen := ev.Privacy == "public" ||
				me.ID != "" && st.Related(ev.Group, me.ID)
			for _, l := range ev.Links {
				if l.Href == href && seen && !found {
					link, found = l, true
				}
			}
		}
		if found || me.ID == "" {
			return
		}
		// A poster sent to a board (submit.go), for whoever sent
		// it and the board's organizers.
		link, found = a.subs.fileFor(href, func(s Submission) bool {
			return s.By == me.ID || st.organizes(s.Group, me.ID)
		})
	})
	if !found {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(a.files.path(href[len("/f/"):]))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	h := w.Header()
	h.Set("Content-Type", link.ContentType)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	how := "attachment"
	if opensInTab(link.ContentType) {
		how = "inline"
	}
	h.Set("Content-Disposition", mime.FormatMediaType(how,
		map[string]string{"filename": fileName(link)}))
	// The name is the content, so it never changes: no date needed.
	http.ServeContent(w, r, "", time.Time{}, file)
}

// fileName is the title with an ending a computer understands.
func fileName(l Link) string {
	ext := map[string]string{
		"application/pdf": ".pdf", "image/png": ".png",
		"image/jpeg": ".jpg", "image/gif": ".gif",
		"image/webp": ".webp", "text/plain": ".txt",
	}[l.ContentType]
	name := strings.TrimSpace(l.Title)
	if name == "" {
		name = "paper"
	}
	if ext != "" && !strings.HasSuffix(strings.ToLower(name), ext) {
		name += ext
	}
	return name
}
