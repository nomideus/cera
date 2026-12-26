package cera

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// WriteSVG writes only clipped path coordinates, paint and dash values. No
// PDF strings, images, font programs, actions or foreign objects are copied.
func (v *VectorDrawing) WriteSVG(ctx context.Context, w io.Writer, area Rect) error {
	if !(area.X0 >= 0 && area.Y0 >= 0 && area.X1 <= v.Width+1e-6 && area.Y1 <= v.Height+1e-6 && area.Dx() > 0 && area.Dy() > 0) {
		return errors.New("cera: invalid SVG selection")
	}
	out := bufio.NewWriter(w)
	fmt.Fprintf(out, "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 %.6f %.6f\" width=\"%.6fpt\" height=\"%.6fpt\">\n", area.Dx(), area.Dy(), area.Dx(), area.Dy())
	count := 0
	for _, obj := range v.Objects {
		if err := ctx.Err(); err != nil {
			return err
		}
		var path strings.Builder
		for _, src := range obj.Paths {
			for _, part := range clipDrawingPath(src, area, obj.Fill) {
				for i, p := range part {
					if i == 0 {
						path.WriteByte('M')
					} else if i == len(part)-1 && p == part[0] {
						path.WriteByte('Z')
						break
					} else {
						path.WriteByte('L')
					}
					fmt.Fprintf(&path, "%.5f %.5f", p[0]-area.X0, p[1]-area.Y0)
				}
			}
		}
		if path.Len() == 0 {
			continue
		}
		count++
		c := obj.Color
		fmt.Fprintf(out, "<path d=\"%s\" opacity=\"%.5f\" ", path.String(), float64(c.A)/255)
		if obj.Fill {
			fmt.Fprintf(out, "fill=\"#%02x%02x%02x\"", c.R, c.G, c.B)
			if obj.EvenOdd {
				fmt.Fprint(out, " fill-rule=\"evenodd\"")
			}
		} else {
			fmt.Fprintf(out, "fill=\"none\" stroke=\"#%02x%02x%02x\" stroke-width=\"%.5f\"", c.R, c.G, c.B, max(.01, obj.Width))
			caps := [...]string{"butt", "round", "square"}
			joins := [...]string{"miter", "round", "bevel"}
			if int(obj.Cap) >= len(caps) || int(obj.Join) >= len(joins) {
				return errors.New("cera: invalid stroke style")
			}
			fmt.Fprintf(out, " stroke-linecap=%q stroke-linejoin=%q stroke-miterlimit=\"%.5f\"", caps[obj.Cap], joins[obj.Join], max(1, obj.MiterLimit))
			if len(obj.Dash) > 0 {
				fmt.Fprintf(out, " stroke-dashoffset=\"%.5f\" stroke-dasharray=\"", obj.DashPhase)
				for i, d := range obj.Dash {
					if i > 0 {
						out.WriteByte(' ')
					}
					fmt.Fprintf(out, "%.5f", d)
				}
				out.WriteByte('"')
			}
		}
		if _, err := out.WriteString("/>\n"); err != nil {
			return err
		}
	}
	if count == 0 {
		return errors.New("cera: no vector paths in selection")
	}
	if _, err := out.WriteString("</svg>\n"); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return out.Flush()
}

// VectorChange uses zero-based indexes. A negative index denotes an
// addition or removal. Kind is added, removed, style, moved or resized.
// A resized object can also have a different origin.
type VectorChange struct {
	Before, After int
	Kind          string
}

// Quantize absolute, translated or unit-box coordinates. Keep the subpath
// boundaries, vertex order and zero-width axes: a vertical segment cannot
// match a horizontal one. A bucket is only a candidate, never a match by itself.
func (v VectorObject) geometryKey(mode string) string {
	origin := VectorPoint{}
	step := VectorPoint{20, 20}
	if mode != "" {
		origin = VectorPoint{v.Bounds.X0, v.Bounds.Y0}
		if mode == "resized" {
			for k, span := range []float64{v.Bounds.Dx(), v.Bounds.Dy()} {
				if span > 0 {
					step[k] = 10000 / span
				}
			}
		}
	}
	var b []byte
	for _, path := range v.Paths {
		b = append(b, 'M')
		for _, p := range path {
			for k, value := range p {
				b = strconv.AppendInt(b, int64(math.Round((value-origin[k])*step[k])), 10)
				b = append(b, ',')
			}
		}
	}
	return string(b)
}

func (v VectorObject) paintKey() string {
	return fmt.Sprintf("%t/%t/%v/%.4f/%.4f/%.4f/%d/%d/%.4f", v.Fill, v.EvenOdd, v.Color, v.Width, v.DashPhase, v.Dash, v.Cap, v.Join, v.MiterLimit)
}

