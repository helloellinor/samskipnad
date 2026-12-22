package main

// The picked screens as tiles. Each screen names its tiles; each
// template says where they sit at 390, 768 and 1280 px. A tile that
// is in no template at a width is not on the page at that width (the
// Answer tile: on a phone the answer is the fixed foot or a sheet).

var sec, pri = "secondary", "primary"

// headName is a long name on one line when the tile is wide enough.
func (t *tile) headName(a, b string) {
	if tw(a+" "+b, 28, 700) < t.w {
		t.head(a + " " + b)
		return
	}
	t.head(a, b)
}

// btnsAt lays buttons of a set width from the left, for wide tiles.
func (t *tile) btnsAt(w float64, kinds []string, labels ...string) {
	for i, l := range labels {
		t.p().button(kinds[i], t.x+float64(i)*(w+8), t.cy, w, l)
	}
	t.cy += ctl
}

func (t *tile) label(s string) {
	t.s.text(t.x, t.cy, 13, 400, dim, "start", s)
	t.cy += capH(13) + 8
}

func (t *tile) chips(cs ...string) {
	x := t.x
	for _, c := range cs {
		x += t.p().chip(x, t.cy, c) + 8
	}
	t.cy += 28
}

// chatTile is Chat B. On a phone it is one row that opens the chat's
// own page; wider, the whole chat, newest at the bottom, the field
// under it.
func (t *tile) chatTile(talk []run, at []string, last string) {
	if !t.wide {
		t.row(true, "Chat", last, "3 new", true)
		return
	}
	t.title("Chat")
	if t.h == 0 {
		t.cy = t.y + minC
		return
	}
	m := &tile{s: &svg{}, w: t.w}
	for i, r := range talk {
		m.run(r, at[i])
	}
	t.cy = max(t.cy, t.y+t.h-ctl-8-m.cy)
	for i, r := range talk {
		t.run(r, at[i])
	}
	t.composer()
}

// ---------- Week B ----------

func weekHead(t *tile) {
	t.head("Hi, Ola")
	t.lines(15, dim, "Next is Training, Tue 22 Dec at 17:30.")
}

func weekList(t *tile) {
	t.title("This week")
	t.day(true, "Tue", "22", "Training", "17:30 · Aksel, Emil",
		"Answer")
	t.day(false, "Wed", "23", "Annual meeting", "19:00 · You",
		"Answer")
	t.day(false, "Thu", "24", "Language café", "18:00 · You",
		"Coming")
	t.day(false, "Sat", "26", "Away match", "11:00 · Aksel", "Full")
}

func weekAnswer(t *tile) {
	t.title("Training")
	t.lines(14, dim, "Tue 22 Dec · 17:30 · Example Arena")
	t.gap(8)
	t.person("Aksel", -1)
	t.gap(8)
	t.person("Emil", 0)
	t.gap(8)
	t.row(false, "Who's coming", "", "2 of 4", true)
	t.row(false, "Open the event", "", "", true)
}

func weekGroups(t *tile) {
	t.title("Your groups")
	t.row(true, "Example IL, boys and girls 12", "4 people", "",
		true)
	t.row(false, "Example language society", "4 people", "", true)
	t.gap(8)
	t.quiet("Start a group")
}

var weekBento = screen{
	head: "Week · B",
	name: "Rows; the answer opens beside them",
	tiles: map[string]func(t *tile){
		"head": weekHead, "week": weekList,
		"answer": weekAnswer, "groups": weekGroups,
	},
	areas: [3][]string{
		{"head", "week", "groups"},
		{"head head", "week answer", "week groups"},
		{"head head head", "week answer groups"},
	},
	notes: []string{
		"Phone: a row raises the answer sheet. Wider: the " +
			"sheet is the Answer tile, for the row picked.",
		"The head tile spans the full width at every size.",
	},
}

// ---------- Event A ----------

var trainingTalk = []run{
	{"Kari", false, []string{"Bring water, it will be warm."}},
	{"Ola", true, []string{"Aksel comes at 17:45, after school."}},
	{"Nora", false, []string{"We can drive two from the school."}},
}

