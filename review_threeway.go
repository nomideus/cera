package cera

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

type ReviewPick uint8

const (
	ReviewPending ReviewPick = iota
	ReviewBase
	ReviewLeft
	ReviewRight
	ReviewDelete
)

// ReviewDifference is a proposal for one portable annotation. Missing
// refers to an absent annotation in a full PDF snapshot. Only Deleted
// identifies an explicit deletion marker from a verified delta.
type ReviewDifference struct {
	ID                        ReviewID
	Base, Left, Right         *ReviewItem
	Changed, Missing, Deleted [2]bool
	Pick                      ReviewPick
	Conflict, Resolved        bool
}

// MergeReviewSnapshots compares two branches sharing one ancestor. It
// refuses different page contents/coordinates; editions with inserted or
// moved pages must be aligned separately before merging.
func MergeReviewSnapshots(ctx context.Context, base, left, right ReviewSnapshot) ([]ReviewDifference, error) {
	if base.Body == "" || base.Partial || left.Body != base.Body || right.Body != base.Body {
		return nil, errors.New("cera: review editions differ; align page contents first")
	}
	var index [3]map[ReviewID]*ReviewItem
	var gone [2]map[ReviewID]bool
	var ids []ReviewID
	seen := map[ReviewID]bool{}
	for i, s := range []ReviewSnapshot{base, left, right} {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, err := orderReview(s.Items); err != nil {
			return nil, err
		}
		m, err := reviewMap(s.Items)
		if err != nil {
			return nil, err
		}
		index[i] = m
		for _, item := range s.Items {
			key := item.ReviewID()
			if !seen[key] {
				ids = append(ids, key)
				seen[key] = true
			}
		}
		if i > 0 {
			gone[i-1] = map[ReviewID]bool{}
			for _, id := range s.Deleted {
				if index[0][id] == nil || m[id] != nil || gone[i-1][id] {
					return nil, errors.New("cera: invalid deletion")
				}
				gone[i-1][id] = true
			}
		}
	}
	if len(ids) > maxReviewItems {
		return nil, errors.New("cera: too many annotation identities")
	}
	result := make([]ReviewDifference, len(ids))
	// Status replies may have different /NM values and still conflict on
	// the same parent. Non-state replies remain independent.
	type stateSet struct {
		existing, left, right string
		rows                  []int
	}
	states := map[ReviewID]*stateSet{}
	parents := map[ReviewID]int{}
	for i, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		parents[id] = i
		r := ReviewDifference{ID: id, Base: index[0][id], Left: index[1][id], Right: index[2][id]}
		for j, entry := range []**ReviewItem{&r.Left, &r.Right} {
			if *entry == nil && r.Base != nil {
				if gone[j][id] {
					r.Deleted[j] = true
				} else if [2]bool{left.Partial, right.Partial}[j] {
					*entry = r.Base
				} else {
					r.Missing[j] = true
				}
			}
		}
		l, rgt := reviewEqual(r.Base, r.Left), reviewEqual(r.Base, r.Right)
		r.Changed = [2]bool{!l, !rgt}
		switch {
		case r.Missing[0] || r.Missing[1]:
			r.Conflict = !l && !rgt && !reviewEqual(r.Left, r.Right)
		case l && rgt:
			r.Pick = ReviewBase
		case l:
			r.Pick = ReviewRight
		case rgt || reviewEqual(r.Left, r.Right):
			r.Pick = ReviewLeft
		default:
			r.Conflict = true
		}
		if r.Pick == ReviewLeft && r.Left == nil || r.Pick == ReviewRight && r.Right == nil {
			r.Pick = ReviewDelete
		}
		result[i] = r
		for side, a := range []*ReviewItem{r.Left, r.Right} {
			if a == nil || a.Parent == "" || a.Group || a.Mark.State == "" || r.Pick == ReviewDelete {
				continue
			}
			key := ReviewID{a.Page, a.Parent}
			st := states[key]
			if st == nil {
				st = &stateSet{}
				states[key] = st
			}
			if r.Pick == ReviewBase {
				st.existing = a.Mark.State
				continue
			}
			if !r.Changed[side] {
				continue
			}
			if side == 0 {
				st.left = a.Mark.State
			} else {
				st.right = a.Mark.State
			}
			st.rows = append(st.rows, i)
		}
	}
	for key, s := range states {
		disputed := s.left != "" && s.right != "" && s.left != s.right
		state := s.left
		if state == "" {
			state = s.right
		}
		if state == "" {
			state = s.existing
		}
		if i, ok := parents[key]; ok {
			result[i].Resolved = state == "Completed" && !disputed && result[i].Pick != ReviewDelete && result[i].Pick != ReviewPending
		}
		for _, j := range s.rows {
			if disputed {
				result[j].Pick = ReviewPending
				result[j].Conflict = true
			}
			if result[j].Pick == ReviewPending {
				if i, ok := parents[key]; ok {
					result[i].Resolved = false
				}
			}
		}
	}
	for i, r := range result {
		for _, a := range []*ReviewItem{r.Left, r.Right} {
			if a == nil || a.Parent == "" {
				continue
			}
			j, ok := parents[ReviewID{a.Page, a.Parent}]
			if ok && result[j].Pick == ReviewDelete && r.Pick != ReviewDelete {
				result[j].Pick = ReviewPending
				result[j].Conflict = true
				result[i].Pick = ReviewPending
				result[i].Conflict = true
			}
		}
	}
	return result, ctx.Err()
}

