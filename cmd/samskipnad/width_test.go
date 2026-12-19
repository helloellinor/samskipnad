package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Go lines here are at most 80 columns wide, a tab reaching the next
// multiple of 8. Copies of kjernekraft's code are held to it too.
func TestLinesFit(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if w := columns(line); w > 80 {
				t.Errorf("%s:%d is %d columns wide", f, i+1, w)
			}
		}
	}
}

func columns(line string) int {
	n := 0
	for _, r := range line {
		if r == '\t' {
			n = n/8*8 + 8
			continue
		}
		n++
	}
	return n
}
