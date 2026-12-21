package main

// Sheet 5: the board keeps both views, the agenda (B+C) and the grid
// of posters in their own sizes (C), with a switch between them.

// boardHead is the board's top with the view switch and the days.
func boardHead(p *phone, on int) {
	boardTop(p)
	p.gap(8)
	p.seg(m, p.y, pw-2*m, on, "List", "Posters")
	p.gap(ctl)
	p.dayChips()
}

var boardList = alt{
	head: "Board · B+C, list",
	name: "The switch on List",
	notes: []string{
		"A switch under the name: List or Posters.",
		"List is B+C: a row per event, the poster small.",
		"Chips and the filled Subscribe stay in both views.",
	},
	draw: func(p *phone) {
		boardHead(p, 0)
		p.agenda(weekDays[:2]...)
		p.foot([]string{"primary"}, "Add the board to my calendar")
	},
}

// tile is one poster in the grid, its own height, the words under.
func (p *phone) tile(x, y, w, h float64, when, what, where string) {
	p.poster(x, y, w, h)
	p.y = y + h + 10
	p.wallText(x, when, what, where)
}

var boardGrid = alt{
	head: "Board · C, posters",
	name: "The switch on Posters",
	notes: []string{
		"Posters is C: two a row, each in its own shape.",
		"Tall and wide posters keep their sizes; nothing is cut.",
		"The phone remembers which view was last used.",
	},
	draw: func(p *phone) {
		boardHead(p, 1)
		p.gap(16)
		cw := (pw - 2*m - 12) / 2
		x2 := m + cw + 12
		y := p.y
		p.tile(m, y, cw, 230, "Thu 18:00", "Language café",
			"Library")
		p.tile(x2, y, cw, 120, "Sat 14:00", "Reading circle",
			"Café Hjørnet")
		p.tile(x2, p.y+20, cw, 140, "Thu 18:00", "Language café",
			"Library")
		p.foot([]string{"primary"}, "Add the board to my calendar")
	},
}
