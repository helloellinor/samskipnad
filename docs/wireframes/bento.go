package main

// Bento: each screen as tiles on a grid that reflows. The same tiles
// in the same order at every width; at 390 px one column, at 768 px
// two, at 1280 px three. Where each tile sits is written as CSS grid
// areas, one template per width, so the code can copy them as they
// are (LAYOUT.md).

import "strings"

// A width drawn, and what goes with it.
type width struct {
	w, h, inset, gap float64
	label            string
}

var widths = []width{
	{390, 844, 16, 12, "390 · one column"},
	{768, 1024, 24, 16, "768 · two columns"},
	{1280, 860, 32, 16, "1280 · three columns"},
}

const (
	tPad = 16.0        // a tile's inset, to the ink
	tR   = rCtl + tPad // a tile's corner: concentric with controls
	barH = 52.0        // the top bar
	minC = 452.0       // a chat tile's least height, wide
)

// tile is where one tile's contents are drawn. h is 0 while the
// tile is measured; then it is the height it was given.
type tile struct {
	s          *svg
	x, y, w, h float64
	cy         float64 // the top of the next thing
	wide       bool    // the page has more than one column
}

// p lends the phone's parts that take their place as arguments.
func (t *tile) p() *phone { return &phone{s: t.s, name: "tile"} }

func (t *tile) gap(h float64) { t.cy += h }

// title is the tile's name, top left, dim, normal case.
func (t *tile) title(s string) {
	t.s.text(t.x, t.cy, 15, 600, dim, "start", s)
	t.cy += capH(15) + 14
}

// head is a page's name, in the head tile.
func (t *tile) head(ls ...string) {
	for i, l := range ls {
		if i > 0 {
			t.cy += 10
		}
		fits("head", l, 28, 700, t.w)
		t.s.text(t.x, t.cy, 28, 700, ink, "start", l)
		t.cy += capH(28)
	}
	t.cy += 12
}

func (t *tile) lines(size float64, fill string, ls ...string) {
	for _, l := range ls {
		for _, w := range wrap(l, size, t.w) {
			t.s.text(t.x, t.cy, size, 400, fill, "start", w)
			t.cy += size * 1.45
		}
	}
}

// btns lays buttons across the tile, equal widths.
func (t *tile) btns(kinds []string, labels ...string) {
	n := float64(len(labels))
	w := (t.w - 8*(n-1)) / n
	for i, l := range labels {
		t.p().button(kinds[i], t.x+float64(i)*(w+8), t.cy, w, l)
	}
	t.cy += ctl
}

func (t *tile) seg(on int, labels ...string) {
	t.p().seg(t.x, t.cy, t.w, on, labels...)
	t.cy += ctl
}

func (t *tile) person(name string, on int) {
	t.p().person(t.x, t.cy, t.w, name, on)
	t.cy += ctl
}

func (t *tile) field(label, value, hint string) {
	p := t.p()
	p.y = t.cy
	p.field(t.x, t.w, label, value, hint)
	t.cy = p.y
}

func (t *tile) choose(value string) {
	p := t.p()
	p.y = t.cy
	p.choose(t.x, t.w, value)
	t.cy = p.y
}

// fieldCopy is a field with an outlined Copy at its end.
func (t *tile) fieldCopy(value string) {
	p := t.p()
	p.y = t.cy
	p.field(t.x, t.w-80, "", value, "")
	p.button("secondary", t.x+t.w-72, t.cy, 72, "Copy")
	t.cy = p.y
}

func (t *tile) quiet(label string) {
	t.p().quiet(t.x, t.cy, label)
	t.cy += ctl
}

// row is a list row inside a tile, with a hairline over every row
// but the first.
func (t *tile) row(first bool, title, sub, end string, more bool) {
	s := t.s
	h := 56.0
	if sub != "" {
		h = 64
	}
	if !first {
		s.hline(t.x, t.cy, t.w)
	}
	ty := t.cy + (h-capH(16))/2
	if sub != "" {
		ty = t.cy + 14
	}
	s.text(t.x, ty, 16, 600, ink, "start", title)
	if sub != "" {
		s.text(t.x, ty+capH(16)+10, 14, 400, dim, "start", sub)
	}
	ex := t.x + t.w
	if more {
		s.text(ex, t.cy+(h-capH(18))/2, 18, 400, faint, "end", "›")
		ex -= 18
	}
	if end != "" {
		s.text(ex, t.cy+(h-capH(15))/2, 15, 400, dim, "end", end)
	}
	t.cy += h
}

