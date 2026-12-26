package cera

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/timzifer/cera/internal/pdf"
)

// Portfolio describes a PDF Collection's initial file, visible columns and
// default sort keys. Custom item values are available through CollectionValues.
type Portfolio struct {
	Initial, View string
	Fields        []CollectionField
	Sort          []CollectionSort
}
type CollectionField struct {
	Key, Name, Subtype string
	Order              int
	Hidden, Editable   bool
}
type CollectionSort struct {
	Key        string
	Descending bool
}

// Portfolio returns nil for an ordinary PDF, including one with attachments.
func (d *Document) Portfolio() *Portfolio {
	cat, err := d.r.Catalog()
	if err != nil {
		return nil
	}
	c := d.dict(cat.Get("Collection"))
	if c.IsZero() {
		return nil
	}
	view, _ := d.name(c.Get("View"))
	p := &Portfolio{Initial: textString(d.resolve(c.Get("D"))), View: string(view)}
	for k, v := range d.dict(c.Get("Schema")).All() {
		if len(p.Fields) >= 256 {
			break
		}
		f := d.dict(v)
		if f.IsZero() {
			continue
		}
		typ, _ := d.name(f.Get("Subtype"))
		order, _ := d.integer(f.Get("O"))
		show, given := d.resolve(f.Get("V")).Bool()
		edit, _ := d.resolve(f.Get("E")).Bool()
		p.Fields = append(p.Fields, CollectionField{string(k), textString(d.resolve(f.Get("N"))), string(typ), order, given && !show, edit})
	}
	slices.SortFunc(p.Fields, func(a, b CollectionField) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), cmp.Compare(a.Key, b.Key))
	})
	dict := d.dict(c.Get("Sort"))
	list := func(x pdf.Object) pdf.Array {
		v := d.resolve(x)
		if a, ok := v.Array(); ok {
			return a
		}
		return pdf.Array{v}
	}
	asc := list(dict.Get("A"))
	for i, x := range list(dict.Get("S")) {
		if i >= 256 {
			break
		}
		k, ok := d.name(x)
		if !ok {
			continue
		}
		desc := false
		if i < len(asc) {
			val, given := d.resolve(asc[i]).Bool()
			desc = given && !val
		}
		p.Sort = append(p.Sort, CollectionSort{string(k), desc})
	}
	return p
}

// CollectionValue separates the presentation prefix from its sortable value.
type CollectionValue struct{ Prefix, Value string }

func (a *Attachment) CollectionValues() map[string]CollectionValue {
	vals := map[string]CollectionValue{}
	d := a.doc
	for k, v := range d.dict(d.dict(a.spec).Get("CI")).All() {
		if len(vals) >= 256 {
			break
		}
		if k == "Type" {
			continue
		}
		f := CollectionValue{}
		if x := d.dict(v); !x.IsZero() {
			f.Prefix = textString(d.resolve(x.Get("P")))
			v = x.Get("D")
		}
		if n, ok := d.num(v); ok {
			f.Value = strconv.FormatFloat(n, 'g', -1, 64)
		} else {
			f.Value = textString(d.resolve(v))
		}
		vals[string(k)] = f
	}
	return vals
}

// EmbeddedTarget is one step in a GoToE action. For a child, Key names an
// entry in /EmbeddedFiles, otherwise Page and Annotation select a page file
// attachment (zero-based indices, -1 when given by name). A parent target is
// resolved by the application, never by opening a path from the document.
type EmbeddedTarget struct {
	Parent                   bool
	Key                      string
	Page, Annotation         int
	PageName, AnnotationName string
}

func (d *Document) embeddedTarget(t pdf.Dict) EmbeddedTarget {
	step := EmbeddedTarget{Page: -1, Annotation: -1}
	r, _ := d.name(t.Get("R"))
	switch r {
	case "P":
		step.Parent = true
	case "C":
		step.Key = textString(d.resolve(t.Get("N")))
		if step.Key == "" {
			if n, ok := d.integer(t.Get("P")); ok {
				step.Page = n
			} else {
				step.PageName = textString(d.resolve(t.Get("P")))
			}
			if n, ok := d.integer(t.Get("A")); ok {
				step.Annotation = n
			} else {
				step.AnnotationName = textString(d.resolve(t.Get("A")))
			}
		}
	}
	return step
}

// ResolveEmbeddedTarget resolves a single child in the current document,
// rejecting absent and ambiguous references.
func (d *Document) ResolveEmbeddedTarget(ctx context.Context, t EmbeddedTarget) (*Attachment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	missing := errors.New("cera: embedded target is missing or ambiguous")
	if t.Parent {
		return nil, missing
	}
	var selected *Attachment
	if t.Key != "" {
		cat, err := d.r.Catalog()
		if err != nil {
			return nil, err
		}
		pairs, err := rawFilePairs(d, d.dict(cat.Get("Names")).Get("EmbeddedFiles"))
		if err != nil {
			return nil, err
		}
		for _, pair := range pairs {
			if textString(pdf.String(pair.key)) != t.Key {
				continue
			}
			if selected != nil {
				return nil, missing
			}
			selected = d.attachment(pair.file, t.Key)
			if selected == nil {
				return nil, missing
			}
		}
	} else {
		if t.PageName != "" {
			dest := d.destination(pdf.String(encodeText(t.PageName)))
			if dest == nil {
				return nil, missing
			}
			t.Page = dest.Page
		}
		if t.Page < 0 || t.Page >= d.NumPages() {
			return nil, missing
		}
		p, err := d.r.Page(t.Page + 1)
		if err != nil {
			return nil, err
		}
		arr, _ := d.resolve(p.Get("Annots")).Array()
		for i, a := range arr {
			if i%256 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			if t.AnnotationName == "" && i != t.Annotation {
				continue
			}
			dict := d.dict(a)
			if typ, _ := d.name(dict.Get("Subtype")); typ != "FileAttachment" {
				continue
			}
			if t.AnnotationName != "" && textString(d.resolve(dict.Get("NM"))) != t.AnnotationName {
				continue
			}
			if selected != nil {
				return nil, missing
			}
			selected = d.attachment(dict.Get("FS"), "")
		}
	}
	if selected == nil {
		return nil, missing
	}
	return selected, ctx.Err()
}
