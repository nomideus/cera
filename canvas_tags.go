package cera

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/timzifer/cera/internal/pdf"
	"github.com/timzifer/cera/internal/pdfedit"
)

// ContentTag names a semantic element. Parent is the index returned by
// Tag on the same canvas, or zero for a child of the document.
type ContentTag struct {
	Role, Language, Alt, Scope string
	Parent                     int
}

func validTag(role, lang, alt string) bool {
	switch role {
	case "Sect", "H1", "H2", "H3", "H4", "H5", "H6", "P", "Span", "Figure", "Formula", "Table", "TR", "TH", "TD", "L", "LI", "Lbl", "LBody", "Link", "Caption", "Code", "Quote":
	default:
		return false
	}
	return len(lang) <= 64 && len(alt) <= 8192 && utf8.ValidString(alt) && !strings.ContainsRune(alt, 0) && strings.Trim(lang, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-") == ""
}

// Tag records reading order on a single canvas of a new blank page.
// A nil paint creates a container, otherwise paint draws one marked span.
// Invalid tags fail Editor.Draw. The canvas must not be nested.
func (c *Canvas) Tag(tag ContentTag, paint func()) int {
	p := tag.Parent
	if c.inTag || len(c.tags) >= 65536 || p < 0 || p > len(c.tags) || p > 0 && c.tags[p-1].Content || !validTag(tag.Role, tag.Language, tag.Alt) ||
		tag.Scope != "" && (tag.Role != "TH" || tag.Scope != "Row" && tag.Scope != "Column" && tag.Scope != "Both") {
		c.tagErr = errors.New("cera: invalid structure tag")
		return 0
	}
	for i, n := p, 0; i > 0; i, n = c.tags[i-1].Parent, n+1 {
		if n >= 32 {
			c.tagErr = errors.New("cera: structure too deep")
			return 0
		}
	}
	c.tags = append(c.tags, pdfedit.Tag{Role: tag.Role, Language: tag.Language, Alt: tag.Alt, Scope: tag.Scope, Parent: p, Content: paint != nil})
	if paint != nil {
		c.cw.op(fmt.Sprintf("/%s <</MCID %d>> BDC", tag.Role, c.nextMark))
		c.nextMark++
		c.inTag = true
		paint()
		c.inTag = false
		c.cw.op("EMC")
	}
	return len(c.tags)
}

// Artifact excludes decorative content such as running headers from logical reading order.
func (c *Canvas) Artifact(paint func()) {
	if c.inTag || paint == nil {
		c.tagErr = errors.New("cera: nested artifact")
		return
	}
	c.inTag = true
	c.cw.op("/Artifact BMC")
	paint()
	c.cw.op("EMC")
	c.inTag = false
}

// TagCorrection changes only the requested attributes of an existing
// indirect structure element. Empty values leave the originals intact.
type TagCorrection struct {
	Element             *StructElem
	Role, Language, Alt string
}

// WriteTagCorrections preserves original MCIDs, parentage and page content.
func (d *Document) WriteTagCorrections(w io.Writer, edits []TagCorrection) (err error) {
	defer recoverPanic(&err)
	tree := d.Structure()
	if tree == nil || tree.Truncated || len(edits) == 0 || len(edits) > 4096 || len(d.Signatures()) > 0 || d.Permissions()&PermModify == 0 {
		return ErrNotPermitted
	}
	e := d.Edit()
	present := map[*StructElem]bool{}
	for el := range tree.All() {
		if el.ref.Num > 0 {
			present[el] = true
		}
	}
	for _, v := range edits {
		el := v.Element
		if !present[el] || !validTag("P", v.Language, v.Alt) || v.Role+v.Language+v.Alt == "" {
			return errors.New("cera: invalid or duplicate tag correction")
		}
		delete(present, el)
		patch := pdfedit.Patch{Ref: el.ref}
		if v.Role != "" {
			if !isParagraph(el.Role) || !isParagraph(v.Role) {
				return errors.New("cera: unsafe structure role change")
			}
			patch.Set = append(patch.Set, pdf.Entry{Key: "S", Val: pdf.Name(v.Role).Object()})
		}
		if v.Language != "" {
			patch.Set = append(patch.Set, pdf.Entry{Key: "Lang", Val: pdf.String(encodeText(v.Language))})
		}
		if v.Alt != "" {
			patch.Set = append(patch.Set, pdf.Entry{Key: "Alt", Val: pdf.String(encodeText(v.Alt))})
		}
		e.tagCorrections = append(e.tagCorrections, patch)
	}
	return e.Save(w)
}
func isParagraph(role string) bool {
	switch role {
	case "H", "H1", "H2", "H3", "H4", "H5", "H6", "P", "Caption", "Quote", "Code":
		return true
	}
	return false
}
