package main

// A list of people that takes the same room for eight as for eighty.
// Up to eight are names in two columns. More fold into a row of faces
// and a line, "Aksel, Emil, Liv and 45 more", that opens the whole
// list where it stands. The tile is "folk" in product.html; utkast.js
// keeps it open when the page is drawn again.

import (
	"fmt"
	"sort"
	"strings"
)

const (
	fewPeople = 8 // shown by name, nothing folded
	faceCount = 7 // a row of these fits the narrowest tile
	nameCount = 3
)

type folk struct {
	All   []who
	Faces []string // initials; none when nothing is folded
	Words string
}

func folkOf(all []who) folk {
	f := folk{All: all}
	if len(all) <= fewPeople {
		return f
	}
	// Spread over the list: the first seven by name are often all A.
	var names []string
	for i := range faceCount {
		p := all[i*len(all)/faceCount]
		f.Faces = append(f.Faces, initial(p.Name))
		if i < nameCount {
			names = append(names, firstName(p.Name))
		}
	}
	f.Words = fmt.Sprintf("%s and %d more",
		strings.Join(names, ", "), len(all)-nameCount)
	return f
}

// byName sorts people the way one looks for them. A waiting list is
// never sorted: its order is the queue.
func byName(all []who) {
	sort.SliceStable(all, func(i, j int) bool {
		return strings.ToLower(all[i].Name) <
			strings.ToLower(all[j].Name)
	})
}

// oneLine is a name as it is kept: a title's field wraps, but what is
// typed or pasted in it is one line.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
