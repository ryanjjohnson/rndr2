package main

import (
	"archive/zip"
	"bytes"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
)

// mat4 is a 4x4 row-major matrix.
type mat4 [16]float64

func mat4Ident() mat4 {
	return mat4{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
}

func mat4Mul(a, b mat4) mat4 {
	var r mat4
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			r[i*4+j] = a[i*4]*b[j] + a[i*4+1]*b[4+j] + a[i*4+2]*b[8+j] + a[i*4+3]*b[12+j]
		}
	}
	return r
}

func mat4Apply(m mat4, v Vec3) Vec3 {
	return Vec3{
		m[0]*v.X + m[1]*v.Y + m[2]*v.Z + m[3],
		m[4]*v.X + m[5]*v.Y + m[6]*v.Z + m[7],
		m[8]*v.X + m[9]*v.Y + m[10]*v.Z + m[11],
	}
}

// mat4FromTransform builds the matrix from the 12 values of a 3MF transform
// attribute. The reference implementation (lib3mf) stores them as
// m[row][col] = v[row + col*3], so the first nine values are the linear part
// column by column (x image, y image, z image) and the last three are the
// translation:
//
//	x' = v0*x + v3*y + v6*z + v9
//	y' = v1*x + v4*y + v7*z + v10
//	z' = v2*x + v5*y + v8*z + v11
func mat4FromTransform(v [12]float64) mat4 {
	return mat4{
		v[0], v[3], v[6], v[9],
		v[1], v[4], v[7], v[10],
		v[2], v[5], v[8], v[11],
		0, 0, 0, 1,
	}
}

func parseTransformAttr(s string) (mat4, error) {
	fields := strings.Fields(s)
	if len(fields) != 12 {
		return mat4{}, errErr("transform needs exactly 12 numbers, got %d", len(fields))
	}
	var v [12]float64
	for i, f := range fields {
		x, err := strconv.ParseFloat(f, 64)
		if err != nil {
			return mat4{}, errErr("bad number in transform: %q", sanitizeForPrint(f))
		}
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return mat4{}, errErr("transform number is not finite: %q", sanitizeForPrint(f))
		}
		v[i] = x
	}
	return mat4FromTransform(v), nil
}

// tmfBuildItem is one <item> of the build plate.
type tmfBuildItem struct {
	objID uint32
	xform mat4
}

// tmfComp is one <component> reference.
type tmfComp struct {
	objID uint32
	path  string // empty: same part
	xform mat4
}

// tmfObjDef is one <object>: a mesh, a components list, or neither.
type tmfObjDef struct {
	hasMesh bool
	verts   []Vec3
	tris    [][3]uint32
	comps   []tmfComp
}

// tmfPart is one parsed .model document.
type tmfPart struct {
	items   []tmfBuildItem
	objects map[uint32]*tmfObjDef
}

// parse3MF reads a 3MF package from r: a zip of XML holding the whole build
// plate. Build items with transforms, objects made of components, and meshes
// in separate part files are all supported. Nothing is extracted to disk:
// internal paths only ever select entries inside this zip.
func parse3MF(r io.Reader, name string, lim Limits, crease float64) (*Mesh, error) {
	cr := &countReader{r: r, lmt: lim.Max3MFBytes()}
	data, err := io.ReadAll(cr)
	if err != nil {
		return nil, errErr("%s: cannot read: %v", sanitizeForPrint(name), err)
	}
	if int64(len(data)) >= cr.lmt {
		return nil, errErr("%s: 3MF file exceeds %d bytes for the allowed triangle count (zip-bomb guard)",
			sanitizeForPrint(name), cr.lmt)
	}
	return parse3MFBytes(data, lim, crease)
}

