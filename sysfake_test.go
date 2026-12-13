package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// fakeSystem is the System injected into Run by tests and fuzzers: a fake
// terminal, fake disk, scripted keys and environment.
type fakeSystem struct {
	args []string
	env  map[string]string

	stdin  io.Reader
	stdout bytes.Buffer
	stderr bytes.Buffer

	// files is the readable disk; written is what the program created.
	files   map[string][]byte
	written map[string][]byte
	cwd     string
	dirList map[string][]string // dir -> names; missing means ReadDirNames fails

	tty        bool
	cols, rows int
	noTerm     bool // TermSize reports failure

	keys    chan []byte
	signals chan os.Signal

	rawMade  int
	restored int

	stdoutFail       bool
	denyCreatePrefix []string

	mu sync.Mutex
}

func newFakeSystem() *fakeSystem {
	return &fakeSystem{
		env:     map[string]string{},
		files:   map[string][]byte{},
		written: map[string][]byte{},
		cwd:     "/fake",
		dirList: map[string][]string{"/fake": {}, "/tmpfake": {}},
		keys:    make(chan []byte, 16),
		signals: make(chan os.Signal, 4),
		cols:    80,
		rows:    24,
	}
}

func (f *fakeSystem) AddFile(name string, data []byte) { f.files[name] = data }

func (f *fakeSystem) Args() []string        { return f.args }
func (f *fakeSystem) Env(key string) string { return f.env[key] }
func (f *fakeSystem) IsTTY() bool           { return f.tty }
func (f *fakeSystem) Stdin() io.Reader      { return f.stdin }
func (f *fakeSystem) Stdout() io.Writer {
	if f.stdoutFail {
		return failingWriter{}
	}
	return &f.stdout
}
func (f *fakeSystem) Stderr() io.Writer { return &f.stderr }

type failingWriter struct{}

func (failingWriter) Write(p []byte) (int, error) { return 0, os.ErrClosed }

func (f *fakeSystem) TermSize() (int, int, bool) {
	if f.noTerm {
		return 0, 0, false
	}
	return f.cols, f.rows, true
}

func (f *fakeSystem) Open(name string) (io.ReadCloser, error) {
	data, ok := f.files[name]
	if !ok {
		return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrNotExist}
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (f *fakeSystem) Create(name string) (io.WriteCloser, error) {
	for _, p := range f.denyCreatePrefix {
		if strings.HasPrefix(name, p) {
			return nil, &os.PathError{Op: "create", Path: name, Err: os.ErrPermission}
		}
	}
	return &fakeWrite{f: f, name: name}, nil
}

type fakeWrite struct {
	f    *fakeSystem
	name string
	buf  bytes.Buffer
}

func (w *fakeWrite) Write(p []byte) (int, error) { return w.buf.Write(p) }
func (w *fakeWrite) Close() error {
	w.f.mu.Lock()
	defer w.f.mu.Unlock()
	w.f.written[w.name] = append([]byte(nil), w.buf.Bytes()...)
	return nil
}

func (f *fakeSystem) Getwd() (string, error) { return f.cwd, nil }
func (f *fakeSystem) TempDir() string        { return "/tmpfake" }

func (f *fakeSystem) ReadDirNames(dir string) ([]string, error) {
	names, ok := f.dirList[dir]
	if !ok {
		return nil, &os.PathError{Op: "readdir", Path: dir, Err: os.ErrNotExist}
	}
	return names, nil
}

func (f *fakeSystem) OpenTTY() (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("")), nil
}

func (f *fakeSystem) MakeRaw() (func(), error) {
	f.rawMade++
	return func() { f.restored++ }, nil
}

func (f *fakeSystem) Keys() <-chan []byte { return f.keys }

func (f *fakeSystem) Signals() <-chan os.Signal {
	if f.signals == nil {
		return make(chan os.Signal)
	}
	return f.signals
}

func (f *fakeSystem) Sleep(d time.Duration) {}

func (f *fakeSystem) out() string { return f.stdout.String() }

// feedKeys queues key chunks; closing it ends input.
func (f *fakeSystem) feedKeys(chunks ...string) {
	for _, c := range chunks {
		f.keys <- []byte(c)
	}
}
