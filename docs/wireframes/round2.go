package main

// Sheet 4, after the first pick (2026-12-21): Week B and Event A
// stand; You and Board are merges of two picks; the group page is
// drawn again, built from the picked parts.

// title is a page name one size down from h1, so a long group name
// stays on one line.
func (p *phone) title(t string) {
	p.y += 20
	fits(p.name, t, 22, 700, pw-2*m)
	p.s.text(m, p.y, 22, 700, ink, "start", t)
	p.y += capH(22) + 12
}

// foot is a bar fixed to the bottom with one or two buttons.
func (p *phone) foot(kinds []string, labels ...string) {
	y := ph - 34 - ctl - 16
	p.s.rect(0, y-16, pw, ph-y+16, 0, paper, "none")
	p.s.hline(0, y-16, pw)
	keep := p.y
	p.y = y
	p.buttons(kinds, labels...)
	p.y = keep
}

var youAC = alt{
	head: "You · A+C",
	name: "Labelled fields, one Save",
	notes: []string{
		"From A: labels over fields, outlined buttons, the switch.",
		"From C: one Save for the whole page, fixed at the foot.",
		"Sign out ends the page, under Texts.",
	},
	draw: func(p *phone) {
		p.bar("Week", "You", "")
		p.h1("Ola")
		p.section("Passkeys")
		p.buttons([]string{"secondary"}, "Make a passkey")
		p.section("Recovery codes")
		p.buttons([]string{"secondary"}, "Make codes")
		p.section("Calendar")
		p.field(m, pw-2*m, "", calAddr, "")
		p.gap(8)
		p.buttons([]string{"secondary", "secondary"},
			"Subscribe", "New link")
		p.section("Texts")
		p.field(m, pw-2*m, "Your mobile number", "", "912 34 567")
		p.gap(12)
		p.s.text(m, p.y, 13, 400, dim, "start", "Questions come by")
		p.gap(capH(13) + 8)
		p.seg(m, p.y, pw-2*m, 0, "Matrix", "SMS", "Both")
		p.foot([]string{"primary"}, "Save changes")
	},
}

// agenda is Board B's rows: a day, then a small poster with the
// words beside it.
func (p *phone) agenda(days ...[4]string) {
	for _, d := range days {
		p.dayHead(d[0])
		y := p.y
		p.poster(m, y, 72, 96)
		p.y = y + 4
		p.wallText(m+72+12, d[3], d[1], d[2])
		p.y = y + 96
	}
}

// dayChips is Board C's row of days.
func (p *phone) dayChips() {
	p.gap(12)
	x := m
	for _, c := range []string{"All week", "Thu 24", "Sat 26",
		"Thu 31"} {
		x += p.chip(x, p.y, c) + 8
	}
	p.gap(28)
}

var weekDays = [][4]string{
	{"Thursday 24 December", "Language café",
		"Public library, 2nd floor", "18:00"},
	{"Saturday 26 December", "Reading circle", "Café Hjørnet",
		"14:00"},
	{"Thursday 31 December", "Language café",
		"Public library, 2nd floor", "18:00"},
}

var boardBC = alt{
	head: "Board · B+C",
	name: "Agenda, days as chips",
	notes: []string{
		"From B: a row per event, the poster small beside it.",
		"From C: chips pick a day; Subscribe filled at the foot.",
		"Tapping a poster opens the event with it whole.",
	},
	draw: func(p *phone) {
		boardTop(p)
		p.dayChips()
		p.agenda(weekDays...)
		p.foot([]string{"primary"}, "Add the board to my calendar")
	},
}

var groupD = alt{
	head: "Group · D",
	name: "The group's week",
	notes: []string{
		"Week B's rows, for this group only; a row opens the sheet.",
		"Chat, people and settings are rows under the week.",
		"Fixed foot like Event A: New event filled, Invite outlined.",
	},
	draw: func(p *phone) {
		p.bar("Groups", "", "R")
		p.title("Example language society")
		p.lines(15, dim, "4 people · you run it")
		p.section("This week")
		p.dayRow("Wed", "23", "Annual meeting", "19:00", "1 coming")
		p.dayRow("Thu", "24", "Language café", "18:00", "2 coming")
		p.dayRow("Thu", "31", "Language café", "18:00", "")
		p.gap(16)
		p.row("Chat", "", "3 new", true)
		p.row("People", "", "4", true)
		p.row("Run the group", "", "", true)
		p.foot([]string{"primary", "secondary"}, "New event",
			"Invite")
	},
}

var groupE = alt{
	head: "Group · E",
	name: "The board is the page",
	notes: []string{
		"Members see the board (B+C) with two rows over it.",
		"The organizer gets New event, filled, at the foot.",
		"One look for visitors, members and organizer.",
	},
	draw: func(p *phone) {
		p.bar("Groups", "", "R")
		p.title("Example language society")
		p.lines(15, dim, "4 people · you run it")
		p.gap(4)
		p.row("Chat", "", "3 new", true)
		p.row("Run the group", "", "", true)
		p.dayChips()
		p.agenda(weekDays[:2]...)
		p.foot([]string{"primary"}, "New event")
	},
}

var groupF = alt{
	head: "Group · F",
	name: "Run the group (for D or E)",
	notes: []string{
		"What 'Run the group' opens, built like You A+C.",
		"Labels over fields, switches for choices, one Save.",
		"A link to share gets an outlined Copy beside it.",
	},
	draw: func(p *phone) {
		p.bar("Group", "Run the group", "")
		p.section("About")
		p.field(m, pw-2*m, "Name", "Example language society", "")
		p.gap(12)
		p.field(m, pw-2*m, "What it is", "Nynorsk conversation…",
			"")
		p.section("How people take part")
		p.seg(m, p.y, pw-2*m, 2, "Asked", "Book a place", "Anyone")
		p.gap(ctl)
		p.section("Invite link")
		p.field(m, pw-2*m-80, "", "…/join/x7Kq2…", "")
		p.button("secondary", pw-m-72, p.y-ctl, 72, "Copy")
		p.section("Public board")
		p.seg(m, p.y, pw-2*m, 1, "Off", "On")
		p.gap(ctl)
		p.section("Ask again those who have not answered")
		p.choose(m, pw-2*m, "3 days before")
		p.foot([]string{"primary"}, "Save changes")
	},
}
