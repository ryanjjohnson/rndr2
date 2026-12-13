package main

import (
	"os"
	"strings"
	"testing"
)

func runFake(t *testing.T, sys *fakeSystem) (int, string, string) {
	t.Helper()
	code := Run(sys)
	return code, sys.stdout.String(), sys.stderr.String()
}

func TestRunVersion(t *testing.T) {
	sys := newFakeSystem()
	sys.args = []string{"-V"}
	code, out, _ := runFake(t, sys)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.HasPrefix(out, "rndr2 ") || !strings.Contains(out, version) {
		t.Fatalf("bad version output: %q", out)
	}
}

func TestRunHelp(t *testing.T) {
	sys := newFakeSystem()
	sys.args = []string{"--help"}
	code, out, _ := runFake(t, sys)
	if code != 0 || out != usageText {
		t.Fatalf("--help: code %d, output matches usage: %v", code, out == usageText)
	}
}

func TestRunUsageError(t *testing.T) {
	sys := newFakeSystem()
	sys.args = []string{"--nope"}
	code, _, errOut := runFake(t, sys)
	if code != 2 {
		t.Fatalf("usage error exit = %d, want 2", code)
	}
	if !strings.Contains(errOut, usageText) {
		t.Fatal("usage error should print the usage text")
	}
}

func TestRunPrintFrame(t *testing.T) {
	sys := newFakeSystem()
	sys.args = []string{"-s", "40x16", "-p", "testdata/crystal.stl"}
	sys.AddFile("testdata/crystal.stl", mustRead(t, "testdata/crystal.stl"))
	code, out, _ := runFake(t, sys)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 16 {
		t.Fatalf("want 16 lines, got %d", len(lines))
	}
	if !strings.ContainsAny(out, ".@#%") {
		t.Fatal("frame is empty")
	}
}

func TestRunOutFile(t *testing.T) {
	sys := newFakeSystem()
	sys.args = []string{"-s", "40x16", "-p", "-o", "frame.txt", "testdata/crystal.stl"}
	sys.AddFile("testdata/crystal.stl", mustRead(t, "testdata/crystal.stl"))
	code, out, _ := runFake(t, sys)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if out != "" {
		t.Fatalf("stdout should be empty with -o, got %q", out)
	}
	data, ok := sys.written["frame.txt"]
	if !ok || len(data) == 0 {
		t.Fatal("-o did not write the file")
	}
}

func TestRunMissingFile(t *testing.T) {
	sys := newFakeSystem()
	sys.args = []string{"-p", "nope.stl"}
	code, _, errOut := runFake(t, sys)
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if !strings.Contains(errOut, "rndr2:") {
		t.Fatalf("bad error output: %q", errOut)
	}
}

func TestRunEscapeSequencesInErrorsSanitized(t *testing.T) {
	sys := newFakeSystem()
	bad := "evil\x1b[2J\x07name.stl"
	sys.args = []string{"-p", bad}
	code, _, errOut := runFake(t, sys)
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if strings.ContainsRune(errOut, 0x1b) || strings.ContainsRune(errOut, 0x07) {
		t.Fatalf("control characters in stderr: %q", errOut)
	}
}

func TestRunEmptyModelRejected(t *testing.T) {
	sys := newFakeSystem()
	sys.args = []string{"-p", "empty.stl"}
	sys.AddFile("empty.stl", []byte(""))
	code, _, _ := runFake(t, sys)
	if code != 1 {
		t.Fatalf("empty model should fail, exit %d", code)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
