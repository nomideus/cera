package cera

import (
	"bytes"
	"context"
	"errors"
	"image"
	"testing"
)

func TestRasterBands(t *testing.T) {
	d := editOpen(t, optFile())
	p, err := d.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	opt := RenderOptions{Scale: 4, Background: white, Workers: 1}
	img := image.NewRGBA(p.Bounds(4))
	if err = p.Render(t.Context(), img, opt); err != nil {
		t.Fatal(err)
	}
	opt.Region = img.Bounds().Inset(7)
	w := opt.Region.Dx()
	if _, err = p.RasterBands(opt, 4*w-1); err == nil {
		t.Fatal("one row exceeds budget")
	}
	budget := 4 * w * 35
	r, err := p.RasterBands(opt, budget)
	if err != nil {
		t.Fatal(err)
	}
	if r.Size() != opt.Region.Size() {
		t.Fatal(r.Size())
	}
	for y := 0; y < r.Size().Y; {
		b, err := r.Band(t.Context(), y)
		if err != nil {
			t.Fatal(err)
		}
		if cap(b.Pix) > budget || b.Rect.Min.Y != y || b.Rect.Empty() {
			t.Fatalf("%v %d", b.Rect, cap(b.Pix))
		}
		for ; y < b.Rect.Max.Y; y++ {
			i, j := img.PixOffset(7, 7+y), b.PixOffset(0, y)
			if !bytes.Equal(img.Pix[i:i+4*w], b.Pix[j:j+4*w]) {
				t.Fatalf("strip row %d differs", y)
			}
		}
	}
	if _, err = r.Band(t.Context(), r.Size().Y); err == nil {
		t.Fatal("out of range")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = r.Band(ctx, 0); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
