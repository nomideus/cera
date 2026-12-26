package cera

import (
	"context"
	"errors"
)

// ReadingTag is a page-local association. Group IDs are positive within
// one page only, never object numbers or names from the source file.
type ReadingTag struct {
	Figure, Table, ListDepth int
	Ordered, Caption         bool
}

// ReadingTags associates MCIDs of visible passages and image placements
// with an enclosing figure, table or list. Join only to MCIDs actually
// observed by the caller in this view. Never expose Alt or ActualText of
// an ancestor: those can describe other pages or hidden descendants.
func (p *Page) ReadingTags(ctx context.Context) (map[int]ReadingTag, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.doc.Permissions()&PermCopy == 0 {
		return nil, ErrNotPermitted
	}
	tree := p.doc.Structure()
	if tree == nil || tree.Suspects || tree.Truncated {
		return nil, nil
	}
	groups := map[*StructElem]ReadingTag{}
	tags := map[int]ReadingTag{}
	budget := 1 << 20
	for i, e := range tree.OnPage(p.Index()) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		t := groups[e]
		switch e.Role {
		case "Figure", "Formula":
			t.Figure = i + 1
		case "Table":
			t.Table = i + 1
		case "Caption":
			t.Caption = true
		case "L":
			t.ListDepth++
			switch e.Attr().ListNumbering {
			case "Decimal", "UpperRoman", "LowerRoman", "UpperAlpha", "LowerAlpha":
				t.Ordered = true
			default:
				t.Ordered = false
			}
		}
		for _, k := range e.Kids {
			budget--
			if budget < 0 {
				return nil, errors.New("cera: page association limit exceeded")
			}
			if k.Elem != nil {
				groups[k.Elem] = t
				continue
			}
			if k.Page == p.Index() && k.MCID >= 0 {
				if _, dup := tags[k.MCID]; dup {
					tags[k.MCID] = ReadingTag{}
					continue
				}
				tags[k.MCID] = t
			}
		}
	}
	return tags, nil
}
