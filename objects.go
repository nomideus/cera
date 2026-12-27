package cera

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/timzifer/cera/internal/content"
	"github.com/timzifer/cera/internal/pdf"
	"github.com/timzifer/cera/internal/pdfedit"
	"github.com/timzifer/cera/internal/pdfwrite"
)

// PageObject identifies one paint occurrence, not a shared resource. IDs
// are stable for a page of this revision. Nested paints are inventory only.
// Bounds are displayed points, not a guarantee of final visibility.
type PageObject struct {
	ID         string
	Kind       string // text, image, path
	Match      string // equality key within this document, not an edit target
	Text, Font string
	TextOrigin [2]float64 // first glyph's baseline origin in displayed points
	Bounds     Rect
	Depth      int
	ReadOnly   bool
}

// ObjectEdit replaces the complete show operation or a single image
// invocation. Use Remove for an image deletion. Not a redaction API.
type ObjectEdit struct {
	Page   int // zero based
	ID     string
	Text   string
	Image  *CanvasImage
	Remove bool
	// Transform only repositions and scales. Cannot be mixed with replacements.
	Transform *ObjectTransform
}

var ErrObjectEdit = errors.New("cera: unsupported or stale page object")

type paintObject struct {
	PageObject
	start, end               int
	state                    textState
	ctm, before, after, line Matrix
	lead, width              float64 // first glyph offset and occupied width in text space
	ref                      pdf.Ref
}

type objectProbe struct {
	ocr bool
	nullDevice
	data            []byte
	objects         []paintObject
	current         *paintObject
	textBytes       int
	pathStart       int
	building, mixed bool
}

// ContentObjects returns text runs, paths and image placements of the page
// content (excluding annotations). Never use it to test for redaction.
func (p *Page) ContentObjects(ctx context.Context) ([]PageObject, error) {
	inventory, err := p.probeContent(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]PageObject, len(inventory.objects))
	for i, x := range inventory.objects {
		result[i] = x.PageObject
	}
	return result, nil
}

func (p *Page) probeContent(ctx context.Context) (*objectProbe, error) {
	return p.probeObjects(ctx, false)
}

