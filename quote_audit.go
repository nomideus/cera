package cera

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

// QuoteRegion is one part of a candidate in original, page-local character
// coordinates. A quote split by repagination may have two regions.
type QuoteRegion struct {
	Page, Part int // zero-based
	Span       TextRange
}

// QuoteCandidate is a location to review, never permission to replace the
// original citation. Changed counts parts inferred from surrounding text.
// Score counts matching context runes. Ties require human disambiguation.
type QuoteCandidate struct {
	Regions        []QuoteRegion
	Changed, Score int
}

var errQuoteBudget = errors.New("cera: quote audit limit exceeded")

// AuditQuotes lays each page out once for a batch of citations. Each row is
// an ordered selection of one or more disjoint quotes. Results include up to
// eight best distinct candidates per row. Exact matches precede suggestions.
// Search uses a sliding window of two adjacent pages so a sentence that now
// straddles a page break keeps its original character ranges on both pages.
// This operation reads the whole document and must not serve partial grants.
func (x *TextIndex) AuditQuotes(ctx context.Context, rows [][]Quote) ([][]QuoteCandidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if x.doc.Permissions()&PermCopy == 0 {
		return nil, ErrNotPermitted
	}
	if len(rows) > 256 {
		return nil, errQuoteBudget
	}
	qs := make([][]Quote, len(rows))
	left, parts := 1<<20, 2048
	for i, row := range rows {
		parts -= len(row)
		if parts < 0 || len(row) > 128 {
			return nil, errQuoteBudget
		}
		for _, q := range row {
			left -= len(q.Prefix) + len(q.Exact) + len(q.Suffix)
			if left < 0 {
				return nil, errQuoteBudget
			}
			n := normText{}
			q = Quote{Prefix: n.query(q.Prefix), Exact: n.query(q.Exact), Suffix: n.query(q.Suffix)}
			if q.Exact == "" {
				return nil, errors.New("cera: empty quote")
			}
			qs[i] = append(qs[i], q)
		}
	}
	out := make([][]QuoteCandidate, len(rows))
	var prev *PageText
	for i := range x.doc.NumPages() {
		t, err := x.Page(ctx, i)
		if err != nil {
			return nil, err
		}
		w := auditPage(t, i)
		if len(w.s) > 8<<20 {
			return nil, errQuoteBudget
		}
		if err := w.collect(ctx, qs, out); err != nil {
			return nil, err
		}
		if prev != nil {
			a := auditPage(prev, i-1)
			// Try the two plausible joins. Map either one to original glyphs.
			for _, space := range []string{" ", ""} {
				first := strings.TrimRight(a.s, " ")
				if space == "" {
					first = strings.TrimSuffix(first, "-")
				}
				b := strings.TrimLeft(w.s, " ")
				if first == "" || b == "" {
					continue
				}
				joined := auditWindow{s: first + space + b, page: i - 1, a: prev, b: t, split: len(first), bstart: len(first) + len(space), bskip: len(w.s) - len(b)}
				if err := joined.collect(ctx, qs, out); err != nil {
					return nil, err
				}
			}
		}
		prev = t
	}
	return out, ctx.Err()
}

type auditWindow struct {
	s                          string
	page, split, bstart, bskip int
	a, b                       *PageText
}

func auditPage(t *PageText, i int) auditWindow {
	s := t.searchCache().normText(t, SearchOptions{MatchCase: true}).s
	return auditWindow{s: s, page: i, split: len(s), a: t}
}

type auditHit struct {
	lo, hi, score int
	changed       bool
}
type auditChain struct {
	hit            auditHit
	score, changed int
	prev           *auditChain
}

func preferAudit(ac, as, bc, bs int) bool { return ac < bc || ac == bc && as > bs }

