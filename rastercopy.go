package cera

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
)

// RasterCopy builds an independent document solely from opaque page pixels.
// Masks are zero-based page numbers and rectangles in displayed points. No
// original PDF objects, alternate views, widgets, comments or text layer are
// imported. Visible annotation and form appearances remain as pixels.
// Layers use the default view at 100%, independent of raster resolution.
// The caller must review the visible content and supply all masks.
// Intended for a reviewed, fixed-layout copy, not for automatic discovery of
// confidential material. Encrypted sources require owner access and the
// caller chooses protection for the new document.
func (d *Document) RasterCopy(ctx context.Context, masks map[int][]Rect, ppi int) (*Editor, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ppi < 72 || ppi > 300 || d.NumPages() == 0 {
		return nil, errors.New("cera: invalid raster copy resolution or page count")
	}
	if protection, ok := d.r.Protection(); ok && !protection.Owner {
		return nil, ErrNotPermitted
	}
	if len(d.Signatures()) > 0 {
		return nil, ErrSigned
	}
	for n := range masks {
		if n < 0 || n >= d.NumPages() {
			return nil, fmt.Errorf("cera: mask page %d out of range", n)
		}
	}
	out := NewEditor()
	scale := float64(ppi) / 72
	layers := d.Layers().Visibility().AtScale(1)
	// CanvasImage retains compressed samples. Cap both peak page allocation
	// and total work, including images that do not compress.
	remaining := int64(192 << 20)
	for i := range d.NumPages() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p, err := d.Page(i)
		if err != nil {
			return nil, err
		}
		hasMarks, err := p.checkRedactionCoverage(ctx, masks[i])
		if err != nil {
			return nil, err
		}
		if hasMarks {
			// This freshly created, private page has no display list yet.
			// Remove covered proposals before recording. A missing appearance
			// on any other annotation must still fail the render check.
			p.annots = slices.DeleteFunc(p.annots, func(a Annotation) bool { return a.Subtype == "Redact" })
		}
		w, h := p.Size()
		if !(w > 0 && h > 0 && w*scale <= 16384 && h*scale <= 16384) {
			return nil, fmt.Errorf("cera: raster size on page %d", i+1)
		}
		b := p.Bounds(scale)
		pixels := int64(b.Dx()) * int64(b.Dy())
		if b.Empty() || pixels > 20<<20 || pixels > remaining {
			return nil, fmt.Errorf("cera: raster copy pixel limit on page %d", i+1)
		}
		remaining -= pixels
		img := image.NewRGBA(b)
		var stats Stats
		err = p.Render(ctx, img, RenderOptions{Scale: scale, Background: color.RGBA{255, 255, 255, 255}, Annotations: AnnotsView, Layers: &layers, Stats: &stats})
		if err != nil {
			return nil, err
		}
		if stats.Errors != 0 || len(stats.Unsupported) > 0 {
			return nil, fmt.Errorf("cera: incomplete rendering on page %d (%d errors, %v)", i+1, stats.Errors, stats.UnsupportedKeys())
		}
		for _, r := range masks[i] {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if !(r.X0 >= 0 && r.Y0 >= 0 && r.X1 <= w+1e-6 && r.Y1 <= h+1e-6 && r.X1 > r.X0 && r.Y1 > r.Y0) {
				return nil, fmt.Errorf("cera: invalid mask on page %d", i+1)
			}
			// Cover antialiased edges as well. Replace actual samples before any
			// encoding. No source pixels survive underneath a path or alpha mask.
			bounds := image.Rect(int(math.Floor(r.X0*scale)), int(math.Floor(r.Y0*scale)), int(math.Ceil(r.X1*scale)), int(math.Ceil(r.Y1*scale))).Inset(-2).Intersect(b)
			if bounds.Empty() {
				return nil, errors.New("cera: empty raster mask")
			}
			draw.Draw(img, bounds, image.Black, image.Point{}, draw.Src)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := out.AddPage(i, w, h); err != nil {
			return nil, err
		}
		im := NewCanvasImage(img)
		if im == nil {
			return nil, errors.New("cera: invalid raster image")
		}
		if err := out.Draw(i, true, func(c *Canvas) { c.DrawImage(im, Rect{0, 0, w, h}) }); err != nil {
			return nil, err
		}
	}
	return out, ctx.Err()
}
