package cera

import (
	"context"
	"errors"
	"math"
	"slices"

	"github.com/timzifer/cera/internal/pdf"
)

// LinkRecord includes link annotations the viewer cannot follow, including
// malformed areas and unresolved destinations. Actions are names only.
type LinkRecord struct {
	Index                           int
	Bounds                          Rect
	Target                          *LinkTarget
	Actions                         []string
	Visible, Repairable, Incomplete bool
}

// InspectLinks reports an offline inventory in original annotation order.
// A viewer must never execute an action just because it occurs in this list.
func (p *Page) InspectLinks(ctx context.Context) (out []LinkRecord, err error) {
	defer recoverPanic(&err)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d := p.doc
	arr, _ := d.resolve(p.dict.Get("Annots")).Array()
	if len(arr) > maxAnnots {
		return nil, errors.New("cera: too many annotations to inspect")
	}
	for i, o := range arr {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ad := d.dict(o)
		if t, _ := d.name(ad.Get("Subtype")); t != "Link" {
			continue
		}
		item := LinkRecord{Index: i, Target: copyTarget(d.linkTarget(ad))}
		if rect, ok := d.rect(ad.Get("Rect")); ok {
			item.Bounds = QuadOf(rect).Transform(p.DisplayMatrix()).Bounds()
			item.Visible = p.AnnotationVisible(i, nil)
			flags, _ := d.integer(ad.Get("F"))
			item.Repairable = AnnotFlags(flags)&(AnnotLocked|AnnotReadOnly) == 0
		} else {
			item.Incomplete = true
		}
		var bad bool
		item.Actions, bad = d.actionNames(ad, ad.Get("A"))
		item.Incomplete = item.Incomplete || bad
		out = append(out, item)
	}
	return out, nil
}

// RetargetLink replaces the entire action chain with a local Fit destination,
// retaining the rectangle, quadrilaterals, appearance and layer. Both page
// indices refer to the original document. Use on an unarranged document.
func (e *Editor) RetargetLink(page, index, destination int) error {
	return e.RetargetView(page, index, destination, "Fit")
}

// ValidDestinationView accepts an explicit local PDF view. Parameters are
// in the target page's default user space. NaN denotes a PDF null.
func ValidDestinationView(fit string, params ...float64) bool {
	for _, v := range params {
		if math.IsInf(v, 0) {
			return false
		}
	}
	switch fit {
	case "Fit", "FitB":
		return len(params) == 0
	case "FitV", "FitH", "FitBV", "FitBH":
		return len(params) == 1
	case "XYZ":
		return len(params) == 3 && !(params[2] < 0)
	case "FitR":
		return len(params) == 4 && params[0] < params[2] && params[1] < params[3]
	default:
		return false
	}
}

// RetargetView is RetargetLink with an explicit view. Like an existing
// destination, its coordinates follow later ResizePage edits. Parameters
// are copied. No action, file reference or named target is retained.
func (e *Editor) RetargetView(page, index, destination int, fit string, params ...float64) error {
	if !ValidDestinationView(fit, params...) {
		return errors.New("cera: invalid destination view")
	}

	ae, p, err := e.annotPage(page)
	if err != nil {
		return err
	}
	if destination < 0 || destination >= e.base.NumPages() || p.Index() != page || e.NumPages() != e.base.NumPages() || e.pages[destination].index != destination || !e.pages[destination].own {
		return errors.New("cera: invalid link destination")
	}
	if _, ok := e.base.r.PageRef(destination + 1); !ok {
		return errors.New("cera: missing link destination")
	}
	old, err := ae.existing(p, index)
	if err != nil {
		return err
	}
	if old.Subtype != "Link" || old.Flags&(AnnotLocked|AnnotReadOnly) != 0 || ae.set[index] != nil {
		return errors.New("cera: cannot retarget this annotation")
	}
	if ae.redirect == nil {
		ae.redirect = map[int]LinkTarget{}
	}
	ae.redirect[index] = LinkTarget{Page: destination, Fit: fit, Params: slices.Clone(params)}
	return nil
}

