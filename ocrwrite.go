package cera

import (
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// DrawOCRText adds one selectable, invisible run over the displayed
// rectangle of a recognised line or word. Text rendering mode 3 leaves the
// underlying artwork untouched. Supply the smallest accurate runs available
// for selection. The font must cover every character, since a substitute
// question mark would corrupt the searchable layer.
func (c *Canvas) DrawOCRText(text string, box Rect, font *CanvasFont) error {
	if font == nil || text == "" || len(text) > 32768 || !utf8.ValidString(text) || strings.IndexFunc(text, unicode.IsControl) >= 0 || !font.Covers(text) {
		return errors.New("cera: invalid OCR text or missing glyph")
	}
	if !(box.X0 >= 0 && box.Y0 >= 0 && box.X1 <= c.w && box.Y1 <= c.h && box.Dx() > 0 && box.Dy() > 0) {
		return errors.New("cera: OCR rectangle outside page")
	}
	e := font.encoder(c)
	if e == nil {
		return errors.New("cera: invalid OCR font")
	}
	asc, desc := font.Metrics()
	advance := e.width(text)
	if !(asc > desc && advance > 0) {
		return errors.New("cera: invalid OCR font metrics")
	}
	size := box.Dy() / (asc - desc)
	stretch := box.Dx() / (size * advance)
	if !(size >= .001 && stretch >= .00001 && stretch <= 1e5) {
		return errors.New("cera: invalid OCR scale")
	}
	c.Save()
	c.cw.op("BT 3 Tr 0 Tc 0 Tw 100 Tz 0 Ts")
	c.cw.matrix(Matrix{stretch, 0, 0, -1, box.X0, box.Y0 + asc*size})
	c.cw.op("Tm")
	e.size = size
	if font.fb == nil {
		e.selectFont(&c.cw, nil)
		if !slices.Contains(c.fonts, font) {
			c.fonts = append(c.fonts, font)
		}
	}
	show(&c.cw, e, text, 0, 0)
	c.cw.op("ET")
	c.Restore()
	return nil
}
