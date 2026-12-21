package main

// An event's poster: one picture an organizer puts on it, said in
// words too. The poster is optional; its words are not. A screen
// reader, a slow phone or a text-only calendar gets the words, so
// they hold what the picture says (the title, the date, the band).
//
//	POST /poster/{key}  a new poster with its words, new words for
//	                    the one there, or remove=1 to take it off
//
// The picture is not kept as it came. Two copies are made, 600 and
// 1200 wide (resize.go), encoded again so nothing but the pixels is
// left: no place, camera or date. Each is kept beside the log like a
// paper (files.go), named by its sha256; the event holds a Link to
// each (model.go, Link).

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // the decoders image.Decode may use
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// relPoster and displayPoster are how a poster's Link is marked:
// RFC 8984's "icon" relation, shown as a "graphic".
const (
	relPoster     = "icon"
	displayPoster = "graphic"
)

// Limits. A poster is a picture for a screen, not a print file.
const (
	maxPoster     = maxPaper // the guard reads up to maxPaper
	maxPosterSide = 10000    // pixels, either way
	maxPosterArea = 40e6     // pixels in all: a 40 MB picture or so
	maxAlt        = 1000     // characters in the words
)

var (
	errNoAlt = errors.New("Say in words what the poster shows, " +
		"for people who cannot see it.")
	errLongAlt   = errors.New("Keep the words under 1000 characters.")
	errNoPicture = errors.New("Choose a picture.")
	errPosterBig = errors.New("That picture is bigger than 10 MB.")
	errNotPoster = errors.New(
		"A poster is a JPEG, PNG or GIF picture.")
	// The standard library reads no WebP, and Samskipnad takes no
	// other library.
	errWebP = errors.New("WebP pictures are not taken yet. " +
		"Save it as JPEG or PNG and try again.")
	errPosterHuge = errors.New("That picture has too many pixels. " +
		"Make it at most 10000 wide and high, then try again.")
)

// posterTypes are the pictures a poster may be, by their first bytes.
var posterTypes = []string{"image/jpeg", "image/png", "image/gif"}

// poster is an event's poster as a page shows it: the largest copy,
// and every copy with its width, for the browser to choose from.
type poster struct {
	Src, Alt      string
	Width, Height int
	Srcset        string // "/f/… 600w, /f/… 1200w"
	Type          string
}

// posterOf is the event's poster, if it has one.
func posterOf(ev Event) (poster, bool) {
	var p poster
	var set []string
	for _, l := range ev.Links {
		if l.Rel != relPoster {
			continue
		}
		set = append(set, fmt.Sprintf("%s %dw", l.Href, l.Width))
		if l.Width >= p.Width {
			p = poster{Src: l.Href, Alt: l.Title, Width: l.Width,
				Height: l.Height, Type: l.ContentType}
		}
	}
	if len(set) > 1 {
		p.Srcset = strings.Join(set, ", ")
	}
	return p, p.Src != ""
}

func (a *App) poster(w W, r R) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPoster+1<<20)
	a.change(w, r, "poster", func(ev *Event) error {
		err := r.ParseMultipartForm(1 << 20)
		if err != nil && !errors.Is(err, http.ErrNotMultipart) {
			return errPosterBig
		}
		mine := func(l Link) bool { return l.Rel == relPoster }
		if r.FormValue("remove") != "" {
			ev.Links = slices.DeleteFunc(ev.Links, mine)
			return nil
		}
		alt := strings.TrimSpace(r.FormValue("alt"))
		switch {
		case alt == "":
			return errNoAlt
		case len([]rune(alt)) > maxAlt:
			return errLongAlt
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			// No picture: new words for the one there.
			if !slices.ContainsFunc(ev.Links, mine) {
				return errNoPicture
			}
			for i, l := range ev.Links {
				if mine(l) {
					ev.Links[i].Title = alt
				}
			}
			return nil
		}
		defer file.Close()
		copies, err := a.keepPoster(file)
		if err != nil {
			return err
		}
		for i := range copies {
			copies[i].Title = alt
		}
		ev.Links = slices.DeleteFunc(ev.Links, mine)
		ev.Links = append(ev.Links, copies...)
		return nil
	})
}

// posterWidths are the copies kept of a poster: one for a phone or a
// board's column, one for a large screen. A narrower picture is kept
// at its own width instead of the copies it is too small for.
var posterWidths = []int{600, 1200}

// unpacking holds one poster at a time in memory, unpacked: at most
// 40 megapixels, four bytes each.
var unpacking sync.Mutex

// keepPoster checks a picture and keeps copies of it, smallest
// first. The original is not kept. The Links have no words yet.
func (a *App) keepPoster(file io.Reader) ([]Link, error) {
	raw, err := io.ReadAll(io.LimitReader(file, maxPoster+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxPoster {
		return nil, errPosterBig
	}
	kind := paperType(raw[:min(512, len(raw))])
	if kind == "image/webp" {
		return nil, errWebP
	}
	if !slices.Contains(posterTypes, kind) {
		return nil, errNotPoster
	}
	// The header alone says how big it is: a small file can hold a
	// picture too large to unpack.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, errNotPoster
	}
	if cfg.Width > maxPosterSide || cfg.Height > maxPosterSide ||
		cfg.Width*cfg.Height > maxPosterArea {
		return nil, errPosterHuge
	}
	unpacking.Lock()
	defer unpacking.Unlock()
	// A GIF that moves gives its first picture.
	m, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errNotPoster
	}
	full := toRGBA(m)
	if kind == "image/jpeg" {
		full = orient(full, exifOrientation(raw))
	}
	// Largest first, each smaller copy made from the one before.
	widths := copyWidths(full.Rect.Dx())
	links := make([]Link, len(widths))
	from := full
	for i := len(widths) - 1; i >= 0; i-- {
		from = shrink(from, widths[i])
		links[i], err = a.keepCopy(from, kind)
		if err != nil {
			return nil, err
		}
	}
	return links, nil
}

// copyWidths are the widths to keep of a picture w wide.
func copyWidths(w int) []int {
	var out []int
	for _, cw := range posterWidths {
		if cw >= w {
			return append(out, w)
		}
		out = append(out, cw)
	}
	return out
}

// keepCopy encodes one copy and keeps it: a photograph (JPEG in) as
// JPEG, anything else as PNG, which keeps flat colours sharp and
// clear parts clear.
func (a *App) keepCopy(m *image.RGBA, kind string) (Link, error) {
	var b bytes.Buffer
	var err error
	if kind == "image/jpeg" {
		err = jpeg.Encode(&b, m, &jpeg.Options{Quality: 85})
	} else {
		kind = "image/png"
		err = png.Encode(&b, m)
	}
	if err != nil {
		return Link{}, err
	}
	href, size, err := a.files.keep(&b)
	if err != nil {
		return Link{}, err
	}
	return Link{Href: href, ContentType: kind, Size: size,
		Rel: relPoster, Display: displayPoster,
		Width: m.Rect.Dx(), Height: m.Rect.Dy()}, nil
}
