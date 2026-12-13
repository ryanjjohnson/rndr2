package main

import (
	"strings"
	"testing"
)

// renderStyle renders m at cols x rows in one mode and style.
func renderStyle(t *testing.T, m *Mesh, cols, rows int, mode Mode, style Chars, v View, invert bool) []byte {
	t.Helper()
	o := renderOpts(cols, rows, mode, style, v, invert)
	fr, err := renderFrame(m, o)
	if err != nil {
		t.Fatal(err)
	}
	if fr.Cols != cols || fr.Rows != rows {
		t.Fatalf("frame is %dx%d, asked for %dx%d", fr.Cols, fr.Rows, cols, rows)
	}
	return o.encoder.Encode(fr)
}

// brailleViews covers an axis-aligned, a tilted, and an upside-down view.
var brailleViews = []View{
	{Zoom: 1},
	{Rx: 33, Ry: 71, Rz: 12, Zoom: 1.3},
	{Rx: -90, Zoom: 0.7, PanX: 0.3, PanY: -0.2},
}

func TestBrailleOutputContract(t *testing.T) {
	m := loadTest(t, "crystal.stl", 30)
	for _, mode := range allModes {
		for _, v := range brailleViews {
			out := renderStyle(t, m, 40, 16, mode, CharsBraille, v, false)
			if err := checkFrameOutput(CharsBraille, out, 40); err != nil {
				t.Fatalf("mode %v view %+v: %v", mode, v, err)
			}
			lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
			if len(lines) != 16 {
				t.Fatalf("mode %v view %+v: %d lines, want 16", mode, v, len(lines))
			}
		}
	}
}

// TestBrailleDotLayout pins the sample-to-dot mapping to the Unicode
// braille chart: the sample at (col, row) inside a cell must light the dot
// the chart draws at that position (dot n carries the bit 1<<(n-1)):
//
//	1 4
//	2 5
//	3 6
//	7 8
//
// The expectations below are written from the chart, not from the
// encoder's table, so a permuted dotBit fails here.
func TestBrailleDotLayout(t *testing.T) {
	chart := [4][2]byte{
		{0x01, 0x08},
		{0x02, 0x10},
		{0x04, 0x20},
		{0x40, 0x80},
	}
	for dy := 0; dy < 4; dy++ {
		for dx := 0; dx < 2; dx++ {
			fr := &Frame{
				Cols: 1, Rows: 1, SW: 2, SH: 4,
				Face:     make([]int32, 8),
				EdgeChar: make([]uint8, 8),
			}
			for i := range fr.Face {
				fr.Face[i] = -1
			}
			fr.EdgeChar[dy*fr.SW+dx] = 1
			out := []rune(string((&brailleEncoder{}).Encode(fr)))
			want := rune(0x2800) + rune(chart[dy][dx])
			if len(out) != 2 || out[0] != want || out[1] != '\n' {
				t.Errorf("sample (col %d, row %d): got %U, want %U", dx, dy, firstRune(out), want)
			}
		}
	}
}

func firstRune(rs []rune) rune {
	if len(rs) == 0 {
		return 0
	}
	return rs[0]
}

func TestBrailleDrawsDots(t *testing.T) {
	m := loadTest(t, "crystal.stl", 30)
	out := renderStyle(t, m, 40, 16, ModeBoth, CharsBraille, View{Zoom: 1}, false)
	dots := 0
	for _, c := range string(out) {
		if c == 0x2800 {
			t.Fatal("U+2800 (empty braille cell) must never be emitted")
		}
		if c > 0x2800 {
			dots++
		}
	}
	if dots == 0 {
		t.Fatal("no braille dots drawn")
	}
}

