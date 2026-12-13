package main

import (
	"archive/zip"
	"bytes"
	"math"
	"sort"
	"strings"
	"testing"
)

// build3MFZip packs name->content into a zip in memory, in a deterministic
// order. It is the test's 3MF file writer.
func build3MFZip(files map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		w, err := zw.Create(n)
		if err != nil {
			panic(err)
		}
		if _, err := w.Write([]byte(files[n])); err != nil {
			panic(err)
		}
	}
	if err := zw.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

const relsXML = `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Target="3D/3dmodel.model" Id="rel0" Type="http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel"/>
</Relationships>`

// tetraModel is a tetrahedron: 4 vertices, 4 triangles.
const tetraModel = `<?xml version="1.0" encoding="UTF-8"?>
<model unit="millimeter" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">
  <resources>
    <object id="1" type="model">
      <mesh>
        <vertices>
          <vertex x="0" y="0" z="0"/>
          <vertex x="1" y="0" z="0"/>
          <vertex x="0" y="1" z="0"/>
          <vertex x="0" y="0" z="1"/>
        </vertices>
        <triangles>
          <triangle v1="0" v2="2" v3="1"/>
          <triangle v1="0" v2="1" v3="3"/>
          <triangle v1="1" v2="2" v3="3"/>
          <triangle v1="2" v2="0" v3="3"/>
        </triangles>
      </mesh>
    </object>
  </resources>
  <build>
    <item objectid="1"/>
  </build>
</model>`

func parse3MFBytesForTest(t *testing.T, data []byte, lim Limits) (*Mesh, error) {
	t.Helper()
	return parse3MF(bytes.NewReader(data), "test.3mf", lim, 30)
}

func TestParse3MFMinimal(t *testing.T) {
	data := build3MFZip(map[string]string{
		"_rels/.rels":         relsXML,
		"3D/3dmodel.model":    tetraModel,
		"[Content_Types].xml": `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`,
	})
	m, err := parse3MFBytesForTest(t, data, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Verts) != 4 {
		t.Fatalf("want 4 vertices, got %d", len(m.Verts))
	}
	if len(m.Tris) != 4 {
		t.Fatalf("want 4 triangles, got %d", len(m.Tris))
	}
}

func TestParse3MFMainPartFallbacks(t *testing.T) {
	// No relationship file: the conventional location still works.
	m, err := parse3MFBytesForTest(t, build3MFZip(map[string]string{
		"3D/3dmodel.model": tetraModel,
	}), DefaultLimits())
	if err != nil {
		t.Fatalf("fallback 2 failed: %v", err)
	}
	if len(m.Tris) != 4 {
		t.Fatalf("want 4 triangles, got %d", len(m.Tris))
	}
	// No conventional location either: any .model part with build items.
	m, err = parse3MFBytesForTest(t, build3MFZip(map[string]string{
		"weird/place.model": tetraModel,
	}), DefaultLimits())
	if err != nil {
		t.Fatalf("fallback 3 failed: %v", err)
	}
	if len(m.Tris) != 4 {
		t.Fatalf("want 4 triangles, got %d", len(m.Tris))
	}
}

func TestParse3MFItemTransform(t *testing.T) {
	model := strings.Replace(tetraModel, `<item objectid="1"/>`,
		`<item objectid="1" transform="1 0 0 0 1 0 0 0 1 10 20 30"/>`, 1)
	m, err := parse3MFBytesForTest(t, build3MFZip(map[string]string{
		"_rels/.rels":      relsXML,
		"3D/3dmodel.model": model,
	}), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Tris) != 4 {
		t.Fatalf("want 4 triangles, got %d", len(m.Tris))
	}
	// Translation by (10,20,30): the vertex originally at the origin must
	// now sit at (10,20,30).
	found := false
	for _, v := range m.Verts {
		if math.Abs(v.X-10) < 1e-9 && math.Abs(v.Y-20) < 1e-9 && math.Abs(v.Z-30) < 1e-9 {
			found = true
		}
	}
	if !found {
		t.Fatalf("translation not applied: %+v", m.Verts)
	}
}

