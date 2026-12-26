package cera

import (
	"context"
	"errors"
	"testing"
)

func TestSelectionAcrossPages(t *testing.T) {
	idx := NewTextIndex(indexDoc(t), TextOptions{}, 1)
	a, b := DocPos{0, 6}, DocPos{2, 5}
	for _, reverse := range []bool{false, true} {
		if reverse {
			a, b = b, a
		}
		got := 0
		for item, err := range idx.Selection(t.Context(), a, b, SelectChars, TextFormat{}, 12) {
			if err != nil || item.Page != got || item.Text != []string{"beta", "beta gamma", "gamma"}[got] || item.Quote.Exact != item.Text || len(item.Quads) != 1 {
				t.Fatalf("%+v: %v", item, err)
			}
			got++
		}
		if got != 3 {
			t.Fatal(got)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	count := 0
	for part, err := range idx.Selection(ctx, a, b, SelectChars, TextFormat{}, 12) {
		count++
		if count == 1 {
			if part.Page != 0 || err != nil {
				t.Fatal(part, err)
			}
			cancel()
		} else if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	if count != 2 {
		t.Fatal(count)
	}
	for _, tc := range []struct {
		unit Granularity
		want string
	}{{SelectWords, "alpha"}, {SelectLines, "alpha beta"}, {SelectChars, ""}} {
		got := ""
		for part, err := range idx.Selection(t.Context(), DocPos{0, 1}, DocPos{0, 1}, tc.unit, TextFormat{}, 0) {
			if err != nil {
				t.Fatal(err)
			}
			got += part.Text
		}
		if got != tc.want {
			t.Errorf("got %q want %q", got, tc.want)
		}
	}
}
