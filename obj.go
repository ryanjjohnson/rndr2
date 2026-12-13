package main

import (
	"bufio"
	"io"
	"strconv"
	"strings"
)

// parseOBJ parses a Wavefront OBJ: vertices and faces, negative (relative)
// indices, polygons triangulated; everything else ignored. Lines are capped
// at lim.MaxLineBytes; the total input at the input cap.
func parseOBJ(r io.Reader, name string, lim Limits, crease float64) (*Mesh, error) {
	b := newMeshBuilder(4096)
	cr := &countReader{r: r, lmt: lim.MaxInputBytes()}
	sc := bufio.NewScanner(cr)
	sc.Buffer(make([]byte, 0, 64*1024), lim.MaxLineBytes)

	nVerts := 0
	nTris := 0
	sawVertex := false
	sawFace := false
	var vertMap []uint32 // OBJ v-line position -> welded mesh vertex index

	for sc.Scan() {
		line := sc.Text()
		// Strip comments.
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "v":
			if len(fields) < 4 {
				return nil, errErr("%s: vertex line is truncated", sanitizeForPrint(name))
			}
			var v Vec3
			var err error
			if v.X, err = parseOBJFloat(fields[1]); err != nil {
				return nil, errErr("%s: %v", sanitizeForPrint(name), err)
			}
			if v.Y, err = parseOBJFloat(fields[2]); err != nil {
				return nil, errErr("%s: %v", sanitizeForPrint(name), err)
			}
			if v.Z, err = parseOBJFloat(fields[3]); err != nil {
				return nil, errErr("%s: %v", sanitizeForPrint(name), err)
			}
			if !coordOK(v.X) || !coordOK(v.Y) || !coordOK(v.Z) {
				return nil, errErr("%s: vertex has a non-finite or enormous coordinate", sanitizeForPrint(name))
			}
			welded, err := b.addVertex(v)
			if err != nil {
				return nil, err
			}
			vertMap = append(vertMap, welded)
			nVerts++
			sawVertex = true
		case "f":
			if len(fields) < 4 {
				return nil, errErr("%s: face line is truncated", sanitizeForPrint(name))
			}
			if nTris+len(fields)-3 > lim.MaxTriangles {
				return nil, errErr("%s: model has more triangles than the limit of %d (see --max-triangles)",
					sanitizeForPrint(name), lim.MaxTriangles)
			}
			idxs := make([]uint32, 0, len(fields)-1)
			for _, tok := range fields[1:] {
				pos, err := objIndex(tok, nVerts)
				if err != nil {
					return nil, errErr("%s: %v", sanitizeForPrint(name), err)
				}
				idxs = append(idxs, vertMap[pos])
			}
			// Fan triangulation.
			for k := 1; k+1 < len(idxs); k++ {
				b.addTriangle(idxs[0], idxs[k], idxs[k+1])
				nTris++
			}
			sawFace = true
		default:
			// vn, vt, g, o, s, usemtl, mtllib, ...: ignored.
		}
	}
	if err := sc.Err(); err != nil {
		if err == bufio.ErrTooLong {
			return nil, errErr("%s: line exceeds %d bytes", sanitizeForPrint(name), lim.MaxLineBytes)
		}
		if cr.n >= cr.lmt {
			return nil, errErr("input too large for the allowed triangle count (see --max-triangles)")
		}
		return nil, errErr("%s: cannot read: %v", sanitizeForPrint(name), err)
	}
	if cr.n >= cr.lmt {
		return nil, errErr("input too large for the allowed triangle count (see --max-triangles)")
	}
	if !sawVertex || !sawFace {
		return nil, errErr("%s: not an OBJ file (no vertices and faces found)", sanitizeForPrint(name))
	}
	return b.finish(crease)
}

// objIndex parses one OBJ face token: v, v/vt, v/vt/vn or v//vn, with
// optional negative (relative) indices. Returns a 0-based vertex index.
func objIndex(tok string, nVerts int) (uint32, error) {
	// Take the part before the first slash.
	if i := strings.IndexByte(tok, '/'); i >= 0 {
		tok = tok[:i]
	}
	n, err := strconv.Atoi(tok)
	if err != nil {
		return 0, errErr("bad face index %q", sanitizeForPrint(tok))
	}
	if n < 0 {
		// Relative: -1 is the most recent vertex.
		n = nVerts + n
	} else {
		n-- // OBJ indices are 1-based
	}
	if n < 0 || n >= nVerts {
		return 0, errErr("face index %d out of range (%d vertices)", n+1, nVerts)
	}
	return uint32(n), nil
}

func parseOBJFloat(s string) (float64, error) {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, errErr("bad number %q", sanitizeForPrint(s))
	}
	return f, nil
}
