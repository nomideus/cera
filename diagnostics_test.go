package cera

import (
	"image"
	"math"
	"strings"
	"testing"
)

func TestDiagnosticBoundsAndLimit(t *testing.T) {
	im := streamObj("/Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /Foo", []byte("xx"))
	data := buildPDF([]string{"q 30 0 0 20 5 6 cm /I Do Q"}, "/Resources << /XObject << /I 100 0 R >> >> /Annots [101 0 R]", im, "<< /Type /Annot /Subtype /Stamp /Name /CustomSeal /Rect [10 20 40 60] >>")
	doc, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	frame := image.NewRGBA(p.Bounds(2))
	var stats Stats
	for i := range 2 {
		if err := p.Render(t.Context(), frame, RenderOptions{Stats: &stats, Scale: 2}); err != nil {
			t.Fatal(err)
		}
		d := stats.Diagnostics
		if len(d) != 2 || d[0].Feature != "image-filter" || d[0].Bounds != (Rect{10, 148, 70, 188}) || d[1].Feature != "annot-no-ap" || d[1].Annotation != 0 || d[1].Bounds != (Rect{20, 80, 80, 160}) || stats.Reused != (i > 0) {
			t.Fatalf("%+v", stats)
		}
		d[0].Feature = "" // must not poison the stored recording
	}
	_, st, err := renderPage(t, imagePDF(strings.Repeat("/Im0 Do ", 321), im), 0, RenderOptions{})
	if err != nil || len(st.Diagnostics) != maxDiagnostics || st.Unsupported["image-filter"] != 321 {
		t.Fatalf("%d %v %v", len(st.Diagnostics), st.Unsupported, err)
	}
}
func TestDiagnosticMissingFont(t *testing.T) {
	_, st, err := renderPage(t, textPDF("BT /F1 12 Tf 20 50 Td (Hi) Tj ET", `<< /Type /Font /Subtype /Type0 /BaseFont /MS-Mincho /Encoding /Identity-H
 /DescendantFonts [<< /Type /Font /Subtype /CIDFontType2 /BaseFont /MS-Mincho
 /CIDSystemInfo << /Registry (Adobe) /Ordering (Japan1) /Supplement 2 >> >>] >>`), 0, RenderOptions{})
	if err != nil || len(st.Diagnostics) != 1 || st.Diagnostics[0].Bounds.X0 != 20 || st.Diagnostics[0].Feature != "font-missing-japan1" {
		t.Fatalf("%+v %v", st, err)
	}
}
func TestZoomRanges(t *testing.T) {
	v := openLayers(t).Layers().Visibility()
	r := v.ZoomRanges()
	if len(r) != 1 || r[0] != (ZoomRange{2, 2, math.Inf(1)}) {
		t.Fatal(r)
	}
	r[0].Min = 0
	if v.ZoomRanges()[0].Min != 2 || len(v.AtScale(2).ZoomRanges()) != 0 {
		t.Fatal("mutable zoom conditions")
	}
}
