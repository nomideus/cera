package cera

import (
	"context"
	"errors"
	"image"
	"image/color"
	"slices"
)

// InkBand describes the physical separation planes of a strip. The first
// four are C, M, Y, K. Others are named PDF colorants, in first-use order.
// Values are premultiplied coverage over uninked paper, 0..255. TAC stores
// the sum of the samples (255 = 100%). All slices are borrowed until the
// visitor returns. Neither the document nor the caller's page is changed.
type InkBand struct {
	Bounds image.Rectangle
	Names  []string
	Planes [][]byte
	TAC    []uint16
}

// InkStats is sampled at the caller's requested resolution. Peak is the
// coverage percentage. Area is counted in output pixels, not paper points.
type InkStats struct {
	Names            []string
	Pixels, Exceeded int64
	Peak             float64
	PeakAt           image.Point
	ExcessBounds     image.Rectangle
	Max              []uint8
	Issues           []string
	Errors           int
}

// InkOptions selects the total for a threshold and heat map. The spot
// planes are always delivered whether or not they contribute to TAC.
type InkOptions struct {
	Limit        float64 // percentage points
	IncludeSpots bool
}

const maxSpots = 32

var errInvalidColorants = errors.New("cera: invalid or excessive spot colorants")

var processNames = [...]string{"Cyan", "Magenta", "Yellow", "Black"}

// Each projection has a private colour space, image and display-list
// identity. For the first strip the cyan projection also inventories tint
// spaces, including named channels on images and inside nested forms.
type inkPlate struct {
	name      string
	index     int
	inventory *inkInventory
}

type inkInventory struct {
	names []string
	err   error
}

func (inv *inkInventory) add(names []string) {
	for _, s := range names {
		if s == "None" || s == "All" || slices.Contains(inv.names, s) {
			continue
		}
		if len(inv.names) >= 4+maxSpots || len(s) == 0 || len(s) > 1024 {
			inv.err = errInvalidColorants
			return
		}
		inv.names = append(inv.names, s)
	}
}

func (pl *inkPlate) value(d *Document, cs *colorSpace, v []float64) float64 {
	switch cs.kind {
	case csIndexed:
		var base [maxComps]float64
		n := cs.indexed(v, base[:])
		return pl.value(d, cs.base, base[:n])
	case csTint:
		x := 0.
		for i, name := range cs.colorants {
			if name == pl.name || name == "All" {
				x = max(x, clamp01(v[i]))
			}
		}
		return x
	}
	if pl.index >= 4 {
		return 0
	}
	return d.inks(cs, v)[pl.index]
}

// For overprint, an unspecified channel and a specified zero tint mean
// different things. OPM 1 suppresses zero DeviceCMYK marks in solid paints,
// not zero samples inside continuous-tone images and smooth shadings.
func (pl *inkPlate) omitted(cs *colorSpace) bool {
	for cs.kind == csIndexed {
		cs = cs.base
	}
	if cs.kind == csTint {
		return !slices.Contains(cs.colorants, pl.name) && !slices.Contains(cs.colorants, "All")
	}
	return pl.index >= 4
}

func (in *interp) keepPlate(cs *colorSpace, v []float64, op bool) bool {
	pl := in.doc.plate
	if pl == nil || !op || !in.overprint {
		return true
	}
	if pl.omitted(cs) {
		return false
	}
	return cs.kind != csCMYK || !in.gs.opm1 || cs != in.doc.cmykSpace() || clamp01(v[pl.index]) != 0
}

func (p *Page) renderPlate(ctx context.Context, buf *image.RGBA, opt RenderOptions, pl *inkPlate) error {
	cs, approx := p.cmykDoc().deviceCMYK()
	d := &Document{docShared: p.doc.docShared, cmykView: cmykView{devCMYK: cs, devApprox: approx, proj: projPlate, plate: pl, id: docIDs.Add(1)}}
	q := &Page{doc: d, index: p.index, dict: p.dict, Box: p.Box, Rotate: p.Rotate, unit: p.unit, boxes: p.boxes}
	defer d.imgs.drop(d.id)
	defer q.Release()
	return q.render(ctx, buf, opt, projPlate)
}