// day is an event row: day tile, what and when, a word at the end.
func (t *tile) day(first bool, dow, d, title, sub, end string) {
	s := t.s
	h := 68.0
	x := t.x + 44 + 12
	if !first {
		s.hline(x, t.cy, t.x+t.w-x)
	}
	s.rect(t.x, t.cy+12, 44, 44, rCtl, paper, paper)
	s.text(t.x+22, t.cy+12+7, 12, 400, dim, "middle", dow)
	s.text(t.x+22, t.cy+12+23, 15, 700, ink, "middle", d)
	s.text(x, t.cy+14, 16, 600, ink, "start", title)
	s.text(x, t.cy+14+capH(16)+10, 14, 400, dim, "start", sub)
	if end != "" {
		s.text(t.x+t.w, t.cy+(h-capH(15))/2, 15, 600, ink, "end",
			end)
	}
	t.cy += h
}

// run is one person's run in Chat B, inside a tile.
func (t *tile) run(r run, at string) {
	s := t.s
	tx := t.x + 48
	tw2 := t.x + t.w - tx
	h := capH(15) + 8
	for _, l := range r.lines {
		h += float64(len(wrap(l, 16, tw2))) * 22
	}
	if r.mine {
		s.rect(t.x-8, t.cy-8, t.w+16, h+16, rCtl, paper, "none")
	}
	s.rect(t.x, t.cy, 36, 36, rCtl, hair, hair)
	s.text(t.x+18, t.cy+18-capH(14)/2, 14, 600, ink, "middle",
		r.who[:1])
	name := r.who
	if r.mine {
		name = "You"
	}
	s.text(tx, t.cy, 15, 700, ink, "start", name)
	s.text(tx+tw(name, 15, 700)+8, t.cy, 13, 400, dim, "start", at)
	t.cy += capH(15) + 10
	for _, l := range r.lines {
		for _, w := range wrap(l, 16, tw2) {
			s.text(tx, t.cy, 16, 400, ink, "start", w)
			t.cy += 22
		}
	}
	t.cy += 18
}

// composer sits at the bottom of a chat tile once it has a height.
func (t *tile) composer() {
	if t.h == 0 {
		t.cy += ctl
		return
	}
	s := t.s
	y := t.y + t.h - ctl
	fw := t.w - ctl - 8
	s.rect(t.x+.5, y+.5, fw-1, ctl-1, ctl/2, paper, faint)
	s.text(t.x+16, y+(ctl-capH(16))/2, 16, 400, faint, "start",
		"Message")
	cx := t.x + t.w - ctl/2
	s.f(`<circle cx="%.1f" cy="%.1f" r="%.1f" fill="%s"/>`+"\n",
		cx, y+ctl/2, ctl/2, ink)
	s.text(cx, y+(ctl-capH(20))/2, 20, 700, paper, "middle", "↑")
}

// ---------- a screen ----------

type screen struct {
	head  string // "Week B"
	name  string
	tiles map[string]func(t *tile)
	areas [3][]string // grid-template-areas at each width
	back  string      // the bar's way back on a phone; "" app name
	visit bool        // a visitor: Sign in in the bar
	foot  []string    // phone only: kinds, then labels
	notes []string
	phone func(p *phone) // a phone-only page, drawn as it was
}

type place struct{ r0, r1, c0, c1 int }

// places reads a template into where each tile sits.
func places(rows []string) (map[string]*place, []string, int) {
	at := map[string]*place{}
	var order []string
	cols := 0
	for r, row := range rows {
		f := strings.Fields(row)
		cols = len(f)
		for c, n := range f {
			if n == "." {
				continue
			}
			p, ok := at[n]
			if !ok {
				p = &place{r, r, c, c}
				at[n] = p
				order = append(order, n)
			}
			p.r1, p.c1 = max(p.r1, r), max(p.c1, c)
		}
	}
	return at, order, cols
}

