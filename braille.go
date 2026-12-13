package main

import "strings"

// brailleEncoder draws with U+2801..U+28FF: one dot per 2x4 sample, the
// sample grid is exactly the dot layout of a braille cell. Lines are drawn
// as dots; shading is an ordered (Bayer) dither of face brightness. Blank
// cells are spaces, so the output never contains U+2800.

// dotBit maps a sample offset within the cell (dx 0..1, dy 0..3) to its dot
// in the braille cell:
//
//	1 4
//	2 5
//	3 6
//	7 8
//
// Dot n carries the bit 1<<(n-1); the table places each dot where the
// Unicode chart places it, so a sample's position in the cell is exactly
// the position its dot is drawn.
var dotBit = [4][2]byte{
	{0x01, 0x08}, // dots 1, 4
	{0x02, 0x10}, // dots 2, 5
	{0x04, 0x20}, // dots 3, 6
	{0x40, 0x80}, // dots 7, 8
}

// bayer4 is the 4x4 ordered-dither matrix.
var bayer4 = [4][4]int{
	{0, 8, 2, 10},
	{12, 4, 14, 6},
	{3, 11, 1, 9},
	{15, 7, 13, 5},
}

// shadeThinning keeps bright faces from becoming solid dot fields that drown
// the lines in "both" mode.
const shadeThinning = 0.85

type brailleEncoder struct {
	invert bool
}

func (e *brailleEncoder) Encode(fr *Frame) []byte {
	var b strings.Builder
	b.Grow(fr.Cols * fr.Rows * 4)
	cells := make([]rune, fr.Cols)
	for r := 0; r < fr.Rows; r++ {
		last := -1
		for c := 0; c < fr.Cols; c++ {
			if bits := e.cellBits(fr, c, r); bits == 0 {
				cells[c] = ' '
			} else {
				cells[c] = rune(0x2800) + rune(bits)
				last = c
			}
		}
		for c := 0; c <= last; c++ {
			b.WriteRune(cells[c])
		}
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// cellBits returns the dot pattern for one character cell.
func (e *brailleEncoder) cellBits(fr *Frame, c, r int) byte {
	var bits byte
	for dy := 0; dy < 4; dy++ {
		sy := r*4 + dy
		for dx := 0; dx < 2; dx++ {
			sx := c*2 + dx
			i := sy*fr.SW + sx
			if fr.EdgeChar[i] != 0 {
				bits |= dotBit[dy][dx] // lines are dots, always on
				continue
			}
			if !fr.Shaded || fr.Face[i] < 0 {
				continue
			}
			bright := float64(fr.Bright[i])
			if e.invert {
				bright = 1 - bright
			}
			bright *= shadeThinning
			// Keep shading off the samples next to an edge so lines stay
			// readable in "both" mode.
			if nearEdge(fr, sx, sy) {
				continue
			}
			threshold := (float64(bayer4[sy%4][sx%4]) + 0.5) / 16
			if bright >= threshold {
				bits |= dotBit[dy][dx]
			}
		}
	}
	return bits
}

// nearEdge reports whether a sample or one of its four neighbours carries an
// edge character.
func nearEdge(fr *Frame, sx, sy int) bool {
	for _, d := range [5][2]int{{0, 0}, {1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
		x, y := sx+d[0], sy+d[1]
		if x < 0 || y < 0 || x >= fr.SW || y >= fr.SH {
			continue
		}
		if fr.EdgeChar[y*fr.SW+x] != 0 {
			return true
		}
	}
	return false
}
