package cera

import (
	"github.com/go-opentype/fonts/arimo"
	"testing"
)

func TestGlyphInfoAndFontRules(t *testing.T) {
	rule := FontRule{FontSelector: FontSelector{Name: "Ryumin-Light", Ordering: "Japan1", Vertical: true}, Program: arimo.TTF}
	for _, invalid := range [][]FontRule{{rule, rule}, {{FontSelector: rule.FontSelector, Program: []byte("invalid")}}} {
		if _, err := WithFontRules(nil, invalid...); err == nil {
			t.Fatal("invalid rule accepted")
		}
	}
	p, err := WithFontRules(nil, rule)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		enc               string
		vertical, missing bool
		source            FontSource
	}{{"UniJIS-UCS2-H", false, true, FontUnavailable}, {"UniJIS-UCS2-V", true, false, FontRuleMatch}} {
		data := textPDF("BT /F1 12 Tf 60 60 Td <00484e00> Tj ET", cidFont("/"+tc.enc, "/DW 1000"))
		text := pageText(t, data, p)
		if len(text.Chars) != 2 {
			t.Fatal(text.String())
		}
		font, gid, missing := text.Chars[0].GlyphInfo()
		if font.Source != tc.source || font.Vertical != tc.vertical || font.Encoding != tc.enc || missing != tc.missing || !missing && gid == 0 {
			t.Fatal(tc, font, gid, missing)
		}
		if _, _, missing := text.Chars[1].GlyphInfo(); !missing {
			t.Fatal("Arimo has no Han glyph")
		}
	}
}
