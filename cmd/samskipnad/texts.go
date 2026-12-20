package main

// What Samskipnad says to people on its own, in texts and in Matrix,
// all in one place, so the step that brings English, bokmål and
// Nynorsk has one file to work through. The words a text is answered
// with (JA, NEI, KANSKJE, STOPP, START) are the keywords Norwegian
// SMS services use, and stay as they are in every language.
//
// Dates are written the Norwegian way: day before month, each with
// a dot after it, on a 24-hour clock, in Oslo's time ("Sat 19.12.
// 18:00"). Only the weekday's name is in the text's language.

import (
	"strconv"
	"strings"
	"time"
)

var oslo = func() *time.Location {
	l, err := time.LoadLocation("Europe/Oslo")
	if err != nil {
		return time.UTC
	}
	return l
}()

var (
	weekdays = [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri",
		"Sat"}
	weekdaysLong = [7]string{"Sunday", "Monday", "Tuesday",
		"Wednesday", "Thursday", "Friday", "Saturday"}
)

// dayWords is "Sat 19.12.".
func dayWords(t time.Time) string {
	t = t.In(oslo)
	return weekdays[t.Weekday()] + " " + t.Format("2.1.")
}

// whenShort is "Sat 19.12. 18:00", for a text.
func whenShort(t time.Time) string {
	return dayWords(t) + " " + t.In(oslo).Format("15:04")
}

// whenLong is "Saturday 19.12. at 18:00", for Matrix.
func whenLong(t time.Time) string {
	t = t.In(oslo)
	return weekdaysLong[t.Weekday()] + " " + t.Format("2.1.") +
		" at " + t.Format("15:04")
}

func andList(ss []string) string {
	if len(ss) < 2 {
		return strings.Join(ss, "")
	}
	return strings.Join(ss[:len(ss)-1], ", ") + " and " + ss[len(ss)-1]
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// ---------- texts ----------

func textConsent(byName, whose string) string {
	return byName + " asked for " + whose + " about club events " +
		"from Samskipnad to this number. Reply JA to agree, or " +
		"STOPP to never be asked again."
}

func textConsentWhose(child string) string {
	if child == "" {
		return "texts"
	}
	return "texts for " + child
}

const (
	textStopped = "No more texts from Samskipnad to this number. " +
		"Reply START to have them again."
	textStarted = "Texts from Samskipnad are on. Reply STOPP any " +
		"time to stop them."
	textNothingOpen = "There is nothing to answer just now."
)

func textCodeClosed(code string) string {
	return code + " has nothing to answer now."
}

// textWhichOne: two events are open, and the answer named neither.
func textWhichOne(status string, codes []string) string {
	return "Which one? Put the code after it: " +
		strings.ToUpper(answerKeyword(status)) + " " + codes[0] +
		". Open now: " + strings.Join(codes, ", ") + "."
}

// answerKeyword is the word for a status, as a text says it.
func answerKeyword(status string) string {
	switch status {
	case "declined":
		return "nei"
	case "tentative":
		return "kanskje"
	}
	return "ja"
}

func textNotTaken(why string) string {
	return "Not taken: " + why + "."
}

// textTaken says back what was written down: "OK: Emil, coming to
// Training, Tue 22.12." booked: a place at a booking.
func textTaken(names []string, status string, booked bool,
	title string, start time.Time) string {
	word := map[string]string{"accepted": "coming to",
		"declined":  "not coming to",
		"tentative": "maybe coming to"}[status]
	if booked {
		word = "booked for"
	}
	return "OK: " + andList(names) + ", " + word + " " + title +
		", " + dayWords(start) + "."
}

// textWaiting is a name with its place on the waiting list.
func textWaiting(name string, n int) string {
	return name + " (waiting list, " + strconv.Itoa(n) + ")"
}

// jobText is what the scheduler texts, short enough for one SMS:
// what, when, where, for whom, and how to answer. names are the
// people it is about besides the one it goes to; self says it is
// about them too. place and title are cut when it is too long.
func jobText(kind, mode string, title, place string, start time.Time,
	names []string, self bool, code string) string {
	if self && len(names) > 0 {
		names = append([]string{"you"}, names...)
	}
	who := andList(names)
	var lead, tail string
	switch kind {
	case jobRemind:
		lead = "Reminder: "
		tail = upperFirst(who) + " " + isAre(names) + " coming."
		if who == "" {
			tail = "You are coming."
		}
		if mode == JoinRestricted {
			tail = strings.Replace(tail, "coming",
				"booked", 1)
		}
		tail += " Not after all? Reply NEI " + code + "."
	default:
		if kind == jobNudge {
			lead = "No answer yet: "
		}
		tail = "Coming? Reply JA, NEI or KANSKJE " + code + "."
		switch mode {
		case JoinRestricted:
			tail = "Book? Reply JA " + code + ", or NEI " + code +
				" to give your place back."
		case JoinFree:
			tail = "Coming? Reply JA or NEI " + code + "."
		}
		if who != "" {
			tail = upperFirst(who) + ": " +
				strings.ToLower(tail[:1]) + tail[1:]
		}
	}
	t := []rune(title)
	text := func() string {
		s := lead + string(t) + ", " + whenShort(start)
		if place != "" {
			s += ", " + place
		}
		return s + ". " + tail
	}
	// Too long for one text: the place goes, then the title is cut.
	if smsParts(text()) > 1 {
		place = ""
	}
	for smsParts(text()) > 1 && len(t) > 12 {
		t = append(t[:len(t)-5:len(t)-5], '…')
	}
	return text()
}

func isAre(names []string) string {
	if len(names) == 1 && names[0] != "you" {
		return "is"
	}
	return "are"
}

// ---------- Matrix ----------

// question is what the bot asks in an event's room, in words any
// client shows.
func question(o Occurrence) string {
	when := o.Event.Title + ", " + whenLong(o.Start) + "."
	switch o.Event.JoinMode {
	case JoinRestricted:
		return when + " Reply yes to this to book a place, or no " +
			"to give yours back. Or react 👍 or 👎."
	case JoinFree:
		return when + " Coming? Reply yes or no to this, " +
			"or react 👍 or 👎."
	}
	return when + " Coming? Reply yes, no or maybe to this, or " +
		"react 👍, 👎 or 🤔. For a child, add their name " +
		"after it."
}

// dmText is a nudge or a reminder from the bot, in a person's own
// room with it. names are whom it is about besides them; self: them
// too. place is the event's place and address, either may be "".
func dmText(kind, mode, title, place string, start time.Time,
	names []string, self bool) string {
	what := title + ", " + whenLong(start)
	if place != "" {
		what += ", " + place
	}
	what += "."
	all := names
	if self {
		all = append([]string{"you"}, names...)
	}
	if kind == jobRemind {
		who := "You are"
		if len(all) > 0 {
			who = upperFirst(andList(all)) + " " + isAre(all)
		}
		word := "coming"
		if mode == JoinRestricted {
			word = "booked"
		}
		return "Reminder: " + what + " " + who + " " + word +
			". Not after all? Reply no to this."
	}
	whose := ""
	if len(names) > 0 {
		whose = " for " + andList(names)
		if self {
			whose = " from you or" + whose
		}
	}
	return "No answer yet" + whose + ": " + what +
		" Coming? Reply yes, no or maybe to this, or react 👍, 👎 " +
		"or 🤔. For a child, add their name after it."
}

// codeText is a Matrix linking code (link.go).
func codeText(code string) string {
	return "Your Samskipnad code is " + code + ". Type it on the " +
		"page where you asked for it. If you did not ask, ignore " +
		"this: nothing happens without the code."
}
