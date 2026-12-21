package main

// Sheet 1: the week, and one event with its answer controls. Ola
// answers for two children, Aksel and Emil; that is the hard case.

func weekTop(p *phone) {
	p.bar("", "", "O")
	p.h1("Hi, Ola")
	p.lines(15, dim, "Next is Training, Tue 22 Dec at 17:30.")
}

// answerCard is one event waiting for answers, with a row per
// person. on is each person's answer (-1: none yet).
func answerCard(p *phone, title, sub string, who []string, on []int) {
	p.card(func(x, y, w float64) float64 {
		s := p.s
		s.text(x, y, 17, 700, ink, "start", title)
		y2 := y + capH(17) + 10
		s.text(x, y2, 14, 400, dim, "start", sub)
		y2 += capH(14) + 16
		for i, n := range who {
			p.person(x, y2, w, n, on[i])
			y2 += ctl + 8
		}
		return y2 - 8 - y
	})
}

var weekA = alt{
	head: "Week · A",
	name: "Answer in the card",
	notes: []string{
		"Each person gets a two-way switch inside the event's card.",
		"Nothing filled until an answer is given.",
		"The rest of the week is a plain list under it.",
	},
	draw: func(p *phone) {
		weekTop(p)
		p.section("Waiting for your answer")
		answerCard(p, "Training", "Tue 22 Dec · 17:30 · Example Arena",
			[]string{"Aksel", "Emil"}, []int{-1, 0})
		p.gap(8)
		answerCard(p, "Annual meeting",
			"Wed 23 Dec · 19:00 · Public library",
			[]string{"You"}, []int{-1})
		p.section("Coming up")
		p.dayRow("Thu", "24", "Language café", "18:00 · Library",
			"Coming")
		p.dayRow("Sat", "26", "Away match", "11:00 · Example Arena",
			"Full")
	},
}

var weekB = alt{
	head: "Week · B",
	name: "Rows, answer in a sheet",
	notes: []string{
		"The week is one list; a row says what is missing.",
		"Tapping a row raises a sheet with the switches.",
		"The sheet is the old dock, made a standard sheet.",
	},
	draw: func(p *phone) {
		weekTop(p)
		p.section("This week")
		p.dayRow("Tue", "22", "Training", "17:30 · Aksel, Emil",
			"Answer")
		p.dayRow("Wed", "23", "Annual meeting", "19:00 · You",
			"Answer")
		p.dayRow("Thu", "24", "Language café", "18:00 · You",
			"Coming")
		p.dayRow("Sat", "26", "Away match", "11:00 · Aksel",
			"Full")
		p.sheetFrom(452)
		s := p.s
		s.text(m, p.y, 20, 700, ink, "start", "Training")
		p.y += capH(20) + 10
		p.lines(14, dim, "Tue 22 Dec · 17:30–18:45 · Example Arena")
		p.gap(10)
		p.person(m, p.y, pw-2*m, "Aksel", -1)
		p.gap(ctl + 8)
		p.person(m, p.y, pw-2*m, "Emil", 0)
		p.gap(ctl + 8)
		p.row("Who's coming", "", "2 of 4", true)
		p.row("Open the event", "", "", true)
	},
}

// words is a two-way answer as words: the chosen one carries a tick.
func (p *phone) words(x, y float64, name string, on int) {
	s := p.s
	s.text(x, y+(ctl-capH(15))/2, 15, 400, dim, "start", name)
	wx := x + 64
	for i, l := range []string{"Coming", "Not coming"} {
		if i == on {
			l = "✓ " + l
		}
		wx += p.quiet(wx+10, y, l) + 12
	}
}