func TestBrailleInvertChangesShading(t *testing.T) {
	m := loadTest(t, "crystal.stl", 30)
	normal := renderStyle(t, m, 40, 16, ModeShade, CharsBraille, View{Zoom: 1}, false)
	inverted := renderStyle(t, m, 40, 16, ModeShade, CharsBraille, View{Zoom: 1}, true)
	if string(normal) == string(inverted) {
		t.Fatal("--invert changed nothing")
	}
	if err := checkFrameOutput(CharsBraille, inverted, 40); err != nil {
		t.Fatalf("inverted output: %v", err)
	}
}

func TestBlocksLineOnlyModesHaveNoColour(t *testing.T) {
	m := loadTest(t, "crystal.stl", 30)
	for _, mode := range []Mode{ModeWire, ModeMesh, ModeXray} {
		out := renderStyle(t, m, 40, 16, mode, CharsBlocks, View{Zoom: 1}, false)
		if strings.Contains(string(out), "\x1b") {
			t.Fatalf("mode %v emitted colour codes in a line-only mode", mode)
		}
		if err := checkFrameOutput(CharsBlocks, out, 40); err != nil {
			t.Fatalf("mode %v: %v", mode, err)
		}
	}
}

func TestBlocksShadedModesUseColour(t *testing.T) {
	m := loadTest(t, "crystal.stl", 30)
	for _, mode := range []Mode{ModeBoth, ModeShade} {
		out := renderStyle(t, m, 40, 16, mode, CharsBlocks, View{Zoom: 1}, false)
		if err := checkFrameOutput(CharsBlocks, out, 40); err != nil {
			t.Fatalf("mode %v: %v", mode, err)
		}
		if !strings.Contains(string(out), "\x1b[") {
			t.Fatalf("mode %v: shaded output has no colour codes", mode)
		}
		for i, line := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
			if strings.Contains(line, "\x1b") && !strings.HasSuffix(line, "\x1b[0m") {
				t.Fatalf("mode %v line %d: coloured line does not end with a reset: %q", mode, i, line)
			}
		}
	}
}

func TestBlocksDecide(t *testing.T) {
	e := &blocksEncoder{} // 256-colour palette
	faced := bpixel{on: true, faced: true, bright: 0.5}
	facedDim := bpixel{on: true, faced: true, bright: 0.2}
	facedBright := bpixel{on: true, faced: true, bright: 0.9}
	edgeOnly := bpixel{on: true, edge: true}
	empty := bpixel{}

	lineOnly := &Frame{}
	shaded := &Frame{Shaded: true}

	// Line-only modes: block characters, terminal's own text colour.
	for _, tc := range []struct {
		name    string
		top     bpixel
		bot     bpixel
		wantCh  rune
		wantFg  string
		wantBg  string
		wantTrm bool
	}{
		{"both halves", faced, faced, blockFull, "", "", false},
		{"top only", faced, empty, blockTop, "", "", false},
		{"bottom only", empty, faced, blockBottom, "", "", false},
		{"empty", empty, empty, ' ', "", "", true},
	} {
		got := e.decide(lineOnly, tc.top, tc.bot)
		if got.ch != tc.wantCh || got.fg != tc.wantFg || got.bg != tc.wantBg || got.trim != tc.wantTrm {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc)
		}
	}

	// Shaded modes: greys, and spaces carry the background so fills have
	// no seams.
	same := e.decide(shaded, faced, faced)
	if same.ch != ' ' || same.trim || same.fg != "" || same.bg == "" {
		t.Errorf("same grey: %+v, want space with background", same)
	}
	diff := e.decide(shaded, facedDim, facedBright)
	if diff.ch != blockTop || diff.fg == "" || diff.bg == "" {
		t.Errorf("different greys: %+v, want a block with fg and bg", diff)
	}
	topOnly := e.decide(shaded, faced, empty)
	if topOnly.ch != blockTop || topOnly.fg == "" || topOnly.bg != "" {
		t.Errorf("top only: %+v, want a block with fg only", topOnly)
	}
	botOnly := e.decide(shaded, empty, faced)
	if botOnly.ch != blockBottom || botOnly.fg == "" || botOnly.bg != "" {
		t.Errorf("bottom only: %+v, want a block with fg only", botOnly)
	}
	edgeTop := e.decide(shaded, edgeOnly, empty)
	if edgeTop.ch != blockTop || edgeTop.fg != "" || edgeTop.bg != "" {
		t.Errorf("edge without face: %+v, want a default-coloured block", edgeTop)
	}
	none := e.decide(shaded, empty, empty)
	if none.ch != ' ' || !none.trim || none.fg != "" || none.bg != "" {
		t.Errorf("empty: %+v, want a trimmed space", none)
	}
}

