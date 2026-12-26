package cera

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// SemanticNode is a node of a pruned reading tree in preorder. Parent is an
// index in the returned slice, -1 for a root. Content remains in /K order,
// including paragraphs whose marked-content runs cross page boundaries.
// Partial means descendants were omitted. No structure identifiers, titles
// or replacement text are copied out of the unfiltered source tree.
type SemanticNode struct {
	Parent                     int
	Role, Lang, Alt, Expansion string
	Partial, Inferred          bool
	Parts                      []SemanticPart
}

// SemanticPart is one visible passage. Page is zero-based. Text matches
// QuoteOf(Range).Exact, so logical rune selections map back to the glyphs.
// A raster placement has bounds and an empty Range.
type SemanticPart struct {
	Page   int
	Range  TextRange
	Bounds Rect
	Text   string
	Image  bool
}

type semanticMark struct{ page, mcid int }
type semanticPassage struct {
	part SemanticPart
	size float64
}

var errSemanticLimit = errors.New("cera: reading tree budget exceeded")

// SemanticTree lays out only the explicitly listed pages, in this index's
// layers, page box and rotation. A partial, suspect or absent tag tree is
// replaced by a layout-based hierarchy. Incomplete subtrees never provide
// alternative text. A 128-page call is bounded independently of file size.
func (x *TextIndex) SemanticTree(ctx context.Context, pages []int) ([]SemanticNode, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if x.doc.Permissions()&PermCopy == 0 {
		return nil, ErrNotPermitted
	}
	if len(pages) == 0 || len(pages) > 128 {
		return nil, errSemanticLimit
	}
	for i, p := range pages {
		if p < 0 || p >= x.doc.NumPages() || i > 0 && p <= pages[i-1] {
			return nil, errors.New("cera: expected increasing page numbers")
		}
	}
	tree := x.doc.Structure()
	tagged := tree != nil && !tree.Suspects && !tree.Truncated && !x.opt.IgnoreStructure
	selected := map[*StructElem]bool{}
	owners := map[semanticMark]*StructElem{}
	if tagged {
		for _, p := range pages {
			for _, e := range tree.OnPage(p) {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if selected[e] {
					continue
				}
				if len(selected) >= 65536 {
					return nil, errSemanticLimit
				}
				selected[e] = true
				for _, k := range e.Kids {
					if k.Elem != nil || k.MCID < 0 || !slices.Contains(pages, k.Page) {
						continue
					}
					key := semanticMark{k.Page, k.MCID}
					if _, exists := owners[key]; exists {
						owners[key] = nil
					} else {
						owners[key] = e
					}
				}
			}
		}
	}
	byMark := map[semanticMark][]SemanticPart{}
	var loose []semanticPassage
	byteBudget, partBudget := 8<<20, 32768
	add := func(mark int, part SemanticPart, size float64) error {
		byteBudget -= len(part.Text)
		partBudget--
		if partBudget < 0 || byteBudget < 0 {
			return errSemanticLimit
		}
		key := semanticMark{part.Page, mark}
		if owners[key] != nil {
			byMark[key] = append(byMark[key], part)
		} else {
			loose = append(loose, semanticPassage{part, size})
		}
		return nil
	}
	for _, n := range pages {
		item, err := x.indexed(ctx, n)
		if err != nil {
			return nil, err
		}
		t := item.text
		w, h := item.page.Size()
		for _, b := range t.Blocks {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if b.Start < 0 || b.End <= b.Start || b.End > len(t.Lines) {
				return nil, errors.New("cera: invalid semantic block")
			}
			start, end := t.Lines[b.Start].Start, t.Lines[b.End-1].End
			// Layout groups similar lines together. Preserve individual
			// list items and numbered headings in an untagged block.
			splits := map[int]bool{}
			if !tagged && b.End-b.Start > 1 {
				for _, line := range t.Lines[b.Start:b.End] {
					words := strings.TrimSpace(t.QuoteOf(TextRange{TextPos(line.Start), TextPos(line.End)}, -1).Exact)
					if semanticBullet.MatchString(words) || semanticHeading.MatchString(words) || semanticCaption.MatchString(words) {
						splits[line.Start] = true
						if !semanticBullet.MatchString(words) {
							splits[line.End] = true
						}
					}
				}
			}
			for start < end {
				first := t.Chars[start]
				box := first.Box
				stop := start + 1
				for stop < end && !splits[stop] && (!tagged || t.Chars[stop].MCID == first.MCID) {
					c := t.Chars[stop]
					box.X0, box.Y0 = min(box.X0, c.Box.X0), min(box.Y0, c.Box.Y0)
					box.X1, box.Y1 = max(box.X1, c.Box.X1), max(box.Y1, c.Box.Y1)
					stop++
				}
				span := TextRange{TextPos(start), TextPos(stop)}
				start = stop
				text := t.QuoteOf(span, -1).Exact
				if strings.TrimSpace(text) == "" {
					continue
				}
				part := SemanticPart{Page: n, Range: span, Text: text, Bounds: box}
				if err := add(first.MCID, part, first.Size); err != nil {
					return nil, err
				}
			}
		}
		err = item.page.VisitImagesWith(ctx, RunOptions{Usage: x.opt.Usage, Layers: x.opt.Layers}, func(im ImagePlacement) error {
			if im.Bounds.Dx() < w*.02 || im.Bounds.Dy() < h*.02 {
				if owners[semanticMark{n, im.MCID}] == nil {
					return nil
				}
			}
			return add(im.MCID, SemanticPart{Image: true, Page: n, Bounds: im.Bounds}, 0)
		})
		if err != nil {
			return nil, err
		}
	}
	var out []SemanticNode
	if tagged {
		var visit func(*StructElem, int) (bool, error)
		visit = func(e *StructElem, parent int) (bool, error) {
			if !selected[e] {
				return false, nil
			}
			if err := ctx.Err(); err != nil {
				return false, err
			}
			if len(out) >= 65536 {
				return false, errSemanticLimit
			}
			at := len(out)
			role, lang := e.Role, e.Lang
			if len(role) > 64 {
				role = "Span"
			}
			if len(lang) > 64 {
				lang = ""
			}
			out = append(out, SemanticNode{Parent: parent, Role: role, Lang: lang})
			leaf := !slices.ContainsFunc(e.Kids, func(k StructKid) bool { return k.Elem != nil })
			complete := true
			for _, k := range e.Kids {
				if k.Elem != nil {
					ok, err := visit(k.Elem, at)
					if err != nil {
						return false, err
					}
					complete = complete && ok
					continue
				}
				parts := byMark[semanticMark{k.Page, k.MCID}]
				if len(parts) == 0 {
					complete = false
					continue
				}
				if leaf {
					out[at].Parts = append(out[at].Parts, parts...)
				} else {
					if len(out) >= 65536 {
						return false, errSemanticLimit
					}
					out = append(out, SemanticNode{Parent: at, Role: "Span", Lang: lang, Parts: parts})
				}
			}
			if len(out) == at+1 && len(out[at].Parts) == 0 {
				out = out[:at]
				return false, nil
			}
			out[at].Partial = !complete
			// Never substitute parent-level ActualText or share alternate
			// text for a missing (hidden/cropped) mark, linked annotation
			// or cross-page object.
			if complete && leaf && e.Page >= 0 && len(e.Alt)+len(e.Expansion) <= 8192 {
				byteBudget -= len(e.Alt) + len(e.Expansion)
				if byteBudget < 0 {
					return false, errSemanticLimit
				}
				out[at].Alt, out[at].Expansion = e.Alt, e.Expansion
			}
			return complete, nil
		}
		for _, e := range tree.Elems {
			if _, err := visit(e, -1); err != nil {
				return nil, err
			}
		}
	}
	out = inferSemantic(out, loose)
	return out, ctx.Err()
}

