package cera

import (
	"context"
	"errors"
)

// OpenRevision opens the immutable document at the zero-based position in
// History, oldest first. The caller must keep the original input available.
// No arbitrary byte offset or repaired cross-reference chain is accepted.
// Both the live and selected documents must permit copying. Separate page
// and image identities keep the live version's appearances out of this view.
func (d *Document) OpenRevision(ctx context.Context, index int) (snapshot *Document, err error) {
	defer recoverPanic(&err)
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if d.Permissions()&PermCopy == 0 {
		return nil, ErrNotPermitted
	}
	ends, err := d.r.RevisionEnds(128)
	if err != nil {
		return nil, err
	}
	if index < 0 || index >= len(ends) {
		return nil, errors.New("cera: revision out of range")
	}
	r, err := d.r.Revision(ends[index])
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if r.Repaired() {
		return nil, errors.New("cera: invalid historical cross-reference section")
	}
	snap := newDocument(r)
	if snap.Permissions()&PermCopy == 0 {
		return nil, ErrNotPermitted
	}
	if n := snap.NumPages(); n < 1 || n > 200_000 {
		return nil, errors.New("cera: invalid revision page count")
	}
	snap.fontProvider = d.fontProvider
	snap.naiveCMYK, snap.ignoreIntent = d.naiveCMYK, d.ignoreIntent
	snap.devCMYK = d.devCMYK
	snap.imgs, snap.sharedCache = d.imgs, true
	snap.dropWithCache()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return snap, nil
}
