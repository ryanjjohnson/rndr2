package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateGoldens = flag.Bool("update-golden", false, "rewrite golden files")

const asciiCharset = ".,:;=+*#%@-|/\\ \n"

func renderOpts(cols, rows int, mode Mode, chars Chars, v View, invert bool) *Options {
	o := &Options{
		cols: cols, rows: rows, mode: mode, chars: chars,
		view: v, limits: DefaultLimits(), crease: 30, aspect: 2.0,
	}
	enc, err := newEncoder(chars, invert, "")
	if err != nil {
		panic(err)
	}
	o.encoder = enc
	return o
}

func goldenPath(name string) string { return filepath.Join("testdata", "golden", name) }

func checkGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := goldenPath(name)
	if *updateGoldens {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden %s missing (run: go test -update-golden): %v", name, err)
	}
	if string(want) != string(got) {
		t.Fatalf("golden %s mismatch:\nwant %d bytes\n got %d bytes\nfirst diff at %d",
			name, len(want), len(got), firstDiff(want, got))
	}
}

func firstDiff(a, b []byte) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return i
		}
	}
	if len(a) != len(b) {
		return minLen(len(a), len(b))
	}
	return -1
}

func TestGoldenCrystalASCII(t *testing.T) {
	m := loadTest(t, "crystal.stl", 30)
	checkGolden(t, "crystal_ascii_both_40x16.txt", renderASCII(t, m, 40, 16, ModeBoth, false))
}

func TestGoldenCrystalBraille(t *testing.T) {
	m := loadTest(t, "crystal.stl", 30)
	checkGolden(t, "crystal_braille_both_40x16.txt", renderStyle(t, m, 40, 16, ModeBoth, CharsBraille, View{Zoom: 1}, false))
}

func TestGoldenCrystalBlocks(t *testing.T) {
	m := loadTest(t, "crystal.stl", 30)
	// renderOpts builds the encoder with an empty COLORTERM, so the golden
	// is the 256-colour rendering whatever the test host's environment.
	checkGolden(t, "crystal_blocks_both_40x16.txt", renderStyle(t, m, 40, 16, ModeBoth, CharsBlocks, View{Zoom: 1}, false))
}

func renderASCII(t *testing.T, m *Mesh, cols, rows int, mode Mode, invert bool) []byte {
	t.Helper()
	o := renderOpts(cols, rows, mode, CharsASCII, View{Zoom: 1}, invert)
	fr, err := renderFrame(m, o)
	if err != nil {
		t.Fatal(err)
	}
	return o.encoder.Encode(fr)
}

func TestASCIIOutputCharset(t *testing.T) {
	m := loadTest(t, "crystal.stl", 30)
	for _, mode := range []Mode{ModeBoth, ModeWire, ModeMesh, ModeXray, ModeShade} {
		for _, v := range []View{{Zoom: 1}, {Rx: 33, Ry: 71, Rz: 12, Zoom: 1.3}, {Rx: -90, Zoom: 0.7, PanX: 0.3, PanY: -0.2}} {
			out := renderASCII(t, m, 47, 19, mode, false)
			for i, c := range string(out) {
				if !strings.ContainsRune(asciiCharset, c) {
					t.Fatalf("mode %v view %+v: illegal character %q at %d", mode, v, c, i)
				}
			}
		}
	}
}

func TestASCIIWidthAndTrailingBlanks(t *testing.T) {
	m := loadTest(t, "crystal.stl", 30)
	out := string(renderASCII(t, m, 40, 16, ModeBoth, false))
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 16 {
		t.Fatalf("want 16 lines, got %d", len(lines))
	}
	for i, l := range lines {
		if len(l) > 40 {
			t.Fatalf("line %d wider than frame: %d", i, len(l))
		}
		if strings.TrimRight(l, " \t") != l {
			t.Fatalf("line %d has trailing blanks", i)
		}
	}
}

func TestASCIIBinaryAndAsciiInputsMatch(t *testing.T) {
	a := renderASCII(t, loadTest(t, "crystal.stl", 30), 40, 16, ModeBoth, false)
	b := renderASCII(t, loadTest(t, "crystal_bin.stl", 30), 40, 16, ModeBoth, false)
	if string(a) != string(b) {
		t.Fatal("ASCII and binary STL render differently")
	}
}

