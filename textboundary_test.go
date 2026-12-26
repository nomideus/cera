package cera

import (
	"context"
	"errors"
	"testing"
)

func TestFindBoundary(t *testing.T) {
	x := NewTextIndex(indexDoc(t), TextOptions{}, 1)
	parts := [2]BoundaryPassage{{Start: 6, End: 10}, {End: 4}}
	hit, err := x.FindBoundary(t.Context(), 0, parts, "beta beta", SearchOptions{})
	if err != nil || hit == nil || hit.Parts[0].Range.Start != 6 || hit.Parts[1].Range.End != 4 || hit.Parts[0].Quote.Prefix != "" || hit.Parts[1].Quote.Suffix != "" {
		t.Fatal(hit, err)
	}
	for _, tc := range []struct {
		left, right, q string
		want           bool
	}{
		{"十五个", "工作日内", "十五个工作日", true},
		{"cross over-", "night search", "overnight", true},
		{"abc", "def", "abc", false},
		{"abc", "def", "bc de", false},
		{"total", "NET", "total net", true},
		{"abc abc", "abc", "abc abc", true},
	} {
		hit, err := x.FindBoundary(t.Context(), 0, [2]BoundaryPassage{{OCR: tc.left}, {OCR: tc.right}}, tc.q, SearchOptions{WholeWord: tc.q == "bc de"})
		if err != nil || (hit != nil) != tc.want {
			t.Fatalf("%v: %+v %v", tc, hit, err)
		}
		if hit != nil && tc.q == "overnight" && hit.Parts[0].Quote.Exact != "over-" {
			t.Fatal(hit)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := x.FindBoundary(ctx, 0, parts, "beta beta", SearchOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := x.FindBoundary(t.Context(), 2, parts, "beta beta", SearchOptions{}); err == nil {
		t.Fatal("missing next page")
	}
	if _, err := x.FindBoundary(t.Context(), 1, [2]BoundaryPassage{{Start: 1, End: 300}, {OCR: "X"}}, "test", SearchOptions{}); err == nil {
		t.Fatal("invalid offset")
	}
}
