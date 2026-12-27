package cera

import (
	"context"
	"testing"
)

func TestRevisedReading(t *testing.T) {
	src := pageText(t, textPDF("BT /F1 12 Tf 8 30 Td 3 Tr (12300) Tj ET", helvetica), nil)
	r := LineRevision{Line: 0, Original: "12300", Text: "12800", Bounds: src.Lines[0].Quad.Bounds()}
	for _, s := range []string{"12800", "125.8 USD", "5"} {
		r.Text = s
		other, err := src.Revised(t.Context(), []LineRevision{r})
		if err != nil {
			t.Fatal(err)
		}
		if src.String() != "12300" || other.String() != s || !other.Chars[0].Revised || src.Chars[0].Revised || other.Chars[0].Mode != TextInvisible || len(other.InRect(r.Bounds)) != 1 {
			t.Fatal(src.String(), other.String())
		}
	}
	r.Original = "bad"
	if _, err := src.Revised(t.Context(), []LineRevision{r}); err == nil {
		t.Fatal("stale source")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := src.Revised(ctx, nil); err == nil {
		t.Fatal("uncancelled")
	}
}
