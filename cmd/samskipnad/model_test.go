package main

import "testing"

// A line taken out of the log leaves a gap, and the next entry still
// gets a number of its own. The Matrix copy knows a message by its
// number: one used twice would never be sent.
func TestLogGap(t *testing.T) {
	first := NewStore()
	if err := seed(first); err != nil {
		t.Fatal(err)
	}
	var entries []Entry
	first.Read(func(_ State, l []Entry) {
		for _, e := range l {
			// Ola's answers: nothing else hangs on them.
			if e.Op != OpRSVP || e.By != "ola" {
				entries = append(entries, e)
			}
		}
	})
	last := entries[len(entries)-1].Seq
	if last == len(entries) {
		t.Fatal("nothing was taken out")
	}
	s := NewStore()
	if err := s.Replay(entries); err != nil {
		t.Fatal(err)
	}
	err := s.Append("ola", OpMessage,
		Message{Group: "maallag", Body: "Hello"})
	if err != nil {
		t.Fatal(err)
	}
	s.Read(func(_ State, l []Entry) {
		if got := l[len(l)-1].Seq; got != last+1 {
			t.Errorf("entry %d after %d", got, last)
		}
	})
}
