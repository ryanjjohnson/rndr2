package main

import (
	"bufio"
	"io"
)

// loadModel reads and parses the model named by opts (or stdin).
func loadModel(sys System, opts *Options) (*Mesh, error) {
	if opts.hasFile {
		f, err := sys.Open(opts.file)
		if err != nil {
			return nil, errErr("cannot open %s: %v", sanitizeForPrint(opts.file), err)
		}
		defer f.Close()
		return parseSTL(f, opts.file, opts.limits, opts.crease)
	}
	return loadModelStdin(sys, opts)
}

// loadModelStdin reads a model from standard input, detecting its type from
// the data. Stage 4 fills this in; until then it reports clearly.
func loadModelStdin(sys System, opts *Options) (*Mesh, error) {
	return nil, errErr("stdin input is not available in this build")
}

// peekReader wraps a reader so the first bytes can be inspected without
// consuming them.
type peekReader struct {
	br  *bufio.Reader
	off int
}

func newPeekReader(r io.Reader) *peekReader {
	return &peekReader{br: bufio.NewReader(r)}
}

func (p *peekReader) Peek(n int) ([]byte, error) { return p.br.Peek(n) }

func (p *peekReader) Read(b []byte) (int, error) { return p.br.Read(b) }
