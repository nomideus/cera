package cera

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestEngineeringDrawing(t *testing.T) {
	const data = "1 0 0 RG 1 w 10 50 m 150 50 l S 0 0 1 RG 100 10 m 100 90 l S 160 20 10 10 re f"
	doc := editOpen(t, buildPDF([]string{data}, "/VP [<< /BBox [0 0 200 100] /Measure << /Subtype /RL /R (1:50) /X [<< /U (mm) /C 2 >>] >> >>]"))
	p, _ := doc.Page(0)
	v, err := p.VectorDrawing(t.Context(), nil)
	if err != nil || len(v.Objects) != 3 || len(v.Scales) != 1 || v.Scales[0].X != 2 {
		t.Fatal(v, err)
	}
	for want, at := range map[string]VectorPoint{"end": {11, 50}, "mid": {80, 50}, "cross": {101, 50}, "edge": {35, 51}} {
		if got := v.Snap(at, 3); got.Kind != want {
			t.Errorf("%s -> %+v", want, got)
		}
	}
	var out bytes.Buffer
	if err := v.WriteSVG(t.Context(), &out, Rect{20, 15, 65, 65}); err != nil {
		t.Fatal(err)
	}
	var root struct {
		Paths []struct {
			D string `xml:"d,attr"`
		} `xml:"path"`
	}
	if err := xml.Unmarshal(out.Bytes(), &root); err != nil || len(root.Paths) != 1 || !strings.Contains(root.Paths[0].D, "45.00000") {
		t.Fatal(out.String(), err)
	}
	d2 := editOpen(t, buildPDF([]string{strings.Replace(data, "1 0 0 RG", "0 0 0 RG", 1) + " 5 20 m 10 20 l S"}, ""))
	p2, _ := d2.Page(0)
	v2, err := p2.VectorDrawing(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := v.CompareVectors(t.Context(), v2)
	if err != nil || len(changes) != 2 || changes[0] != (VectorChange{0, 0, "style"}) || changes[1] != (VectorChange{-1, 3, "added"}) {
		t.Fatal(changes, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.VectorDrawing(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestEngineeringMeasurement(t *testing.T) {
	doc := editOpen(t, buildPDF([]string{"0 0 m 10 5 10 10 20 10 c S"}, "/Rotate 90 /UserUnit 2 /VP [<< /BBox [0 0 100 50] /Measure << /X [<< /U (mm) /C 4 >>] /Y [<< /U (mm) /C 6 >>] >> >>]"))
	p, _ := doc.Page(0)
	v, err := p.VectorDrawing(t.Context(), nil)
	if err != nil || len(v.Objects) != 1 || !v.Objects[0].Curved || v.Scales[0].Bounds != (Rect{0, 0, 100, 200}) || v.Scales[0].X != 3 || v.Scales[0].Y != 2 {
		t.Fatal(v, err)
	}
	scale, err := v.Calibrate(VectorPoint{0, 0}, VectorPoint{0, 10}, 20, "mm")
	if err != nil {
		t.Fatal(err)
	}
	pts := []VectorPoint{{30, 20}, {30, 60}, {60, 60}}
	for kind, want := range map[string]float64{"angle": 90, "distance": 80, "area": 2400, "perimeter": 240} {
		path := pts
		if kind == "distance" {
			path = pts[:2]
		}
		if got, _, err := v.Measure(kind, path, scale); err != nil || math.Abs(got-want) > .001 {
			t.Fatal(kind, got, err)
		}
	}
	if _, _, err := v.Measure("area", []VectorPoint{{0, 0}, {5, 5}, {0, 5}, {5, 0}}, scale); err == nil {
		t.Fatal("crossing accepted")
	}
	ed := doc.Edit()
	for _, d := range []struct {
		k, label string
		n        int
	}{{"distance", "80 mm", 2}, {"leader", "Check", 2}, {"number", "1", 1}, {"angle", "90 deg", 3}, {"area", "2400 mm2", 3}} {
		if err := ed.AddDimension(0, d.k, pts[:d.n], d.label); err != nil {
			t.Fatal(err)
		}
	}
	page, err := editOpen(t, editSave(t, ed)).Page(0)
	if err != nil {
		t.Fatal(err)
	}
	labels := 0
	for _, a := range page.Annotations() {
		if a.Subtype == "FreeText" {
			labels++
		}
	}
	if labels != 5 {
		t.Fatal(labels)
	}
}

func TestEngineeringLayers(t *testing.T) {
	doc := openLayers(t)
	p, _ := doc.Page(0)
	v, err := p.VectorDrawing(t.Context(), nil)
	if err != nil || len(v.Objects) != 2 {
		t.Fatal(v, err)
	}
	for _, obj := range v.Objects {
		if obj.Bounds.X0 != 0 && obj.Bounds.X0 != 160 {
			t.Fatal(obj.Bounds)
		}
	}
}

func TestEngineeringClipsAndStyle(t *testing.T) {
	load := func(content string) *VectorDrawing {
		doc := editOpen(t, buildPDF([]string{content}, ""))
		p, err := doc.Page(0)
		if err != nil {
			t.Fatal(err)
		}
		v, err := p.VectorDrawing(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	const clip = "q 10 20 60 50 re W n -100 50 m 100 50 l S Q q 0 0 m 10 0 l 0 10 l h W n 0 0 90 90 re f Q"
	v := load("1 J 2 j [5 2] 1 d " + clip)
	if len(v.Objects) != 1 || v.Skipped == 0 || math.Abs(v.Objects[0].Bounds.X0-10) > 1e-8 || math.Abs(v.Objects[0].Bounds.X1-70) > 1e-8 {
		t.Fatal(v)
	}
	var out bytes.Buffer
	if err := v.WriteSVG(t.Context(), &out, Rect{0, 0, v.Width, v.Height}); err != nil || !strings.Contains(out.String(), `stroke-linecap="round" stroke-linejoin="bevel"`) || !strings.Contains(out.String(), `stroke-dasharray="5.00000 2.00000"`) {
		t.Fatal(err, out.String())
	}
	next := load("2 J 2 j [5 2] 1 d " + clip)
	diff, err := v.CompareVectors(t.Context(), next)
	if err != nil || len(diff) != 1 || diff[0] != (VectorChange{0, 0, "style"}) {
		t.Fatal(diff, err)
	}
}

func TestEngineeringMovedResized(t *testing.T) {
	read := func(content string) *VectorDrawing {
		doc := editOpen(t, buildPDF([]string{content}, ""))
		page, err := doc.Page(0)
		if err != nil {
			t.Fatal(err)
		}
		v, err := page.VectorDrawing(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	base := read("10 20 m 50 20 l S 90 30 30 30 re S")
	other := read("20 25 m 60 25 l S 90 30 40 30 re S")
	c, err := base.CompareVectors(t.Context(), other)
	if err != nil || len(c) != 2 || c[0] != (VectorChange{0, 0, "moved"}) || c[1] != (VectorChange{1, 1, "resized"}) {
		t.Fatal(c, err)
	}
	old := read("10 20 m 50 20 l S 10 30 m 50 30 l S")
	for _, candidate := range []string{"10 25 m 50 25 l S", "10 25 m 60 25 l S 10 35 m 60 35 l S", "110 25 m 150 25 l S"} {
		c, err := old.CompareVectors(t.Context(), read(candidate))
		if err != nil || len(c) < 3 {
			t.Fatal(c, err)
		}
		for _, change := range c {
			if change.Before >= 0 && change.After >= 0 {
				t.Fatal("ambiguous match", change)
			}
		}
	}
}