var weekC = alt{
	head: "Week · C",
	name: "Quiet words",
	notes: []string{
		"Answers are words, not boxes; a tick marks the one given.",
		"No filled button: nothing here outranks the answers.",
		"Hairlines group; no panels.",
	},
	draw: func(p *phone) {
		weekTop(p)
		p.section("Waiting for your answer")
		for _, e := range []struct {
			t, s string
			who  []string
			on   []int
		}{
			{"Training", "Tue 22 Dec · 17:30 · Example Arena",
				[]string{"Aksel", "Emil"}, []int{-1, 0}},
			{"Annual meeting", "Wed 23 Dec · 19:00 · Library",
				[]string{"You"}, []int{-1}},
		} {
			p.s.text(m, p.y, 17, 700, ink, "start", e.t)
			p.y += capH(17) + 10
			p.lines(14, dim, e.s)
			for i, n := range e.who {
				p.words(m, p.y, n, e.on[i])
				p.gap(ctl)
			}
			p.gap(12)
			p.s.hline(m, p.y, pw-2*m)
			p.gap(16)
		}
		p.section("Coming up")
		p.dayRow("Thu", "24", "Language café", "18:00 · Library",
			"Coming")
		p.dayRow("Sat", "26", "Away match", "11:00 · Example Arena",
			"Full")
	},
}

func eventTop(p *phone) {
	p.bar("Week", "", "")
	p.h1("Training")
	p.lines(15, ink, "Tue 22 Dec, 17:30–18:45")
	p.lines(15, dim, "Example Arena, pitch 1",
		"Example IL, boys and girls 12")
}

var eventA = alt{
	head: "Event · A",
	name: "Switches fixed at the bottom",
	notes: []string{
		"The answer bar stays on screen while you read.",
		"Two outlined buttons for calendar and map, equal width.",
		"Who's coming is a three-way switch over one list.",
	},
	draw: func(p *phone) {
		eventTop(p)
		p.gap(12)
		p.buttons([]string{"secondary", "secondary"},
			"Add to calendar", "Map")
		p.gap(24)
		p.seg(m, p.y, pw-2*m, 0, "Coming 2", "Not coming 0",
			"No answer 2")
		p.gap(ctl + 4)
		p.row("Sofie", "", "", false)
		p.row("Liv", "", "", false)
		p.gap(8)
		p.row("Chat", "", "3 new", true)
		y := ph - 34 - 2*ctl - 8 - 32
		p.s.rect(0, y, pw, ph-y, 0, paper, "none")
		p.s.hline(0, y, pw)
		p.person(m, y+16, pw-2*m, "Aksel", -1)
		p.person(m, y+16+ctl+8, pw-2*m, "Emil", 0)
	},
}

var eventB = alt{
	head: "Event · B",
	name: "Answer on top, the rest as rows",
	notes: []string{
		"Your answers first, in one grey group.",
		"Everything else opens: rows with a ›, no buttons.",
		"Same switch as Week A, so one control everywhere.",
	},
	draw: func(p *phone) {
		eventTop(p)
		p.gap(12)
		p.card(func(x, y, w float64) float64 {
			p.person(x, y, w, "Aksel", -1)
			p.person(x, y+ctl+8, w, "Emil", 0)
			return 2*ctl + 8
		})
		p.gap(8)
		p.row("Who's coming", "", "2 of 4", true)
		p.row("Chat", "", "3 new", true)
		p.row("Map", "", "Example Arena", true)
		p.row("Add to calendar", "", "", true)
		p.row("Example IL, boys and girls 12", "", "", true)
	},
}

var eventC = alt{
	head: "Event · C",
	name: "One filled button",
	notes: []string{
		"One primary at the bottom: Answer. It opens Week B's sheet.",
		"Where things stand shows as chips under the time.",
		"Calendar, map and chat are quiet words.",
	},
	draw: func(p *phone) {
		eventTop(p)
		p.gap(12)
		x := m
		x += p.chip(x, p.y, "Aksel · no answer") + 8
		p.chip(x, p.y, "Emil · coming")
		p.gap(28 + 16)
		p.quiets("Calendar", "Map", "Chat 3")
		p.section("Coming · 2")
		p.row("Sofie", "", "", false)
		p.row("Liv", "", "", false)
		p.section("No answer · 2")
		p.row("Aksel", "", "", false)
		p.row("Emil", "", "", false)
		y := ph - 34 - ctl - 16
		p.s.rect(0, y-16, pw, ph-y+16, 0, paper, "none")
		p.s.hline(0, y-16, pw)
		p.button("primary", m, y, pw-2*m, "Answer for Aksel and Emil")
	},
}
