package cera

import (
	"math"
	"strings"
	"unicode"
)

// MatchFieldTemplate aligns a template with suggestions from a single page.
// Both inputs must use the same displayed point space. Result i is the
// candidate index for template[i], or -1 when the pairing is uncertain.
// Only mutual, unambiguous matches are returned. A page with more than
// 256 items on either side produces no matches.
func MatchFieldTemplate(template, candidates []FieldCandidate) []int {
	out := make([]int, len(template))
	for i := range out {
		out[i] = -1
	}
	if len(template) == 0 || len(candidates) == 0 || len(template) > 256 || len(candidates) > 256 {
		return out
	}
	left, right := templateMarks(template), templateMarks(candidates)
	for i, a := range left {
		for j, b := range right {
			score, ok := a.distance(b)
			if !ok {
				continue
			}
			left[i].consider(j, score)
			right[j].consider(i, score)
		}
	}
	for i, t := range left {
		if t.clear() && right[t.index].clear() && right[t.index].index == i {
			out[i] = t.index
		}
	}
	return out
}

type templateMark struct {
	rect          Rect
	label, kind   string
	index         int
	first, second float64
}

func templateMarks(fields []FieldCandidate) []templateMark {
	marks := make([]templateMark, len(fields))
	for i, f := range fields {
		b := f.Bounds
		if !(b.X0 >= 0 && b.Y0 >= 0 && b.X1 <= 1e7 && b.Y1 <= 1e7 && b.Dx() >= 1 && b.Dy() >= 1) || len(f.Label) > 1024 || len(f.Kind) > 32 {
			continue
		}
		label := strings.TrimFunc(f.Label, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("*_:：·", r) })
		label = strings.ToLower(strings.Join(strings.Fields(label), " "))
		marks[i] = templateMark{rect: b, label: label, kind: f.Kind, index: -1, first: math.Inf(1), second: math.Inf(1)}
	}
	return marks
}

func (t *templateMark) consider(index int, score float64) {
	if score < t.first {
		t.index, t.first, t.second = index, score, t.first
	} else if score < t.second {
		t.second = score
	}
}

func (t templateMark) clear() bool {
	// A near tie in either direction is safer left for manual positioning.
	return t.index >= 0 && t.second-t.first > .14
}

func (t templateMark) distance(other templateMark) (float64, bool) {
	switch t.kind {
	case "text", "multiline", "combobox", "listbox":
		if other.kind != "text" && other.kind != "multiline" {
			return 0, false
		}
	case "checkbox":
		if other.kind != "checkbox" {
			return 0, false
		}
	default:
		return 0, false
	}
	if t.label != "" && other.label != "" && t.label != other.label {
		return 0, false
	}
	a, b := t.rect, other.rect
	rw, rh := a.Dx()/b.Dx(), a.Dy()/b.Dy()
	if rw < .6 || rw > 1/.6 || rh < .6 || rh > 1/.6 {
		return 0, false
	}
	// A resized line can keep its left edge while its center moves. Bound
	// the motion in points so a very wide field cannot attract a distant one.
	dx := math.Abs((a.X0 + a.X1 - b.X0 - b.X1) / 2)
	dy := math.Abs((a.Y0 + a.Y1 - b.Y0 - b.Y1) / 2)
	sx := min(40., 10+.20*min(a.Dx(), b.Dx()))
	sy := min(24., 8+.55*min(a.Dy(), b.Dy()))
	penalty := .28 * (math.Abs(math.Log(rw)) + math.Abs(math.Log(rh)))
	if t.kind != other.kind {
		penalty += .08
	}
	if t.label == "" || other.label == "" {
		// Geometry alone is weaker evidence. Prefer a labelled candidate
		// and require much closer alignment for missing labels.
		sx *= .55
		sy *= .55
		penalty += .4
	}
	d := math.Hypot(dx/sx, dy/sy)
	return d + penalty, d <= 1
}
