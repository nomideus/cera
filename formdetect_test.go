package cera

import (
	"context"
	"errors"
	"image"
	"image/color"
	"testing"
)

func TestFormFieldDetection(t *testing.T) {
	doc := editOpen(t, buildPDF([]string{"1 w 50 70 m 133 70 l S 50 38 108 16 re S 15 10 12 12 re S"}, ""))
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	_, h := p.Size()
	labels := []TableFragment{
		{"日期：", Rect{15, h - 83, 45, h - 71}},
		{"金额", Rect{15, h - 52, 43, h - 42}},
		{"接受", Rect{34, h - 20, 64, h - 10}},
	}
	for _, raster := range []bool{false, true} {
		fields, err := p.DetectFormFields(t.Context(), nil, labels, nil, raster)
		if err != nil || len(fields) != 3 || fields[0].Label != "日期" || fields[0].Format != "date" || fields[1].Format != "currency" || fields[2].Kind != "checkbox" || fields[2].Label != "接受" {
			t.Fatal(raster, fields, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.DetectFormFields(ctx, nil, nil, nil, true); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	labels = append(labels, TableFragment{Bounds: Rect{60, h - 52, 92, h - 42}})
	fields, err := p.DetectFormFields(t.Context(), nil, labels, nil, false)
	if err != nil || len(fields) != 2 {
		t.Fatal(fields, err)
	}
}
func TestScannedFormCandidates(t *testing.T) {
	g := image.NewGray(image.Rect(0, 0, 230, 125))
	for i := range g.Pix {
		g.Pix[i] = 255
	}
	for x := 70; x < 200; x++ {
		g.SetGray(x, 34, color.Gray{})
	}
	for x := 10; x <= 26; x++ {
		for y := 70; y <= 86; y++ {
			if x == 10 || x == 26 || y == 70 || y == 86 {
				g.SetGray(x, y, color.Gray{})
			}
		}
	}
	outlines, err := detectBitmapFields(t.Context(), g, 1)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := associateFields(t.Context(), 230, 125, outlines, []TableFragment{{"Quantity", Rect{0, 19, 66, 32}}, {"Select", Rect{32, 70, 68, 86}}})
	if err != nil || len(fields) != 2 || fields[0].Format != "number" || fields[1].Kind != "checkbox" || fields[0].Source != "bitmap" {
		t.Fatal(fields, err)
	}
}
