package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestDetectFormat(t *testing.T) {
	cases := []struct {
		head string
		want formatKind
	}{
		{"PK\x03\x04....", fmt3MF},
		{"PK\x05\x06empty zip", fmt3MF},
		{"solid crystal\nfacet normal 0 0 1\nouter loop\n", fmtSTLText},
		{"random header\nendsolid crystal\n", fmtSTLText},
		{"# only a comment\n", fmtSTLBinary},
		{"v 0 0 0\nf 1 2 3\n", fmtOBJ},
		{"# c\nv\t0 0 0\nf 1 2 3\n", fmtOBJ},
		{"hello world\n", fmtSTLBinary},
		{"", fmtSTLBinary},
		{"v 0 0 0\n", fmtSTLBinary},                // a vertex but no face
		{"f 1 2 3\n", fmtSTLBinary},                // a face but no vertex
		{"verbose data\nformat 2\n", fmtSTLBinary}, // "v" or "f" must start a line, not a word
	}
	for _, c := range cases {
		if got := detectFormat([]byte(c.head)); got != c.want {
			t.Fatalf("detectFormat(%q) = %d, want %d", c.head, got, c.want)
		}
	}
}

func TestDetectFormatUsesHeadOnly(t *testing.T) {
	// Detection sees at most the first 512 bytes for STL markers; a face
	// marker beyond the window cannot pull the data into the STL path.
	head := strings.Repeat("v 0 0 0\nf 1 2 3\n", 60) // ~840 bytes, OBJ
	if got := detectFormat([]byte(head)); got != fmtOBJ {
		t.Fatalf("long OBJ head detected as %d", got)
	}
}

func TestLoadContentDetectsOBJInSTLNamedFile(t *testing.T) {
	// The name says .stl; the data says OBJ. Content wins.
	m, err := loadModelContent(strings.NewReader(cubeOBJ), "mislabeled.stl", &Options{limits: DefaultLimits(), crease: 30})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Tris) != 12 {
		t.Fatalf("want 12 triangles, got %d", len(m.Tris))
	}
}

func TestLoadContentOBJWithFacesBeyondDetectionWindow(t *testing.T) {
	// Real-world failure: a 39 MB OBJ had ~250k vertex lines before its
	// first face, so the 64 KiB detection head held no "f" line and the
	// file was misfiled as binary STL. The decideAndParseSTL fallback must
	// re-check the OBJ rules over the whole buffer.
	var b strings.Builder
	b.WriteString(strings.Repeat("v 1 2 3\n", 9000)) // > 64 KiB of vertices
	b.WriteString("v 0 0 0\nv 1 0 0\nv 0 1 0\nf 9001 9002 9003\n")
	data := b.String()
	if len(data) <= DefaultLimits().StdinPeek {
		t.Fatalf("test data too small: %d bytes", len(data))
	}
	if got := detectFormat([]byte(data[:DefaultLimits().StdinPeek])); got == fmtOBJ {
		t.Fatal("head detection should not see the face line; test no longer exercises the fallback")
	}
	m, err := loadModelContent(strings.NewReader(data), "late.obj", &Options{limits: DefaultLimits(), crease: 30})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Tris) != 1 {
		t.Fatalf("want 1 triangle, got %d", len(m.Tris))
	}
	// The stdin path shares the fallback; check it end to end too.
	sys := newFakeSystem()
	sys.stdin = strings.NewReader(data)
	m2, err := loadModelStdin(sys, stdinOpts())
	if err != nil {
		t.Fatal(err)
	}
	if len(m2.Tris) != 1 {
		t.Fatalf("stdin: want 1 triangle, got %d", len(m2.Tris))
	}
}

func TestLoadContentBinarySTLWithTrailingGarbage(t *testing.T) {
	// A file is strict: trailing bytes break the 84+50n layout and the data
	// has no ASCII markers, so it must be refused.
	raw, err := os.ReadFile("testdata/crystal_bin.stl")
	if err != nil {
		t.Fatal(err)
	}
	_, err = loadModelContent(bytes.NewReader(append(append([]byte{}, raw...), []byte("trailing garbage")...)),
		"trail.stl", &Options{limits: DefaultLimits(), crease: 30})
	if err == nil {
		t.Fatal("expected refusal of binary STL with trailing garbage")
	}
}

// endlessReader produces bytes forever; loaders must reject or finish without
// ever exhausting it.
type endlessReader struct {
	b byte
}

func (e endlessReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = e.b
	}
	return len(p), nil
}

func stdinOpts() *Options {
	return &Options{limits: DefaultLimits(), crease: 30}
}

