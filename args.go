package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Mode is what is drawn.
type Mode int

const (
	ModeBoth  Mode = iota // shaded + edges
	ModeWire              // edges, hidden lines removed
	ModeMesh              // every triangle edge
	ModeXray              // see-through mesh: every edge, no depth test
	ModeShade             // shading only
)

func (m Mode) String() string {
	switch m {
	case ModeBoth:
		return "both"
	case ModeWire:
		return "wire"
	case ModeMesh:
		return "mesh"
	case ModeXray:
		return "xray"
	case ModeShade:
		return "shade"
	}
	return "?"
}

func parseMode(s string) (Mode, bool) {
	switch s {
	case "both":
		return ModeBoth, true
	case "wire":
		return ModeWire, true
	case "mesh":
		return ModeMesh, true
	case "xray":
		return ModeXray, true
	case "shade":
		return ModeShade, true
	}
	return 0, false
}

// Chars is the character style used to draw the frame.
type Chars int

const (
	CharsASCII Chars = iota
	CharsBraille
	CharsBlocks
)

func (c Chars) String() string {
	switch c {
	case CharsASCII:
		return "ascii"
	case CharsBraille:
		return "braille"
	case CharsBlocks:
		return "blocks"
	}
	return "?"
}

func parseChars(s string) (Chars, bool) {
	switch s {
	case "ascii":
		return CharsASCII, true
	case "braille":
		return CharsBraille, true
	case "blocks":
		return CharsBlocks, true
	}
	return 0, false
}

// View is the camera: degrees of tilt (X), spin (Y), roll (Z), a zoom
// factor and a pan in units of the model's radius.
type View struct {
	Rx, Ry, Rz float64
	Zoom       float64
	PanX, PanY float64
}

// Options is everything the rest of the program needs to know.
type Options struct {
	file        string // model file; "" means stdin
	hasFile     bool
	view        View
	hasView     bool
	print       bool // -p was given
	userInt     bool // -i was given
	interactive bool

	cols, rows int
	rowsAuto   bool // -s COLS: rows follow the model

	mode  Mode
	chars Chars

	outFile string

	crease    float64
	aspect    float64
	invert    bool
	colorTerm string // COLORTERM: "truecolor", "24bit", or ""

	maxTri int
	limits Limits

	showVersion bool
	showHelp    bool

	encoder Encoder
}

const usageText = `usage: rndr2 FILE                          interactive viewer
       rndr2 FILE RX RY RZ [ZOOM [PANX PANY]]   print one frame to stdout
       ... | rndr2 [RX RY RZ ...]          read the model from stdin

  FILE       an .stl, .obj or .3mf model. With no FILE (or -) the model is read from
             stdin and its type is detected from the data.
  RX RY RZ   tilt, spin, roll: degrees about the screen axes (X right, Y up, Z toward you),
             applied Z first, then Y, then X. 0 0 0 is the front view with model Z up.
  ZOOM       1.0 fits the whole model in the frame
  PANX PANY  shift, in units of the model's radius

options:
  -p, --print          print one frame of the default view instead of going interactive
  -i, --interactive    go interactive even when a view is given
  -s, --size COLSxROWS frame size (default: the terminal, or 80x24)
             COLS      just a width: as many rows as the model needs, no blank rows
  -m, --mode MODE      both (shaded + edges, default), wire (edges, hidden lines removed),
                       mesh (every triangle), xray (see-through mesh), shade
  -c, --chars STYLE    what to draw with: ascii (default, works everywhere),
                       braille (2x4 dots per character: 8x the detail, still plain text),
                       blocks (2 grey pixels per character; needs a colour terminal)
  -o, --out FILE       write the frame to FILE instead of stdout
      --crease DEG     angle at which an edge counts as a feature edge (default 30)
      --aspect N       height/width of a character cell (default 2.0)
      --invert         reverse the shading, for dark-on-light output (ascii and braille;
                       blocks looks the same on any background)
      --max-triangles N  refuse models with more triangles than this (default 5000000);
                       this is what bounds memory: about 300 bytes per triangle
  -V, --version        print the version
  --                   everything after this is a FILE or a number, never an option

interactive keys:
  w s       tilt            a d   spin           z x   roll   (arrows work too)
  W A S D   pan             i o   zoom in / out
  m         cycle mode      c     cycle ascii / braille / blocks
  r         reset view
  p         save the frame to FILE.rndr.txt in the current directory
  ?         key help        q     quit
`

// usageError marks errors that should print the usage text and exit 2.
type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

func isUsageError(err error) bool {
	_, ok := err.(*usageError)
	return ok
}

func usageErrf(format string, args ...any) error {
	return &usageError{msg: fmt.Sprintf(format, args...)}
}

