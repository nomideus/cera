package cera

import (
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/timzifer/cera/internal/pdfedit"
)

// ReviewID is scoped to a page in the same underlying edition. It never
// uses a mutable /Annots array index. ReviewItems assigns unnamed entries a
// content-derived name; removing one still requires an explicit choice.
type ReviewID struct {
	Page int
	Name string
}

func (r ReviewItem) ReviewID() ReviewID { return ReviewID{r.Page, r.Mark.Name} }

// ReviewSnapshot is read-only after creation. Body excludes annotation
// appearances, while Version includes the exact bytes of the original file.
type ReviewSnapshot struct {
	Body, Version string
	Items         []ReviewItem
	// Partial is true for annotation-only XFDF. Omission there means no edit.
	Partial bool
	Deleted []ReviewID
}

func (d *Document) ReviewSnapshot(ctx context.Context) (_ ReviewSnapshot, err error) {
	defer recoverPanic(&err)
	var zero ReviewSnapshot
	version, err := d.ReviewVersion(ctx)
	if err != nil {
		return zero, err
	}
	if d.NumPages() > 4096 {
		return zero, errors.New("cera: too many review pages")
	}
	items, err := d.ReviewItems(ctx)
	if err != nil {
		return zero, err
	}
	body := sha256.New()
	encodeResources := pdfedit.ResourceEncoder(d.r)
	for i := range d.NumPages() {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		p, err := d.Page(i)
		if err != nil {
			return zero, err
		}
		data, err := d.r.PageContents(i + 1)
		if err != nil {
			return zero, err
		}
		if data.Recovered {
			return zero, errors.New("cera: recovered review page contents")
		}
		// Canvas edits and many scanned pages invoke an XObject through an
		// identical, short page stream. Include its referenced resources.
		if !encodeResources(body, d.dict(p.dict.Get("Resources")).Object()) {
			return zero, errors.New("cera: review resources too deep")
		}
		w, h := p.Size()
		fmt.Fprintf(body, "%d %v %v %v %x\n", i, w, h, p.DisplayMatrix(), sha256.Sum256(data.Data))
	}
	return ReviewSnapshot{Body: fmt.Sprintf("%x", body.Sum(nil)), Version: version, Items: items}, ctx.Err()
}

func reviewEqual(a, b *ReviewItem) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equivalent(*b)
}

// Equivalent reports whether two portable annotations at the same
// identity agree after allowing PDF and XFDF rounding and writer defaults.
// Generated popup and annotation indices are not portable identities.
func (a ReviewItem) Equivalent(b ReviewItem) bool {
	if a.ReviewID() != b.ReviewID() {
		return false
	}
	normalize := func(x NewAnnotation) NewAnnotation {
		// These are the writer's defaults for omitted XFDF properties.
		if x.Flags == 0 {
			x.Flags = AnnotPrint
			if x.Subtype == "Text" {
				x.Flags |= AnnotNoZoom | AnnotNoRotate
			}
		}
		if x.Subtype == "FreeText" && x.DefaultAppearance == "" {
			x.DefaultAppearance = "/Helv 12 Tf 0 g"
		}
		return x
	}
	x, y := normalize(a.Mark), normalize(b.Mark)
	if x.Subtype != y.Subtype || x.Author != y.Author || x.Subject != y.Subject || x.Contents != y.Contents || x.State != y.State || x.StateModel != y.StateModel || x.Icon != y.Icon || x.Intent != y.Intent || x.LineEndings != y.LineEndings || a.Group != b.Group || a.Parent != b.Parent || !x.Created.Equal(y.Created) || !x.Modified.Equal(y.Modified) {
		return false
	}
	if x.Popup != nil && y.Popup != nil && (x.Popup.Open != y.Popup.Open || !sameReviewGeometry(NewAnnotation{Markup: Markup{Bounds: x.Popup.Bounds}}, NewAnnotation{Markup: Markup{Bounds: y.Popup.Bounds}})) {
		return false
	}
	if x.Flags != y.Flags || x.Align != y.Align || x.DefaultAppearance != y.DefaultAppearance || !sameReviewGeometry(x, y) {
		return false
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < .004 }
	rgb := func(c []float64) []float64 {
		switch len(c) {
		case 1:
			return []float64{c[0], c[0], c[0]}
		case 4:
			return []float64{1 - min(1, c[0]+c[3]), 1 - min(1, c[1]+c[3]), 1 - min(1, c[2]+c[3])}
		default:
			return c
		}
	}
	return slices.EqualFunc(rgb(x.Color), rgb(y.Color), near) && slices.EqualFunc(rgb(x.Interior), rgb(y.Interior), near) && near(x.Opacity, y.Opacity) && near(x.BorderWidth, y.BorderWidth) && x.BorderStyle == y.BorderStyle && slices.EqualFunc(x.Dash, y.Dash, near)
}

func sameReviewGeometry(a, b NewAnnotation) bool {
	near := func(x, y float64) bool { return math.Abs(x-y) < .02 }
	point := func(x, y [2]float64) bool { return near(x[0], y[0]) && near(x[1], y[1]) }
	path := func(x, y [][2]float64) bool { return slices.EqualFunc(x, y, point) }
	quads := func(x, y Quad) bool { return path(x.P[:], y.P[:]) }
	if !path(a.Line, b.Line) || !path(a.Vertices, b.Vertices) || !path(a.Callout, b.Callout) || !slices.EqualFunc(a.Ink, b.Ink, path) || !slices.EqualFunc(a.Quads, b.Quads, quads) {
		return false
	}
	// For paths and text markup the writer computes /Rect from the points,
	// including padding for line endings. The points are authoritative.
	return len(a.Line)+len(a.Quads)+len(a.Ink)+len(a.Vertices) > 0 || quads(QuadOf(a.Bounds), QuadOf(b.Bounds))
}

