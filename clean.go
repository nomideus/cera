package cera

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"io"
	"math"

	"github.com/timzifer/cera/internal/content"
	"github.com/timzifer/cera/internal/pdf"
)

// ErrComplexContent indicates that a page should be reviewed as a raster
// copy instead. In particular, clipping a pattern cannot erase its samples.
var ErrComplexContent = errors.New("cera: cannot safely rewrite this content; use a reviewed image copy")

// RedactionMarks returns displayed point rectangles for the page's Redact
// annotations. Include the full bounding rectangle even for malformed or
// inconsistent quad lists. Do not carry overlay text or actions forward.
func (p *Page) RedactionMarks() ([]Rect, error) {
	// readAnnots intentionally skips empty rectangles such as invisible
	// signature widgets. A skipped Redact with valid QuadPoints must never
	// disappear silently from a redaction workflow.
	rawAnnots := p.dict.Get("Annots")
	all := p.Annotations()
	if !rawAnnots.IsNull() {
		arr, ok := p.doc.resolve(rawAnnots).Array()
		if !ok {
			return nil, ErrComplexContent
		}
		j := 0
		for i, o := range arr {
			if j < len(all) && all[j].Index == i {
				j++
				continue
			}
			ad := p.doc.dict(o)
			if kind, ok := p.doc.name(ad.Get("Subtype")); !ok || kind == "Redact" {
				return nil, ErrComplexContent
			}
		}
	}
	var out []Rect
	w, h := p.Size()
	add := func(b Rect) error {
		b = QuadOf(b).Transform(p.DisplayMatrix()).Bounds()
		b = Rect{max(0, b.X0), max(0, b.Y0), min(w, b.X1), min(h, b.Y1)}
		if !(b.Dx() > 0 && b.Dy() > 0) || len(out) >= 16384 {
			return ErrComplexContent
		}
		out = append(out, b)
		return nil
	}
	for _, a := range all {
		if a.Subtype != "Redact" {
			continue
		}
		if err := add(a.Rect); err != nil {
			return nil, err
		}
		raw := a.dict.Get("QuadPoints")
		if raw.IsNull() {
			continue
		}
		qs, ok := p.doc.resolve(raw).Array()
		if !ok || len(qs)%8 != 0 {
			return nil, ErrComplexContent
		}
		for len(qs) > 0 {
			var q Quad
			for j, v := range qs[:8] {
				f, ok := p.doc.num(v)
				if !ok {
					return nil, ErrComplexContent
				}
				q.P[j/2][j%2] = f
			}
			if err := add(q.Bounds()); err != nil {
				return nil, err
			}
			qs = qs[8:]
		}
	}
	return out, nil
}