func TestStdinBinarySTL(t *testing.T) {
	raw, err := os.ReadFile("testdata/crystal_bin.stl")
	if err != nil {
		t.Fatal(err)
	}
	// Trailing garbage must be ignored: the binary stream reads exactly the
	// declared records.
	sys := newFakeSystem()
	sys.stdin = bytes.NewReader(append(append([]byte{}, raw...), []byte("more data after the model")...))
	m, err := loadModelStdin(sys, stdinOpts())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Tris) != 12 {
		t.Fatalf("want 12 triangles, got %d", len(m.Tris))
	}
}

func TestStdinBinarySTLHugeCountRejectedFast(t *testing.T) {
	// An endless stream whose header declares an enormous triangle count
	// must be refused without reading the bulk of the stream.
	sys := newFakeSystem()
	sys.stdin = endlessReader{'A'} // "AAAA..." -> count 0x41414141
	_, err := loadModelStdin(sys, stdinOpts())
	if err == nil {
		t.Fatal("expected refusal")
	}
	if !strings.Contains(err.Error(), "limit") {
		t.Fatalf("error should mention the limit: %v", err)
	}
}

func TestStdinFiniteTextStreamGetsCountError(t *testing.T) {
	// A finite stream of text with an impossible binary count: the OBJ
	// evidence scan consumes it and finds nothing, so the refusal must
	// still be the count-limit error the binary path would give — not
	// "too little data" from a stream the scan already drained.
	sys := newFakeSystem()
	sys.stdin = strings.NewReader(strings.Repeat("y\n", 120000)) // 240 KiB
	_, err := loadModelStdin(sys, stdinOpts())
	if err == nil {
		t.Fatal("expected refusal")
	}
	if !strings.Contains(err.Error(), "more than the limit") {
		t.Fatalf("want the count-limit error, got: %v", err)
	}
}

func TestStdinBinarySTLShortRecordData(t *testing.T) {
	// A valid count but 'A' bytes for the records: the floats parse to
	// equal coordinates, the triangle is degenerate and the model is
	// refused. It must terminate.
	stream := make([]byte, 84+50)
	stream[80] = 1 // one triangle, little-endian
	for i := 84; i < len(stream); i++ {
		stream[i] = 'A'
	}
	sys := newFakeSystem()
	sys.stdin = bytes.NewReader(stream)
	if _, err := loadModelStdin(sys, stdinOpts()); err == nil {
		t.Fatal("expected refusal of degenerate records")
	}
}

func TestStdinASCIIAndOBJAnd3MF(t *testing.T) {
	ascii, err := os.ReadFile("testdata/crystal.stl")
	if err != nil {
		t.Fatal(err)
	}
	// ASCII STL through stdin.
	sys := newFakeSystem()
	sys.stdin = bytes.NewReader(ascii)
	m, err := loadModelStdin(sys, stdinOpts())
	if err != nil || len(m.Tris) != 12 {
		t.Fatalf("ascii stdin: m=%v err=%v", len(m.Tris), err)
	}
	// OBJ through stdin.
	sys = newFakeSystem()
	sys.stdin = strings.NewReader(cubeOBJ)
	m, err = loadModelStdin(sys, stdinOpts())
	if err != nil || len(m.Tris) != 12 {
		t.Fatalf("obj stdin: err=%v", err)
	}
	// 3MF through stdin.
	sys = newFakeSystem()
	sys.stdin = bytes.NewReader(build3MFZip(map[string]string{
		"_rels/.rels":      relsXML,
		"3D/3dmodel.model": tetraModel,
	}))
	m, err = loadModelStdin(sys, stdinOpts())
	if err != nil || len(m.Tris) != 4 {
		t.Fatalf("3mf stdin: err=%v", err)
	}
}

func TestStdinEmptyAndGarbage(t *testing.T) {
	sys := newFakeSystem()
	sys.stdin = strings.NewReader("")
	_, err := loadModelStdin(sys, stdinOpts())
	if err == nil || !strings.Contains(err.Error(), "stdin") {
		t.Fatalf("empty stdin: %v", err)
	}
	sys = newFakeSystem()
	sys.stdin = strings.NewReader(strings.Repeat("hello world\n", 10))
	if _, err := loadModelStdin(sys, stdinOpts()); err == nil {
		t.Fatal("garbage stdin must be refused")
	}
}

func TestStdinOBJBeyondPeekWindow(t *testing.T) {
	// Detection only sees the first StdinPeek bytes; data that is not a
	// model within that window is refused rather than silently misread.
	lim := DefaultLimits()
	lim.StdinPeek = 64
	var b strings.Builder
	b.WriteString(strings.Repeat("# long comment\n", 20)) // > 64 bytes before any geometry
	b.WriteString(cubeOBJ)
	sys := newFakeSystem()
	sys.stdin = strings.NewReader(b.String())
	if _, err := loadModelStdin(sys, &Options{limits: lim, crease: 30}); err == nil {
		t.Fatal("expected refusal when geometry starts beyond the peek window")
	}
}
