package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

// version is injected at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	os.Exit(Run(NewRealSystem()))
}

// errErr builds an error with a formatted message. It is used throughout so
// that every error the program can produce goes through one place.
func errErr(format string, args ...any) error {
	return fmt.Errorf(format, args...)
}

// Run is the whole program: parse, load, render, print or go interactive.
// It returns the process exit code. Every byte written goes through sys, so
// tests and fuzzers see exactly what a user would.
func Run(sys System) int {
	opts, err := parseArgs(sys)
	if err != nil {
		if isUsageError(err) {
			fmt.Fprintln(sys.Stderr(), "rndr2:", sanitizeForPrint(err.Error()))
			fmt.Fprint(sys.Stderr(), usageText)
			return 2
		}
		fmt.Fprintln(sys.Stderr(), "rndr2:", sanitizeForPrint(err.Error()))
		return 1
	}
	if opts.showVersion {
		fmt.Fprintf(sys.Stdout(), "rndr2 %s\n", version)
		return 0
	}
	if opts.showHelp {
		fmt.Fprint(sys.Stdout(), usageText)
		return 0
	}

	model, err := loadModel(sys, opts)
	if err != nil {
		fmt.Fprintln(sys.Stderr(), "rndr2:", sanitizeForPrint(err.Error()))
		return 1
	}

	if opts.interactive {
		return runInteractive(sys, opts, model)
	}
	frame, err := renderFrame(model, opts)
	if err != nil {
		fmt.Fprintln(sys.Stderr(), "rndr2:", sanitizeForPrint(err.Error()))
		return 1
	}
	data := opts.encoder.Encode(frame)
	if opts.outFile != "" {
		f, err := sys.Create(opts.outFile)
		if err != nil {
			fmt.Fprintln(sys.Stderr(), "rndr2:", sanitizeForPrint(err.Error()))
			return 1
		}
		_, werr := f.Write(data)
		cerr := f.Close()
		if werr != nil {
			fmt.Fprintln(sys.Stderr(), "rndr2: cannot write", sanitizeForPrint(opts.outFile)+":", sanitizeForPrint(werr.Error()))
			return 1
		}
		if cerr != nil {
			fmt.Fprintln(sys.Stderr(), "rndr2: cannot close", sanitizeForPrint(opts.outFile)+":", sanitizeForPrint(cerr.Error()))
			return 1
		}
		return 0
	}
	if _, err := sys.Stdout().Write(data); err != nil {
		if err != io.ErrClosedPipe && !strings.Contains(err.Error(), "broken pipe") {
			fmt.Fprintln(sys.Stderr(), "rndr2:", sanitizeForPrint(err.Error()))
			return 1
		}
	}
	return 0
}

// sanitizeForPrint removes control characters and truncates a string so it is
// safe to put in an error message or a file name: no escape sequences, no
// terminal control, bounded length.
func sanitizeForPrint(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range s {
		if i >= 200 {
			b.WriteString("...")
			break
		}
		if r == '\n' {
			b.WriteString(" ")
			continue
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			continue // drop control characters entirely
		}
		b.WriteRune(r)
	}
	out := b.String()
	if utf8.ValidString(out) {
		return out
	}
	return strings.ToValidUTF8(out, "?")
}

// sanitizeFileName derives a file name from a model name: path separators,
// control characters and leading dots or dashes removed, capped in length.
func sanitizeFileName(name string) string {
	// Base name only.
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range name {
		if r == '/' || r == '\\' || r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimLeft(b.String(), ".-")
	if out == "" {
		out = "model"
	}
	if len(out) > 100 {
		out = out[:100]
	}
	return out
}
