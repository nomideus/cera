package cera

import (
	"context"
	"github.com/timzifer/cera/internal/testpdf"
	"image"
	"testing"
)

func TestScanRegion(t *testing.T) {
	data := buildPDF([]string{"q 36 0 0 18 24 10 cm /Im Do Q q 36 0 0 18 24 28 cm /Im Do Q q 15 0 0 18 75 60 cm /Im Do Q"}, "/Resources << /XObject << /Im 100 0 R >> >>", testpdf.Stream("/Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 8", []byte{0}))
	d := editOpen(t, data)
	p, err := d.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	rs, err := p.ScanRegions(t.Context(), nil, nil)
	if err != nil || len(rs) != 2 || rs[0].Bounds.Dy() != 36 || !rs[0].Raster {
		t.Fatal(rs, err)
	}
	pic, err := p.RenderScan(t.Context(), rs[0].Bounds, 144, nil, nil)
	if err != nil || pic.Rect.Size() != image.Pt(72, 72) || pic.Rect.Min.X != 48 || pic.Pix[32*pic.Stride+32] != 0 {
		t.Fatal(err)
	}
	c, stop := context.WithCancel(t.Context())
	stop()
	if _, err := p.RenderScan(c, rs[0].Bounds, 100, nil, nil); err != context.Canceled {
		t.Fatal(err)
	}
	if _, err := p.RenderScan(t.Context(), Rect{-10, 0, 200, 20}, 72, nil, nil); err == nil {
		t.Fatal("bad crop")
	}
}
