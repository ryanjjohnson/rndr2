package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
)

// loadModel reads and parses the model named by opts (or stdin). The format
// is detected from the data itself, never from the file name.
func loadModel(sys System, opts *Options) (*Mesh, error) {
	if opts.hasFile {
		f, err := sys.Open(opts.file)
		if err != nil {
			return nil, errErr("cannot open %s: %v", sanitizeForPrint(opts.file), err)
		}
		defer f.Close()
		return loadModelContent(f, opts.file, opts)
	}
	return loadModelStdin(sys, opts)
}

// formatKind is the detected container of a model.
type formatKind int

const (
	fmtSTLBinary formatKind = iota // no other markers: binary STL candidate
	fmtSTLText                     // ASCII STL markers present
	fmtOBJ                         // vertex and face lines present
	fmt3MF                         // zip container
)

// detectFormat classifies the first bytes of a model. It works on any
// prefix: detection only needs enough bytes to see the magic or first lines.
func detectFormat(head []byte) formatKind {
	if len(head) >= 2 && head[0] == 'P' && head[1] == 'K' {
		return fmt3MF
	}
	if looksASCIIStl(head) {
		return fmtSTLText
	}
	if looksOBJ(head) {
		return fmtOBJ
	}
	return fmtSTLBinary
}

// looksOBJ reports whether the data has at least one "v" line and one "f"
// line, the minimum an OBJ needs to describe geometry.
func looksOBJ(head []byte) bool {
	sawV, sawF := false, false
	// Iterate line by line instead of splitting the whole buffer: the OBJ
	// fallback in decideAndParseSTL scans up to the full input cap.
	for len(head) > 0 {
		var line []byte
		if i := bytes.IndexByte(head, '\n'); i >= 0 {
			line, head = head[:i], head[i+1:]
		} else {
			line, head = head, nil
		}
		line = bytes.TrimSpace(line)
		if len(line) < 2 || line[0] == '#' {
			continue
		}
		if line[1] != ' ' && line[1] != '\t' {
			continue
		}
		switch line[0] {
		case 'v':
			sawV = true
		case 'f':
			sawF = true
		}
		if sawV && sawF {
			return true
		}
	}
	return false
}

// loadModelContent detects and parses from r. The first StdinPeek bytes drive
// detection and are kept, not re-read.
func loadModelContent(r io.Reader, name string, opts *Options) (*Mesh, error) {
	lim := opts.limits
	br := bufio.NewReaderSize(r, lim.StdinPeek)
	head, _ := br.Peek(lim.StdinPeek)
	switch detectFormat(head) {
	case fmt3MF:
		return parse3MF(br, name, lim, opts.crease)
	case fmtOBJ:
		return parseOBJ(br, name, lim, opts.crease)
	}
	// STL: the binary layout check wants the complete buffer. Peek did not
	// consume the head, so reading from the start of br yields the whole
	// file exactly once; the cap is the ordinary input cap.
	cr := &countReader{r: br, lmt: lim.MaxInputBytes()}
	data, err := io.ReadAll(cr)
	if err != nil {
		return nil, errErr("cannot read model: %v", err)
	}
	if cr.n >= cr.lmt {
		return nil, errErr("input too large for the allowed triangle count (see --max-triangles)")
	}
	if len(data) == 0 {
		return nil, errErr("%s: empty file", sanitizeForPrint(name))
	}
	return decideAndParseSTL(data, name, lim, opts.crease)
}

// loadModelStdin reads a model from standard input. Detection uses the first
// StdinPeek bytes. A binary STL is then read to exactly its declared length,
// so trailing data is ignored and an endless stream cannot exhaust memory.
func loadModelStdin(sys System, opts *Options) (*Mesh, error) {
	lim := opts.limits
	br := bufio.NewReaderSize(sys.Stdin(), lim.StdinPeek)
	head, _ := br.Peek(lim.StdinPeek)
	if len(head) == 0 {
		return nil, errErr("no model on stdin")
	}
	switch detectFormat(head) {
	case fmt3MF:
		return parse3MF(br, "-", lim, opts.crease)
	case fmtOBJ:
		return parseOBJ(br, "-", lim, opts.crease)
	case fmtSTLText:
		return parseASCIIStlStream(br, lim, opts.crease)
	default:
		// The binary stream validates its header before consuming any
		// records, so a lying count on an endless stream is refused
		// fast. But detection can misfile an OBJ whose face lines all
		// sit beyond the window: peek the header first, and if the
		// triangle count is impossible, scan a bounded prefix for OBJ
		// evidence before streaming records.
		if h, perr := br.Peek(84); perr == nil {
			if n := int64(binary.LittleEndian.Uint32(h[80:84])); n > int64(lim.MaxTriangles) {
				if m, em, isObj := misfiledObjStream(br, lim, opts.crease); isObj {
					if em != nil {
						return nil, em
					}
					return m, nil
				}
				// The scan consumed the stream, so the binary parser
				// cannot re-read its header; report the error it would
				// have reported, since an impossible count always
				// fails there before any record is read.
				return nil, errErr("STL has %d triangles, more than the limit of %d (see --max-triangles)",
					n, lim.MaxTriangles)
			}
		}
		return parseBinarySTLStream(br, "-", lim, opts.crease)
	}
}
