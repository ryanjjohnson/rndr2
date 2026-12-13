package main

import (
	"encoding/binary"
	"math"
	"sort"
)

// Vec3 is a point or direction in model space.
type Vec3 struct{ X, Y, Z float64 }

func (a Vec3) sub(b Vec3) Vec3      { return Vec3{a.X - b.X, a.Y - b.Y, a.Z - b.Z} }
func (a Vec3) add(b Vec3) Vec3      { return Vec3{a.X + b.X, a.Y + b.Y, a.Z + b.Z} }
func (a Vec3) scale(f float64) Vec3 { return Vec3{a.X * f, a.Y * f, a.Z * f} }
func (a Vec3) dot(b Vec3) float64   { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }
func (a Vec3) cross(b Vec3) Vec3 {
	return Vec3{a.Y*b.Z - a.Z*b.Y, a.Z*b.X - a.X*b.Z, a.X*b.Y - a.Y*b.X}
}
func (a Vec3) length() float64 { return math.Sqrt(a.dot(a)) }

// Mesh is a welded triangle soup ready to render.
type Mesh struct {
	Verts   []Vec3
	Tris    [][3]uint32
	Normals []Vec3 // unit face normals, model space

	Center Vec3    // bounding-sphere centre
	Radius float64 // bounding-sphere radius; > 0 for any non-degenerate mesh

	// AllEdges is every unique edge of the triangle soup, sorted by key.
	AllEdges []Edge
	// Pairs holds edges shared by exactly two faces, with the face indices,
	// used to find silhouette edges per frame.
	Pairs []EdgePair
	// FeatureEdges are boundary, crease and non-manifold edges.
	FeatureEdges []Edge
}

// Edge is a pair of vertex indices, A < B.
type Edge struct{ A, B uint32 }

// EdgePair is an edge shared by exactly two faces.
type EdgePair struct {
	A, B   uint32
	F1, F2 uint32
}

func edgeKey(a, b uint32) uint64 {
	if a > b {
		a, b = b, a
	}
	return uint64(a)<<32 | uint64(b)
}

// weldMap is an open-addressing hash map from 24-byte vertex bit patterns to
// vertex indices, keyed with a per-run random seed so that file data cannot
// engineer hash collisions (hash flooding).
type weldMap struct {
	seed uint64
	keys [][]byte // nil slot = empty
	vals []uint32
	n    int
	cap  uint64
}

func newWeldMap(initial int) *weldMap {
	c := uint64(16)
	for c < uint64(initial)*2 {
		c <<= 1
	}
	return &weldMap{
		seed: randomSeed(),
		keys: make([][]byte, c),
		vals: make([]uint32, c),
		cap:  c,
	}
}

// addOrGet returns the index stored for key. The first time the key is seen
// it is inserted with value val and added is true.
func (m *weldMap) addOrGet(key []byte, val uint32) (uint32, bool) {
	h := m.hash(key) & (m.cap - 1)
	for {
		k := m.keys[h]
		if k == nil {
			m.insert(h, key, val)
			return val, true
		}
		if string(k) == string(key) {
			return m.vals[h], false
		}
		h = (h + 1) & (m.cap - 1)
	}
}

// insert places key at slot h, probing past occupied ones. The probe is
// what makes grow() safe: it rehashes every key into its home slot, and
// two home slots can coincide; writing without probing would silently
// overwrite the earlier key and lose its weld.
func (m *weldMap) insert(h uint64, key []byte, val uint32) {
	for m.keys[h] != nil {
		h = (h + 1) & (m.cap - 1)
	}
	cp := make([]byte, len(key))
	copy(cp, key)
	m.keys[h] = cp
	m.vals[h] = val
	m.n++
	if m.n*2 >= int(m.cap) {
		m.grow()
	}
}

func (m *weldMap) grow() {
	oldK, oldV := m.keys, m.vals
	m.cap *= 2
	m.keys = make([][]byte, m.cap)
	m.vals = make([]uint32, m.cap)
	m.n = 0
	for i, k := range oldK {
		if k != nil {
			m.insert(m.hash(k)&(m.cap-1), k, oldV[i])
		}
	}
}

func (m *weldMap) hash(b []byte) uint64 {
	// FNV-1a mixed with the per-run seed, then a final avalanche step.
	h := uint64(0xcbf29ce484222325) ^ m.seed
	for _, c := range b {
		h ^= uint64(c)
		h *= 0x100000001b3
	}
	h ^= m.seed >> 32
	h *= 0x9E3779B97F4A7C15
	h ^= h >> 29
	h *= 0xBF58476D1CE4E5B9
	h ^= h >> 32
	return h
}

// randomSeed returns a fresh 64-bit seed from the OS.
func randomSeed() uint64 {
	var b [8]byte
	if _, err := randomRead(b[:]); err != nil {
		// Fall back to something varied; never happens in practice.
		return 0x2545F4914F6CDD1D ^ uint64(nowNano())
	}
	return binary.LittleEndian.Uint64(b[:])
}

