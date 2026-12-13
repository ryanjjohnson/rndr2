package main

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

// repeatReader produces the same string forever: the endless input stream.
type repeatReader struct {
	s    string
	sent int
}

func (r *repeatReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = r.s[r.sent%len(r.s)]
		r.sent++
	}
	return len(p), nil
}

// TestAttackOversizedTag: one XML tag beyond the cap is refused, both at the
// scanner and through the whole 3MF path.
func TestAttackOversizedTag(t *testing.T) {
	big := "<" + strings.Repeat("a", 70*1024) + "/>"
	sc := newXMLScanner([]byte(big), 64<<10, 1<<20)
	if _, err := sc.Next(); err == nil {
		t.Fatal("expected the tag cap to refuse a 70KB tag")
	}
	// Through the full path: a vertex tag padded past the cap.
	model := strings.Replace(tetraModel, `<vertex x="1" y="0" z="0"/>`,
		`<vertex x="1" y="0" z="0" `+strings.Repeat("pad=1 ", 15000)+`/>`, 1)
	_, err := parse3MFBytesForTest(t, build3MFZip(map[string]string{
		"_rels/.rels":      relsXML,
		"3D/3dmodel.model": model,
	}), DefaultLimits())
	if err == nil {
		t.Fatal("expected oversized tag to be refused through the 3MF path")
	}
}

// TestAttackOversizedText: one text run beyond the cap is refused.
func TestAttackOversizedText(t *testing.T) {
	big := "<model>" + strings.Repeat("x", 2<<20) + "</model>"
	sc := newXMLScanner([]byte(big), 64<<10, 1<<20)
	for {
		tok, err := sc.Next()
		if err != nil {
			break // the text cap fires here
		}
		if tok.kind == tokEOF {
			t.Fatal("expected the text cap to refuse a 2MB text run")
		}
	}
}

// TestAttackEntitiesNotExpanded: without a DTD there is nothing to expand;
// an entity reference stays literal and is refused by the field parsers,
// proving no expansion happens. An internal DTD is refused outright.
func TestAttackEntitiesNotExpanded(t *testing.T) {
	model := strings.Replace(tetraModel, `x="1" y="0" z="0"`,
		`x="&quot;1&quot;" y="0" z="0"`, 1)
	_, err := parse3MFBytesForTest(t, build3MFZip(map[string]string{
		"_rels/.rels":      relsXML,
		"3D/3dmodel.model": model,
	}), DefaultLimits())
	if err == nil {
		t.Fatal("expected an entity reference to be refused, not expanded")
	}
	dtd := `<!DOCTYPE model [<!ENTITY e "1">]>` + tetraModel
	_, err = parse3MFBytesForTest(t, build3MFZip(map[string]string{
		"_rels/.rels":      relsXML,
		"3D/3dmodel.model": dtd,
	}), DefaultLimits())
	if err == nil || !strings.Contains(err.Error(), "DTD") {
		t.Fatalf("expected DTD refusal, got %v", err)
	}
}

// TestAttackHashFlooding: the weld table is keyed with a per-run random
// seed, so file data cannot engineer collisions; a large adversarial-looking
// vertex set still welds correctly and without slowdown.
func TestAttackHashFlooding(t *testing.T) {
	m1 := newWeldMap(16)
	m2 := newWeldMap(16)
	if m1.seed == m2.seed {
		t.Fatal("weld maps share a seed; an attacker could engineer collisions")
	}
	b := newMeshBuilder(0)
	const n = 100_000
	for i := 0; i < n; i++ {
		// Coordinates that differ mostly in the last byte: exactly what a
		// weak trailing-byte-mixed hash would struggle with.
		v := Vec3{X: float64(i), Y: float64(i & 0xff), Z: float64(i >> 8)}
		idx, err := b.addVertex(v)
		if err != nil {
			t.Fatal(err)
		}
		if idx != uint32(i) {
			t.Fatalf("vertex %d welded to %d", i, idx)
		}
		again, err := b.addVertex(v)
		if err != nil {
			t.Fatal(err)
		}
		if again != uint32(i) {
			t.Fatalf("re-add of vertex %d welded to %d", i, again)
		}
	}
	if len(b.m.Verts) != n {
		t.Fatalf("want %d vertices, got %d", n, len(b.m.Verts))
	}
}

// TestWeldMapRebuildKeepsEveryKey is the deterministic sibling of
// TestAttackHashFlooding. That one draws a random seed per run and only
// failed on unlucky ones; this rebuilds a seeded map over enough keys that
// home-slot collisions are certain and checks every key afterwards, so a
// weld lost in a rebuild fails on the first seed. The rebuild used to write
// each key into its home slot without probing, so two keys sharing a home
// slot overwrote each other and the earlier key disappeared.
func TestWeldMapRebuildKeepsEveryKey(t *testing.T) {
	const n = 4096
	for seed := uint64(1); seed <= 64; seed++ {
		m := newWeldMap(0)
		m.seed = seed
		keys := make([][24]byte, n)
		for i := 0; i < n; i++ {
			binary.LittleEndian.PutUint64(keys[i][:], uint64(i))
			got, added := m.addOrGet(keys[i][:], uint32(i))
			if !added || got != uint32(i) {
				t.Fatalf("seed %d: fresh key %d: added=%v got=%d", seed, i, added, got)
			}
		}
		for i := 0; i < n; i++ {
			got, added := m.addOrGet(keys[i][:], 0xDEAD)
			if added || got != uint32(i) {
				t.Fatalf("seed %d: key %d lost in a rebuild (added=%v got=%d)", seed, i, added, got)
			}
		}
	}
}

