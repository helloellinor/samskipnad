package main

// The group (D and E merged), Run the group (F), and the board's two
// views, as tiles.

// ---------- Group: D's week and E's board, as tiles ----------

func groupHead(t *tile) {
	t.headName("Example language", "society")
	t.lines(15, dim, "4 people · you run it")
	if t.wide {
		t.gap(16)
		t.btnsAt(180, []string{pri, sec}, "New event", "Invite")
	}
}

func groupWeek(t *tile) {
	t.title("This week")
	t.day(true, "Wed", "23", "Annual meeting", "19:00", "1 coming")
	t.day(false, "Thu", "24", "Language café", "18:00", "2 coming")
	t.day(false, "Thu", "31", "Language café", "18:00", "")
}

func groupBoard(t *tile) {
	t.title("Board")
	w := (t.w - 12) / 2
	t.p().poster(t.x, t.cy, w, 150)
	t.p().poster(t.x+w+12, t.cy, w, 104)
	t.gap(150 + 12)
	t.quiet("Open the board")
}

func groupChat(t *tile) {
	t.chatTile(talk, []string{"20:14", "20:16", "20:31", "09:10",
		"09:12"}, "Mari: Not coming to the meeting…")
}

func groupPeople(t *tile) {
	t.title("People")
	for i, n := range []string{"Ragnhild (chair)", "Ola", "Torleiv",
		"Mari"} {
		t.row(i == 0, n, "", "", false)
	}
}

// groupRun shows where the settings stand; every row opens F.
func groupRun(t *tile) {
	t.title("Run the group")
	t.row(true, "Invite link", "", "Copy", true)
	t.row(false, "Public board", "", "On", true)
	t.row(false, "Reminders", "", "3 days before", true)
}

var groupBento = screen{
	head: "Group · D+E",
	name: "The week and the board, as two tiles",
	back: "Groups",
	foot: []string{pri, sec, "New event", "Invite"},
	tiles: map[string]func(t *tile){
		"head": groupHead, "week": groupWeek, "board": groupBoard,
		"chat": groupChat, "people": groupPeople, "run": groupRun,
	},
	areas: [3][]string{
		{"head", "week", "chat", "board", "people", "run"},
		{"head head", "week chat", "board chat", "people run"},
		{"head head chat", "week board chat",
			"people run chat"},
	},
	notes: []string{
		"D's week and E's board are two tiles; the chat is a " +
			"row on a phone and the right column when wide.",
		"Phone: New event and Invite are the fixed foot. " +
			"Wider: they end the head tile.",
	},
}

// ---------- F: Run the group ----------

func runHead(t *tile) {
	t.head("Run the group")
	t.lines(15, dim, "Example language society")
	if t.wide {
		t.gap(16)
		t.btnsAt(180, []string{pri}, "Save changes")
	}
}

func runAbout(t *tile) {
	t.title("About")
	t.field("Name", "Example language society", "")
	t.gap(12)
	t.field("What it is", "Nynorsk conversation…", "")
}

func runTaking(t *tile) {
	t.title("How people take part")
	t.seg(2, "Asked", "Book a place", "Anyone")
}

func runInvite(t *tile) {
	t.title("Invite link")
	t.fieldCopy("…/join/x7Kq2…")
}

func runBoard(t *tile) {
	t.title("Public board")
	t.seg(1, "Off", "On")
}

func runReminders(t *tile) {
	t.title("Reminders")
	t.label("Ask again those who have not answered")
	t.choose("3 days before")
	t.gap(12)
	t.label("Remind those coming")
	t.choose("3 hours before")
}

var runBento = screen{
	head: "Group · F",
	name: "Run the group; Save in the head when wide",
	back: "Group",
	foot: []string{pri, "Save changes"},
	tiles: map[string]func(t *tile){
		"head": runHead, "about": runAbout, "taking": runTaking,
		"invite": runInvite, "board": runBoard,
		"reminders": runReminders,
	},
	areas: [3][]string{
		{"head", "about", "taking", "invite", "board",
			"reminders"},
		{"head head", "about taking", "about invite",
			"reminders board"},
		{"head head head", "about taking invite",
			"about reminders board"},
	},
	notes: []string{
		"One form over several tiles; its Save is page-wide, " +
			"so wider it goes in the head tile.",
		"Copy acts at once and stays beside its link.",
	},
}

// ---------- the board ----------

