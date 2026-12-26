package cera

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// TableRegion is an affine grid in points of the displayed page. Origin is
// its top left; Across and Down are vectors, not points. Dividers are sorted
// fractions strictly inside the edges. No dividers defines a single cell.
type TableRegion struct {
	Origin, Across, Down [2]float64
	Columns, Rows        []float64
	Merges               []TableSpan
}

// RegionFragment identifies the original PageText character or OCR fragment
// assigned to a region. OCR indices refer to the input slice. OCR geometry is
// an estimate within a line. Row and Column point to the merged cell's origin.
type RegionFragment struct {
	Row, Column, Index int
	OCR                bool
	Bounds             Rect
}

type RegionTable struct {
	Grid          InferredTable
	Columns, Rows []float64
	Fragments     []RegionFragment
}

type regionGlyph struct {
	text       string
	box        Rect
	x, y, w, h float64
	index      int
	ocr        bool
}

var errTableRegion = errors.New("cera: invalid table region, dividers or overlapping cells")

func validDividers(lines []float64, maxLines int) bool {
	if len(lines) > maxLines {
		return false
	}
	last := 0.
	for _, v := range lines {
		if !(v > last && v < 1) {
			return false
		}
		last = v
	}
	return true
}

// RebuildTable partitions page characters and supplemental OCR by their
// centers. It works even on an unruled, rotated or skewed page with no
// previously detected table. Suggest infers missing dividers from whitespace.
// Only the supplied layout and OCR are inspected, preserving caller visibility.
func (p *Page) RebuildTable(ctx context.Context, text *PageText, ocr []TableFragment, region TableRegion, suggest bool) (RegionTable, error) {
	if err := ctx.Err(); err != nil {
		return RegionTable{}, err
	}
	w, h := p.Size()
	out, err := rebuildRegion(ctx, text, ocr, region, suggest, w, h)
	if err != nil {
		return RegionTable{}, err
	}
	out.Grid.Page = p.Index()
	return out, nil
}