func parse3MFBytes(data []byte, lim Limits, crease float64) (*Mesh, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errErr("not a valid 3MF zip: %v", err)
	}
	if len(zr.File) > lim.MaxZipEntries {
		return nil, errErr("3MF has %d entries, more than the limit of %d", len(zr.File), lim.MaxZipEntries)
	}
	entries := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/") {
			continue // directory
		}
		if _, dup := entries[f.Name]; !dup {
			entries[f.Name] = f
		}
	}

	loader := &tmfLoader{
		entries:  entries,
		cache:    map[string]*tmfPart{},
		lim:      lim,
		expanded: 0,
	}

	mainPart, err := loader.findMainPart()
	if err != nil {
		return nil, err
	}

	b := newMeshBuilder(4096)
	if err := loader.expand(mainPart, b, crease); err != nil {
		return nil, err
	}
	return b.finish(crease)
}

type tmfLoader struct {
	entries  map[string]*zip.File
	cache    map[string]*tmfPart
	lim      Limits
	expanded int64 // total unpacked bytes read so far
}

// readEntry returns an entry's unpacked bytes, capped by the total unpacked
// budget, and refuses DTDs. The declared uncompressed size is never trusted;
// the budget is checked while streaming. The entry is decompressed twice:
// once to measure it against the remaining budget without keeping anything,
// so a bomb is refused at a few KB of memory, and once into an exactly sized
// buffer, so the peak stays near the cap instead of near the cap plus the
// copies append growth would make on the way there.
func (l *tmfLoader) readEntry(f *zip.File) ([]byte, error) {
	n, err := l.measureEntry(f)
	if err != nil {
		return nil, err
	}
	rc, err := f.Open()
	if err != nil {
		return nil, errErr("cannot read 3MF part %s: %v", sanitizeForPrint(f.Name), err)
	}
	defer rc.Close()
	buf := make([]byte, n)
	if _, rerr := io.ReadFull(rc, buf); rerr != nil {
		if rerr == io.EOF || rerr == io.ErrUnexpectedEOF {
			return nil, errErr("cannot read 3MF part %s: part shrank between reads", sanitizeForPrint(f.Name))
		}
		return nil, errErr("cannot read 3MF part %s: %v", sanitizeForPrint(f.Name), rerr)
	}
	return l.checkPart(f, buf)
}

// measureEntry decompresses an entry without keeping it, counting it against
// the total unpacked budget and refusing to go past it.
func (l *tmfLoader) measureEntry(f *zip.File) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, errErr("cannot read 3MF part %s: %v", sanitizeForPrint(f.Name), err)
	}
	defer rc.Close()
	tmp := make([]byte, 32*1024)
	var n int64
	for {
		rn, rerr := rc.Read(tmp)
		if rn > 0 {
			n += int64(rn)
			l.expanded += int64(rn)
			if l.expanded > l.lim.Max3MFBytes() {
				return 0, errErr("3MF unpacked XML exceeds %d bytes (zip-bomb guard)", l.lim.Max3MFBytes())
			}
		}
		if rerr == io.EOF {
			return n, nil
		}
		if rerr != nil {
			return 0, errErr("cannot read 3MF part %s: %v", sanitizeForPrint(f.Name), rerr)
		}
		if rn == 0 {
			return 0, errErr("cannot read 3MF part %s: empty read", sanitizeForPrint(f.Name))
		}
	}
}

// checkPart refuses DTDs anywhere in any XML part.
func (l *tmfLoader) checkPart(f *zip.File, buf []byte) ([]byte, error) {
	if bytes.Contains(buf, []byte("<!DOCTYPE")) || bytes.Contains(buf, []byte("<!ENTITY")) {
		return nil, errErr("3MF part %s contains a DTD, which is not supported", sanitizeForPrint(f.Name))
	}
	return buf, nil
}

