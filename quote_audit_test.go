package cera

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestAuditQuotes(t *testing.T) {
	doc, err := Open(buildPDF([]string{"BT /F1 10 Tf 10 50 Td (price 12800 USD alpha beta) Tj ET", "BT /F1 10 Tf 10 50 Td (gamma beta delta) Tj ET"}, "/Resources << /Font << /F1 100 0 R >> >>", helvetica))
	if err != nil {
		t.Fatal(err)
	}
	idx := NewTextIndex(doc, TextOptions{}, 1)
	rows := [][]Quote{{{Exact: "beta"}}, {{Exact: "beta", Prefix: "alpha"}}, {{Exact: "beta gamma"}}, {{Exact: "12300", Prefix: "price", Suffix: "USD"}}, {{Exact: "nothing"}}, {{Exact: "alpha"}, {Exact: "delta"}}, {{Exact: "betagamma"}}}
	m, err := idx.AuditQuotes(t.Context(), rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(m[0]) != 2 || m[1][0].Score != 5 || m[1][0].Regions[0].Page != 0 || len(m[2][0].Regions) != 2 || m[3][0].Changed != 1 || len(m[4]) != 0 || len(m[5][0].Regions) != 2 || len(m[6][0].Regions) != 2 {
		t.Fatal(m)
	}
	for _, j := range []int{2, 3, 5} {
		var words []string
		for _, r := range m[j][0].Regions {
			p, e := idx.Page(t.Context(), r.Page)
			if e != nil {
				t.Fatal(e)
			}
			words = append(words, p.QuoteOf(r.Span, 0).Exact)
		}
		if strings.Join(words, " ") != map[int]string{2: "beta gamma", 3: "12800", 5: "alpha delta"}[j] {
			t.Fatal(words)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := idx.AuditQuotes(ctx, rows); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := idx.AuditQuotes(t.Context(), make([][]Quote, 257)); !errors.Is(err, errQuoteBudget) {
		t.Fatal(err)
	}
}
