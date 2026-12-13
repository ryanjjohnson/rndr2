package main

import (
	"strings"
	"testing"
)

func parseOK(t *testing.T, args ...string) *Options {
	t.Helper()
	sys := newFakeSystem()
	sys.args = args
	sys.noTerm = true
	opts, err := parseArgs(sys)
	if err != nil {
		t.Fatalf("parseArgs(%v): %v", args, err)
	}
	return opts
}

func parseFail(t *testing.T, args ...string) {
	t.Helper()
	sys := newFakeSystem()
	sys.args = args
	sys.noTerm = true
	if _, err := parseArgs(sys); err == nil {
		t.Fatalf("parseArgs(%v) should fail", args)
	} else if !isUsageError(err) {
		t.Fatalf("parseArgs(%v) error should be a usage error: %v", args, err)
	}
}

func TestParseUsageText(t *testing.T) {
	if !strings.Contains(usageText, "usage: rndr2 FILE") {
		t.Fatal("usage text missing first line")
	}
	for _, want := range []string{
		"-p, --print", "-i, --interactive", "-s, --size COLSxROWS",
		"-m, --mode MODE", "-c, --chars STYLE", "-o, --out FILE",
		"--crease DEG", "--aspect N", "--invert", "--max-triangles N",
		"-V, --version", "--                   everything after this",
		"interactive keys:",
	} {
		if !strings.Contains(usageText, want) {
			t.Fatalf("usage text missing %q", want)
		}
	}
}

func TestParseFileAndDefaults(t *testing.T) {
	o := parseOK(t, "model.stl")
	if !o.hasFile || o.file != "model.stl" {
		t.Fatalf("file not parsed: %+v", o)
	}
	if o.interactive {
		t.Fatal("no-tty without view should not be interactive")
	}
	if o.mode != ModeBoth || o.chars != CharsASCII {
		t.Fatalf("defaults wrong: %v %v", o.mode, o.chars)
	}
	if o.crease != 30 || o.aspect != 2.0 {
		t.Fatalf("defaults wrong: %v %v", o.crease, o.aspect)
	}
	if o.cols != 80 || o.rows != 24 {
		t.Fatalf("default size should be 80x24, got %dx%d", o.cols, o.rows)
	}
}

func TestParseViewNumbers(t *testing.T) {
	o := parseOK(t, "m.stl", "-30", "45", "0", "1.5", "0.2", "-0.5")
	if !o.hasView {
		t.Fatal("view not parsed")
	}
	if o.view.Rx != -30 || o.view.Ry != 45 || o.view.Rz != 0 {
		t.Fatalf("angles wrong: %+v", o.view)
	}
	if o.view.Zoom != 1.5 || o.view.PanX != 0.2 || o.view.PanY != -0.5 {
		t.Fatalf("zoom/pan wrong: %+v", o.view)
	}
	if o.interactive {
		t.Fatal("view numbers mean print mode")
	}
}

func TestParseStdinViewOnly(t *testing.T) {
	o := parseOK(t, "-30", "0", "0")
	if o.hasFile {
		t.Fatal("numbers should not become a file")
	}
	if !o.hasView || o.view.Rx != -30 {
		t.Fatalf("stdin view wrong: %+v", o)
	}
}

func TestParseDashIsStdin(t *testing.T) {
	o := parseOK(t, "-")
	if o.hasFile {
		t.Fatal("- should mean stdin")
	}
	if o.interactive {
		t.Fatal("stdin without tty should not be interactive")
	}
}

func TestParseDoubleDash(t *testing.T) {
	o := parseOK(t, "--", "-weird-name.stl", "-5", "0", "0")
	if !o.hasFile || o.file != "-weird-name.stl" {
		t.Fatalf("-- should force file: %+v", o)
	}
	if o.view.Rx != -5 {
		t.Fatalf("view after -- wrong: %+v", o.view)
	}
}

func TestParseOptions(t *testing.T) {
	o := parseOK(t, "-p", "-m", "wire", "-c", "ascii", "-s", "100x30",
		"--crease", "45", "--aspect", "1.5", "--invert", "--max-triangles", "100",
		"-o", "out.txt", "m.stl")
	if !o.print || o.mode != ModeWire || o.chars != CharsASCII {
		t.Fatalf("flags wrong: %+v", o)
	}
	if o.cols != 100 || o.rows != 30 || o.rowsAuto {
		t.Fatalf("size wrong: %dx%d auto=%v", o.cols, o.rows, o.rowsAuto)
	}
	if o.crease != 45 || o.aspect != 1.5 || !o.invert || o.maxTri != 100 {
		t.Fatalf("values wrong: %+v", o)
	}
	if o.limits.MaxTriangles != 100 {
		t.Fatalf("max-triangles not applied: %d", o.limits.MaxTriangles)
	}
	if o.outFile != "out.txt" {
		t.Fatal("out file wrong")
	}
}

