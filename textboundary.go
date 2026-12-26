package cera

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// BoundaryPassage describes one end of a searchable paragraph. Supply
// [Start,End) byte offsets into PageText.String, or a single OCR line
// with offsets left at zero. Callers choose passages after source filtering
// and must not bridge independent cells or unapproved pages.
type BoundaryPassage struct {
	Start, End int
	OCR        string
}

// BoundaryMatch spans exactly two consecutive pages. Range is a page-local
// character interval. OCR runs have an empty range and retain their exact
// original bytes in Quote.Exact. Context never extends beyond the passage.
type BoundaryMatch struct {
	Parts [2]DocMatch
	Text  string
}

// FindBoundary looks for one literal crossing page and page+1, using only
// those two pages and at most 16 KiB of source per side. A break between
// CJK characters adds no space. A trailing discretionary hyphen or a
// Latin word broken before a lower-case letter is joined for search only.
// The ranges returned for drawing and quoting include the original hyphen.
func (x *TextIndex) FindBoundary(ctx context.Context, page int, parts [2]BoundaryPassage, query string, opt SearchOptions) (*BoundaryMatch, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if page < 0 || page >= x.doc.NumPages()-1 || len(query) > 16384 || !utf8.ValidString(query) {
		return nil, errors.New("cera: invalid boundary query or page")
	}
	if x.doc.Permissions()&PermCopy == 0 {
		return nil, ErrNotPermitted
	}
	const edge = 16384
	var layout [2]*PageText
	var source [2]string
	var origin [2]int
	for i, p := range parts {
		var s string
		if p.OCR != "" {
			if p.Start != 0 || p.End != 0 || !utf8.ValidString(p.OCR) {
				return nil, errors.New("cera: invalid OCR passage")
			}
			s = p.OCR
		} else {
			t, err := x.Page(ctx, page+i)
			if err != nil {
				return nil, err
			}
			layout[i] = t
			raw := t.String()
			if p.Start < 0 || p.End <= p.Start || p.End > len(raw) || !utf8.RuneStart(raw[p.Start]) || (p.End < len(raw) && !utf8.RuneStart(raw[p.End])) {
				return nil, errors.New("cera: invalid passage bounds")
			}
			s = raw[p.Start:p.End]
		}
		l := strings.TrimLeftFunc(s, unicode.IsSpace)
		origin[i] = p.Start + len(s) - len(l)
		s = strings.TrimRightFunc(l, unicode.IsSpace)
		if len(s) > edge {
			if i == 0 {
				cut := runeStart(s, len(s)-edge)
				origin[i] += cut
				s = s[cut:]
			} else {
				s = s[:runeStart(s, edge)]
			}
		}
		if s == "" {
			return nil, nil
		}
		source[i] = s
	}
	first, last := source[0], source[1]
	a, aw := utf8.DecodeLastRuneInString(first)
	b, _ := utf8.DecodeRuneInString(last)
	prev, _ := utf8.DecodeLastRuneInString(first[:len(first)-aw])
	cjk := func(r rune) bool {
		return unicode.In(r, unicode.Han, unicode.Katakana, unicode.Hiragana, unicode.Hangul)
	}
	sep := " "
	if a == '\u00ad' || ((a == '-' || a == '‐' || a == '‑') && unicode.IsLetter(prev) && unicode.IsLower(b)) {
		first = first[:len(first)-aw]
		sep = ""
	} else if cjk(a) && cjk(b) {
		sep = ""
	}
	joined := first + sep + last
	n := normalize(joined, !opt.MatchCase, opt.IgnoreDiacritics)
	q := n.query(query)
	if q == "" || len(n.s) < len(q) {
		return nil, nil
	}
	seam := len(first) + len(sep)
	if opt.Context > 128 {
		opt.Context = 128
	}
	// A complete single-page hit must not hide an overlapping boundary hit.
	for at := 0; at <= len(n.s)-len(q); {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		off := strings.Index(n.s[at:], q)
		if off < 0 {
			return nil, nil
		}
		i := at + off
		at = i + 1
		j := i + len(q)
		start, end := int(n.lo[i]), int(n.hi[j-1])
		if start >= len(first) {
			return nil, nil
		}
		if end <= seam || opt.WholeWord && !n.wordBounds(i, j) {
			continue
		}
		m := &BoundaryMatch{Text: strings.Clone(joined[start:end])}
		for side, t := range layout {
			lo, hi := 0, len(source[side])
			if side == 0 {
				lo = start
			} else {
				hi = end - seam
			}
			v := &m.Parts[side]
			v.Page = page + side
			v.Quote = (&joinedText{s: source[side]}).quote(lo, hi, opt.Context)
			if t != nil {
				v.Range = t.RangeOfOffsets(origin[side]+lo, origin[side]+hi)
				if v.Range.End <= v.Range.Start {
					return nil, nil
				}
			}
		}
		return m, nil
	}
	return nil, nil
}
