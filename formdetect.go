package cera

import (
	"cmp"
	"context"
	"errors"
	"image"
	"math"
	"slices"
	"strings"
	"unicode"
)

// FieldCandidate describes an editable suggestion, never a committed field.
// Bounds and LabelBounds are in displayed points. Source identifies the
// geometry, not the text. Labels can come from supplemental OCR.
type FieldCandidate struct {
	Bounds, LabelBounds         Rect
	Label, Kind, Format, Source string
}

type fieldOutline struct {
	Rect
	source string
	line   bool
}

// DetectFormFields looks for blank rectangles, checkbox squares and writing
// rules on a displayed page. The caller supplies its visible text layout and
// optional OCR lines. ScanBitmap also examines a bounded gray rendering,
// allowing image-only forms to supply geometry without running OCR.
func (p *Page) DetectFormFields(ctx context.Context, text *PageText, ocr []TableFragment, layers *Visibility, scanBitmap bool) ([]FieldCandidate, error) {
	if p.doc.Permissions()&PermCopy == 0 {
		return nil, ErrNotPermitted
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w, h := p.Size()
	if !(w >= 1 && h >= 1 && w+h < 1e7) {
		return nil, errors.New("cera: invalid form page dimensions")
	}
	outlines := []fieldOutline{}
	drawing, err := p.VectorDrawing(ctx, layers)
	if err != nil && (!scanBitmap || !errors.Is(err, ErrVectorLimit)) {
		return nil, err
	}
	if err == nil {
		for _, obj := range drawing.Objects {
			if obj.Curved || obj.Color.A < 32 {
				continue
			}
			for _, path := range obj.Paths {
				if len(path) == 2 && !obj.Fill {
					x, y := path[0], path[1]
					if math.Abs(x[1]-y[1]) < 1 && math.Abs(x[0]-y[0]) >= 24 {
						outlines = append(outlines, fieldOutline{Rect{min(x[0], y[0]), x[1] - 16, max(x[0], y[0]), x[1]}, "vector", true})
					}
				} else if r, ok := fieldRectangle(path); ok {
					if r.Dy() <= 2 && r.Dx() >= 24 {
						outlines = append(outlines, fieldOutline{Rect{r.X0, r.Y0 - 16, r.X1, r.Y0}, "vector", true})
					} else if !obj.Fill {
						outlines = append(outlines, fieldOutline{r, "vector", false})
					}
				}
				if len(outlines) > 4096 {
					return nil, errFormCandidates
				}
			}
		}
	}
	if scanBitmap {
		scale := min(3., 1800./max(w, h))
		dst := image.NewGray(image.Rect(0, 0, int(math.Ceil(scale*w)), int(math.Ceil(scale*h))))
		if err := p.RenderGray(ctx, dst, RenderOptions{Scale: scale, Layers: layers, Annotations: AnnotsNone, Workers: 1}); err != nil {
			return nil, err
		}
		shapes, err := detectBitmapFields(ctx, dst, scale)
		if err != nil {
			return nil, err
		}
		outlines = append(outlines, shapes...)
	}
	labels, err := fieldLabels(ctx, text, ocr)
	if err != nil {
		return nil, err
	}
	for _, w := range p.doc.Form().PageWidgets(p.index) {
		if len(labels) > 8192 {
			return nil, errFormCandidates
		}
		labels = append(labels, TableFragment{Bounds: QuadOf(w.Rect).Transform(p.DisplayMatrix()).Bounds()})
	}
	return associateFields(ctx, w, h, outlines, labels)
}

var errFormCandidates = errors.New("cera: form detection exceeds page budget")

func fieldRectangle(path []VectorPoint) (Rect, bool) {
	if len(path) != 5 || path[0] != path[4] {
		return Rect{}, false
	}
	p, q := path[0], path[2]
	r := Rect{min(p[0], q[0]), min(p[1], q[1]), max(p[0], q[0]), max(p[1], q[1])}
	for j := range path[:4] {
		x, y := path[j], path[j+1]
		if math.Abs(x[0]-y[0]) > .25 && math.Abs(x[1]-y[1]) > .25 {
			return Rect{}, false
		}
	}
	return r, r.Dx() > 0 && r.Dy() > 0
}

// Merge vertically adjacent horizontal runs first. Pair borders only if
// both side edges are also present, to distinguish two nearby underlines.
func detectBitmapFields(ctx context.Context, img *image.Gray, scale float64) ([]fieldOutline, error) {
	type run struct{ x, end, y, bottom int }
	var runs []run
	minRun := max(7, int(6*scale))
	for y := 0; y < img.Rect.Dy(); y++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row := img.Pix[y*img.Stride:][:img.Rect.Dx()]
		for x := 0; x < len(row); {
			if row[x] > 135 {
				x++
				continue
			}
			l := x
			for x < len(row) && row[x] <= 135 {
				x++
			}
			if x-l < minRun {
				continue
			}
			matched := false
			for i := len(runs) - 1; i >= 0 && runs[i].y >= y-8; i-- {
				t := &runs[i]
				if t.bottom == y-1 && absField(t.x-l) <= 2 && absField(t.end-x) <= 2 {
					t.bottom = y
					matched = true
					break
				}
			}
			if !matched {
				if len(runs) >= 4096 {
					return nil, errFormCandidates
				}
				runs = append(runs, run{l, x, y, y})
			}
		}
	}
	edge := func(x, y, end int) bool {
		count := 0
		for i := y; i <= end; i++ {
			row := img.Pix[i*img.Stride:][:img.Rect.Dx()]
			for j := max(0, x-2); j <= min(len(row)-1, x+2); j++ {
				if row[j] <= 155 {
					count++
					break
				}
			}
		}
		return count*5 >= 4*(end-y+1)
	}
	used := make([]bool, len(runs))
	var out []fieldOutline
	for i, t := range runs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if used[i] || float64(t.bottom-t.y) > 3*scale {
			continue
		}
		r := Rect{float64(t.x) / scale, float64(t.y) / scale, float64(t.end) / scale, float64(t.bottom) / scale}
		for j := i + 1; j < len(runs); j++ {
			z := runs[j]
			gap := float64(z.y-t.y) / scale
			if gap > 88 {
				break
			}
			if gap < 6 || used[j] || absField(z.x-t.x) > 3 || absField(z.end-t.end) > 3 {
				continue
			}
			if edge(t.x, t.bottom, z.y) && edge(t.end-1, t.bottom, z.y) {
				r.Y1 = float64(z.bottom+1) / scale
				out = append(out, fieldOutline{r, "bitmap", false})
				used[i], used[j] = true, true
				break
			}
		}
		if !used[i] && r.Dx() >= 24 {
			r.Y1 = r.Y0
			r.Y0 -= 16
			out = append(out, fieldOutline{r, "bitmap", true})
		}
	}
	return out, nil
}
func absField(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func fieldLabels(ctx context.Context, t *PageText, ocr []TableFragment) ([]TableFragment, error) {
	if len(ocr) > 8192 {
		return nil, errFormCandidates
	}
	var labels []TableFragment
	if t != nil {
		for _, line := range t.Lines {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			// Split widely separated words so neighboring blank controls on one
			// line do not both acquire a single long label.
			for i := line.Start; i < line.End; {
				j := i + 1
				b := t.Chars[i].Box
				for j < line.End {
					c := t.Chars[j]
					if c.Box.X0-b.X1 > max(7, b.Dy()) || strings.Contains(c.Text, "_") {
						break
					}
					b = Rect{min(b.X0, c.Box.X0), min(b.Y0, c.Box.Y0), max(b.X1, c.Box.X1), max(b.Y1, c.Box.Y1)}
					j++
				}
				txt := strings.Trim(t.TextOf(TextRange{TextPos(i), TextPos(j)}, TextFormat{}), " _\t\n")
				if txt != "" {
					labels = append(labels, TableFragment{Text: txt, Bounds: b})
				}
				if len(labels) > 8192-len(ocr) {
					return nil, errFormCandidates
				}
				i = j
			}
		}
	}
	return append(labels, ocr...), nil
}
func fieldFormat(label string) string {
	txt := strings.ToLower(label)
	for _, hint := range []struct {
		format string
		keys   []string
	}{
		{"date", []string{"日期", "年月日", "date", "birthday"}},
		{"currency", []string{"金额", "人民币", "价款", "单价", "余额", "总价", "amount", "payment", "price", "cost", "¥", "￥"}},
		{"percent", []string{"百分比", "比例", "税率", "percent", "%"}},
		{"number", []string{"数量", "件数", "重量", "长度", "面积", "qty", "quantity", "weight", "length", "count"}},
	} {
		for _, word := range hint.keys {
			if strings.Contains(txt, word) {
				return hint.format
			}
		}
	}
	return ""
}
func fieldOverlap(a, b Rect) float64 {
	return max(0., min(a.X1, b.X1)-max(a.X0, b.X0)) * max(0., min(a.Y1, b.Y1)-max(a.Y0, b.Y0))
}
func associateFields(ctx context.Context, w, h float64, shapes []fieldOutline, labels []TableFragment) ([]FieldCandidate, error) {
	var out []FieldCandidate
	for i, s := range shapes {
		if i%32 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		r := s.Rect
		if !(r.Dx() >= 6 && r.Dy() >= 6 && r.Dy() <= 88 && r.X0 >= -.5 && r.Y0 >= -.5 && r.X1 <= w+.5 && r.Y1 <= h+.5) {
			continue
		}
		r = Rect{max(0., r.X0), max(0., r.Y0), min(w, r.X1), min(h, r.Y1)}
		kind := "text"
		if !s.line && r.Dx() <= 26 && r.Dx()/r.Dy() >= .77 && r.Dx()/r.Dy() <= 1.3 {
			kind = "checkbox"
		} else if r.Dx() < max(23, r.Dy()*1.3) {
			continue
		} else if r.Dy() >= 36 {
			kind = "multiline"
		}
		if slices.ContainsFunc(out, func(c FieldCandidate) bool {
			return fieldOverlap(r, c.Bounds) > .55*min(r.Dx()*r.Dy(), c.Bounds.Dx()*c.Bounds.Dy())
		}) {
			continue
		}
		best := math.Inf(1)
		var label TableFragment
		occupied := false
		for _, f := range labels {
			b := f.Bounds
			if !(b.Dx() > 0 && b.Dy() > 0) {
				continue
			}
			if fieldOverlap(r, b) > .35*min(r.Dx()*r.Dy(), b.Dx()*b.Dy()) {
				occupied = true
				break
			}
			if f.Text == "" {
				continue
			}
			score := math.Inf(1)
			centerY := math.Abs((b.Y0 + b.Y1 - r.Y0 - r.Y1) * .5)
			if centerY <= max(8, r.Dy()*.7) {
				if kind == "checkbox" && b.X0 >= r.X1-3 && b.X0 <= r.X1+40 {
					score = b.X0 - r.X1 + centerY
				}
				if gap := r.X0 - b.X1; gap >= -3 && gap <= 100 {
					score = min(score, gap+centerY+5)
				}
			}
			if gap := r.Y0 - b.Y1; gap >= -3 && gap <= 18 && b.X0 >= r.X0-18 && b.X0 <= r.X1 {
				score = min(score, 12+gap+math.Abs(b.X0-r.X0))
			}
			if score < best {
				best = score
				label = f
			}
		}
		if occupied || s.line && label.Text == "" && r.Dx() > .7*w {
			continue
		}
		if len(label.Text) > 1024 {
			label.Text = ""
		}
		name := strings.TrimFunc(label.Text, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(":：_：·*", r) })
		field := FieldCandidate{Bounds: r, Kind: kind, Source: s.source, Label: name, LabelBounds: label.Bounds}
		if kind == "text" {
			field.Format = fieldFormat(name)
		}
		if len(out) >= 256 {
			return nil, errFormCandidates
		}
		out = append(out, field)
	}
	slices.SortStableFunc(out, func(a, b FieldCandidate) int {
		if c := cmp.Compare(a.Bounds.Y0, b.Bounds.Y0); c != 0 {
			return c
		}
		return cmp.Compare(a.Bounds.X0, b.Bounds.X0)
	})
	return out, ctx.Err()
}
