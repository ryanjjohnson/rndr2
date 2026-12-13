package main

import (
	"fmt"
	"strings"
)

// blocksEncoder draws with half-block characters: each character cell is two
// pixels (top and bottom), each pixel averaged from a 2x2 sample block.
//
//   Line-only modes (wire, mesh, xray) use the terminal's own text colour
//   and emit no colour codes at all. Shaded modes use greys: the 256-colour
//   palette's 26 greys, or 24-bit greys when COLORTERM says truecolor. An
//   edge crossing a shaded pixel darkens the face rather than painting the
//   edge black. When both halves of a cell are the same grey, the cell is a
//   space with that background, so fills have no seams. Colour changes are
//   emitted only when they change, and every coloured line ends with a
//   reset. --invert does nothing here.

const (
	blockTop    = '▀' // U+2580
	blockBottom = '▄' // U+2584
	blockFull   = '█' // U+2588
)

// gray256 holds the 256-colour palette's 26 greys, dark to light: 16 is
// black, 232..255 the ramp, 231 white.
var gray256 = [26]int{16, 232, 233, 234, 235, 236, 237, 238, 239, 240,
	241, 242, 243, 244, 245, 246, 247, 248, 249, 250, 251, 252, 253, 254,
	255, 231}

// edgeDarkening is how much darker a shaded pixel gets where an edge crosses
// it. Halving reads as a line without the heaviness of black.
const edgeDarkening = 0.5

type bcolor struct {
	none  bool
	n     int // 256-colour palette index
	g     int // 0..255 grey level, truecolor mode
	trueC bool
}

func (c bcolor) fgParam() string {
	if c.none {
		return ""
	}
	if c.trueC {
		return fmt.Sprintf("38;2;%d;%d;%d", c.g, c.g, c.g)
	}
	return fmt.Sprintf("38;5;%d", c.n)
}

func (c bcolor) bgParam() string {
	if c.none {
		return ""
	}
	if c.trueC {
		return fmt.Sprintf("48;2;%d;%d;%d", c.g, c.g, c.g)
	}
	return fmt.Sprintf("48;5;%d", c.n)
}

// bpixel is one pixel of a cell: a 2x2 sample block.
type bpixel struct {
	on     bool    // anything to draw (face or edge)
	faced  bool    // at least one face sample
	bright float64 // average face brightness
	edge   bool    // an edge crosses this pixel
}

type blocksEncoder struct {
	colorterm string
}

func (e *blocksEncoder) trueColor() bool {
	return e.colorterm == "truecolor" || e.colorterm == "24bit"
}

func (e *blocksEncoder) samplePixel(fr *Frame, sx, sy int) bpixel {
	var p bpixel
	var sum float64
	var n int
	for dy := 0; dy < 2; dy++ {
		for dx := 0; dx < 2; dx++ {
			i := (sy+dy)*fr.SW + sx + dx
			if fr.EdgeChar[i] != 0 {
				p.edge = true
			}
			if fr.Shaded && fr.Face[i] >= 0 {
				sum += float64(fr.Bright[i])
				n++
			}
		}
	}
	p.on = p.edge || n > 0
	p.faced = n > 0
	if n > 0 {
		p.bright = sum / float64(n)
	}
	return p
}

// colorFor maps a pixel to its grey.
func (e *blocksEncoder) colorFor(p bpixel) bcolor {
	if !p.faced {
		return bcolor{none: true}
	}
	b := p.bright
	if p.edge {
		b *= edgeDarkening
	}
	if e.trueColor() {
		g := int(b*255 + 0.5)
		if g < 0 {
			g = 0
		}
		if g > 255 {
			g = 255
		}
		return bcolor{g: g, trueC: true}
	}
	idx := int(b*25 + 0.5)
	if idx < 0 {
		idx = 0
	}
	if idx > 25 {
		idx = 25
	}
	return bcolor{n: gray256[idx]}
}

// cellOut is one decided cell, before colour state is applied.
type cellOut struct {
	ch   rune
	fg   string // SGR body, "" for default
	bg   string
	trim bool // blank with default colours: safe to trim
}

func (e *blocksEncoder) Encode(fr *Frame) []byte {
	var out strings.Builder
	cells := make([]cellOut, fr.Cols)
	for r := 0; r < fr.Rows; r++ {
		last := -1
		for c := 0; c < fr.Cols; c++ {
			top := e.samplePixel(fr, c*2, r*4)
			bot := e.samplePixel(fr, c*2, r*4+2)
			cells[c] = e.decide(fr, top, bot)
			if !cells[c].trim {
				last = c
			}
		}
		var st lineState
		for c := 0; c <= last; c++ {
			st.apply(&out, cells[c].fg, cells[c].bg)
			out.WriteRune(cells[c].ch)
		}
		if st.colored {
			out.WriteString("\x1b[0m")
		}
		out.WriteByte('\n')
	}
	return []byte(out.String())
}

// decide turns two pixels into one character and its colours.
func (e *blocksEncoder) decide(fr *Frame, top, bot bpixel) cellOut {
	if !fr.Shaded {
		// Line-only mode: the terminal's own text colour, no codes.
		switch {
		case top.on && bot.on:
			return cellOut{ch: blockFull}
		case top.on:
			return cellOut{ch: blockTop}
		case bot.on:
			return cellOut{ch: blockBottom}
		default:
			return cellOut{ch: ' ', trim: true}
		}
	}
	tc, bc := e.colorFor(top), e.colorFor(bot)
	switch {
	case top.on && bot.on:
		if tc == bc {
			if tc.none {
				// Both halves default: a plain block character.
				return cellOut{ch: blockFull}
			}
			// Same grey: a space with that background, so the fill has no
			// seams.
			return cellOut{ch: ' ', bg: bc.bgParam()}
		}
		return cellOut{ch: blockTop, fg: tc.fgParam(), bg: bc.bgParam()}
	case top.on:
		return cellOut{ch: blockTop, fg: tc.fgParam()}
	case bot.on:
		return cellOut{ch: blockBottom, fg: bc.fgParam()}
	default:
		return cellOut{ch: ' ', trim: true}
	}
}

// lineState tracks the colour already applied to the current line, so codes
// are written only when something changes.
type lineState struct {
	fg, bg  string
	colored bool
}

func (s *lineState) apply(w *strings.Builder, fg, bg string) {
	if fg != s.fg {
		if fg == "" {
			w.WriteString("\x1b[39m")
		} else {
			w.WriteString("\x1b[" + fg + "m")
		}
		s.fg = fg
		s.colored = true
	}
	if bg != s.bg {
		if bg == "" {
			w.WriteString("\x1b[49m")
		} else {
			w.WriteString("\x1b[" + bg + "m")
		}
		s.bg = bg
		s.colored = true
	}
}
