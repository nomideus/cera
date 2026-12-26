package cera

import (
	"context"
	"errors"
	"testing"
)

func TestFixedLayerScale(t *testing.T) {
	doc := openLayers(t)
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	config := doc.Layers()
	base := config.Visibility()
	low, high := base.AtScale(1), base.AtScale(3)
	if low.Visible(config.Layers[2]) || !high.Visible(config.Layers[2]) || base.visibleAt(2, 1) {
		t.Fatal("zoom group changed the source visibility")
	}
	if got, _ := columns(t, p, RenderOptions{Scale: 3, Layers: &low}); got[2] {
		t.Fatal("hidden at 100% must stay hidden in high DPI output")
	}
	if got, _ := columns(t, p, RenderOptions{Scale: 1, Layers: &high}); !got[2] {
		t.Fatal("visible group missing in thumbnail")
	}
}

func TestReadingViewObjects(t *testing.T) {
	const catalog = "/OCProperties << /OCGs [100 0 R] /D << /OFF [100 0 R] >> >>"
	const resources = "/Resources << /Properties << /a 100 0 R >> /Font << /F 101 0 R >> /XObject << /Photo 102 0 R >> >> /Annots [103 0 R]"
	const pageContent = `/OC /a BDC
 q 20 0 0 10 10 20 cm /Photo Do Q
 q 10 20 5 5 re W n 20 0 0 10 10 20 cm /Photo Do Q
 q 20 0 0 10 205 20 cm /Photo Do Q
 /Span <</MCID 0>> BDC BT /F 10 Tf 50 50 Td (Visible) Tj ET EMC EMC`
	doc := editOpen(t, buildPDFCatalog(catalog, []string{pageContent}, resources,
		"<< /Type /OCG /Name (Photos) >>", helvetica, streamObj("/Subtype /Image /Width 2 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceRGB", []byte{255, 0, 0, 0, 255, 0}),
		"<< /Subtype /Text /Rect [0 0 10 10] /OC 100 0 R >>"))
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	p = p.Rotated(90)
	config := doc.Layers()
	elem := &StructElem{Kids: []StructKid{{Page: 0, MCID: 0}}, ActualText: "must not leak"}
	for _, on := range []bool{false, true} {
		vis := config.Visibility().With(config.Layers[0], on)
		if p.AnnotationVisible(0, &vis) != on || p.AnnotationVisible(1, &vis) {
			t.Fatal("wrong annotation state")
		}
		x := NewTextIndex(doc, TextOptions{Layers: &vis}, 1)
		x.SetRotation(90)
		text, err := x.StructText(t.Context(), elem)
		if err != nil || on && text != "Visible" || !on && text != "" {
			t.Fatalf("visible=%t text=%q err=%v", on, text, err)
		}
		bounds, err := x.StructBounds(t.Context(), elem)
		if err != nil || on != (len(bounds) == 1) {
			t.Fatalf("visible=%t bounds=%+v err=%v", on, bounds, err)
		}
		var images []ImagePlacement
		err = p.VisitImages(t.Context(), &vis, func(item ImagePlacement) error {
			images = append(images, item)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if !on {
			if len(images) != 0 {
				t.Fatal("hidden image enumerated")
			}
			continue
		}
		if len(images) != 2 || images[0].Bounds != (Rect{20, 10, 30, 30}) || images[1].Bounds != (Rect{20, 10, 25, 15}) {
			t.Fatalf("image placements: %+v", images)
		}
		img := images[0].Image.RGBA()
		if img.Bounds().Dx() != 2 || img.Bounds().Dy() != 1 || img.RGBAAt(0, 0).R != 255 {
			t.Fatal("native image unavailable")
		}
		stop := errors.New("stop")
		seen := 0
		err = p.VisitImages(t.Context(), &vis, func(ImagePlacement) error { seen++; return stop })
		if err != stop || seen != 1 {
			t.Fatal(seen, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := p.VisitImages(ctx, nil, func(ImagePlacement) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestInferTablesLayerGrid(t *testing.T) {
	const content = `BT /F 9 Tf 15 70 Td (Part) Tj 80 0 Td (Count) Tj ET
 BT /F 9 Tf 15 50 Td (A) Tj 80 0 Td (4) Tj ET
 BT /F 9 Tf 15 30 Td (B) Tj ET
 /OC /a BDC 10 20 160 60 re S 10 40 m 170 40 l 10 60 m 170 60 l S 89.75 20 0.5 60 re f EMC`
	doc := editOpen(t, buildPDFCatalog("/OCProperties << /OCGs [100 0 R] /D << /OFF [100 0 R] >> >>", []string{content},
		"/Resources << /Properties << /a 100 0 R >> /Font << /F 101 0 R >> >>",
		"<< /Type /OCG /Name (Rulings) >>", helvetica))
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	text, err := p.Text(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{false, true} {
		vis := doc.Layers().Visibility().With(doc.Layers().Layers[0], on)
		grids, err := p.InferTablesWithLayers(t.Context(), text, nil, &vis)
		if err != nil || len(grids) != 1 || grids[0].Ruled != on {
			t.Fatalf("shown=%t %+v: %v", on, grids, err)
		}
	}
}

func TestReadingViewCroppedText(t *testing.T) {
	const content = `/Span <</MCID 0 /ActualText (combined)>> BDC
 BT /F 8 Tf 10 50 Td (In) Tj 100 0 Td (Out) Tj ET EMC`
	doc := editOpen(t, buildPDFCatalog("", []string{content}, "/CropBox [0 0 80 100] /Resources << /Font << /F 100 0 R >> >>", helvetica))
	x := NewTextIndex(doc, TextOptions{ClipToBox: true}, 1)
	x.SetRotation(90)
	elem := &StructElem{ActualText: "combined", Kids: []StructKid{{Page: 0, MCID: 0}}}
	for _, tc := range []struct {
		box  PageBox
		want string
	}{{BoxCrop, "In"}, {BoxMedia, "combined"}} {
		x.SetBox(tc.box)
		text, err := x.Page(t.Context(), 0)
		if err != nil || text.String() != tc.want {
			t.Fatalf("box %v got %q %v", tc.box, text.String(), err)
		}
		if got, err := x.StructText(t.Context(), elem); err != nil || got != tc.want {
			t.Fatalf("box %v got %q %v", tc.box, got, err)
		}
	}
}
