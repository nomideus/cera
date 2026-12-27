package cera

import (
	"bytes"
	"context"
	"testing"
)

func TestReviewLocation(t *testing.T) {
	ctx := t.Context()
	doc := editOpen(t, buildPDF([]string{"BT /F1 10 Tf 10 50 Td (price 12800 USD alpha beta) Tj ET"}, "/Resources << /Font << /F1 100 0 R >> >>", helvetica))
	before, err := doc.ReviewVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	text, err := NewTextIndex(doc, TextOptions{}, 1).Page(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if p := text.ReviewContext(Rect{0, 0, 500, 500}); p.Content == "" {
		t.Fatal(p)
	}
	b := new(bytes.Buffer)
	editor := doc.Edit()
	if _, err := editor.AddAnnotation(0, NewAnnotation{Subtype: "Text", Contents: "new", Markup: Markup{Bounds: Rect{1, 2, 21, 23}}}); err != nil {
		t.Fatal(err)
	}
	if err = editor.Update(b); err != nil {
		t.Fatal(err)
	}
	d := editOpen(t, b.Bytes())
	after, err := d.ReviewVersion(ctx)
	if err != nil || after == before {
		t.Fatal(err, after)
	}
	old, err := d.OpenRevision(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if key, err := old.ReviewVersion(ctx); err != nil || key != before {
		t.Fatal(key, before, err)
	}
	a := ReviewTarget{Key: "id", Group: "price", Values: [2]string{"12", "15"}}
	b1 := a
	b1.Key = "new"
	b1.Values[1] = "19"
	m, err := MatchReviewTargets(ctx, []ReviewTarget{a}, []ReviewTarget{b1, a}, true)
	if err != nil || m[0].Index != 1 || !m[0].Exact {
		t.Fatal(m, err)
	}
	m, err = MatchReviewTargets(ctx, []ReviewTarget{a}, []ReviewTarget{b1}, false)
	if err != nil || m[0].Index != 0 || m[0].Exact {
		t.Fatal(m, err)
	}
	m, err = MatchReviewTargets(ctx, []ReviewTarget{a}, []ReviewTarget{b1, b1}, false)
	if err != nil || !m[0].Ambiguous || m[0].Index >= 0 {
		t.Fatal(m, err)
	}
	m, err = MatchReviewTargets(ctx, []ReviewTarget{a, a}, []ReviewTarget{b1}, false)
	if err != nil || !m[0].Ambiguous || !m[1].Ambiguous {
		t.Fatal(m, err)
	}
	cc, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := doc.ReviewVersion(cc); err == nil {
		t.Fatal("canceled")
	}
}