func (p *Page) probeObjects(ctx context.Context, ocr bool) (out *objectProbe, err error) {
	defer recoverPanic(&err)
	if p.doc.Permissions()&PermCopy == 0 {
		return nil, ErrNotPermitted
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	decoded, err := p.doc.r.PageContents(p.index + 1)
	if err != nil {
		return nil, err
	}
	if decoded.Recovered || len(decoded.Data) > 32<<20 {
		return nil, ErrObjectEdit
	}
	out = &objectProbe{data: decoded.Data, ocr: ocr}
	var stats Stats
	in := new(interp)
	in.reset(p.doc, out, &stats, &limit{ctx: ctx})
	if cfg := p.doc.Layers(); cfg != nil {
		vis := cfg.Visibility().AtScale(1)
		in.ocVis = &vis
	}
	in.run(decoded.Data, p.doc.dict(p.dict.Get("Resources")), p.DisplayMatrix(), 0)
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if in.err != nil {
		return nil, in.err
	}
	// A malformed or approximated stream cannot be rewritten predictably.
	uncertain := stats.Errors != 0 || len(stats.Unsupported) > 0
	digest := sha256.Sum256(decoded.Data)
	for i := range out.objects {
		x := &out.objects[i]
		x.ID = fmt.Sprintf("%d-%x-%d-%d", p.index, digest[:16], x.start, i)
		x.ReadOnly = x.ReadOnly || uncertain
	}
	return out, nil
}

func (p *objectProbe) operation(in *interp, sc *content.Scanner, res pdf.Dict, op []byte, depth int) {
	name := string(op)
	pathPaint := false
	if depth == 0 {
		switch {
		case pathOps[name]:
			if !p.building {
				p.pathStart, _ = sc.Span()
				p.building = true
				p.mixed = false
			}
		case paintOps[name]:
			pathPaint = p.building && len(in.path.Points) > 0
			p.building = false
		case name == "n":
			p.building = false
		case p.building:
			p.mixed = true
		}
	}
	if !pathPaint && !showOps[name] && name != "Do" {
		in.do(sc, op, res, depth)
		return
	}
	if len(p.objects) >= 16384 || p.textBytes > 2<<20 {
		in.err = ErrObjectEdit
		return
	}
	gs := &in.gs
	var x paintObject
	x.start, x.end = sc.Span()
	x.Depth = depth
	x.ctm = gs.ctm
	x.ReadOnly = depth != 0 || len(in.mc) > 0 || gs.clips != 0 || gs.smask != nil || gs.blend != 0 || gs.fillAlpha != 1 || in.ocCur != 0
	for i := range in.stack {
		if in.stack[i].clips != 0 {
			x.ReadOnly = true
			break
		}
	}
	if pathPaint {
		x.Kind = "path"
		x.start = p.pathStart
		b := in.path.Bounds()
		pad := 0.
		if name != "f" && name != "F" && name != "f*" {
			pad = max(.01, gs.style.Width/2)
		}
		x.Bounds = QuadOf(Rect{float64(b.X0) - pad, float64(b.Y0) - pad, float64(b.X1) + pad, float64(b.Y1) + pad}).Transform(x.ctm).Bounds()
		x.ReadOnly = x.ReadOnly || p.mixed || in.clip >= 0 || gs.strokeAlp != 1 || gs.fillCS == spacePattern || gs.strokeCS == spacePattern
		if !x.ReadOnly {
			x.Match = fmt.Sprintf("path:%x", sha256.Sum256(p.data[x.start:x.end]))
		}
	} else if name == "Do" {
		raw := in.lookupRef(res, "XObject", sc, sc.Last())
		stream, ok := in.doc.resolve(raw).Stream()
		if ok {
			subtype, _ := stream.Dict.Get("Subtype").Name()
			if subtype == "Image" && in.ocCur == 0 {
				x.Kind = "image"
				x.ref, _ = raw.Ref()
				x.Match = "image:" + x.ref.String()
				x.Bounds = QuadOf(Rect{0, 0, 1, 1}).Transform(x.ctm).Bounds()
				x.ReadOnly = x.ReadOnly || sc.Len() != 1 || stream.Dict.Has("OC") || stream.Dict.Has("Mask") || stream.Dict.Has("SMask") || stream.Dict.Has("ImageMask") || x.ref.Num <= 0
			}
		}
	} else {
		x.state = gs.text
		x.before, x.line = in.text.tm, in.text.tlm
		x.ReadOnly = x.ReadOnly || (name != "Tj" && name != "TJ") || sc.Len() != 1 || (x.state.mode != TextFill && !(p.ocr && x.state.mode == TextInvisible)) || !(x.state.size > 0 && x.state.scale > 0)
	}
	prev := p.current
	p.current = &x
	in.do(sc, op, res, depth)
	p.current = prev
	if x.Kind == "" {
		return
	}
	x.after = in.text.tm
	if x.Bounds.Dx() > 0 && x.Bounds.Dy() > 0 && x.Bounds.Dx()+x.Bounds.Dy() < 1e7 {
		p.objects = append(p.objects, x)
	}
}

func (p *objectProbe) ShowText(run *GlyphRun, mode TextMode) {
	x := p.current
	if x == nil || len(run.Glyphs) == 0 || (!p.ocr && mode == TextInvisible) || mode == TextClip {
		return
	}
	f := run.Font
	x.Kind = "text"
	x.Font = f.Name()
	x.ReadOnly = x.ReadOnly || f.Type3() || f.Vertical() || f.bad || f.composite() && !f.cmap.IsIdentity()
	x.TextOrigin = [2]float64{run.Glyphs[0].M[4], run.Glyphs[0].M[5]}
	inv, invertible := x.before.Mul(x.ctm).Invert()
	x.ReadOnly = x.ReadOnly || !invertible
	asc, desc := f.Metrics()
	var text strings.Builder
	for i, g := range run.Glyphs {
		if i > 8192 {
			x.ReadOnly = true
			break
		}
		s, ok := f.Text(g.Code)
		if !ok || s == "" {
			x.ReadOnly = true
			s = "�"
		}
		text.WriteString(s)
		// TJ adjustments may occur before and after the actual text. Measure
		// the glyphs in the original text space, independent of page rotation.
		if !x.ReadOnly {
			pos := g.M.Mul(inv)[4]
			if i == 0 {
				x.lead = pos
			}
			if pos < x.lead-.01 {
				x.ReadOnly = true
			}
			x.width = max(x.width, pos-x.lead+g.Advance*x.state.size*x.state.scale)
		}
		b := QuadOf(Rect{0, desc, g.Advance, asc}).Transform(g.M).Bounds()
		if i == 0 {
			x.Bounds = b
		} else {
			x.Bounds = Rect{min(x.Bounds.X0, b.X0), min(x.Bounds.Y0, b.Y0), max(x.Bounds.X1, b.X1), max(x.Bounds.Y1, b.Y1)}
		}
	}
	x.Text = text.String()
	x.Match = fmt.Sprintf("text:%x", sha256.Sum256([]byte(x.Text)))
	p.textBytes += len(x.Text)
}

// WriteObjectCopy builds a full new file. It never modifies the font, the
// old XObject or a shared resources dictionary. Only selected operators
// are replaced. Unused resources may remain in the file.
func (d *Document) WriteObjectCopy(ctx context.Context, w io.Writer, edits []ObjectEdit) error {
	return d.writeObjects(ctx, w, edits, false)
}

func (d *Document) writeObjects(ctx context.Context, w io.Writer, edits []ObjectEdit, ocr bool) (err error) {
	defer recoverPanic(&err)
	if d.Permissions()&(PermCopy|PermModify) != PermCopy|PermModify {
		return ErrNotPermitted
	}
	if d.signing().signed {
		return ErrSigned
	}
	if f := d.Form(); f != nil && f.XFA {
		return ErrObjectEdit
	}
	if len(edits) == 0 || len(edits) > 4096 {
		return ErrObjectEdit
	}
	pages := map[int]map[string]ObjectEdit{}
	var order []int
	for _, edit := range edits {
		if pages[edit.Page] == nil {
			order = append(order, edit.Page)
			pages[edit.Page] = map[string]ObjectEdit{}
		}
		group := pages[edit.Page]
		if _, dup := group[edit.ID]; dup || edit.ID == "" {
			return ErrObjectEdit
		}
		group[edit.ID] = edit
	}
	if len(order) > 256 {
		return ErrObjectEdit
	}
	slices.Sort(order)
	editor := d.Edit()
	plan := editor.plan()
	images := map[*CanvasImage]pdf.Object{}
	encodings := make(map[*Font]map[rune]int)
	total := 0
	for _, n := range order {
		page, err := d.Page(n)
		if err != nil {
			return err
		}
		inv, err := page.probeObjects(ctx, ocr)
		if err != nil {
			return err
		}
		total += len(inv.data)
		if total > 128<<20 {
			return ErrObjectEdit
		}
		if err = page.replaceObjects(ctx, inv, pages[n], images, encodings, &plan); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return editor.writePlan(w, SaveOptions{}, plan)
}

func (p *Page) replaceObjects(ctx context.Context, inv *objectProbe, edits map[string]ObjectEdit, images map[*CanvasImage]pdf.Object, encodings map[*Font]map[rune]int, plan *pdfedit.Doc) error {
	ref, ok := p.doc.r.PageRef(p.index + 1)
	if !ok {
		return ErrObjectEdit
	}
	res := p.doc.dict(p.dict.Get("Resources"))
	names := resourceNames{"XObject": {prefix: "CeraReplace", dict: p.doc.dict(res.Get("XObject"))}}
	add := func(o pdf.Object) pdf.Object {
		plan.Objects = append(plan.Objects, o)
		return pdfedit.NewRef(len(plan.Objects) - 1).Object()
	}
	var out csw
	copied := 0
	for _, x := range inv.objects {
		e, ok := edits[x.ID]
		if !ok {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if inv.ocr && (x.Kind != "text" || x.state.mode != TextInvisible || e.Text == "" || e.Remove || e.Image != nil || e.Transform != nil) {
			return ErrObjectEdit
		}
		if x.ReadOnly || x.start < copied || x.end > len(inv.data) {
			return ErrObjectEdit
		}
		out = append(out, inv.data[copied:x.start]...)
		copied = x.end
		delete(edits, x.ID)
		out = append(out, '\n')
		if e.Transform != nil {
			if e.Text != "" || e.Image != nil || e.Remove {
				return ErrObjectEdit
			}
			w, h := p.Size()
			if err := x.move(&out, inv.data[x.start:x.end], *e.Transform, w, h); err != nil {
				return err
			}
			continue
		}
		switch x.Kind {
		case "image":
			if e.Text != "" || (e.Image == nil) != e.Remove {
				return ErrObjectEdit
			}
			if e.Remove {
				continue
			}
			image := e.Image
			if image.stream == nil || image.w < 1 || image.h < 1 || image.h > (16<<20)/image.w {
				return ErrObjectEdit
			}
			obj, exists := images[image]
			if !exists {
				stream := image.stream
				if image.mask != nil {
					data, _ := stream.Unencrypted()
					stream = pdf.NewStream(stream.Dict.With("SMask", add(image.mask.Object())), data)
				}
				obj = add(stream.Object())
				images[image] = obj
			}
			name := names.add("XObject", obj)
			out.op("/" + string(name) + " Do")
		case "text":
			if e.Remove || e.Image != nil {
				return ErrObjectEdit
			}
			if err := x.showReplacement(&out, e.Text, encodings); err != nil {
				return err
			}
		default:
			return ErrObjectEdit
		}
	}
	if len(edits) > 0 {
		return ErrObjectEdit
	}
	out = append(out, inv.data[copied:]...)
	patch := pdfedit.Patch{Ref: ref, Del: []pdf.Name{"Thumb", "PieceInfo"}, Set: []pdf.Entry{{Key: "Contents", Val: add(pdfwrite.Flate(pdf.NewDict(), out).Object())}}}
	if names := names["XObject"]; len(names.added) > 0 {
		xo := pdf.NewDict(append(entries(names.dict), names.added...)...)
		patch.Set = append(patch.Set, pdf.Entry{Key: "Resources", Val: res.With("XObject", xo.Object()).Object()})
	}
	plan.Patches = append(plan.Patches, patch)
	return nil
}

// Reuse only glyphs the original font can encode. An explicit TJ advance
// restores the pen position of the old show operation without moving the
// text line matrix (subsequent Td and T* still start at the old line).
func (x paintObject) showReplacement(out *csw, text string, encodings map[*Font]map[rune]int) error {
	if len(text) == 0 || len(text) > 8192 || !utf8.ValidString(text) || strings.IndexFunc(text, unicode.IsControl) >= 0 {
		return ErrObjectEdit
	}
	ts := x.state
	f := ts.font
	codes := encodings[f]
	if codes == nil {
		if len(encodings) >= 32 {
			return ErrObjectEdit
		}
		codes = map[rune]int{}
		limit := 256
		if f.composite() {
			limit = 65536
		}
		for i := 0; i < limit; i++ {
			if s, ok := f.Text(i); ok && len(s) > 0 {
				ch, n := utf8.DecodeRuneInString(s)
				if n == len(s) && ch != utf8.RuneError {
					if _, exists := codes[ch]; !exists {
						codes[ch] = i
					}
				}
			}
		}
		encodings[f] = codes
	}
	inv, ok := x.before.Invert()
	if !ok {
		return ErrObjectEdit
	}
	pen := x.after.Mul(inv)[4]
	var buf []byte
	advance, width := 0., 0.
	for _, ch := range text {
		code, ok := codes[ch]
		if !ok || f.glyphIndex(code) == 0 {
			return fmt.Errorf("%w: font cannot encode %U", ErrObjectEdit, ch)
		}
		space := ts.charSpace
		if f.composite() {
			buf = append(buf, byte(code>>8))
		} else if code == 32 {
			space += ts.wordSpace
		}
		buf = append(buf, byte(code))
		if advance < -.01 {
			return ErrObjectEdit
		}
		advance += f.advance(code) * ts.size * ts.scale
		width = max(width, advance)
		advance += space * ts.scale
	}
	if ts.mode == TextInvisible && width > 0 && x.width > 0 {
		// Keep both ends of the invisible line fixed even when the
		// replacement font advances differ. Restore the next glyph's
		// pen in the scaled text space before resetting Tz.
		factor := x.width / width
		if !(factor >= .2 && factor <= 5) {
			return ErrObjectEdit
		}
		out.op(strconv.FormatFloat(100*ts.scale*factor, 'f', -1, 64) + " Tz")
		defer out.op(strconv.FormatFloat(100*ts.scale, 'f', -1, 64) + " Tz")
		ts.scale *= factor
		advance *= factor
		width *= factor
	}
	if !(width > 0 && width <= x.width+0.01) {
		return fmt.Errorf("%w: replacement %.2f exceeds available %.2f", ErrObjectEdit, width, x.width)
	}
	lead := -x.lead * 1000 / (ts.size * ts.scale)
	adjust := (x.lead + advance - pen) * 1000 / (ts.size * ts.scale)
	if !(math.Abs(lead) <= 1e7 && math.Abs(adjust) <= 1e7) {
		return ErrObjectEdit
	}
	out.op("[" + strconv.FormatFloat(lead, 'f', -1, 64) + " <" + hex.EncodeToString(buf) + "> " + strconv.FormatFloat(adjust, 'f', -1, 64) + "] TJ")
	return nil
}