// resolvePart maps an internal path (from a component or a relationship) to
// an entry name inside this zip, refusing anything that leaves the package.
func (l *tmfLoader) resolvePart(target string) (string, error) {
	if target == "" {
		return "", errErr("empty internal path")
	}
	if strings.ContainsRune(target, '\\') {
		return "", errErr("internal path %q uses backslashes", sanitizeForPrint(target))
	}
	target = strings.TrimPrefix(target, "/")
	segs := strings.Split(target, "/")
	var clean []string
	for _, s := range segs {
		switch s {
		case "", ".":
			continue
		case "..":
			return "", errErr("internal path %q escapes the package", sanitizeForPrint(target))
		default:
			clean = append(clean, s)
		}
	}
	if len(clean) == 0 {
		return "", errErr("internal path %q selects nothing", sanitizeForPrint(target))
	}
	name := strings.Join(clean, "/")
	if _, ok := l.entries[name]; ok {
		return name, nil
	}
	return "", errErr("3MF references missing part %q", sanitizeForPrint(name))
}

// findMainPart locates the model document holding the build plate.
func (l *tmfLoader) findMainPart() (string, error) {
	// 1. The package relationship of type .../3dmodel.
	if f, ok := l.entries["_rels/.rels"]; ok {
		data, err := l.readEntry(f)
		if err != nil {
			return "", err
		}
		target, err := scanRelsMainPart(data)
		if err == nil {
			if name, rerr := l.resolvePart(target); rerr == nil {
				return name, nil
			}
		}
	}
	// 2. The conventional location.
	if _, ok := l.entries["3D/3dmodel.model"]; ok {
		return "3D/3dmodel.model", nil
	}
	// 3. Any .model part carrying build items, in a deterministic order.
	names := make([]string, 0, len(l.entries))
	for n := range l.entries {
		if strings.HasSuffix(strings.ToLower(n), ".model") {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		part, err := l.getPart(n)
		if err != nil {
			continue
		}
		if len(part.items) > 0 {
			return n, nil
		}
	}
	return "", errErr("3MF has no model part with a build plate")
}

// scanRelsMainPart finds the Target of the 3dmodel relationship.
func scanRelsMainPart(data []byte) (string, error) {
	sc := newXMLScanner(data, 64<<10, 1<<20)
	for {
		tok, err := sc.Next()
		if err != nil {
			return "", err
		}
		if tok.kind == tokEOF {
			break
		}
		if (tok.kind == tokStart || tok.kind == tokSelf) && tok.name == "Relationship" {
			if t, ok := tok.attr("Type"); ok && strings.HasSuffix(t, "/3dmodel") {
				if target, ok := tok.attr("Target"); ok {
					return target, nil
				}
			}
		}
	}
	return "", errErr("no 3dmodel relationship")
}

// getPart parses and caches one model part.
func (l *tmfLoader) getPart(name string) (*tmfPart, error) {
	if p, ok := l.cache[name]; ok {
		return p, nil
	}
	f, ok := l.entries[name]
	if !ok {
		return nil, errErr("3MF part %q not found", sanitizeForPrint(name))
	}
	data, err := l.readEntry(f)
	if err != nil {
		return nil, err
	}
	p, err := parseModelPart(data, l.lim)
	if err != nil {
		return nil, errErr("3MF part %s: %v", sanitizeForPrint(name), err)
	}
	l.cache[name] = p
	return p, nil
}

// parseModelPart extracts build items and object definitions from one
// .model document.
func parseModelPart(data []byte, lim Limits) (*tmfPart, error) {
	part := &tmfPart{objects: map[uint32]*tmfObjDef{}}
	sc := newXMLScanner(data, 64<<10, 1<<20)

	var (
		stack   []string
		curObj  *tmfObjDef
		inBuild bool
		inMesh  bool
		inVerts bool
		inTris  bool
		inComps bool
	)

	for {
		tok, err := sc.Next()
		if err != nil {
			return nil, err
		}
		switch tok.kind {
		case tokEOF:
			if curObj != nil {
				return nil, errErr("unterminated <object>")
			}
			return part, nil

		case tokEnd:
			if len(stack) > 0 && stack[len(stack)-1] == tok.name {
				stack = stack[:len(stack)-1]
			}
			switch tok.name {
			case "build":
				inBuild = false
			case "mesh":
				inMesh = false
				inVerts, inTris = false, false
			case "vertices":
				inVerts = false
			case "triangles":
				inTris = false
			case "components":
				inComps = false
			case "object":
				curObj = nil
			}
			continue

		case tokStart, tokSelf:
			closed := tok.kind == tokSelf
			if !closed {
				stack = append(stack, tok.name)
			}
			var err error
			switch tok.name {
			case "build":
				inBuild = true
			case "item":
				if inBuild {
					var it tmfBuildItem
					it, err = parseBuildItem(tok)
					if err == nil {
						part.items = append(part.items, it)
					}
				}
			case "object":
				idStr, ok := tok.attr("id")
				if !ok {
					err = errErr("<object> without id")
					break
				}
				id, cerr := strconv.ParseUint(idStr, 10, 32)
				if cerr != nil {
					err = errErr("bad object id %q", sanitizeForPrint(idStr))
					break
				}
				if _, dup := part.objects[uint32(id)]; dup {
					err = errErr("duplicate object id %d", id)
					break
				}
				curObj = &tmfObjDef{}
				part.objects[uint32(id)] = curObj
			case "mesh":
				if curObj == nil {
					err = errErr("<mesh> outside <object>")
					break
				}
				inMesh = true
				curObj.hasMesh = true
			case "vertices":
				inVerts = inMesh || curObj != nil
			case "triangles":
				inTris = inMesh || curObj != nil
			case "components":
				inComps = curObj != nil
			case "vertex":
				if curObj == nil || !inVerts {
					break
				}
				if len(curObj.verts) >= 3*lim.MaxTriangles {
					err = errErr("object has more vertices than the triangle limit allows (see --max-triangles)")
					break
				}
				var v Vec3
				v, err = parseVertexAttr(tok)
				if err == nil {
					curObj.verts = append(curObj.verts, v)
				}
			case "triangle":
				if curObj == nil || !inTris {
					break
				}
				var t [3]uint32
				t, err = parseTriangleAttr(tok, len(curObj.verts))
				if err == nil {
					curObj.tris = append(curObj.tris, t)
				}
			case "component":
				if curObj == nil || !inComps {
					break
				}
				var c tmfComp
				c, err = parseComponentAttr(tok)
				if err == nil {
					curObj.comps = append(curObj.comps, c)
				}
			}
			if err != nil {
				return nil, err
			}
			continue
		}
	}
}

func parseBuildItem(tok xmlToken) (tmfBuildItem, error) {
	var it tmfBuildItem
	idStr, ok := tok.attr("objectid")
	if !ok {
		return it, errErr("<item> without objectid")
	}
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		return it, errErr("bad objectid %q", sanitizeForPrint(idStr))
	}
	it.objID = uint32(id)
	if t, ok := tok.attr("transform"); ok {
		if it.xform, err = parseTransformAttr(t); err != nil {
			return it, err
		}
	} else {
		it.xform = mat4Ident()
	}
	return it, nil
}

