package main

// Sheet 3: the public board, as a visitor sees it, and the chat as a
// proper chat.

func boardTop(p *phone) {
	p.bar("", "", "")
	p.quiet(pw-m-tw("Sign in", 16, 600), 4, "Sign in")
	p.h1("Example language", "society")
	p.lines(15, dim, "Nynorsk conversation, reading, and the odd",
		"quarrel about spelling.")
}

// dayHead is a day's name over its events, with a hairline.
func (p *phone) dayHead(t string) {
	p.gap(20)
	p.s.text(m, p.y, 17, 700, ink, "start", t)
	p.gap(capH(17) + 10)
	p.s.hline(m, p.y, pw-2*m)
	p.gap(12)
}

// wallText is when, what and where under a poster.
func (p *phone) wallText(x float64, when, what, where string) {
	p.s.text(x, p.y, 14, 400, dim, "start", when)
	p.gap(capH(14) + 8)
	p.s.text(x, p.y, 17, 700, ink, "start", what)
	p.gap(capH(17) + 8)
	p.s.text(x, p.y, 14, 400, dim, "start", where)
	p.gap(capH(14))
}

var boardA = alt{
	head: "Board · A",
	name: "Posters down the page",
	notes: []string{
		"Each day a heading; each poster the full width, whole.",
		"Sign in is a quiet word in the bar.",
		"Subscribe is one outlined button at the end.",
	},
	draw: func(p *phone) {
		boardTop(p)
		p.dayHead("Thursday 24 December")
		p.poster(m, p.y, pw-2*m, 300)
		p.gap(300 + 12)
		p.wallText(m, "18:00", "Language café",
			"Public library, 2nd floor")
		p.dayHead("Thursday 31 December")
		p.poster(m, p.y, pw-2*m, 300)
	},
}

var boardB = alt{
	head: "Board · B",
	name: "An agenda with small posters",
	notes: []string{
		"A row per event: the poster small, the words beside it.",
		"A week fits on one screen; the poster opens whole.",
		"Subscribe sits under the heading as a quiet word.",
	},
	draw: func(p *phone) {
		boardTop(p)
		p.quiets("Subscribe in your calendar")
		for _, d := range []struct{ day, t, w, c string }{
			{"Thursday 24 December", "Language café",
				"Public library, 2nd floor", "18:00"},
			{"Saturday 26 December", "Reading circle",
				"Café Hjørnet", "14:00"},
			{"Thursday 31 December", "Language café",
				"Public library, 2nd floor", "18:00"},
		} {
			p.dayHead(d.day)
			y := p.y
			p.poster(m, y, 72, 96)
			p.y = y + 4
			p.wallText(m+72+12, d.c, d.t, d.w)
			p.y = y + 96
		}
	},
}

var boardC = alt{
	head: "Board · C",
	name: "A grid, days as chips",
	notes: []string{
		"Two posters a row; chips pick a day.",
		"Subscribe is the one filled button, fixed at the foot.",
		"Most like a real poster wall.",
	},
	draw: func(p *phone) {
		boardTop(p)
		p.gap(12)
		x := m
		for _, c := range []string{"All week", "Thu 24", "Sat 26",
			"Thu 31"} {
			x += p.chip(x, p.y, c) + 8
		}
		p.gap(28 + 16)
		cw := (pw - 2*m - 12) / 2
		y := p.y
		p.poster(m, y, cw, 230)
		p.poster(m+cw+12, y, cw, 170)
		p.y = y + 230 + 10
		p.wallText(m, "Thu 18:00", "Language café", "Library")
		p.y = y + 170 + 10
		p.wallText(m+cw+12, "Sat 14:00", "Reading circle",
			"Café Hjørnet")
		yb := ph - 34 - ctl - 16
		p.s.rect(0, yb-16, pw, ph-yb+16, 0, paper, "none")
		p.s.hline(0, yb-16, pw)
		p.button("primary", m, yb, pw-2*m,
			"Add the board to my calendar")
	},
}

// A run of chat lines from one person.
type run struct {
	who   string
	mine  bool
	lines []string
}