// frame draws one screen at one width, at (ox, oy) on the sheet.
func (sc screen) frame(s *svg, ox, oy float64, W width) {
	wi := 0
	for i := range widths {
		if widths[i].w == W.w {
			wi = i
		}
	}
	at, order, cols := places(sc.areas[wi])
	nr := len(sc.areas[wi])
	cw := (W.w - 2*W.inset - float64(cols-1)*W.gap) / float64(cols)
	spanW := func(p *place) float64 {
		n := float64(p.c1 - p.c0 + 1)
		return n*cw + (n-1)*W.gap
	}
	wide := cols > 1
	need := map[string]float64{}
	for _, n := range order {
		t := &tile{s: &svg{}, x: tPad, y: tPad,
			w: spanW(at[n]) - 2*tPad, wide: wide}
		t.cy = t.y
		sc.tiles[n](t)
		need[n] = t.cy - t.y + 2*tPad
	}
	rowH := rowHeights(at, order, need, nr, W.gap)
	s.f(`<svg x="%.1f" y="%.1f" width="%.0f" height="%.0f" `+
		`overflow="hidden">`+"\n", ox, oy, W.w, W.h)
	s.rect(0, 0, W.w, W.h, 0, paper, "none")
	sc.bar(s, W.w, W.inset, wide)
	rowY := make([]float64, nr+1)
	rowY[0] = barH + W.inset
	for r := range nr {
		rowY[r+1] = rowY[r] + rowH[r] + W.gap
	}
	for _, n := range order {
		p := at[n]
		x := W.inset + float64(p.c0)*(cw+W.gap)
		y := rowY[p.r0]
		h := rowY[p.r1+1] - W.gap - y
		s.rect(x, y, spanW(p), h, tR, panel, panel)
		t := &tile{s: s, x: x + tPad, y: y + tPad,
			w: spanW(p) - 2*tPad, h: h - 2*tPad, wide: wide}
		t.cy = t.y
		sc.tiles[n](t)
	}
	if !wide && len(sc.foot) > 0 {
		sc.footer(s, W)
	}
	s.f("</svg>\n")
	s.rect(ox-.5, oy-.5, W.w+1, W.h+1, 0, "none", hair)
}

// rowHeights gives each row the height of its tallest one-row tile;
// a tile over several rows makes its last row taller if it must.
func rowHeights(at map[string]*place, order []string,
	need map[string]float64, nr int, gap float64) []float64 {
	rowH := make([]float64, nr)
	for _, n := range order {
		if p := at[n]; p.r0 == p.r1 {
			rowH[p.r0] = max(rowH[p.r0], need[n])
		}
	}
	for _, n := range order {
		p := at[n]
		if p.r0 == p.r1 {
			continue
		}
		have := float64(p.r1-p.r0) * gap
		for r := p.r0; r <= p.r1; r++ {
			have += rowH[r]
		}
		if have < need[n] {
			rowH[p.r1] += need[n] - have
		}
	}
	return rowH
}

// bar is the top: on a phone a way back or the name; wider, the
// name, the main places, and the person.
func (sc screen) bar(s *svg, w, inset float64, wide bool) {
	switch {
	case wide || sc.back == "":
		s.text(inset, 17, 19, 700, ink, "start", "Samskipnad")
	default:
		s.text(inset, 18, 17, 400, ink, "start", "‹ "+sc.back)
	}
	if wide && !sc.visit {
		x := inset + 150
		for _, l := range []string{"Week", "Groups"} {
			s.text(x, 18, 16, 400, ink, "start", l)
			x += tw(l, 16, 400) + 28
		}
	}
	if sc.visit {
		p := &phone{s: s}
		p.quiet(w-inset-tw("Sign in", 16, 600), 4, "Sign in")
	} else {
		s.f(`<circle cx="%.1f" cy="26" r="16" fill="%s"/>`+"\n",
			w-inset-16, panel)
		s.text(w-inset-16, 20, 14, 600, ink, "middle", "O")
	}
	s.hline(0, barH, w)
}

