package cera

import (
	"math"
	"slices"
	"testing"
)

func TestMatchFieldTemplate(t *testing.T) {
	field := func(label, kind string, x, y, w, h float64) FieldCandidate {
		return FieldCandidate{Bounds: Rect{x, y, x + w, y + h}, Kind: kind, Label: label}
	}
	a := field("  Date：*", "text", 35, 30, 95, 16)
	b := field("已确认", "checkbox", 30, 85, 12, 12)
	c := field("姓名", "combobox", 35, 130, 96, 22)
	src := []FieldCandidate{a, b, c}
	candidates := []FieldCandidate{
		field("已确认", "checkbox", 34, 82, 13, 13),
		field("姓名", "text", 40, 126, 100, 20),
		field("date", "text", 38, 34, 110, 18),
		field("金额", "text", 35, 30, 95, 16),
	}
	beforeA, beforeB := slices.Clone(src), slices.Clone(candidates)
	got := MatchFieldTemplate(src, candidates)
	if !slices.Equal(got, []int{2, 0, 1}) || !slices.Equal(src, beforeA) || !slices.Equal(candidates, beforeB) {
		t.Fatal(got, src, candidates)
	}
	for _, tc := range []struct {
		name     string
		from, to []FieldCandidate
		want     []int
	}{
		{"empty", src, nil, []int{-1, -1, -1}},
		{"ambiguous", []FieldCandidate{a}, []FieldCandidate{a, field("Date", "text", 36, 31, 95, 16)}, []int{-1}},
		{"duplicate template", []FieldCandidate{a, a}, []FieldCandidate{a}, []int{-1, -1}},
		{"nearer wins", []FieldCandidate{a, field("date", "text", 48, 35, 95, 16)}, []FieldCandidate{a}, []int{0, -1}},
		{"unlabelled", []FieldCandidate{a}, []FieldCandidate{field("", "text", 36, 29, 96, 17)}, []int{0}},
		{"prefer label", []FieldCandidate{a}, []FieldCandidate{field("", "text", 35, 30, 95, 16), field("date", "text", 36, 30, 95, 16)}, []int{1}},
		{"reject", []FieldCandidate{a}, []FieldCandidate{
			field("Date", "text", 35, 78, 95, 16),
			field("Name", "text", 35, 30, 95, 16),
			field("Date", "checkbox", 35, 30, 95, 16),
			field("Date", "text", 35, 30, 14, 16),
			field("Date", "text", math.NaN(), 30, 95, 16),
		}, []int{-1}},
		{"bounded", src, append(slices.Clone(candidates), make([]FieldCandidate, 253)...), []int{-1, -1, -1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := MatchFieldTemplate(tc.from, tc.to); !slices.Equal(got, tc.want) {
				t.Fatal(got)
			}
		})
	}
}