func parseVertexAttr(tok xmlToken) (Vec3, error) {
	xs, ok := tok.attr("x")
	if !ok {
		return Vec3{}, errErr("<vertex> without x")
	}
	ys, ok := tok.attr("y")
	if !ok {
		return Vec3{}, errErr("<vertex> without y")
	}
	zs, ok := tok.attr("z")
	if !ok {
		return Vec3{}, errErr("<vertex> without z")
	}
	var v Vec3
	var err error
	if v.X, err = strconv.ParseFloat(xs, 64); err != nil {
		return Vec3{}, errErr("bad vertex x %q", sanitizeForPrint(xs))
	}
	if v.Y, err = strconv.ParseFloat(ys, 64); err != nil {
		return Vec3{}, errErr("bad vertex y %q", sanitizeForPrint(ys))
	}
	if v.Z, err = strconv.ParseFloat(zs, 64); err != nil {
		return Vec3{}, errErr("bad vertex z %q", sanitizeForPrint(zs))
	}
	if !coordOK(v.X) || !coordOK(v.Y) || !coordOK(v.Z) {
		return Vec3{}, errErr("vertex has a non-finite or enormous coordinate")
	}
	return v, nil
}

func parseTriangleAttr(tok xmlToken, nVerts int) ([3]uint32, error) {
	var t [3]uint32
	for k, name := range [3]string{"v1", "v2", "v3"} {
		s, ok := tok.attr(name)
		if !ok {
			return t, errErr("<triangle> without %s", name)
		}
		i, err := strconv.ParseUint(s, 10, 32)
		if err != nil {
			return t, errErr("bad %s %q", name, sanitizeForPrint(s))
		}
		if i >= uint64(nVerts) {
			return t, errErr("%s %d out of range (%d vertices)", name, i, nVerts)
		}
		t[k] = uint32(i)
	}
	return t, nil
}