// A candidate must be nearby and agree point for point, including on very
// large sheets where a normalized key alone would admit a loose tolerance.
func (v *VectorDrawing) compatibleChange(a, b VectorObject, mode string) bool {
	x, y := a.Bounds, b.Bounds
	if math.Abs(x.X0+x.X1-y.X0-y.X1) > v.Width*.5 || math.Abs(x.Y0+x.Y1-y.Y0-y.Y1) > v.Height*.5 {
		return false
	}
	scale := VectorPoint{1, 1}
	resized := false
	for i, span := range [2][2]float64{{x.Dx(), y.Dx()}, {x.Dy(), y.Dy()}} {
		if math.Abs(span[0]-span[1]) > .05 {
			if mode != "resized" || span[0] == 0 || span[1] < span[0]/2 || span[1] > span[0]*2 {
				return false
			}
			scale[i] = span[1] / span[0]
			resized = true
		}
	}
	if mode == "resized" && !resized {
		return false
	}
	for i, path := range a.Paths {
		for j, p := range path {
			q := b.Paths[i][j]
			if math.Abs((p[0]-x.X0)*scale[0]+y.X0-q[0]) > .05 || math.Abs((p[1]-x.Y0)*scale[1]+y.Y0-q[1]) > .05 {
				return false
			}
		}
	}
	return true
}

// CompareVectors first cancels equal operations on a 0.05 point grid and
// pairs paint changes. Among remaining objects only unique pairs with equal
// style and consistent translation or axis-aligned resize can be matched.
// Ambiguous groups remain additions and removals.
func (v *VectorDrawing) CompareVectors(ctx context.Context, next *VectorDrawing) ([]VectorChange, error) {
	if next == nil || math.Abs(v.Width-next.Width) > .05 || math.Abs(v.Height-next.Height) > .05 {
		return nil, errors.New("cera: vector comparison requires equal page bounds")
	}
	type key struct{ geometry, paint string }
	left := map[key][]int{}
	used := make([]bool, len(v.Objects))
	for i, obj := range v.Objects {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		k := key{obj.geometryKey(""), obj.paintKey()}
		left[k] = append(left[k], i)
	}
	var unmatched []int
	for i, obj := range next.Objects {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		k := key{obj.geometryKey(""), obj.paintKey()}
		if candidates := left[k]; len(candidates) > 0 {
			used[candidates[0]] = true
			left[k] = candidates[1:]
		} else {
			unmatched = append(unmatched, i)
		}
	}
	remaining := map[string][]int{}
	for i, obj := range v.Objects {
		if !used[i] {
			k := obj.geometryKey("")
			remaining[k] = append(remaining[k], i)
		}
	}
	changes := make([]VectorChange, 0, len(unmatched))
	for _, i := range unmatched {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		k := next.Objects[i].geometryKey("")
		j, kind := -1, "added"
		if candidates := remaining[k]; len(candidates) > 0 {
			j = candidates[0]
			kind = "style"
			used[j] = true
			remaining[k] = candidates[1:]
		}
		changes = append(changes, VectorChange{j, i, kind})
	}
	for _, mode := range []string{"moved", "resized"} {
		type pair struct{ left, right int }
		// Store one-based indexes with -1 as an ambiguity marker.
		unique := func(prior, i int) int {
			if prior != 0 {
				return -1
			}
			return i + 1
		}
		buckets := make(map[key]pair)
		for i, c := range changes {
			if c.Before >= 0 {
				continue
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			obj := next.Objects[c.After]
			k := key{obj.geometryKey(mode), obj.paintKey()}
			p := buckets[k]
			p.right = unique(p.right, i)
			buckets[k] = p
		}
		if len(buckets) == 0 {
			break
		}
		for i, obj := range v.Objects {
			if used[i] {
				continue
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			k := key{obj.geometryKey(mode), obj.paintKey()}
			if p, ok := buckets[k]; ok {
				p.left = unique(p.left, i)
				buckets[k] = p
			}
		}
		for _, p := range buckets {
			if p.left <= 0 || p.right <= 0 {
				continue
			}
			c := &changes[p.right-1]
			if v.compatibleChange(v.Objects[p.left-1], next.Objects[c.After], mode) {
				c.Before, c.Kind = p.left-1, mode
				used[c.Before] = true
			}
		}
	}
	for i, match := range used {
		if !match {
			changes = append(changes, VectorChange{i, -1, "removed"})
		}
	}
	return changes, ctx.Err()
}
