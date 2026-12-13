package main

import (
	"math"
)

// mat3 is a 3x3 row-major matrix.
type mat3 [9]float64

func matMul(a, b mat3) mat3 {
	var r mat3
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			r[i*3+j] = a[i*3]*b[j] + a[i*3+1]*b[3+j] + a[i*3+2]*b[6+j]
		}
	}
	return r
}

func matVec(m mat3, v Vec3) Vec3 {
	return Vec3{
		m[0]*v.X + m[1]*v.Y + m[2]*v.Z,
		m[3]*v.X + m[4]*v.Y + m[5]*v.Z,
		m[6]*v.X + m[7]*v.Y + m[8]*v.Z,
	}
}

func rotX(deg float64) mat3 {
	a := deg * math.Pi / 180
	c, s := math.Cos(a), math.Sin(a)
	return mat3{1, 0, 0, 0, c, -s, 0, s, c}
}

func rotY(deg float64) mat3 {
	a := deg * math.Pi / 180
	c, s := math.Cos(a), math.Sin(a)
	return mat3{c, 0, s, 0, 1, 0, -s, 0, c}
}

func rotZ(deg float64) mat3 {
	a := deg * math.Pi / 180
	c, s := math.Cos(a), math.Sin(a)
	return mat3{c, -s, 0, s, c, 0, 0, 0, 1}
}

// viewMatrix composes the base mapping (model Z up, front view) with the
// user's rotations, applied Z first, then Y, then X.
func viewMatrix(v View) mat3 {
	base := mat3{
		1, 0, 0,
		0, 0, 1,
		0, -1, 0,
	}
	return matMul(rotX(v.Rx), matMul(rotY(v.Ry), matMul(rotZ(v.Rz), base)))
}

// Frame is one rendered picture at sample resolution: 2 samples per
// character column and 4 per row.
type Frame struct {
	Cols, Rows int
	SW, SH     int
	Depth      []float32 // view-space z; -Inf where empty
	Face       []int32   // face index; -1 where empty
	Bright     []float32 // shading 0..1 where Face >= 0
	EdgeChar   []uint8   // 0 none, else 1..4 for '-', '|', '/', '\'
	Truncated  bool      // the raster budget ran out
	Shaded     bool      // true when the mode draws face shading (both, shade)
}

// lightDir is the view-space light: from the upper front left.
var lightDir = func() Vec3 {
	l := Vec3{-0.4, 0.55, 0.8}
	n := l.length()
	return l.scale(1 / n)
}()

func clamp01(f float64) float64 {
	if f < 0 {
		return 0
	}
	if f > 1 {
		return 1
	}
	return f
}

