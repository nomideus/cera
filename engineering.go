package cera

import (
	"context"
	"errors"
	"image/color"
	"math"
	"slices"

	"github.com/timzifer/stilus"
)

// VectorPoint is in displayed points, origin at the upper left.
type VectorPoint [2]float64

// VectorObject represents one paint operation. Paths are the clipped, sampled
// subpaths in display coordinates; closed contours repeat their first vertex.
type VectorObject struct {
	// Layer is a display label for the enclosing optional-content conditions.
	Layer                        string
	Paths                        [][]VectorPoint
	Bounds                       Rect
	Fill, EvenOdd, Curved        bool
	Width, DashPhase, MiterLimit float64
	Cap                          stilus.Cap
	Join                         stilus.Join
	Dash                         []float64
	Color                        color.NRGBA
}

// Treat Objects and its subpaths as read-only after extraction. The spatial
// index refers to these vertices by their position in the drawing.
type VectorDrawing struct {
	Width, Height float64
	Objects       []VectorObject
	Scales        []DrawingScale
	// Skipped counts unsupported paints, complex clips and invalid scales.
	// The result is an inventory of geometry, not a test of final occlusion.
	Skipped int
	spatial *drawingIndex
}

const maxVectorVertices = 500000

var ErrVectorLimit = errors.New("cera: vector drawing exceeds the geometry budget")

