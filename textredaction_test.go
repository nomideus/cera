package cera

import (
	"strings"
	"testing"
)

func TestGlyphRedactionReadings(t *testing.T) {
	for _, show := range []string{
		"3.1 Tc (Alpha) Tj 0 Tc",
		"[(A) -155 (l) -155 (p) -155 (h) -155 (a)] TJ",
		"(Al) Tj 3 Tr (X) Tj 0 Tr [667 (pha)] TJ",
		"(Al) Tj 7 Tr (X) Tj 0 Tr [667 (pha)] TJ",
		"(Al) Tj /Span << /ActualText (X) >> BDC (p) Tj EMC (ha) Tj",
	} {
		content := "BT /F1 20 Tf 30 200 Td " + show + " ( Tail) Tj ET"
		read := layoutPage(t, content, TextOptions{ClipToBox: true}, "")
		before := read.String()
		if before == "Alpha Tail" {
			t.Fatal("expected distinct reading", show, before)
		}
		view := layoutPage(t, content, TextOptions{ClipToBox: true, PaintedOnly: true, IgnoreActualText: true}, "")
		raw := view.WithoutInferredSpaces()
		if raw.String() != "Alpha Tail" || read.String() != before || raw.Offset(5) != 5 {
			t.Fatal(show, raw.String(), read.String(), raw.Offset(5))
		}
		box := raw.RedactionQuads(raw.RangeOfOffsets(0, 5))
		if len(box) != 1 || box[0].Bounds().X1 != raw.Chars[4].Box.X1 || box[0].Bounds().X0 != 30 {
			t.Fatal(show, box)
		}
	}
}

func TestRedactionRevisedGeometry(t *testing.T) {
	src := layoutPage(t, "BT /F1 20 Tf 40 55 Td 3.1 Tc (Alpha) Tj 0 Tc ( iiiiiiiiiiiiiiii) Tj ET", TextOptions{}, "")
	line := src.Lines[0].Quad
	for _, text := range []string{"Alpha iiiiiiiiiiiiiiii", "Alpha corrected and longer"} {
		r := LineRevision{Line: 0, Bounds: line.Bounds(), Original: src.String(), Text: text}
		reviewed, err := src.Revised(t.Context(), []LineRevision{r})
		if err != nil || reviewed.String() != text || !strings.HasPrefix(src.String(), "A l p h a") {
			t.Fatal(err, src.String(), text)
		}
		qs := reviewed.RedactionQuads(reviewed.RangeOfOffsets(0, 5))
		want := line
		if strings.HasSuffix(text, "iiii") {
			want = src.Quads(TextRange{0, 5})[0]
		}
		if len(qs) != 1 || qs[0] != want {
			t.Fatal(text, qs, want)
		}
	}
}

func TestTextClipToBoxContent(t *testing.T) {
	for _, clip := range []string{
		"20 25 105 45 re W n",
		"0 0 360 240 re W n 20 25 105 45 re W* n",
		"1 0 0 1 20 25 cm 0 0 105 45 re W n",
		"0 0 360 240 re 180 30 150 60 re W* n",
		"0 0 350 230 re W n 0 0 m 360 240 l 0 240 l h W n",
		"0 0 0 0 re W n",
	} {
		content := "q " + clip + " BT /F1 20 Tf 200 50 Td (Hidden) Tj ET Q " +
			"BT /F1 12 Tf 40 30 Td /Span << /ActualText (Page) >> BDC (Title) Tj EMC ET " +
			"BT /F1 12 Tf 40 175 Td 3 Tr (OCR) Tj ET"
		raw := layoutPage(t, content, TextOptions{}, "")
		view := layoutPage(t, content, TextOptions{ClipToBox: true}, "")
		if !strings.Contains(raw.String(), "Hidden") || strings.Contains(view.String(), "Hidden") || !strings.Contains(view.String(), "Page") || !strings.Contains(view.String(), "OCR") {
			t.Fatal(clip, raw.String(), view.String())
		}
	}
}