// NamedDestination resolves a decoded name in this document only.
func (d *Document) NamedDestination(name string) (t *LinkTarget, err error) {
	defer recoverPanic(&err)
	for _, key := range []string{name, string(encodeText(name))} {
		if a := d.namedDest(key); len(a) > 0 {
			t = &LinkTarget{Page: -1, Named: name}
			d.explicitDest(t, a)
			if t.Page >= 0 && t.Page < d.NumPages() {
				return t, nil
			}
		}
	}
	return nil, errors.New("cera: missing named destination")
}

// ActionRecord reports action names only. Index is -1 for the page or
// document itself, and an annotation index otherwise.
type ActionRecord struct {
	Index      int
	Actions    []string
	Incomplete bool
}

// InspectActions inventories catalog triggers, without running any action.
func (d *Document) InspectActions() (item ActionRecord, err error) {
	defer recoverPanic(&err)
	cat, err := d.r.Catalog()
	if err != nil {
		return item, err
	}
	item.Index = -1
	o := cat.Get("OpenAction")
	if _, ok := d.resolve(o).Array(); ok {
		t := d.destination(o)
		if t == nil || t.Page < 0 || t.Page >= d.NumPages() {
			item.Incomplete = true
		}
		item.Actions = append(item.Actions, "OpenDestination")
		o = pdf.Object{}
	}
	names, bad := d.actionNames(cat, o)
	item.Actions = append(item.Actions, names...)
	item.Incomplete = item.Incomplete || bad
	if !d.dict(cat.Get("Names")).Get("JavaScript").IsNull() {
		item.Actions = append(item.Actions, "JavaScript")
	}
	return item, nil
}

// InspectActions covers page events and non-link annotations. Links are
// reported separately by InspectLinks, including their destination geometry.
func (p *Page) InspectActions(ctx context.Context) (out []ActionRecord, err error) {
	defer recoverPanic(&err)
	add := func(i int, dict pdf.Dict) {
		names, bad := p.doc.actionNames(dict, dict.Get("A"))
		if len(names) > 0 || bad {
			out = append(out, ActionRecord{i, names, bad})
		}
	}
	add(-1, p.dict)
	arr, _ := p.doc.resolve(p.dict.Get("Annots")).Array()
	if len(arr) > maxAnnots {
		return nil, errors.New("cera: too many annotations to inspect")
	}
	for i, o := range arr {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		dict := p.doc.dict(o)
		if name, _ := p.doc.name(dict.Get("Subtype")); name != "Link" {
			add(i, dict)
		}
	}
	return out, ctx.Err()
}

func (d *Document) actionNames(ad pdf.Dict, primary pdf.Object) (names []string, incomplete bool) {
	remaining := 64
	var visit func(pdf.Object)
	visit = func(obj pdf.Object) {
		if obj.IsNull() {
			return
		}
		if remaining <= 0 {
			incomplete = true
			return
		}
		remaining--
		if list, ok := d.resolve(obj).Array(); ok {
			for _, n := range list {
				visit(n)
				if incomplete && remaining <= 0 {
					break
				}
			}
			return
		}
		act := d.dict(obj)
		if name, ok := d.name(act.Get("S")); ok {
			names = append(names, string(name))
		} else {
			incomplete = true
		}
		visit(act.Get("Next"))
	}
	visit(primary)
	for _, v := range d.dict(ad.Get("AA")).All() {
		visit(v)
		if remaining <= 0 {
			incomplete = true
			break
		}
	}

	return
}

// InspectActions reports the original bookmark actions, including chained
// actions that are not represented by the resolved Target.
func (item OutlineItem) InspectActions() (out ActionRecord, err error) {
	defer recoverPanic(&err)
	if item.from != nil {
		d := item.from.doc
		dict := d.dict(item.from.ref.Object())
		out.Actions, out.Incomplete = d.actionNames(dict, dict.Get("A"))
	}
	return out, nil
}

// Retarget discards the original action chain even when the page is
// unchanged. Use on a copy returned by Editor.Outline before SetOutline.
func (item *OutlineItem) Retarget(page int) {
	item.from = nil
	item.Target = &LinkTarget{Page: page, Fit: "Fit"}
}