func boardHeadT(t *tile) {
	t.headName("Example language", "society")
	t.lines(15, dim, "Nynorsk conversation, reading, and the odd "+
		"quarrel about spelling.")
	if t.wide {
		t.gap(16)
		t.btnsAt(300, []string{pri}, "Add the board to my calendar")
	}
}

func boardView(on int) func(t *tile) {
	return func(t *tile) {
		t.seg(on, "List", "Posters")
		t.gap(12)
		t.chips("All week", "Thu 24", "Sat 26", "Thu 31")
	}
}

// dayTile is one day of the list view: its name, then its events,
// each a small poster with the words beside it.
func dayTile(name string, evs ...[3]string) func(t *tile) {
	return func(t *tile) {
		t.s.text(t.x, t.cy, 17, 700, ink, "start", name)
		t.gap(capH(17) + 14)
		for i, e := range evs {
			if i > 0 {
				t.gap(12)
			}
			t.agendaRow(e)
		}
	}
}

func (t *tile) agendaRow(e [3]string) {
	t.p().poster(t.x, t.cy, 72, 96)
	x := t.x + 84
	y := t.cy + 4
	t.s.text(x, y, 14, 400, dim, "start", e[0])
	y += capH(14) + 8
	t.s.text(x, y, 17, 700, ink, "start", e[1])
	y += capH(17) + 8
	t.s.text(x, y, 14, 400, dim, "start", e[2])
	t.gap(96)
}

var cafe = [3]string{"18:00", "Language café", "Public library"}

var boardListBento = screen{
	head:  "Board · List (B+C)",
	name:  "Each day a tile",
	visit: true,
	foot:  []string{pri, "Add the board to my calendar"},
	tiles: map[string]func(t *tile){
		"head": boardHeadT, "view": boardView(0),
		"d1": dayTile("Thursday 24 December", cafe),
		"d2": dayTile("Saturday 26 December",
			[3]string{"14:00", "Reading circle", "Café Hjørnet"}),
		"d3": dayTile("Thursday 31 December", cafe),
	},
	areas: [3][]string{
		{"head", "view", "d1", "d2", "d3"},
		{"head head", "view view", "d1 d2", "d3 ."},
		{"head head view", "d1 d2 d3"},
	},
	notes: []string{
		"A day is a tile; days run left to right, then down.",
		"Phone: Subscribe is the fixed foot. Wider: it ends the " +
			"head tile.",
	},
}

// wall is the posters view: posters in their own shapes, as many
// columns as fit at 150 px or more, each poster to the shortest
// column (CSS: rows of 8 px, a row span per poster).
func wall(t *tile) {
	type ev struct {
		h          float64
		when, what string
	}
	evs := []ev{{230, "Thu 18:00", "Language café"},
		{120, "Sat 14:00", "Reading circle"},
		{180, "Thu 18:00", "Language café"},
		{240, "Fri 19:00", "Film night"},
		{150, "Sun 11:00", "Walk by the river"},
		{200, "Thu 18:00", "Language café"}}
	n := max(1, int((t.w+12)/(150+12)))
	cw := (t.w - 12*float64(n-1)) / float64(n)
	col := make([]float64, n)
	for _, e := range evs {
		c := 0
		for i := range col {
			if col[i] < col[c] {
				c = i
			}
		}
		x, y := t.x+float64(c)*(cw+12), t.cy+col[c]
		t.p().poster(x, y, cw, e.h)
		y += e.h + 10
		t.s.text(x, y, 14, 400, dim, "start", e.when)
		t.s.text(x, y+capH(14)+8, 16, 700, ink, "start", e.what)
		col[c] += e.h + 10 + capH(14) + 8 + capH(16) + 20
	}
	hi := 0.0
	for _, c := range col {
		hi = max(hi, c)
	}
	t.gap(hi)
}

var boardPostersBento = screen{
	head:  "Board · Posters (C)",
	name:  "One wall tile; posters in their own sizes",
	visit: true,
	foot:  []string{pri, "Add the board to my calendar"},
	tiles: map[string]func(t *tile){
		"head": boardHeadT, "view": boardView(1), "wall": wall,
	},
	areas: [3][]string{
		{"head", "view", "wall"},
		{"head head", "view view", "wall wall"},
		{"head head view", "wall wall wall"},
	},
	notes: []string{
		"The wall has its own columns: as many as fit at 150 px " +
			"(2 on a phone, 4 at 768, 7 at 1280).",
		"A poster is never cut; its height comes from its own " +
			"shape.",
	},
}
