package cera

import (
	"context"
	"errors"
	"image"
	"image/color"
	"strings"
	"testing"
)

func TestRasterCopy(t *testing.T) {
	src := editOpen(t, redactFile(""))
	mask := map[int][]Rect{0: {{92, 75, 151, 110}, {0, 0, 231, 40}}, 1: {{0, 0, 300, 200}}}
	e, err := src.RasterCopy(t.Context(), mask, 144)
	if err != nil {
		t.Fatal(err)
	}
	data := editSave(t, e)
	if strings.Contains(string(data), "SECRET") {
		t.Fatal("source data retained")
	}
	got := editOpen(t, data)
	if got.NumPages() != 2 || got.Form() != nil || got.Structure() != nil || len(got.Attachments()) > 0 || got.Layers() != nil {
		t.Fatal("catalog content leaked")
	}
	for n := range got.NumPages() {
		p, err := got.Page(n)
		if err != nil {
			t.Fatal(err)
		}
		text, err := p.Text(t.Context())
		if err != nil || len(text.Chars) != 0 || len(p.Annotations()) != 0 {
			t.Fatal("interactive content retained", err)
		}
		frame := image.NewRGBA(p.Bounds(1))
		if err := p.Render(t.Context(), frame, RenderOptions{Scale: 1}); err != nil {
			t.Fatal(err)
		}
		if c := frame.RGBAAt(120, 90); c != (color.RGBA{0, 0, 0, 255}) {
			t.Fatal("mask", c)
		}
		if n == 0 && frame.RGBAAt(30, 90).R < 240 {
			t.Fatal("outside content lost")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := src.RasterCopy(ctx, mask, 144); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, bad := range []map[int][]Rect{{-1: {{0, 0, 4, 4}}}, {0: {{0, 0, 301, 12}}}, {2: {{1, 2, 3, 4}}}} {
		if _, err := src.RasterCopy(t.Context(), bad, 72); err == nil {
			t.Fatal("invalid mask accepted")
		}
	}
}

func TestReadingBlockPageBoundary(t *testing.T) {
	doc := editOpen(t, redactFile(""))
	p, _ := doc.Page(0)
	layout, err := p.Text(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	items, err := p.ReadingBlocks(t.Context(), layout)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, b := range items {
		if strings.Contains(b.Text, "Keep") && b.Role == "P" && b.Bounds.Dx() > 0 {
			found = true
		}
		if strings.Contains(b.Text, "About TOPSECRET") {
			t.Fatal("document description included")
		}
	}
	if !found {
		t.Fatal(items)
	}
	p, _ = doc.Page(1)
	layout, _ = p.Text(t.Context())
	blocks, err := p.ReadingBlocks(t.Context(), layout)
	if err != nil || len(blocks) == 0 {
		t.Fatal(blocks, err)
	}
	for _, b := range blocks {
		if strings.Contains(b.Text, "Keep") {
			t.Fatal("wrong page")
		}
	}
}

func TestCanvasCovers(t *testing.T) {
	f, err := StandardFont("Helvetica")
	if err != nil || !f.Covers("Draft 123") || f.Covers("文件") {
		t.Fatal("font coverage", err)
	}
}

func TestRasterCopyFixedVisibility(t *testing.T) {
	d := openLayers(t)
	// Page four deliberately names a missing layer property.
	if _, err := d.RasterCopy(t.Context(), nil, 144); err == nil || !strings.Contains(err.Error(), "oc-bad") {
		t.Fatal("incomplete rendering accepted", err)
	}
	edit := d.Edit()
	if err := edit.DeletePages(3); err != nil {
		t.Fatal(err)
	}
	d = editOpen(t, editSave(t, edit))
	src, err := d.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := columns(t, src, RenderOptions{Scale: 1, Annotations: AnnotsNone})
	e, err := d.RasterCopy(t.Context(), nil, 144)
	if err != nil {
		t.Fatal(err)
	}
	page, err := editOpen(t, editSave(t, e)).Page(0)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := columns(t, page, RenderOptions{Scale: 2}); got != want {
		t.Fatalf("144 PPI changed displayed layers: got %v, want %v", got, want)
	}
}

func TestRasterCopyVisibleAppearance(t *testing.T) {
	data := annotPDF("", []string{"<< /Type /Annot /Subtype /Stamp /Rect [20 20 40 40] /AP << /N 101 0 R >> >>"}, apSquare)
	src := editOpen(t, data)
	e, err := src.RasterCopy(t.Context(), map[int][]Rect{0: {{1, 1, 5, 5}}}, 144)
	if err != nil {
		t.Fatal(err)
	}
	out := editSave(t, e)
	img, _ := renderAnnots(t, out, RenderOptions{})
	assertPixel(t, img, 30, 70, blue)
	p, _ := editOpen(t, out).Page(0)
	if len(p.Annotations()) != 0 {
		t.Fatal("interactive stamp retained")
	}
}
