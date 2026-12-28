package cera

import (
	"context"
	"strings"
	"testing"
)

func TestHasOnlyBodyText(t *testing.T) {
	const body = "BT /F1 12 Tf 10 60 Td (Alpha) Tj ET "
	for _, tc := range []struct {
		name    string
		content string
		want    bool
	}{
		{"body", body, true},
		{"tagged", "/P << /MCID 0 >> BDC " + body + " EMC", true},
		{"empty", "", false},
		{"hidden", body + "BT /F1 12 Tf 10 30 Td 3 Tr (X) Tj ET", false},
		{"clip-only", body + "BT /F1 12 Tf 10 30 Td 7 Tr (X) Tj ET", false},
		{"artifact", body + "/Artifact BMC BT /F1 12 Tf 10 30 Td (Page) Tj ET EMC", false},
		{"replacement", body + "/Span << /ActualText (Beta) >> BDC " + body + " EMC", false},
		{"clipped", body + "q 0 0 10 10 re W n " + body + " Q", false},
		{"missing font", body + "BT /Missing 12 Tf 10 30 Td (X) Tj ET", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := Open(textPDF(tc.content, helvetica))
			if err != nil {
				t.Fatal(err)
			}
			p, err := doc.Page(0)
			if err != nil {
				t.Fatal(err)
			}
			got, err := p.HasOnlyBodyText(t.Context(), RunOptions{})
			if err != nil || got != tc.want {
				t.Fatalf("classification %t, %v", got, err)
			}
			if tc.want {
				txt, err := p.TextWith(t.Context(), TextOptions{ClipToBox: true})
				if err != nil || txt.String() != "Alpha" {
					t.Fatalf("text %q, %v", txt.String(), err)
				}
			}
		})
	}
}

func TestBodyTextAppearance(t *testing.T) {
	data := buildPDF([]string{"BT /F1 12 Tf 10 60 Td (A) Tj ET"}, "/Annots [100 0 R] /Resources << /Font << /F1 102 0 R >> >>",
		"<< /Subtype /FreeText /Rect [0 5 70 35] /AP << /N 101 0 R >> >>",
		stream("/Type /XObject /Subtype /Form /BBox [0 0 70 30] /Resources << /Font << /F1 102 0 R >> >>", "BT /F1 12 Tf 1 8 Td (B) Tj ET"), helvetica)
	doc, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []AnnotMode{AnnotsView, AnnotsNone} {
		if plain, err := p.HasOnlyBodyText(t.Context(), RunOptions{Annotations: mode}); err != nil || plain != (mode == AnnotsNone) {
			t.Fatalf("mode %v: %t %v", mode, plain, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if plain, err := p.HasOnlyBodyText(ctx, RunOptions{}); err == nil || plain {
		t.Fatalf("cancelled: %t %v", plain, err)
	}
}

func BenchmarkBodyTextClassification(b *testing.B) {
	doc, err := Open(textPDF("BT /F1 11 Tf 10 90 Td "+strings.Repeat("(alpha beta gamma) Tj 0 -2 Td ", 30)+" ET", helvetica))
	if err != nil {
		b.Fatal(err)
	}
	p, err := doc.Page(0)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("Probe", func(b *testing.B) {
		for b.Loop() {
			if ok, err := p.HasOnlyBodyText(b.Context(), RunOptions{}); err != nil || !ok {
				b.Fatal(ok, err)
			}
		}
	})
	b.Run("Layout", func(b *testing.B) {
		for b.Loop() {
			if _, err := p.TextWith(b.Context(), TextOptions{ClipToBox: true}); err != nil {
				b.Fatal(err)
			}
		}
	})
}