func TestBlocksEdgeDarkensPixel(t *testing.T) {
	palette := &blocksEncoder{}
	plain := palette.colorFor(bpixel{on: true, faced: true, bright: 0.8})
	dark := palette.colorFor(bpixel{on: true, faced: true, bright: 0.8, edge: true})
	if dark.n >= plain.n {
		t.Fatalf("edge did not darken in palette mode: %d then %d", plain.n, dark.n)
	}
	// grey256 is ordered dark to light, so a darker grey is a lower index.

	trueC := &blocksEncoder{colorterm: "truecolor"}
	p2 := trueC.colorFor(bpixel{on: true, faced: true, bright: 0.8})
	d2 := trueC.colorFor(bpixel{on: true, faced: true, bright: 0.8, edge: true})
	if d2.g >= p2.g {
		t.Fatalf("edge did not darken in truecolor mode: %d then %d", p2.g, d2.g)
	}
}

func TestBlocksTrueColorSelection(t *testing.T) {
	for _, ct := range []string{"truecolor", "24bit"} {
		e := &blocksEncoder{colorterm: ct}
		if !e.trueColor() {
			t.Errorf("COLORTERM=%q should select truecolor", ct)
		}
	}
	for _, ct := range []string{"", "yes", "TRUECOLOR", "TrueColor"} {
		e := &blocksEncoder{colorterm: ct}
		if e.trueColor() {
			t.Errorf("COLORTERM=%q should not select truecolor", ct)
		}
	}
}

func TestRunBrailleAndBlocksPrint(t *testing.T) {
	for _, style := range []string{"braille", "blocks"} {
		sys := newFakeSystem()
		sys.args = []string{"-s", "40x16", "-p", "-c", style, "testdata/crystal.stl"}
		sys.AddFile("testdata/crystal.stl", mustRead(t, "testdata/crystal.stl"))
		code, out, errOut := runFake(t, sys)
		if code != 0 {
			t.Fatalf("-c %s: exit %d: %s", style, code, errOut)
		}
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		if len(lines) != 16 {
			t.Fatalf("-c %s: %d lines, want 16", style, len(lines))
		}
		if err := checkFrameOutput(charsForName(t, style), []byte(out), 40); err != nil {
			t.Fatalf("-c %s: %v", style, err)
		}
	}
}

func charsForName(t *testing.T, name string) Chars {
	t.Helper()
	c, ok := parseChars(name)
	if !ok {
		t.Fatalf("unknown style %q", name)
	}
	return c
}

func TestRunBlocksColourByColorterm(t *testing.T) {
	for _, tc := range []struct {
		colorterm string
		palette   bool
	}{
		{"truecolor", false},
		{"24bit", false},
		{"", true},
		{"yes", true},
	} {
		sys := newFakeSystem()
		sys.args = []string{"-s", "40x16", "-p", "-c", "blocks", "testdata/crystal.stl"}
		sys.env["COLORTERM"] = tc.colorterm
		sys.AddFile("testdata/crystal.stl", mustRead(t, "testdata/crystal.stl"))
		code, out, errOut := runFake(t, sys)
		if code != 0 {
			t.Fatalf("COLORTERM=%q: exit %d: %s", tc.colorterm, code, errOut)
		}
		if tc.palette {
			if strings.Contains(out, "38;2;") || strings.Contains(out, "48;2;") {
				t.Fatalf("COLORTERM=%q: output used 24-bit colour", tc.colorterm)
			}
			if !strings.Contains(out, "38;5;") && !strings.Contains(out, "48;5;") {
				t.Fatalf("COLORTERM=%q: output has no palette colour", tc.colorterm)
			}
		} else {
			if strings.Contains(out, "38;5;") || strings.Contains(out, "48;5;") {
				t.Fatalf("COLORTERM=%q: output used the 256-colour palette", tc.colorterm)
			}
			if !strings.Contains(out, "38;2;") && !strings.Contains(out, "48;2;") {
				t.Fatalf("COLORTERM=%q: output has no 24-bit colour", tc.colorterm)
			}
		}
	}
}

