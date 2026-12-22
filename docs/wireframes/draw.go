package main

// The drawing parts: a sheet of phones, and the few things a phone
// holds. Grey boxes and real words; nothing else.

import (
	"fmt"
	"html"
	"log"
	"strings"
)

// The measures every screen shares.
const (
	pw   = 390.0 // phone width
	ph   = 844.0 // phone height
	m    = 16.0  // the one edge inset, for every left and right edge
	ctl  = 44.0  // a control's height: button, field, segment
	rCtl = 8.0   // a control's corner
	pad  = 12.0  // a card's inset
	rCrd = rCtl + pad
	gapX = 48.0 // between phones on a sheet
)

// The greys.
const (
	ink   = "#111"
	dim   = "#666"
	faint = "#9a9a9a"
	hair  = "#d4d4d4"
	panel = "#f0f0f0"
	paper = "#fff"
)

type svg struct{ b strings.Builder }

func (s *svg) f(format string, a ...any) {
	fmt.Fprintf(&s.b, format, a...)
}

func (s *svg) rect(x, y, w, h, r float64, fill, stroke string) {
	s.f(`<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" `+
		`rx="%.1f" fill="%s" stroke="%s"/>`+"\n",
		x, y, w, h, r, fill, stroke)
}

func (s *svg) dashed(x, y, w, h, r float64) {
	s.f(`<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" `+
		`rx="%.1f" fill="none" stroke="%s" `+
		`stroke-dasharray="3 3"/>`+"\n", x, y, w, h, r, faint)
}

func (s *svg) hline(x, y, w float64) {
	s.f(`<rect x="%.1f" y="%.1f" width="%.1f" height="1" `+
		`fill="%s"/>`+"\n", x, y, w, hair)
}

// text writes one line. y is the top of the capitals (where the ink
// starts), so a box's inset can be measured to the ink.
func (s *svg) text(x, y, size float64, weight int, fill, anchor,
	t string) {
	s.f(`<text x="%.1f" y="%.1f" font-size="%.1f" `+
		`font-weight="%d" fill="%s" text-anchor="%s">%s</text>`+"\n",
		x, y+capH(size), size, weight, fill, anchor,
		html.EscapeString(t))
}

// capH is how far below the line's top the capitals end: the
// baseline, measured from the top of the ink.
func capH(size float64) float64 { return size * 0.72 }

// tw guesses a line's width, on the wide side, to check that words
// fit their box (they are never cut).
func tw(t string, size float64, weight int) float64 {
	k := 0.5
	if weight >= 600 {
		k = 0.54
	}
	return float64(len([]rune(t))) * size * k
}

// fits complains when words would not fit their box.
func fits(where, t string, size float64, weight int, w float64) {
	if tw(t, size, weight) > w {
		log.Printf("%s: %q may not fit %.0f px", where, t, w)
	}
}

// ---------- a phone ----------

type phone struct {
	s    *svg
	y    float64 // the top of the next thing, in the phone
	name string
}

// bar is the top of every screen: a way back or the app's name, a
// title, and the person's initial.
func (p *phone) bar(back, title, me string) {
	s := p.s
	switch back {
	case "‹":
		s.text(m, 14, 24, 400, ink, "start", back)
	case "":
		s.text(m, 17, 19, 700, ink, "start", "Samskipnad")
	default:
		s.text(m, 18, 17, 400, ink, "start", "‹ "+back)
	}
	if title != "" {
		s.text(pw/2, 18, 17, 600, ink, "middle", title)
	}
	if me != "" {
		s.f(`<circle cx="%.1f" cy="26" r="16" fill="%s"/>`+"\n",
			pw-m-16, panel)
		s.text(pw-m-16, 20, 14, 600, ink, "middle", me)
	}
	s.hline(0, 52, pw)
	p.y = 52
}

func (p *phone) gap(h float64) { p.y += h }

// h1 is the page's name, a line per string.
func (p *phone) h1(ts ...string) {
	p.y += 20
	for i, t := range ts {
		if i > 0 {
			p.y += 10
		}
		fits(p.name, t, 28, 700, pw-2*m)
		p.s.text(m, p.y, 28, 700, ink, "start", t)
		p.y += capH(28)
	}
	p.y += 12
}

// lines are plain text, one per string.
func (p *phone) lines(size float64, fill string, ts ...string) {
	for _, t := range ts {
		fits(p.name, t, size, 400, pw-2*m)
		p.s.text(m, p.y, size, 400, fill, "start", t)
		p.y += size * 1.45
	}
}

// section is a heading over a group: normal case, the reading
// font, dim.
func (p *phone) section(t string) {
	p.y += 22
	p.s.text(m, p.y, 15, 600, dim, "start", t)
	p.y += capH(15) + 12
}

// button draws one at (x, y) and w wide. Kinds: "primary" (filled,
// one per screen at most), "secondary" (outlined), "quiet" (the
// word alone, bold; the dashes show where a finger lands).
func (p *phone) button(kind string, x, y, w float64, label string) {
	s := p.s
	fits(p.name, label, 16, 600, w-16)
	tx := x + w/2
	ty := y + (ctl-capH(16))/2
	switch kind {
	case "primary":
		s.rect(x, y, w, ctl, rCtl, ink, ink)
		s.text(tx, ty, 16, 600, paper, "middle", label)
	case "secondary":
		s.rect(x+.75, y+.75, w-1.5, ctl-1.5, rCtl, paper, ink)
		s.text(tx, ty, 16, 600, ink, "middle", label)
	default:
		s.dashed(x, y, w, ctl, rCtl)
		s.text(tx, ty, 16, 600, ink, "middle", label)
	}
}

