package cera

import (
	"math"
	"slices"
	"strings"
)

// The outer edges are known from the ends of the perpendicular rules.
// Include both full dividers and shorter ones, such as a line stopping
// at the bottom of a group heading.
type gridAxis struct {
	pos   []float64
	rules []tableRule
}

func newGridAxis(lines []tableRule, first, last, lo, hi float64) gridAxis {
	a := gridAxis{pos: []float64{first}}
	for _, l := range lines {
		if l.at <= first+1 || l.at >= last-1 || l.start < lo-1 || l.end > hi+1 {
			continue
		}
		if l.at > a.pos[len(a.pos)-1]+1 {
			a.pos = append(a.pos, l.at)
		}
		a.rules = append(a.rules, l)
	}
	a.pos = append(a.pos, last)
	return a
}

func (a gridAxis) point(x float64) int {
	i, _ := slices.BinarySearch(a.pos, x-1)
	if i == len(a.pos) || math.Abs(a.pos[i]-x) > 1 {
		return -1
	}
	return i
}

// dividers returns the presence of every slot edge perpendicular to
// this axis. Do not interpret short underlines or stray decorations as
// merges if their endpoints miss the grid.
func (a gridAxis) dividers(cross gridAxis) []bool {
	n := len(a.pos)
	on := make([]bool, n*(len(cross.pos)-1))
	for j := range len(cross.pos) - 1 {
		on[j*n], on[j*n+n-1] = true, true
	}
	for _, l := range a.rules {
		start, end, i := cross.point(l.start), cross.point(l.end), a.point(l.at)
		if start < 0 || end <= start || i <= 0 || i >= n-1 {
			return nil
		}
		for j := start; j < end; j++ {
			on[j*n+i] = true
		}
	}
	return on
}

func ruledCells(items []TableFragment, x, y gridAxis) ([][]TableFragment, []TableSpan, []TableFragment) {
	w, h := len(x.pos)-1, len(y.pos)-1
	if w < 2 || h < 2 {
		return nil, nil, items
	}
	vertical, horizontal := x.dividers(y), y.dividers(x)
	if vertical == nil || horizontal == nil {
		return nil, nil, items
	}
	rows := make([][]TableFragment, h)
	for i := range rows {
		rows[i] = make([]TableFragment, w)
	}
	owners := make([]*TableFragment, h*w)
	var spans []TableSpan
	for i := range h {
		for j := range w {
			if owners[i*w+j] != nil {
				continue
			}
			r, b := j+1, i+1
			for !vertical[i*(w+1)+r] {
				r++
			}
			for !horizontal[j*(h+1)+b] {
				b++
			}
			// Require all four outer walls and no interior wall. An L-shaped
			// hole is not a rectangular merged cell; abandon this candidate.
			c := &rows[i][j]
			for row := i; row < b; row++ {
				for col := j; col < r; col++ {
					k := row*(w+1) + col
					l := col*(h+1) + row
					if vertical[k] != (col == j) || vertical[k+1] != (col == r-1) ||
						horizontal[l] != (row == i) || horizontal[l+1] != (row == b-1) {
						return nil, nil, items
					}
					owners[row*w+col] = c
				}
			}
			c.Bounds = Rect{x.pos[j], y.pos[i], x.pos[r], y.pos[b]}
			if b-i > 1 || r-j > 1 {
				spans = append(spans, TableSpan{i, j, b - i, r - j})
			}
		}
	}
	var rest []TableFragment
	texts := map[*TableFragment]*strings.Builder{}
	for _, f := range items {
		b := f.Bounds
		col, _ := slices.BinarySearch(x.pos, (b.X0+b.X1)/2)
		row, _ := slices.BinarySearch(y.pos, (b.Y0+b.Y1)/2)
		if col == 0 || col > w || row == 0 || row > h {
			rest = append(rest, f)
			continue
		}
		c := owners[(row-1)*w+col-1]
		if b.X0 < c.Bounds.X0-1 || b.X1 > c.Bounds.X1+1 {
			return nil, nil, items
		}
		if texts[c] == nil {
			texts[c] = &strings.Builder{}
		} else {
			texts[c].WriteByte(' ')
		}
		texts[c].WriteString(f.Text)
	}
	if len(texts) < 3 {
		return nil, nil, items
	}
	for c, s := range texts {
		c.Text = s.String()
	}
	return rows, spans, rest
}
