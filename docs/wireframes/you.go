package main

// Sheet 2: your own page with its forms, and a group's page as its
// organizer sees it.

const calAddr = "samskipnad…/ical/fl1-KvqJpAtB9…"

var youA = alt{
	head: "You · A",
	name: "Labels over fields",
	notes: []string{
		"Every field has a short label over it, full width.",
		"Each part keeps its own outlined button.",
		"Texts end in the one filled Save; sign out is a word.",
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
		p.gap(ctl + 12)
		p.buttons([]string{"primary"}, "Save")
		p.gap(16)
		p.quiet(m, p.y, "Sign out")
	},
}

var youB = alt{
	head: "You · B",
	name: "A settings list",
	notes: []string{
		"One list of rows, each with its state at the end.",
		"A row opens its own page: one form, one Save.",
		"No forms on this page at all.",
	},
	draw: func(p *phone) {
		p.bar("Week", "You", "")
		p.gap(20)
		s := p.s
		s.f(`<circle cx="%.1f" cy="%.1f" r="28" fill="%s"/>`+"\n",
			m+28, p.y+28, panel)
		s.text(m+28, p.y+28-capH(20)/2, 20, 700, ink, "middle", "O")
		s.text(m+56+16, p.y+28-capH(24)/2, 24, 700, ink, "start",
			"Ola")
		p.gap(56 + 8)
		p.section("Signing in")
		p.group([2]string{"Passkeys", "None"},
			[2]string{"Recovery codes", "None"})
		p.section("Hearing about events")
		p.group([2]string{"Calendar", "Link"},
			[2]string{"Texts", "Matrix only"},
			[2]string{"Matrix", "Not linked"})
		p.section("Children you answer for")
		p.group([2]string{"Aksel", ""}, [2]string{"Emil", ""})
		p.gap(24)
		p.group([2]string{"!Sign out", ""})
	},
}

// select is a field that picks one, with its arrow.
func (p *phone) choose(x, w float64, value string) {
	p.field(x, w, "", value, "")
	p.s.text(x+w-14, p.y-ctl+(ctl-capH(14))/2, 14, 400, dim, "end",
		"▾")
}

var youC = alt{
	head: "You · C",
	name: "Sentences, one field a line",
	notes: []string{
		"Keeps the house's sentence forms; each field on its own line.",
		"Changes save together: one filled button, fixed at the foot.",
		"Single actions are quiet words, flush with the text.",
	},
	draw: func(p *phone) {
		p.bar("Week", "You", "")
		p.h1("Ola")
		p.section("Passkeys")
		p.quiets("Make a passkey")
		p.section("Recovery codes")
		p.quiets("Make codes")
		p.section("Calendar")
		p.quiets("Subscribe", "Copy the address", "New link")
		p.section("Texts")
		p.lines(16, ink, "My mobile number is")
		p.field(m, pw-2*m, "", "", "912 34 567")
		p.gap(10)
		p.lines(16, ink, "and questions come by")
		p.choose(m, pw-2*m, "Matrix only")
		p.gap(10)
		p.lines(16, ink, "Aksel's number is")
		p.field(m, pw-2*m, "", "", "912 34 567")
		y := ph - 34 - ctl - 16
		p.s.rect(0, y-16, pw, ph-y+16, 0, paper, "none")
		p.s.hline(0, y-16, pw)
		p.button("primary", m, y, pw-2*m, "Save changes")
	},
}

func groupTop(p *phone) {
	p.bar("Groups", "", "R")
	p.h1("Example language", "society")
	p.lines(15, dim, "4 people · you run it")
}

var groupA = alt{
	head: "Group · A",
	name: "Tabs, three outlined actions",
	notes: []string{
		"Organizer actions in one row of equal outlined buttons.",
		"Events, chat and people are tabs: one thing at a time.",
		"Settings holds invite, calendar, reminders, board.",
	},
	draw: func(p *phone) {
		groupTop(p)
		p.gap(12)
		k := "secondary"
		p.buttons([]string{k, k, k}, "New event", "Invite",
			"Settings")
		p.gap(20)
		p.seg(m, p.y, pw-2*m, 0, "Events", "Chat", "People")
		p.gap(ctl + 4)
		p.dayRow("Wed", "23", "Annual meeting", "19:00 · 1 coming",
			"")
		p.dayRow("Thu", "24", "Language café", "18:00 · 2 coming",
			"")
		p.dayRow("Thu", "31", "Language café", "18:00", "")
	},
}

var groupB = alt{
	head: "Group · B",
	name: "Everything as rows",
	notes: []string{
		"New event is the + in the bar, the one place it lives.",
		"Running the group is a list with each setting's state.",
		"The chat shows its last line and opens whole.",
	},
	draw: func(p *phone) {
		groupTop(p)
		p.s.text(pw-m-62, 14, 26, 400, ink, "middle", "+")
		p.s.dashed(pw-m-84, 4, ctl, ctl, rCtl)
		p.section("Coming up")
		p.dayRow("Wed", "23", "Annual meeting", "19:00 · 1 coming",
			"")
		p.dayRow("Thu", "24", "Language café", "18:00 · 2 coming",
			"")
		p.gap(8)
		p.row("Chat", "Mari: Not coming to the meeting…", "", true)
		p.row("People", "", "4", true)
		p.section("Running the group")
		p.group([2]string{"Invite link", "Copy"},
			[2]string{"Reminders", "3 days, 1 day"},
			[2]string{"Public board", "On"},
			[2]string{"Calendar link", ""})
	},
}

var groupC = alt{
	head: "Group · C",
	name: "One filled button",
	notes: []string{
		"New event is the screen's one primary, under the name.",
		"Other organizer actions are quiet words in a line.",
		"Chat follows the events on the same page.",
	},
	draw: func(p *phone) {
		groupTop(p)
		p.gap(12)
		p.buttons([]string{"primary"}, "New event")
		p.gap(8)
		p.quiets("Invite", "Board", "Settings")
		p.section("Coming up")
		p.dayRow("Wed", "23", "Annual meeting", "19:00 · 1 coming",
			"")
		p.dayRow("Thu", "24", "Language café", "18:00 · 2 coming",
			"")
		p.section("Chat")
		p.row("Mari", "Not coming to the meeting. Good luck!", "",
			false)
		p.quiets("Open the chat")
	},
}
