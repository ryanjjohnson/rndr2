package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	altScreenOn  = "\x1b[?1049h\x1b[?25l"
	altScreenOff = "\x1b[?25h\x1b[?1049l"
	clearLine    = "\x1b[K"
)

// runInteractive drives the viewer until the user quits or input ends. The
// terminal is always restored, on every way out.
func runInteractive(sys System, opts *Options, model *Mesh) int {
	restore, err := sys.MakeRaw()
	if err != nil {
		fmt.Fprintln(sys.Stderr(), "rndr2:", sanitizeForPrint(err.Error()))
		return 1
	}
	defer restore()

	out := sys.Stdout()
	fmt.Fprint(out, altScreenOn)
	// The alternate screen is always left on the way out: quit, EOF,
	// signals, errors and broken output all pass through this defer.
	defer fmt.Fprint(out, altScreenOff)

	view := opts.view
	mode := opts.mode
	chars := opts.chars
	encoder := opts.encoder
	showHelp := false
	notice := ""

	keys := sys.Keys()
	signals := sys.Signals()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()

	cols, rows := opts.cols, opts.rows
	if c, r, ok := sys.TermSize(); ok {
		cols, rows = c, r
	}

redraw:
	for {
		// Keep the frame inside the terminal, leaving two lines for status.
		if cols < 1 {
			cols = 1
		}
		if rows < 3 {
			rows = 3
		}
		frameOpts := *opts
		frameOpts.view = view
		frameOpts.mode = mode
		frameOpts.rowsAuto = false
		frameOpts.cols = cols
		frameOpts.rows = rows - 2

		fr, rerr := renderFrame(model, &frameOpts)
		var b strings.Builder
		b.Grow((frameOpts.rows + 2) * cols * 2)
		b.WriteString("\x1b[H") // cursor home; no escape sequences move elsewhere
		if rerr != nil {
			fmt.Fprintf(&b, "rndr2: %s", sanitizeForPrint(rerr.Error()))
		} else {
			b.Write(encoder.Encode(fr))
		}
		if showHelp {
			b.WriteString(helpText)
		} else {
			b.WriteString(statusLine(mode, chars, view, opts, notice))
			b.WriteString("\r\n")
			b.WriteString(commandLine(opts, view))
		}
		b.WriteString(clearLine)
		if _, werr := out.Write([]byte(b.String())); werr != nil {
			// A broken stdout ends the session; the deferred restore still runs.
			return 1
		}
		notice = ""

		select {
		case chunk, ok := <-keys:
			if !ok {
				return 0
			}
			if handleKeys(chunk, &view, &mode, &chars, &encoder, &showHelp, &notice, sys, opts, model, rows-2) == quit {
				return 0
			}
		case sig := <-signals:
			if sig == winchSignal() {
				if c, r, ok := sys.TermSize(); ok {
					cols, rows = c, r
				}
				continue
			}
			if sig == interruptSignal() {
				return 130
			}
			return 0
		case <-tick.C:
			if c, r, ok := sys.TermSize(); ok && (c != cols || r != rows) {
				cols, rows = c, r
				continue redraw
			}
		}
	}
}

const helpText = `
  w s  tilt        a d  spin       z x  roll    (arrows too)
  W A S D  pan     i o  zoom       m    mode
  c    style       r    reset      p    save frame
  ?    hide help   q    quit
`

func statusLine(mode Mode, chars Chars, v View, opts *Options, notice string) string {
	s := fmt.Sprintf(" %s %s   rx=%s ry=%s rz=%s zoom=%s pan=%s,%s   ? help  q quit",
		mode, chars, fmtNum(v.Rx), fmtNum(v.Ry), fmtNum(v.Rz),
		fmtNum(v.Zoom), fmtNum(v.PanX), fmtNum(v.PanY))
	if notice != "" {
		s = " " + notice
	}
	return "\r\n" + clearToEOL(s, opts.cols) + clearLine
}

func commandLine(opts *Options, v View) string {
	name := "STDIN"
	if opts.hasFile {
		name = opts.file
	}
	cmd := fmt.Sprintf(" rndr2 %s %s %s %s %s %s %s",
		name, fmtNum(v.Rx), fmtNum(v.Ry), fmtNum(v.Rz),
		fmtNum(v.Zoom), fmtNum(v.PanX), fmtNum(v.PanY))
	return clearToEOL(cmd, opts.cols) + clearLine
}

func clearToEOL(s string, cols int) string {
	if cols > 0 && len(s) > cols-1 {
		s = s[:cols-1]
	}
	return s
}

// fmtNum formats a view number without trailing noise.
func fmtNum(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "?"
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}

// keyResult tells the loop what to do after a key chunk.
type keyResult int

const (
	keyContinue keyResult = iota
	quit
)