func eventHead(t *tile) {
	t.head("Training")
	t.lines(15, ink, "Tue 22 Dec, 17:30–18:45")
	t.lines(15, dim, "Example IL, boys and girls 12")
	t.gap(12)
	t.btns([]string{sec}, "Add to calendar")
}

func eventAnswer(t *tile) {
	t.title("Your answers")
	t.person("Aksel", -1)
	t.gap(8)
	t.person("Emil", 0)
}

func eventWho(t *tile) {
	t.seg(0, "Coming 2", "Not coming 0", "No answer 2")
	t.gap(4)
	t.row(true, "Sofie", "", "", false)
	t.row(false, "Liv", "", "", false)
}

func eventPlace(t *tile) {
	t.title("Where")
	t.lines(16, ink, "Example Arena, pitch 1")
	t.lines(14, dim, "Storgata 1, Oslo")
	t.gap(12)
	t.btns([]string{sec}, "Map")
}

func eventChat(t *tile) {
	t.chatTile(trainingTalk, []string{"16:02", "16:10", "16:31"},
		"Nora: We can drive two from…")
}

var eventBento = screen{
	head: "Event · A",
	name: "Answers fixed below; beside the head when wide",
	back: "Week",
	foot: []string{"answer"},
	tiles: map[string]func(t *tile){
		"head": eventHead, "answer": eventAnswer, "who": eventWho,
		"place": eventPlace, "chat": eventChat,
	},
	areas: [3][]string{
		{"head", "who", "place", "chat"},
		{"head answer", "who chat", "place chat"},
		{"head answer chat", "who place chat"},
	},
	notes: []string{
		"Phone: the switches are the fixed foot. Wider: they " +
			"are the Answer tile, next to the head.",
		"The chat is a row on a phone and opens its own page; " +
			"wider it is a tile, full height on the right.",
	},
}

// chatPage is Chat B's own page, drawn on a phone only.
var chatPage = screen{
	head:  "Chat · B",
	name:  "Its own page on a phone",
	phone: chatB.draw,
	notes: []string{"Only on a phone."},
}

// ---------- You A+C ----------

func youHead(t *tile) {
	t.p().quiet(t.x+t.w-tw("Sign out", 16, 600), t.y-8, "Sign out")
	t.head("Ola")
	t.lines(15, dim, "No passkey yet.")
}

func youTexts(t *tile) {
	t.title("Texts")
	t.field("Your mobile number", "", "912 34 567")
	t.gap(12)
	t.label("Questions come by")
	t.seg(0, "Matrix", "SMS", "Both")
	t.gap(12)
	t.field("Aksel's mobile number", "", "912 34 567")
	if t.wide {
		t.gap(16)
		t.btns([]string{pri}, "Save changes")
	}
}

func youCalendar(t *tile) {
	t.title("Calendar")
	t.fieldCopy("…/ical/fl1-KvqJ…")
	t.gap(8)
	t.btns([]string{sec, sec}, "Subscribe", "New link")
}

func youPasskeys(t *tile) {
	t.title("Passkeys")
	t.btns([]string{sec}, "Make a passkey")
}

func youCodes(t *tile) {
	t.title("Recovery codes")
	t.lines(15, ink, "None yet.")
	t.gap(4)
	t.btns([]string{sec}, "Make codes")
}

func youChildren(t *tile) {
	t.title("Children you answer for")
	t.row(true, "Aksel", "", "", true)
	t.row(false, "Emil", "", "", true)
}

var youBento = screen{
	head: "You · A+C",
	name: "Labelled fields in tiles; Save in Texts when wide",
	back: "Week",
	foot: []string{pri, "Save changes"},
	tiles: map[string]func(t *tile){
		"head": youHead, "texts": youTexts,
		"calendar": youCalendar, "passkeys": youPasskeys,
		"codes": youCodes, "children": youChildren,
	},
	areas: [3][]string{
		{"head", "texts", "calendar", "passkeys", "codes",
			"children"},
		{"head head", "texts calendar", "texts passkeys",
			"children codes"},
		{"head head head", "texts calendar passkeys",
			"texts children codes"},
	},
	notes: []string{
		"Phone: one Save fixed at the foot. Wider: the Save " +
			"ends Texts, the one tile it saves.",
		"Passkeys, codes and the calendar act at once, so " +
			"they keep their own outlined buttons.",
	},
}
