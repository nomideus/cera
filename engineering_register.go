package cera

import (
	"context"
	"errors"
	"math"
	"slices"
)

// DrawingRegistration maps points on the old sheet to the new sheet in
// displayed points. A,B encode uniform scale and rotation (no reflection).
// RMS and MaxError are residuals in points on the new sheet.
type DrawingRegistration struct {
	A, B, DX, DY, RMS, MaxError float64
}

func (r DrawingRegistration) Map(p VectorPoint) VectorPoint {
	return VectorPoint{r.A*p[0] - r.B*p[1] + r.DX, r.B*p[0] + r.A*p[1] + r.DY}
}
func (r DrawingRegistration) unmap(p VectorPoint) VectorPoint {
	x, y := p[0]-r.DX, p[1]-r.DY
	k := r.A*r.A + r.B*r.B
	return VectorPoint{(x*r.A + y*r.B) / k, (y*r.A - x*r.B) / k}
}

// Register fits the least-squares similarity of two or three matching
// landmarks. Two distinct pairs determine a transform but cannot check it.
// A third pair supplies a residual instead of forcing an exact shear.
func (v *VectorDrawing) Register(next *VectorDrawing, from, to []VectorPoint) (DrawingRegistration, error) {
	var zero DrawingRegistration
	if v == nil || next == nil || len(from) != len(to) || len(from) < 2 || len(from) > 3 {
		return zero, errors.New("cera: choose two or three pairs of landmarks")
	}
	centroid := func(d *VectorDrawing, points []VectorPoint) (VectorPoint, bool) {
		var c VectorPoint
		if !(d.Width > 0 && d.Height > 0) || math.IsInf(d.Width+d.Height, 0) {
			return c, false
		}
		for i, p := range points {
			if !(p[0] >= 0 && p[0] <= d.Width && p[1] >= 0 && p[1] <= d.Height) {
				return c, false
			}
			for _, q := range points[:i] {
				if math.Hypot(p[0]-q[0], p[1]-q[1]) < .001*math.Hypot(d.Width, d.Height) {
					return c, false
				}
			}
			c[0] += p[0] / float64(len(points))
			c[1] += p[1] / float64(len(points))
		}
		return c, true
	}
	old, ok := centroid(v, from)
	target, valid := centroid(next, to)
	if !ok || !valid {
		return zero, errors.New("cera: landmarks outside sheet or too close")
	}
	var dot, cross, norm float64
	for i, p := range from {
		x, y := p[0]-old[0], p[1]-old[1]
		u, w := to[i][0]-target[0], to[i][1]-target[1]
		dot += x*u + y*w
		cross += x*w - y*u
		norm += x*x + y*y
	}
	r := DrawingRegistration{A: dot / norm, B: cross / norm}
	if s := math.Hypot(r.A, r.B); !(s >= .001 && s <= 1000) {
		return zero, errors.New("cera: unstable drawing scale")
	}
	origin := r.Map(old)
	r.DX, r.DY = target[0]-origin[0], target[1]-origin[1]
	for i, p := range from {
		q := r.Map(p)
		e := math.Hypot(q[0]-to[i][0], q[1]-to[i][1])
		r.RMS += e * e
		r.MaxError = max(r.MaxError, e)
	}
	r.RMS = math.Sqrt(r.RMS / float64(len(from)))
	if !(r.MaxError <= .05*math.Hypot(next.Width, next.Height)) {
		return zero, errors.New("cera: inconsistent landmark pairs")
	}
	return r, nil
}

// CompareRegistered transforms a detached copy of the new paths into the
// original coordinate system. Object indices still refer to the original
// inventories. Cropped-out geometry cannot be reconstructed.
func (v *VectorDrawing) CompareRegistered(ctx context.Context, next *VectorDrawing, from, to []VectorPoint) (DrawingRegistration, []VectorChange, error) {
	if err := ctx.Err(); err != nil {
		return DrawingRegistration{}, nil, err
	}
	r, err := v.Register(next, from, to)
	if err != nil {
		return r, nil, err
	}
	aligned := &VectorDrawing{Width: v.Width, Height: v.Height, Objects: make([]VectorObject, len(next.Objects))}
	k := math.Hypot(r.A, r.B)
	for i, obj := range next.Objects {
		if err := ctx.Err(); err != nil {
			return r, nil, err
		}
		obj.Width /= k
		obj.DashPhase /= k
		obj.Dash = slices.Clone(obj.Dash)
		for j := range obj.Dash {
			obj.Dash[j] /= k
		}
		paths := make([][]VectorPoint, len(obj.Paths))
		first := true
		for j, path := range obj.Paths {
			paths[j] = make([]VectorPoint, len(path))
			for h, p := range path {
				if h%2048 == 0 && ctx.Err() != nil {
					return r, nil, ctx.Err()
				}
				q := r.unmap(p)
				paths[j][h] = q
				if first {
					obj.Bounds = Rect{X0: q[0], Y0: q[1], X1: q[0], Y1: q[1]}
					first = false
				}
				obj.Bounds.X0 = min(obj.Bounds.X0, q[0])
				obj.Bounds.Y0 = min(obj.Bounds.Y0, q[1])
				obj.Bounds.X1 = max(obj.Bounds.X1, q[0])
				obj.Bounds.Y1 = max(obj.Bounds.Y1, q[1])
			}
		}
		obj.Paths = paths
		aligned.Objects[i] = obj
	}
	changes, err := v.CompareVectors(ctx, aligned)
	return r, changes, err
}