func TestParseSizeColsOnly(t *testing.T) {
	o := parseOK(t, "-s", "120", "m.stl", "-p")
	if o.cols != 120 || !o.rowsAuto {
		t.Fatalf("cols-only size wrong: %d auto=%v", o.cols, o.rowsAuto)
	}
}

func TestParseEqualForm(t *testing.T) {
	o := parseOK(t, "--mode=xray", "--size=50x20", "m.stl", "-p")
	if o.mode != ModeXray || o.cols != 50 || o.rows != 20 {
		t.Fatalf("equals form wrong: %+v", o)
	}
}

func TestParseFailures(t *testing.T) {
	parseFail(t, "--bogus", "m.stl")
	parseFail(t, "-m", "solid", "m.stl")
	parseFail(t, "-c", "dots", "m.stl")
	parseFail(t, "-s", "0x10", "m.stl")
	parseFail(t, "-s", "2001x10", "m.stl")
	parseFail(t, "-s", "10x1001", "m.stl")
	parseFail(t, "-s", "abc", "m.stl")
	parseFail(t, "--crease", "200", "m.stl")
	parseFail(t, "--crease", "abc", "m.stl")
	parseFail(t, "--aspect", "0", "m.stl")
	parseFail(t, "--aspect", "11", "m.stl")
	parseFail(t, "--max-triangles", "0", "m.stl")
	parseFail(t, "--max-triangles", "abc", "m.stl")
	parseFail(t, "-p", "-i", "m.stl")
	parseFail(t, "-i", "-o", "x", "m.stl") // -o needs print mode
	parseFail(t, "m.stl", "1", "2", "3", "4", "5", "6", "7")
	parseFail(t, "m.stl", "abc")
	parseFail(t, "-s")
	parseFail(t, "-m")
}

func TestParseZoomRange(t *testing.T) {
	parseOK(t, "m.stl", "0", "0", "0", "0.01")
	parseFail(t, "m.stl", "0", "0", "0", "0")
	parseFail(t, "m.stl", "0", "0", "0", "-1")
	parseFail(t, "m.stl", "0", "0", "0", "101")
	parseFail(t, "m.stl", "0", "0", "1e400") // inf
	parseFail(t, "m.stl", "0", "0", "nan")
	parseFail(t, "m.stl", "0", "0", "0", "1", "101")
}

func TestParseInteractiveFlags(t *testing.T) {
	sys := newFakeSystem()
	sys.args = []string{"-i", "m.stl", "10", "20", "30"}
	sys.tty = false
	o, err := parseArgs(sys)
	if err != nil {
		t.Fatal(err)
	}
	if !o.interactive {
		t.Fatal("-i forces interactive even with a view")
	}
	sys2 := newFakeSystem()
	sys2.args = []string{"m.stl"}
	sys2.tty = true
	o2, err := parseArgs(sys2)
	if err != nil {
		t.Fatal(err)
	}
	if !o2.interactive {
		t.Fatal("bare FILE on a tty is interactive")
	}
}

func TestSanitize(t *testing.T) {
	got := sanitizeForPrint("a\x1b[31mb\x00c\nd\x7f")
	if strings.ContainsRune(got, 0x1b) || strings.ContainsRune(got, 0) || strings.ContainsRune(got, '\n') || strings.ContainsRune(got, 0x7f) {
		t.Fatalf("control characters survived: %q", got)
	}
	if got != "a[31mbc d" {
		t.Fatalf("unexpected sanitize result: %q", got)
	}
	long := sanitizeForPrint(strings.Repeat("x", 500))
	if len(long) > 210 {
		t.Fatalf("sanitize did not truncate: %d", len(long))
	}
}

func TestSanitizeFileName(t *testing.T) {
	cases := map[string]string{
		"/a/b/goose.stl":         "goose.stl",
		"..hidden":               "hidden",
		"-dash":                  "dash",
		"a\x00b\x1b.c":           "ab.c",
		"..":                     "model",
		`C:\dir\file.obj`:        "file.obj",
		"../../etc/passwd":       "passwd",
		strings.Repeat("n", 300): "",
	}
	for in, want := range cases {
		got := sanitizeFileName(in)
		if want == "" {
			if len(got) > 101 {
				t.Fatalf("sanitizeFileName(%q) too long: %d", in, len(got))
			}
			continue
		}
		if got != want {
			t.Fatalf("sanitizeFileName(%q) = %q, want %q", in, got, want)
		}
	}
}
