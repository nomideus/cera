package cera

import (
	"bytes"
	"image"
	"math"
	"strings"
	"testing"
)

func TestOCRWrite(t *testing.T) {
	e := NewEditor()
	if err := e.AddPage(0, 180, 220); err != nil {
		t.Fatal(err)
	}
	if err := e.Draw(0, true, func(c *Canvas) { c.FillRect(Rect{12, 27, 175, 110}, blue) }); err != nil {
		t.Fatal(err)
	}
	src := editOpen(t, editSave(t, e))
	before, _ := src.Page(0)
	e = src.Edit()
	f, _ := StandardFont("Helvetica")
	box := Rect{20, 40, 160, 60}
	err := e.Draw(0, true, func(c *Canvas) {
		for _, s := range []string{"", "中文", "a\nb"} {
			if c.DrawOCRText(s, box, f) == nil {
				t.Fatal(s)
			}
		}
		if c.DrawOCRText("Bad", Rect{-2, 0, 1, 2}, f) == nil {
			t.Fatal("bounds")
		}
		if err := c.DrawOCRText("Layer 243", box, f); err != nil {
			t.Fatal(err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	pg, _ := editOpen(t, editSave(t, e)).Page(0)
	text, err := pg.Text(t.Context())
	if err != nil || !strings.Contains(text.String(), "Layer 243") {
		t.Fatal(text, err)
	}
	a, b := text.Chars[0], text.Chars[len(text.Chars)-1]
	if a.Mode != TextInvisible || math.Abs(a.Box.X0-box.X0) > .05 || math.Abs(b.Box.X1-box.X1) > .05 || math.Abs(b.Box.Y1-box.Y1) > .05 {
		t.Fatal(a, b)
	}
	var pix []byte
	for _, p := range []*Page{before, pg} {
		img := image.NewRGBA(p.Bounds(2))
		if err := p.Render(t.Context(), img, RenderOptions{Scale: 2}); err != nil {
			t.Fatal(err)
		}
		if pix != nil && !bytes.Equal(pix, img.Pix) {
			t.Fatal("visible marks")
		}
		pix = img.Pix
	}
}
func TestOCRImageLocation(t *testing.T) {
	d := editOpen(t, buildPDFCatalog("", []string{"/Figure <</MCID 12>> BDC q 20 0 0 10 10 20 cm /Photo Do Q EMC"}, "/Resources << /XObject << /Photo 100 0 R >> >>", streamObj("/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceRGB", []byte{0, 0, 255})))
	pg, _ := d.Page(0)
	var got ImagePlacement
	if err := pg.VisitImagesWith(t.Context(), RunOptions{Usage: UsagePrint, Scale: 3}, func(it ImagePlacement) error { got = it; return nil }); err != nil || got.MCID != 12 || math.Abs(got.Matrix[0]) != 20 || got.Bounds.Dy() != 10 {
		t.Fatal(got, err)
	}
}

func TestReadingTagsOnlyThisPage(t *testing.T) {
	d := editOpen(t, structFile("/StructTreeRoot 20 0 R", map[int]string{
		24: "<</S /Figure /Alt (other page) /Pg 4 0 R /K [1 <</S /Caption /K 7>>]>>",
		31: "<</S /L /Pg 4 0 R /A <</O /List /ListNumbering /Decimal>> /K <</S /LI /K 8>>>>",
	}))
	p, _ := d.Page(1)
	tags, err := p.ReadingTags(t.Context())
	if err != nil || tags[1].Figure == 0 || tags[1].Figure != tags[7].Figure || !tags[7].Caption || tags[2].Table == 0 || tags[8].ListDepth != 1 || !tags[8].Ordered {
		t.Fatal(tags, err)
	}
	p, _ = d.Page(0)
	if first, err := p.ReadingTags(t.Context()); err != nil || first[1].Figure != 0 {
		t.Fatal(first, err)
	}
}

func TestOCRQuadPosition(t *testing.T) {
	e := NewEditor()
	if err := e.AddPage(0, 300, 300); err != nil {
		t.Fatal(err)
	}
	font, _ := StandardFont("Helvetica")
	q := Quad{[4][2]float64{{20, 20}, {160, 35}, {17, 45}, {157, 60}}}
	if err := e.Draw(0, true, func(c *Canvas) {
		if err := c.DrawOCRQuad("Turned", q, font); err != nil {
			t.Fatal(err)
		}
		q.P[3][0]++
		if c.DrawOCRQuad("No", q, font) == nil {
			t.Fatal("perspective")
		}
	}); err != nil {
		t.Fatal(err)
	}
	p, _ := editOpen(t, editSave(t, e)).Page(0)
	v, err := p.Text(t.Context())
	if err != nil || v.String() != "Turned" {
		t.Fatal(v, err)
	}
	if diag, err := v.CheckOCR(t.Context(), q.Bounds(), "Turned"); err != nil || !diag.Selectable || !diag.Searchable || !diag.Copyable {
		t.Fatal(diag, err)
	}
	if diag, err := v.CheckOCR(t.Context(), Rect{0, 200, 80, 220}, "Turned"); err != nil || diag.Searchable {
		t.Fatal(diag, err)
	}
	a, b := v.Chars[0], v.Chars[len(v.Chars)-1]
	if a.Mode != TextInvisible || math.Abs(a.Quad.P[0][0]-20) > .1 || math.Abs(b.Quad.P[1][1]-35) > .1 {
		t.Fatal(a, b)
	}
}

func TestOCRRepair(t *testing.T) {
	src := editOpen(t, textPDF("BT /F1 12 Tf 8 30 Td (Cost) Tj 3 Tr (12300) Tj 0 Tr (USD) Tj ET", helvetica))
	before, _ := src.Page(0)
	objs, err := before.OCRObjects(t.Context())
	if err != nil || len(objs) != 1 || objs[0].Text != "12300" || objs[0].ReadOnly {
		t.Fatal(objs, err)
	}
	visible, err := before.ContentObjects(t.Context())
	if err != nil || len(visible) != 2 {
		t.Fatal(visible, err)
	}
	for _, bad := range []ObjectEdit{{ID: visible[0].ID, Text: "USD"}, {ID: objs[0].ID, Remove: true}, {ID: objs[0].ID, Text: "汉"}} {
		if err = src.WriteOCRRepair(t.Context(), new(bytes.Buffer), []ObjectEdit{bad}); err == nil {
			t.Fatal(bad)
		}
	}
	for _, replacement := range []string{"12800", "121800"} {
		var buf bytes.Buffer
		err = src.WriteOCRRepair(t.Context(), &buf, []ObjectEdit{{ID: objs[0].ID, Text: replacement}})
		if err != nil {
			t.Fatal(err)
		}
		after, _ := editOpen(t, buf.Bytes()).Page(0)
		text, err := after.Text(t.Context())
		if err != nil || !strings.Contains(text.String(), replacement) || strings.Contains(text.String(), "12300") {
			t.Fatal(text, err)
		}
		a, b := image.NewRGBA(before.Bounds(2)), image.NewRGBA(after.Bounds(2))
		if before.Render(t.Context(), a, RenderOptions{Scale: 2}) != nil || after.Render(t.Context(), b, RenderOptions{Scale: 2}) != nil || !bytes.Equal(a.Pix, b.Pix) {
			t.Fatal("visible text changed")
		}
	}
}
