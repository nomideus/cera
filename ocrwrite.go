package cera

import (
	"context"
	"errors"
	"io"
	"math"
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
	if !(box.Dx() > 0 && box.Dy() > 0) {
		return errors.New("cera: invalid OCR rectangle")
	}
	return c.DrawOCRQuad(text, QuadOf(box), font)
}

// DrawOCRQuad adds one invisible character or word at its original angle.
// P contains the top-left, top-right, bottom-left and bottom-right of the
// oriented text in reading order. A PDF text matrix describes a parallelogram,
// so a mirrored, clipped or perspective-distorted run is rejected.
func (c *Canvas) DrawOCRQuad(text string, q Quad, font *CanvasFont) error {
	if font == nil || text == "" || len(text) > 32768 || !utf8.ValidString(text) || strings.IndexFunc(text, unicode.IsControl) >= 0 || !font.Covers(text) {
		return errors.New("cera: invalid OCR text or missing glyph")
	}
	a, b, d, last := q.P[0], q.P[1], q.P[2], q.P[3]
	x, y, u, v := b[0]-a[0], b[1]-a[1], d[0]-a[0], d[1]-a[1]
	w, h := math.Hypot(x, y), math.Hypot(u, v)
	if !(x*v-y*u > .01*w*h && math.Hypot(last[0]-b[0]-u, last[1]-b[1]-v) < .01) {
		return errors.New("cera: invalid OCR quadrilateral")
	}
	for _, p := range q.P {
		if !(p[0] >= 0 && p[1] >= 0 && p[0] <= c.w && p[1] <= c.h) {
			return errors.New("cera: OCR rectangle outside page")
		}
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
	size := h / (asc - desc)
	stretch := w / (size * advance)
	if !(size >= .001 && stretch >= .00001 && stretch <= 1e5) {
		return errors.New("cera: invalid OCR scale")
	}
	c.Save()
	c.cw.op("BT 3 Tr 0 Tc 0 Tw 100 Tz 0 Ts")
	c.cw.matrix(Matrix{x * stretch / w, y * stretch / w, -u / h, -v / h, a[0] + asc*size*u/h, a[1] + asc*size*v/h})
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

// OCRObjects enumerates existing non-painting text operators for an explicit
// repair. Visible runs and text used for clipping are never included.
func (p *Page) OCRObjects(ctx context.Context) ([]PageObject, error) {
	inv, err := p.probeObjects(ctx, true)
	if err != nil {
		return nil, err
	}
	var out []PageObject
	for _, x := range inv.objects {
		if x.Kind == "text" && x.state.mode == TextInvisible {
			out = append(out, x.PageObject)
		}
	}
	return out, nil
}

// WriteOCRRepair accepts only full replacements of editable, non-painting
// operators returned by OCRObjects. Their original font, baseline, occupied
// width, rendering mode and following pen are retained. Never a redaction.
func (d *Document) WriteOCRRepair(ctx context.Context, w io.Writer, edits []ObjectEdit) error {
	return d.writeObjects(ctx, w, edits, true)
}

// OCRQuality reports independent text checks after reopening a written
// document. All three must succeed at the supplied location.
type OCRQuality struct{ Selectable, Copyable, Searchable bool }

// CheckOCR checks selection, extracted text and exact search in the same
// non-painting span. A visible duplicate elsewhere is not evidence.
func (t *PageText) CheckOCR(ctx context.Context, box Rect, text string) (OCRQuality, error) {
	var report OCRQuality
	if err := ctx.Err(); err != nil {
		return report, err
	}
	if strings.TrimSpace(text) == "" || len(text) > 32768 || box.Dx() <= 0 || box.Dy() <= 0 {
		return report, errors.New("cera: invalid OCR check")
	}
	spans := t.InRect(box)
	for _, r := range spans {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		for _, ch := range t.Chars[r.Start:r.End] {
			if ch.Mode == TextInvisible {
				report.Selectable = true
				break
			}
		}
	}
	for _, m := range t.Find(text, SearchOptions{MatchCase: true, Context: -1}) {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		covered := false
		for _, r := range spans {
			if r.Start <= m.Range.Start && r.End >= m.Range.End {
				covered = true
				break
			}
		}
		if !covered {
			continue
		}
		hidden := true
		for _, ch := range t.Chars[m.Range.Start:m.Range.End] {
			if ch.Mode != TextInvisible {
				hidden = false
				break
			}
		}
		if !hidden {
			continue
		}
		report.Searchable = true
		if strings.Join(strings.Fields(t.TextOf(m.Range, TextFormat{})), " ") == strings.Join(strings.Fields(text), " ") {
			report.Copyable = true
			break
		}
	}
	return report, nil
}