var talk = []run{
	{"Ragnhild", false, []string{
		"Welcome, all. The café is on Thursday."}},
	{"Ola", true, []string{"I'll bring the new dictionary.",
		"And biscuits, if the shop has them."}},
	{"Torleiv", false, []string{
		"Can someone open at 17:45? I'm late."}},
	{"Ragnhild", false, []string{"I can. Key is with me."}},
	{"Mari", false, []string{"Not coming to the meeting. Good luck!"}},
}

func chatBar(p *phone) {
	p.bar("‹", "Example language society", "")
}

// bubble is one line of a run; the last of someone else's carries
// their face beside it.
func (p *phone) bubble(r run, l string, last bool) {
	s := p.s
	ls := wrap(l, 16, 240)
	w := 0.0
	for _, x := range ls {
		w = max(w, tw(x, 16, 400))
	}
	w += 24
	h := float64(len(ls))*22 + 14
	x, fill, c := m+40, panel, ink
	if r.mine {
		x, fill, c = pw-m-w, ink, paper
	}
	s.rect(x, p.y, w, h, 18, fill, fill)
	for k, t := range ls {
		s.text(x+12, p.y+10+float64(k)*22, 16, 400, c, "start", t)
	}
	if !r.mine && last {
		cy := p.y + h - 16
		s.f(`<circle cx="%.1f" cy="%.1f" r="16" fill="%s"/>`+"\n",
			m+16, cy, hair)
		s.text(m+16, cy-capH(13)/2, 13, 600, ink, "middle",
			r.who[:1])
	}
	p.gap(h + 2)
}

// bubbleRun is one person's run in Chat A: their name over it when
// it is someone else's.
func (p *phone) bubbleRun(r run) {
	if !r.mine {
		p.s.text(m+52, p.y, 12, 400, dim, "start", r.who)
		p.gap(capH(12) + 6)
	}
	for j, l := range r.lines {
		p.bubble(r, l, j == len(r.lines)-1)
	}
	p.gap(12)
}

var chatA = alt{
	head: "Chat · A",
	name: "Bubbles",
	notes: []string{
		"Others on the left, grey; yours on the right, dark.",
		"A run from one person: name once, face once, 2 px apart.",
		"Times between runs; field and send fixed at the bottom.",
	},
	draw: func(p *phone) {
		chatBar(p)
		p.gap(12)
		p.stamp("Yesterday 20:14")
		for i, r := range talk {
			if i == 3 {
				p.stamp("Today 09:10")
			}
			p.bubbleRun(r)
		}
		p.composer()
	},
}

// plainRun is a run as Chat B draws it: face, name and time once,
// the lines under, a grey band behind your own.
func (p *phone) plainRun(r run, at string) {
	s := p.s
	tx := m + 48
	tw2 := pw - m - tx
	h := capH(15) + 8
	for _, l := range r.lines {
		h += float64(len(wrap(l, 16, tw2))) * 22
	}
	if r.mine {
		s.rect(0, p.y-8, pw, h+16, 0, panel, "none")
	}
	s.rect(m, p.y, 36, 36, rCtl, hair, hair)
	s.text(m+18, p.y+18-capH(14)/2, 14, 600, ink, "middle",
		r.who[:1])
	name := r.who
	if r.mine {
		name = "You"
	}
	s.text(tx, p.y, 15, 700, ink, "start", name)
	s.text(tx+tw(name, 15, 700)+8, p.y, 13, 400, dim, "start", at)
	p.gap(capH(15) + 10)
	for _, l := range r.lines {
		for _, t := range wrap(l, 16, tw2) {
			s.text(tx, p.y, 16, 400, ink, "start", t)
			p.gap(22)
		}
	}
	p.gap(18)
}

var chatB = alt{
	head: "Chat · B",
	name: "Lines with a face, no bubbles",
	notes: []string{
		"Face, name and time once per run; lines under, left.",
		"Your own runs sit on a faint grey band.",
		"Quietest; long messages read like letters.",
	},
	draw: func(p *phone) {
		chatBar(p)
		p.gap(12)
		times := []string{"20:14", "20:16", "20:31", "09:10",
			"09:12"}
		for i, r := range talk {
			if i == 3 {
				p.stamp("Today")
			}
			p.plainRun(r, times[i])
		}
		p.composer()
	},
}
