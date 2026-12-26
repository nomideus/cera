package cera

import (
	"context"
	"errors"
	"testing"
)

func TestResolveQuotesAcrossPages(t *testing.T) {
	x := NewTextIndex(indexDoc(t), TextOptions{}, 1)
	for _, tc := range []struct {
		q         Quote
		page      int
		ambiguous bool
	}{
		{Quote{Prefix: "alpha ", Exact: "BETA"}, 0, false},
		{Quote{Exact: "beta", Suffix: " gamma"}, 1, false},
		{Quote{Prefix: "gamma ", Exact: "beta"}, 2, false},
		{Quote{Exact: "beta"}, -1, true},
		{Quote{Exact: "lost"}, -1, false},
		{Quote{Exact: "   "}, -1, false},
	} {
		m, err := x.ResolveQuotes(t.Context(), []Quote{tc.q}, SearchOptions{})
		if err != nil || m.Ambiguous != tc.ambiguous || (tc.page < 0) != (len(m.Ranges) == 0) || tc.page >= 0 && (m.Page != tc.page || len(m.Ranges) != 1) {
			t.Fatalf("%+v: %+v %v", tc.q, m, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := x.ResolveQuotes(ctx, []Quote{{Exact: "beta"}}, SearchOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestResolveQuotesOnOnePage(t *testing.T) {
	doc, err := Open(buildPDF([]string{"BT /F1 10 Tf 10 50 Td (aaa end key end tail) Tj ET"}, "/Resources << /Font << /F1 100 0 R >> >>", helvetica))
	if err != nil {
		t.Fatal(err)
	}
	x := NewTextIndex(doc, TextOptions{}, 2)
	for _, tc := range []struct {
		qs          []Quote
		found, tied bool
	}{
		{[]Quote{{Exact: "aa"}}, false, true},
		{[]Quote{{Exact: "end"}, {Exact: "tail"}}, false, true},
		{[]Quote{{Exact: "end"}, {Exact: "key"}}, true, false},
		{[]Quote{{Exact: "end"}, {Exact: "end"}}, true, false},
		{[]Quote{{Exact: "tail"}, {Exact: "end"}}, false, false},
		{[]Quote{{Exact: "end", Prefix: "key "}, {Exact: "tail"}}, true, false},
		{[]Quote{{Exact: "end"}, {Exact: "tail"}, {Exact: "missing"}}, false, false},
		{[]Quote{{Exact: "aaa"}, {Exact: "aa"}}, false, false},
	} {
		m, err := x.ResolveQuotes(t.Context(), tc.qs, SearchOptions{})
		if err != nil || m.Ambiguous != tc.tied || tc.found != (len(m.Ranges) > 0) {
			t.Fatalf("%v: %+v %v", tc.qs, m, err)
		}
		if tc.found {
			pt, err := x.Page(t.Context(), m.Page)
			if err != nil {
				t.Fatal(err)
			}
			for i, q := range tc.qs {
				if got := pt.TextOf(m.Ranges[i], TextFormat{}); got != q.Exact {
					t.Fatalf("got %q for %v", got, q)
				}
			}
		}
	}
}