func TestInvertChangesShading(t *testing.T) {
	m := loadTest(t, "crystal.stl", 30)
	normal := renderASCII(t, m, 40, 16, ModeShade, false)
	inverted := renderASCII(t, m, 40, 16, ModeShade, true)
	if string(normal) == string(inverted) {
		t.Fatal("--invert changed nothing")
	}
	for _, c := range string(inverted) {
		if !strings.ContainsRune(asciiCharset, c) {
			t.Fatalf("inverted output has illegal character %q", c)
		}
	}
}

// subdivideMesh splits every triangle into four, adding coplanar internal
// edges: the mesh mode draws them, the wire mode does not.
func subdivideMesh(t *testing.T, m *Mesh) *Mesh {
	t.Helper()
	b := newMeshBuilder(len(m.Tris) * 4)
	mid := map[[2]uint32]uint32{}
	midKey := func(a, bb uint32) [2]uint32 {
		if a > bb {
			a, bb = bb, a
		}
		return [2]uint32{a, bb}
	}
	getMid := func(a, bb uint32) uint32 {
		k := midKey(a, bb)
		if v, ok := mid[k]; ok {
			return v
		}
		p := m.Verts[a].add(m.Verts[bb]).scale(0.5)
		v, err := b.addVertex(p)
		if err != nil {
			t.Fatal(err)
		}
		mid[k] = v
		return v
	}
	for _, tri := range m.Tris {
		m01, m12, m02 := getMid(tri[0], tri[1]), getMid(tri[1], tri[2]), getMid(tri[0], tri[2])
		b.addTriangle(tri[0], m01, m02)
		b.addTriangle(m01, tri[1], m12)
		b.addTriangle(m02, m12, tri[2])
		b.addTriangle(m01, m12, m02)
	}
	out, err := b.finish(30)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestModesDiffer(t *testing.T) {
	m := subdivideMesh(t, loadTest(t, "crystal.stl", 30))
	seen := map[Mode]string{}
	for _, mode := range []Mode{ModeBoth, ModeWire, ModeMesh, ModeXray, ModeShade} {
		s := string(renderASCII(t, m, 60, 24, mode, false))
		for other, os := range seen {
			if os == s {
				t.Fatalf("modes %v and %v render identically", other, mode)
			}
		}
		seen[mode] = s
	}
}

func TestFrameSizes(t *testing.T) {
	m := loadTest(t, "crystal.stl", 30)
	for _, size := range [][2]int{{1, 1}, {5, 3}, {200, 50}, {2000, 1000}} {
		o := renderOpts(size[0], size[1], ModeBoth, CharsASCII, View{Zoom: 1}, false)
		fr, err := renderFrame(m, o)
		if err != nil {
			t.Fatalf("%dx%d: %v", size[0], size[1], err)
		}
		out := o.encoder.Encode(fr)
		if fr.Cols != size[0] || fr.Rows != size[1] {
			t.Fatalf("%dx%d rendered as %dx%d", size[0], size[1], fr.Cols, fr.Rows)
		}
		if len(out) == 0 {
			t.Fatalf("%dx%d produced no output", size[0], size[1])
		}
	}
}

func TestRowsAuto(t *testing.T) {
	m := loadTest(t, "crystal.stl", 30)
	o := renderOpts(40, 200, ModeBoth, CharsASCII, View{Zoom: 1}, false)
	o.rowsAuto = true
	fr, err := renderFrame(m, o)
	if err != nil {
		t.Fatal(err)
	}
	out := string(o.encoder.Encode(fr))
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if fr.Rows >= 200 {
		t.Fatalf("rowsAuto did not shrink rows: %d", fr.Rows)
	}
	if fr.Rows < 1 {
		t.Fatal("rowsAuto produced no rows")
	}
	for _, l := range lines {
		if len(l) > 40 {
			t.Fatalf("row wider than frame: %d", len(l))
		}
	}
	t.Logf("rowsAuto gave %d rows", fr.Rows)
}
