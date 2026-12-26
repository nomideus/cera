package cera

import (
	"image/color"
	"testing"
)

func TestDirectDestAfterResize(t *testing.T) {
	doc := editOpen(t, buildPDF([]string{"", ""}, `/AA << /O << /S /GoTo /D [10 0 R /FitH 26] >> >> /Annots [
 << /Type /Annot /Subtype /Link /Rect [20 10 50 30] /Dest [10 0 R /XYZ 20 30 null] >>
 << /Type /Annot /Subtype /Link /Rect [60 10 90 30] /A << /S /GoTo /D [10 0 R /FitR 10 10 20 20] >> >>
 ]`))
	e := doc.Edit()
	if err := e.ResizeTaggedPage(0, 400, 300, FitInside); err != nil {
		t.Fatal(err)
	}
	out := editOpen(t, editSave(t, e))
	for i := range 2 {
		p, err := out.Page(i)
		if err != nil {
			t.Fatal(err)
		}
		a := p.Annotations()
		if len(a) != 2 || a[0].Link == nil || a[1].Link == nil {
			t.Fatalf("%+v", a)
		}
		if q := a[0].Link.Params; len(q) != 3 || q[0] != 40 || q[1] != 110 {
			t.Fatal(i, q)
		}
		if q := a[1].Link.Params; len(q) != 4 || q[0] != 20 || q[1] != 70 || q[2] != 40 || q[3] != 90 {
			t.Fatal(i, q)
		}
		if i == 0 && a[0].Rect != (Rect{40, 70, 100, 110}) {
			t.Fatal(a[0].Rect)
		}
		if _, v := destNums(out, out.dict(out.dict(p.dict.Get("AA")).Get("O")).Get("D")); len(v) != 1 || v[0] != 102 {
			t.Fatal(i, v)
		}
	}
}
func TestCheckedResizeAndTrimMarks(t *testing.T) {
	tagged := editOpen(t, buildPDF([]string{""}, "/StructParents 0 /Resources << /Pattern << /P 100 0 R >> >>", "<< >>"))
	if err := tagged.Edit().ResizeTaggedPage(0, 400, 200, FitFill); err == nil {
		t.Fatal("would detach marked content")
	}
	e := NewEditor()
	src := editOpen(t, buildPDF([]string{"", ""}, ""))
	s := Sheet{Width: 436, Height: 120, Margin: 10, Gap: 10, Columns: 2, Rows: 1, TrimMarks: true}
	if e.AddSheets(0, src, s) == nil || e.NumPages() != 0 {
		t.Fatal("unsafe gap")
	}
	s.Gap = 16
	if err := e.AddSheets(0, src, s); err != nil {
		t.Fatal(err)
	}
	img, _, err := renderPage(t, editSave(t, e), 0, RenderOptions{Scale: 5, Background: white})
	if err != nil {
		t.Fatal(err)
	}
	assertPixel(t, img, 25, 50, color.RGBA{0, 0, 0, 255})
	assertPixel(t, img, 50, 50, white)
}