func vecKey(v Vec3) [24]byte {
	var k [24]byte
	binary.LittleEndian.PutUint64(k[0:], math.Float64bits(v.X))
	binary.LittleEndian.PutUint64(k[8:], math.Float64bits(v.Y))
	binary.LittleEndian.PutUint64(k[16:], math.Float64bits(v.Z))
	return k
}

// meshBuilder accumulates vertices and triangles while welding duplicates.
type meshBuilder struct {
	m    Mesh
	weld *weldMap
	buf  [24]byte
}

func newMeshBuilder(estTris int) *meshBuilder {
	return &meshBuilder{weld: newWeldMap(estTris)}
}

// addVertex welds v and returns its index, appending it if new. Callers
// must have checked coordOK on every component.
func (b *meshBuilder) addVertex(v Vec3) (uint32, error) {
	if uint64(len(b.m.Verts)) >= math.MaxUint32 {
		return 0, errErr("too many vertices") // unreachable under the input caps
	}
	b.buf = vecKey(v)
	idx, inserted := b.weld.addOrGet(b.buf[:], uint32(len(b.m.Verts)))
	if inserted {
		b.m.Verts = append(b.m.Verts, v)
	}
	return idx, nil
}

// addTriangle appends a triangle; degenerate ones (repeated index, which
// always means zero area after welding) are dropped.
func (b *meshBuilder) addTriangle(a, bb, c uint32) bool {
	if a == bb || bb == c || a == c {
		return false
	}
	b.m.Tris = append(b.m.Tris, [3]uint32{a, bb, c})
	return true
}

// finish computes normals, bounds and edge adjacency.
func (b *meshBuilder) finish(creaseDeg float64) (*Mesh, error) {
	m := &b.m
	if len(m.Tris) == 0 {
		return nil, errErr("model has no triangles")
	}
	n := len(m.Tris)

	// Face normals.
	m.Normals = make([]Vec3, n)
	for i, t := range m.Tris {
		a, bb, c := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
		nv := bb.sub(a).cross(c.sub(a))
		l := nv.length()
		if !math.IsInf(l, 0) && l > 0 {
			nv = nv.scale(1 / l)
		}
		if !coordOK(nv.X) || !coordOK(nv.Y) || !coordOK(nv.Z) {
			return nil, errErr("model has degenerate normals")
		}
		m.Normals[i] = nv
	}

	// Bounding sphere.
	minV, maxV := m.Verts[0], m.Verts[0]
	for _, v := range m.Verts[1:] {
		minV = Vec3{math.Min(minV.X, v.X), math.Min(minV.Y, v.Y), math.Min(minV.Z, v.Z)}
		maxV = Vec3{math.Max(maxV.X, v.X), math.Max(maxV.Y, v.Y), math.Max(maxV.Z, v.Z)}
	}
	m.Center = Vec3{(minV.X + maxV.X) / 2, (minV.Y + maxV.Y) / 2, (minV.Z + maxV.Z) / 2}
	r2 := 0.0
	for _, v := range m.Verts {
		d := v.sub(m.Center)
		if dd := d.dot(d); dd > r2 {
			r2 = dd
		}
	}
	m.Radius = math.Sqrt(r2)
	if m.Radius <= 0 || math.IsInf(m.Radius, 0) {
		return nil, errErr("model is degenerate (zero size)")
	}

	// Edge adjacency by sorting (safe against any hash attack, and cheap).
	type rec struct {
		key uint64
		f   uint32
	}
	recs := make([]rec, 0, n*3)
	for i, t := range m.Tris {
		recs = append(recs, rec{edgeKey(t[0], t[1]), uint32(i)})
		recs = append(recs, rec{edgeKey(t[1], t[2]), uint32(i)})
		recs = append(recs, rec{edgeKey(t[0], t[2]), uint32(i)})
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].key < recs[j].key })

	creaseRad := creaseDeg * math.Pi / 180
	m.AllEdges = make([]Edge, 0, len(recs)/2)
	m.Pairs = make([]EdgePair, 0, len(recs)/2)
	i := 0
	for i < len(recs) {
		j := i + 1
		for j < len(recs) && recs[j].key == recs[i].key {
			j++
		}
		a := uint32(recs[i].key >> 32)
		bv := uint32(recs[i].key & 0xffffffff)
		m.AllEdges = append(m.AllEdges, Edge{a, bv})
		switch j - i {
		case 1:
			// Boundary edge of an open mesh: always a feature edge.
			m.FeatureEdges = append(m.FeatureEdges, Edge{a, bv})
		case 2:
			f1, f2 := recs[i].f, recs[i+1].f
			m.Pairs = append(m.Pairs, EdgePair{a, bv, f1, f2})
			ang := dihedral(m.Normals[f1], m.Normals[f2])
			if ang > creaseRad {
				m.FeatureEdges = append(m.FeatureEdges, Edge{a, bv})
			}
		default:
			// Non-manifold edge: draw it, it marks a crack or overlap.
			m.FeatureEdges = append(m.FeatureEdges, Edge{a, bv})
		}
		i = j
	}
	return m, nil
}

func dihedral(n1, n2 Vec3) float64 {
	d := n1.dot(n2)
	if d > 1 {
		d = 1
	}
	if d < -1 {
		d = -1
	}
	return math.Acos(d)
}