type reviewPatch struct {
	Format, Version string
	Edited          []ReviewItem
	Deleted         []ReviewID
}

const reviewPatchFormat = "cera.review-delta/1"

// WriteReviewDelta serializes only edits and explicitly selected removals.
// In particular a missing or hidden comment never becomes a tombstone by
// snapshot subtraction. Inherited parents can be omitted in the patch.
func (base ReviewSnapshot) WriteReviewDelta(ctx context.Context, w io.Writer, next ReviewSnapshot, removed []ReviewID) error {
	if base.Body == "" || base.Body != next.Body || base.Partial || next.Partial || base.Version == "" {
		return errors.New("cera: incompatible review snapshots")
	}
	if _, err := orderReview(next.Items); err != nil {
		return err
	}
	originals, err := reviewMap(base.Items)
	if err != nil {
		return err
	}
	edits, err := reviewMap(next.Items)
	if err != nil {
		return err
	}
	delta := reviewPatch{Format: reviewPatchFormat, Version: base.Version}
	used := map[ReviewID]bool{}
	for _, id := range removed {
		if originals[id] == nil || edits[id] != nil || used[id] {
			return errors.New("cera: invalid review deletion")
		}
		used[id] = true
		delta.Deleted = append(delta.Deleted, id)
	}
	for i := range next.Items {
		if err := ctx.Err(); err != nil {
			return err
		}
		v := next.Items[i]
		if !reviewEqual(originals[v.ReviewID()], &v) {
			if v.Mark.Reply != nil || v.Mark.View != 0 || v.Mark.Box != BoxCrop || v.Group && v.Parent == "" {
				return errors.New("cera: invalid review item")
			}
			if err := v.check(); err != nil {
				return err
			}
			v.Index = -1
			delta.Edited = append(delta.Edited, v)
		}
	}
	raw, err := json.Marshal(delta)
	if err != nil {
		return err
	}
	if len(raw) > maxReviewBytes {
		return errors.New("cera: review patch too large")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	n, err := w.Write(raw)
	if err == nil && n != len(raw) {
		err = io.ErrShortWrite
	}
	return err
}

// ReadReviewDelta applies a bounded patch only to its exact ancestor.
// It reconstructs thread order and refuses duplicate, orphan and cyclic edits.
func (d *Document) ReadReviewDelta(ctx context.Context, in io.Reader) (ReviewSnapshot, error) {
	var zero ReviewSnapshot
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if d.Permissions()&PermCopy == 0 {
		return zero, ErrNotPermitted
	}
	raw, err := io.ReadAll(io.LimitReader(in, maxReviewBytes+1))
	if err != nil {
		return zero, err
	}
	var patch reviewPatch
	invalid := errors.New("cera: invalid review patch")
	if len(raw) > maxReviewBytes || json.Unmarshal(raw, &patch, json.RejectUnknownMembers(true)) != nil || patch.Format != reviewPatchFormat || len(patch.Deleted) > maxReviewItems || len(patch.Edited) > maxReviewItems {
		return zero, invalid
	}
	base, err := d.ReviewSnapshot(ctx)
	if err != nil {
		return zero, err
	}
	if patch.Version != base.Version {
		return zero, errors.New("cera: review patch belongs to another ancestor")
	}
	original, err := reviewMap(base.Items)
	if err != nil {
		return zero, err
	}
	seen := map[ReviewID]bool{}
	for _, id := range patch.Deleted {
		if original[id] == nil || seen[id] {
			return zero, invalid
		}
		seen[id] = true
	}
	var candidates []ReviewItem
	var added []ReviewItem
	for _, r := range patch.Edited {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		id := r.ReviewID()
		if id.Name == "" || seen[id] || r.Mark.Reply != nil || r.Mark.View != 0 || r.Mark.Box != BoxCrop || r.Group && r.Parent == "" {
			return zero, invalid
		}
		seen[id] = true
		p, err := d.Page(id.Page)
		if err != nil {
			return zero, err
		}
		if err := p.ValidateReview(r); err != nil {
			return zero, err
		}
		if err := r.check(); err != nil {
			return zero, err
		}
		r.Index = -1
		added = append(added, r)
	}
	for _, r := range base.Items {
		if !seen[r.ReviewID()] {
			candidates = append(candidates, r)
		}
	}
	candidates = append(candidates, added...)
	if len(candidates) > maxReviewItems {
		return zero, invalid
	}
	ordered, err := orderReview(candidates)
	if err != nil {
		return zero, err
	}
	return ReviewSnapshot{Body: base.Body, Items: ordered, Deleted: patch.Deleted}, ctx.Err()
}
func reviewMap(items []ReviewItem) (map[ReviewID]*ReviewItem, error) {
	if len(items) > maxReviewItems {
		return nil, errors.New("cera: too many review items")
	}
	m := make(map[ReviewID]*ReviewItem, len(items))
	for i := range items {
		id := items[i].ReviewID()
		if id.Name == "" || id.Page < 0 || m[id] != nil {
			return nil, errors.New("cera: invalid review identity")
		}
		m[id] = &items[i]
	}
	return m, nil
}
