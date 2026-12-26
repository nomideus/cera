package cera

import (
	"bytes"
	"errors"

	"mime"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/timzifer/cera/internal/pdf"
	"github.com/timzifer/cera/internal/pdfedit"
)

// EmbeddedFile describes a new embedded file. Name is a basename, never a path.
// Data is copied on addition. The default relationship is Unspecified.
type EmbeddedFile struct {
	Name, MIME, Description, Relationship string
	Data                                  []byte
}

type packageEdit struct {
	added     []EmbeddedFile
	changed   map[pdf.Ref]*EmbeddedFile // nil means remove the catalogue links
	total     int
	portfolio bool
}

func (e *Editor) checkPackage() error {
	if e.base == nil {
		return nil
	}
	if e.base.Permissions()&PermModify == 0 {
		return ErrNotPermitted
	}
	if e.base.r.FilesLocked() {
		return ErrPassword
	}
	if e.base.signing().signed {
		return ErrSigned
	}
	return nil
}

func (e *Editor) editPackage() *packageEdit {
	if e.packageEdit == nil {
		e.packageEdit = &packageEdit{changed: map[pdf.Ref]*EmbeddedFile{}}
	}
	return e.packageEdit
}

// CreatePortfolio enables a details view with the standard name, size,
// description and modification date columns. Retains existing collections.
func (e *Editor) CreatePortfolio() error {
	if err := e.checkPackage(); err != nil {
		return err
	}
	e.editPackage().portfolio = true
	return nil
}

// AddAttachment writes a named FileSpec and also associates it with the
// document. Use Save or SaveWith to publish the result as a new file.
func (e *Editor) AddAttachment(f EmbeddedFile) error { return e.changeAttachment(nil, &f) }

// ReplaceAttachment replaces the payload of a file specification from the
// edited document. Its name, name tree keys and associations stay valid.
// An empty description, relationship or MIME keeps the existing value.
func (e *Editor) ReplaceAttachment(a *Attachment, f EmbeddedFile) error {
	if a == nil {
		return errors.New("cera: missing attachment")
	}
	if f.Name != "" && f.Name != a.Name {
		return errors.New("cera: attachment replacement cannot rename a file")
	}
	f.Name = a.Name
	if f.MIME == "" {
		f.MIME = a.MIME
	}
	return e.changeAttachment(a, &f)
}

// RemoveAttachment removes a file from the name tree and catalogue /AF. A
// file also in use on a page or structure element must be unlinked first.
// This is not secure redaction of references elsewhere in a PDF.
func (e *Editor) RemoveAttachment(a *Attachment) error {
	if a == nil {
		return errors.New("cera: missing attachment")
	}
	return e.changeAttachment(a, nil)
}

func (e *Editor) changeAttachment(a *Attachment, f *EmbeddedFile) error {
	if err := e.checkPackage(); err != nil {
		return err
	}
	var ref pdf.Ref
	var errRepeated = errors.New("cera: duplicate attachment name or change")
	p := e.packageEdit
	if a != nil {
		r, ok := a.spec.Ref()
		if a.doc != e.base || e.base == nil || !ok {
			return errors.New("cera: expected an indirect file specification from this document")
		}
		ref = r
		if p != nil {
			if _, exists := p.changed[ref]; exists {
				return errRepeated
			}
		}
	}
	if f != nil {
		if f.Name == "" || f.Name == "." || f.Name == ".." || len(f.Name) > 1024 || strings.ContainsAny(f.Name, "/\\:") || strings.IndexFunc(f.Name, unicode.IsControl) >= 0 || !utf8.ValidString(f.Name) || !utf8.ValidString(f.Description) || len(f.Description) > 4096 {
			return errors.New("cera: invalid embedded filename or description")
		}
		if f.MIME != "" {
			typ, _, err := mime.ParseMediaType(f.MIME)
			if err != nil || !strings.Contains(typ, "/") || len(typ) > 127 {
				return errors.New("cera: invalid embedded MIME type")
			}
			f.MIME = typ
		}
		switch f.Relationship {
		case "", "Source", "Data", "Alternative", "Supplement", "EncryptedPayload", "FormData", "Schema", "Unspecified":
		default:
			return errors.New("cera: invalid file relationship")
		}
		if len(f.Data) > 32<<20 || p != nil && p.total+len(f.Data) > 128<<20 {
			return ErrAttachmentTooLarge
		}
		if a == nil {
			if p != nil {
				for _, prev := range p.added {
					if f.Name == prev.Name {
						return errRepeated
					}
				}
			}
			if e.base != nil {
				for _, prev := range e.base.Attachments() {
					if f.Name == prev.Key || f.Name == prev.Name {
						return errRepeated
					}
				}
			}
		}
		f.Data = bytes.Clone(f.Data)
	}
	p = e.editPackage()
	if f != nil {
		p.total += len(f.Data)
	}
	if a != nil {
		p.changed[ref] = f
	} else {
		p.added = append(p.added, *f)
	}
	return nil
}

