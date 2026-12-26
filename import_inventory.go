package cera

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/timzifer/cera/internal/pdf"
	"github.com/timzifer/cera/internal/pdfedit"
)

// ImportInventory describes the resources that can collide during ImportPagesWith.
// No field values, actions or content streams are returned. Page indices are
// zero based and refer to the source document. Duplicate pages occur once.
type ImportInventory struct {
	FieldRoots, Bookmarks, Destinations []string
	WidgetPages, TaggedPages            []int
	OmittedBookmarks                    int
	SuspectTags                         bool
}

// InspectImport reports only names whose destinations or widgets are among
// pages. Field collisions are checked at the same root level as the writer.
func (d *Document) InspectImport(ctx context.Context, pages []int) (out ImportInventory, err error) {
	defer recoverPanic(&err)
	if err = ctx.Err(); err != nil {
		return out, err
	}
	if !pdfedit.MayAssemble(d.r) || d.Permissions()&PermCopy == 0 {
		return out, ErrNotPermitted
	}
	selected := make(map[int]bool)
	for _, i := range pages {
		if i < 0 || i >= d.NumPages() {
			return out, errors.New("cera: import page out of range")
		}
		selected[i] = true
	}
	if len(selected) == 0 {
		return out, nil
	}
	budget := 8 << 20
	add := func(names *[]string, name string) error {
		budget -= len(name) + 16
		if budget < 0 {
			return errors.New("cera: import inventory too large")
		}
		*names = append(*names, name)
		return nil
	}
	if form := d.Form(); form != nil {
		roots := make(map[string]bool)
		widgets := make(map[int]bool)
		for _, f := range form.Fields {
			if err = ctx.Err(); err != nil {
				return out, err
			}
			if f.Type == FieldSignature {
				continue
			}
			for _, w := range f.Widgets {
				if !selected[w.Page] {
					continue
				}
				widgets[w.Page] = true
				root, _, _ := strings.Cut(f.Name, ".")
				if !roots[root] {
					if err = add(&out.FieldRoots, root); err != nil {
						return out, err
					}
					roots[root] = true
				}
			}
		}
		for i := range widgets {
			out.WidgetPages = append(out.WidgetPages, i)
		}
		slices.Sort(out.WidgetPages)
	}
	if tree := d.Structure(); tree != nil {
		out.SuspectTags = tree.Truncated || tree.Suspects
		for i := range selected {
			if err = ctx.Err(); err != nil {
				return out, err
			}
			if len(tree.OnPage(i)) != 0 {
				out.TaggedPages = append(out.TaggedPages, i)
			}
		}
		slices.Sort(out.TaggedPages)
	}
	var walk func([]OutlineItem) error
	walk = func(items []OutlineItem) error {
		for _, it := range items {
			if err := ctx.Err(); err != nil {
				return err
			}
			if t := it.Target; t != nil && !t.External && t.Page >= 0 {
				if selected[t.Page] {
					if err := add(&out.Bookmarks, it.Title); err != nil {
						return err
					}
				} else {
					out.OmittedBookmarks++
				}
			}
			if err := walk(it.Children); err != nil {
				return err
			}
		}
		return nil
	}
	if err = walk(d.Outline()); err != nil {
		return out, err
	}
	err = pdfedit.VisitImportNames(ctx, d.r, func(k []byte, ref pdf.Ref) error {
		if selected[d.pageIndex(ref)] {
			return add(&out.Destinations, decodeTextString(k))
		}
		return nil
	})
	slices.Sort(out.Destinations)
	slices.Sort(out.FieldRoots)
	return out, err
}
