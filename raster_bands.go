package cera

import (
	"context"
	"errors"
	"image"
)

// RasterBands draws a page or crop on demand using a single bounded RGBA
// buffer. The page and layer selection must stay unchanged during use.
// Reads are serial. A returned image is borrowed until the next Band call.
type RasterBands struct {
	page   *Page
	opts   RenderOptions
	region image.Rectangle
	height int
	buf    *image.RGBA
}

// RasterBands uses device coordinates for opt.Region, like Render. An empty
// rectangle selects the whole displayed page. The budget covers the pixel
// buffer, not fonts, transparency groups, or decoded resources.
func (p *Page) RasterBands(opt RenderOptions, maxBytes int) (*RasterBands, error) {
	if opt.Scale == 0 {
		opt.Scale = 1
	}
	w, h := p.Size()
	if !(opt.Scale > 0 && w > 0 && h > 0 && max(w, h)*opt.Scale <= 1<<28) {
		return nil, errors.New("cera: invalid raster size")
	}
	full := p.Bounds(opt.Scale)
	r := opt.Region
	if r == (image.Rectangle{}) {
		r = full
	}
	if r.Empty() || !r.In(full) || maxBytes < 4 || r.Dx() > maxBytes/4 {
		return nil, errors.New("cera: raster region outside page or row exceeds budget")
	}
	rows := min(r.Dy(), maxBytes/4/r.Dx())
	// JPEG scans in groups of 16 rows. Avoid rereading adjacent strips.
	if rows < r.Dy() && rows >= 16 {
		rows -= rows % 16
	}
	opt.Region = r
	return &RasterBands{page: p, opts: opt, region: r, height: rows}, nil
}

// Size is the pixel size of the selected region.
func (b *RasterBands) Size() image.Point { return b.region.Size() }

// Band paints the strip containing y, relative to the top of the selected
// region. Its bounds are in output coordinates, starting at x=0. Stats
// and Band in RenderOptions describe each Render, in page coordinates.
func (b *RasterBands) Band(ctx context.Context, y int) (*image.RGBA, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if y < 0 || y >= b.region.Dy() {
		return nil, errors.New("cera: invalid band row")
	}
	if b.buf != nil && y >= b.buf.Rect.Min.Y && y < b.buf.Rect.Max.Y {
		return b.buf, nil
	}
	start := y / b.height * b.height
	pos := image.Rect(0, start, b.region.Dx(), min(b.region.Dy(), start+b.height))
	if b.buf == nil {
		b.buf = image.NewRGBA(image.Rect(0, 0, b.region.Dx(), b.height))
	}
	opt := b.opts
	opt.Region = pos.Add(b.region.Min)
	b.buf.Rect = opt.Region
	err := b.page.Render(ctx, b.buf, opt)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		b.buf.Rect = image.Rectangle{}
		return nil, err
	}
	b.buf.Rect = pos
	return b.buf, nil
}
