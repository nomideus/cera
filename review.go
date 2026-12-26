package cera

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// ReviewItem describes one portable annotation. Page is zero based,
// Index is the original /Annots index (-1 for an XFDF item). Parent is
// the /NM of another item on the same page, never an array index. Mark
// uses displayed points. Quote contains only the explicitly marked text.
type ReviewItem struct {
	Page, Index int
	Mark        NewAnnotation
	Parent      string
	Group       bool
	Quote       string
}

// Mapped applies one affine map to every part of a mark, including all
// strokes, quads, callouts and its popup. The source stays unchanged.
func (r ReviewItem) Mapped(m Matrix) ReviewItem {
	a := &r.Mark
	a.Bounds = QuadOf(a.Bounds).Transform(m).Bounds()
	a.Quads = slices.Clone(a.Quads)
	for i, q := range a.Quads {
		a.Quads[i] = q.Transform(m)
	}
	points := func(p [][2]float64) [][2]float64 {
		out := slices.Clone(p)
		for i, xy := range p {
			out[i][0], out[i][1] = m.Apply(xy[0], xy[1])
		}
		return out
	}
	a.Ink = slices.Clone(a.Ink)
	for i, s := range a.Ink {
		a.Ink[i] = points(s)
	}
	a.Line = points(a.Line)
	a.Vertices = points(a.Vertices)
	a.Callout = points(a.Callout)
	if a.Popup != nil {
		pop := *a.Popup
		pop.Bounds = QuadOf(pop.Bounds).Transform(m).Bounds()
		a.Popup = &pop
	}
	return r
}

const maxReviewItems = 4096
const maxReviewBytes = 16 << 20
const maxReviewPoints = 65536
const invisibleReview = AnnotInvisible | AnnotHidden | AnnotNoView

// ReviewItems selects visible portable annotations from the default view.
// Fail closed for comments requiring active content, embedded files, rich
// text or custom appearances rather than silently losing content.
func (d *Document) ReviewItems(ctx context.Context) ([]ReviewItem, error) {
	if d.Permissions()&PermCopy == 0 {
		return nil, ErrNotPermitted
	}
	layers := d.Layers().Visibility()
	var result []ReviewItem
	for n := range d.NumPages() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p, err := d.Page(n)
		if err != nil {
			return nil, err
		}
		start := len(result)
		byIndex := map[int]string{}
		for _, a := range p.Annotations() {
			if a.Markup == nil || a.Flags&invisibleReview != 0 || !p.AnnotationVisible(a.Index, &layers) {
				continue
			}
			if len(result) >= maxReviewItems {
				return nil, errors.New("cera: too many review annotations")
			}
			mark, ok := p.EditAnnotation(a.Index)
			if !ok {
				return nil, fmt.Errorf("cera: page %d: unsupported review type %s", n+1, a.Subtype)
			}
			r := ReviewItem{Page: n, Index: a.Index, Mark: mark}
			if err := r.check(); err != nil {
				return nil, fmt.Errorf("cera: page %d: %w", n+1, err)
			}
			byIndex[a.Index] = r.Mark.Name
			result = append(result, r)
		}
		for i := start; i < len(result); i++ {
			item := &result[i]
			if reply := item.Mark.Reply; reply != nil {
				item.Parent = byIndex[reply.To]
				item.Group = reply.Group
				if item.Parent == "" {
					return nil, fmt.Errorf("cera: page %d: unavailable review parent", n+1)
				}
				item.Mark.Reply = nil
			}
		}
	}
	return orderReview(result)
}

