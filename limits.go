package main

import "math"

// Limits holds every bound the program imposes on data it did not ask for.
// All the numbers live here and nowhere else; loaders, the renderer and the
// parsers read from a Limits value and never hard-code a cap.
type Limits struct {
	MaxTriangles int // hard ceiling on triangles; bounds memory (~300 bytes each)
	BytesPerTri  int // input bytes allowed per allowed triangle (read bound)

	// 3MF guards: compressed file size and total unpacked XML are each
	// capped at BytesPerTri3MF * MaxTriangles (the zip-bomb guard).
	BytesPerTri3MF int

	MaxTagBytes   int // one XML tag
	MaxLineBytes  int // one text line / XML text node
	MaxSceneObjs  int // objects a 3MF scene expands to (component bombs)
	MaxZipEntries int // entries in a 3MF zip

	RasterBudget int64 // samples rasterised per frame
	MaxFrameCols int
	MaxFrameRows int

	StdinPeek int // bytes read to detect the type of stdin data
}

// DefaultLimits returns the limits documented in the usage text and README.
func DefaultLimits() Limits {
	return Limits{
		MaxTriangles:   5_000_000,
		BytesPerTri:    300,
		BytesPerTri3MF: 100,
		MaxTagBytes:    64 << 10,
		MaxLineBytes:   1 << 20,
		MaxSceneObjs:   1_000_000,
		MaxZipEntries:  10_000,
		RasterBudget:   2_000_000_000,
		MaxFrameCols:   2000,
		MaxFrameRows:   1000,
		StdinPeek:      64 << 10,
	}
}

// MaxInputBytes is the total input size allowed for the given limits.
func (l Limits) MaxInputBytes() int64 {
	return int64(l.MaxTriangles) * int64(l.BytesPerTri)
}

// Max3MFBytes is the cap on either the compressed 3MF file or its unpacked XML.
func (l Limits) Max3MFBytes() int64 {
	return int64(l.MaxTriangles) * int64(l.BytesPerTri3MF)
}

// clampCoord rejects coordinates that are not finite or are so large that
// any downstream arithmetic could overflow. 1e15 model units is a thousand
// billion millimetres; nothing printable comes close.
const maxCoord = 1e15

func coordOK(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && math.Abs(v) <= maxCoord
}
