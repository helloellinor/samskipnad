package main

// Poster copies (resize.go, poster.go): the right widths, the
// pixels averaged, turned as the camera meant, and nothing but the
// pixels kept.

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"strings"
	"testing"
)

func TestSpansShareOut(t *testing.T) {
	for _, c := range [][2]int{{1500, 600}, {7, 3}, {1201, 1200}} {
		total := 0.0
		for _, sp := range spans(c[0], c[1]) {
			sum := 0.0
			for _, w := range sp.w {
				sum += float64(w)
			}
			if sum < 0.999 || sum > 1.001 {
				t.Errorf("%v: a pixel weighs %f", c, sum)
			}
			total += sum
		}
		if int(total+0.5) != c[1] {
			t.Errorf("%v: %f in all", c, total)
		}
	}
}

func TestShrinkAverages(t *testing.T) {
	// Four by two: white, white, black, grey 100.
	m := image.NewRGBA(image.Rect(0, 0, 4, 2))
	for y := range 2 {
		m.Set(0, y, color.White)
		m.Set(1, y, color.White)
		m.Set(2, y, color.Black)
		m.Set(3, y, color.Gray{100})
	}
	s := shrink(m, 2)
	if s.Rect.Dx() != 2 || s.Rect.Dy() != 1 {
		t.Fatalf("size %v", s.Rect)
	}
	if c := s.RGBAAt(0, 0); c.R != 255 || c.A != 255 {
		t.Errorf("left: %v", c)
	}
	if c := s.RGBAAt(1, 0); c.R != 50 || c.A != 255 {
		t.Errorf("right: %v, want 50", c)
	}
	if shrink(m, 9) != m {
		t.Error("made larger")
	}
}

// A phone's photograph, 6000 by 4000, to both widths.
func BenchmarkShrinkPhoto(b *testing.B) {
	m := image.NewRGBA(image.Rect(0, 0, 6000, 4000))
	for b.Loop() {
		shrink(m, 1200)
		shrink(m, 600)
	}
}

func TestOrient(t *testing.T) {
	// Three by two, each pixel its own red.
	m := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for y := range 2 {
		for x := range 3 {
			m.Set(x, y, color.RGBA{uint8(10*y + x), 0, 0, 255})
		}
	}
	red := func(m *image.RGBA, x, y int) int {
		return int(m.RGBAAt(x, y).R)
	}
	for o, want := range map[int][4]int{
		// size, then the new top-left's and top-right's source
		1: {3, 2, 0, 2},
		3: {3, 2, 12, 10},
		6: {2, 3, 10, 0},
		8: {2, 3, 2, 12},
	} {
		r := orient(m, o)
		w := r.Rect.Dx()
		got := [4]int{w, r.Rect.Dy(), red(r, 0, 0), red(r, w-1, 0)}
		if got != want {
			t.Errorf("orientation %d: %v, want %v", o, got, want)
		}
	}
}

// exifJPEG is a 40 by 20 JPEG, red on the left and blue on the
// right, whose EXIF says "turn a quarter clockwise" and holds a
// place.
func exifJPEG() []byte {
	m := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			c := color.RGBA{220, 20, 20, 255}
			if x >= 20 {
				c = color.RGBA{20, 20, 220, 255}
			}
			m.Set(x, y, c)
		}
	}
	var j bytes.Buffer
	jpeg.Encode(&j, m, &jpeg.Options{Quality: 95})
	var t bytes.Buffer
	t.WriteString("MM\x00\x2a")
	binary.Write(&t, binary.BigEndian, uint32(8))
	binary.Write(&t, binary.BigEndian, uint16(1))
	// Orientation, SHORT, one of them, 6.
	binary.Write(&t, binary.BigEndian,
		[]uint16{0x0112, 3, 0, 1, 6, 0})
	binary.Write(&t, binary.BigEndian, uint32(0))
	t.WriteString("GPSLatitude 59.9139 GPSLongitude 10.7522")
	seg := append([]byte("Exif\x00\x00"), t.Bytes()...)
	var out bytes.Buffer
	out.Write([]byte{0xFF, 0xD8, 0xFF, 0xE1})
	binary.Write(&out, binary.BigEndian, uint16(len(seg)+2))
	out.Write(seg)
	out.Write(j.Bytes()[2:])
	return out.Bytes()
}

func TestPosterCopies(t *testing.T) {
	st := newSite(t)
	kari := st.visitor("kari")
	alt := map[string]string{"alt": "Stripes."}

	for _, c := range []struct {
		w, h int
		want [][2]int
	}{
		{1500, 300, [][2]int{{600, 120}, {1200, 240}}},
		{700, 350, [][2]int{{600, 300}, {700, 350}}},
		{1200, 100, [][2]int{{600, 50}, {1200, 100}}},
		{300, 30, [][2]int{{300, 30}}},
	} {
		code, body := kari.sendPoster("match", alt, pngOf(c.w, c.h))
		l := st.links("match")
		var got [][2]int
		for _, x := range l {
			got = append(got, [2]int{x.Width, x.Height})
		}
		n := len(c.want)
		if code != 200 || len(got) != n || got[0] != c.want[0] ||
			got[n-1] != c.want[n-1] {
			t.Errorf("%dx%d: %v, want %v", c.w, c.h, got, c.want)
			continue
		}
		set := `srcset="` + l[0].Href + " 600w, " + l[n-1].Href
		if n > 1 && !strings.Contains(body, set) {
			t.Errorf("%dx%d: no srcset on the page", c.w, c.h)
		}
	}

	// A photograph: turned, still a JPEG, and nothing else kept.
	code, body := kari.sendPoster("match", alt, exifJPEG())
	l := st.links("match")
	if code != 200 || len(l) != 1 {
		t.Fatalf("the photograph: %d %+v\n%s", code, l, body)
	}
	if l[0].Width != 20 || l[0].Height != 40 ||
		l[0].ContentType != "image/jpeg" {
		t.Errorf("the copy: %+v", l[0])
	}
	b, err := os.ReadFile(st.app.files.path(l[0].Href[len("/f/"):]))
	if err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{"Exif", "GPS", "59.9139"} {
		if bytes.Contains(b, []byte(kept)) {
			t.Errorf("the copy still holds %q", kept)
		}
	}
	m, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	// Red went to the top, blue to the bottom.
	top, bottom := m.At(10, 5), m.At(10, 35)
	if r, _, bl, _ := top.RGBA(); r>>8 < 150 || bl>>8 > 100 {
		t.Errorf("the top is %v, want red", top)
	}
	if r, _, bl, _ := bottom.RGBA(); bl>>8 < 150 || r>>8 > 100 {
		t.Errorf("the bottom is %v, want blue", bottom)
	}

	// WebP: said plainly, nothing kept in its place.
	webp := []byte("RIFF\x24\x00\x00\x00WEBPVP8 \x18\x00\x00\x00")
	_, body = kari.sendPoster("match", alt, webp)
	if !strings.Contains(body, "WebP pictures are not taken yet") {
		t.Error("no word about WebP")
	}
	if got := st.links("match"); len(got) != 1 || got[0] != l[0] {
		t.Errorf("WebP changed the poster: %+v", got)
	}
}
