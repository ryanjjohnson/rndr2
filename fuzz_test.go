package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// The fuzz targets below cover every way data gets in. Each one fails on a
// panic, on output outside what the style allows, on a frame wider than
// asked for, on a terminal left unrestored, and on a small input being slow.

func fuzzSeeds(paths ...string) [][]byte {
	out := make([][]byte, 0, len(paths))
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			panic(err)
		}
		out = append(out, data)
	}
	return out
}

func allSeeds(f *testing.F, paths ...string) {
	for _, s := range fuzzSeeds(paths...) {
		f.Add(s)
	}
}

// renderCombo renders m at cols x rows in one mode and style.
func renderCombo(m *Mesh, mode Mode, style Chars, cols, rows int) ([]byte, error) {
	enc, err := newEncoder(style, false, "")
	if err != nil {
		return nil, err
	}
	o := &Options{
		cols: cols, rows: rows, mode: mode, chars: style,
		view: View{Zoom: 1}, limits: DefaultLimits(), crease: 30, aspect: 2.0,
		encoder: enc,
	}
	fr, err := renderFrame(m, o)
	if err != nil {
		return nil, err
	}
	if fr.Cols != cols || fr.Rows != rows {
		return nil, fmt.Errorf("frame is %dx%d, asked for %dx%d", fr.Cols, fr.Rows, cols, rows)
	}
	return enc.Encode(fr), nil
}

// checkFrameOutput verifies the invariants a style's output must hold:
// no line wider than the frame, and only characters the style allows.
// Blocks output may carry SGR colour codes; they are stripped before the
// width and character checks, and any other escape sequence is an error.
func checkFrameOutput(style Chars, out []byte, cols int) error {
	for _, line := range strings.Split(string(out), "\n") {
		plain, err := stripSGR(line)
		if err != nil {
			return err
		}
		if w := utf8.RuneCountInString(plain); w > cols {
			return fmt.Errorf("line %d cells wide, frame is %d columns", w, cols)
		}
		for i, c := range plain {
			switch style {
			case CharsASCII:
				if !strings.ContainsRune(asciiCharset, c) {
					return fmt.Errorf("illegal character %q at %d", c, i)
				}
			case CharsBraille:
				// Blank cells are spaces; U+2800 (no dots) never appears.
				if c != ' ' && (c < 0x2801 || c > 0x28FF) {
					return fmt.Errorf("illegal braille character %q at %d", c, i)
				}
			case CharsBlocks:
				if c != ' ' && c != blockTop && c != blockBottom && c != blockFull {
					return fmt.Errorf("illegal block character %q at %d", c, i)
				}
			}
		}
	}
	return nil
}

// stripSGR removes SGR colour sequences (ESC [ ... m) from a line. Any
// other escape sequence is an error: the encoders only ever emit SGR.
func stripSGR(s string) (string, error) {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != 0x1b {
			b.WriteByte(s[i])
			i++
			continue
		}
		if i+1 >= len(s) || s[i+1] != '[' {
			return "", fmt.Errorf("unexpected escape at %d", i)
		}
		j := i + 2
		for j < len(s) && (s[j] == ';' || (s[j] >= '0' && s[j] <= '9')) {
			j++
		}
		if j >= len(s) || s[j] != 'm' {
			return "", fmt.Errorf("malformed escape at %d", i)
		}
		i = j + 1
	}
	return b.String(), nil
}

var allModes = []Mode{ModeBoth, ModeWire, ModeMesh, ModeXray, ModeShade}
var allStyles = []Chars{CharsASCII, CharsBraille, CharsBlocks}

// checkMeshRenders renders m in every mode and every style and checks the
// output.
func checkMeshRenders(t *testing.T, m *Mesh) {
	t.Helper()
	start := time.Now()
	for _, mode := range allModes {
		for _, style := range allStyles {
			out, err := renderCombo(m, mode, style, 40, 16)
			if err != nil {
				t.Errorf("mode %v style %v: %v", mode, style, err)
				continue
			}
			if err := checkFrameOutput(style, out, 40); err != nil {
				t.Errorf("mode %v style %v: %v", mode, style, err)
			}
		}
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("small input took %v to render; something is quadratic", d)
	}
}

func FuzzASCIIStl(f *testing.F) {
	allSeeds(f, "testdata/crystal.stl")
	f.Add([]byte("solid x\nendsolid x\n"))
	f.Add([]byte("solid x\nfacet normal 0 0 1\nouter loop\nvertex 0 0 0\nvertex 1 0 0\nvertex 0 1 0\nendloop\nendfacet\nendsolid x\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := parseASCIIStl(data, DefaultLimits(), 30)
		if err != nil {
			return
		}
		checkMeshRenders(t, m)
	})
}

func FuzzBinaryStl(f *testing.F) {
	allSeeds(f, "testdata/crystal_bin.stl")
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := parseBinarySTL(data, DefaultLimits(), 30)
		if err != nil {
			return
		}
		checkMeshRenders(t, m)
	})
}

