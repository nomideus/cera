package cera

import (
	"context"
	"errors"
	"math"
	"testing"
)

func TestUserTableRegion(t *testing.T) {
	text := &PageText{Chars: []TextChar{
		{Text: "A", Box: Rect{10, 10, 20, 20}}, {Text: "B", Box: Rect{60, 10, 70, 20}}, {Text: "C", Box: Rect{10, 45, 20, 55}}, {Text: "outside", Box: Rect{110, 10, 120, 20}},
	}}
	g := TableRegion{Across: [2]float64{100, 0}, Down: [2]float64{0, 100}}
	ocr := []TableFragment{{Text: "行", Bounds: Rect{60, 45, 70, 55}}}
	out, err := rebuildRegion(t.Context(), text, ocr, g, true, 120, 100)
	if err != nil || len(out.Rows) != 1 || len(out.Columns) != 1 || len(out.Fragments) != 4 || out.Grid.Rows[1][1].Text != "行" || !out.Fragments[3].OCR {
		t.Fatal(out, err)
	}
	g.Columns, g.Rows = out.Columns, out.Rows
	g.Merges = []TableSpan{{0, 0, 1, 2}}
	out, err = rebuildRegion(t.Context(), text, ocr, g, false, 120, 100)
	if err != nil || out.Grid.Rows[0][0].Text != "A B" || out.Grid.Rows[0][1].Text != "" || out.Fragments[1].Column != 0 {
		t.Fatal(out, err)
	}
	for _, m := range []TableSpan{{0, 1, 2, 1}, {1, 0, math.MaxInt, 1}, {0, 0, 1, -1}} {
		g.Merges = []TableSpan{{0, 0, 1, 2}, m}
		if _, err := rebuildRegion(t.Context(), text, ocr, g, false, 120, 100); err == nil {
			t.Fatal(m)
		}
	}
	g.Merges = nil
	g.Origin, g.Across, g.Down = [2]float64{100, 0}, [2]float64{0, 100}, [2]float64{-100, 4}
	g.Rows = []float64{.5}
	out, err = rebuildRegion(t.Context(), text, ocr, g, false, 120, 100)
	if err != nil || out.Grid.Rows[0][0].Text != "B" || out.Grid.Rows[1][0].Text != "A" {
		t.Fatal(out, err)
	}
	g.Columns = []float64{math.NaN()}
	if _, err := rebuildRegion(t.Context(), text, nil, g, false, 120, 100); err == nil {
		t.Fatal("accepted NaN")
	}
	cx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := rebuildRegion(cx, text, nil, g, false, 120, 100); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
