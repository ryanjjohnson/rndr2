package main

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"strings"
	"testing"
)

func loadTest(t *testing.T, name string, crease float64) *Mesh {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m, err := parseSTL(f, name, DefaultLimits(), crease)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestParseCrystalASCII(t *testing.T) {
	m := loadTest(t, "crystal.stl", 30)
	if len(m.Tris) != 12 {
		t.Fatalf("want 12 triangles, got %d", len(m.Tris))
	}
	if len(m.Verts) != 8 {
		t.Fatalf("want 8 welded vertices, got %d", len(m.Verts))
	}
	if m.Radius <= 0 {
		t.Fatal("radius not computed")
	}
}

func TestParseCrystalBinaryMatchesASCII(t *testing.T) {
	a := loadTest(t, "crystal.stl", 30)
	b := loadTest(t, "crystal_bin.stl", 30)
	if len(a.Verts) != len(b.Verts) || len(a.Tris) != len(b.Tris) {
		t.Fatalf("vertex/triangle counts differ: %d/%d vs %d/%d",
			len(a.Verts), len(a.Tris), len(b.Verts), len(b.Tris))
	}
	for i := range a.Tris {
		if a.Tris[i] != b.Tris[i] {
			t.Fatalf("triangle %d differs", i)
		}
	}
	for i := range a.Normals {
		d := a.Normals[i].sub(b.Normals[i])
		if d.length() > 1e-5 {
			t.Fatalf("normal %d differs", i)
		}
	}
}

func TestBinarySTLSolidPrefixAndLyingHeader(t *testing.T) {
	raw, err := os.ReadFile("testdata/crystal_bin.stl")
	if err != nil {
		t.Fatal(err)
	}
	// A binary file whose 80-byte header starts with "solid" and whose
	// declared triangle count lies.
	head := make([]byte, 80)
	copy(head, "solid lying header with plenty of padding to fill eighty bytes")
	modified := append(append([]byte{}, head...), raw[80:]...)
	binary.LittleEndian.PutUint32(modified[80:84], 999999) // the lie
	m, err := parseSTL(bytes.NewReader(modified), "lie.stl", DefaultLimits(), 30)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Tris) != 12 {
		t.Fatalf("lying header broke the count: %d triangles", len(m.Tris))
	}
}

func TestSTLRejects(t *testing.T) {
	cases := []struct {
		name string
		data string
	}{
		{"empty", ""},
		{"garbage", strings.Repeat("hello world\n", 10)},
		{"nan-ascii", "solid x\nfacet normal 0 0 1\nouter loop\nvertex nan 0 0\nvertex 0 0 0\nvertex 0 1 0\nendloop\nendfacet\nendsolid x\n"},
		{"inf-ascii", "solid x\nfacet normal 0 0 1\nouter loop\nvertex inf 0 0\nvertex 0 0 0\nvertex 0 1 0\nendloop\nendfacet\nendsolid x\n"},
		{"huge-ascii", "solid x\nfacet normal 0 0 1\nouter loop\nvertex 1e400 0 0\nvertex 0 0 0\nvertex 0 1 0\nendloop\nendfacet\nendsolid x\n"},
		{"short-facet", "solid x\nfacet normal 0 0 1\nouter loop\nvertex 0 0 0\nvertex 1 0 0\nendloop\nendfacet\nendsolid x\n"},
		{"no-facets", "solid x\nendsolid x\n"},
	}
	lim := DefaultLimits()
	for _, c := range cases {
		_, err := parseSTL(strings.NewReader(c.data), c.name, lim, 30)
		if err == nil {
			t.Fatalf("%s: expected rejection", c.name)
		}
	}
}

func TestSTLHugeCoordinate(t *testing.T) {
	// Binary STL with one coordinate beyond maxCoord.
	data := make([]byte, 84+50)
	binary.LittleEndian.PutUint32(data[80:84], 1)
	binary.LittleEndian.PutUint32(data[84+12:], math.Float32bits(1e30)) // x of first vertex
	_, err := parseSTL(bytes.NewReader(data), "huge.stl", DefaultLimits(), 30)
	if err == nil {
		t.Fatal("expected rejection of enormous coordinate")
	}
}

func TestSTLTooManyTriangles(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxTriangles = 2
	// A valid binary STL with 3 triangles: under the input cap, over the
	// triangle limit.
	raw, err := os.ReadFile("testdata/crystal_bin.stl")
	if err != nil {
		t.Fatal(err)
	}
	small := raw[:84+3*50]
	_, err = parseSTL(bytes.NewReader(small), "small.stl", lim, 30)
	if err == nil {
		t.Fatal("expected triangle limit to refuse the model")
	}
	if !strings.Contains(err.Error(), "limit") {
		t.Fatalf("error should mention the limit: %v", err)
	}
}

func TestSTLTooLongLine(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxLineBytes = 100
	long := "solid x\nvertex " + strings.Repeat("1 ", 200) + "\nendsolid x\n"
	_, err := parseASCIIStl([]byte(long), lim, 30)
	if err == nil {
		t.Fatal("expected line-length rejection")
	}
}

func TestSTLInputCap(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxTriangles = 1 // allows 300 bytes
	// ASCII STL well over 300 bytes.
	data := "solid x\n" + strings.Repeat("facet normal 0 0 1\nouter loop\nvertex 0 0 0\nvertex 1 0 0\nvertex 0 1 0\nendloop\nendfacet\n", 20) + "endsolid x\n"
	_, err := parseSTL(strings.NewReader(data), "big.stl", lim, 30)
	if err == nil {
		t.Fatal("expected input cap to refuse")
	}
	if !strings.Contains(err.Error(), "too large") {
		t.Fatalf("error should mention size: %v", err)
	}
}
