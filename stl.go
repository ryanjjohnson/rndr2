package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"strconv"
	"strings"
)

// countReader caps how many bytes a loader may read.
type countReader struct {
	r   io.Reader
	n   int64
	lmt int64
}

func (c *countReader) Read(p []byte) (int, error) {
	remain := c.lmt - c.n
	if remain <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > remain {
		p = p[:remain]
	}
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// readAllCapped reads r, refusing more than lim.MaxInputBytes bytes.
func readAllCapped(r io.Reader, lim Limits) ([]byte, error) {
	cr := &countReader{r: r, lmt: lim.MaxInputBytes()}
	data, err := io.ReadAll(cr)
	if err != nil {
		return nil, errErr("cannot read model: %v", err)
	}
	if int64(len(data)) >= cr.lmt {
		return nil, errErr("input too large for the allowed triangle count (see --max-triangles)")
	}
	return data, nil
}

// parseSTL parses a complete STL (binary or ASCII) from r.
func parseSTL(r io.Reader, name string, lim Limits, crease float64) (*Mesh, error) {
	data, err := readAllCapped(r, lim)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errErr("%s: empty file", sanitizeForPrint(name))
	}
	return decideAndParseSTL(data, name, lim, crease)
}

// decideAndParseSTL picks binary or ASCII for a complete buffer and parses.
func decideAndParseSTL(data []byte, name string, lim Limits, crease float64) (*Mesh, error) {
	// The binary layout is exact: 84 + 50*n bytes. The triangle count is
	// checked by the binary parser so the error can name the limit.
	fitsBinary := len(data) >= 84 && (len(data)-84)%50 == 0
	ascii := looksASCIIStl(data)

	if fitsBinary {
		headerCount := int64(binary.LittleEndian.Uint32(data[80:84]))
		derived := int64((len(data) - 84) / 50)
		if headerCount == derived && !ascii {
			return parseBinarySTL(data, lim, crease)
		}
		if !ascii {
			// The header count may lie; the size is the truth.
			return parseBinarySTL(data, lim, crease)
		}
		if m, aerr := parseASCIIStl(data, lim, crease); aerr == nil {
			return m, nil
		}
		// Looks like ASCII but is not: fall back to the binary layout.
		return parseBinarySTL(data, lim, crease)
	}
	if ascii {
		return parseASCIIStl(data, lim, crease)
	}
	// The head-based detector can misfile an OBJ as STL when the face lines
	// all sit beyond the detection window (a 39 MB real-world OBJ had 250k
	// vertices before its first face). The full buffer is here, so re-check
	// the OBJ rules over all of it — but only for text: binary record data
	// must keep reporting the format it failed as.
	if looksOBJ(data) && printableFrac(data[:minLen(len(data), 1<<20)]) >= objTextFrac {
		return parseOBJ(bytes.NewReader(data), name, lim, crease)
	}
	return nil, errErr("%s: unrecognised model format", sanitizeForPrint(name))
}

// looksASCIIStl reports whether the head of the data reads like ASCII STL.
func looksASCIIStl(data []byte) bool {
	head := data[:minLen(len(data), 512)]
	low := strings.ToLower(string(head))
	return strings.Contains(low, "facet") || strings.Contains(low, "endsolid")
}

func minLen(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func parseBinarySTL(data []byte, lim Limits, crease float64) (*Mesh, error) {
	n := int64(len(data))
	if n < 84 || (n-84)%50 != 0 {
		return nil, errErr("not a binary STL")
	}
	count := (n - 84) / 50
	if count > int64(lim.MaxTriangles) {
		return nil, errErr("STL has %d triangles, more than the limit of %d (see --max-triangles)",
			count, lim.MaxTriangles)
	}
	b := newMeshBuilder(int(count)/2 + 16)
	off := 84
	f32 := func(i int) float64 {
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(data[off+i*4:])))
	}
	for t := int64(0); t < count; t++ {
		// Record: 12 float32 (normal + 3 vertices) + uint16 attribute count.
		// The normal is recomputed from the vertices, so only the vertices
		// are converted; hostile bytes in the normal never reach arithmetic.
		var idx [3]uint32
		for k := 0; k < 3; k++ {
			v := Vec3{f32(3 + k*3), f32(4 + k*3), f32(5 + k*3)}
			if !coordOK(v.X) || !coordOK(v.Y) || !coordOK(v.Z) {
				return nil, errErr("STL triangle %d has a non-finite or enormous coordinate", t)
			}
			i, err := b.addVertex(v)
			if err != nil {
				return nil, err
			}
			idx[k] = i
		}
		b.addTriangle(idx[0], idx[1], idx[2])
		off += 50
	}
	return b.finish(crease)
}

