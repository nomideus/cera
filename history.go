package cera

import (
	"context"
	"errors"
	"time"

	"github.com/timzifer/cera/internal/pdf"
)

// SigningEvent is metadata at the time the signature was added.
// Neither its signer name nor its date establishes trust.
type SigningEvent struct {
	Field, Signer string
	Time          time.Time
}

// Revision describes an incremental file version. Signatures are the
// signature fields newly present in this revision. Use Signature.Verify on
// the current document to assess integrity and trust separately.
type Revision struct {
	Bytes             int64
	Pages             int
	Changes           Changes
	Signatures        []string
	Events            []SigningEvent
	ValidationChanged bool
}

// History follows the parsed cross-reference chain and compares adjacent
// snapshots. It never returns prior field values or document bytes.
// These summaries classify supported changes, not every object edit.
func (d *Document) History(ctx context.Context) (out []Revision, err error) {
	defer recoverPanic(&err)
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	ends, err := d.r.RevisionEnds(128)
	if err != nil {
		return nil, err
	}
	var prev *Document
	var prior int64
	budget := 200_000
	for i, end := range ends {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		current := d
		if i+1 < len(ends) {
			r, e := d.r.Revision(end)
			if e != nil {
				return nil, e
			}
			if r.Repaired() {
				return nil, errors.New("cera: invalid historical cross-reference section")
			}
			current = newDocument(r)
		}
		if current.Permissions()&PermCopy == 0 {
			return nil, ErrNotPermitted
		}
		item := Revision{Bytes: end, Pages: current.NumPages()}
		budget -= item.Pages
		if budget < 0 {
			return nil, errors.New("cera: revision page budget exceeded")
		}
		for _, sig := range current.Signatures() {
			if sig.end > prior && sig.end <= end {
				item.Signatures = append(item.Signatures, sig.Field.Name)
				item.Events = append(item.Events, SigningEvent{Field: sig.Field.Name, Signer: sig.Signer, Time: sig.Time})
			}
		}
		if prev != nil {
			item.Changes = current.changesSince(prev, func() bool { return ctx.Err() != nil })
			a, ea := prev.r.Catalog()
			b, eb := current.r.Catalog()
			if ea != nil || eb != nil {
				return nil, errors.Join(ea, eb)
			}
			cmp := objectCompare{a: prev, b: current, seen: map[[2]pdf.Ref]bool{}, left: maxCompareNodes}
			item.ValidationChanged = !cmp.same(a.Get("DSS"), b.Get("DSS"))
		}
		out = append(out, item)
		prev, prior = current, end
	}
	return out, ctx.Err()
}