func TestTextClipToBoxReplacement(t *testing.T) {
	view := layoutPage(t, "q 35 20 12 40 re W n BT /F1 20 Tf 40 30 Td /Span << /ActualText (Leak) >> BDC (ABC) Tj EMC ET Q", TextOptions{ClipToBox: true}, "")
	if view.String() != "A" || !view.HasActualText {
		t.Fatal(view.String())
	}
}

func TestTrackedTextLeavesWordBoundaries(t *testing.T) {
	for _, tc := range []struct{ show, want string }{
		{"3.1 Tc (Alpha) Tj 0 Tc [-300 (Beta)] TJ", "Alpha Beta"},
		{"31 Tc (Alpha) Tj 0 Tc [-300 (Beta)] TJ", "Alpha Beta"},
		{"40 Tc (Al) Tj (pha) Tj 0 Tc ( Beta) Tj", "Alpha Beta"},
		{"[(A) -155 (l) -155 (p) -155 (h) -155 (a) -400 (Beta)] TJ", "Alpha Beta"},
		{"[(A) -1600 (l) -1600 (p) -1600 (h) -1600 (a) -400 (Beta)] TJ", "Alpha Beta"},
		{"[(Alpha) -300 (Beta) -300 (Gamma)] TJ", "Alpha Beta Gamma"},
		{"(Alpha Beta) Tj", "Alpha Beta"},
		{"(Alpha) Tj 180 0 Td (Beta) Tj", "Alpha\n\nBeta"},
	} {
		t.Run(tc.show, func(t *testing.T) {
			src := layoutPage(t, "BT /F1 20 Tf 20 200 Td "+tc.show+" ET", TextOptions{ClipToBox: true}, "")
			before := src.String()
			joined := src.JoinTrackedText()
			if joined.String() != tc.want || src.String() != before {
				t.Fatalf("before %q after %q want %q", before, joined.String(), tc.want)
			}
			quads := joined.RedactionQuads(joined.RangeOfOffsets(0, 5))
			if len(quads) != 1 || quads[0].Bounds().X1 != joined.Chars[4].Box.X1 || quads[0].Bounds().X0 != 20 {
				t.Fatal(quads)
			}
		})
	}
}

func TestTransparentRunRedaction(t *testing.T) {
	for _, tc := range []struct{ gs, mode, want string }{
		{"/ca 0", "0", "Alpha"},
		{"/CA 0", "1", "Alpha"},
		{"/ca 0 /CA 0", "2", "Alpha"},
		{"/ca 0", "2", "AlXpha"},
		{"/CA 0", "2", "AlXpha"},
		{"/ca 0.5", "0", "AlXpha"},
	} {
		s := "BT /F1 20 Tf 20 50 Td (Al) Tj /T gs " + tc.mode + " Tr (X) Tj /O gs 0 Tr [667 (pha)] TJ ET"
		raw := buildPDF([]string{s}, "/Resources << /Font << /F1 100 0 R >> /ExtGState << /T << "+tc.gs+" >> /O << /ca 1 /CA 1 >> >> >>", helvetica)
		doc, err := Open(raw)
		if err != nil {
			t.Fatal(err)
		}
		p, err := doc.Page(0)
		if err != nil {
			t.Fatal(err)
		}
		reading, err := p.Text(t.Context())
		if err != nil || reading.String() != "AlXpha" || reading.HasNonPainting != (tc.want == "Alpha") {
			t.Fatal(tc, reading.String(), err)
		}
		view, err := p.TextWith(t.Context(), TextOptions{ClipToBox: true, PaintedOnly: true})
		if err != nil || view.String() != tc.want {
			t.Fatal(tc, view.String(), err)
		}
		plain, err := p.HasOnlyBodyText(t.Context(), RunOptions{})
		if err != nil || plain != (tc.want == "AlXpha") {
			t.Fatal(tc, plain, err)
		}
	}
}
