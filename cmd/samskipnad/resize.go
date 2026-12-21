package main

// Smaller copies of a picture, with the standard library alone. A
// poster is decoded, turned the way the camera meant (EXIF), shrunk
// by averaging the pixels each new pixel covers, and encoded again.
// Only the pixels survive: where it was taken, the camera, the date
// and any other metadata are left behind with the original, which is
// never kept.

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/draw"
)

// toRGBA copies any picture to RGBA, its corner at 0,0.
func toRGBA(m image.Image) *image.RGBA {
	b := m.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), m, b.Min, draw.Src)
	return out
}

// shrink scales src to w wide, keeping its shape. It never makes a
// picture larger. RGBA is premultiplied, so averaging it is right
// at soft edges too.
func shrink(src *image.RGBA, w int) *image.RGBA {
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	if w >= sw || w < 1 {
		return src
	}
	h := max(1, (sh*w+sw/2)/sw)
	xs, ys := spans(sw, w), spans(sh, h)
	// Across first, into floats, then down.
	tmp := make([]float32, w*sh*4)
	for y := 0; y < sh; y++ {
		row := src.Pix[y*src.Stride:]
		for x, sp := range xs {
			var acc [4]float32
			for k, wt := range sp.w {
				p := row[(sp.from+k)*4:]
				for c := range 4 {
					acc[c] += wt * float32(p[c])
				}
			}
			copy(tmp[(y*w+x)*4:], acc[:])
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y, sp := range ys {
		for x := 0; x < w; x++ {
			var acc [4]float32
			for k, wt := range sp.w {
				p := tmp[((sp.from+k)*w+x)*4:]
				for c := range 4 {
					acc[c] += wt * p[c]
				}
			}
			o := out.Pix[y*out.Stride+x*4:]
			for c := range 4 {
				o[c] = uint8(min(255, max(0, acc[c]+0.5)))
			}
		}
	}
	return out
}

// span is the source pixels one new pixel covers, from from on,
// each with the share of it that falls inside.
type span struct {
	from int
	w    []float32
}

// spans divides n source pixels among m new ones, m < n.
func spans(n, m int) []span {
	out := make([]span, m)
	scale := float64(n) / float64(m)
	for i := range out {
		a, b := float64(i)*scale, float64(i+1)*scale
		from := int(a)
		to := min(n, int(b+0.999999))
		sp := span{from: from}
		for j := from; j < to; j++ {
			lo, hi := max(a, float64(j)), min(b, float64(j+1))
			share := 0.0
			if hi > lo {
				share = (hi - lo) / scale
			}
			sp.w = append(sp.w, float32(share))
		}
		out[i] = sp
	}
	return out
}

// orient turns a picture the way EXIF's Orientation (1 to 8) says
// it should be seen.
func orient(m *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return m
	}
	w, h := m.Rect.Dx(), m.Rect.Dy()
	ow, oh := w, h
	if o >= 5 {
		ow, oh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := 0; y < oh; y++ {
		for x := 0; x < ow; x++ {
			sx, sy := source(o, x, y, w, h)
			s := m.Pix[sy*m.Stride+sx*4:]
			copy(out.Pix[y*out.Stride+x*4:], s[:4])
		}
	}
	return out
}

// source is where pixel x, y of the turned picture comes from in a
// w by h original.
func source(o, x, y, w, h int) (int, int) {
	switch o {
	case 2: // mirrored
		return w - 1 - x, y
	case 3: // upside down
		return w - 1 - x, h - 1 - y
	case 4: // mirrored, upside down
		return x, h - 1 - y
	case 5: // mirrored over the diagonal
		return y, x
	case 6: // a quarter turn clockwise
		return y, h - 1 - x
	case 7: // mirrored over the other diagonal
		return w - 1 - y, h - 1 - x
	case 8: // a quarter turn the other way
		return w - 1 - y, x
	}
	return x, y
}

var exifHead = []byte("Exif\x00\x00")

// exifOrientation reads the Orientation tag from a JPEG's EXIF, or
// gives 1 (as it is) when there is none.
func exifOrientation(jpg []byte) int {
	if !bytes.HasPrefix(jpg, []byte{0xFF, 0xD8}) {
		return 1
	}
	for i := 2; i+4 <= len(jpg); {
		if jpg[i] != 0xFF {
			return 1
		}
		marker := jpg[i+1]
		if marker == 0xDA || marker == 0xD9 { // the pixels begin
			return 1
		}
		n := int(binary.BigEndian.Uint16(jpg[i+2:]))
		end := i + 2 + n
		if n < 2 || end > len(jpg) {
			return 1
		}
		seg := jpg[i+4 : end]
		if marker == 0xE1 && bytes.HasPrefix(seg, exifHead) {
			return tiffOrientation(seg[len(exifHead):])
		}
		i = end
	}
	return 1
}

// tiffOrientation finds tag 0x0112 in the first IFD of EXIF's TIFF.
func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	ifd := int(bo.Uint32(t[4:]))
	if ifd < 8 || ifd+2 > len(t) {
		return 1
	}
	count := int(bo.Uint16(t[ifd:]))
	for k := 0; k < count; k++ {
		e := ifd + 2 + k*12
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:]) == 0x0112 && bo.Uint16(t[e+2:]) == 3 {
			if o := int(bo.Uint16(t[e+8:])); o >= 1 && o <= 8 {
				return o
			}
			return 1
		}
	}
	return 1
}
