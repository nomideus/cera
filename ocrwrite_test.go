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