func handleKeys(chunk []byte, view *View, mode *Mode, chars *Chars, encoder *Encoder,
	showHelp *bool, notice *string, sys System, opts *Options, model *Mesh, frameRows int) keyResult {
	s := string(chunk)
	for i := 0; i < len(s); {
		c := s[i]
		// Escape sequences: arrows and friends.
		if c == 0x1b {
			rest := s[i:]
			switch {
			case strings.HasPrefix(rest, "\x1b[A"):
				*view = tiltView(*view, +5)
				i += 3
				continue
			case strings.HasPrefix(rest, "\x1b[B"):
				*view = tiltView(*view, -5)
				i += 3
				continue
			case strings.HasPrefix(rest, "\x1b[C"):
				*view = spinView(*view, -5)
				i += 3
				continue
			case strings.HasPrefix(rest, "\x1b[D"):
				*view = spinView(*view, +5)
				i += 3
				continue
			default:
				// A lone escape or an unknown sequence: ignore it all.
				return keyContinue
			}
		}
		switch c {
		case 'q', 0x03: // q or Ctrl-C
			return quit
		case 'w':
			*view = tiltView(*view, +5)
		case 's':
			*view = tiltView(*view, -5)
		case 'W':
			view.PanY += 0.1
		case 'S':
			view.PanY -= 0.1
		case 'a':
			*view = spinView(*view, -5)
		case 'd':
			*view = spinView(*view, +5)
		case 'A':
			view.PanX -= 0.1
		case 'D':
			view.PanX += 0.1
		case 'z':
			view.Rz -= 5
		case 'x':
			view.Rz += 5
		case 'i':
			view.Zoom = math.Min(view.Zoom*1.2, 100)
		case 'o':
			view.Zoom = math.Max(view.Zoom/1.2, 0.01)
		case 'r':
			*view = View{Zoom: 1}
		case 'm':
			*mode = nextMode(*mode)
		case 'c':
			next, err := cycleChars(*chars, opts.colorTerm)
			if err == nil {
				*chars = next
				*encoder, err = newEncoder(next, opts.invert, opts.colorTerm)
				if err != nil {
					*notice = err.Error()
				}
			} else {
				*notice = err.Error()
			}
		case 'p':
			*notice = saveFrame(sys, opts, model, *view, frameRows)
		case '?':
			*showHelp = !*showHelp
		}
		i++
	}
	*notice = strings.TrimSpace(*notice)
	return keyContinue
}

func tiltView(v View, d float64) View {
	v.Rx = normalizeAngle(v.Rx + d)
	return v
}

func spinView(v View, d float64) View {
	v.Ry = normalizeAngle(v.Ry + d)
	return v
}

func normalizeAngle(a float64) float64 {
	a = math.Mod(a+180, 360)
	if a < 0 {
		a += 360
	}
	return a - 180
}

func nextMode(m Mode) Mode {
	return Mode((int(m) + 1) % 5)
}

func cycleChars(c Chars, colorterm string) (Chars, error) {
	next := Chars((int(c) + 1) % 3)
	if _, err := newEncoder(next, false, colorterm); err != nil {
		return c, err
	}
	return next, nil
}

// saveFrame writes the current frame to NAME.rndr.txt in the working
// directory (numbered if taken, temp directory if the working directory is
// read-only) and returns a notice with the reproducing command. The saved
// frame is exactly what is on screen: the current view at the current size.
func saveFrame(sys System, opts *Options, model *Mesh, v View, frameRows int) string {
	so := *opts
	so.view = v
	so.rowsAuto = false
	if frameRows >= 1 {
		so.rows = frameRows
	}
	fr, err := renderFrame(model, &so)
	if err != nil {
		return "save failed: " + err.Error()
	}
	data := so.encoder.Encode(fr)

	base := sanitizeFileName(opts.file)
	if !opts.hasFile {
		base = "model"
	}
	dir, _ := sys.Getwd()
	if dir == "" {
		dir = "."
	}
	name := base + ".rndr.txt"
	if !freeName(sys, dir, name) {
		for n := 2; n < 10000; n++ {
			name = fmt.Sprintf("%s-%d.rndr.txt", base, n)
			if freeName(sys, dir, name) {
				break
			}
		}
	}
	full := filepath.Join(dir, name)
	f, err := sys.Create(full)
	if err != nil {
		// Read-only working directory: fall back to the temp directory.
		full = filepath.Join(sys.TempDir(), name)
		if f, err = sys.Create(full); err != nil {
			return "save failed: " + err.Error()
		}
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return "save failed: " + err.Error()
	}
	f.Close()

	cmd := fmt.Sprintf("rndr2 %s %s %s %s %s %s %s", opts.file,
		fmtNum(v.Rx), fmtNum(v.Ry), fmtNum(v.Rz),
		fmtNum(v.Zoom), fmtNum(v.PanX), fmtNum(v.PanY))
	return fmt.Sprintf("saved %s  (%s)", sanitizeForPrint(name), sanitizeForPrint(cmd))
}

func freeName(sys System, dir, name string) bool {
	names, err := sys.ReadDirNames(dir)
	if err != nil {
		return false
	}
	for _, n := range names {
		if n == name {
			return false
		}
	}
	return true
}