// parseASCIIStl parses ASCII STL from a complete buffer with a tolerant
// token state machine. Lines are capped at lim.MaxLineBytes.
func parseASCIIStl(data []byte, lim Limits, crease float64) (*Mesh, error) {
	return parseASCIIStlStream(bytes.NewReader(data), lim, crease)
}

// parseASCIIStlStream parses ASCII STL from a stream, capping total input at
// the input cap and lines at lim.MaxLineBytes. It stops at the first
// "endsolid", so a valid model never needs the rest of the stream.
func parseASCIIStlStream(r io.Reader, lim Limits, crease float64) (*Mesh, error) {
	b := newMeshBuilder(4096)
	cr := &countReader{r: r, lmt: lim.MaxInputBytes()}
	sc := bufio.NewScanner(cr)
	sc.Buffer(make([]byte, 0, 64*1024), lim.MaxLineBytes)

	var cur [3]Vec3
	nverts := 0
	inFacet := false

	closeFacet := func() error {
		if !inFacet {
			return nil
		}
		inFacet = false
		if nverts != 3 {
			return errErr("STL facet has %d vertices (ASCII STL needs exactly 3)", nverts)
		}
		if len(b.m.Tris) >= lim.MaxTriangles {
			return errErr("STL has more triangles than the limit of %d (see --max-triangles)",
				lim.MaxTriangles)
		}
		var idx [3]uint32
		for k := 0; k < 3; k++ {
			i, err := b.addVertex(cur[k])
			if err != nil {
				return err
			}
			idx[k] = i
		}
		if !b.addTriangle(idx[0], idx[1], idx[2]) {
			return errErr("STL facet is degenerate")
		}
		nverts = 0
		return nil
	}

	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		for i := 0; i < len(fields); i++ {
			switch strings.ToLower(fields[i]) {
			case "facet":
				if err := closeFacet(); err != nil {
					return nil, err
				}
				inFacet = true
				nverts = 0
			case "normal":
				i += minLen(3, len(fields)-i-1) // values ignored; recomputed
			case "vertex":
				if !inFacet {
					return nil, errErr("STL vertex outside a facet")
				}
				if nverts >= 3 {
					return nil, errErr("STL facet has more than 3 vertices")
				}
				if i+3 >= len(fields) {
					return nil, errErr("STL vertex line is truncated")
				}
				var v Vec3
				var err error
				if v.X, err = parseSTLFloat(fields[i+1]); err != nil {
					return nil, err
				}
				if v.Y, err = parseSTLFloat(fields[i+2]); err != nil {
					return nil, err
				}
				if v.Z, err = parseSTLFloat(fields[i+3]); err != nil {
					return nil, err
				}
				cur[nverts] = v
				nverts++
				i += 3
			case "endfacet":
				if err := closeFacet(); err != nil {
					return nil, err
				}
			case "endsolid":
				if err := closeFacet(); err != nil {
					return nil, err
				}
				if len(b.m.Tris) == 0 {
					return nil, errErr("ASCII STL has no facets")
				}
				return b.finish(crease)
			case "solid", "outer", "loop", "endloop":
				// Structure words; nothing to do.
			}
		}
	}
	if err := sc.Err(); err != nil {
		if err == bufio.ErrTooLong {
			return nil, errErr("STL line exceeds %d bytes", lim.MaxLineBytes)
		}
		return nil, errErr("cannot read STL: %v", err)
	}
	if cr.n >= cr.lmt {
		return nil, errErr("input too large for the allowed triangle count (see --max-triangles)")
	}
	if err := closeFacet(); err != nil {
		return nil, err
	}
	if len(b.m.Tris) == 0 {
		return nil, errErr("not an ASCII STL")
	}
	return b.finish(crease)
}

