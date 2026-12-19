package main

// Three made-up groups that have little in common, written as log
// entries so the log shows how they came to be:
//
//	a children's football team   everyone answers; parents for kids
//	a large yoga studio          150 members book a seat in a class
//	a language society           a weekly café anyone may drop in on
//
// Two people cross over: Ola is a football parent and in the language
// society; Nora is a football parent and does yoga. Dates are counted
// from today, so the demo is always about the coming weeks.

import (
	"fmt"
	"time"
)

type step struct {
	by, op string
	v      any
}

func seed(s *Store) error {
	oslo, err := time.LoadLocation("Europe/Oslo")
	if err != nil {
		return err
	}
	today := time.Now().In(oslo)
	// next gives the coming weekday at a time, as a LocalDateTime,
	// which is also the first occurrence's recurrenceId.
	next := func(wd time.Weekday, hhmm string) string {
		d := today.AddDate(0, 0, 1)
		for d.Weekday() != wd {
			d = d.AddDate(0, 0, 1)
		}
		return d.Format("2006-01-02") + "T" + hhmm + ":00"
	}
	var steps []step
	add := func(by, op string, v any) {
		steps = append(steps, step{by, op, v})
	}
	person := func(id, name string, guardians ...string) Person {
		return Person{ID: id, Name: name, Guardians: guardians}
	}
	rsvp := func(ev, rid, who, status string) RSVP {
		return RSVP{Event: ev, RecurrenceID: rid, For: who,
			Status: status}
	}

	// ----- the team -----
	kari := "kari"
	add(kari, OpPerson, person(kari, "Kari (coach)"))
	add(kari, OpGroup, Group{
		ID:          "g12",
		Name:        "Example IL, boys and girls 12",
		Description: "Football. Training on Tuesdays.",
		Organizers:  []string{kari},
		Members:     []string{"emil", "aksel", "sofie", "liv"},
	})
	add(kari, OpPerson, person("ola", "Ola"))
	add(kari, OpPerson, person("nora", "Nora"))
	add(kari, OpPerson, person("emil", "Emil", "ola"))
	add(kari, OpPerson, person("aksel", "Aksel", "ola"))
	add(kari, OpPerson, person("sofie", "Sofie", "nora"))
	add(kari, OpPerson, person("liv", "Liv", "nora"))
	add(kari, OpEvent, Event{
		UID: "match", Group: "g12", Title: "Away match",
		Description:  "Squad of three. First to say yes plays.",
		Start:        next(time.Saturday, "11:00"),
		TimeZone:     "Europe/Oslo",
		Duration:     "PT1H30M",
		Location:     "Example Arena, pitch 2",
		Address:      "Arenaveien 1, Oslo",
		Coordinates:  "geo:59.9139,10.7522",
		Status:       "confirmed",
		Privacy:      "public",
		JoinMode:     JoinInvite,
		MaxAttendees: 3,
	})
	// A weekend away: two nights, and a form for the parents.
	add(kari, OpEvent, Event{
		UID: "camp", Group: "g12", Title: "Training camp",
		Description: "Sleeping bag, boots, a packed lunch for Friday.",
		Start:       next(time.Friday, "17:00"),
		TimeZone:    "Europe/Oslo",
		Duration:    "P1DT22H",
		Location:    "Example Leirskole",
		Coordinates: "geo:60.1,10.6",
		Status:      "confirmed",
		Privacy:     "private",
		JoinMode:    JoinInvite,
		Questions: []Question{
			{"q1", "May we take photos for the club's page?",
				"yesno", "before"},
			{"q2", "Allergies, or anything we should know?",
				"text", "before"},
			{"q3", "Picked up on Sunday by", "text", "during"},
		},
	})
	training := next(time.Tuesday, "17:30")
	add(kari, OpEvent, Event{
		UID: "training", Group: "g12", Title: "Training",
		Start:           training,
		TimeZone:        "Europe/Oslo",
		Duration:        "PT1H15M",
		RecurrenceRules: []RecurrenceRule{weekly(10)},
		Location:        "Example Arena, pitch 1",
		Status:          "confirmed",
		Privacy:         "public",
		JoinMode:        JoinInvite,
	})
	add(kari, OpEvent, Event{
		UID: "party", Group: "g12", Title: "End-of-season party",
		Description: "Pizza. Parents bring a dessert.",
		Start:       next(time.Monday, "18:00"),
		TimeZone:    "Europe/Oslo",
		Duration:    "PT2H",
		Location:    "Clubhouse",
		Status:      "confirmed",
		Privacy:     "private",
		JoinMode:    JoinInvite,
	})
	// Liv is 14 and answers for herself; parents answer for the rest.
	add("liv", OpRSVP, rsvp("match", "", "liv", "accepted"))
	add("ola", OpRSVP, rsvp("match", "", "emil", "accepted"))
	add("nora", OpRSVP, rsvp("match", "", "sofie", "accepted"))
	add("ola", OpRSVP, rsvp("match", "", "aksel", "accepted"))
	add("ola", OpRSVP, rsvp("training", training, "emil", "tentative"))
	add("nora", OpRSVP, rsvp("party", "", "sofie", "accepted"))
	add(kari, OpRequest, PaymentRequest{
		ID: "fee-spring", Group: "g12",
		Title:  "Training fee, spring",
		Amount: 120000, Currency: "NOK",
		For: []string{"emil", "aksel", "sofie", "liv"},
	})
	add(kari, OpSettle, Settle{"fee-spring", "liv", "vipps"})

	// ----- the studio -----
	ingrid := "ingrid"
	crowd := crowdIDs(150)
	add(ingrid, OpPerson, person(ingrid, "Ingrid (studio)"))
	add(ingrid, OpGroup, Group{
		ID:          "studio",
		Name:        "Example Yoga",
		Description: "Twelve classes a week. Bring your own mat.",
		Organizers:  []string{ingrid},
		Members:     append([]string{"nora"}, crowd...),
	})
	for i, id := range crowd {
		add(ingrid, OpPerson, person(id, crowdName(i)))
	}
	class := func(uid, title, start, dur string, seats int) Event {
		return Event{
			UID: uid, Group: "studio", Title: title,
			Start:           start,
			TimeZone:        "Europe/Oslo",
			Duration:        dur,
			RecurrenceRules: []RecurrenceRule{weekly(12)},
			Location:        "Example Yoga, big room",
			Status:          "confirmed",
			Privacy:         "public",
			JoinMode:        JoinRestricted,
			MaxAttendees:    seats,
		}
	}
	vinyasa := next(time.Monday, "07:00")
	yin := next(time.Wednesday, "19:00")
	add(ingrid, OpEvent, class("vinyasa", "Vinyasa", vinyasa, "PT1H", 20))
	add(ingrid, OpEvent, class("yin", "Yin", yin, "PT1H15M", 24))
	add(ingrid, OpEvent, class("beginners", "Beginners",
		next(time.Saturday, "10:00"), "PT1H", 16))
	// Monday morning is popular: 23 bookings for 20 mats.
	add("nora", OpRSVP, rsvp("vinyasa", vinyasa, "nora", "accepted"))
	for _, id := range crowd[:22] {
		add(id, OpRSVP, rsvp("vinyasa", vinyasa, id, "accepted"))
	}
	for _, id := range crowd[30:39] {
		add(id, OpRSVP, rsvp("yin", yin, id, "accepted"))
	}

	// ----- the language society -----
	ragnhild := "ragnhild"
	add(ragnhild, OpPerson, person(ragnhild, "Ragnhild (chair)"))
	add(ragnhild, OpGroup, Group{
		ID:   "maallag",
		Name: "Example language society",
		Description: "Nynorsk conversation, reading, and the odd " +
			"quarrel about spelling.",
		Organizers: []string{ragnhild},
		Members:    []string{ragnhild, "ola", "torleiv", "mari"},
	})
	add(ragnhild, OpPerson, person("torleiv", "Torleiv"))
	add(ragnhild, OpPerson, person("mari", "Mari"))
	cafe := next(time.Thursday, "18:00")
	add(ragnhild, OpEvent, Event{
		UID: "cafe", Group: "maallag", Title: "Language café",
		Description:     "All levels. Drop in, no need to be a member.",
		Start:           cafe,
		TimeZone:        "Europe/Oslo",
		Duration:        "PT2H",
		RecurrenceRules: []RecurrenceRule{weekly(10)},
		Location:        "Public library, 2nd floor",
		Status:          "confirmed",
		Privacy:         "public",
		JoinMode:        JoinFree,
	})
	add(ragnhild, OpEvent, Event{
		UID: "agm", Group: "maallag", Title: "Annual meeting",
		Description: "Accounts, board election, coffee.",
		Start:       next(time.Wednesday, "19:00"),
		TimeZone:    "Europe/Oslo",
		Duration:    "PT1H30M",
		Location:    "Public library, meeting room",
		Status:      "confirmed",
		Privacy:     "private",
		JoinMode:    JoinInvite,
	})
	// A visitor puts himself in and says he is coming.
	add("amir", OpPerson, person("amir", "Amir (visitor)"))
	add("amir", OpRSVP, rsvp("cafe", cafe, "amir", "accepted"))
	add("ola", OpRSVP, rsvp("cafe", cafe, "ola", "accepted"))
	add("torleiv", OpRSVP, rsvp("agm", "", "torleiv", "accepted"))
	add("mari", OpRSVP, rsvp("agm", "", "mari", "declined"))
	add(ragnhild, OpRequest, PaymentRequest{
		ID: "dues", Group: "maallag",
		Title:  "Membership, next year",
		Amount: 30000, Currency: "NOK",
		For: []string{"ola", "torleiv", "mari"},
	})
	add(ragnhild, OpSettle, Settle{"dues", "torleiv", "bank"})

	for i, st := range steps {
		if err := s.Append(st.by, st.op, st.v); err != nil {
			return fmt.Errorf("seed step %d: %w", i+1, err)
		}
	}
	return nil
}

// crowdPrefix marks the generated studio members. The page lists only
// the first of them in "You are", or the dropdown would be 150 long.
const crowdPrefix = "member-"

func crowdIDs(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("%s%03d", crowdPrefix, i+1)
	}
	return ids
}

func crowdName(i int) string {
	first := []string{
		"Ane", "Bjørn", "Camilla", "Daniel", "Eli", "Fatima",
		"Geir", "Hanne", "Ida", "Jonas", "Kristin", "Lars",
		"Maja", "Nils", "Oda", "Per", "Quynh", "Rune", "Siri",
		"Tor", "Unni", "Vegard", "Wenche", "Yusuf", "Zofia",
		"Åse", "Øystein", "Aleksander", "Berit", "Chen",
	}
	return first[i%len(first)] + " " + string("BHLST"[i/len(first)%5]) + "."
}
