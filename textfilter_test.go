package cera

import (
	"strings"
	"testing"
)

func TestFilteredOffsets(t *testing.T) {
	text := pageText(t, textPDF("BT /F1 12 Tf 10 30 Td (Cost) Tj 3 Tr (123) Tj 0 Tr (USD) Tj ET", helvetica), nil)
	var parts []string
	for lo, hi := range text.FilteredOffsets(func(c TextChar) bool { return c.Mode != TextInvisible }) {
		if lo == hi || len(text.Quads(text.RangeOfOffsets(lo, hi))) == 0 {
			t.Fatal(lo, hi)
		}
		parts = append(parts, text.String()[lo:hi])
	}
	if strings.Join(parts, "/") != "Cost/USD" || text.Chars[0].Mapping == MappingMissing {
		t.Fatal(parts, text.Chars)
	}
}
func TestAppearanceSource(t *testing.T) {
	data := buildPDF([]string{""}, "/Annots [100 0 R 102 0 R]",
		"<< /Subtype /FreeText /Rect [0 5 70 35] /AP << /N 101 0 R >> >>",
		stream("/Type /XObject /Subtype /Form /BBox [0 0 70 30] /Resources << /Font << /F1 104 0 R >> >>", "BT /F1 12 Tf 1 8 Td (A) Tj ET"),
		"<< /Subtype /Widget /Rect [0 40 70 70] /AP << /N 103 0 R >> >>",
		stream("/Type /XObject /Subtype /Form /BBox [0 0 70 30] /Resources << /Font << /F1 104 0 R >> >>", "BT /F1 12 Tf 1 8 Td (B) Tj ET"), helvetica)
	tx := pageText(t, data, nil)
	if len(tx.Chars) != 2 {
		t.Fatal(tx.String())
	}
	for _, c := range tx.Chars {
		if c.Appearance != int32(c.Code-'A'+1) || c.Widget != (c.Text == "B") {
			t.Fatal(c)
		}
	}
}