// RenderInks delivers complete bands with separate process and spot planes.
// Unlike RenderCMYK it does not tint-transform named inks to CMYK. Setting
// opt.SimulateOverprint enables channel retention for OP/op and OPM 1.
// Non-separable group blends and luminosity masks involving spots remain
// simulations. Resource-only channels can be present with zero coverage.
// The caller is responsible for policy on copied and printed material.
func (p *Page) RenderInks(ctx context.Context, opt RenderOptions, ink InkOptions, visit func(InkBand) error) (s InkStats, err error) {
	defer recoverPanic(&err)
	if ctx == nil {
		ctx = context.Background()
	}
	if err = ctx.Err(); err != nil {
		return s, err
	}
	if !(ink.Limit >= 0 && ink.Limit <= 100*(4+maxSpots)) {
		return s, errors.New("cera: invalid ink coverage limit")
	}
	box := p.Bounds(opt.Scale)
	if !opt.Region.Empty() {
		box = box.Intersect(opt.Region)
	}
	const budget = 256 << 10
	if box.Empty() || box.Dx() > budget || box.Dy() > 1<<22 || int64(box.Dx())*int64(box.Dy()) > 1<<31 {
		return s, errors.New("cera: invalid ink region")
	}
	s.PeakAt = box.Min
	inv := inkInventory{names: slices.Clone(processNames[:])}
	rows := max(1, budget/box.Dx())
	band := opt.Band
	st := opt.Stats
	opt.Background = color.RGBA{}
	opt.Band = nil
	var tmp Stats
	opt.Stats = &tmp
	for y := box.Min.Y; y < box.Max.Y; y += rows {
		region := image.Rect(box.Min.X, y, box.Max.X, min(y+rows, box.Max.Y))
		opt.Region = region
		tile := image.NewRGBA(region)
		area := region.Dx() * region.Dy()
		b := InkBand{Bounds: region, TAC: make([]uint16, area)}
		for i := 0; i < len(inv.names); i++ {
			if err := ctx.Err(); err != nil {
				return s, err
			}
			pl := &inkPlate{name: inv.names[i], index: i}
			if i == 0 && y == box.Min.Y {
				pl.inventory = &inv
			}
			if err := p.renderPlate(ctx, tile, opt, pl); err != nil {
				return s, err
			}
			if inv.err != nil {
				return s, inv.err
			}
			if pl.inventory != nil {
				s.Names = slices.Clone(inv.names)
				s.Max = make([]uint8, len(s.Names))
				s.Errors = tmp.Errors
				s.Issues = tmp.UnsupportedKeys()
				if st != nil {
					st.set(&tmp)
				}
			}
			pixels := make([]uint8, area)
			hi := s.Max[i]
			for j := range pixels {
				value := tile.Pix[j*4]
				hi = max(hi, value)
				pixels[j] = value
				if i < 4 || ink.IncludeSpots {
					b.TAC[j] += uint16(value)
				}
			}
			s.Max[i] = hi
			b.Planes = append(b.Planes, pixels)
		}
		s.Pixels += int64(area)
		for j, v := range b.TAC {
			coverage := float64(v) * 100 / 255
			if coverage > s.Peak || coverage > ink.Limit {
				pt := image.Pt(region.Min.X+j%region.Dx(), region.Min.Y+j/region.Dx())
				if coverage > s.Peak {
					s.Peak, s.PeakAt = coverage, pt
				}
				if coverage > ink.Limit {
					s.Exceeded++
					s.ExcessBounds = s.ExcessBounds.Union(image.Rectangle{Min: pt, Max: pt.Add(image.Pt(1, 1))})
				}
			}
		}
		if err := ctx.Err(); err != nil {
			return s, err
		}
		b.Names = slices.Clone(inv.names)
		if visit != nil {
			if err := visit(b); err != nil {
				return s, err
			}
		}
		if band != nil {
			band(region)
		}
	}
	return s, ctx.Err()
}
