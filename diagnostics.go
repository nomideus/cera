package cera

import "math"

// RenderDiagnostic locates one operation that was omitted or approximated.
// Coordinates are in device pixels at the requested scale, before clipping.
// A display list includes candidates in all layers and annotation modes, even
// when their paint is suppressed. Operator numbers are local to the recording.
type RenderDiagnostic struct {
	Feature    string
	Operation  int
	Bounds     Rect
	Annotation int // original /Annots index, -1 for page operators
}

// Diagnostics may be truncated. Stats.Unsupported and Errors always contain
// the full counts. Keep pathological documents from expanding the display list.
const maxDiagnostics = 256

func (s *Stats) locate(key string, r Rect, annotation int) {
	if len(s.Diagnostics) >= maxDiagnostics || !(r.X0 < r.X1 && r.Y0 < r.Y1) ||
		math.IsInf(r.X0, 0) || math.IsInf(r.Y0, 0) || math.IsInf(r.X1, 0) || math.IsInf(r.Y1, 0) {
		return
	}
	s.Diagnostics = append(s.Diagnostics, RenderDiagnostic{key, s.Ops, r, annotation})
}

// ZoomRange is one /Zoom condition on a layer (in document order, zero
// based). All conditions must hold. The upper bound may be +Inf.
type ZoomRange struct {
	Layer    int
	Min, Max float64 // inclusive minimum, exclusive maximum
}

// ZoomRanges returns an independent copy of the unresolved conditions. A
// caller can identify interval changes without re-opening pages at every zoom.
func (v Visibility) ZoomRanges() []ZoomRange {
	out := make([]ZoomRange, len(v.zoom))
	for i, z := range v.zoom {
		out[i] = ZoomRange{z.ocg, z.min, z.max}
	}
	return out
}