// VectorDrawing inventories solid-colour paths, including paths in forms. It
// excludes hidden layers, annotations, soft masks, images and filled glyphs.
// Unsupported clipping is excluded rather than exposing the unclipped paths.
func (p *Page) VectorDrawing(ctx context.Context, layers *Visibility) (*VectorDrawing, error) {
	if p.doc.Permissions()&PermCopy == 0 {
		return nil, ErrNotPermitted
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w, h := p.Size()
	if !(w > 0 && h > 0 && w+h < 1e7) {
		return nil, ErrVectorLimit
	}
	task, cancel := context.WithCancel(ctx)
	defer cancel()
	out := &VectorDrawing{Width: w, Height: h}
	d := &vectorDevice{out: out, clip: []Rect{{0, 0, w, h}}, opacity: []float64{1}, budget: maxVectorVertices, ctx: task, cancel: cancel}
	var stats Stats
	err := p.RunWith(task, d, RunOptions{Scale: 1, Annotations: AnnotsNone, Layers: layers, Stats: &stats})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if d.err != nil {
		return nil, d.err
	}
	if err != nil {
		return nil, err
	}
	out.Skipped += int(stats.Errors) + len(stats.Unsupported)
	p.drawingScales(out)
	if err := out.buildIndex(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

type vectorDevice struct {
	memberships []drawingMembership
	nullDevice
	out          *VectorDrawing
	clip         []Rect
	opacity      []float64
	mask, budget int
	ctx          context.Context
	cancel       context.CancelFunc
	err          error
}

func (d *vectorDevice) BeginMask(Rect, Matrix, *SoftMask) { d.mask++ }
func (d *vectorDevice) EndMask()                          { d.mask-- }
func (d *vectorDevice) BeginGroup(r Rect, m Matrix, g *Group) {
	a := d.opacity[len(d.opacity)-1] * float64(g.Alpha) / 255
	if g.Masked {
		a = 0
		d.out.Skipped++
	}
	d.opacity = append(d.opacity, a)
	d.ClipRect(r, m)
}
func (d *vectorDevice) EndGroup() { d.opacity = d.opacity[:len(d.opacity)-1]; d.PopClip() }
func (d *vectorDevice) ClipRect(r Rect, m Matrix) {
	if !(m[1] == 0 && m[2] == 0 || m[0] == 0 && m[3] == 0) {
		d.unsupportedClip()
		return
	}
	a := QuadOf(r).Transform(m).Bounds()
	b := d.clip[len(d.clip)-1]
	d.clip = append(d.clip, Rect{max(a.X0, b.X0), max(a.Y0, b.Y0), min(a.X1, b.X1), min(a.Y1, b.Y1)})
}
func (d *vectorDevice) unsupportedClip() { d.clip = append(d.clip, Rect{}); d.out.Skipped++ }
func (d *vectorDevice) ClipPath(p *Path, m Matrix, _ FillRule) {
	// Many producers express a rectangular form clip as m l l l h.
	if len(p.Points) == 4 && slices.Equal(p.Verbs, []stilus.Verb{stilus.MoveTo, stilus.LineTo, stilus.LineTo, stilus.LineTo, stilus.Close}) {
		a, b, c, e := p.Points[0], p.Points[1], p.Points[2], p.Points[3]
		if a.X == b.X && b.Y == c.Y && c.X == e.X && e.Y == a.Y || a.Y == b.Y && b.X == c.X && c.Y == e.Y && e.X == a.X {
			r := p.Bounds()
			d.ClipRect(Rect(r), m)
			return
		}
	}
	d.unsupportedClip()
}
func (d *vectorDevice) ClipStroke(*Path, Matrix, *StrokeStyle) { d.unsupportedClip() }
func (d *vectorDevice) PopClip() {
	if len(d.clip) > 1 {
		d.clip = d.clip[:len(d.clip)-1]
	}
}
func (d *vectorDevice) FillPath(p *Path, m Matrix, rule FillRule, paint *Paint) {
	d.path(p, m, nil, rule, paint)
}
func (d *vectorDevice) StrokePath(p *Path, m Matrix, s *StrokeStyle, paint *Paint) {
	d.path(p, m, s, NonZero, paint)
}
func (d *vectorDevice) FillShading(*Shading, Matrix, *Paint) { d.out.Skipped++ }
func (d *vectorDevice) FillTile(*Tile, Matrix, *Paint)       { d.out.Skipped++ }

func (d *vectorDevice) path(p *Path, m Matrix, s *StrokeStyle, rule FillRule, paint *Paint) {
	clip := d.clip[len(d.clip)-1]
	alpha := d.opacity[len(d.opacity)-1]
	if d.mask != 0 || alpha == 0 || d.err != nil || clip.Dx() <= 0 || clip.Dy() <= 0 {
		return
	}
	if paint == nil || paint.Shader != nil {
		d.out.Skipped++
		return
	}
	v := VectorObject{Fill: s == nil, EvenOdd: rule == EvenOdd, Color: color.NRGBAModel.Convert(paint.Color).(color.NRGBA)}
	if n := len(d.memberships); n > 0 {
		v.Layer = d.memberships[n-1].name
	}
	v.Color.A = uint8(math.Round(float64(v.Color.A) * alpha))
	if v.Color.A == 0 {
		return
	}
	if s != nil {
		scale := math.Sqrt(math.Abs(m[0]*m[3] - m[1]*m[2]))
		v.Width = s.Width * scale
		v.Cap, v.Join, v.MiterLimit = s.Cap, s.Join, max(1, s.MiterLimit)
		v.DashPhase = s.DashPhase * scale
		if len(s.Dash) > 1024 || !(v.Width >= 0 && v.Width < 1e7 && v.MiterLimit < 1e7 && math.Abs(v.DashPhase) < 1e10) || v.Cap > stilus.SquareCap || v.Join > stilus.BevelJoin {
			d.out.Skipped++
			return
		}
		v.Dash = slices.Clone(s.Dash)
		for i := range v.Dash {
			v.Dash[i] *= scale
			if !(v.Dash[i] >= 0 && v.Dash[i] < 1e10) {
				d.out.Skipped++
				return
			}
		}
		d.budget -= len(v.Dash)
	}
	var pts []VectorPoint
	push := func(pt VectorPoint) {
		d.budget--
		if d.budget < 0 || len(d.out.Objects) >= 100000 || !(math.Abs(pt[0])+math.Abs(pt[1]) < 1e10) {
			d.err = ErrVectorLimit
			d.cancel()
			return
		}
		if len(pts) == 0 || pts[len(pts)-1] != pt {
			pts = append(pts, pt)
		}
	}
	end := func() {
		if len(pts) > 1 {
			v.Paths = append(v.Paths, clipDrawingPath(pts, clip, v.Fill)...)
		}
		pts = nil
	}
	i := 0
	point := func() VectorPoint {
		q := p.Points[i]
		i++
		x, y := m.Apply(float64(q.X), float64(q.Y))
		return VectorPoint{x, y}
	}
	var cubic func(VectorPoint, VectorPoint, VectorPoint, VectorPoint, int)
	cubic = func(a, b, c, e VectorPoint, depth int) {
		if d.err != nil {
			return
		}
		if depth >= 14 || distanceToEdge(a, e, b) <= .05 && distanceToEdge(a, e, c) <= .05 {
			push(e)
			return
		}
		ab, bc, ce := midpointOf(a, b), midpointOf(b, c), midpointOf(c, e)
		l, r := midpointOf(ab, bc), midpointOf(bc, ce)
		middle := midpointOf(l, r)
		cubic(a, ab, l, middle, depth+1)
		cubic(middle, r, ce, e, depth+1)
	}
	for j, op := range p.Verbs {
		if d.err != nil || j%1024 == 0 && d.ctx.Err() != nil {
			return
		}
		switch op {
		case stilus.MoveTo:
			end()
			push(point())
		case stilus.LineTo:
			push(point())
		case stilus.Close:
			if len(pts) > 1 {
				push(pts[0])
			}
		case stilus.QuadTo, stilus.CubicTo:
			if len(pts) == 0 {
				d.out.Skipped++
				return
			}
			v.Curved = true
			a, b, c := pts[len(pts)-1], point(), point()
			if op == stilus.QuadTo {
				cubic(a, along(a, b, 2./3), along(c, b, 2./3), c, 0)
			} else {
				cubic(a, b, c, point(), 0)
			}
		}
	}
	end()
	if len(v.Paths) == 0 || d.err != nil {
		return
	}
	v.Bounds = Rect{d.out.Width, d.out.Height, 0, 0}
	for _, path := range v.Paths {
		for _, q := range path {
			v.Bounds.X0 = min(v.Bounds.X0, q[0])
			v.Bounds.Y0 = min(v.Bounds.Y0, q[1])
			v.Bounds.X1 = max(v.Bounds.X1, q[0])
			v.Bounds.Y1 = max(v.Bounds.Y1, q[1])
		}
	}
	d.out.Objects = append(d.out.Objects, v)
}

func along(a, b VectorPoint, t float64) VectorPoint {
	if t == 1 {
		return b
	}
	return VectorPoint{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t}
}
func midpointOf(a, b VectorPoint) VectorPoint { return along(a, b, .5) }
func vectorDistance(a, b VectorPoint) float64 { return math.Hypot(b[0]-a[0], b[1]-a[1]) }
func projectionOnEdge(a, b, p VectorPoint) VectorPoint {
	x, y := b[0]-a[0], b[1]-a[1]
	if x == 0 && y == 0 {
		return a
	}
	return along(a, b, max(0, min(1, ((p[0]-a[0])*x+(p[1]-a[1])*y)/(x*x+y*y))))
}
func distanceToEdge(a, b, p VectorPoint) float64 { return vectorDistance(projectionOnEdge(a, b, p), p) }

// Clip the actual geometry. An SVG viewBox or a clip path on its own
// would retain the original coordinates outside the selected rectangle.
func clipDrawingPath(path []VectorPoint, box Rect, fill bool) [][]VectorPoint {
	if fill {
		for side, limit := range []float64{box.X0, box.Y0, box.X1, box.Y1} {
			if len(path) == 0 {
				return nil
			}
			var next []VectorPoint
			k := side % 2
			inside := func(p VectorPoint) bool {
				if side < 2 {
					return p[k] >= limit
				}
				return p[k] <= limit
			}
			prev := path[len(path)-1]
			for _, pt := range path {
				if inside(pt) != inside(prev) {
					x := along(prev, pt, (limit-prev[k])/(pt[k]-prev[k]))
					x[k] = limit
					next = append(next, x)
				}
				if inside(pt) {
					next = append(next, pt)
				}
				prev = pt
			}
			path = next
		}
		if len(path) < 3 {
			return nil
		}
		if path[0] != path[len(path)-1] {
			path = append(path, path[0])
		}
		return [][]VectorPoint{path}
	}
	var result [][]VectorPoint
	for i := 1; i < len(path); i++ {
		a, b := path[i-1], path[i]
		start, end := 0., 1.
		for k, r := range [][2]float64{{box.X0, box.X1}, {box.Y0, box.Y1}} {
			delta := b[k] - a[k]
			if delta == 0 {
				if a[k] < r[0] || a[k] > r[1] {
					end = -1
					break
				}
				continue
			}
			lo, hi := (r[0]-a[k])/delta, (r[1]-a[k])/delta
			start = max(start, min(lo, hi))
			end = min(end, max(lo, hi))
		}
		if start >= end {
			continue
		}
		p, q := along(a, b, start), along(a, b, end)
		// Round-off at a clipped endpoint must never put it outside
		// the selection or reject a snap exactly on the sheet edge.
		clamp := func(p VectorPoint) VectorPoint {
			return VectorPoint{max(box.X0, min(p[0], box.X1)), max(box.Y0, min(p[1], box.Y1))}
		}
		p, q = clamp(p), clamp(q)
		if n := len(result); n > 0 && result[n-1][len(result[n-1])-1] == p {
			result[n-1] = append(result[n-1], q)
		} else {
			result = append(result, []VectorPoint{p, q})
		}
	}
	return result
}
