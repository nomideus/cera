package cera

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"
)

// QuoteResolution holds the unique best place of a selection on one page.
// Page is zero-based. Ranges are in the order of the supplied quotes.
// No ranges means either a tie (Ambiguous) or no complete match.
type QuoteResolution struct {
	Page      int
	Ranges    []TextRange
	Ambiguous bool
}

// ResolveQuotes finds a saved selection, including disjoint parts of a
// rectangle, in a possibly repaginated document. Unlike FindQuote it checks
// all pages, scoring matches by the sum of the matching context lengths
// in runes. It reports ties instead of silently returning the first match.
// Each Exact must occur in reading order on the same page, without overlap.
// WholeWord and Context are ignored. A page layout error stops the search:
// skipping pages would not establish that a match is unique.
func (x *TextIndex) ResolveQuotes(ctx context.Context, qs []Quote, opt SearchOptions) (QuoteResolution, error) {
	if err := ctx.Err(); err != nil {
		return QuoteResolution{}, err
	}
	if len(qs) == 0 {
		return QuoteResolution{}, nil
	}
	n := normText{fold: !opt.MatchCase, strip: opt.IgnoreDiacritics}
	normalized := make([]Quote, len(qs))
	for i, q := range qs {
		normalized[i] = Quote{Prefix: n.query(q.Prefix), Exact: n.query(q.Exact), Suffix: n.query(q.Suffix)}
		if normalized[i].Exact == "" {
			return QuoteResolution{}, nil
		}
	}
	var result QuoteResolution
	best := -1
	for i := range x.doc.NumPages() {
		if err := ctx.Err(); err != nil {
			return QuoteResolution{}, err
		}
		t, err := x.Page(ctx, i)
		if err != nil {
			return QuoteResolution{}, err
		}
		match, err := t.resolveQuotes(ctx, normalized, opt)
		if err != nil {
			return QuoteResolution{}, err
		}
		if match == nil || match.score < best {
			continue
		}
		if match.score == best || match.tied {
			best = match.score
			result = QuoteResolution{Ambiguous: true}
			continue
		}
		best = match.score
		result = QuoteResolution{Page: i, Ranges: make([]TextRange, len(qs))}
		for j := len(qs) - 1; j >= 0; j-- {
			result.Ranges[j] = match.span
			match = match.prev
		}
	}
	if err := ctx.Err(); err != nil {
		return QuoteResolution{}, err
	}
	return result, nil
}

// Each occurrence only needs its best compatible predecessor and whether
// that choice was unique. A running maximum avoids enumerating combinations
// when several cells contain the same short text.
type quoteChain struct {
	prev  *quoteChain
	span  TextRange
	score int
	tied  bool
}

func (t *PageText) resolveQuotes(ctx context.Context, qs []Quote, opt SearchOptions) (*quoteChain, error) {
	c := t.searchCache()
	n := c.normText(t, opt)
	var prev []*quoteChain
	var best *quoteChain
	// Bound the retained chains even for a rectangle with many identical
	// single-character fragments on a very dense page.
	remaining := 1 << 18
	for k, q := range qs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var current []*quoteChain
		var pred *quoteChain
		var last TextRange
		for at := 0; at < len(n.s); {
			i := strings.Index(n.s[at:], q.Exact)
			if i < 0 {
				break
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			i += at
			j := i + len(q.Exact)
			// "aa" has two possible anchors in "aaa".
			_, w := utf8.DecodeRuneInString(n.s[i:])
			at = i + w
			span := c.match(t, n, i, j, -1).Range
			if span.Empty() || span == last {
				continue
			}
			last = span
			if remaining == 0 {
				return nil, errors.New("cera: too many quote candidates on one page")
			}
			remaining--
			score := commonSuffix(strings.TrimRight(n.s[:i], " "), q.Prefix) + commonPrefix(strings.TrimLeft(n.s[j:], " "), q.Suffix)
			if k != 0 {
				for len(prev) > 0 && prev[0].span.End <= span.Start {
					pred = betterChain(pred, prev[0])
					prev = prev[1:]
				}
				if pred == nil {
					continue
				}
				score += pred.score
			}
			m := &quoteChain{prev: pred, span: span, score: score, tied: pred != nil && pred.tied}
			if k == len(qs)-1 {
				best = betterChain(best, m)
			} else {
				current = append(current, m)
			}
		}
		if len(current) == 0 {
			break
		}
		prev = current
	}
	return best, nil
}

// Never mark a predecessor tied in place: an earlier successor may have
// chosen it before a second predecessor became eligible.
func betterChain(a, b *quoteChain) *quoteChain {
	if a == nil || b.score > a.score {
		return b
	}
	if a.score == b.score && !a.tied {
		copyOfA := *a
		copyOfA.tied = true
		return &copyOfA
	}
	return a
}
