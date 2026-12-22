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
		write(*out, sh.file, sheet(sh.title, sh.alts))
	}
	// The picks as tiles, at 390, 768 and 1280 (LAYOUT.md).
	bentos := []struct {
		file, title string
		rows        [][]screen
	}{
		{"6-bento-week-event", "Tiles: the week and an event",
			[][]screen{{weekBento}, {eventBento, chatPage}}},
		{"7-bento-group-you", "Tiles: a group, running it, and you",
			[][]screen{{groupBento}, {runBento}, {youBento}}},
		{"8-bento-board", "Tiles: the board's two views",
			[][]screen{{boardListBento}, {boardPostersBento}}},
	}
	for _, b := range bentos {
		write(*out, b.file, bentoSheet(b.title, b.rows))
	}
}

func write(dir, file, svg string) {
	p := filepath.Join(dir, file+".svg")
	if err := os.WriteFile(p, []byte(svg), 0o644); err != nil {
		log.Fatal(err)
	}
	log.Print(p)
}