// WriteCleanCopy rewrites supported page content to a new file, dropping
// navigation, metadata, attachments and other non-page data. Masks use the
// same coordinate convention as RasterCopy. This is not a detector of
// sensitive information. Other occurrences, including text elsewhere in the
// display list, must be selected by the caller. No incremental save is used.
// On unsupported input the caller may offer a separately reviewed RasterCopy.
func (d *Document) WriteCleanCopy(ctx context.Context, w io.Writer, masks map[int][]Rect, opt SaveOptions) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(d.Signatures()) > 0 {
		return ErrSigned
	}
	if auth, ok := d.r.Protection(); ok && !auth.Owner {
		return ErrNotPermitted
	}
	if opt.Decrypt || opt.Images != nil {
		return ErrNotPermitted
	}
	if d.Layers() != nil || d.Form() != nil {
		return ErrComplexContent
	}
	for n := range masks {
		if n < 0 || n >= d.NumPages() {
			return fmt.Errorf("cera: invalid page %d", n)
		}
	}
	e := d.Edit()
	e.cleanPageContent = true
	remaining := 16384
	for i := range d.NumPages() {
		if err := ctx.Err(); err != nil {
			return err
		}
		p, err := d.Page(i)
		if err != nil {
			return err
		}
		if err := p.checkRewrite(ctx); err != nil {
			return fmt.Errorf("page %d: %w", i+1, err)
		}
		width, height := p.Size()
		var quads []Quad
		for _, b := range masks[i] {
			remaining--
			if remaining < 0 || !(b.X0 >= 0 && b.X1 <= width+1e-6 && b.Y0 >= 0 && b.Y1 <= height+1e-6 && b.Dx() > 0 && b.Dy() > 0) {
				return fmt.Errorf("cera: invalid area on page %d", i+1)
			}
			// Cover antialiasing at the requested boundary, including page edges.
			quads = append(quads, QuadOf(Rect{b.X0 - 2, b.Y0 - 2, b.X1 + 2, b.Y1 + 2}))
		}
		if _, err := p.checkRedactionCoverage(ctx, masks[i]); err != nil {
			return err
		}
		if len(quads) > 0 {
			if err := e.Redact(i, quads, color.Black); err != nil {
				return err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	opt.Drop |= DropThumbnails | DropPieceInfo | DropObjectMetadata
	opt.PruneResources = true
	return e.SaveWith(w, opt)
}

// Reject features that could depend on the removed catalogue or leave
// reusable, clipped or superseded content behind. Plain images can be
// rewritten in their original colour space by the redactor.
func (p *Page) checkRewrite(ctx context.Context) error {
	d := p.doc
	for _, a := range p.Annotations() {
		if a.Subtype == "Redact" || a.Flags&(AnnotHidden|AnnotNoView) != 0 {
			continue
		}
		if a.Subtype != "Link" || !a.dict.Get("AP").IsNull() {
			return ErrComplexContent
		}
	}
	if arr, ok := d.resolve(p.dict.Get("Annots")).Array(); ok && len(arr) != len(p.Annotations()) {
		return ErrComplexContent
	}
	res := d.dict(p.dict.Get("Resources"))
	for _, key := range []pdf.Name{"Pattern", "Shading", "Properties"} {
		if !res.Get(key).IsNull() {
			return ErrComplexContent
		}
	}
	for _, v := range d.dict(res.Get("ExtGState")).All() {
		gs := d.dict(v)
		if !gs.Get("SMask").IsNull() || !gs.Get("D").IsNull() {
			return ErrComplexContent
		}
	}
	for _, v := range d.dict(res.Get("Font")).All() {
		if typ, _ := d.name(d.dict(v).Get("Subtype")); typ == "Type3" {
			return ErrComplexContent
		}
	}
	for _, v := range d.dict(res.Get("XObject")).All() {
		img := d.dict(v)
		typ, _ := d.name(img.Get("Subtype"))
		if typ != "Image" || !img.Get("Mask").IsNull() || !img.Get("SMask").IsNull() || !img.Get("OC").IsNull() || !img.Get("Alternates").IsNull() {
			return ErrComplexContent
		}
	}
	data, err := d.r.PageContents(p.Index() + 1)
	if err != nil {
		return err
	}
	var sc content.Scanner
	sc.Reset(data.Data)
	for i := 0; ; i++ {
		if i%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		op, ok := sc.Next()
		if !ok {
			break
		}
		switch string(op) {
		case "BI", "BDC", "DP", "d", "sh":
			return ErrComplexContent
		}
	}
	if sc.Errors() != 0 {
		return ErrComplexContent
	}
	width, height := p.Size()
	if !(width > 0 && height > 0) || math.IsInf(width+height, 0) {
		return ErrComplexContent
	}
	var stats Stats
	if err := p.RunWith(ctx, nullDevice{}, RunOptions{Scale: 1, Annotations: AnnotsNone, Stats: &stats}); err != nil {
		return err
	}
	if len(stats.Unsupported) > 0 || stats.Errors > 0 {
		return ErrComplexContent
	}
	return nil
}

// CatalogFeatures describes entries worth inspecting before distributing
// a copy. This is an inventory of catalog keys, not an action interpreter.
type CatalogFeatures struct {
	OpenAction, AdditionalActions, Scripts, AssociatedFiles, Portfolio bool
}

func (d *Document) CatalogFeatures() (CatalogFeatures, error) {
	cat, err := d.r.Catalog()
	if err != nil {
		return CatalogFeatures{}, err
	}
	return CatalogFeatures{
		OpenAction: !cat.Get("OpenAction").IsNull(), AdditionalActions: !cat.Get("AA").IsNull(),
		Scripts:         !d.dict(cat.Get("Names")).Get("JavaScript").IsNull(),
		AssociatedFiles: !cat.Get("AF").IsNull(), Portfolio: !cat.Get("Collection").IsNull(),
	}, nil
}

// A proposal must be fully contained in an approved area. Do this before
// removing annotations for either output format, even on an unmasked page.
func (p *Page) checkRedactionCoverage(ctx context.Context, areas []Rect) (bool, error) {
	marks, err := p.RedactionMarks()
	if err != nil {
		return false, err
	}
	for _, mark := range marks {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		covered := false
		for _, b := range areas {
			if mark.X0 >= b.X0-1e-5 && mark.Y0 >= b.Y0-1e-5 && mark.X1 <= b.X1+1e-5 && mark.Y1 <= b.Y1+1e-5 {
				covered = true
				break
			}
		}
		if !covered {
			return false, fmt.Errorf("page %d: unselected redaction annotation: %w", p.Index()+1, ErrComplexContent)
		}
	}
	return len(marks) > 0, nil
}
