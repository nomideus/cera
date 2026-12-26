package cera

import (
	"context"
	"math"
	"slices"
	"strings"
	"unicode"
)

// JoinInferredTables returns one group per table on the requested page,
// ordered by source page within each group. It joins only adjacent edge
// tables with a unique, repeated single-row header and matching column
// geometry. That header remains only on the first page. Bounds and span
// indices remain local to each returned part.
//
// Supply InferTables results for one page and a loader for adjacent pages
// (zero-based). The loader can return no candidates for inaccessible,
// tagged or nonexistent pages. Joining is limited to 32 adjacent
// page lookups, 65,536 slots and 4 MiB of text across the returned groups.
func JoinInferredTables(ctx context.Context, grids []InferredTable, load func(context.Context, int) ([]InferredTable, error)) ([][]InferredTable, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(grids) > 64 {
		return nil, errTableBudget
	}
	slots, bytes, reads := 65536, 4<<20, 32
	reserve := func(g InferredTable) error {
		for _, row := range g.Rows {
			slots -= len(row)
			if slots < 0 {
				return errTableBudget
			}
			for _, cell := range row {
				bytes -= len(cell.Text)
				if bytes < 0 {
					return errTableBudget
				}
			}
		}
		return nil
	}
	var groups [][]InferredTable
	for _, g := range grids {
		if err := reserve(g); err != nil {
			return nil, err
		}
		parts := []InferredTable{g}
		if load != nil && hasTableHeader(g) {
			for _, dir := range []int{-1, 1} {
				curr, all := g, grids
				for curr.Page+dir >= 0 && curr.atPageEdge(dir) && uniqueHeader(curr, all, dir) != nil {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
					if reads == 0 {
						return nil, errTableBudget
					}
					reads--
					neighbors, err := load(ctx, curr.Page+dir)
					if err != nil {
						return nil, err
					}
					if len(neighbors) > 64 {
						return nil, errTableBudget
					}
					next := uniqueHeader(curr, neighbors, -dir)
					if next == nil || next.Page != curr.Page+dir || identicalRows(curr.Rows, next.Rows) {
						break
					}
					if err := reserve(*next); err != nil {
						return nil, err
					}
					parts = append(parts, *next)
					curr, all = *next, neighbors
				}
				if dir < 0 {
					slices.Reverse(parts)
				}
			}
		}
		for i := 1; i < len(parts); i++ {
			part := &parts[i]
			part.Rows = part.Rows[1:]
			part.Spans = slices.Clone(part.Spans)
			for j := range part.Spans {
				part.Spans[j].Row--
			}
		}
		groups = append(groups, parts)
	}
	return groups, ctx.Err()
}

func hasTableHeader(g InferredTable) bool {
	if len(g.Rows) < 2 || len(g.Rows[0]) < 2 || g.Width <= 0 || g.Height <= 0 {
		return false
	}
	// Do not remove the first row of a multi-level or merged heading.
	for _, span := range g.Spans {
		if span.Row == 0 {
			return false
		}
	}
	distinct := false
	for _, c := range g.Rows[0] {
		if len(c.Text) > 256 || strings.IndexFunc(c.Text, unicode.IsLetter) < 0 {
			return false
		}
		distinct = distinct || c.Text != g.Rows[0][0].Text
	}
	return distinct
}

func (g InferredTable) atPageEdge(dir int) bool {
	row := g.Rows[0]
	if dir > 0 {
		row = g.Rows[len(g.Rows)-1]
	}
	for _, c := range row {
		if c.Bounds.Dy() <= 0 {
			continue
		}
		if dir < 0 && c.Bounds.Y0 <= .2*g.Height || dir > 0 && c.Bounds.Y1 >= .8*g.Height {
			return true
		}
	}
	return false
}

func uniqueHeader(g InferredTable, grids []InferredTable, dir int) *InferredTable {
	var found *InferredTable
	for i, t := range grids {
		if g.Ruled != t.Ruled || !hasTableHeader(t) || !t.atPageEdge(dir) || len(g.Rows[0]) != len(t.Rows[0]) {
			continue
		}
		match := true
		for j, a := range g.Rows[0] {
			b := t.Rows[0][j]
			if a.Text != b.Text || math.Abs(a.Bounds.X0/g.Width-b.Bounds.X0/t.Width) > .015 || math.Abs(a.Bounds.X1/g.Width-b.Bounds.X1/t.Width) > .015 {
				match = false
				break
			}
		}
		if match {
			if found != nil {
				return nil
			}
			found = &grids[i]
		}
	}
	return found
}

func identicalRows(a, b [][]TableFragment) bool {
	return slices.EqualFunc(a, b, func(x, y []TableFragment) bool {
		return slices.EqualFunc(x, y, func(c, d TableFragment) bool { return c.Text == d.Text })
	})
}