// QuoteSubrange maps a half-open interval of Unicode code points within
// QuoteOf(outer).Exact to the original glyph range. Reject selections
// that bisect a replacement group instead of quoting adjacent text.
func (t *PageText) QuoteSubrange(outer TextRange, start, end int) (TextRange, error) {
	bad := errors.New("cera: selection does not cover complete characters")
	if start < 0 || end <= start || outer.Start < 0 || outer.Empty() || int(outer.End) > len(t.Chars) {
		return TextRange{}, bad
	}
	j := t.searchCache().joinedText(t)
	a, b := int(j.starts[outer.Start]), int(j.ends[outer.End-1])
	lo, hi, count, space := -1, b, 0, false
	for i, r := range j.s[a:b] {
		if unicode.IsSpace(r) {
			if space {
				continue
			}
			space = true
		} else {
			space = false
		}
		if count == start {
			lo = a + i
		}
		if count == end {
			hi = a + i
			break
		}
		count++
	}
	if lo < 0 || hi <= lo || count < end {
		return TextRange{}, bad
	}
	from := sort.Search(len(j.ends), func(k int) bool { return int(j.ends[k]) > lo })
	to := sort.Search(len(j.starts), func(k int) bool { return int(j.starts[k]) >= hi })
	if from >= to {
		return TextRange{}, bad
	}
	r := t.wholeGroups(TextRange{TextPos(from), TextPos(to)})
	if r.Start < outer.Start || r.End > outer.End || t.QuoteOf(r, -1).Exact != collapseSpace(j.s[lo:hi]) {
		return TextRange{}, bad
	}
	return r, nil
}
