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
}

// VisitImages calls visit once per image placement in the page contents,
// including form XObjects. It excludes annotation appearances, hidden layers
// and the images used to construct soft masks. Repeated placements are
// distinct. This is an inventory of drawn objects, not an occlusion test.
// Returning an error stops delivery. The caller decides which images to keep.
func (p *Page) VisitImages(ctx context.Context, layers *Visibility, visit func(ImagePlacement) error) error {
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
	err := p.RunWith(task, d, RunOptions{Scale: 1, Layers: layers, Annotations: AnnotsNone})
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
	clip   []Rect
	visit  func(ImagePlacement) error
	err    error
	cancel context.CancelFunc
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
		if err := d.visit(ImagePlacement{Image: im, Bounds: r}); err != nil {
			d.err = err
			d.cancel()
		}
	}
}
