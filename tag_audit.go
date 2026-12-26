package cera

import (
	"context"
	"errors"
	"strings"
)

// TagEntry reports structural issues independent of a viewer's language.
// An empty list of issues is not a conformance certificate.
type TagEntry struct {
	Element  *StructElem
	Issues   []string
	Editable bool
}

// AuditTags checks the authored tree in logical order. Tables are checked
// against the owning table rather than accepting an ID anywhere in the file.
func (d *Document) AuditTags(ctx context.Context) ([]TagEntry, error) {
	if d.Permissions()&PermCopy == 0 {
		return nil, ErrNotPermitted
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	t := d.Structure()
	if t == nil {
		return nil, nil
	}
	if t.Truncated {
		return nil, errors.New("cera: incomplete structure tree")
	}
	editable := d.Permissions()&PermModify != 0 && len(d.Signatures()) == 0
	type table struct{ headers int }
	owners := map[*StructElem]*table{}
	var link func(*StructElem, *table) error
	link = func(e *StructElem, parent *table) error {
		if len(owners) >= 200000 {
			return errors.New("cera: too many structure elements to audit")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if e.Role == "Table" {
			parent = &table{}
		}
		if parent != nil && e.Role == "TH" {
			parent.headers++
		}
		owners[e] = parent
		for child := range e.Children() {
			if err := link(child, parent); err != nil {
				return err
			}
		}
		return nil
	}
	for _, e := range t.Elems {
		if err := link(e, nil); err != nil {
			return nil, err
		}
	}
	var out []TagEntry
	heading := 0
	marks := map[[2]int]bool{}
	for e := range t.All() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		x := TagEntry{Element: e, Editable: editable && e.ref.Num > 0}
		issue := func(s string) { x.Issues = append(x.Issues, s) }
		if strings.TrimSpace(e.Lang) == "" {
			issue("language")
		}
		if e.ID != "" && t.ByID(e.ID) != e {
			issue("duplicate-id")
		}
		if len(e.Role) == 2 && e.Role[0] == 'H' && e.Role[1] >= '1' && e.Role[1] <= '6' {
			n := int(e.Role[1] - '0')
			if n > heading+1 {
				issue("heading-gap")
			}
			heading = n
		}
		switch e.Role {
		case "Figure", "Formula":
			if strings.TrimSpace(e.Alt) == "" && strings.TrimSpace(e.ActualText) == "" {
				issue("alternate-text")
			}
		case "Table":
			if owners[e].headers == 0 {
				issue("no-headers")
			}
		case "TH", "TD":
			if owners[e] == nil {
				issue("orphan-cell")
			}
			a := e.Attr()
			if e.Role == "TH" && e.ID == "" && a.Scope == "" {
				issue("header-scope")
			}
			for _, id := range a.Headers {
				h := t.ByID(id)
				if h == nil || h.Role != "TH" || owners[h] != owners[e] {
					issue("invalid-header")
					break
				}
			}
		}
		for _, k := range e.Kids {
			if k.Elem != nil || k.MCID < 0 {
				continue
			}
			key := [2]int{k.Page, k.MCID}
			if marks[key] {
				issue("duplicate-mark")
				break
			}
			marks[key] = true
		}
		out = append(out, x)
	}
	return out, nil
}
