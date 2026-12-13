package main

import (
	"io"
	"os"
	"os/signal"
	"time"
)

// System is everything the program touches beyond its own logic: arguments,
// streams, environment, files and the terminal. Run() takes a System and
// uses nothing else, so tests and fuzzers can drive the real program against
// a fake terminal and disk.
type System interface {
	// Args returns the command line arguments, without argv[0].
	Args() []string
	// Env returns the value of an environment variable ("").
	Env(key string) string
	// IsTTY reports whether standard output is attached to a terminal.
	IsTTY() bool
	// TermSize returns the terminal size in columns and rows.
	TermSize() (cols, rows int, ok bool)

	// Open opens a file for reading.
	Open(name string) (io.ReadCloser, error)
	// Create creates or truncates a file for writing.
	Create(name string) (io.WriteCloser, error)
	// Getwd returns the current working directory.
	Getwd() (string, error)
	// TempDir returns the directory to fall back to for saving.
	TempDir() string
	// ReadDirNames lists the names in a directory (used only to pick a
	// numbered save name; errors mean "treat the directory as unusable").
	ReadDirNames(dir string) ([]string, error)

	// Stdin, Stdout, Stderr are the program's streams.
	Stdin() io.Reader
	Stdout() io.Writer
	Stderr() io.Writer

	// OpenTTY opens the controlling terminal for reading (interactive
	// keys when standard input is a pipe) .
	OpenTTY() (io.ReadCloser, error)
	// MakeRaw puts the terminal into raw mode for interactive use and
	// returns a function that restores it. It must be safe to call once.
	MakeRaw() (restore func(), err error)
	// Keys delivers keyboard input in chunks; the channel is closed when
	// input ends.
	Keys() <-chan []byte

	// Signals delivers the signals the interactive loop must survive.
	Signals() <-chan os.Signal
	// Sleep pauses (tests make this instant).
	Sleep(d time.Duration)
}

// realSystem is the System backed by this process and this machine.
type realSystem struct {
	args    []string
	sigCh   chan os.Signal
	keySrc  io.ReadCloser // lazily opened /dev/tty when stdin is not a tty
	ttyFile *os.File      // kept open while raw mode is set on it
	keysCh  chan []byte
	rawDone bool
}

// NewRealSystem returns the System for normal operation.
func NewRealSystem() System {
	rs := &realSystem{args: os.Args[1:]}
	rs.sigCh = make(chan os.Signal, 16)
	signal.Notify(rs.sigCh, sigList()...)
	return rs
}

func (r *realSystem) Args() []string                             { return r.args }
func (r *realSystem) Env(key string) string                      { return os.Getenv(key) }
func (r *realSystem) IsTTY() bool                                { return isTerminal(os.Stdout.Fd()) }
func (r *realSystem) Stdin() io.Reader                           { return os.Stdin }
func (r *realSystem) Stdout() io.Writer                          { return os.Stdout }
func (r *realSystem) Stderr() io.Writer                          { return os.Stderr }
func (r *realSystem) Open(name string) (io.ReadCloser, error)    { return os.Open(name) }
func (r *realSystem) Create(name string) (io.WriteCloser, error) { return os.Create(name) }
func (r *realSystem) Getwd() (string, error)                     { return os.Getwd() }
func (r *realSystem) TempDir() string                            { return os.TempDir() }
func (r *realSystem) Sleep(d time.Duration)                      { time.Sleep(d) }
func (r *realSystem) Signals() <-chan os.Signal                  { return r.sigCh }

func (r *realSystem) TermSize() (int, int, bool) { return termSize(os.Stdout.Fd()) }

func (r *realSystem) ReadDirNames(dir string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(ents))
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names, nil
}

func (r *realSystem) OpenTTY() (io.ReadCloser, error) {
	if r.keySrc == nil {
		if isTerminal(os.Stdin.Fd()) {
			r.keySrc = os.Stdin
		} else {
			f, err := os.Open("/dev/tty")
			if err != nil {
				return nil, errErr("cannot open terminal for keyboard input: %w", err)
			}
			r.keySrc = f
		}
	}
	return r.keySrc, nil
}

func (r *realSystem) MakeRaw() (func(), error) {
	if r.rawDone {
		return func() {}, nil
	}
	fd := os.Stdin.Fd()
	if !isTerminal(fd) {
		// Keys come from /dev/tty; raw mode applies there. The file must
		// stay open while the mode is set, so keep a reference.
		f, err := os.Open("/dev/tty")
		if err != nil {
			return nil, errErr("cannot open terminal: %v", err)
		}
		r.ttyFile = f
		fd = f.Fd()
	}
	restore, err := makeRaw(int(fd))
	if err != nil {
		return nil, err
	}
	r.rawDone = true
	return restore, nil
}

func (r *realSystem) Keys() <-chan []byte {
	if r.keysCh == nil {
		r.keysCh = make(chan []byte, 16)
		src, err := r.OpenTTY()
		if err != nil {
			close(r.keysCh)
			return r.keysCh
		}
		go func() {
			defer close(r.keysCh)
			defer src.Close()
			buf := make([]byte, 64)
			for {
				n, err := src.Read(buf)
				if n > 0 {
					c := make([]byte, n)
					copy(c, buf[:n])
					r.keysCh <- c
				}
				if err != nil {
					return
				}
			}
		}()
	}
	return r.keysCh
}
