package cera

import (
	"errors"
	"math"
	"testing"
)

func TestRegionTargetPlacement(t *testing.T) {
	d := editOpen(t, buildPDFCatalog("", []string{"10 10 20 20 re f"}, "/CropBox [2 5 100 160] /Rotate 90 /UserUnit 2"))
	p, _ := d.Page(0)
	for _, a := range []int{0, 90, 180, 270} {
		q := p.Rotated(a)
		r := Rect{12, 22, 51, 72}
		link, err := q.RegionTarget(r)
		if err != nil {
			t.Fatal(err)
		}
		dest, ok := q.Destination(link)
		if !ok || dest.Fit != "FitR" || dest.Rect != r {
			t.Fatal(a, dest)
		}
	}
	for _, r := range []Rect{{}, {0, 0, math.NaN(), 12}, {2, 5, 5000, 44}} {
		if _, err := p.RegionTarget(r); err == nil {
			t.Fatal(r)
		}
	}
	e := NewEditor()
	if err := e.AddPage(0, 500, 360); err != nil {
		t.Fatal(err)
	}
	r := Rect{30, 40, 340, 236}
	var draw error
	if err := e.Draw(0, true, func(c *Canvas) {
		c.Tag(ContentTag{Role: "Figure", Alt: "original"}, func() { draw = c.DrawPage(d, 0, r) })
	}); err != nil || draw != nil {
		t.Fatal(err, draw)
	}
	out := editOpen(t, editSave(t, e))
	q, _ := out.Page(0)
	stop := errors.New("stop")
	err := q.VisitFormPlacements(t.Context(), func(v FormPlacement) error {
		if v.Bounds != r || v.MCID < 0 {
			t.Fatal(v)
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
}
