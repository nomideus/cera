package cera

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/timzifer/stilus"
)

// TableFragment is text and its bounding box, in points of the displayed page.
// OCR input should contain one fragment per cell or word, in reading order.
type TableFragment struct {
	Text   string
	Bounds Rect
}

// InferredTable is a candidate grid with no implicit header or merged-cell
// semantics. Rule lines give empty cells their bounds too. Inspect candidate
// tables before using them as data; use Document.Table for tagged tables.
type InferredTable struct {
	Rows           [][]TableFragment
	Ruled, UsesOCR bool
}

// InferTables detects complete rectangular grids and runs of short aligned
// cells on an upright page. text is the result of Page.Text. Pass only OCR
// fragments that supplement this text. Missing boundaries in a borderless
// table cannot reliably distinguish a missing value from a merged cell;
// inconsistent rows end the run. No OCR is performed here.
//
// A page exceeding 32,768 fragments, 4 MiB of text, 64 grids or 65,536 slots
// is rejected. More than 4,096 ruling segments disables grid detection.
func (p *Page) InferTables(ctx context.Context, text *PageText, ocr []TableFragment) ([]InferredTable, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w, h := p.Size()
	var items []TableFragment
	total := 0
	add := func(f TableFragment) error {
		b := &f.Bounds
		b.X0, b.Y0 = max(0, b.X0), max(0, b.Y0)
		b.X1, b.Y1 = min(w, b.X1), min(h, b.Y1)
		f.Text = strings.TrimSpace(f.Text)
		if f.Text == "" || !(b.Dx() > 0 && b.Dy() > 0) {
			return nil
		}
		total += len(f.Text)
		if len(items) >= 32768 || total > 4<<20 {
			return errTableBudget
		}
		items = append(items, f)
		return nil
	}
	if text != nil {
		for _, l := range text.Lines {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if l.RTL || l.Dir[0] < .98 {
				continue
			}
			for i := l.Start; i < l.End; {
				j := i + 1
				for j < l.End && text.Chars[j].Box.X0-text.Chars[j-1].Box.X1 < .85*l.Quad.Bounds().Dy() {
					j++
				}
				a, b := text.Chars[i].Box, text.Chars[j-1].Box
				if err := add(TableFragment{text.TextOf(TextRange{TextPos(i), TextPos(j)}, TextFormat{}), Rect{a.X0, min(a.Y0, b.Y0), b.X1, max(a.Y1, b.Y1)}}); err != nil {
					return nil, err
				}
				i = j
			}
		}
	}
	for _, f := range ocr {
		if err := add(f); err != nil {
			return nil, err
		}
	}
	if len(items) < 3 {
		return nil, nil
	}
	slices.SortStableFunc(items, func(a, b TableFragment) int { return cmp.Compare(a.Bounds.Y0, b.Bounds.Y0) })
	rules := &ruleDevice{Device: &textDevice{}}
	if err := p.RunWith(ctx, rules, RunOptions{Scale: 1, Annotations: AnnotsNone}); err != nil {
		return nil, err
	}
	var out []InferredTable
	slots := 65536
	appendGrid := func(rows [][]TableFragment, ruled bool) error {
		if len(out) >= 64 || len(rows)*len(rows[0]) > slots {
			return errTableBudget
		}
		slots -= len(rows) * len(rows[0])
		out = append(out, InferredTable{Rows: rows, Ruled: ruled, UsesOCR: len(ocr) > 0})
		return nil
	}
	// Look for a family of equal-width rules crossed by a matching
	// family of verticals. Reject accidental crossings without a border.
	if !rules.overflow {
		columns := ruleFamilies(rules.vertical)
		for _, ys := range ruleFamilies(rules.horizontal) {
			for _, xs := range columns {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if !xs.spans(ys) || !ys.spans(xs) {
					continue
				}
				if (len(xs.at)-1)*(len(ys.at)-1) > slots {
					return nil, errTableBudget
				}
				rows, rest := ruledCells(items, xs.at, ys.at)
				if len(rows) == 0 {
					continue
				}
				if err := appendGrid(rows, true); err != nil {
					return nil, err
				}
				items = rest
			}
		}
	}
	// Borderless tables require the same number of cells in consecutive
	// rows, with either their left or right edges aligned.
	var run [][]TableFragment
	flush := func() error {
		if len(run) < 2 {
			return nil
		}
		return appendGrid(run, false)
	}
	for len(items) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		first := items[0].Bounds
		n := 1
		for n < len(items) && items[n].Bounds.Y0-first.Y0 < first.Dy()*.45 {
			n++
		}
		row := items[:n:n]
		items = items[n:]
		slices.SortStableFunc(row, func(a, b TableFragment) int { return cmp.Compare(a.Bounds.X0, b.Bounds.X0) })
		valid := len(row) >= 2
		for j, c := range row {
			r := c.Bounds
			if r.Dx() > 16*r.Dy() || j > 0 && r.X0-row[j-1].Bounds.X1 < .55*r.Dy() {
				valid = false
				break
			}
		}
		if !valid || len(run) > 0 && !cellsAlign(run, row) {
			if err := flush(); err != nil {
				return nil, err
			}
			run = nil
		}
		if valid {
			run = append(run, row)
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	slices.SortStableFunc(out, func(a, b InferredTable) int { return cmp.Compare(a.Rows[0][0].Bounds.Y0, b.Rows[0][0].Bounds.Y0) })
	return out, ctx.Err()
}

var errTableBudget = errors.New("cera: table inference exceeds page limits")

func cellsAlign(rows [][]TableFragment, row []TableFragment) bool {
	prev := rows[len(rows)-1]
	if len(row) != len(prev) || row[0].Bounds.Y0-prev[0].Bounds.Y0 > 3*prev[0].Bounds.Dy() {
		return false
	}
	for i, c := range row {
		a, b := rows[0][i].Bounds, c.Bounds
		if min(math.Abs(a.X0-b.X0), math.Abs(a.X1-b.X1)) > .5*min(a.Dy(), b.Dy()) {
			return false
		}
	}
	return true
}

func ruledCells(items []TableFragment, xs, ys []float64) ([][]TableFragment, []TableFragment) {
	rows := make([][]TableFragment, len(ys)-1)
	for i := range rows {
		rows[i] = make([]TableFragment, len(xs)-1)
		for j := range rows[i] {
			rows[i][j].Bounds = Rect{xs[j], ys[i], xs[j+1], ys[i+1]}
		}
	}
	occupied := 0
	var rest []TableFragment
	texts := map[*TableFragment]*strings.Builder{}
	for _, f := range items {
		b := f.Bounds
		x, _ := slices.BinarySearch(xs, (b.X0+b.X1)/2)
		y, _ := slices.BinarySearch(ys, (b.Y0+b.Y1)/2)
		if x == 0 || x >= len(xs) || y == 0 || y >= len(ys) {
			rest = append(rest, f)
			continue
		}
		if b.X0 < xs[x-1]-1 || b.X1 > xs[x]+1 {
			return nil, items
		}
		c := &rows[y-1][x-1]
		if texts[c] == nil {
			texts[c] = &strings.Builder{}
			occupied++
		} else {
			texts[c].WriteByte(' ')
		}
		texts[c].WriteString(f.Text)
	}
	if occupied < 3 {
		return nil, items
	}
	for cell, s := range texts {
		cell.Text = s.String()
	}
	return rows, rest
}

type tableRule struct{ at, start, end float64 }
type ruleDevice struct {
	Device
	horizontal, vertical []tableRule
	overflow             bool
}

// A narrow filled rectangle is a common alternative to a stroked line.
func (d *ruleDevice) FillPath(p *Path, m Matrix, _ FillRule, _ *Paint) {
	if len(p.Points) != 4 {
		return
	}
	box := p.Bounds()
	r := QuadOf(Rect(box)).Transform(m).Bounds()
	if r.Dy() <= 2 {
		d.add(r.X0, (r.Y0+r.Y1)/2, r.X1, (r.Y0+r.Y1)/2)
	}
	if r.Dx() <= 2 {
		d.add((r.X0+r.X1)/2, r.Y0, (r.X0+r.X1)/2, r.Y1)
	}
}

func (d *ruleDevice) StrokePath(p *Path, m Matrix, _ *StrokeStyle, _ *Paint) {
	var x, y, startX, startY float64
	i := 0
	for _, v := range p.Verbs {
		if d.overflow {
			return
		}
		if v == stilus.Close {
			d.add(x, y, startX, startY)
			x, y = startX, startY
			continue
		}
		if v == stilus.QuadTo {
			i++
		} else if v == stilus.CubicTo {
			i += 2
		}
		point := p.Points[i]
		i++
		u, vv := m.Apply(float64(point.X), float64(point.Y))
		if v == stilus.MoveTo {
			startX, startY = u, vv
		} else if v == stilus.LineTo {
			d.add(x, y, u, vv)
		}
		x, y = u, vv
	}
}

func (d *ruleDevice) add(x, y, u, v float64) {
	if len(d.horizontal)+len(d.vertical) >= 4096 {
		d.overflow = true
		return
	}
	if math.Abs(y-v) < .5 && math.Abs(x-u) >= 4 {
		d.horizontal = append(d.horizontal, tableRule{math.Round(y), math.Round(min(x, u)), math.Round(max(x, u))})
	}
	if math.Abs(x-u) < .5 && math.Abs(y-v) >= 4 {
		d.vertical = append(d.vertical, tableRule{math.Round(x), math.Round(min(y, v)), math.Round(max(y, v))})
	}
}

type ruleFamily struct {
	start, end float64
	at         []float64
}

func (f ruleFamily) spans(other ruleFamily) bool {
	return math.Abs(f.start-other.at[0]) <= 1 && math.Abs(f.end-other.at[len(other.at)-1]) <= 1
}

func ruleFamilies(lines []tableRule) []ruleFamily {
	slices.SortFunc(lines, func(a, b tableRule) int { return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.start, b.start)) })
	var merged []tableRule
	for _, l := range lines {
		if n := len(merged); n > 0 && merged[n-1].at == l.at && l.start <= merged[n-1].end+1 {
			merged[n-1].end = max(l.end, merged[n-1].end)
		} else {
			merged = append(merged, l)
		}
	}
	groups := map[[2]float64][]float64{}
	var out []ruleFamily
	for _, l := range merged {
		k := [2]float64{l.start, l.end}
		groups[k] = append(groups[k], l.at)
	}
	for k, at := range groups {
		if len(at) >= 3 {
			out = append(out, ruleFamily{k[0], k[1], at})
		}
	}
	slices.SortFunc(out, func(a, b ruleFamily) int {
		return cmp.Or(cmp.Compare(a.at[0], b.at[0]), cmp.Compare(a.start, b.start), cmp.Compare(a.end, b.end))
	})
	return out
}
