package cera

import (
	"context"
	"errors"
	"math"

	"github.com/timzifer/cera/internal/pdf"
)

// RegionTarget makes a local FitR link to a rectangle in the displayed
// page's points. It is the inverse of Page.Destination for a FitR view.
// Rotated pages, CropBox origins and UserUnit all participate in the mapping.
func (p *Page) RegionTarget(box Rect) (*LinkTarget, error) {
	w, h := p.Size()
	if !(box.X0 >= 0 && box.Y0 >= 0 && box.X0 < box.X1 && box.Y0 < box.Y1 && box.X1 <= w+.001 && box.Y1 <= h+.001) || math.IsInf(box.X1+box.Y1, 0) {
		return nil, errors.New("cera: invalid target rectangle")
	}
	inv, ok := p.DisplayMatrix().Invert()
	if !ok {
		return nil, errors.New("cera: noninvertible page matrix")
	}
	a := QuadOf(box).Transform(inv).Bounds()
	params := []float64{a.X0, a.Y0, a.X1, a.Y1}
	if !ValidDestinationView("FitR", params...) {
		return nil, errors.New("cera: degenerate target rectangle")
	}
	return &LinkTarget{Page: p.Index(), Fit: "FitR", Params: params}, nil
}

// FormPlacement is an invocation of a Form XObject. Bounds are its transformed
// BBox intersected with enclosing clip bounds, in displayed page points.
// MCID identifies the surrounding marked content, or -1 if unmarked.
type FormPlacement struct {
	Bounds Rect
	Matrix Matrix
	MCID   int
}

// VisitFormPlacements reports outermost Form XObjects such as pages placed
// by Canvas.DrawPage. It excludes annotations, hidden content and soft masks.
// Form contents are not descended into. This checks an invocation and its
// location, without promising the form paints anything visible.
func (p *Page) VisitFormPlacements(ctx context.Context, visit func(FormPlacement) error) error {
	if visit == nil {
		return errors.New("cera: missing form visitor")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	task, cancel := context.WithCancel(ctx)
	defer cancel()
	w, h := p.Size()
	d := &placementVisitor{imageVisitor: imageVisitor{Device: &textDevice{}, cancel: cancel, clip: []Rect{{0, 0, w, h}}}, form: visit}
	err := p.RunWith(task, d, RunOptions{Scale: 1, Annotations: AnnotsNone})
	if d.err != nil {
		return d.err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

type placementVisitor struct {
	imageVisitor
	form func(FormPlacement) error
}

func (*placementVisitor) seeImage(*Document, pdf.Ref, *pdf.Stream, Matrix) {}
func (*placementVisitor) DrawImage(*Image, Matrix, *Paint)                 {}
func (v *placementVisitor) seePlacement(in *interp, s *pdf.Stream) {
	if v.err != nil || v.mask > 0 {
		return
	}
	old := in.gs
	_, ok := in.formSpace(s)
	m := in.gs.ctm
	in.gs = old
	if !ok {
		return
	}
	r := v.clip[len(v.clip)-1]
	v.PopClip()
	if r.Dx() <= 0 || r.Dy() <= 0 {
		return
	}
	if err := v.form(FormPlacement{Bounds: r, Matrix: m, MCID: v.mcid()}); err != nil {
		v.err = err
		v.cancel()
	}
}