func rebuildRegion(ctx context.Context, t *PageText, extra []TableFragment, g TableRegion, suggest bool, width, height float64) (RegionTable, error) {
	a, b, o := g.Across, g.Down, g.Origin
	det := a[0]*b[1] - a[1]*b[0]
	if !(det > 1e-8 && det < 1e18 && width > 0 && height > 0) || len(extra) > 65536 {
		return RegionTable{}, errTableRegion
	}
	for _, pt := range [][2]float64{o, a, b} {
		if !(math.Abs(pt[0]) <= 2*max(width, height) && math.Abs(pt[1]) <= 2*max(width, height)) {
			return RegionTable{}, errTableRegion
		}
	}
	ax, ay, bx, by := b[1]/det, -b[0]/det, -a[1]/det, a[0]/det
	var chars []regionGlyph
	var size int
	add := func(i int, s string, r Rect, ocr bool) error {
		if len(s) == 0 || !(r.X1 > r.X0 && r.Y1 > r.Y0) {
			return nil
		}
		x, y := (r.X0+r.X1)/2-o[0], (r.Y0+r.Y1)/2-o[1]
		u, v := ax*x+ay*y, bx*x+by*y
		if !(u >= 0 && u < 1 && v >= 0 && v < 1) {
			return nil
		}
		size += len(s)
		if len(chars) >= 262144 || size > 4<<20 {
			return errTableBudget
		}
		chars = append(chars, regionGlyph{text: s, box: r, index: i, ocr: ocr, x: u, y: v, w: math.Abs(ax)*r.Dx() + math.Abs(ay)*r.Dy(), h: math.Abs(bx)*r.Dx() + math.Abs(by)*r.Dy()})
		return nil
	}
	if t != nil {
		for i, c := range t.Chars {
			if i%256 == 0 && ctx.Err() != nil {
				return RegionTable{}, ctx.Err()
			}
			if c.Repeated {
				continue
			}
			if err := add(i, c.Text, c.Box, false); err != nil {
				return RegionTable{}, err
			}
		}
	}
	bytesLeft := 4 << 20
	for i, f := range extra {
		if err := ctx.Err(); err != nil {
			return RegionTable{}, err
		}
		bytesLeft -= len(f.Text)
		if bytesLeft < 0 {
			return RegionTable{}, errTableBudget
		}
		// Vision supplies line bounds. Keep the originating line index for
		// each estimated sub-range rather than presenting it as a PDF glyph.
		n := utf8.RuneCountInString(f.Text)
		if n == 0 {
			continue
		}
		step := f.Bounds.Dx() / float64(n)
		r := f.Bounds
		for _, c := range f.Text {
			r.X1 = r.X0 + step
			if err := add(i, string(c), r, true); err != nil {
				return RegionTable{}, err
			}
			r.X0 = r.X1
		}
	}
	if suggest {
		if len(g.Merges) > 0 {
			return RegionTable{}, errTableRegion
		}
		if len(g.Columns) == 0 {
			g.Columns = regionCuts(chars, false, 255)
		}
		if len(g.Rows) == 0 {
			g.Rows = regionCuts(chars, true, 8191)
		}
	}
	if !validDividers(g.Columns, 255) || !validDividers(g.Rows, 8191) {
		return RegionTable{}, errTableRegion
	}
	n, m := len(g.Rows)+1, len(g.Columns)+1
	if n*m > 65536 || len(g.Merges) > n*m {
		return RegionTable{}, errTableBudget
	}
	owners := make([]int, n*m)
	for _, z := range g.Merges {
		if z.Row < 0 || z.Column < 0 || z.Rows < 1 || z.Columns < 1 || z.Rows > n-z.Row || z.Columns > m-z.Column || z.Rows*z.Columns < 2 {
			return RegionTable{}, errTableRegion
		}
		for i := z.Row; i < z.Row+z.Rows; i++ {
			for j := z.Column; j < z.Column+z.Columns; j++ {
				if owners[i*m+j] != 0 {
					return RegionTable{}, errTableRegion
				}
				owners[i*m+j] = z.Row*m + z.Column + 1
			}
		}
	}
	tab := InferredTable{Rows: make([][]TableFragment, n), Width: width, Height: height, Spans: slices.Clone(g.Merges)}
	for i := range tab.Rows {
		tab.Rows[i] = make([]TableFragment, m)
	}
	rowOf := func(lines []float64, v float64) int {
		i, found := slices.BinarySearch(lines, v)
		if found {
			return i + 1
		}
		return i
	}
	type cell struct {
		buf  strings.Builder
		last regionGlyph
	}
	acc := make([]cell, n*m)
	out := RegionTable{Columns: slices.Clone(g.Columns), Rows: slices.Clone(g.Rows)}
	for k, c := range chars {
		if k%256 == 0 && ctx.Err() != nil {
			return RegionTable{}, ctx.Err()
		}
		y, x := rowOf(g.Rows, c.y), rowOf(g.Columns, c.x)
		if j := owners[y*m+x]; j != 0 {
			y, x = (j-1)/m, (j-1)%m
		}
		t := &tab.Rows[y][x]
		s := &acc[y*m+x]
		if s.buf.Len() == 0 {
			t.Bounds = c.box
		} else {
			last := s.last
			if math.Abs(last.y-c.y) > .6*max(last.h, c.h) {
				s.buf.WriteByte('\n')
			} else if c.x-last.x-(last.w+c.w)*.5 > .35*max(c.w, last.w) && !strings.HasSuffix(last.text, " ") && !strings.HasPrefix(c.text, " ") {
				s.buf.WriteByte(' ')
			}
			t.Bounds = Rect{min(t.Bounds.X0, c.box.X0), min(t.Bounds.Y0, c.box.Y0), max(t.Bounds.X1, c.box.X1), max(t.Bounds.Y1, c.box.Y1)}
		}
		s.buf.WriteString(c.text)
		s.last = c
		tab.UsesOCR = tab.UsesOCR || c.ocr
		out.Fragments = append(out.Fragments, RegionFragment{y, x, c.index, c.ocr, c.box})
	}
	for i := range acc {
		tab.Rows[i/m][i%m].Text = strings.TrimSpace(acc[i].buf.String())
	}
	out.Grid = tab
	return out, ctx.Err()
}

// regionCuts proposes only whitespace shared by the entire projection, so
// a wide heading can intentionally suppress a cut. Manual lines take precedence.
func regionCuts(chars []regionGlyph, rows bool, limit int) []float64 {
	type span struct{ start, end float64 }
	var spans []span
	var units []float64
	for _, c := range chars {
		if strings.TrimSpace(c.text) == "" {
			continue
		}
		x, w := c.x, c.w
		if rows {
			x, w = c.y, c.h
		}
		units = append(units, w)
		spans = append(spans, span{x - w/2, x + w/2})
	}
	if len(spans) < 2 {
		return nil
	}
	slices.Sort(units)
	gap := units[len(units)/2] * 1.25
	if rows {
		gap = -units[len(units)/2] * .24
	}
	slices.SortFunc(spans, func(a, b span) int {
		if a.start < b.start {
			return -1
		}
		if a.start > b.start {
			return 1
		}
		return 0
	})
	var out []float64
	end := spans[0].end
	for _, s := range spans[1:] {
		if s.start-end > gap && len(out) < limit {
			v := (end + s.start) / 2
			if v > 0 && v < 1 && (len(out) == 0 || out[len(out)-1] < v) {
				out = append(out, v)
			}
		}
		end = max(end, s.end)
	}
	return out
}