// TestAttackOverdraw: triangles covering the whole frame, thousands of them;
// the raster budget bounds the work and the frame still encodes.
func TestAttackOverdraw(t *testing.T) {
	lim := DefaultLimits()
	lim.RasterBudget = 100_000
	b := newMeshBuilder(0)
	for i := 0; i < 10_000; i++ {
		z := float64(i)
		a, err := b.addVertex(Vec3{X: -1e6, Y: -1e6, Z: z})
		if err != nil {
			t.Fatal(err)
		}
		c, err := b.addVertex(Vec3{X: 1e6, Y: -1e6, Z: z})
		if err != nil {
			t.Fatal(err)
		}
		d, err := b.addVertex(Vec3{X: 0, Y: 1e6, Z: z})
		if err != nil {
			t.Fatal(err)
		}
		b.addTriangle(a, c, d)
	}
	m, err := b.finish(30)
	if err != nil {
		t.Fatal(err)
	}
	o := renderOpts(40, 16, ModeBoth, CharsASCII, View{Zoom: 1}, false)
	o.limits = lim
	fr, err := renderFrame(m, o)
	if err != nil {
		t.Fatal(err)
	}
	if !fr.Truncated {
		t.Fatal("expected the raster budget to truncate the frame")
	}
	out := o.encoder.Encode(fr)
	if len(out) == 0 {
		t.Fatal("truncated frame produced no output")
	}
	for _, c := range string(out) {
		if !strings.ContainsRune(asciiCharset, c) {
			t.Fatalf("illegal character %q in truncated output", c)
		}
	}
}

// TestAttackAllZeroInput: /dev/zero style input is refused, not parsed.
func TestAttackAllZeroInput(t *testing.T) {
	_, err := parseSTL(bytes.NewReader(make([]byte, 84)), "zero.stl", DefaultLimits(), 30)
	if err == nil {
		t.Fatal("expected all-zero input to be refused")
	}
	// A size that does not fit the binary layout is refused too.
	_, err = parseSTL(bytes.NewReader(make([]byte, 10<<20)), "zero10.stl", DefaultLimits(), 30)
	if err == nil {
		t.Fatal("expected 10MB of zeros to be refused")
	}
}

// TestAttackEndlessASCIIStream: an endless stream of ASCII STL structure
// words stops at the input cap instead of running forever. The content must
// trip detection (a "facet" substring) yet be ignored by the parser, so the
// only thing that ends it is the input cap.
func TestAttackEndlessASCIIStream(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxTriangles = 1 // input cap: 300 bytes
	sys := newFakeSystem()
	// "prefacet" contains the "facet" substring detection looks for, but is
	// not the exact token the parser matches, so every line is ignored.
	sys.stdin = &repeatReader{s: "prefacet postfacet\n"}
	_, err := loadModelStdin(sys, &Options{limits: lim, crease: 30})
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("expected the input cap to stop the endless stream, got %v", err)
	}
}

// TestAttackTooManyNumbers: 10,000 positional numbers are refused quickly.
func TestAttackTooManyNumbers(t *testing.T) {
	sys := newFakeSystem()
	sys.args = []string{"crystal.stl"}
	for i := 0; i < 10_000; i++ {
		sys.args = append(sys.args, "1")
	}
	sys.AddFile("crystal.stl", mustRead(t, "testdata/crystal.stl"))
	code, _, errOut := runFake(t, sys)
	if code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if !strings.Contains(errOut, "too many numbers") {
		t.Fatalf("bad error: %q", errOut)
	}
}

// TestAttackMaxTrianglesFlag: --max-triangles bounds the model.
func TestAttackMaxTrianglesFlag(t *testing.T) {
	bin := mustRead(t, "testdata/crystal_bin.stl") // 12 triangles, 684 bytes
	sys := newFakeSystem()
	sys.args = []string{"-p", "--max-triangles", "5", "crystal.stl"}
	sys.AddFile("crystal.stl", bin)
	code, _, errOut := runFake(t, sys)
	if code != 1 || !strings.Contains(errOut, "limit") {
		t.Fatalf("max-triangles 5: exit %d, err %q", code, errOut)
	}
	sys = newFakeSystem()
	sys.args = []string{"-p", "--max-triangles", "100", "crystal.stl"}
	sys.AddFile("crystal.stl", bin)
	code, _, _ = runFake(t, sys)
	if code != 0 {
		t.Fatalf("max-triangles 100: exit %d, want 0", code)
	}
}

// TestAttackControlCharsInContent: control characters inside model content
// never reach the terminal: they are stripped from every error message.
func TestAttackControlCharsInContent(t *testing.T) {
	bad := "v 0 0 0\nv 1 0 0\nf \x1b[2J\x07 1 2\n"
	sys := newFakeSystem()
	sys.args = []string{"-p", "bad.obj"}
	sys.AddFile("bad.obj", []byte(bad))
	code, _, errOut := runFake(t, sys)
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if strings.ContainsRune(errOut, 0x1b) || strings.ContainsRune(errOut, 0x07) {
		t.Fatalf("control characters in stderr: %q", errOut)
	}
}