func TestParseColorTerm(t *testing.T) {
	sys := newFakeSystem()
	sys.args = []string{"-p", "m.stl"}
	sys.env["COLORTERM"] = "truecolor"
	opts, err := parseArgs(sys)
	if err != nil {
		t.Fatal(err)
	}
	if opts.colorTerm != "truecolor" {
		t.Fatalf("colorTerm = %q, want truecolor", opts.colorTerm)
	}
}

func TestFzfPreviewSize(t *testing.T) {
	// Print mode with the fzf environment set: fzf decides the frame size.
	sys := newFakeSystem()
	sys.args = []string{"-p", "m.stl"}
	sys.env["FZF_PREVIEW_COLUMNS"] = "50"
	sys.env["FZF_PREVIEW_LINES"] = "12"
	opts, err := parseArgs(sys)
	if err != nil {
		t.Fatal(err)
	}
	if opts.cols != 50 || opts.rows != 12 {
		t.Fatalf("fzf size not used: %dx%d", opts.cols, opts.rows)
	}

	// -s beats the fzf environment.
	sys = newFakeSystem()
	sys.args = []string{"-p", "-s", "30x10", "m.stl"}
	sys.env["FZF_PREVIEW_COLUMNS"] = "50"
	sys.env["FZF_PREVIEW_LINES"] = "12"
	opts, err = parseArgs(sys)
	if err != nil {
		t.Fatal(err)
	}
	if opts.cols != 30 || opts.rows != 10 {
		t.Fatalf("-s should beat fzf: %dx%d", opts.cols, opts.rows)
	}

	// Odd or missing fzf values fall back to the terminal.
	for _, env := range []map[string]string{
		{},
		{"FZF_PREVIEW_COLUMNS": "abc", "FZF_PREVIEW_LINES": "12"},
		{"FZF_PREVIEW_COLUMNS": "50"},
		{"FZF_PREVIEW_LINES": "12"},
		{"FZF_PREVIEW_COLUMNS": "0", "FZF_PREVIEW_LINES": "12"},
		{"FZF_PREVIEW_COLUMNS": "999999", "FZF_PREVIEW_LINES": "12"},
		{"FZF_PREVIEW_COLUMNS": "50", "FZF_PREVIEW_LINES": "-3"},
	} {
		sys = newFakeSystem()
		sys.args = []string{"-p", "m.stl"}
		for k, v := range env {
			sys.env[k] = v
		}
		opts, err := parseArgs(sys)
		if err != nil {
			t.Fatal(err)
		}
		if opts.cols != 80 || opts.rows != 24 {
			t.Fatalf("env %v: want terminal fallback 80x24, got %dx%d", env, opts.cols, opts.rows)
		}
	}

	// Interactive mode never consults the fzf environment.
	sys = newFakeSystem()
	sys.tty = true
	sys.args = []string{"m.stl"}
	sys.env["FZF_PREVIEW_COLUMNS"] = "50"
	sys.env["FZF_PREVIEW_LINES"] = "12"
	opts, err = parseArgs(sys)
	if err != nil {
		t.Fatal(err)
	}
	if !opts.interactive {
		t.Fatal("expected interactive mode")
	}
	if opts.cols != 80 || opts.rows != 24 {
		t.Fatalf("interactive should use the terminal: %dx%d", opts.cols, opts.rows)
	}
}