func addFileObject(doc *pdfedit.Doc, o pdf.Object) pdf.Object {
	doc.Objects = append(doc.Objects, o)
	return pdfedit.NewRef(len(doc.Objects) - 1).Object()
}
func (f EmbeddedFile) entries(doc *pdfedit.Doc, fresh bool) []pdf.Entry {
	params := pdf.NewDict(pdf.Entry{Key: "Size", Val: pdf.Integer(int64(len(f.Data)))})
	stream := []pdf.Entry{{Key: "Type", Val: pdf.Name("EmbeddedFile").Object()}, {Key: "Params", Val: params.Object()}}
	if f.MIME != "" {
		stream = append(stream, pdf.Entry{Key: "Subtype", Val: pdf.Name(f.MIME).Object()})
	}
	s := addFileObject(doc, pdf.NewStream(pdf.NewDict(stream...), f.Data).Object())
	result := []pdf.Entry{{Key: "EF", Val: pdf.NewDict(pdf.Entry{Key: "F", Val: s}, pdf.Entry{Key: "UF", Val: s}).Object()}}
	if fresh {
		name := pdf.String(encodeText(f.Name))
		result = append(result, pdf.Entry{Key: "Type", Val: pdf.Name("Filespec").Object()}, pdf.Entry{Key: "UF", Val: name}, pdf.Entry{Key: "F", Val: name})
		if f.Relationship == "" {
			f.Relationship = "Unspecified"
		}
	}
	if f.Description != "" {
		result = append(result, pdf.Entry{Key: "Desc", Val: pdf.String(encodeText(f.Description))})
	}
	if f.Relationship != "" {
		result = append(result, pdf.Entry{Key: "AFRelationship", Val: pdf.Name(f.Relationship).Object()})
	}
	return result
}

type filePair struct {
	key  []byte
	file pdf.Object
}

