package main

import (
	"os"
	"strings"
	"syscall"
	"testing"
)

func interactiveSetup(t *testing.T, keys ...string) *fakeSystem {
	t.Helper()
	sys := newFakeSystem()
	sys.args = []string{"testdata/crystal.stl"}
	sys.tty = true
	sys.cols, sys.rows = 80, 20
	sys.AddFile("testdata/crystal.stl", mustRead(t, "testdata/crystal.stl"))
	sys.feedKeys(keys...)
	close(sys.keys)
	return sys
}

func TestInteractiveQuit(t *testing.T) {
	sys := interactiveSetup(t, "q")
	code, out, _ := runFake(t, sys)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if sys.rawMade != 1 {
		t.Fatal("raw mode not entered")
	}
	if sys.restored != 1 {
		t.Fatalf("terminal not restored (restored %d times)", sys.restored)
	}
	if !strings.Contains(out, "\x1b[?1049h") || !strings.Contains(out, "\x1b[?1049l") {
		t.Fatal("alternate screen not entered and left")
	}
	if !strings.Contains(out, "? help") {
		t.Fatal("status bar missing")
	}
	if !strings.Contains(out, "rndr2 testdata/crystal.stl 0 0 0 1 0 0") {
		t.Fatal("reproduction command missing from status")
	}
}

func TestInteractiveCtrlC(t *testing.T) {
	sys := interactiveSetup(t, "\x03")
	code, _, _ := runFake(t, sys)
	if code != 0 {
		t.Fatalf("ctrl-c exit %d", code)
	}
	if sys.restored != 1 {
		t.Fatal("terminal not restored after ctrl-c")
	}
}

func TestInteractiveKeysMoveView(t *testing.T) {
	sys := interactiveSetup(t, "w", "d", "z", "i", "r", "q")
	code, out, _ := runFake(t, sys)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if sys.restored != 1 {
		t.Fatal("terminal not restored")
	}
	// After r (reset) the command line shows the default view again.
	if !strings.Contains(out, "rndr2 testdata/crystal.stl 0 0 0 1 0 0") {
		t.Fatal("reset did not restore the default view")
	}
	// Intermediate frames showed changed views.
	if strings.Count(out, "rndr2 testdata/crystal.stl") < 5 {
		t.Fatal("not enough redraws")
	}
}

func TestInteractiveArrowKeys(t *testing.T) {
	sys := interactiveSetup(t, "\x1b[A", "\x1b[B", "\x1b[C", "\x1b[D", "q")
	code, _, _ := runFake(t, sys)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if sys.restored != 1 {
		t.Fatal("terminal not restored")
	}
}

func TestInteractiveCycleMode(t *testing.T) {
	sys := interactiveSetup(t, "m", "q")
	code, out, _ := runFake(t, sys)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out, "wire") {
		t.Fatal("mode did not cycle to wire")
	}
}

func TestInteractiveCycleCharsUnavailable(t *testing.T) {
	sys := interactiveSetup(t, "c", "q")
	code, out, _ := runFake(t, sys)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out, "not available") {
		t.Fatalf("expected a notice about braille, got: %q", tail(out, 300))
	}
}

func TestInteractiveHelp(t *testing.T) {
	sys := interactiveSetup(t, "?", "q")
	code, out, _ := runFake(t, sys)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out, "hide help") {
		t.Fatal("help overlay missing")
	}
}

func TestInteractiveSave(t *testing.T) {
	sys := interactiveSetup(t, "p", "q")
	code, out, _ := runFake(t, sys)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	data, ok := sys.written["/fake/crystal.stl.rndr.txt"]
	if !ok {
		t.Fatalf("frame not saved; written: %v", keysOf(sys.written))
	}
	if len(data) == 0 {
		t.Fatal("saved frame is empty")
	}
	if !strings.Contains(out, "saved crystal.stl.rndr.txt") {
		t.Fatalf("save notice missing: %q", tail(out, 300))
	}
	if !strings.Contains(out, "rndr2 testdata/crystal.stl 0 0 0 1 0 0") {
		t.Fatal("save notice lacks the reproducing command")
	}
}

func TestInteractiveSaveNumbered(t *testing.T) {
	sys := interactiveSetup(t, "p", "q")
	sys.dirList["/fake"] = []string{"crystal.stl.rndr.txt"}
	code, out, _ := runFake(t, sys)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if _, ok := sys.written["/fake/crystal.stl-2.rndr.txt"]; !ok {
		t.Fatalf("numbered save missing; written: %v", keysOf(sys.written))
	}
	if !strings.Contains(out, "crystal.stl-2.rndr.txt") {
		t.Fatal("notice does not name the saved file")
	}
}

func TestInteractiveSaveReadOnlyCwd(t *testing.T) {
	sys := interactiveSetup(t, "p", "q")
	sys.dirList = map[string][]string{}       // ReadDirNames fails: treat as unusable
	sys.denyCreatePrefix = []string{"/fake/"} // cannot create in cwd
	code, out, _ := runFake(t, sys)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out, "saved ") {
		t.Fatalf("expected a successful save in the temp dir: %q", tail(out, 300))
	}
	// The fake Create honours denyCreatePrefix, so nothing under /fake.
	for k := range sys.written {
		if strings.HasPrefix(k, "/fake/") {
			t.Fatalf("wrote under a read-only cwd: %s", k)
		}
	}
}

func TestInteractiveSignalsRestore(t *testing.T) {
	for _, sig := range []os.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		sys := interactiveSetup(t) // no keys: channel closed immediately would exit;
		// instead keep the key channel open and deliver a signal
		sys.keys = make(chan []byte, 1)
		go func() {
			sys.signals <- sig
		}()
		code, _, _ := runFake(t, sys)
		if code != 0 {
			t.Fatalf("%v exit %d", sig, code)
		}
		if sys.restored != 1 {
			t.Fatalf("%v did not restore the terminal", sig)
		}
	}
}

func TestInteractiveSIGINT(t *testing.T) {
	sys := interactiveSetup(t)
	sys.keys = make(chan []byte, 1)
	go func() { sys.signals <- os.Interrupt }()
	code, _, _ := runFake(t, sys)
	if code != 130 {
		t.Fatalf("SIGINT exit = %d, want 130", code)
	}
	if sys.restored != 1 {
		t.Fatal("SIGINT did not restore the terminal")
	}
}

func TestInteractiveBrokenPipe(t *testing.T) {
	sys := interactiveSetup(t, "q")
	// A stdout that fails ends the session and still restores the terminal.
	sys.stdoutFail = true
	code, _, _ := runFake(t, sys)
	if code != 1 {
		t.Fatalf("broken stdout exit = %d", code)
	}
	if sys.restored != 1 {
		t.Fatal("broken stdout did not restore the terminal")
	}
}

func keysOf(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
