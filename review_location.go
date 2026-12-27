package cera

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ReviewVersion identifies the complete input bytes, including the precise
// end of a historical revision. Reopening the same bytes gives the same key.
func (d *Document) ReviewVersion(ctx context.Context) (id string, err error) {
	defer recoverPanic(&err)
	if d.Permissions()&PermCopy == 0 {
		return "", ErrNotPermitted
	}
	n := d.r.SourceSize()
	src := d.r.SourceRange(0, n)
	h := sha256.New()
	buf := make([]byte, 64<<10)
	for n > 0 {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		p := buf[:min(n, int64(len(buf)))]
		if _, err := io.ReadFull(src, p); err != nil {
			return "", err
		}
		h.Write(p)
		n -= int64(len(p))
	}
	return fmt.Sprintf("%x", h.Sum(nil)), ctx.Err()
}

// ReviewContext supplies the adjacent text and the exact content hash of
// the selected runs. No text outside this displayed page is inspected.
type ReviewContext struct{ Before, After, Content string }

func (t *PageText) ReviewContext(r Rect) ReviewContext {
	var v ReviewContext
	if !(r.X0 < r.X1 && r.Y0 < r.Y1) {
		return v
	}
	spans := t.InRect(r)
	if len(spans) == 0 {
		return v
	}
	h := sha256.New()
	for i, b := range spans {
		q := t.QuoteOf(b, 32)
		if i == 0 {
			v.Before = q.Prefix
		}
		v.After = q.Suffix
		fmt.Fprintf(h, "%d:%s", len(q.Exact), q.Exact)
	}
	v.Content = fmt.Sprintf("%x", h.Sum(nil))
	return v
}

// ReviewTarget represents the correspondence between two sides of a
// difference. Key is the caller's exact change digest (including geometry).
// Group scopes suggestions to candidates of the same change kind. Values
// carry semantic content independent of page numbers and positions.
type ReviewTarget struct {
	Key, Group string
	Values     [2]string
	Context    [2]ReviewContext
}
type ReviewMatch struct {
	Index            int
	Ambiguous, Exact bool
}

// MatchReviewTargets uses caller-supplied candidates only, so the caller
// can enforce page scopes. Exact identity requires both the same versions
// and unique keys. A new version can produce a suggestion, never approval.
// Ambiguous or many-to-one matches are never broken by result order.
func MatchReviewTargets(ctx context.Context, previous, current []ReviewTarget, same bool) ([]ReviewMatch, error) {
	if len(previous) > 8192 || len(current) > 4096 {
		return nil, errors.New("cera: review target limit")
	}
	keys := make(map[string]int)
	type hint struct {
		group  string
		side   int
		digest [32]byte
	}
	bins := map[hint][]int{}
	hints := func(a ReviewTarget, add func(hint)) {
		for i, v := range a.Context {
			for j, s := range []string{a.Values[i], v.Content, v.Before, v.After} {
				if strings.TrimSpace(s) != "" {
					add(hint{a.Group, i*4 + j, sha256.Sum256([]byte(s))})
				}
			}
		}
	}
	for j, n := range current {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, ok := keys[n.Key]; ok {
			keys[n.Key] = -1
		} else {
			keys[n.Key] = j
		}
		hints(n, func(k hint) { bins[k] = append(bins[k], j) })
	}
	out := make([]ReviewMatch, len(previous))
	used := make([]int, len(current))
	seen := make([]int, len(current))
	budget := 2 << 20
	for i, p := range previous {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		m := ReviewMatch{Index: -1}
		if j, ok := keys[p.Key]; same && ok && p.Key != "" {
			m.Index, m.Exact, m.Ambiguous = j, j >= 0, j < 0
		} else if !same {
			best := 0
			hints(p, func(k hint) {
				for _, j := range bins[k] {
					if seen[j] == i+1 {
						continue
					}
					seen[j] = i + 1
					budget--
					if budget < 0 {
						return
					}
					n := current[j]
					score := 0
					for side, q := range p.Context {
						v := n.Context[side]
						if p.Values[side] != "" && p.Values[side] == n.Values[side] {
							score += 32
						}
						if q.Content != "" && q.Content == v.Content {
							score += 32
						}
						score += min(16, commonSuffix(q.Before, v.Before)) + min(16, commonPrefix(q.After, v.After))
					}
					if score < 12 {
						continue
					}
					if score > best {
						best = score
						m = ReviewMatch{Index: j}
					} else if score == best {
						m = ReviewMatch{Index: -1, Ambiguous: true}
					}
				}
			})
			if budget < 0 {
				return nil, errors.New("cera: too many review candidates")
			}
		}
		out[i] = m
		if m.Index >= 0 {
			used[m.Index]++
		}
	}
	for i, m := range out {
		if m.Index >= 0 && used[m.Index] != 1 {
			out[i] = ReviewMatch{Index: -1, Ambiguous: true}
		}
	}
	return out, ctx.Err()
}
