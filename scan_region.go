package cera

import (
	"context"
	"errors"
	"image"
	"math"
)

// ScanRegion points are in the displayed page's coordinates. Overlapping
// text remains in the image so that a caller can audit the embedded layer.
type ScanRegion struct {
	Bounds       Rect
	Raster, Text bool
}

// ScanRegions partitions image placements from selectable text on a mixed
// page. It groups adjoining strips without joining distant photographs.
// Sites without image XObjects (e.g. outlined text) get a page fallback.
func (p *Page) ScanRegions(ctx context.Context, t *PageText, layers *Visibility) ([]ScanRegion, error) {
	if p.doc.Permissions()&PermCopy == 0 {
		return nil, ErrNotPermitted
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w, h := p.Size()
	var regions []ScanRegion
	err := p.VisitImages(ctx, layers, func(v ImagePlacement) error {
		box := v.Bounds
		if v.Image.Stencil || box.Dx() < 6 || box.Dy() < 2 {
			return nil
		}
		for i := 0; i < len(regions); {
			q := regions[i].Bounds
			x := min(q.X1, box.X1) - max(q.X0, box.X0)
			y := min(q.Y1, box.Y1) - max(q.Y0, box.Y0)
			if x >= -1 && y >= -1 && (x >= .8*min(q.Dx(), box.Dx()) || y >= .8*min(q.Dy(), box.Dy())) {
				box = Rect{min(box.X0, q.X0), min(box.Y0, q.Y0), max(box.X1, q.X1), max(box.Y1, q.Y1)}
				regions = append(regions[:i], regions[i+1:]...)
				i = 0
			} else {
				i++
			}
		}
		if len(regions) >= 128 {
			return errors.New("cera: too many independent scan regions")
		}
		regions = append(regions, ScanRegion{Bounds: box, Raster: true})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(regions) == 0 {
		regions = []ScanRegion{{Bounds: Rect{0, 0, w, h}}}
	}
	if t != nil {
		for i := range regions {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			b := regions[i].Bounds
			for _, line := range t.Lines {
				l := line.Quad.Bounds()
				if b.X0 < l.X1 && l.X0 < b.X1 && b.Y0 < l.Y1 && l.Y0 < b.Y1 {
					regions[i].Text = true
					break
				}
			}
		}
	}
	return regions, ctx.Err()
}

// RenderScan renders a grayscale crop from page content (no annotation
// appearances). The returned image retains its absolute pixel origin for
// lossless transforms back to page points. Requests never silently downsample.
func (p *Page) RenderScan(ctx context.Context, area Rect, ppi int, layers *Visibility, stats *Stats) (*image.Gray, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.doc.Permissions()&PermCopy == 0 {
		return nil, ErrNotPermitted
	}
	w, h := p.Size()
	k := float64(ppi) / 72
	if !(ppi >= 36 && ppi <= 2400 && area.X0 >= 0 && area.Y0 >= 0 && area.X1 <= w+1e-6 && area.Y1 <= h+1e-6 && area.Dx() > 0 && area.Dy() > 0 && max(w, h)*k <= 1<<27) {
		return nil, errors.New("cera: invalid scan area or resolution")
	}
	r := image.Rect(int(area.X0*k), int(area.Y0*k), int(math.Ceil(min(w, area.X1)*k)), int(math.Ceil(min(h, area.Y1)*k))).Intersect(p.Bounds(k))
	if r.Empty() || max(r.Dx(), r.Dy()) > 8192 || r.Dx() > 16<<20/r.Dy() {
		return nil, errors.New("cera: scan exceeds raster budget")
	}
	dst := image.NewGray(r)
	if err := p.RenderGray(ctx, dst, RenderOptions{Scale: k, Region: r, Layers: layers, Annotations: AnnotsNone, Stats: stats, Workers: 1}); err != nil {
		return nil, err
	}
	return dst, ctx.Err()
}