func (w auditWindow) collect(ctx context.Context, qs [][]Quote, out [][]QuoteCandidate) error {
	for i, row := range qs {
		if err := ctx.Err(); err != nil {
			return err
		}
		var last []*auditChain
		// A bounded number of prefixes per endpoint suffices. A prefix which
		// ends before the next hit remains eligible for all later hits.
		budget := 1 << 16
		for part, q := range row {
			hits, err := auditHits(ctx, w.s, q)
			if err != nil {
				return err
			}
			var chains, front []*auditChain
			for _, h := range hits {
				if w.b != nil && part == 0 && h.lo >= w.split {
					continue
				}
				if w.b != nil && part == len(row)-1 && h.hi <= w.bstart {
					continue
				}
				for len(last) > 0 && last[0].hit.hi <= h.lo {
					p := last[0]
					last = last[1:]
					at := 0
					for at < len(front) && !preferAudit(p.changed, p.score, front[at].changed, front[at].score) {
						at++
					}
					if at < 8 {
						front = slices.Insert(front, at, p)
						front = front[:min(8, len(front))]
					}
				}
				if part == 0 {
					front = []*auditChain{nil}
				}
				for _, pre := range front {
					if budget <= 0 {
						return errQuoteBudget
					}
					budget--
					c := &auditChain{hit: h, score: h.score, prev: pre}
					if h.changed {
						c.changed++
					}
					if pre != nil {

						c.score += pre.score
						c.changed += pre.changed
					}
					chains = append(chains, c)
				}
			}
			if len(chains) == 0 {
				last = nil
				break
			}
			slices.SortStableFunc(chains, func(a, b *auditChain) int { return a.hit.hi - b.hit.hi })
			last = chains
		}
		for _, c := range last {
			at := 0
			for at < len(out[i]) && !preferAudit(c.changed, c.score, out[i][at].Changed, out[i][at].Score) {
				at++
			}
			if at >= 8 {
				continue
			}
			cand := QuoteCandidate{Changed: c.changed, Score: c.score}
			for p, j := c, len(row)-1; p != nil; p, j = p.prev, j-1 {
				appendRange := func(page int, t *PageText, lo, hi int) {
					cache := t.searchCache()
					span := cache.match(t, cache.normText(t, SearchOptions{MatchCase: true}), lo, hi, -1).Range
					if !span.Empty() {
						cand.Regions = append(cand.Regions, QuoteRegion{page, j, span})
					}
				}
				lo, hi := p.hit.lo, p.hit.hi
				if w.b != nil && hi > w.bstart {
					appendRange(w.page+1, w.b, max(0, lo-w.bstart)+w.bskip, hi-w.bstart+w.bskip)
				}
				if lo < w.split {
					appendRange(w.page, w.a, lo, min(hi, w.split))
				}
			}
			if len(cand.Regions) < len(row) {
				continue
			}
			slices.Reverse(cand.Regions)
			// Ligatures and ActualText may expand offsets to a whole group.
			// Reject disjoint matches that would then reuse a glyph.
			valid := true
			for k, r := range cand.Regions {
				if k == 0 {
					valid = r.Part == 0
					continue
				}
				prev := cand.Regions[k-1]
				if prev.Part+1 < r.Part || prev.Page == r.Page && prev.Span.End > r.Span.Start {
					valid = false
					break
				}
			}
			if !valid || cand.Regions[len(cand.Regions)-1].Part != len(row)-1 {
				continue
			}
			if j := slices.IndexFunc(out[i], func(a QuoteCandidate) bool { return slices.Equal(a.Regions, cand.Regions) }); j >= 0 {
				if j < at {
					continue
				}
				out[i] = slices.Delete(out[i], j, j+1)
			}
			out[i] = slices.Insert(out[i], at, cand)
			out[i] = out[i][:min(8, len(out[i]))]
		}
	}
	return ctx.Err()
}

func auditHits(ctx context.Context, s string, q Quote) ([]auditHit, error) {
	var hits []auditHit
	add := func(i, j int, changed bool) {
		score := commonSuffix(strings.TrimRight(s[:i], " "), q.Prefix) + commonPrefix(strings.TrimLeft(s[j:], " "), q.Suffix)
		if changed {
			score += commonPrefix(s[i:j], q.Exact) + commonSuffix(s[i:j], q.Exact)
		}
		hits = append(hits, auditHit{i, j, score, changed})
	}
	each := func(needle string, fn func(int)) error {
		for pos, n := 0, 0; pos < len(s); n++ {
			if n%128 == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			i := strings.Index(s[pos:], needle)
			if i < 0 {
				break
			}
			if n >= 8192 || len(hits) >= 8192 {
				return errQuoteBudget
			}
			i += pos
			fn(i)
			_, step := utf8.DecodeRuneInString(s[i:])
			pos = i + step
		}
		return nil
	}
	if err := each(q.Exact, func(i int) { add(i, i+len(q.Exact), false) }); err != nil {
		return nil, err
	}
	// Infer one edited interval between two unchanged boundaries. Prefer the
	// outside context for short values; allow internal edges for long quotes.
	pre, suf := []rune(q.Prefix), []rune(q.Suffix)
	exact := []rune(q.Exact)
	if len(exact) <= 2048 {
		left, right := "", ""
		if len(exact) >= 8 {
			n := min(8, len(exact)/3)
			left, right = string(exact[:n]), string(exact[len(exact)-n:])
		}
		for _, outside := range []bool{true, false} {
			head, tail := left, right
			if outside {
				if len(pre) >= 2 {
					head = string(pre[max(0, len(pre)-10):])
				}
				if len(suf) >= 2 {
					tail = string(suf[:min(10, len(suf))])
				}
			}
			if head == "" || tail == "" || !outside && len(pre) < 2 && len(suf) < 2 {
				continue
			}
			if err := each(head, func(i int) {
				start := i + len(head)
				from := i
				if outside && len(pre) >= 2 {
					from = start
					if from < len(s) && s[from] == ' ' {
						from++
					}
				}
				limit := min(len(s), start+len(q.Exact)*2+32+len(tail))
				end := strings.Index(s[start:limit], tail)
				if end < 0 {
					return
				}
				to := start + end + len(tail)
				if outside && len(suf) >= 2 {
					to -= len(tail)
					if to > 0 && s[to-1] == ' ' {
						to--
					}
				}
				if from >= to || to-from > 2*len(q.Exact)+32 || s[from:to] == q.Exact {
					return
				}
				add(from, to, true)
			}); err != nil {
				return nil, err
			}
		}
	}
	slices.SortStableFunc(hits, func(a, b auditHit) int {
		if a.lo != b.lo {
			return a.lo - b.lo
		}
		return a.hi - b.hi
	})
	return slices.Compact(hits), nil
}