// parseArgs implements the command line contract in usageText.
func parseArgs(sys System) (*Options, error) {
	opts := &Options{
		mode:   ModeBoth,
		chars:  CharsASCII,
		crease: 30,
		aspect: 2.0,
		limits: DefaultLimits(),
		view:   View{Zoom: 1},
	}
	args := sys.Args()
	onlyPositional := false
	pos := []string{} // FILE or numbers, in order

	for i := 0; i < len(args); i++ {
		a := args[i]
		if onlyPositional {
			pos = append(pos, a)
			continue
		}
		if a == "--" {
			onlyPositional = true
			continue
		}
		if a == "-h" || a == "--help" {
			opts.showHelp = true
			continue
		}
		if len(a) > 1 && a[0] == '-' {
			// An option (or something that looks like one).
			name := a
			value := ""
			hasValue := false
			if j := strings.IndexByte(a, '='); j >= 0 {
				name, value, hasValue = a[:j], a[j+1:], true
			}
			needValue := func() (string, error) {
				if hasValue {
					return value, nil
				}
				if i+1 >= len(args) {
					return "", usageErrf("option %s needs a value", a)
				}
				i++
				return args[i], nil
			}
			switch name {
			case "-p", "--print":
				opts.print = true
			case "-i", "--interactive":
				opts.userInt = true
			case "-V", "--version":
				opts.showVersion = true
			case "-s", "--size":
				v, err := needValue()
				if err != nil {
					return nil, err
				}
				c, r, auto, err := parseSize(v)
				if err != nil {
					return nil, err
				}
				opts.cols, opts.rows, opts.rowsAuto = c, r, auto
			case "-m", "--mode":
				v, err := needValue()
				if err != nil {
					return nil, err
				}
				m, ok := parseMode(v)
				if !ok {
					return nil, usageErrf("unknown mode %q (want both, wire, mesh, xray, shade)", sanitizeForPrint(v))
				}
				opts.mode = m
			case "-c", "--chars":
				v, err := needValue()
				if err != nil {
					return nil, err
				}
				c, ok := parseChars(v)
				if !ok {
					return nil, usageErrf("unknown style %q (want ascii, braille, blocks)", sanitizeForPrint(v))
				}
				opts.chars = c
			case "-o", "--out":
				v, err := needValue()
				if err != nil {
					return nil, err
				}
				if v == "" {
					return nil, usageErrf("option -o needs a file name")
				}
				opts.outFile = v
			case "--crease":
				v, err := needValue()
				if err != nil {
					return nil, err
				}
				f, err := parseNumber(v)
				if err != nil {
					return nil, usageErrf("--crease: %v", err)
				}
				if !(f >= 0 && f <= 180) {
					return nil, usageErrf("--crease must be between 0 and 180 degrees")
				}
				opts.crease = f
			case "--aspect":
				v, err := needValue()
				if err != nil {
					return nil, err
				}
				f, err := parseNumber(v)
				if err != nil {
					return nil, usageErrf("--aspect: %v", err)
				}
				if !(f > 0 && f <= 10) {
					return nil, usageErrf("--aspect must be between 0 (exclusive) and 10")
				}
				opts.aspect = f
			case "--invert":
				opts.invert = true
			case "--max-triangles":
				v, err := needValue()
				if err != nil {
					return nil, err
				}
				n, err := strconv.Atoi(v)
				if err != nil || n < 1 || n > 100_000_000 {
					return nil, usageErrf("--max-triangles must be a number between 1 and 100000000")
				}
				opts.maxTri = n
			default:
				// Not a known option. Could be a negative number.
				if _, cerr := parseNumber(a); cerr == nil && len(a) > 1 {
					pos = append(pos, a)
					continue
				}
				return nil, usageErrf("unknown option %q (try --help)", sanitizeForPrint(a))
			}
			continue
		}
		pos = append(pos, a)
	}

	// Positional arguments: an optional FILE followed by up to six numbers
	// (RX RY RZ ZOOM PANX PANY). A token that parses as a number is never a
	// file name; use -- to force one.
	nView := 0
	for _, p := range pos {
		if !opts.hasFile {
			if _, err := parseNumber(p); err != nil || p == "" {
				opts.hasFile = p != "" && p != "-"
				if opts.hasFile {
					opts.file = p
				}
				continue
			}
		}
		if nView >= 6 {
			return nil, usageErrf("too many numbers: expected RX RY RZ [ZOOM [PANX PANY]]")
		}
		f, err := parseNumber(p)
		if err != nil {
			return nil, usageErrf("expected a number, got %q", sanitizeForPrint(p))
		}
		switch nView {
		case 0:
			opts.view.Rx = f
		case 1:
			opts.view.Ry = f
		case 2:
			opts.view.Rz = f
		case 3:
			opts.view.Zoom = f
		case 4:
			opts.view.PanX = f
		case 5:
			opts.view.PanY = f
		}
		nView++
		opts.hasView = true
	}

	if opts.maxTri > 0 {
		opts.limits.MaxTriangles = opts.maxTri
	}

	if opts.print && opts.userInt {
		return nil, usageErrf("cannot combine -p and -i")
	}

	// Decide interactive vs print.
	if opts.userInt {
		opts.interactive = true
	} else if opts.print || opts.hasView {
		opts.interactive = false
	} else {
		opts.interactive = sys.IsTTY()
	}
	if opts.interactive && opts.outFile != "" {
		return nil, usageErrf("-o needs print mode (give -p or view numbers)")
	}

	// Frame size. Precedence: -s, then the fzf preview environment (print
	// mode only), then the terminal, then 80x24.
	if opts.cols == 0 {
		c, r, ok := 0, 0, false
		if !opts.interactive {
			c, r, ok = fzfPreviewSize(sys, opts.limits)
		}
		if !ok {
			c, r, ok = sys.TermSize()
			if !ok || c <= 0 || r <= 0 {
				ok, c, r = false, 0, 0
			}
		}
		if !ok {
			c, r = 80, 24
		}
		opts.cols, opts.rows = c, r
		opts.rowsAuto = false
	}
	if opts.rowsAuto {
		// Rows will follow the model; start from a generous placeholder.
		opts.rows = 200
	}
	if opts.cols < 1 || opts.cols > opts.limits.MaxFrameCols ||
		opts.rows < 1 || opts.rows > opts.limits.MaxFrameRows {
		return nil, usageErrf("frame size out of range (1..%d x 1..%d)",
			opts.limits.MaxFrameCols, opts.limits.MaxFrameRows)
	}

	// Range-check view numbers.
	if opts.hasView {
		for _, ang := range []float64{opts.view.Rx, opts.view.Ry, opts.view.Rz} {
			if math.IsNaN(ang) || math.IsInf(ang, 0) || math.Abs(ang) > 1e6 {
				return nil, usageErrf("angles must be finite and within a million degrees")
			}
		}
		if !(opts.view.Zoom > 0 && opts.view.Zoom <= 100) {
			return nil, usageErrf("zoom must be greater than 0 and at most 100")
		}
		if math.Abs(opts.view.PanX) > 100 || math.Abs(opts.view.PanY) > 100 {
			return nil, usageErrf("pan must be within +/-100 model radii")
		}
	}

	opts.colorTerm = sys.Env("COLORTERM")

	enc, err := newEncoder(opts.chars, opts.invert, opts.colorTerm)
	if err != nil {
		return nil, err
	}
	opts.encoder = enc
	return opts, nil
}