func parseComponentAttr(tok xmlToken) (tmfComp, error) {
	var c tmfComp
	idStr, ok := tok.attr("objectid")
	if !ok {
		return c, errErr("<component> without objectid")
	}
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		return c, errErr("bad objectid %q", sanitizeForPrint(idStr))
	}
	c.objID = uint32(id)
	c.path, _ = tok.attr("path") // empty: same part
	if t, ok := tok.attr("transform"); ok {
		if c.xform, err = parseTransformAttr(t); err != nil {
			return c, err
		}
	} else {
		c.xform = mat4Ident()
	}
	return c, nil
}

// expand walks the build plate and instantiates every object into the mesh
// builder. It is iterative: component graphs can be deep or cyclic, and the
// object budget is what stops them.
func (l *tmfLoader) expand(mainPart string, b *meshBuilder, crease float64) error {
	part, err := l.getPart(mainPart)
	if err != nil {
		return err
	}
	if len(part.items) == 0 {
		return errErr("3MF build plate is empty")
	}
	type sitem struct {
		partName string
		objID    uint32
		xform    mat4
	}
	stack := make([]sitem, 0, len(part.items))
	budget := int64(l.lim.MaxSceneObjs)
	push := func(s sitem) error {
		budget--
		if budget < 0 {
			return errErr("3MF scene expands beyond %d objects (component bomb?)", l.lim.MaxSceneObjs)
		}
		stack = append(stack, s)
		return nil
	}
	for _, it := range part.items {
		if err := push(sitem{mainPart, it.objID, it.xform}); err != nil {
			return err
		}
	}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		p, err := l.getPart(top.partName)
		if err != nil {
			return err
		}
		obj := p.objects[top.objID]
		if obj == nil {
			return errErr("object %d not found in part %s", top.objID, sanitizeForPrint(top.partName))
		}
		if obj.hasMesh {
			if err := instantiateMesh(b, obj, top.xform, l.lim); err != nil {
				return err
			}
			continue
		}
		// Components object: every reference is one more scene object.
		for _, c := range obj.comps {
			targetPart := top.partName
			if c.path != "" {
				if targetPart, err = l.resolvePart(c.path); err != nil {
					return err
				}
			}
			if err := push(sitem{targetPart, c.objID, mat4Mul(top.xform, c.xform)}); err != nil {
				return err
			}
		}
	}
	return nil
}

func instantiateMesh(b *meshBuilder, obj *tmfObjDef, x mat4, lim Limits) error {
	if len(obj.tris) == 0 {
		return nil
	}
	if int64(len(b.m.Tris))+int64(len(obj.tris)) > int64(lim.MaxTriangles) {
		return errErr("model has more triangles than the limit of %d (see --max-triangles)", lim.MaxTriangles)
	}
	for _, t := range obj.tris {
		var idx [3]uint32
		for k := 0; k < 3; k++ {
			v := mat4Apply(x, obj.verts[t[k]])
			if !coordOK(v.X) || !coordOK(v.Y) || !coordOK(v.Z) {
				return errErr("transformed vertex is non-finite or enormous")
			}
			i, err := b.addVertex(v)
			if err != nil {
				return err
			}
			idx[k] = i
		}
		b.addTriangle(idx[0], idx[1], idx[2])
	}
	return nil
}
