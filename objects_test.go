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