func TestParse3MFTransformConvention(t *testing.T) {
	// The 12 values are the linear part column by column (x image, y image,
	// z image) then translation. A 90-degree rotation about z maps
	// (1,0,0) to (0,1,0).
	m4 := mat4FromTransform([12]float64{0, 1, 0, -1, 0, 0, 0, 0, 1, 0, 0, 0})
	got := mat4Apply(m4, Vec3{1, 0, 0})
	if math.Abs(got.X) > 1e-12 || math.Abs(got.Y-1) > 1e-12 || math.Abs(got.Z) > 1e-12 {
		t.Fatalf("z-rotation convention wrong: got %+v", got)
	}
	// And the whole pipeline: a build item rotating the tetra about z.
	model := strings.Replace(tetraModel, `<item objectid="1"/>`,
		`<item objectid="1" transform="0 1 0 -1 0 0 0 0 1 0 0 0"/>`, 1)
	m, err := parse3MFBytesForTest(t, build3MFZip(map[string]string{
		"_rels/.rels":      relsXML,
		"3D/3dmodel.model": model,
	}), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	// Vertex (1,0,0) must now be at (0,1,0).
	found := false
	for _, v := range m.Verts {
		if math.Abs(v.X) < 1e-9 && math.Abs(v.Y-1) < 1e-9 && math.Abs(v.Z) < 1e-9 {
			found = true
		}
	}
	if !found {
		t.Fatalf("rotation not applied: %+v", m.Verts)
	}
}

func TestParse3MFComponentSamePart(t *testing.T) {
	model := `<?xml version="1.0" encoding="UTF-8"?>
<model xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">
  <resources>
    <object id="1" type="model">
      <mesh>
        <vertices>
          <vertex x="0" y="0" z="0"/>
          <vertex x="1" y="0" z="0"/>
          <vertex x="0" y="1" z="0"/>
        </vertices>
        <triangles>
          <triangle v1="0" v2="1" v3="2"/>
        </triangles>
      </mesh>
    </object>
    <object id="2" type="model">
      <components>
        <component objectid="1"/>
        <component objectid="1"/>
      </components>
    </object>
  </resources>
  <build>
    <item objectid="2"/>
  </build>
</model>`
	m, err := parse3MFBytesForTest(t, build3MFZip(map[string]string{
		"_rels/.rels":      relsXML,
		"3D/3dmodel.model": model,
	}), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Tris) != 2 {
		t.Fatalf("want 2 triangles, got %d", len(m.Tris))
	}
	// Two overlapping instances weld to the source's vertices.
	if len(m.Verts) != 3 {
		t.Fatalf("overlapping instances should weld to 3 vertices, got %d", len(m.Verts))
	}
}

func TestParse3MFComponentOtherPart(t *testing.T) {
	part := `<?xml version="1.0" encoding="UTF-8"?>
<model xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">
  <resources>
    <object id="1" type="model">
      <mesh>
        <vertices>
          <vertex x="0" y="0" z="0"/>
          <vertex x="1" y="0" z="0"/>
          <vertex x="0" y="1" z="0"/>
        </vertices>
        <triangles>
          <triangle v1="0" v2="1" v3="2"/>
        </triangles>
      </mesh>
    </object>
  </resources>
</model>`
	main := `<?xml version="1.0" encoding="UTF-8"?>
<model xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">
  <resources>
    <object id="1" type="model">
      <components>
        <component objectid="1" path="/3D/Objects/other.model" transform="1 0 0 0 1 0 0 0 1 5 0 0"/>
      </components>
    </object>
  </resources>
  <build>
    <item objectid="1"/>
  </build>
</model>`
	m, err := parse3MFBytesForTest(t, build3MFZip(map[string]string{
		"_rels/.rels":            relsXML,
		"3D/3dmodel.model":       main,
		"3D/Objects/other.model": part,
	}), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Tris) != 1 {
		t.Fatalf("want 1 triangle, got %d", len(m.Tris))
	}
	found := false
	for _, v := range m.Verts {
		if math.Abs(v.X-5) < 1e-9 {
			found = true
		}
	}
	if !found {
		t.Fatalf("cross-part transform not applied: %+v", m.Verts)
	}
}

func TestParse3MFRejects(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		lim   func(Limits) Limits
	}{
		{
			name: "not-a-zip",
			files: map[string]string{
				"_rels/.rels": relsXML,
			},
			lim: nil,
		},
		{
			name: "dtd",
			files: map[string]string{
				"_rels/.rels":      relsXML,
				"3D/3dmodel.model": "<!DOCTYPE model [<!ENTITY x \"y\">]>" + tetraModel,
			},
			lim: nil,
		},
		{
			name: "empty-build",
			files: map[string]string{
				"_rels/.rels":      relsXML,
				"3D/3dmodel.model": strings.Replace(tetraModel, `<item objectid="1"/>`, "", 1),
			},
			lim: nil,
		},
		{
			name: "missing-object",
			files: map[string]string{
				"_rels/.rels":      relsXML,
				"3D/3dmodel.model": strings.Replace(tetraModel, `objectid="1"`, `objectid="9"`, 1),
			},
			lim: nil,
		},
		{
			name: "triangle-index-out-of-range",
			files: map[string]string{
				"_rels/.rels":      relsXML,
				"3D/3dmodel.model": strings.Replace(tetraModel, `v1="0" v2="2" v3="1"`, `v1="0" v2="99" v3="1"`, 1),
			},
			lim: nil,
		},
		{
			name: "transform-wrong-count",
			files: map[string]string{
				"_rels/.rels": relsXML,
				"3D/3dmodel.model": strings.Replace(tetraModel, `<item objectid="1"/>`,
					`<item objectid="1" transform="1 0 0 0 1 0 0 0 1 10 20"/>`, 1),
			},
			lim: nil,
		},
		{
			name: "transform-nan",
			files: map[string]string{
				"_rels/.rels": relsXML,
				"3D/3dmodel.model": strings.Replace(tetraModel, `<item objectid="1"/>`,
					`<item objectid="1" transform="nan 0 0 0 1 0 0 0 1 0 0 0"/>`, 1),
			},
			lim: nil,
		},
		{
			name: "vertex-enormous",
			files: map[string]string{
				"_rels/.rels":      relsXML,
				"3D/3dmodel.model": strings.Replace(tetraModel, `x="1" y="0" z="0"`, `x="1e30" y="0" z="0"`, 1),
			},
			lim: nil,
		},
		{
			name: "component-path-escape",
			files: map[string]string{
				"_rels/.rels": relsXML,
				"3D/3dmodel.model": `<?xml version="1.0" encoding="UTF-8"?>
<model xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">
  <resources>
    <object id="1" type="model">
      <components>
        <component objectid="1" path="../evil.model"/>
      </components>
    </object>
  </resources>
  <build>
    <item objectid="1"/>
  </build>
</model>`,
			},
			lim: nil,
		},
		{
			name: "component-missing-part",
			files: map[string]string{
				"_rels/.rels": relsXML,
				"3D/3dmodel.model": `<?xml version="1.0" encoding="UTF-8"?>
<model xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">
  <resources>
    <object id="1" type="model">
      <components>
        <component objectid="1" path="nope.model"/>
      </components>
    </object>
  </resources>
  <build>
    <item objectid="1"/>
  </build>
</model>`,
			},
			lim: nil,
		},
		{
			name: "too-many-triangles",
			files: map[string]string{
				"_rels/.rels":      relsXML,
				"3D/3dmodel.model": tetraModel,
			},
			lim: func(l Limits) Limits { l.MaxTriangles = 2; return l },
		},
		{
			name: "too-many-zip-entries",
			files: map[string]string{
				"_rels/.rels":      relsXML,
				"3D/3dmodel.model": tetraModel,
				"extra/a":          "a",
				"extra/b":          "b",
			},
			lim: func(l Limits) Limits { l.MaxZipEntries = 2; return l },
		},
	}
	for _, c := range cases {
		data := build3MFZip(c.files)
		if c.name == "not-a-zip" {
			data = append([]byte("PK\x03\x04"), []byte(strings.Repeat("garbage", 100))...)
		}
		lim := DefaultLimits()
		if c.lim != nil {
			lim = c.lim(lim)
		}
		_, err := parse3MFBytesForTest(t, data, lim)
		if err == nil {
			t.Fatalf("%s: expected rejection", c.name)
		}
	}
}