// renderFrame rasterises the model with the given view and options.
func renderFrame(model *Mesh, opts *Options) (*Frame, error) {
	cols := opts.cols
	rows := opts.rows
	if rows < 1 {
		rows = 1
	}
	M := viewMatrix(opts.view)
	R := model.Radius

	// Scale: samples per model unit. Zoom 1 fits the bounding sphere in the
	// frame. With auto rows, fit the width and let the rows follow.
	var s float64
	if opts.rowsAuto {
		s = opts.view.Zoom * float64(cols) / R
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, v := range model.Verts {
			y := matVec(M, v.sub(model.Center)).Y
			if y < lo {
				lo = y
			}
			if y > hi {
				hi = y
			}
		}
		span := (hi - lo) * s
		if math.IsInf(span, 0) || math.IsNaN(span) {
			return nil, errErr("model projection is degenerate")
		}
		rows = int(math.Ceil(span/4)) + 1
		if rows < 1 {
			rows = 1
		}
		if rows > opts.limits.MaxFrameRows {
			rows = opts.limits.MaxFrameRows
		}
	} else {
		s = opts.view.Zoom * math.Min(float64(2*cols), float64(4*rows)) / (2 * R)
	}
	if !(s > 0) || math.IsInf(s, 0) {
		return nil, errErr("view produces an unusable scale")
	}

	sw, sh := 2*cols, 4*rows
	fr := &Frame{
		Cols: cols, Rows: rows, SW: sw, SH: sh,
		Depth:    make([]float32, sw*sh),
		Face:     make([]int32, sw*sh),
		Bright:   make([]float32, sw*sh),
		EdgeChar: make([]uint8, sw*sh),
		Shaded:   opts.mode == ModeBoth || opts.mode == ModeShade,
	}
	for i := range fr.Depth {
		fr.Depth[i] = float32(math.Inf(-1))
		fr.Face[i] = -1
	}

	panX := opts.view.PanX * R * s
	panY := opts.view.PanY * R * s
	ox := float64(sw)/2 + panX
	oy := float64(sh)/2 + panY

	// Per-face shading and view-space normal z.
	faceBright := make([]float32, len(model.Tris))
	needSil := opts.mode == ModeBoth || opts.mode == ModeWire
	faceNZ := make([]float32, len(model.Tris))
	L := lightDir
	for i, n := range model.Normals {
		nv := matVec(M, n)
		b := nv.dot(L)
		if b < 0 {
			b = -b * 0.5 // dim back faces rather than blacking them out
		}
		faceBright[i] = float32(clamp01(b))
		if needSil {
			faceNZ[i] = float32(nv.Z)
		}
	}

	budget := opts.limits.RasterBudget
	var used int64
	tol := float32(R*1e-4 + 1e-9)
	cx, cy, cz := model.Center.X, model.Center.Y, model.Center.Z

	type pv struct{ gx, gy, z float64 }
	project := func(v Vec3) pv {
		p := matVec(M, Vec3{v.X - cx, v.Y - cy, v.Z - cz})
		return pv{
			gx: ox + p.X*s,
			gy: float64(sh) - (oy + p.Y*s), // grid rows run down
			z:  p.Z,
		}
	}

	var p0, p1, p2 pv
	for ti, t := range model.Tris {
		p0 = project(model.Verts[t[0]])
		p1 = project(model.Verts[t[1]])
		p2 = project(model.Verts[t[2]])
		used += 3
		if used > budget {
			fr.Truncated = true
			break
		}
		denom := (p1.gy-p2.gy)*(p0.gx-p2.gx) + (p2.gx-p1.gx)*(p0.gy-p2.gy)
		if denom > -1e-12 && denom < 1e-12 {
			continue // degenerate in screen space
		}
		x0 := int(math.Floor(min3(p0.gx, p1.gx, p2.gx)))
		x1 := int(math.Ceil(max3(p0.gx, p1.gx, p2.gx)))
		y0 := int(math.Floor(min3(p0.gy, p1.gy, p2.gy)))
		y1 := int(math.Ceil(max3(p0.gy, p1.gy, p2.gy)))
		if x0 < 0 {
			x0 = 0
		}
		if y0 < 0 {
			y0 = 0
		}
		if x1 >= sw {
			x1 = sw - 1
		}
		if y1 >= sh {
			y1 = sh - 1
		}
		if x1 < x0 || y1 < y0 {
			continue
		}
		invDenom := 1 / denom
		fi := int32(ti)
	bbox:
		for gy := y0; gy <= y1; gy++ {
			py := float64(gy) + 0.5
			row := gy * sw
			for gx := x0; gx <= x1; gx++ {
				used++
				if used > budget {
					fr.Truncated = true
					break bbox
				}
				px := float64(gx) + 0.5
				a := ((p1.gy-p2.gy)*(px-p2.gx) + (p2.gx-p1.gx)*(py-p2.gy)) * invDenom
				if a < 0 {
					continue
				}
				b := ((p2.gy-p0.gy)*(px-p2.gx) + (p0.gx-p2.gx)*(py-p2.gy)) * invDenom
				if b < 0 {
					continue
				}
				if 1-a-b < 0 {
					continue
				}
				z := float32(a*p0.z + b*p1.z + (1-a-b)*p2.z)
				idx := row + gx
				if z > fr.Depth[idx] {
					fr.Depth[idx] = z
					fr.Face[idx] = fi
					fr.Bright[idx] = faceBright[fi]
				}
			}
		}
	}

	// Edge drawing.
	drawEdges := func(edges []Edge, depthTest bool) {
		for _, e := range edges {
			a := project(model.Verts[e.A])
			bv := project(model.Verts[e.B])
			dx, dy := bv.gx-a.gx, bv.gy-a.gy
			steps := int(math.Max(math.Abs(dx), math.Abs(dy)))
			if steps < 1 {
				steps = 1
			}
			remain := budget - used
			if int64(steps) > remain {
				if remain < 0 {
					remain = 0
				}
				steps = int(remain)
				fr.Truncated = true
			}
			used += int64(steps) + 1
			// Direction character. Grid y runs down; a line going
			// down-right is a backslash.
			adx, ady := math.Abs(dx), math.Abs(dy)
			var ch uint8 = 1
			switch {
			case ady == 0:
				ch = 1 // '-'
			case adx == 0:
				ch = 2 // '|'
			case adx*2 <= ady:
				ch = 2 // '|'
			case ady*2 <= adx:
				ch = 1 // '-'
			case (dy > 0) == (dx > 0):
				ch = 4 // '\'
			default:
				ch = 3 // '/'
			}
			for k := 0; k <= steps; k++ {
				t := float64(k) / float64(steps)
				gx := int(a.gx + dx*t + 0.5)
				gy := int(a.gy + dy*t + 0.5)
				if gx < 0 || gx >= sw || gy < 0 || gy >= sh {
					continue
				}
				idx := gy*sw + gx
				if depthTest {
					z := float32(a.z + (bv.z-a.z)*t)
					if z < fr.Depth[idx]-tol {
						continue
					}
				}
				if fr.EdgeChar[idx] == 0 {
					fr.EdgeChar[idx] = ch
				}
			}
		}
	}

	switch opts.mode {
	case ModeBoth, ModeWire:
		drawEdges(model.FeatureEdges, true)
		var sil []Edge
		for _, p := range model.Pairs {
			if faceNZ[p.F1]*faceNZ[p.F2] < 0 {
				sil = append(sil, Edge{p.A, p.B})
			}
		}
		drawEdges(sil, true)
	case ModeMesh, ModeXray:
		drawEdges(model.AllEdges, opts.mode != ModeXray)
	case ModeShade:
	}

	return fr, nil
}

func min3(a, b, c float64) float64 { return math.Min(a, math.Min(b, c)) }
func max3(a, b, c float64) float64 { return math.Max(a, math.Max(b, c)) }
