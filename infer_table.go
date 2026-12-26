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

// TableSpan is a rectangular union of grid slots with no interior rules.
// Row and Column are zero-based. Only the first slot contains text and bounds.
type TableSpan struct {
	Row, Column, Rows, Columns int
}

// InferredTable is a page-local candidate grid. Inspect candidates before
// using them as data. Use Document.Table for tagged tables.
type InferredTable struct {
	Rows           [][]TableFragment
	Spans          []TableSpan
	Ruled, UsesOCR bool
	Page           int     // zero-based
	Width, Height  float64 // displayed page size, in points
}

// InferTables detects ruled grids and runs of short aligned
// cells on an upright page. text is the result of Page.Text. Pass only OCR
// fragments that supplement this text. Only ruled grids supply merged-cell
// semantics. Gaps in unruled tables remain empty. No OCR is performed here.
//
// A page exceeding 32,768 fragments, 4 MiB of text, 64 grids or 65,536 slots
// is rejected. More than 4,096 ruling segments disables grid detection.
func (p *Page) InferTables(ctx context.Context, text *PageText, ocr []TableFragment) ([]InferredTable, error) {
	return p.InferTablesWithLayers(ctx, text, ocr, nil)
}

// InferTablesWithLayers examines ruling lines in the same optional content
// as the caller's text and OCR. Pass the visibility used for TextWith.
func (p *Page) InferTablesWithLayers(ctx context.Context, text *PageText, ocr []TableFragment, layers *Visibility) ([]InferredTable, error) {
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
	if err := p.RunWith(ctx, rules, RunOptions{Scale: 1, Annotations: AnnotsNone, Layers: layers}); err != nil {
		return nil, err
	}
	var out []InferredTable
	slots := 65536
	appendGrid := func(rows [][]TableFragment, spans []TableSpan, ruled bool) error {
		if len(out) >= 64 || len(rows)*len(rows[0]) > slots {
			return errTableBudget
		}
		slots -= len(rows) * len(rows[0])
		out = append(out, InferredTable{Rows: rows, Spans: spans, Ruled: ruled, UsesOCR: len(ocr) > 0, Page: p.Index(), Width: w, Height: h})
		return nil
	}
	// Two rule families establish the outer frame. Partial dividers
	// within it distinguish merged cells from empty ones.
	if !rules.overflow {
		columns, vertical := ruleFamilies(rules.vertical)
		lines, horizontal := ruleFamilies(rules.horizontal)
		// Bound total work even when many overlapping frames are rejected.
		work := 4 << 20
		for _, ys := range lines {
			for _, xs := range columns {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if !xs.spans(ys) || !ys.spans(xs) {
					continue
				}
				work -= len(items) + len(vertical) + len(horizontal)
				if work < 0 {
					return nil, errTableBudget
				}
				x := newGridAxis(vertical, ys.start, ys.end, xs.start, xs.end)
				y := newGridAxis(horizontal, xs.start, xs.end, ys.start, ys.end)
				count := (len(x.pos) - 1) * (len(y.pos) - 1)
				work -= count
				if count > slots || work < 0 {
					return nil, errTableBudget
				}
				rows, spans, rest := ruledCells(items, x, y)
				if len(rows) == 0 {
					continue
				}
				if err := appendGrid(rows, spans, true); err != nil {
					return nil, err
				}
				items = rest
			}
		}
	}
	if err := alignedTables(ctx, items, func(rows [][]TableFragment) error { return appendGrid(rows, nil, false) }); err != nil {
		return nil, err
	}
	slices.SortStableFunc(out, func(a, b InferredTable) int { return cmp.Compare(a.Rows[0][0].Bounds.Y0, b.Rows[0][0].Bounds.Y0) })
	return out, ctx.Err()
}

var errTableBudget = errors.New("cera: table inference exceeds page limits")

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
	// One edge may be open if at least two parallel rulings end there.
	lo, hi := other.at[0], other.at[len(other.at)-1]
	return f.start <= lo+1 && f.end >= hi-1 && (math.Abs(f.start-lo) <= 1 || math.Abs(f.end-hi) <= 1)
}

func ruleFamilies(lines []tableRule) ([]ruleFamily, []tableRule) {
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
		if len(at) >= 2 {
			out = append(out, ruleFamily{k[0], k[1], at})
		}
	}
	slices.SortFunc(out, func(a, b ruleFamily) int {
		return cmp.Or(cmp.Compare(a.at[0], b.at[0]), cmp.Compare(a.start, b.start), cmp.Compare(a.end, b.end))
	})
	return out, merged
}
