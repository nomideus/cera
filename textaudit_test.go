package cera

import (
	"context"
	"errors"
	"math"
	"testing"
)

func TestTextAudit(t *testing.T) {
	text := pageText(t, textPDF("BT /F1 12 Tf 8 30 Td 3 Tr (12300) Tj ET BT /F1 12 Tf 8 30 Td 3 Tr (12300) Tj ET", helvetica), nil)
	box := text.Lines[0].Quad.Bounds()
	rows, e := text.AuditText(t.Context(), []TextObservation{{box, "12800"}, {Rect{6, 6, 55, 12}, "12300"}})
	if e != nil || len(rows) != 2 || rows[0].Problems != NonPaintingText|DuplicateGlyphs|RecognitionConflict || rows[0].Text != "12300" || rows[1].Problems != PossibleDisplacement || rows[1].OtherBounds != box {
		t.Fatal(rows, e)
	}
	if text.String() != "12300" {
		t.Fatal(text.String())
	}
	rows, e = text.AuditText(t.Context(), []TextObservation{{box, "12 300"}})
	if e != nil || rows[0].Problems&RecognitionConflict != 0 {
		t.Fatal(rows, e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e = text.AuditText(ctx, nil); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if _, e = text.AuditText(t.Context(), []TextObservation{{Rect{0, 0, math.NaN(), 10}, "x"}}); e == nil {
		t.Fatal("accepted NaN")
	}
}
