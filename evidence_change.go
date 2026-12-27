package cera

import (
	"context"
	"errors"
	"math"
	"math/big"
	"regexp"
	"strings"
)

// EvidencePart holds quoted text and its position in normalized display coordinates.
// Pass one part per page, in reading order. Page numbers are zero-based.
type EvidencePart struct {
	Page   int
	Bounds Rect
	Text   string
}

// EvidenceChange describes one selected match, not a decision about its reliability.
// New or missing numbers and incompatible units have no arithmetic delta.
type EvidenceChange struct {
	Kind   string // unchanged, moved, text, number, missing, unreadable
	Moved  bool
	Values []EvidenceValue
}
type EvidenceValue struct{ Before, After, Delta string }

var evidenceNumber = regexp.MustCompile(`(?:(?:[¥$€£]|USD|EUR|CNY|RMB|GBP|JPY|HKD) *)?[+-]?(?:[0-9]{1,3}(?:,[0-9]{3})+|[0-9]+)(?:[.][0-9]+)?(?: *(?:%|‰|元|天|日|件|公斤|千克|米|[A-Za-z]+(?:/[A-Za-z]+)?))?`)
var evidenceDigits = regexp.MustCompile(`[+-]?[0-9][0-9,]*(?:[.][0-9]+)?`)

func evidenceDecimal(s string) (*big.Rat, string, int) {
	num := evidenceDigits.FindString(s)
	if len(num) == 0 || len(num) > 96 {
		return nil, "", 0
	}
	v, _ := new(big.Rat).SetString(strings.ReplaceAll(num, ",", ""))
	_, frac, _ := strings.Cut(num, ".")
	return v, strings.ReplaceAll(strings.Replace(s, num, "", 1), " ", ""), len(frac)
}

// CompareEvidence compares previously located quotations. Decimal changes are
// computed exactly. Percent changes are expressed in percentage points.
func CompareEvidence(ctx context.Context, before, after []EvidencePart) (EvidenceChange, error) {
	var out EvidenceChange
	if len(before) == 0 || len(before) > 512 || len(after) > 512 {
		return out, errors.New("invalid evidence span count")
	}
	flatten := func(parts []EvidencePart) (string, error) {
		var b strings.Builder
		for _, p := range parts {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if p.Page < 0 || b.Len()+len(p.Text) > 1<<20 {
				return "", errors.New("invalid or excessive evidence")
			}
			if b.Len() != 0 {
				b.WriteByte(' ')
			}
			b.WriteString(p.Text)
		}
		return strings.Join(strings.Fields(b.String()), " "), nil
	}
	a, err := flatten(before)
	if err != nil {
		return out, err
	}
	b, err := flatten(after)
	if err != nil {
		return out, err
	}
	if len(after) == 0 {
		out.Kind = "missing"
		return out, nil
	}
	out.Moved = len(before) != len(after)
	for i, x := range before {
		if out.Moved {
			break
		}
		y := after[i]
		r, s := x.Bounds, y.Bounds
		out.Moved = x.Page != y.Page || math.Abs(r.X0-s.X0) > .002 || math.Abs(r.Y0-s.Y0) > .002 || math.Abs(r.X1-s.X1) > .002 || math.Abs(r.Y1-s.Y1) > .002
	}
	switch {
	case a == "" || b == "":
		out.Kind = "unreadable"
		return out, nil
	case a == b && out.Moved:
		out.Kind = "moved"
	case a == b:
		out.Kind = "unchanged"
	default:
		out.Kind = "text"
	}
	numbers := func(s string) []string {
		return evidenceNumber.FindAllString(strings.Map(func(r rune) rune {
			if r >= 0xff01 && r <= 0xff5e {
				return r - 0xfee0
			}
			if r == '￥' {
				return '¥'
			}
			return r
		}, s), 257)
	}
	xs, ys := numbers(a), numbers(b)
	if max(len(xs), len(ys)) > 256 {
		return EvidenceChange{}, errors.New("too many numeric values in quotation")
	}
	// With inserted/deleted fields, ordinal pairing is ambiguous. Show both lists
	// but don't suggest arithmetic differences for possibly unrelated quantities.
	paired := len(xs) == len(ys)
	for i := 0; i < max(len(xs), len(ys)); i++ {
		if err := ctx.Err(); err != nil {
			return EvidenceChange{}, err
		}
		var v EvidenceValue
		if i < len(xs) {
			v.Before = xs[i]
		}
		if i < len(ys) {
			v.After = ys[i]
		}
		x, u, d := evidenceDecimal(v.Before)
		y, w, e := evidenceDecimal(v.After)
		if paired && x != nil && y != nil && u == w {
			v.Delta = new(big.Rat).Sub(y, x).FloatString(max(d, e))
			if x.Cmp(y) != 0 {
				out.Kind = "number"
			}
		} else if v.Before != v.After || !paired {
			out.Kind = "number"
		}
		out.Values = append(out.Values, v)
	}
	return out, nil
}
