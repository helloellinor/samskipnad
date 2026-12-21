// Wireframes for Samskipnad's key screens, at phone width: grey boxes
// and real words, no colour, no effects. They come before any code,
// so the layout of buttons and fields is chosen by looking.
//
//	go run ./docs/wireframes -out .context/wireframes
//
// writes one SVG per sheet; README.md says how to make PNGs.
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"
)

func main() {
	out := flag.String("out", ".", "folder for the SVG sheets")
	flag.Parse()
	sheets := []struct {
		file, title string
		alts        []alt
	}{
		{"1-week-event", "Week and event: answering",
			[]alt{weekA, weekB, weekC, eventA, eventB, eventC}},
		{"2-you-group", "Your page, and a group you run",
			[]alt{youA, youB, youC, groupA, groupB, groupC}},
		{"3-board-chat", "The board, and the chat",
			[]alt{boardA, boardB, boardC, chatA, chatB}},
		{"4-round-two", "Round two: the merges, and the group again",
			[]alt{youAC, boardBC, groupD, groupE, groupF}},
		{"5-board-views", "The board, both views",
			[]alt{boardList, boardGrid}},
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	for _, sh := range sheets {
		p := filepath.Join(*out, sh.file+".svg")
		err := os.WriteFile(p, []byte(sheet(sh.title, sh.alts)), 0o644)
		if err != nil {
			log.Fatal(err)
		}
		log.Print(p)
	}
}