func FuzzOBJ(f *testing.F) {
	allSeeds(f, "testdata/crystal.obj")
	f.Add([]byte("v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n"))
	// Regression: a real 39 MB OBJ had every face beyond the 64 KiB
	// detection window; the fallback in decideAndParseSTL must catch it.
	var late strings.Builder
	late.WriteString(strings.Repeat("v 1 2 3\n", 9000))
	late.WriteString("v 0 0 0\nv 1 0 0\nv 0 1 0\nf 9001 9002 9003\n")
	f.Add([]byte(late.String()))
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := parseOBJ(bytes.NewReader(data), "fuzz.obj", DefaultLimits(), 30)
		if err != nil {
			return
		}
		checkMeshRenders(t, m)
	})
}

func Fuzz3MFXML(f *testing.F) {
	allSeeds(f, "testdata/fuzzseed/3dmodel.model")
	f.Add([]byte(tetraModel))
	f.Fuzz(func(t *testing.T, data []byte) {
		part, err := parseModelPart(data, DefaultLimits())
		if err != nil {
			return
		}
		// Whatever parsed must be internally consistent.
		for id, obj := range part.objects {
			for _, tr := range obj.tris {
				for _, vi := range tr {
					if int(vi) >= len(obj.verts) {
						t.Fatalf("object %d: triangle vertex %d out of range", id, vi)
					}
				}
			}
		}
	})
}

func FuzzRawZip(f *testing.F) {
	allSeeds(f, "testdata/crystal.3mf")
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := parse3MF(bytes.NewReader(data), "fuzz.3mf", DefaultLimits(), 30)
		if err != nil {
			return
		}
		checkMeshRenders(t, m)
	})
}

func FuzzTypeDetection(f *testing.F) {
	for _, s := range fuzzSeeds("testdata/crystal.stl", "testdata/crystal.obj", "testdata/crystal.3mf") {
		head := s
		if len(head) > 512 {
			head = head[:512]
		}
		f.Add(head)
	}
	f.Add([]byte(""))
	f.Fuzz(func(t *testing.T, data []byte) {
		got := detectFormat(data)
		switch got {
		case fmtSTLBinary, fmtSTLText, fmtOBJ, fmt3MF:
		default:
			t.Fatalf("detectFormat returned %d", got)
		}
		// The classification must agree with the underlying checks.
		if got == fmtSTLText && !looksASCIIStl(data) {
			t.Fatal("fmtSTLText without ASCII STL markers")
		}
		if got == fmtOBJ && !looksOBJ(data) {
			t.Fatal("fmtOBJ without vertex and face lines")
		}
		if got == fmt3MF && (len(data) < 2 || data[0] != 'P' || data[1] != 'K') {
			t.Fatal("fmt3MF without a zip magic")
		}
		// Detection must be a pure function of the bytes.
		if detectFormat(data) != got {
			t.Fatal("detectFormat is not deterministic")
		}
	})
}

// chunkReader hands out the data in pieces whose sizes come from the data
// itself: deterministic, varied, and hostile to parsers that assume whole
// reads.
type chunkReader struct {
	data []byte
	pos  int
}

func (c *chunkReader) Read(p []byte) (int, error) {
	if c.pos >= len(c.data) {
		return 0, io.EOF
	}
	n := int(c.data[c.pos]%50) + 1
	if rest := len(c.data) - c.pos; n > rest {
		n = rest
	}
	if n > len(p) {
		n = len(p)
	}
	copy(p, c.data[c.pos:c.pos+n])
	c.pos += n
	return n, nil
}

func FuzzStdinPipelined(f *testing.F) {
	allSeeds(f, "testdata/crystal.stl", "testdata/crystal_bin.stl", "testdata/crystal.obj", "testdata/crystal.3mf")
	f.Fuzz(func(t *testing.T, data []byte) {
		// The whole program, twice: once on a plain reader, once on the
		// data arriving in hostile pieces. The results must be identical.
		sysA := newFakeSystem()
		sysA.stdin = bytes.NewReader(data)
		codeA := Run(sysA)

		sysB := newFakeSystem()
		sysB.stdin = &chunkReader{data: data}
		codeB := Run(sysB)

		if codeA != codeB {
			t.Fatalf("chunking changed the exit code: %d vs %d", codeA, codeB)
		}
		if sysA.stdout.String() != sysB.stdout.String() {
			t.Fatal("chunking changed stdout")
		}
		if sysA.stderr.String() != sysB.stderr.String() {
			t.Fatal("chunking changed stderr")
		}
		if codeA == 0 && sysA.stdout.Len() > 0 {
			if err := checkFrameOutput(CharsASCII, sysA.stdout.Bytes(), 80); err != nil {
				t.Errorf("stdout: %v", err)
			}
		}
	})
}

