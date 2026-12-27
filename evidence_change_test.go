package cera

import (
	"context"
	"strings"
	"testing"
)

func TestCompareEvidence(t *testing.T) {
	base := []EvidencePart{{Text: "报价 ￥１,２００.10 30天 13%"}}
	for _, tc := range []struct {
		part        []EvidencePart
		kind, delta string
	}{
		{base, "unchanged", "0.00"},
		{[]EvidencePart{{Page: 3, Text: base[0].Text}}, "moved", "0.00"},
		{[]EvidencePart{{Text: "价格 ¥1,200.10 30天 13%"}}, "text", "0.00"},
		{[]EvidencePart{{Text: "报价 ¥1,500.11 45天 12%"}}, "number", "300.01"},
		{[]EvidencePart{{Text: "报价 $1,500.11 45天 12%"}}, "number", ""},
		{[]EvidencePart{{Text: "含运费 5元 价格 ¥1,200.10 30天 13%"}}, "number", ""},
		{nil, "missing", ""}, {[]EvidencePart{{}}, "unreadable", ""},
	} {
		got, err := CompareEvidence(t.Context(), base, tc.part)
		if err != nil || got.Kind != tc.kind || len(got.Values) > 0 && got.Values[0].Delta != tc.delta {
			t.Fatalf("%+v %v", got, err)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := CompareEvidence(ctx, base, base); err == nil {
		t.Fatal("cancellation")
	}
	if _, err := CompareEvidence(t.Context(), base, []EvidencePart{{Text: strings.Repeat("5 ", 257)}}); err == nil {
		t.Fatal("limit")
	}
}

func TestCompareEvidenceUnits(t *testing.T) {
	for _, tc := range [][3]string{{"10 kg", "12 m", ""}, {"USD 10", "EUR 12", ""}, {"USD 10", "USD 12", "2"}, {"10 kg", "12kg", "2"}, {"10 mm", "12 ft", ""}, {"10 CNY/kg", "15 CNY/m", ""}} {
		cmp, err := CompareEvidence(t.Context(), []EvidencePart{{Text: tc[0]}}, []EvidencePart{{Text: tc[1]}})
		if err != nil || len(cmp.Values) != 1 || cmp.Values[0].Delta != tc[2] {
			t.Fatal(tc, cmp, err)
		}
	}
}