func TestParse3MFZipBomb(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxTriangles = 10 // unpacked budget: 10 * 100 = 1000 bytes
	// A part full of highly compressible zeros: tiny compressed, huge
	// unpacked.
	big := strings.Repeat("\x00", 100*1024)
	model := `<?xml version="1.0" encoding="UTF-8"?>
<model xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">
  <resources>` + big + `</resources>
</model>`
	_, err := parse3MFBytesForTest(t, build3MFZip(map[string]string{
		"_rels/.rels":      relsXML,
		"3D/3dmodel.model": model,
	}), lim)
	if err == nil {
		t.Fatal("expected zip-bomb guard to refuse")
	}
	if !strings.Contains(err.Error(), "zip-bomb") {
		t.Fatalf("error should mention the zip-bomb guard: %v", err)
	}
}

func TestParse3MFComponentBomb(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxSceneObjs = 50
	// An object that references itself: expansion never ends, the budget
	// must stop it.
	model := `<?xml version="1.0" encoding="UTF-8"?>
<model xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">
  <resources>
    <object id="1" type="model">
      <components>
        <component objectid="1"/>
      </components>
    </object>
  </resources>
  <build>
    <item objectid="1"/>
  </build>
</model>`
	_, err := parse3MFBytesForTest(t, build3MFZip(map[string]string{
		"_rels/.rels":      relsXML,
		"3D/3dmodel.model": model,
	}), lim)
	if err == nil {
		t.Fatal("expected component bomb to be refused")
	}
	if !strings.Contains(err.Error(), "component bomb") {
		t.Fatalf("error should mention the component bomb: %v", err)
	}
}
