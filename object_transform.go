package cera

import (
	"math"
	"strconv"
)

// ObjectTransform scales around the upper left of the displayed bounding
// box, then translates by DX and DY displayed points. Scale 1 preserves size.
type ObjectTransform struct {
	DX, DY, Scale float64
}

// move wraps a contiguous paint in the caller's local space. Text is
// special: a q/cm/Q inside BT would be illegal. Set the temporary Tm,
// replay the original show (including all kerning), then restore both the
// line and pen matrices by a Tm and a no-glyph TJ.
func (x paintObject) move(out *csw, original []byte, t ObjectTransform, w, h float64) error {
	b := x.Bounds
	left, top := b.X0+t.DX, b.Y0+t.DY
	if !(t.Scale >= .01 && t.Scale <= 100 && left >= 0 && top >= 0 && left+b.Dx()*t.Scale <= w+.001 && top+b.Dy()*t.Scale <= h+.001) {
		return ErrObjectEdit
	}
	m := Matrix{t.Scale, 0, 0, t.Scale, left - b.X0*t.Scale, top - b.Y0*t.Scale}
	inv, ok := x.ctm.Invert()
	if !ok {
		return ErrObjectEdit
	}
	local := x.ctm.Mul(m).Mul(inv)
	if !finite(local) {
		return ErrObjectEdit
	}
	if x.Kind != "text" {
		out.op("q")
		out.matrix(local)
		out.op("cm")
		*out = append(*out, original...)
		out.op("\nQ")
		return nil
	}
	line, ok := x.line.Invert()
	if !ok {
		return ErrObjectEdit
	}
	offset := x.after.Mul(line)
	adjust := -1000 * offset[4] / (x.state.size * x.state.scale)
	tm := x.before.Mul(local)
	if !finite(tm) || !finite(offset) || math.Abs(offset[5]) > 1e-6 || math.Abs(adjust) > 1e7 || math.IsNaN(adjust) {
		return ErrObjectEdit
	}
	out.matrix(tm)
	out.op("Tm")
	*out = append(*out, original...)
	*out = append(*out, '\n')
	out.matrix(x.line)
	out.op("Tm")
	out.op("[" + strconv.FormatFloat(adjust, 'f', -1, 64) + "] TJ")
	return nil
}