// parseBinarySTLStream reads exactly one binary STL from r: an 84-byte header
// followed by exactly the declared number of 50-byte records. The declared
// count is validated before any bulk read and trailing data is ignored, so an
// endless or hostile stream cannot exhaust memory.
func parseBinarySTLStream(r io.Reader, name string, lim Limits, crease float64) (*Mesh, error) {
	var hdr [84]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil, errErr("%s: too little data for a binary STL", sanitizeForPrint(name))
		}
		return nil, errErr("%s: cannot read: %v", sanitizeForPrint(name), err)
	}
	count := int64(binary.LittleEndian.Uint32(hdr[80:84]))
	if count == 0 {
		return nil, errErr("%s: STL has no triangles", sanitizeForPrint(name))
	}
	if count > int64(lim.MaxTriangles) {
		return nil, errErr("STL has %d triangles, more than the limit of %d (see --max-triangles)",
			count, lim.MaxTriangles)
	}
	data := make([]byte, 84, 84+int(count)*50)
	copy(data, hdr[:])
	body := make([]byte, int(count)*50)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, errErr("%s: truncated binary STL (wanted %d records)", sanitizeForPrint(name), count)
	}
	data = append(data, body...)
	return parseBinarySTL(data, lim, crease)
}

// objScanWindow bounds how far a stream misfiled as binary STL is scanned
// for OBJ evidence. The scan buffers what it reads, so the window is the
// memory cost of the rescue: 64 MiB covers every real-world model seen (the
// worst found has its first face 24 MiB in) and stays modest for hostile
// streams, which are refused after the scan without further allocation. A
// model whose first face sits beyond the window still loads from a file,
// where the whole input is read and re-checked.
const objScanWindow = 64 << 20

// objTextFrac is the fraction of printable text data misfiled as binary STL
// must show before it is re-read as OBJ. Real OBJ files are essentially all
// printable; binary record data is mostly non-printable floats.
const objTextFrac = 0.95

// printableFrac is the fraction of bytes that are printable text or newline,
// carriage return or tab.
func printableFrac(b []byte) float64 {
	if len(b) == 0 {
		return 0
	}
	n := 0
	for _, c := range b {
		if c == '\n' || c == '\r' || c == '\t' || (c >= 0x20 && c <= 0x7e) {
			n++
		}
	}
	return float64(n) / float64(len(b))
}

// misfiledObjStream rescues an OBJ that detection filed as binary STL because
// its face lines all sat beyond the detection window. br sits before an
// impossible binary header (peeked, not consumed). It reads a bounded prefix
// and requires both a line opening a face ("f" then space or tab at the line
// start) and overwhelmingly printable text, which binary record data never
// is. On success it parses the whole stream, prefix first; on any doubt it
// has consumed nothing and reports false, so the caller's binary path emits
// the original error. A parse error of a stream that is clearly OBJ is
// reported instead, because it is the more truthful failure.
func misfiledObjStream(br *bufio.Reader, lim Limits, crease float64) (*Mesh, error, bool) {
	const chunk = 32 << 10
	const (
		stLineStart = iota // expecting the first byte of a line
		stMidLine          // anywhere else in a line
		stAfterF           // the line's first byte was 'f'
	)
	var buf []byte
	tmp := make([]byte, chunk)
	scanned, printable := 0, 0
	found := false
	state := stLineStart
	for scanned < objScanWindow {
		want := objScanWindow - scanned
		if want > chunk {
			want = chunk
		}
		n, err := br.Read(tmp[:want])
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			scanned += n
			for _, c := range tmp[:n] {
				if c == '\n' || c == '\r' || c == '\t' || (c >= 0x20 && c <= 0x7e) {
					printable++
				}
				switch state {
				case stLineStart:
					if c == '\n' {
						break
					}
					state = stMidLine
					if c == 'f' {
						state = stAfterF
					}
				case stMidLine:
					if c == '\n' {
						state = stLineStart
					}
				case stAfterF:
					if c == ' ' || c == '\t' {
						found = true
					}
					if c == '\n' {
						state = stLineStart
					} else {
						state = stMidLine
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	if !found || scanned == 0 || float64(printable)/float64(scanned) < objTextFrac {
		return nil, nil, false
	}
	m, err := parseOBJ(io.MultiReader(bytes.NewReader(buf), br), "-", lim, crease)
	if err != nil {
		return nil, err, true
	}
	return m, nil, true
}

func parseSTLFloat(s string) (float64, error) {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, errErr("bad number in STL: %q", sanitizeForPrint(s))
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, errErr("STL number is not finite: %q", sanitizeForPrint(s))
	}
	return f, nil
}
