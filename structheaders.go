package cera

import (
	"context"
	"errors"
)

// HeaderLink is the relationship of a data cell to the origin of a header
// cell in the same grid. AlongRow means a row header to the left. Explicit
// indicates /Headers, which takes precedence over geometric inference.
type HeaderLink struct {
	Row, Column, HeaderRow, HeaderColumn int
	AlongRow, Explicit                   bool
}

// HeaderLinks walks the grid once. Row and column spans propagate the
// originating cell, with outer headers first. Explicit IDs are resolved
// only to header cells inside this table, never to external elements.
func (t *StructTable) HeaderLinks(ctx context.Context, limit int) ([]HeaderLink, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if t.Cols < 0 || t.Cols > 65536 || limit < 1 {
		return nil, errors.New("cera: invalid header limits")
	}
	type position struct{ row, col int }
	origins := map[*StructElem]position{}
	for i, r := range t.Rows {
		if len(r.Cells) != t.Cols {
			return nil, errors.New("cera: malformed grid")
		}
		for j, c := range r.Cells {
			if c.Header && c.Elem != nil && c.Text != "" && !c.Spanned(i, j) {
				origins[c.Elem] = position{i, j}
			}
		}
	}
	var out []HeaderLink
	columns := make([][]position, t.Cols)
	for i, r := range t.Rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var row []position
		for j, c := range r.Cells {
			if c.Elem == nil || c.Text == "" {
				continue
			}
			if c.Header {
				origin, ok := origins[c.Elem]
				if !ok {
					continue
				}
				if c.Row == i && c.Scope != "Row" && (c.Scope != "" || r.Header) {
					columns[j] = append(columns[j], origin)
				}
				if c.Col == j && (c.Scope == "Row" || c.Scope == "Both" || c.Scope == "" && !r.Header) {
					row = append(row, origin)
				}
				continue
			}
			if c.Spanned(i, j) {
				continue
			}
			add := func(h position, horizontal, explicit bool) {
				out = append(out, HeaderLink{Row: i, Column: j, HeaderRow: h.row, HeaderColumn: h.col, AlongRow: horizontal, Explicit: explicit})
			}
			if len(c.Headers) > 0 {
				seen := map[position]bool{}
				for _, id := range c.Headers {
					if t.tree == nil {
						break
					}
					e := t.tree.ByID(id)
					h, ok := origins[e]
					if !ok || seen[h] {
						continue
					}
					if len(out) >= limit {
						return nil, errors.New("cera: too many table headers")
					}
					seen[h] = true
					head := t.Rows[h.row].Cells[h.col]
					add(h, head.Scope == "Row" || head.Scope != "Column" && h.col < j && i >= h.row && i < h.row+head.RowSpan, true)
				}
				continue
			}
			if len(row)+len(columns[j]) > limit-len(out) {
				return nil, errors.New("cera: too many table headers")
			}
			for _, h := range columns[j] {
				add(h, false, false)
			}
			for _, h := range row {
				add(h, true, false)
			}
		}
	}
	return out, ctx.Err()
}