// ResolveReview validates all choices as a single reply graph before the
// editor changes anything. A missing source is never an implicit deletion.
func ResolveReview(rows []ReviewDifference, picks []ReviewPick) ([]ReviewItem, error) {
	if len(rows) != len(picks) || len(rows) > maxReviewItems {
		return nil, errors.New("cera: incomplete review decisions")
	}
	var items []ReviewItem
	for i, r := range rows {
		var item *ReviewItem
		switch picks[i] {
		case ReviewBase:
			item = r.Base
		case ReviewLeft:
			item = r.Left
		case ReviewRight:
			item = r.Right
		case ReviewDelete:
			continue
		}
		if item == nil || item.ReviewID() != r.ID {
			return nil, fmt.Errorf("cera: choose a version or explicit removal for review %d", i+1)
		}
		items = append(items, *item)
	}
	return orderReview(items)
}

// ReconcileReviews edits only changed portable marks and keeps the
// editor's original object identity and page-local reply relationships.
// Returns false for an idempotent import. Use on a fresh editor.
func (e *Editor) ReconcileReviews(ctx context.Context, want []ReviewItem) (bool, error) {
	if e.base == nil || e.annotated() {
		return false, errors.New("cera: a fresh review editor is required")
	}
	if e.base.Permissions()&(PermModify|PermAnnotate) == 0 {
		return false, ErrNotPermitted
	}
	existing, err := e.base.ReviewItems(ctx)
	if err != nil {
		return false, err
	}
	old, err := reviewMap(existing)
	if err != nil {
		return false, err
	}
	next, err := reviewMap(want)
	if err != nil {
		return false, err
	}
	ordered, err := orderReview(want)
	if err != nil {
		return false, err
	}
	locked := func(r *ReviewItem) bool { return r.Mark.Flags&(AnnotReadOnly|AnnotLocked|AnnotLockedContents) != 0 }
	index := map[ReviewID]int{}
	removed := map[int]map[int]bool{}
	for _, r := range existing {
		id := r.ReviewID()
		index[id] = r.Index
		if !reviewEqual(old[id], next[id]) && locked(&r) {
			return false, errors.New("cera: locked review item")
		}
		if next[id] == nil {
			if removed[r.Page] == nil {
				removed[r.Page] = map[int]bool{}
			}
			removed[r.Page][r.Index] = true
		}
	}
	// RemoveAnnotation also removes replies. Refuse hidden or unsupported
	// dependants outside the visible review snapshot.
	for n, indices := range removed {
		page, err := e.base.Page(n)
		if err != nil {
			return false, err
		}
		for _, a := range page.Annotations() {
			if a.Markup != nil && a.Markup.Reply != nil && indices[a.Markup.Reply.To] && !indices[a.Index] {
				return false, errors.New("cera: retained or hidden reply depends on removed annotation")
			}
		}
	}
	changed := false
	for _, r := range ordered {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		id := r.ReviewID()
		src := old[id]
		if reviewEqual(src, &r) {
			continue
		}
		p, err := e.base.Page(r.Page)
		if err != nil {
			return false, err
		}
		if err := p.ValidateReview(r); err != nil {
			return false, err
		}
		a := r.Mark
		a.Reply = nil
		if r.Parent != "" {
			if original := old[ReviewID{r.Page, r.Parent}]; original != nil && locked(original) {
				return false, errors.New("cera: locked review parent")
			}
			parent, ok := index[ReviewID{r.Page, r.Parent}]
			if !ok {
				return false, errors.New("cera: missing review parent")
			}
			a.Reply = &Reply{To: parent, Group: r.Group}
		}
		if src != nil {
			err = e.SetAnnotation(r.Page, src.Index, a)
		} else {
			index[id], err = e.AddAnnotation(r.Page, a)
		}
		if err != nil {
			return false, err
		}
		changed = true
	}
	for _, r := range slices.Backward(existing) {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if next[r.ReviewID()] == nil {
			if err := e.RemoveAnnotation(r.Page, r.Index); err != nil {
				return false, err
			}
			changed = true
		}
	}
	return changed, ctx.Err()
}
