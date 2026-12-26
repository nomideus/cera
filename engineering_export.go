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
// addition or removal. A pair denotes the same geometry with new paint.
type VectorChange struct{ Before, After int }

func (v VectorObject) geometryKey() string {
	var b []byte
	for _, path := range v.Paths {
		b = append(b, 'M')
		for _, p := range path {
			for _, value := range p {
				b = strconv.AppendInt(b, int64(math.Round(value*20)), 10)
				b = append(b, ',')
			}
		}
	}
	return string(b)
}

func (v VectorObject) paintKey() string {
	return fmt.Sprintf("%t/%t/%v/%.4f/%.4f/%.4f/%d/%d/%.4f", v.Fill, v.EvenOdd, v.Color, v.Width, v.DashPhase, v.Dash, v.Cap, v.Join, v.MiterLimit)
}

// CompareVectors matches a multiset of paint operations on a 0.05 point
// grid. First cancel equal operations; then pair changes of paint. It does
// not infer registration, scaling or moves between different page frames.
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
		k := key{obj.geometryKey(), obj.paintKey()}
		left[k] = append(left[k], i)
	}
	var unmatched []int
	for i, obj := range next.Objects {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		k := key{obj.geometryKey(), obj.paintKey()}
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
			k := obj.geometryKey()
			remaining[k] = append(remaining[k], i)
		}
	}
	var changes []VectorChange
	for _, i := range unmatched {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		k := next.Objects[i].geometryKey()
		j := -1
		if candidates := remaining[k]; len(candidates) > 0 {
			j = candidates[0]
			used[j] = true
			remaining[k] = candidates[1:]
		}
		changes = append(changes, VectorChange{j, i})
	}
	for i, match := range used {
		if !match {
			changes = append(changes, VectorChange{i, -1})
		}
	}
	return changes, ctx.Err()
}
