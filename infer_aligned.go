package cera

import (
	"cmp"
	"context"
	"math"
	"slices"
)

// A full row supplies anchors, but does not prove a table. Require a
// second full row; do not extrapolate columns from prose or isolated labels.
func alignedTables(ctx context.Context, items []TableFragment, emit func([][]TableFragment) error) error {
	var lines [][]TableFragment
	for len(items) > 0 {
		first := items[0].Bounds
		n := 1
		for n < len(items) && items[n].Bounds.Y0-first.Y0 < first.Dy()*.45 {
			n++
		}
		row := items[:n:n]
		items = items[n:]
		slices.SortStableFunc(row, func(a, b TableFragment) int { return cmp.Compare(a.Bounds.X0, b.Bounds.X0) })
		for j, c := range row {
			b := c.Bounds
			if b.Dx() > 16*b.Dy() || j > 0 && b.X0-row[j-1].Bounds.X1 < .55*b.Dy() {
				row = nil // break between two runs
				break
			}
		}
		lines = append(lines, row)
	}
	for len(lines) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(lines[0]) < 2 || len(lines[0]) > 256 {
			lines = lines[1:]
			continue
		}
		rows, n, err := alignedRun(lines)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			if err := emit(rows); err != nil {
				return err
			}
		}
		lines = lines[n:]
	}
	return nil
}

func alignedRun(lines [][]TableFragment) ([][]TableFragment, int, error) {
	anchor := lines[0]
	rows := [][]TableFragment{slices.Clone(anchor)}
	full, confirmed, consumed := 1, 1, 1
	var pitch float64
	prev := anchor[0].Bounds
	for i := 1; i < len(lines); i++ {
		line := lines[i]
		if len(line) == 0 || len(line) > len(anchor) || i-consumed > 4 {
			break
		}
		b := line[0].Bounds
		delta := b.Y0 - prev.Y0
		if delta > 3*prev.Dy() {
			break
		}
		row := alignedRow(anchor, line)
		if row == nil {
			break
		}
		// Only fold short lines when they are appreciably closer than
		// normal rows. A missing cell alone is never evidence of a wrap.
		gap := pitch
		if gap == 0 && i+1 < len(lines) && len(lines[i+1]) == len(anchor) {
			gap = lines[i+1][0].Bounds.Y0 - b.Y0
		}
		if len(line) < len(anchor) && delta <= 1.25*prev.Dy() && delta < .75*gap && wrapLine(rows[len(rows)-1], row) {
			if confirmed == len(rows) {
				consumed = i + 1
			}
		} else {
			if (len(rows)+1)*len(anchor) > 65536 {
				return nil, 0, errTableBudget
			}
			rows = append(rows, row)
			if len(line) == len(anchor) {
				full++
				pitch = delta
			}
			// A lone trailing value could be a footer. Keep it only if a
			// subsequent aligned row confirms the gap.
			if len(line) >= 2 && (full >= 2 || len(line) == len(anchor)) {
				confirmed, consumed = len(rows), i+1
			}
		}
		prev = b
	}
	if full < 2 {
		return nil, 1, nil
	}
	return rows[:confirmed], consumed, nil
}

func sameColumn(a, b Rect) bool {
	return min(math.Abs(a.X0-b.X0), math.Abs(a.X1-b.X1), math.Abs(a.X0+a.X1-b.X0-b.X1)/2) <= .5*min(a.Dy(), b.Dy())
}

// Match each fragment to a unique column in order. Leave holes empty;
// do not shift subsequent values left when a middle cell is missing.
func alignedRow(anchor, line []TableFragment) []TableFragment {
	row := make([]TableFragment, len(anchor))
	j := 0
	for _, f := range line {
		for j < len(anchor) && !sameColumn(anchor[j].Bounds, f.Bounds) {
			j++
		}
		if j == len(anchor) || j+1 < len(anchor) && sameColumn(anchor[j+1].Bounds, f.Bounds) {
			return nil
		}
		row[j] = f
		j++
	}
	return row
}

func wrapLine(prev, row []TableFragment) bool {
	for j, f := range row {
		if f.Text != "" && (prev[j].Text == "" || prev[j].Bounds.Dy() > 4*f.Bounds.Dy()) {
			return false
		}
	}
	for j, f := range row {
		if f.Text == "" {
			continue
		}
		c := &prev[j]
		c.Text += " " + f.Text
		a, b := c.Bounds, f.Bounds
		c.Bounds = Rect{min(a.X0, b.X0), min(a.Y0, b.Y0), max(a.X1, b.X1), max(a.Y1, b.Y1)}
	}
	return true
}
