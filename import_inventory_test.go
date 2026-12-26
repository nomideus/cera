package cera

import (
	"context"
	"slices"
	"testing"
)

func TestInspectImport(t *testing.T) {
	doc := editOpen(t, mergeOther())
	inv, err := doc.InspectImport(t.Context(), []int{0, 0})
	if err != nil || !slices.Equal(inv.Destinations, []string{"legacy", "shared"}) || !slices.Equal(inv.Bookmarks, []string{"Chapter"}) || inv.OmittedBookmarks < 2 {
		t.Fatal(inv, err)
	}
	inv, err = editOpen(t, fieldsFile(true)).InspectImport(t.Context(), []int{0, 0})
	if err != nil || len(inv.FieldRoots) == 0 || !slices.Equal(inv.WidgetPages, []int{0}) {
		t.Fatal(inv, err)
	}
	if _, err = doc.InspectImport(t.Context(), []int{3}); err == nil {
		t.Fatal("invalid page accepted")
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err = doc.InspectImport(ctx, []int{1}); err != context.Canceled {
		t.Fatal(err)
	}
}
