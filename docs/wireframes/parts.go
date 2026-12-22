package main

// Parts several screens use: a day row, a grouped list, quiet words,
// chips, a bottom sheet, a poster, chat lines.

import "strings"

// dayRow is an event in a list: a day tile, what, when and where,
// and a word at the end.
func (p *phone) dayRow(dow, day, title, sub, end string) {
	s := p.s
	h := 68.0
	s.rect(m, p.y+12, 44, 44, rCtl, panel, panel)
	s.text(m+22, p.y+12+7, 12, 400, dim, "middle", dow)
	s.text(m+22, p.y+12+23, 15, 700, ink, "middle", day)
	x := m + 44 + 12
	fits(p.name, title, 16, 600, pw-m-x-90)
	s.text(x, p.y+14, 16, 600, ink, "start", title)
	s.text(x, p.y+14+capH(16)+10, 14, 400, dim, "start", sub)
	if end != "" {
		s.text(pw-m, p.y+(h-capH(15))/2, 15, 600, ink, "end", end)
	}
	s.hline(x, p.y+h-1, pw-m-x)
	p.y += h
}

// group is a grey panel of rows, each a name, a value and a mark
// that it opens. A row with "" as value and "!" as name is centred,
// for one action alone (sign out).
func (p *phone) group(rows ...[2]string) {
	s := p.s
	x, w := m, pw-2*m
	h := 52.0
	s.rect(x, p.y, w, h*float64(len(rows)), rCrd, panel, panel)
	for i, r := range rows {
		y := p.y + float64(i)*h
		if i > 0 {
			s.hline(x+pad, y, w-pad)
		}
		ty := y + (h-capH(16))/2
		if strings.HasPrefix(r[0], "!") {
			s.text(pw/2, ty, 16, 600, ink, "middle", r[0][1:])
			continue
		}
		s.text(x+pad, ty, 16, 400, ink, "start", r[0])
		ex := x + w - pad
		s.text(ex, y+(h-capH(18))/2, 18, 400, faint, "end", "›")
		if r[1] != "" {
			s.text(ex-18, ty, 16, 400, dim, "end", r[1])
		}
	}
	p.y += h * float64(len(rows))
}

// quiet is a word that is a button, its ink starting at x so it
// lines up with the text above; the dashes are where a finger
// lands, wider than the word.
func (p *phone) quiet(x, y float64, label string) float64 {
	w := tw(label, 16, 600)
	p.s.dashed(x-10, y, w+20, ctl, rCtl)
	p.s.text(x, y+(ctl-capH(16))/2, 16, 600, ink, "start", label)
	return w + 20
}

// quiets lays quiet words along a line, from the left edge; a word
// that would pass the right edge starts the next line.
func (p *phone) quiets(labels ...string) {
	x := m
	for _, l := range labels {
		if x > m && x+tw(l, 16, 600)+10 > pw-m {
			x = m
			p.y += ctl + 8
		}
		x += p.quiet(x, p.y, l) + 12
	}
	p.y += ctl
}

// chip is a small rounded label for a state, not a button.
func (p *phone) chip(x, y float64, t string) float64 {
	w := tw(t, 14, 400) + 20
	p.s.rect(x+.5, y+.5, w-1, 27, 14, paper, faint)
	p.s.text(x+10, y+(28-capH(14))/2, 14, 400, ink, "start", t)
	return w
}

// sheet dims the page and raises a panel from the bottom, from y.
func (p *phone) sheetFrom(y float64) {
	p.s.f(`<rect x="0" y="0" width="%.0f" height="%.0f" `+
		`fill="#000" fill-opacity=".28"/>`+"\n", pw, ph)
	p.s.rect(0, y, pw, ph-y+40, rCrd, paper, "none")
	p.s.rect(pw/2-18, y+8, 36, 5, 2.5, hair, hair)
	p.y = y + 28
}

// poster stands in for a picture: a box with a cross.
func (p *phone) poster(x, y, w, h float64) {
	s := p.s
	s.rect(x, y, w, h, 0, panel, hair)
	s.f(`<path d="M%.1f %.1fL%.1f %.1fM%.1f %.1fL%.1f %.1f" `+
		`stroke="%s"/>`+"\n", x, y, x+w, y+h, x+w, y, x, y+h, hair)
	s.text(x+w/2, y+h/2-6, 14, 400, faint, "middle", "Poster")
}

// wrap breaks words into lines no wider than w.
func wrap(t string, size, w float64) []string {
	var out []string
	cur := ""
	for _, word := range strings.Fields(t) {
		try := strings.TrimSpace(cur + " " + word)
		if cur != "" && tw(try, size, 400) > w {
			out = append(out, cur)
			cur = word
			continue
		}
		cur = try
	}
	return append(out, cur)
}

// composer is the chat's foot: a field and a send button, fixed to
// the bottom of the screen.
func (p *phone) composer() {
	s := p.s
	y := ph - 34 - ctl - 12
	s.rect(0, y-12, pw, ph-y+12, 0, paper, "none")
	s.hline(0, y-12, pw)
	fw := pw - 2*m - ctl - 8
	s.rect(m+.5, y+.5, fw-1, ctl-1, ctl/2, paper, faint)
	s.text(m+16, y+(ctl-capH(16))/2, 16, 400, faint, "start",
		"Message")
	cx := pw - m - ctl/2
	s.f(`<circle cx="%.1f" cy="%.1f" r="%.1f" fill="%s"/>`+"\n",
		cx, y+ctl/2, ctl/2, ink)
	s.text(cx, y+(ctl-capH(20))/2, 20, 700, paper, "middle", "↑")
}

// stamp is a time between runs of chat, centred.
func (p *phone) stamp(t string) {
	p.y += 8
	p.s.text(pw/2, p.y, 12, 400, dim, "middle", t)
	p.y += capH(12) + 14
}
