package cera

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestReviewExchange(t *testing.T) {
	for _, rotation := range []int{0, 90, 180, 270} {
		base := editOpen(t, plainDoc(rotation))
		editor := base.Edit()
		for _, a := range oneOfEach() {
			if a.Subtype == "Link" {
				continue
			}
			if _, err := editor.AddAnnotation(0, a); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := editor.AddAnnotation(0, NewAnnotation{Subtype: "Text", Name: "response", Contents: "résolu <已完成>", Markup: Markup{Bounds: Rect{50, 25, 68, 43}, Reply: &Reply{To: 0}, Author: "John", State: "Completed", StateModel: "Review"}}); err != nil {
			t.Fatal(err)
		}
		doc := editOpen(t, editSave(t, editor))
		rows, err := doc.ReviewItems(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		rows[8].Quote = "original <value> & example"
		var b bytes.Buffer
		if err := doc.WriteReviewXFDF(t.Context(), &b, rows); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(b.String(), `<xfdf xmlns="http://ns.adobe.com/xfdf/"`) || !strings.Contains(b.String(), `inreplyto="n1"`) {
			t.Fatal(b.String())
		}
		got, err := base.ReadReviewXFDF(t.Context(), &b)
		if err != nil || len(got) != len(rows) {
			t.Fatal(rotation, err, len(got))
		}
		for i, r := range rows {
			other := got[i]
			a, b := r.Mark, other.Mark
			if a.Subtype != b.Subtype || a.Name != b.Name || a.Contents != b.Contents || a.Author != b.Author || a.State != b.State || a.Subject != b.Subject || r.Parent != other.Parent || r.Quote != other.Quote || !a.Created.Equal(b.Created) || !a.Modified.Equal(b.Modified) || !sameRect(a.Bounds, b.Bounds) {
				t.Fatalf("rotation %d: mark %d differs: %+v / %+v", rotation, i, r, other)
			}
			if !reflect.DeepEqual(a.Quads, b.Quads) || !reflect.DeepEqual(a.Ink, b.Ink) || len(a.Line) != len(b.Line) || len(a.Callout) != len(b.Callout) || len(a.Vertices) != len(b.Vertices) {
				t.Fatalf("geometry %d: %+v / %+v", i, a, b)
			}
		}
		if got[len(got)-1].Parent != "n1" || got[len(got)-1].Mark.State != "Completed" {
			t.Fatal(got)
		}
	}
}

func TestReviewXFDFReject(t *testing.T) {
	d := editOpen(t, plainDoc(0))
	for _, data := range []string{
		`<text page="99" rect="1,1,2,2"/>`,
		`<text page="0" rect="0,NaN,3,9"/>`,
		`<text page="0" rect="1,1,2,2" flags="hidden"/>`,
		`<text page="0" rect="1,1,2,2" inreplyto="gone"/>`,
		`<text page="0" rect="1,1,2,2" name="loop" inreplyto="loop"/>`,
		`<text page="0" rect="1,1,2,2" name="a"/><text page="0" rect="1,1,2,2" name="a"/>`,
		`<text page="0" rect="1,1,2,2"><script>run</script></text>`,
		`<text page="0" rect="1,1,2,2"><!DOCTYPE external></text>`,
		`<highlight page="0" rect="1,1,2,2" coords="1,2,3,4"/>`,
		`<link page="0" rect="1,1,2,2"/>`,
		`<line page="0" rect="1,1,2,2" start="9000,9000" end="9191,9090"/>`,
		`<text page="0" rect="1,1,2,2"><contents>first</contents><contents>second</contents></text>`,
	} {
		if rows, err := d.ReadReviewXFDF(t.Context(), strings.NewReader("<xfdf><annots>"+data+"</annots></xfdf>")); err == nil || len(rows) > 0 {
			t.Fatalf("accepted %s", data)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.ReadReviewXFDF(ctx, strings.NewReader("")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
