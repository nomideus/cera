package cera

import (
	"math"

	"github.com/timzifer/stilus"
)

// Page.record pushes the page box first, followed by content and form clips.
// Intersect their bounds as they arrive, so the common rectangular case
// needs only one intersection test per glyph.
type textClip struct {
	bounds Rect
	path   Path
	rule   FillRule
	parent int // previous non-rectangular clip, one-based
}

func (d *textDevice) pushClip(c textClip) {
	if n := len(d.clips); n > 0 {
		prev := &d.clips[n-1]
		a, b := c.bounds, prev.bounds
		c.bounds = Rect{max(a.X0, b.X0), max(a.Y0, b.Y0), min(a.X1, b.X1), min(a.Y1, b.Y1)}
		c.parent = prev.parent
		if !prev.path.Empty() {
			c.parent = n
		}
	}
	d.clips = append(d.clips, c)
}

func (d *textDevice) ClipRect(r Rect, m Matrix) {
	if !d.clipToBox {
		return
	}
	if m[1] == 0 && m[2] == 0 || m[0] == 0 && m[3] == 0 {
		d.pushClip(textClip{bounds: QuadOf(r).Transform(m).Bounds()})
		return
	}
	var p Path
	p.Rect(float32(r.X0), float32(r.Y0), float32(r.Dx()), float32(r.Dy()))
	d.ClipPath(&p, m, NonZero)
}

func (d *textDevice) ClipPath(p *Path, m Matrix, rule FillRule) {
	if !d.clipToBox {
		return
	}
	c := textClip{bounds: QuadOf(Rect(p.Bounds())).Transform(m).Bounds(), rule: rule}
	// The interpreter reuses the path after this call. Keep the transformed
	// edges only for shapes whose bounds alone can't describe the fill.
	appendTransformed(&c.path, p, m)
	if len(c.path.Points) == 4 && len(c.path.Verbs) >= 4 {
		v, pts := c.path.Verbs, c.path.Points
		a, b, e, f := pts[0], pts[1], pts[2], pts[3]
		if v[0] == stilus.MoveTo && v[1] == stilus.LineTo && v[2] == stilus.LineTo && v[3] == stilus.LineTo &&
			(a.X == b.X && b.Y == e.Y && e.X == f.X && f.Y == a.Y || a.Y == b.Y && b.X == e.X && e.Y == f.Y && f.X == a.X) {
			c.path = Path{}
		}
	}
	d.pushClip(c)
}

func (d *textDevice) ClipStroke(p *Path, m Matrix, st *StrokeStyle) {
	if d.clipToBox {
		r := strokeBox(p, m, st)
		d.pushClip(textClip{bounds: Rect{float64(r.Min.X), float64(r.Min.Y), float64(r.Max.X), float64(r.Max.Y)}})
	}
}
func (d *textDevice) PopClip() {
	if n := len(d.clips); n > 0 {
		d.clips[n-1] = textClip{}
		d.clips = d.clips[:n-1]
	}
}

func (d *textDevice) clipped(b Rect) bool {
	n := len(d.clips)
	if n == 0 {
		return false
	}
	r := d.clips[n-1].bounds
	if r.X0 >= r.X1 || r.Y0 >= r.Y1 || b.X0 >= r.X1 || b.Y0 >= r.Y1 || b.X1 <= r.X0 || b.Y1 <= r.Y0 {
		return true
	}
	for n > 0 {
		c := &d.clips[n-1]
		if !c.path.Empty() && !c.intersects(b) {
			return true
		}
		n = c.parent
	}
	return false
}

// A box disjoint from every edge has a constant winding number throughout.
// Keep a box touching an edge. For curves, conservatively use the control
// hull bounds; if disjoint the chord gives the same winding at the centre.
func (c *textClip) intersects(b Rect) bool {
	x, y := (b.X0+b.X1)/2, (b.Y0+b.Y1)/2
	winding := 0
	var first, last stilus.Point
	edge := func(to stilus.Point, controls []stilus.Point) bool {
		x0, y0, x1, y1 := float64(last.X), float64(last.Y), float64(to.X), float64(to.Y)
		last = to
		loX, loY, hiX, hiY := min(x0, x1), min(y0, y1), max(x0, x1), max(y0, y1)
		for _, p := range controls {
			loX, loY, hiX, hiY = min(loX, float64(p.X)), min(loY, float64(p.Y)), max(hiX, float64(p.X)), max(hiY, float64(p.Y))
		}
		if loX <= b.X1 && loY <= b.Y1 && hiX >= b.X0 && hiY >= b.Y0 {
			// Separating axis perpendicular to a straight edge.
			dx, dy := x1-x0, y1-y0
			if len(controls) > 0 || math.Abs(dx*(y-y0)-dy*(x-x0)) <= (math.Abs(dx)*b.Dy()+math.Abs(dy)*b.Dx())/2 {
				return true
			}
		}
		if (y0 > y) != (y1 > y) && x0+(x1-x0)*(y-y0)/(y1-y0) > x {
			if y1 > y0 {
				winding++
			} else {
				winding--
			}
		}
		return false
	}
	pts := c.path.Points
	for i, v := range c.path.Verbs {
		switch v {
		case stilus.MoveTo:
			if i > 0 && edge(first, nil) {
				return true
			}
			first, last, pts = pts[0], pts[0], pts[1:]
		case stilus.Close:
			if edge(first, nil) {
				return true
			}
		default:
			n := int(v-stilus.LineTo) + 1
			if edge(pts[n-1], pts[:n-1]) {
				return true
			}
			pts = pts[n:]
		}
	}
	return edge(first, nil) || winding != 0 && (c.rule == NonZero || winding%2 != 0)
}
