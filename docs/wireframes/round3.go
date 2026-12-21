package main

// Sheet 5: the board keeps both views, the agenda (B+C) and the big
// posters (A), with a switch between them.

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

var boardBig = alt{
	head: "Board · A, posters",
	name: "The switch on Posters",
	notes: []string{
		"Posters is A: each poster the full width, whole.",
		"The day heading and the words sit under each.",
		"The phone remembers which view was last used.",
	},
	draw: func(p *phone) {
		boardHead(p, 1)
		p.dayHead("Thursday 24 December")
		p.poster(m, p.y, pw-2*m, 300)
		p.gap(300 + 12)
		p.wallText(m, "18:00", "Language café",
			"Public library, 2nd floor")
		p.foot([]string{"primary"}, "Add the board to my calendar")
	},
}