// orderReview checks references and emits parents before replies while
// preserving sibling order. A name is unique within its page.
func orderReview(items []ReviewItem) ([]ReviewItem, error) {
	type key struct {
		page int
		name string
	}
	seen := map[key]int{}
	for i, r := range items {
		k := key{r.Page, r.Mark.Name}
		if _, ok := seen[k]; ok {
			return nil, fmt.Errorf("cera: duplicate annotation identity on page %d", r.Page+1)
		}
		seen[k] = i
	}
	out := make([]ReviewItem, 0, len(items))
	status := make([]byte, len(items))
	var visit func(int, int) error
	visit = func(i, depth int) error {
		if status[i] == 2 {
			return nil
		}
		if status[i] == 1 || depth > 128 {
			return errors.New("cera: cyclic or excessive annotation reply depth")
		}
		status[i] = 1
		r := items[i]
		if r.Parent != "" {
			j, ok := seen[key{r.Page, r.Parent}]
			if !ok {
				return errors.New("cera: annotation reply has no parent")
			}
			if err := visit(j, depth+1); err != nil {
				return err
			}
		}
		status[i] = 2
		out = append(out, r)
		return nil
	}
	for i := range items {
		if err := visit(i, 0); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ValidateReview verifies geometry and checks the markup against the
// editor's supported subset. Coordinates may extend beyond the displayed
// crop box but the annotation itself must intersect the target page.
func (p *Page) ValidateReview(r ReviewItem) error {
	if err := r.check(); err != nil {
		return err
	}
	w, h := p.Size()
	b := r.Mark.Bounds
	if !(b.X0 < w && b.X1 > 0 && b.Y0 < h && b.Y1 > 0) {
		return errors.New("cera: annotation outside displayed page")
	}
	// For paths the writer recomputes /Rect from the actual points. Checking
	// just the declared box could otherwise import invisible, off-page ink.
	visible := func(pts [][2]float64) bool {
		if len(pts) == 0 {
			return true
		}
		r := Rect{pts[0][0], pts[0][1], pts[0][0], pts[0][1]}
		for _, pt := range pts {
			r.X0 = min(r.X0, pt[0])
			r.X1 = max(r.X1, pt[0])
			r.Y0 = min(r.Y0, pt[1])
			r.Y1 = max(r.Y1, pt[1])
		}
		return r.X0 <= w && r.X1 >= 0 && r.Y0 <= h && r.Y1 >= 0
	}
	if !visible(r.Mark.Line) || !visible(r.Mark.Vertices) {
		return errors.New("cera: shape outside displayed page")
	}
	for _, stroke := range r.Mark.Ink {
		if !visible(stroke) {
			return errors.New("cera: ink outside displayed page")
		}
	}
	for _, q := range r.Mark.Quads {
		if !visible(q.P[:]) {
			return errors.New("cera: quad outside displayed page")
		}
	}
	return nil
}

func (r *ReviewItem) check() error {
	a := &r.Mark
	if !writable[a.Subtype] || a.Subtype == "Link" || a.Link != nil || a.RichText != "" || a.Flags&invisibleReview != 0 {
		return errors.New("cera: nonportable review annotation")
	}
	if len(a.Intent) > 128 || len(a.Icon) > 128 || len(a.StateModel) > 40 || len(a.LineEndings[0]) > 64 || len(a.LineEndings[1]) > 64 || len(a.Name) > 1024 || len(r.Parent) > 1024 || len(a.Contents) > 1<<20 || len(r.Quote) > 64<<10 || len(a.Author) > 4096 || len(a.Subject) > 4096 || len(a.DefaultAppearance) > 1024 || len(a.Dash) > 64 || a.BorderWidth > 1024 || a.BorderStyle > BorderUnderline || a.Align > AlignRight {
		return errors.New("cera: excessive annotation data")
	}
	if a.StateModel != "" && a.StateModel != "Review" && a.StateModel != "Marked" {
		return errors.New("cera: unsupported annotation state model")
	}
	if a.DefaultAppearance != "" {
		for token := range strings.FieldsSeq(a.DefaultAppearance) {
			switch token {
			case "Tf", "g", "rg", "k", "G", "RG", "K":
				continue
			}
			if strings.HasPrefix(token, "/") && len(token) < 128 && !strings.ContainsAny(token, "()[]<>%{}") {
				continue
			}
			if v, err := strconv.ParseFloat(token, 64); err != nil || !(math.Abs(v) <= 1e4) {
				return errors.New("cera: unsupported text appearance")
			}
		}
	}
	if !slices.Contains([]string{"", "Accepted", "Rejected", "Cancelled", "Completed", "None", "Marked", "Unmarked"}, a.State) {
		return errors.New("cera: unsupported annotation state")
	}
	valid := func(v float64) bool { return math.Abs(v) <= 1e7 }
	for _, v := range a.Dash {
		if v < 0 || !valid(v) {
			return errors.New("cera: invalid dash")
		}
	}
	count := 0
	check := func(points [][2]float64) bool {
		count += len(points)
		if count > maxReviewPoints {
			return false
		}
		for _, pt := range points {
			if !valid(pt[0]) || !valid(pt[1]) {
				return false
			}
		}
		return true
	}
	rect := func(b Rect) bool {
		return b.Dx() > 0 && b.Dy() > 0 && valid(b.X0) && valid(b.X1) && valid(b.Y0) && valid(b.Y1)
	}
	if !rect(a.Bounds) || a.Popup != nil && !rect(a.Popup.Bounds) || !check(a.Line) || !check(a.Callout) || !check(a.Vertices) {
		return errors.New("cera: invalid review geometry")
	}
	for _, stroke := range a.Ink {
		if len(stroke) == 0 || !check(stroke) {
			return errors.New("cera: invalid ink stroke")
		}
	}
	for _, q := range a.Quads {
		if !check(q.P[:]) || q.area() <= 1e-6 {
			return errors.New("cera: invalid review quad")
		}
	}
	checked, err := a.checked(true)
	if err != nil {
		return err
	}
	*a = checked
	if strings.TrimSpace(a.Name) == "" {
		// Content-based fallback for documents without /NM. Index and page
		// are deliberately excluded so reordered pages keep their identity.
		id := sha256.Sum256(fmt.Appendf(nil, "%q %q %q %q %v %v %v %v %v %v", a.Subtype, a.Author, a.Subject, a.Contents, a.Created.UTC(), a.Bounds, a.Quads, a.Ink, a.Line, a.Vertices))
		a.Name = fmt.Sprintf("cera-%x", id[:16])
	}
	return nil
}
