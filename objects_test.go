package cera

import (
	"bytes"
	"context"
	"github.com/timzifer/cera/internal/testpdf"
	"image"
	"math"
	"testing"
)

func editSource(t *testing.T) *Document {
	t.Helper()
	o := redactObjs("")
	o[1] = "<</Type/Catalog/Pages 2 0 R>>"
	o[3] = "<</Type/Page/Parent 2 0 R/Contents 5 0 R>>"
	o[4] = o[3]
	o[5] = testpdf.Stream("", []byte("BT /F1 16 Tf 18 140 Td (Amount 100) Tj ( USD) Tj ET q 40 0 0 40 35 40 cm /Im1 Do Q q 40 0 0 40 90 40 cm /Im1 Do Q /Fm1 Do"))
	d, err := Open(testpdf.File{Objs: o, Trailer: "/Root 1 0 R"}.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func editContents(t *testing.T, d *Document, n int) []PageObject {
	t.Helper()
	p, err := d.Page(n)
	if err != nil {
		t.Fatal(err)
	}
	list, err := p.ContentObjects(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return list
}
func TestEditingObjects(t *testing.T) {
	ctx := context.Background()
	d := editSource(t)
	before := editContents(t, d, 0)
	if len(before) < 5 || before[0].Text != "Amount 100" || before[0].ReadOnly || !before[4].ReadOnly || before[4].Depth == 0 {
		t.Fatalf("%+v", before)
	}
	edits := []ObjectEdit{{ID: before[0].ID, Text: "Bill 50"}, {ID: before[2].ID, Image: NewCanvasImage(image.NewGray(image.Rect(0, 0, 10, 10)))}, {ID: before[3].ID, Remove: true}}
	var buf bytes.Buffer
	if err := d.WriteObjectCopy(ctx, &buf, edits); err != nil {
		t.Fatal(err)
	}
	result, err := Open(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	after := editContents(t, result, 0)
	other := editContents(t, result, 1)
	if len(after) != len(before)-1 || after[0].Text != "Bill 50" || math.Abs(after[1].Bounds.X0-before[1].Bounds.X0) > 1e-6 || other[0].Text != before[0].Text || len(other) != len(before) {
		t.Fatalf("%+v %+v", after, other)
	}
	for _, set := range [][]ObjectEdit{{{ID: before[0].ID, Text: "too long to fit on the old line"}}, {{ID: before[4].ID, Text: "Hi"}}, {{ID: "unknown", Remove: true}}, {edits[0], edits[0]}, {{ID: before[0].ID, Text: "漢"}}} {
		buf.Reset()
		if err := d.WriteObjectCopy(ctx, &buf, set); err == nil || buf.Len() != 0 {
			t.Fatalf("accepted %+v", set)
		}
	}
}

func TestMoveObjectPaints(t *testing.T) {
	ctx := t.Context()
	objs := redactObjs("")
	objs[1] = "<</Type/Catalog/Pages 2 0 R>>"
	objs[3] = "<</Type/Page/Parent 2 0 R/Contents 5 0 R/Rotate 90>>"
	objs[5] = testpdf.Stream("", []byte("BT /F1 14 Tf 30 100 Td [(hi) 5 (world)] TJ ( right) Tj 0 -22 Td (below) Tj ET q 18 0 0 18 35 60 cm /Im1 Do Q 10 10 10 20 re f q 10 10 30 30 re W n 17 19 6 3 re f Q"))
	d, err := Open(testpdf.File{Objs: objs, Trailer: "/Root 1 0 R"}.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	before := editContents(t, d, 0)
	if len(before) != 6 || before[4].Kind != "path" || before[4].ReadOnly || !before[5].ReadOnly {
		t.Fatalf("%+v", before)
	}
	var edits []ObjectEdit
	for _, i := range []int{0, 3, 4} {
		edits = append(edits, ObjectEdit{ID: before[i].ID, Transform: &ObjectTransform{DX: 3, DY: 7, Scale: .6}})
	}
	var b bytes.Buffer
	if err := d.WriteObjectCopy(ctx, &b, edits); err != nil {
		t.Fatal(err)
	}
	updated, err := Open(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	after := editContents(t, updated, 0)
	if len(before) != len(after) {
		t.Fatal(after)
	}
	for i, x := range before {
		a := after[i]
		left, top, width := x.Bounds.X0, x.Bounds.Y0, x.Bounds.Dx()
		if i == 0 || i == 3 || i == 4 {
			left += 3
			top += 7
			width *= .6
		}
		if a.Kind != x.Kind || a.Text != x.Text || math.Abs(a.Bounds.X0-left)+math.Abs(a.Bounds.Y0-top)+math.Abs(a.Bounds.Dx()-width) > .001 {
			t.Errorf("item %d, got %+v after %+v", i, a, x)
		}
	}
	for _, dx := range []float64{math.NaN(), math.Inf(1), 90000} {
		edits[0].Transform.DX = dx
		if err = d.WriteObjectCopy(ctx, &b, edits); err == nil {
			t.Fatal("accepted invalid placement")
		}
	}
}

func TestBatchObjectIdentityAndResources(t *testing.T) {
	d := editSource(t)
	first, second := editContents(t, d, 0), editContents(t, d, 1)
	if first[0].Match != second[0].Match || first[2].Match != second[3].Match || first[2].ID == second[2].ID || first[2].ID == first[3].ID {
		t.Fatal("wrong occurrence keys")
	}
	img := image.NewGray(image.Rect(0, 0, 2, 2))
	ci := NewCanvasImage(img)
	edits := []ObjectEdit{{Page: 0, ID: first[2].ID, Image: ci}, {Page: 1, ID: second[3].ID, Image: ci}}
	var b bytes.Buffer
	if err := d.WriteObjectCopy(t.Context(), &b, edits); err != nil {
		t.Fatal(err)
	}
	updated, err := Open(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	a, z := editContents(t, updated, 0), editContents(t, updated, 1)
	if a[2].Match != z[3].Match || a[3].Match != z[2].Match || a[2].Match == a[3].Match {
		t.Fatal("did not isolate selected uses of shared image")
	}
	for n := range 2 {
		pg, err := updated.Page(n)
		if err != nil {
			t.Fatal(err)
		}
		dst := image.NewRGBA(pg.Bounds(1))
		if err = pg.Render(t.Context(), dst, RenderOptions{Scale: 1}); err != nil {
			t.Fatal(err)
		}
		if left, right := dst.RGBAAt(50, 140), dst.RGBAAt(100, 140); left.R != uint8(255*n) || right.R != uint8(255*(1-n)) || left.A != 255 || right.A != 255 {
			t.Fatal(n, left, right)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err = d.WriteObjectCopy(ctx, &b, edits); err == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestReplacementPreservesTJOriginAndAdvance(t *testing.T) {
	objs := redactObjs("")
	objs[1] = "<</Type/Catalog/Pages 2 0 R>>"
	objs[3] = "<</Type/Page/Parent 2 0 R/Contents 5 0 R/Rotate 90>>"
	objs[5] = testpdf.Stream("", []byte("BT /F1 20 Tf 80 Tz 2 Ts 10 120 Td [-1000 () -1000 (Hel) 40 (lo) -1400] TJ (USD) Tj ET"))
	d, err := Open(testpdf.File{Objs: objs, Trailer: "/Root 1 0 R"}.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	before := editContents(t, d, 0)
	if len(before) != 2 || before[0].ReadOnly {
		t.Fatal(before)
	}
	var b bytes.Buffer
	edits := []ObjectEdit{{ID: before[0].ID, Text: "Hi"}}
	if err = d.WriteObjectCopy(t.Context(), &b, edits); err != nil {
		t.Fatal(err)
	}
	result, err := Open(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	after := editContents(t, result, 0)
	if len(after) != 2 || after[0].Text != "Hi" || after[1].Text != "USD" {
		t.Fatal(after)
	}
	for i, a := range after {
		orig := before[i]
		if math.Abs(a.Bounds.X0-orig.Bounds.X0)+math.Abs(a.Bounds.Y0-orig.Bounds.Y0) > .001 {
			t.Fatalf("text moved: %+v -> %+v", orig, a)
		}
	}
	// Neither the leading nor the trailing shift is room for extra glyphs.
	b.Reset()
	edits[0].Text = "HelloX"
	if err = d.WriteObjectCopy(t.Context(), &b, edits); err == nil || b.Len() != 0 {
		t.Fatal("used spacing as writable area")
	}
	// The compensating movement in the edited file must not become extra width.
	edits[0] = ObjectEdit{ID: after[0].ID, Text: "Hello"}
	if err = result.WriteObjectCopy(t.Context(), &b, edits); err == nil || b.Len() != 0 {
		t.Fatal("used compensating advance as writable area")
	}
}
