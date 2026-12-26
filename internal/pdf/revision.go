package pdf

import (
	"bytes"
	"errors"
	"slices"
	"strconv"
)

// Remember the actual parsed end of each section. Searching for %%EOF
// throughout the file would also find embedded PDFs and stream contents.
type revisionSection struct{ offset, after int64 }

var errRevisionChain = errors.New("pdf: incomplete or ambiguous revision chain")

// RevisionEnds returns the ends of the linked revisions, oldest first.
// A hybrid cross-reference stream is part of its table. A linearized PDF
// links forward from its first-page section to the main table.
func (d *Document) RevisionEnds(limit int) ([]int64, error) {
	t := d.tab.Load()
	if t.repaired || len(t.sections) == 0 || len(t.sections) >= MaxXrefSections {
		return nil, errRevisionChain
	}
	var ends []int64
	upper := d.src.size()
	for i := 0; i < len(t.sections); i++ {
		section := t.sections[i]
		if i+1 < len(t.sections) && t.sections[i+1].offset > section.offset {
			if i+2 != len(t.sections) {
				return nil, errRevisionChain
			}
			i++
			section.after = t.sections[i].after
		}
		if section.after <= section.offset || section.after >= upper || len(ends) >= limit {
			return nil, errRevisionChain
		}
		b, _ := d.src.window(section.after, startxrefWindow)
		b = b[:min(len(b), startxrefWindow)]
		skip := func() {
			for len(b) > 0 && isSpace(b[0]) {
				b = b[1:]
			}
		}
		start := len(b)
		skip()
		var ok bool
		if b, ok = bytes.CutPrefix(b, []byte("startxref")); !ok || len(b) == 0 || !isSpace(b[0]) {
			return nil, errRevisionChain
		}
		skip()
		digits := 0
		for digits < len(b) && b[digits] >= '0' && b[digits] <= '9' {
			digits++
		}
		n, err := strconv.ParseInt(string(b[:digits]), 10, 64)
		if err != nil || n != section.offset {
			return nil, errRevisionChain
		}
		b = b[digits:]
		skip()
		if b, ok = bytes.CutPrefix(b, []byte("%%EOF")); !ok {
			return nil, errRevisionChain
		}
		for len(b) > 0 && (b[0] == ' ' || b[0] == '\t') {
			b = b[1:]
		}
		b = bytes.TrimPrefix(b, []byte("\r"))
		b = bytes.TrimPrefix(b, []byte("\n"))
		end := section.after + int64(start-len(b))
		if end > upper {
			return nil, errRevisionChain
		}
		if len(ends) == 0 {
			end = d.src.size()
		}
		ends = append(ends, end)
		upper = section.offset
	}
	slices.Reverse(ends)
	return ends, nil
}