// fzfPreviewSize reads the frame size fzf advertises for its previews. Only
// values inside the frame limits count; anything else is ignored so a stale
// or odd environment cannot break the preview.
func fzfPreviewSize(sys System, lim Limits) (cols, rows int, ok bool) {
	c, err := strconv.Atoi(sys.Env("FZF_PREVIEW_COLUMNS"))
	if err != nil || c < 1 || c > lim.MaxFrameCols {
		return 0, 0, false
	}
	r, err := strconv.Atoi(sys.Env("FZF_PREVIEW_LINES"))
	if err != nil || r < 1 || r > lim.MaxFrameRows {
		return 0, 0, false
	}
	return c, r, true
}

func parseNumber(s string) (float64, error) {
	if s == "" {
		return 0, errErr("empty number")
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, errErr("not a number: %q", s)
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, errErr("not a finite number: %q", s)
	}
	return f, nil
}

// parseSize parses "COLSxROWS" or "COLS".
func parseSize(s string) (cols, rows int, auto bool, err error) {
	if x := strings.IndexByte(s, 'x'); x >= 0 {
		c, e1 := strconv.Atoi(s[:x])
		r, e2 := strconv.Atoi(s[x+1:])
		if e1 != nil || e2 != nil {
			return 0, 0, false, usageErrf("bad size %q (want COLSxROWS)", sanitizeForPrint(s))
		}
		if c < 1 || c > 2000 || r < 1 || r > 1000 {
			return 0, 0, false, usageErrf("size out of range (1..2000 x 1..1000)")
		}
		return c, r, false, nil
	}
	c, e := strconv.Atoi(s)
	if e != nil || c < 1 || c > 2000 {
		return 0, 0, false, usageErrf("bad size %q (want COLS or COLSxROWS)", sanitizeForPrint(s))
	}
	return c, 0, true, nil
}