func FuzzArgs(f *testing.F) {
	f.Add([]byte("-p -s 40x16"))
	f.Add([]byte("--help"))
	f.Add([]byte("-V"))
	f.Add([]byte("-i"))
	f.Add([]byte("-s 5x3 -m wire -c ascii"))
	f.Fuzz(func(t *testing.T, data []byte) {
		fields := strings.Fields(string(data))
		if len(fields) > 64 {
			fields = fields[:64]
		}
		sys := newFakeSystem()
		sys.args = fields // sys.Args() excludes the program name
		sys.stdin = bytes.NewReader(mustReadBytes("testdata/crystal.stl"))
		sys.feedKeys("q") // in case the fuzzed arguments ask for interactive
		code := Run(sys)
		if code != 0 && code != 1 && code != 2 {
			t.Fatalf("unexpected exit code %d (args %q)", code, fields)
		}
		for _, r := range sys.stderr.String() {
			if r < 0x20 && r != '\n' {
				t.Fatalf("control character in stderr (args %q)", fields)
			}
		}
		if sys.rawMade != sys.restored {
			t.Fatalf("terminal not restored: made %d, restored %d", sys.rawMade, sys.restored)
		}
		out := sys.stdout.String()
		if sys.rawMade > 0 {
			if !strings.HasSuffix(out, altScreenOff) {
				t.Fatal("alternate screen not left")
			}
			return
		}
		if out == "" || out == usageText || strings.HasPrefix(out, "rndr2 ") {
			return // empty (-o), help, or version: not a frame
		}
		if err := checkFrameOutput(CharsASCII, []byte(out), 2000); err != nil {
			t.Errorf("stdout (args %q): %v", fields, err)
		}
	})
}

func mustReadBytes(path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return data
}

func FuzzKeys(f *testing.F) {
	f.Add([]byte("q"))
	f.Add([]byte("wmsacdriop?rq"))
	f.Add([]byte("\x1b[A\x1b[B\x1b[C\x1b[Dq"))
	f.Add([]byte("\x1b[?1049h garbage \xff\x00q"))
	f.Fuzz(func(t *testing.T, data []byte) {
		sys := newFakeSystem()
		sys.tty = true
		sys.cols = 20 + len(data)%40
		sys.rows = 5 + len(data)%15
		sys.args = []string{"-i"}
		sys.stdin = bytes.NewReader(mustReadBytes("testdata/crystal.stl"))
		sys.feedKeys(string(data))
		sys.feedKeys("q") // every session ends
		code := Run(sys)
		if code != 0 {
			t.Fatalf("exit %d (keys %q)", code, data)
		}
		if sys.rawMade != 1 || sys.restored != 1 {
			t.Fatalf("terminal not restored: made %d, restored %d (keys %q)", sys.rawMade, sys.restored, data)
		}
		out := sys.stdout.String()
		if !strings.HasPrefix(out, altScreenOn) || !strings.HasSuffix(out, altScreenOff) {
			t.Fatalf("alternate screen not managed (keys %q)", data)
		}
	})
}

func FuzzView(f *testing.F) {
	f.Add([]byte{0, 0, 0, 0, 0, 0})
	f.Add([]byte{255, 255, 255, 255, 255, 255})
	f.Add([]byte{128, 64, 32, 16, 8, 1})
	f.Fuzz(func(t *testing.T, data []byte) {
		// Six view numbers derived from the fuzz bytes, always inside the
		// accepted ranges: angles, zoom, pan.
		nums := make([]string, 6)
		for i := 0; i < 6; i++ {
			b := byte(0)
			if len(data) > 0 {
				b = data[i%len(data)]
			}
			switch {
			case i == 3:
				nums[i] = fmt.Sprintf("%.3f", 0.5+float64(b)/128)
			case i >= 4:
				nums[i] = fmt.Sprintf("%.3f", float64(int8(b))/32)
			default:
				nums[i] = fmt.Sprintf("%.2f", float64(b)*1.41-180)
			}
		}
		for _, mode := range allModes {
			for _, style := range allStyles {
				sys := newFakeSystem()
				sys.args = []string{"-s", "40x16", "-m", mode.String(),
					"-c", style.String(), "crystal.stl",
					nums[0], nums[1], nums[2], nums[3], nums[4], nums[5]}
				sys.AddFile("crystal.stl", mustReadBytes("testdata/crystal.stl"))
				code := Run(sys)
				switch {
				case code == 0:
					out := sys.stdout.String()
					lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
					if len(lines) != 16 {
						t.Fatalf("mode %v style %v: %d lines, want 16", mode, style, len(lines))
					}
					if err := checkFrameOutput(style, []byte(out), 40); err != nil {
						t.Errorf("mode %v style %v view %v: %v", mode, style, nums, err)
					}
				default:
					t.Fatalf("mode %v style %v: exit %d: %s", mode, style, code, sys.stderr.String())
				}
			}
		}
	})
}