// Editing must never silently drop the tail of a malformed, cyclic or
// unusually large tree. In particular do not rebuild it from Attachments(),
// which intentionally deduplicates aliases and skips external specifications.
func rawFilePairs(d *Document, root pdf.Object) ([]filePair, error) {
	if root.IsNull() {
		return nil, nil
	}
	var pairs []filePair
	bad := errors.New("cera: cannot safely edit the embedded file name tree")
	nodes := 0
	var walk func(pdf.Object, int) error
	walk = func(o pdf.Object, depth int) error {
		nodes++
		dic := d.dict(o)
		if depth > 32 || nodes > maxAttachments || dic.IsZero() {
			return bad
		}
		if v := dic.Get("Names"); !v.IsNull() {
			a, ok := d.resolve(v).Array()
			if !ok || len(a)%2 != 0 || len(pairs)+len(a)/2 > maxAttachments {
				return bad
			}
			for i := 0; i < len(a); i += 2 {
				k, ok := d.resolve(a[i]).Str()
				if !ok {
					return bad
				}
				pairs = append(pairs, filePair{k, a[i+1]})
			}
		}
		if v := dic.Get("Kids"); !v.IsNull() {
			a, ok := d.resolve(v).Array()
			if !ok {
				return bad
			}
			for _, kid := range a {
				if err := walk(kid, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(root, 0); err != nil {
		return nil, err
	}
	return pairs, nil
}

func (p *packageEdit) plan(d *Document, doc *pdfedit.Doc) error {
	var cat, names pdf.Dict
	var root pdf.Ref
	var pairs []filePair
	var af pdf.Array
	var err error
	if d != nil {
		if cat, err = d.r.Catalog(); err != nil {
			return err
		}
		var ok bool
		if root, ok = d.r.Trailer().Get("Root").Ref(); !ok {
			return errors.New("cera: missing indirect catalogue")
		}
		names = d.dict(cat.Get("Names"))
		if !cat.Get("Names").IsNull() && names.IsZero() {
			return errors.New("cera: invalid name dictionary")
		}
		if pairs, err = rawFilePairs(d, names.Get("EmbeddedFiles")); err != nil {
			return err
		}
		if !cat.Get("AF").IsNull() {
			if af, ok = d.resolve(cat.Get("AF")).Array(); !ok || len(af) > maxAttachments {
				return errors.New("cera: invalid associated file array")
			}
			af = slices.Clone(af)
		}
	}
	gone := map[pdf.Ref]bool{}
	for r, f := range p.changed {
		if f == nil {
			gone[r] = true
			continue
		}
		doc.Patches = append(doc.Patches, pdfedit.Patch{Ref: r, Set: f.entries(doc, false)})
	}
	if len(gone) > 0 {
		found := map[pdf.Ref]bool{}
		drop := func(o pdf.Object) bool {
			r, ok := o.Ref()
			if ok && gone[r] {
				found[r] = true
				return true
			}
			return false
		}
		pairs = slices.DeleteFunc(pairs, func(v filePair) bool { return drop(v.file) })
		af = slices.DeleteFunc(af, drop)
		if len(found) != len(gone) {
			return errors.New("cera: removal requires a catalogue attachment")
		}
		if err := d.checkFileLinks(gone); err != nil {
			return err
		}
	}
	for _, f := range p.added {
		spec := addFileObject(doc, pdf.NewDict(f.entries(doc, true)...).Object())
		pairs = append(pairs, filePair{encodeText(f.Name), spec})
		af = append(af, spec)
	}
	if len(pairs) > maxAttachments || len(af) > maxAttachments {
		return ErrAttachmentTooLarge
	}
	patch := pdfedit.Patch{Ref: root}
	if len(p.added) > 0 || len(gone) > 0 {
		var entries []pdf.Entry
		for k, v := range names.All() {
			if k != "EmbeddedFiles" {
				entries = append(entries, pdf.Entry{Key: k, Val: v})
			}
		}
		if len(pairs) > 0 {
			slices.SortFunc(pairs, func(a, b filePair) int { return bytes.Compare(a.key, b.key) })
			a := make(pdf.Array, 0, len(pairs)*2)
			for i, pair := range pairs {
				if i > 0 && bytes.Equal(pair.key, pairs[i-1].key) {
					return errors.New("cera: duplicate file tree key")
				}
				a = append(a, pdf.String(pair.key), pair.file)
			}
			tree := addFileObject(doc, pdf.NewDict(pdf.Entry{Key: "Names", Val: a.Object()}).Object())
			entries = append(entries, pdf.Entry{Key: "EmbeddedFiles", Val: tree})
		}
		if len(entries) > 0 {
			patch.Set = append(patch.Set, pdf.Entry{Key: "Names", Val: pdf.NewDict(entries...).Object()})
		} else {
			patch.Del = append(patch.Del, "Names")
		}
		if len(af) > 0 {
			patch.Set = append(patch.Set, pdf.Entry{Key: "AF", Val: af.Object()})
		} else {
			patch.Del = append(patch.Del, "AF")
		}
	}
	if len(gone) > 0 {
		collection := d.dict(cat.Get("Collection"))
		if key, ok := d.resolve(collection.Get("D")).Str(); ok && !slices.ContainsFunc(pairs, func(item filePair) bool { return bytes.Equal(item.key, key) }) {
			var fields []pdf.Entry
			for k, v := range collection.All() {
				if k != "D" {
					fields = append(fields, pdf.Entry{Key: k, Val: v})
				}
			}
			patch.Set = append(patch.Set, pdf.Entry{Key: "Collection", Val: pdf.NewDict(fields...).Object()})
		}
	}
	if p.portfolio && cat.Get("Collection").IsNull() {
		patch.Set = append(patch.Set, pdf.Entry{Key: "Collection", Val: fileCollection()})
	}
	if d == nil {
		doc.Package = patch.Set
	} else {
		doc.Patches = append(doc.Patches, patch)
	}
	return nil
}

func fileCollection() pdf.Object {
	var cols []pdf.Entry
	for i, key := range []pdf.Name{"F", "Size", "Desc", "ModDate"} {
		f := pdf.NewDict(pdf.Entry{Key: "Type", Val: pdf.Name("CollectionField").Object()}, pdf.Entry{Key: "Subtype", Val: key.Object()}, pdf.Entry{Key: "N", Val: pdf.String([]byte(key))}, pdf.Entry{Key: "O", Val: pdf.Integer(int64(i))})
		cols = append(cols, pdf.Entry{Key: key, Val: f.Object()})
	}
	return pdf.NewDict(pdf.Entry{Key: "Type", Val: pdf.Name("Collection").Object()}, pdf.Entry{Key: "Schema", Val: pdf.NewDict(cols...).Object()}, pdf.Entry{Key: "View", Val: pdf.Name("D").Object()}, pdf.Entry{Key: "Sort", Val: pdf.NewDict(pdf.Entry{Key: "S", Val: pdf.Name("F").Object()}).Object()}).Object()
}
