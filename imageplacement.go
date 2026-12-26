package cera

import (
	"context"
	"errors"
	"image"
)

// ImagePlacement identifies a drawing of an embedded raster image. Bounds are
// in displayed page points and intersect enclosing clip bounds. The image
// itself is decoded at native resolution, including samples outside a crop.
type ImagePlacement struct {
	Image  *Image
	Bounds Rect
	// Matrix maps the uncropped image unit square to displayed page points.
	Matrix Matrix
	// MCID names the surrounding marked content, or -1 if unmarked.
	MCID int
}

// VisitImages calls visit once per image placement in the page contents,
// including form XObjects. It excludes annotation appearances, hidden layers
// and the images used to construct soft masks. Repeated placements are
// distinct. This is an inventory of drawn objects, not an occlusion test.
// Returning an error stops delivery. The caller decides which images to keep.
func (p *Page) VisitImages(ctx context.Context, layers *Visibility, visit func(ImagePlacement) error) error {
	return p.VisitImagesWith(ctx, RunOptions{Layers: layers}, visit)
}

// VisitImagesWith selects the usage and layers for a placement inventory.
// It always excludes annotations and measures geometry in displayed points.
func (p *Page) VisitImagesWith(ctx context.Context, opt RunOptions, visit func(ImagePlacement) error) error {
	if visit == nil {
		return errors.New("cera: missing image visitor")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	w, h := p.Size()
	task, cancel := context.WithCancel(ctx)
	defer cancel()
	d := &imageVisitor{Device: &textDevice{}, visit: visit, cancel: cancel, clip: []Rect{{0, 0, w, h}}}
	opt.Scale, opt.Annotations = 1, AnnotsNone
	err := p.RunWith(task, d, opt)
	if d.err != nil {
		return d.err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

type imageVisitor struct {
	Device
	mask   int
	marked []int
	clip   []Rect
	visit  func(ImagePlacement) error
	err    error
	cancel context.CancelFunc
}

func (d *imageVisitor) mcid() int {
	if len(d.marked) == 0 {
		return -1
	}
	return d.marked[len(d.marked)-1]
}
func (d *imageVisitor) BeginMarkedContent(mc *MarkedContent) {
	id := mc.MCID
	if id < 0 {
		id = d.mcid()
	}
	d.marked = append(d.marked, id)
}
func (d *imageVisitor) EndMarkedContent() {
	if len(d.marked) > 0 {
		d.marked = d.marked[:len(d.marked)-1]
	}
}
func (d *imageVisitor) BeginMask(Rect, Matrix, *SoftMask) { d.mask++ }
func (d *imageVisitor) EndMask()                          { d.mask-- }
func (d *imageVisitor) clipped(r Rect) Rect {
	b := d.clip[len(d.clip)-1]
	return Rect{max(r.X0, b.X0), max(r.Y0, b.Y0), min(r.X1, b.X1), min(r.Y1, b.Y1)}
}
func (d *imageVisitor) ClipRect(r Rect, m Matrix) {
	d.clip = append(d.clip, d.clipped(QuadOf(r).Transform(m).Bounds()))
}
func (d *imageVisitor) clipPixels(r image.Rectangle) {
	d.clip = append(d.clip, d.clipped(Rect{float64(r.Min.X), float64(r.Min.Y), float64(r.Max.X), float64(r.Max.Y)}))
}
func (d *imageVisitor) ClipPath(p *Path, m Matrix, _ FillRule) { d.clipPixels(deviceBox(p, m, 0)) }
func (d *imageVisitor) ClipStroke(p *Path, m Matrix, s *StrokeStyle) {
	d.clipPixels(strokeBox(p, m, s))
}
func (d *imageVisitor) PopClip() {
	if len(d.clip) > 1 {
		d.clip = d.clip[:len(d.clip)-1]
	}
}
func (d *imageVisitor) DrawImage(im *Image, m Matrix, _ *Paint) {
	if d.mask > 0 || d.err != nil {
		return
	}
	r := d.clipped(QuadOf(Rect{0, 0, 1, 1}).Transform(m).Bounds())
	if r.Dx() > 0 && r.Dy() > 0 {
		if err := d.visit(ImagePlacement{Image: im, Bounds: r, Matrix: m, MCID: d.mcid()}); err != nil {
			d.err = err
			d.cancel()
		}
	}
}
