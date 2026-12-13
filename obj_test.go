package main

import (
	"strings"
	"testing"
)

// cubeOBJ is a cube built from quad faces: 8 corners, 6 quads, and the
// fan triangulation makes 12 triangles. It also exercises comments, vn/vt
// lines, mixed index forms and a duplicated vertex.
const cubeOBJ = `# a cube, with comments
mtllib cube.mtl
v 0.0 0.0 0.0
v 1.0 0.0 0.0
v 1.0 1.0 0.0
v 0.0 1.0 0.0
v 0.0 0.0 1.0
v 1.0 0.0 1.0
v 1.0 1.0 1.0
v 0.0 1.0 1.0
vn 0.0 0.0 -1.0
vt 0.0 0.0
usemtl red
# bottom (quad -> 2 triangles)
f 1 2 3 4
# top
f 5 6 7 8
# front
f 1 2 6 5
# right
f 2 3 7 6
# back
f 3 4 8 7
# left
f 4 1 5 8
`

func parseOBJString(t *testing.T, data string, lim Limits) (*Mesh, error) {
	t.Helper()
	return parseOBJ(strings.NewReader(data), "test.obj", lim, 30)
}

func TestParseObjCube(t *testing.T) {
	m, err := parseOBJString(t, cubeOBJ, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Verts) != 8 {
		t.Fatalf("want 8 welded vertices, got %d", len(m.Verts))
	}
	if len(m.Tris) != 12 {
		t.Fatalf("want 12 triangles from fan triangulation, got %d", len(m.Tris))
	}
	if m.Radius <= 0 {
		t.Fatal("radius not computed")
	}
}

func TestParseObjNegativeIndices(t *testing.T) {
	// Negative indices are relative to the most recent vertex: -4 -3 -2
	// refers to the three vertices before the last one.
	data := "v 0 0 0\nv 1 0 0\nv 1 1 0\nv 0 1 0\nf -3 -2 -1\n"
	m, err := parseOBJString(t, data, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Tris) != 1 {
		t.Fatalf("want 1 triangle, got %d", len(m.Tris))
	}
	// The face must use vertices 2,3,4 (1-based), i.e. indices 1,2,3.
	got := m.Tris[0]
	want := [3]uint32{1, 2, 3}
	if got != want {
		t.Fatalf("negative indices resolved to %v, want %v", got, want)
	}
}

func TestParseObjMixedIndexForms(t *testing.T) {
	data := "v 0 0 0\nv 1 0 0\nv 1 1 0\nvn 0 0 1\nvt 0 0\n" +
		"f 1//1 2//1 3//1\n"
	m, err := parseOBJString(t, data, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Tris) != 1 {
		t.Fatalf("want 1 triangle, got %d", len(m.Tris))
	}
	data2 := "v 0 0 0\nv 1 0 0\nv 1 1 0\nvt 0 0\nf 1/1 2/1 3/1\n"
	m2, err := parseOBJString(t, data2, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(m2.Tris) != 1 {
		t.Fatalf("want 1 triangle, got %d", len(m2.Tris))
	}
}

func TestParseObjWeldsDuplicateVertices(t *testing.T) {
	// The same corner listed twice; a face using both copies references one
	// welded vertex twice, is degenerate and dropped, and the weld keeps
	// one vertex.
	data := "v 0 0 0\nv 1 0 0\nv 0 0 0\nv 0 1 0\nf 1 2 4\nf 1 3 4\n"
	m, err := parseOBJString(t, data, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Verts) != 3 {
		t.Fatalf("want 3 welded vertices, got %d", len(m.Verts))
	}
	if len(m.Tris) != 1 {
		t.Fatalf("degenerate duplicate face should be dropped, got %d triangles", len(m.Tris))
	}
}

func TestObjIndexUnit(t *testing.T) {
	// 1-based positive indices.
	if i, err := objIndex("3", 5); err != nil || i != 2 {
		t.Fatalf("objIndex(3,5) = %d,%v", i, err)
	}
	// Negative relative: -1 is the last of 5.
	if i, err := objIndex("-1", 5); err != nil || i != 4 {
		t.Fatalf("objIndex(-1,5) = %d,%v", i, err)
	}
	// v/vt/vn and v//vn forms take the first part.
	if i, err := objIndex("2/3/4", 5); err != nil || i != 1 {
		t.Fatalf("objIndex(2/3/4,5) = %d,%v", i, err)
	}
	if i, err := objIndex("2//4", 5); err != nil || i != 1 {
		t.Fatalf("objIndex(2//4,5) = %d,%v", i, err)
	}
	// Out of range and garbage.
	for _, bad := range []string{"0", "6", "-6", "x", "", "1.5", "99999999999999999999"} {
		if _, err := objIndex(bad, 5); err == nil {
			t.Fatalf("objIndex(%q) should fail", bad)
		}
	}
}

func TestObjRejects(t *testing.T) {
	cases := []struct {
		name string
		data string
	}{
		{"empty", ""},
		{"no-faces", "v 0 0 0\nv 1 0 0\nv 0 1 0\n"},
		{"no-vertices", "f 1 2 3\n"},
		{"index-zero", "v 0 0 0\nv 1 0 0\nv 0 1 0\nf 0 1 2\n"},
		{"index-too-big", "v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 9\n"},
		{"index-negative-out", "v 0 0 0\nv 1 0 0\nv 0 1 0\nf -4 -1 -2\n"},
		{"index-not-number", "v 0 0 0\nv 1 0 0\nv 0 1 0\nf a b c\n"},
		{"truncated-face", "v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2\n"},
		{"index-past-vertex-count", "v 0 0 0\nv 1 0 0\nf 1 2 3\n"},
		{"nan-coord", "v nan 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n"},
		{"inf-coord", "v inf 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n"},
		{"huge-coord", "v 1e400 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n"},
		{"huge-coord-ascii", "v 1e30 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n"},
	}
	for _, c := range cases {
		_, err := parseOBJString(t, c.data, DefaultLimits())
		if err == nil {
			t.Fatalf("%s: expected rejection", c.name)
		}
	}
}

func TestObjTooLongLine(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxLineBytes = 100
	data := "v 0 0 0\nv " + strings.Repeat("1 ", 200) + "\nf 1 2 3\n"
	_, err := parseOBJString(t, data, lim)
	if err == nil {
		t.Fatal("expected line-length rejection")
	}
}

func TestObjInputCap(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxTriangles = 1 // allows 300 bytes
	var b strings.Builder
	b.WriteString("v 0 0 0\nv 1 0 0\nv 0 1 0\n")
	for i := 0; i < 100; i++ {
		b.WriteString("# padding comment line to push past the input cap\n")
	}
	b.WriteString("f 1 2 3\n")
	_, err := parseOBJString(t, b.String(), lim)
	if err == nil {
		t.Fatal("expected input cap to refuse")
	}
	if !strings.Contains(err.Error(), "too large") {
		t.Fatalf("error should mention size: %v", err)
	}
}

func TestObjTooManyTriangles(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxTriangles = 5
	// An octagon fans into 6 triangles, over the limit of 5.
	data := "v 0 0 0\nv 1 0 0\nv 1 1 0\nv 0 1 0\nv -1 1 0\nv -1 0 0\nv -1 -1 0\nv 0 -1 0\n" +
		"f 1 2 3 4 5 6 7 8\n"
	_, err := parseOBJString(t, data, lim)
	if err == nil {
		t.Fatal("expected triangle limit to refuse")
	}
	if !strings.Contains(err.Error(), "limit") {
		t.Fatalf("error should mention the limit: %v", err)
	}
}