// buttons lays a row of buttons across the page, equal widths.
func (p *phone) buttons(kinds []string, labels ...string) {
	n := float64(len(labels))
	w := (pw - 2*m - 8*(n-1)) / n
	for i, l := range labels {
		p.button(kinds[i], m+float64(i)*(w+8), p.y, w, l)
	}
	p.y += ctl
}

// field is a label over a box to type in.
func (p *phone) field(x, w float64, label, value, hint string) {
	s := p.s
	if label != "" {
		s.text(x, p.y, 13, 400, dim, "start", label)
		p.y += capH(13) + 8
	}
	s.rect(x+.5, p.y+.5, w-1, ctl-1, rCtl, paper, faint)
	t, c := value, ink
	if t == "" {
		t, c = hint, faint
	}
	fits(p.name, t, 16, 400, w-24)
	s.text(x+12, p.y+(ctl-capH(16))/2, 16, 400, c, "start", t)
	p.y += ctl
}

// seg is a segmented control: one of a few, the chosen one filled.
// on < 0: none chosen yet.
func (p *phone) seg(x, y, w float64, on int, labels ...string) {
	s := p.s
	s.rect(x+.5, y+.5, w-1, ctl-1, rCtl, paper, ink)
	n := float64(len(labels))
	sw := w / n
	for i, l := range labels {
		lx := x + float64(i)*sw
		fits(p.name, l, 15, 600, sw-12)
		c := ink
		if i == on {
			s.rect(lx+3, y+3, sw-6, ctl-6, rCtl-3, ink, ink)
			c = paper
		} else if i > 0 && i-1 != on {
			s.f(`<rect x="%.1f" y="%.1f" width="1" height="%.1f" `+
				`fill="%s"/>`+"\n", lx, y+10, ctl-20, hair)
		}
		s.text(lx+sw/2, y+(ctl-capH(15))/2, 15, 600, c, "middle", l)
	}
}

// row is a list row: a title, a quiet line under it, and something
// at the end. It is 60 tall, with a hairline under.
func (p *phone) row(title, sub, end string, more bool) {
	s := p.s
	h := 60.0
	ty := p.y + 12
	if sub == "" {
		ty = p.y + (h-capH(16))/2
	}
	fits(p.name, title, 16, 600, pw-2*m-90)
	s.text(m, ty, 16, 600, ink, "start", title)
	if sub != "" {
		s.text(m, ty+capH(16)+10, 14, 400, dim, "start", sub)
	}
	ex := pw - m
	if more {
		s.text(ex, p.y+(h-capH(18))/2, 18, 400, faint, "end", "›")
		ex -= 18
	}
	if end != "" {
		s.text(ex, p.y+(h-capH(15))/2, 15, 400, dim, "end", end)
	}
	s.hline(m, p.y+h-1, pw-2*m)
	p.y += h
}

// card is a grey panel holding a group; draw fills it, starting at
// the inset, and says how tall its contents were.
func (p *phone) card(draw func(x, y, w float64) float64) {
	x, w := m, pw-2*m
	// Draw the contents into a scratch sheet first, to know the
	// height, then the panel, then the contents over it.
	inner := &svg{}
	keep := p.s
	p.s = inner
	h := draw(x+pad, p.y+pad, w-2*pad)
	p.s = keep
	p.s.rect(x, p.y, w, h+2*pad, rCrd, panel, panel)
	p.s.b.WriteString(inner.b.String())
	p.y += h + 2*pad
}

// person is one answer row in a card: a name and a segmented
// answer.
func (p *phone) person(x, y, w float64, name string, on int) {
	p.s.text(x, y+(ctl-capH(15))/2, 15, 400, ink, "start", name)
	p.seg(x+64, y, w-64, on, "Coming", "Not coming")
}

// note is a line under a phone, saying what the layout does.
type alt struct {
	head  string // "Week · A"
	name  string // what the alternative is called
	notes []string
	draw  func(p *phone)
}

// sheet lays alternatives side by side, each a phone with its name
// over it and its notes under it.
func sheet(title string, alts []alt) string {
	top := 128.0
	w := float64(len(alts))*(pw+gapX) - gapX + 2*gapX
	h := top + 56 + ph + 120
	s := &svg{}
	s.f(`<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" `+
		`height="%.0f" viewBox="0 0 %.0f %.0f" `+
		`font-family="Helvetica Neue, Helvetica, Arial, sans-serif">`+
		"\n", w, h, w, h)
	s.rect(0, 0, w, h, 0, "#fafafa", "none")
	s.text(gapX, 28, 24, 700, ink, "start", title)
	s.text(gapX, 64, 14, 400, dim, "start", "Filled: the one "+
		"primary. Outlined: secondary. Bold word in dashes: a quiet "+
		"button and its tap area.")
	s.text(gapX, 86, 14, 400, dim, "start", "Grey panel: one "+
		"group. Controls 44 tall, 16 from each edge.")
	for i, a := range alts {
		x := gapX + float64(i)*(pw+gapX)
		s.text(x, top, 15, 600, dim, "start", a.head)
		s.text(x, top+24, 18, 700, ink, "start", a.name)
		y := top + 56
		s.f(`<svg x="%.1f" y="%.1f" width="%.0f" height="%.0f" `+
			`overflow="hidden">`+"\n", x, y, pw, ph)
		s.rect(0, 0, pw, ph, 0, paper, "none")
		p := &phone{s: s, name: a.head}
		a.draw(p)
		s.f("</svg>\n")
		s.rect(x-.5, y-.5, pw+1, ph+1, 0, "none", hair)
		ny := y + ph + 20
		for _, n := range a.notes {
			fits(a.head+" note", n, 14, 400, pw)
			s.text(x, ny, 14, 400, ink, "start", n)
			ny += 22
		}
	}
	s.f("</svg>\n")
	return s.b.String()
}
