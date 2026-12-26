package pdfedit

import (
	"github.com/timzifer/cera/internal/pdf"
	"github.com/timzifer/cera/internal/pdfwrite"
)

type TaggedDrawing struct {
	Resources pdf.Dict
	Contents  pdf.Object
	Tags      []Tag
}
type Tag struct {
	Role, Language, Alt, Scope string
	Parent                     int // one based, zero for the document
	Content                    bool
}

// Allocate indirect elements first so both directions of the tree and the
// inverse (page, MCID) index point to the same objects.
func (b *builder) canvasTags() (pdf.Object, string) {
	var root, doc pdfwrite.Ref
	var top, nums pdf.Array
	var lang string
	for page, p := range b.doc.Pages {
		if p.Tagged == nil {
			continue
		}
		if root == 0 {
			root = b.w.Alloc()
			doc = b.w.Alloc()
		}
		tags := p.Tagged.Tags
		refs := make([]pdfwrite.Ref, len(tags))
		kids := make([]pdf.Array, len(tags))
		var owners pdf.Array
		for i, t := range tags {
			refs[i] = b.w.Alloc()
			if t.Parent == 0 {
				top = append(top, refs[i].Object())
			} else {
				kids[t.Parent-1] = append(kids[t.Parent-1], refs[i].Object())
			}
		}
		for i, t := range tags {
			parent := doc
			if t.Parent != 0 {
				parent = refs[t.Parent-1]
			}
			child := kids[i].Object()
			if t.Content {
				child = pdf.Integer(int64(len(owners)))
				owners = append(owners, refs[i].Object())
			}
			d := pdf.NewDict(
				pdf.Entry{Key: "Type", Val: pdf.Name("StructElem").Object()}, pdf.Entry{Key: "S", Val: pdf.Name(t.Role).Object()},
				pdf.Entry{Key: "Pg", Val: b.pageRefs[page].Object()}, pdf.Entry{Key: "P", Val: parent.Object()}, pdf.Entry{Key: "K", Val: child})
			if t.Language != "" {
				if lang == "" {
					lang = t.Language
				}
				d = d.With("Lang", pdf.String(textString(t.Language)))
			}
			if t.Alt != "" {
				d = d.With("Alt", pdf.String(textString(t.Alt)))
			}
			if t.Scope != "" {
				d = d.With("A", pdf.NewDict(pdf.Entry{Key: "O", Val: pdf.Name("Table").Object()}, pdf.Entry{Key: "Scope", Val: pdf.Name(t.Scope).Object()}).Object())
			}
			b.w.Set(refs[i], d.Object())
		}
		nums = append(nums, pdf.Integer(int64(page)), owners.Object())
	}
	if root == 0 {
		return pdf.Null, ""
	}
	b.w.Set(doc, pdf.NewDict(pdf.Entry{Key: "Type", Val: pdf.Name("StructElem").Object()}, pdf.Entry{Key: "S", Val: pdf.Name("Document").Object()}, pdf.Entry{Key: "P", Val: root.Object()}, pdf.Entry{Key: "K", Val: top.Object()}).Object())
	b.w.Set(root, pdf.NewDict(pdf.Entry{Key: "Type", Val: pdf.Name("StructTreeRoot").Object()}, pdf.Entry{Key: "K", Val: doc.Object()}, pdf.Entry{Key: "ParentTree", Val: pdf.NewDict(pdf.Entry{Key: "Nums", Val: nums.Object()}).Object()}, pdf.Entry{Key: "ParentTreeNextKey", Val: pdf.Integer(int64(len(b.doc.Pages)))}).Object())
	return root.Object(), lang
}
