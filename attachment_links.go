package cera

import (
	"context"
	"errors"

	"github.com/timzifer/cera/internal/pdf"
)

// FileAssociation is an explicit PDF association. Page is zero based (-1 for
// document-wide or unlocated structure entries). Annotation is the index in
// /Annots for a FileAttachment, -1 otherwise.
type FileAssociation struct {
	File             *Attachment
	Scope, Label     string
	Page, Annotation int
}

// SameFile compares specifications, not names or stream hashes. A page and
// the catalog can both point to the same file.
func (a *Attachment) SameFile(b *Attachment) bool {
	if a == nil || b == nil || a.doc != b.doc {
		return false
	}
	x, ok := a.spec.Ref()
	y, other := b.spec.Ref()
	return a == b || ok && other && x == y
}

// AssociatedFiles finds catalogue, page, annotation and structure associations
// without following external links. Limits also apply to malformed cyclic trees.
func (d *Document) AssociatedFiles(ctx context.Context) (out []FileAssociation, err error) {
	defer func() {
		if recover() != nil {
			out, err = nil, errors.New("cera: invalid associated files")
		}
	}()
	cat, err := d.r.Catalog()
	if err != nil {
		return nil, err
	}
	limit := errors.New("cera: associated file traversal limit reached")
	budget := 200000
	charge := func() error {
		budget--
		if budget < 0 {
			return limit
		}
		return ctx.Err()
	}
	add := func(o pdf.Object, scope, label string, page, index int) error {
		if err := charge(); err != nil {
			return err
		}
		if a := d.attachment(o, ""); a != nil {
			if len(out) >= maxAttachments {
				return limit
			}
			out = append(out, FileAssociation{a, scope, label, page, index})
		}
		return nil
	}
	read := func(dict pdf.Dict, scope, label string, page int) error {
		files, _ := d.resolve(dict.Get("AF")).Array()
		for _, v := range files {
			if err := add(v, scope, label, page, -1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := read(cat, "document", "", -1); err != nil {
		return nil, err
	}
	for i := range d.NumPages() {
		if err := charge(); err != nil {
			return nil, err
		}
		p, err := d.r.Page(i + 1)
		if err != nil {
			return nil, err
		}
		if err := read(p, "page", "", i); err != nil {
			return nil, err
		}
		arr, _ := d.resolve(p.Get("Annots")).Array()
		for j, v := range arr {
			if err := charge(); err != nil {
				return nil, err
			}
			ann := d.dict(v)
			if err := read(ann, "annotation", "", i); err != nil {
				return nil, err
			}
			if kind, _ := d.name(ann.Get("Subtype")); kind == "FileAttachment" {
				if err := add(ann.Get("FS"), "annotation", textString(d.resolve(ann.Get("NM"))), i, j); err != nil {
					return nil, err
				}
			}
		}
	}
	visited := map[pdf.Ref]bool{}
	var walk func(pdf.Object, int, int) error
	walk = func(o pdf.Object, page, depth int) error {
		if depth > 128 {
			return limit
		}
		if err := charge(); err != nil {
			return err
		}
		if ref, ok := o.Ref(); ok {
			if visited[ref] {
				return nil
			}
			visited[ref] = true
		}
		v := d.resolve(o)
		if arr, ok := v.Array(); ok {
			for _, kid := range arr {
				if err := walk(kid, page, depth+1); err != nil {
					return err
				}
			}
			return nil
		}
		dict, ok := v.Dict()
		if !ok {
			return nil
		}
		if pg, ok := dict.Get("Pg").Ref(); ok {
			page = d.pageIndex(pg)
		}
		if !dict.Get("AF").IsNull() {
			title := textString(d.resolve(dict.Get("T")))
			if title == "" {
				n, _ := d.name(dict.Get("S"))
				title = string(n)
			}
			if err := read(dict, "structure", title, page); err != nil {
				return err
			}
		}
		if k := dict.Get("K"); !k.IsNull() {
			return walk(k, page, depth+1)
		}
		return nil
	}
	if err := walk(cat.Get("StructTreeRoot"), -1, 0); err != nil {
		return nil, err
	}
	return out, ctx.Err()
}

func (d *Document) checkFileLinks(gone map[pdf.Ref]bool) error {
	a, err := d.AssociatedFiles(context.Background())
	if err != nil {
		return err
	}
	for _, link := range a {
		if ref, ok := link.File.spec.Ref(); ok && gone[ref] && link.Scope != "document" {
			return errors.New("cera: attachment still referenced from a page or structure")
		}
	}
	return nil
}
