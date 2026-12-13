package main

import (
	"strings"
)

// Encoder turns a Frame into the bytes written for one style.
type Encoder interface {
	Encode(fr *Frame) []byte
}

func newEncoder(c Chars, invert bool) (Encoder, error) {
	switch c {
	case CharsASCII:
		return &asciiEncoder{invert: invert}, nil
	case CharsBraille, CharsBlocks:
		return nil, errErr("style %s is not available in this build", c)
	}
	return nil, errErr("unknown style")
}

// shadeRamp runs dark to bright; @ is the densest.
const shadeRamp = ".,:;=+*#%@"

var edgeChars = [5]byte{0, '-', '|', '/', '\\'}

// asciiEncoder draws with the ramp plus -|/\ for edges. Output contains
// only those characters, spaces and newlines, with trailing blanks trimmed.
type asciiEncoder struct {
	invert bool
}

func (e *asciiEncoder) Encode(fr *Frame) []byte {
	var b strings.Builder
	b.Grow(fr.Cols * fr.Rows * 2)
	line := make([]byte, 0, fr.Cols)
	for r := 0; r < fr.Rows; r++ {
		line = line[:0]
		for c := 0; c < fr.Cols; c++ {
			line = append(line, e.cellChar(fr, c, r))
		}
		end := len(line)
		for end > 0 && line[end-1] == ' ' {
			end--
		}
		b.Write(line[:end])
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func (e *asciiEncoder) cellChar(fr *Frame, c, r int) byte {
	x0 := c * 2
	y0 := r * 4
	edge := byte(0)
	var brightSum float32
	var n int
	for dy := 0; dy < 4; dy++ {
		idx := (y0+dy)*fr.SW + x0
		for dx := 0; dx < 2; dx++ {
			i := idx + dx
			if fr.EdgeChar[i] != 0 && edge == 0 {
				edge = fr.EdgeChar[i]
			}
			if fr.Shaded && fr.Face[i] >= 0 {
				brightSum += fr.Bright[i]
				n++
			}
		}
	}
	if edge != 0 {
		return edgeChars[edge]
	}
	if n == 0 {
		return ' '
	}
	avg := float64(brightSum) / float64(n)
	idx := int(avg * 10)
	if idx > 9 {
		idx = 9
	}
	if e.invert {
		idx = 9 - idx
	}
	return shadeRamp[idx]
}
