package main

// An event's poster: one picture an organizer puts on it, said in
// words too. The poster is optional; its words are not. A screen
// reader, a slow phone or a text-only calendar gets the words, so
// they hold what the picture says (the title, the date, the band).
//
//	POST /poster/{key}  a new poster with its words, new words for
//	                    the one there, or remove=1 to take it off
//
// The file is kept beside the log like a paper (files.go), named by
// its sha256; the event holds a Link to it (model.go, Link).

import (
	"errors"
	"image"
	_ "image/gif" // the decoders image.DecodeConfig may use
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"slices"
	"strings"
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
	errPosterHuge = errors.New("That picture has too many pixels. " +
		"Make it at most 10000 wide and high, then try again.")
)

// posterTypes are the pictures a poster may be, by their first bytes.
var posterTypes = []string{"image/jpeg", "image/png", "image/gif"}

// poster is an event's poster as a page shows it.
type poster struct {
	Src, Alt      string
	Width, Height int
}

// posterOf is the event's poster, if it has one.
func posterOf(ev Event) (poster, bool) {
	for _, l := range ev.Links {
		if l.Rel == relPoster {
			return poster{l.Href, l.Title, l.Width, l.Height}, true
		}
	}
	return poster{}, false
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
		link, err := a.keepPoster(file)
		if err != nil {
			return err
		}
		link.Title = alt
		ev.Links = append(slices.DeleteFunc(ev.Links, mine), link)
		return nil
	})
}

// keepPoster checks a picture and keeps it. The Link it gives has
// no words yet.
func (a *App) keepPoster(file io.ReadSeeker) (Link, error) {
	sniff := make([]byte, 512)
	n, _ := io.ReadFull(file, sniff)
	kind := paperType(sniff[:n])
	if !slices.Contains(posterTypes, kind) {
		return Link{}, errNotPoster
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return Link{}, err
	}
	// The header alone says how big it is: a small file can hold a
	// picture too large to unpack.
	cfg, _, err := image.DecodeConfig(file)
	if err != nil {
		return Link{}, errNotPoster
	}
	if cfg.Width > maxPosterSide || cfg.Height > maxPosterSide ||
		cfg.Width*cfg.Height > maxPosterArea {
		return Link{}, errPosterHuge
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return Link{}, err
	}
	href, size, err := a.files.keep(file)
	if err != nil {
		return Link{}, err
	}
	return Link{Href: href, ContentType: kind, Size: size,
		Rel: relPoster, Display: displayPoster,
		Width: cfg.Width, Height: cfg.Height}, nil
}
