package cera

import (
	"bytes"
	"errors"
	"image"
	"strings"
	"testing"
)

func TestCleanContent(t *testing.T) {
	raw := buildPDFTrailer("/Info 101 0 R", "/OpenAction [10 0 R /Fit] /Names << /JavaScript << /Names [(private-id) 102 0 R] >> >>",
		[]string{"BT /F 10 Tf 10 50 Td (SECRET) Tj 90 0 Td (Outside) Tj ET"},
		"/Resources << /Font << /F 100 0 R >> >> /PieceInfo << /Key (private-id) >> /Annots [103 0 R 104 0 R]",
		helvetica, "<< /Title (private-id) >>", "<< /S /JavaScript /JS (private-id) >>",
		"<< /Subtype /Redact /Rect [6 42 65 66] /QuadPoints [7 62 60 62 7 44 60 44] /OverlayText (private-id) >>",
		"<< /Subtype /Text /Rect [1 2 3 4] /Contents (private-id) /F 36 >>")
	d := editOpen(t, raw)
	p, _ := d.Page(0)
	marks, err := p.RedactionMarks()
	if err != nil || len(marks) != 2 || marks[0] != (Rect{6, 34, 65, 58}) {
		t.Fatal(marks, err)
	}
	if p.AnnotationVisible(1, nil) || !p.AnnotationPrinted(1, nil) || p.AnnotationPrinted(0, nil) {
		t.Fatal("print and screen flags")
	}
	if features, err := d.CatalogFeatures(); err != nil || !features.Scripts || !features.OpenAction {
		t.Fatal(features, err)
	}
	var buf bytes.Buffer
	if err := d.WriteCleanCopy(t.Context(), &buf, nil, SaveOptions{}); !errors.Is(err, ErrComplexContent) || buf.Len() != 0 {
		t.Fatal("unselected mark", err)
	}
	if err := d.WriteCleanCopy(t.Context(), &buf, map[int][]Rect{0: marks}, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	clean := editOpen(t, buf.Bytes())
	page, _ := clean.Page(0)
	txt, err := page.Text(t.Context())
	if err != nil || !strings.Contains(txt.String(), "Outside") || strings.Contains(txt.String(), "SECRET") || bytes.Contains(buf.Bytes(), []byte("private-id")) || len(page.Annotations()) > 0 || clean.Metadata().Title != "" {
		t.Fatal(txt, err)
	}
	if features, err := clean.CatalogFeatures(); err != nil || features != (CatalogFeatures{}) {
		t.Fatal(features, err)
	}
	img := image.NewRGBA(page.Bounds(1))
	if err := page.Render(t.Context(), img, RenderOptions{}); err != nil || img.RGBAAt(30, 52).A != 255 || img.RGBAAt(30, 52).R != 0 {
		t.Fatal(err)
	}
}

func TestCleanUnsupported(t *testing.T) {
	for _, content := range []string{"[3 3] 0 d", "/Span << /ActualText (secret) >> BDC EMC"} {
		d := editOpen(t, buildPDFCatalog("", []string{content}, ""))
		var out bytes.Buffer
		if err := d.WriteCleanCopy(t.Context(), &out, nil, SaveOptions{}); !errors.Is(err, ErrComplexContent) || out.Len() != 0 {
			t.Fatalf("got %v", err)
		}
	}
}

func TestCleanProposalsOnRaster(t *testing.T) {
	for _, bad := range []bool{false, true} {
		rect := "[10 20 30 40]"
		if bad {
			rect = "[0 0 0 0]"
		}
		d := editOpen(t, buildPDFCatalog("", []string{""}, "/Annots [<< /Subtype /Redact /Rect "+rect+" /QuadPoints [10 20 30 20 30 40 10 40] >>]"))
		if _, err := d.RasterCopy(t.Context(), nil, 72); !errors.Is(err, ErrComplexContent) {
			t.Fatal("uncovered proposal", err)
		}
		if _, err := d.RasterCopy(t.Context(), map[int][]Rect{0: {{0, 0, 200, 100}}}, 72); bad != errors.Is(err, ErrComplexContent) || !bad && err != nil {
			t.Fatal(bad, err)
		}
	}
	d := editOpen(t, buildPDFCatalog("", []string{""}, "/Annots [<< /Subtype /Redact /Rect [1 1 4 4] >> << /Subtype /Unknown /Rect [10 10 40 40] >>]"))
	if _, err := d.RasterCopy(t.Context(), map[int][]Rect{0: {{0, 0, 200, 100}}}, 72); err == nil {
		t.Fatal("render failure ignored")
	}
}
