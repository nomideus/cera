package cera

import (
	"bytes"
	"context"
	"slices"
	"testing"
)

func reviewBranch(t *testing.T, root string) (*Document, ReviewSnapshot) {
	t.Helper()
	e := editOpen(t, plainDoc(0)).Edit()
	if root != "" {
		if _, err := e.AddAnnotation(0, NewAnnotation{Subtype: "Text", Name: "root", Contents: root, Markup: Markup{Bounds: Rect{1, 1, 22, 22}}}); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := e.Save(&out); err != nil {
		t.Fatal(err)
	}
	d := editOpen(t, out.Bytes())
	s, err := d.ReviewSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return d, s
}
func TestReviewBranches(t *testing.T) {
	ctx := t.Context()
	doc, base := reviewBranch(t, "original")
	_, left := reviewBranch(t, "modified")
	_, right := reviewBranch(t, "other")
	rows, err := MergeReviewSnapshots(ctx, base, left, right)
	if err != nil || len(rows) != 1 || !rows[0].Conflict || rows[0].Pick != ReviewPending {
		t.Fatal(err, rows)
	}
	if _, err := ResolveReview(rows, []ReviewPick{ReviewPending}); err == nil {
		t.Fatal("pending accepted")
	}
	items, err := ResolveReview(rows, []ReviewPick{ReviewLeft})
	if err != nil {
		t.Fatal(err)
	}
	e := doc.Edit()
	if changed, err := e.ReconcileReviews(ctx, items); !changed || err != nil {
		t.Fatal(changed, err)
	}
	var b bytes.Buffer
	if err = e.Save(&b); err != nil {
		t.Fatal(err)
	}
	updated := editOpen(t, b.Bytes())
	if changed, err := updated.Edit().ReconcileReviews(ctx, items); changed || err != nil {
		t.Fatal(changed, err)
	}
	_, missing := reviewBranch(t, "")
	rows, err = MergeReviewSnapshots(ctx, base, base, missing)
	if err != nil || !rows[0].Missing[1] || rows[0].Pick != ReviewPending {
		t.Fatal(rows, err)
	}
	b.Reset()
	if err = base.WriteReviewDelta(ctx, &b, missing, []ReviewID{{0, "root"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = updated.ReadReviewDelta(ctx, bytes.NewReader(b.Bytes())); err == nil {
		t.Fatal("wrong base accepted")
	}
	deleted, err := doc.ReadReviewDelta(ctx, &b)
	if err != nil {
		t.Fatal(err)
	}
	rows, err = MergeReviewSnapshots(ctx, base, base, deleted)
	if err != nil || rows[0].Pick != ReviewDelete || !rows[0].Deleted[1] {
		t.Fatal(rows, err)
	}
	rows, err = MergeReviewSnapshots(ctx, base, left, deleted)
	if err != nil || !rows[0].Conflict {
		t.Fatal(rows, err)
	}
	partial := ReviewSnapshot{Body: base.Body, Partial: true}
	rows, err = MergeReviewSnapshots(ctx, base, base, partial)
	if err != nil || rows[0].Pick != ReviewBase || rows[0].Missing[1] {
		t.Fatal(rows, err)
	}
	cc, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := doc.ReviewSnapshot(cc); err == nil {
		t.Fatal("canceled")
	}
}
func TestReviewThreadDelta(t *testing.T) {
	doc, base := reviewBranch(t, "original")
	ctx := t.Context()
	child := func(name, state string) ReviewSnapshot {
		a := base
		a.Items = slices.Clone(base.Items)
		a.Items = append(a.Items, ReviewItem{Page: 0, Parent: "root", Mark: NewAnnotation{Name: name, Subtype: "Text", Contents: name, Markup: Markup{Bounds: Rect{10, 10, 32, 32}, State: state, StateModel: "Review"}}})
		return a
	}
	l, r := child("one", "Completed"), child("two", "Rejected")
	var out bytes.Buffer
	if err := base.WriteReviewDelta(ctx, &out, l, nil); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out.Bytes(), []byte("original")) {
		t.Fatal("unchanged ancestor exported")
	}
	reconstructed, err := doc.ReadReviewDelta(ctx, &out)
	if err != nil {
		t.Fatal(err)
	}
	if len(reconstructed.Items) != 2 || reconstructed.Items[1].Parent != "root" {
		t.Fatal(reconstructed)
	}
	rows, err := MergeReviewSnapshots(ctx, base, reconstructed, base)
	if err != nil || !rows[0].Resolved || rows[1].Pick != ReviewLeft {
		t.Fatal(rows, err)
	}
	rows, err = MergeReviewSnapshots(ctx, base, l, r)
	if err != nil || rows[0].Resolved || !rows[1].Conflict || !rows[2].Conflict {
		t.Fatal(rows, err)
	}
	if _, err = ResolveReview(rows, []ReviewPick{ReviewDelete, ReviewLeft, ReviewDelete}); err == nil {
		t.Fatal("orphan accepted")
	}
}

func TestReviewStateHistoryAndReorderedPopup(t *testing.T) {
	doc, base := reviewBranch(t, "original")
	ctx := t.Context()
	next := base
	next.Items = slices.Clone(base.Items)
	if p := base.Items[0].Mark.Popup; p != nil {
		moved := *p
		moved.Index++
		next.Items[0].Mark.Popup = &moved
		if !base.Items[0].Equivalent(next.Items[0]) {
			t.Fatal("popup index appeared as a change")
		}
	}
	reply := func(name, state string) ReviewItem {
		return ReviewItem{Parent: "root", Mark: NewAnnotation{Name: name, Subtype: "Text", Contents: name, Markup: Markup{Bounds: Rect{10, 10, 26, 26}, State: state, StateModel: "Review"}}}
	}
	base.Items = append(base.Items, reply("earlier", "Accepted"))
	next.Items = append(next.Items, base.Items[1], reply("fixed", "Completed"))
	rows, err := MergeReviewSnapshots(ctx, base, next, base)
	if err != nil || len(rows) != 3 || !rows[0].Resolved || rows[2].Conflict {
		t.Fatal(rows, err)
	}
	var delta bytes.Buffer
	if err := base.WriteReviewDelta(ctx, &delta, next, nil); err != nil {
		t.Fatal(err)
	}
	invalid := bytes.Replace(delta.Bytes(), []byte(`"Parent":"root"`), []byte(`"Parent":"unknown"`), 1)
	if _, err := doc.ReadReviewDelta(ctx, bytes.NewReader(invalid)); err == nil {
		t.Fatal("orphan accepted")
	}
	if _, err := doc.ReadReviewDelta(ctx, bytes.NewReader(append(delta.Bytes(), []byte("{}")...))); err == nil {
		t.Fatal("trailing data accepted")
	}
}

func TestReviewNestedResourceChange(t *testing.T) {
	makeSnapshot := func(line string) ReviewSnapshot {
		e := NewEditor()
		if err := e.AddPage(0, 200, 200); err != nil {
			t.Fatal(err)
		}
		font, err := StandardFont("Helvetica")
		if err != nil {
			t.Fatal(err)
		}
		if err = e.Draw(0, true, func(c *Canvas) { c.DrawText(line, 10, 100, font, 12, nil) }); err != nil {
			t.Fatal(err)
		}
		var data bytes.Buffer
		if err = e.Save(&data); err != nil {
			t.Fatal(err)
		}
		doc := editOpen(t, data.Bytes())
		snap, err := doc.ReviewSnapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return snap
	}
	base := makeSnapshot("old")
	changed := makeSnapshot("new")
	if _, err := MergeReviewSnapshots(t.Context(), base, base, changed); err == nil {
		t.Fatal("changed form XObject accepted as identical edition")
	}
}