// footer is the phone's fixed foot: buttons, or the answer switches.
func (sc screen) footer(s *svg, W width) {
	y := W.h - 34 - ctl - 16
	p := &phone{s: s}
	if sc.foot[0] == "answer" {
		top := y - ctl - 8 - 16
		s.rect(0, top, W.w, W.h-top, 0, paper, "none")
		s.hline(0, top, W.w)
		p.person(W.inset, y-ctl-8, W.w-2*W.inset, "Aksel", -1)
		p.person(W.inset, y, W.w-2*W.inset, "Emil", 0)
		return
	}
	s.rect(0, y-16, W.w, W.h-y+16, 0, paper, "none")
	s.hline(0, y-16, W.w)
	n := len(sc.foot) / 2
	bw := (W.w - 2*W.inset - 8*float64(n-1)) / float64(n)
	for i := range n {
		p.button(sc.foot[i], W.inset+float64(i)*(bw+8), y, bw,
			sc.foot[n+i])
	}
}

// bentoSheet lays screens out one row each, at each width they are
// drawn at, the name over a row and the notes under it.
func bentoSheet(title string, rows [][]screen) string {
	const gx, top, rowH = 48.0, 128.0, 1024 + 80 + 110
	W, H := 0.0, top+float64(len(rows))*rowH
	for _, r := range rows {
		w := gx
		for _, sc := range r {
			if sc.phone != nil {
				w += pw + gx
			}
			for wi := range widths {
				if len(sc.areas[wi]) > 0 {
					w += widths[wi].w + gx
				}
			}
		}
		W = max(W, w)
	}
	s := &svg{}
	s.f(`<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" `+
		`height="%.0f" viewBox="0 0 %.0f %.0f" `+
		`font-family="Helvetica Neue, Helvetica, Arial, sans-serif">`+
		"\n", W, H, W, H)
	s.rect(0, 0, W, H, 0, "#fafafa", "none")
	s.text(gx, 28, 24, 700, ink, "start", title)
	s.text(gx, 64, 14, 400, dim, "start", "Grey tiles on a white "+
		"page. Filled: the one primary. Outlined: secondary. Bold "+
		"word in dashes: a quiet button.")
	s.text(gx, 86, 14, 400, dim, "start", "The same tiles in the "+
		"same order at every width; only their places change.")
	y := top
	for _, r := range rows {
		x := gx
		for _, sc := range r {
			s.text(x, y, 15, 600, dim, "start", sc.head)
			s.text(x, y+24, 18, 700, ink, "start", sc.name)
			notes(s, x, y+80+1024+24, sc.notes)
			if sc.phone != nil {
				s.text(x, y+56, 13, 400, dim, "start",
					widths[0].label)
				phoneFrame(s, x, y+80, sc.phone)
				x += pw + gx
				continue
			}
			for wi, wd := range widths {
				if len(sc.areas[wi]) == 0 {
					continue
				}
				s.text(x, y+56, 13, 400, dim, "start", wd.label)
				sc.frame(s, x, y+80, wd)
				x += wd.w + gx
			}
		}
		y += rowH
	}
	s.f("</svg>\n")
	return s.b.String()
}

// phoneFrame draws a page made with the phone's own parts.
func phoneFrame(s *svg, x, y float64, draw func(p *phone)) {
	s.f(`<svg x="%.1f" y="%.1f" width="%.0f" height="%.0f" `+
		`overflow="hidden">`+"\n", x, y, pw, ph)
	s.rect(0, 0, pw, ph, 0, paper, "none")
	draw(&phone{s: s})
	s.f("</svg>\n")
	s.rect(x-.5, y-.5, pw+1, ph+1, 0, "none", hair)
}

func notes(s *svg, x, y float64, ns []string) {
	for i, n := range ns {
		s.text(x, y+float64(i)*22, 14, 400, ink, "start", n)
	}
}
