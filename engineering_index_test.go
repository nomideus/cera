package cera

import (
	"context"
	"errors"
	"math"
	"testing"
)

func TestEngineeringSpatialIndex(t *testing.T) {
	// One very large paint rectangle would foil an object-level index.
	obj := VectorObject{Bounds: Rect{0, 0, 1024, 1024}}
	for y := range 128 {
		for x := range 128 {
			a, b := float64(x*8), float64(y*8)
			obj.Paths = append(obj.Paths, []VectorPoint{{a, b}, {a + 6, b}})
		}
	}
	v := &VectorDrawing{Objects: []VectorObject{obj}, Width: 1024, Height: 1024}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := v.buildIndex(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := v.buildIndex(t.Context()); err != nil {
		t.Fatal(err)
	}
	plain := *v
	plain.spatial = nil
	for _, p := range []VectorPoint{{3, .1}, {511.9, 512}, {1022, 1016}, {120, 380}, {301, 880}} {
		visits := 0
		v.nearEdges(p, .5, func(int, []VectorPoint, int) { visits++ })
		if visits > 64 {
			t.Fatal("unrelated leaves visited", p, visits)
		}
		got, want := v.Snap(p, .5), plain.Snap(p, .5)
		if got != want {
			t.Fatal(p, got, want)
		}
	}
}

func TestEngineeringScaleBar(t *testing.T) {
	doc := editOpen(t, buildPDF([]string{"0 0 m 20 20 l S"}, "/Rotate 90"))
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.VectorDrawing(t.Context(), nil)
	if err != nil || v.spatial == nil {
		t.Fatal(err, "missing edge index")
	}
	pts := []VectorPoint{{10, 40}, {70, 120}}
	scale, err := v.Calibrate(pts[0], pts[1], 50, "mm")
	if err != nil {
		t.Fatal(err)
	}
	value, unit, err := v.Measure("ruler", pts, scale)
	if err != nil || value != 50 || unit != "mm" {
		t.Fatal(value, unit, err)
	}
	if _, err := v.RulerStrokes([]VectorPoint{pts[0], pts[0]}); err == nil {
		t.Fatal("zero length")
	}
	want, err := v.RulerStrokes(pts)
	if err != nil || len(want) != 7 {
		t.Fatal(want, err)
	}
	editor := doc.Edit()
	if err := editor.AddDimension(0, "ruler", pts, "0 - 50 mm"); err != nil {
		t.Fatal(err)
	}
	page, err := editOpen(t, editSave(t, editor)).Page(0)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, a := range page.Annotations() {
		if a.Subtype != "Ink" && a.Subtype != "FreeText" {
			continue
		}
		if !a.CanEdit() || a.Markup.Subject != "Scale bar" || a.Contents != "0 - 50 mm" {
			t.Fatal(a)
		}
		found++
		if a.Subtype == "FreeText" {
			continue
		}
		got := a.Markup.Ink
		if len(got) != len(want) {
			t.Fatal(got)
		}
		for i, line := range got {
			if len(line) != 2 {
				t.Fatal(line)
			}
			for j, q := range line {
				for k, x := range q {
					if math.Abs(want[i][j][k]-x) > .001 {
						t.Fatal(i, j, q, want[i][j])
					}
				}
			}
		}
	}
	if found != 2 {
		t.Fatal(found)
	}
}
