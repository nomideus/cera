package cera

import (
	"context"
	"errors"
	"iter"
)

// PageSelection is one nonempty part of a document selection. All fields
// describe the same text range. Quads are in displayed page coordinates.
type PageSelection struct {
	Page  int
	Range TextRange
	Text  string
	Quads []Quad
	Quote Quote
}

// Selection visits the text between two caret positions in reading order,
// expanding the endpoints to whole units. Unlike TextOf it also returns the
// exact per-page geometry and quotes so callers can highlight and cite each
// page separately. Stop iteration to avoid laying out the remaining pages.
func (x *TextIndex) Selection(ctx context.Context, a, b DocPos, unit Granularity, format TextFormat, contextRunes int) iter.Seq2[PageSelection, error] {
	if b.Page < a.Page || b.Page == a.Page && b.Pos < a.Pos {
		a, b = b, a
	}
	return func(yield func(PageSelection, error) bool) {
		if a.Page < 0 || b.Page >= x.doc.NumPages() || unit > SelectBlocks || contextRunes < 0 {
			yield(PageSelection{}, errors.New("cera: invalid selection"))
			return
		}
		for i := a.Page; i <= b.Page; i++ {
			if err := ctx.Err(); err != nil {
				yield(PageSelection{}, err)
				return
			}
			t, err := x.Page(ctx, i)
			if err != nil {
				yield(PageSelection{}, err)
				return
			}
			span := t.All()
			if i == a.Page {
				span.Start = a.Pos
			}
			if i == b.Page {
				span.End = b.Pos
			}
			if span.Start < 0 || span.End > TextPos(len(t.Chars)) || span.End < span.Start {
				yield(PageSelection{}, errors.New("cera: caret outside page"))
				return
			}
			if span.Empty() && a.Page != b.Page {
				continue
			}
			span = t.Select(span.Start, span.End, unit)
			if span.Empty() {
				continue
			}
			part := PageSelection{Page: i, Range: span, Text: t.TextOf(span, format), Quads: t.Quads(span), Quote: t.QuoteOf(span, contextRunes)}
			if err := ctx.Err(); err != nil {
				yield(PageSelection{}, err)
				return
			}
			if !yield(part, nil) {
				return
			}
		}
	}
}
