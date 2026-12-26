package cera

import (
	"context"
	"errors"
	"strings"
)

// ReadingBlock describes a contiguous passage of a single displayed page.
// Role is a structure role such as H1, P, LI or Caption, or empty when
// layout alone supplies the block. Range indexes the supplied PageText.
type ReadingBlock struct {
	Role, Text string
	Range      TextRange
	Bounds     Rect
}

// ReadingBlocks uses only this page's visible text layout, including an OCR
// text layer when present. It never resolves other pages of a structure
// element or substitutes a multi-page element's ActualText or Alt.
func (p *Page) ReadingBlocks(ctx context.Context, layout *PageText) ([]ReadingBlock, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if layout == nil {
		return nil, errors.New("cera: missing reading layout")
	}
	if p.doc.Permissions()&PermCopy == 0 {
		return nil, ErrNotPermitted
	}
	roles := map[int]*StructElem{}
	if tree := p.doc.Structure(); tree != nil && !tree.Suspects && !tree.Truncated {
		parents := map[*StructElem]*StructElem{}
		for _, e := range tree.OnPage(p.Index()) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			for _, k := range e.Kids {
				if k.Elem != nil {
					parents[k.Elem] = e
				}
			}
		}
		for _, e := range tree.OnPage(p.Index()) {
			role := e
			for depth := 0; depth < 64 && role != nil; depth++ {
				switch role.Role {
				case "Span", "Link", "Strong", "Em", "Code", "Quote", "Lbl", "LBody":
					role = parents[role]
					continue
				}
				break
			}
			for _, k := range e.Kids {
				if k.Elem == nil && k.Page == p.Index() && k.MCID >= 0 {
					roles[k.MCID] = role
				}
			}
		}
	}
	var result []ReadingBlock
	budget := 4 << 20
	for _, b := range layout.Blocks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if b.Start < 0 || b.End <= b.Start || b.End > len(layout.Lines) {
			return nil, errors.New("cera: invalid block range")
		}
		start, end := layout.Lines[b.Start].Start, layout.Lines[b.End-1].End
		if start < 0 || end > len(layout.Chars) {
			return nil, errors.New("cera: invalid character range")
		}
		for start < end {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			role := roles[layout.Chars[start].MCID]
			stop := start + 1
			box := layout.Chars[start].Box
			for stop < end {
				ch := layout.Chars[stop]
				if roles[ch.MCID] != role {
					break
				}
				box.X0, box.Y0 = min(box.X0, ch.Box.X0), min(box.Y0, ch.Box.Y0)
				box.X1, box.Y1 = max(box.X1, ch.Box.X1), max(box.Y1, ch.Box.Y1)
				stop++
			}
			span := TextRange{TextPos(start), TextPos(stop)}
			start = stop
			text := strings.TrimSpace(layout.TextOf(span, TextFormat{}))
			if text == "" {
				continue
			}
			budget -= len(text)
			if budget < 0 || len(result) >= 8192 {
				return nil, errors.New("cera: reading block limit exceeded")
			}
			block := ReadingBlock{Range: span, Bounds: box, Text: text}
			if role != nil {
				block.Role = role.Role
			}
			result = append(result, block)
		}
	}
	return result, nil
}
