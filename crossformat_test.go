package main

import (
	"bytes"
	"os"
	"testing"
)

// TestCrossFormatRenderMatches loads the same hexagonal bipyramid from all
// supported formats and checks that every format renders the same frame.
// Loading goes through loadModelContent, so format detection from the data
// is part of the check.
func TestCrossFormatRenderMatches(t *testing.T) {
	files := []string{"crystal.stl", "crystal_bin.stl", "crystal.obj", "crystal.3mf"}
	var base string
	for _, name := range files {
		data, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		m, err := loadModelContent(bytes.NewReader(data), name, &Options{limits: DefaultLimits(), crease: 30})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(m.Tris) != 12 || len(m.Verts) != 8 {
			t.Fatalf("%s: want 12 triangles / 8 welded vertices, got %d / %d", name, len(m.Tris), len(m.Verts))
		}
		for _, mode := range []Mode{ModeBoth, ModeShade, ModeWire} {
			got := string(renderASCII(t, m, 40, 16, mode, false))
			if mode == ModeBoth {
				if base == "" {
					base = got
				} else if got != base {
					t.Fatalf("%s renders a different frame than crystal.stl in mode %v", name, mode)
				}
			} else {
				want := string(renderASCII(t, loadTest(t, "crystal.stl", 30), 40, 16, mode, false))
				if got != want {
					t.Fatalf("%s renders differently in mode %v", name, mode)
				}
			}
		}
	}
}

// TestCrossFormatStdinMatches pushes every format through the stdin path.
func TestCrossFormatStdinMatches(t *testing.T) {
	files := []string{"crystal.stl", "crystal_bin.stl", "crystal.obj", "crystal.3mf"}
	want := string(renderASCII(t, loadTest(t, "crystal.stl", 30), 40, 16, ModeBoth, false))
	for _, name := range files {
		data, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		sys := newFakeSystem()
		sys.stdin = bytes.NewReader(data)
		m, err := loadModelStdin(sys, stdinOpts())
		if err != nil {
			t.Fatalf("stdin %s: %v", name, err)
		}
		got := string(renderASCII(t, m, 40, 16, ModeBoth, false))
		if got != want {
			t.Fatalf("stdin %s renders differently", name)
		}
	}
}
