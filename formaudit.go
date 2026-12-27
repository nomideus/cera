package cera

import (
	"context"
	"math/big"
	"regexp"
	"strings"
)

// FormCheck describes the independently derived result of one form rule.
// Order is one-based in the declared calculation order (including fields
// omitted from the response). Late means at least one dependency comes later.
// Issue is empty on agreement. Unavailable operands are never assumed zero.
type FormCheck struct {
	Name, Operation         string
	Inputs                  []string
	Order                   int
	Late                    bool
	Actual, Expected, Issue string
}

var decimalInput = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:[.,][0-9]*)?|[.,][0-9]+)$`)

func formDecimal(s string) (*big.Rat, bool) {
	s = strings.TrimSpace(s)
	if len(s) > 64 || !decimalInput.MatchString(s) {
		return nil, false
	}
	return new(big.Rat).SetString(strings.Replace(s, ",", ".", 1))
}

// AuditForm collects the same permitted inputs as CollectForm. It evaluates
// only recognized AFSimple_Calculate dependencies, without executing scripts,
// filling omitted inputs or changing the saved field values. Downstream
// operations use recomputed, not submitted, intermediate results.
func (d *Document) AuditForm(ctx context.Context, opt ReturnOptions) (FormReturn, []FormCheck, error) {
	ret, err := d.CollectForm(ctx, opt)
	if err != nil {
		return FormReturn{}, nil, err
	}
	f := d.Form()
	fields := map[string]ReturnedField{}
	order := map[string]int{}
	for i, field := range f.calc {
		order[field.Name] = i + 1
	}
	for _, col := range ret.Fields {
		fields[col.Name] = col
	}
	checks := map[string]*FormCheck{}
	operations := 16384
	for _, col := range ret.Fields {
		if err := ctx.Err(); err != nil {
			return FormReturn{}, nil, err
		}
		field := f.Field(col.Name)
		if field == nil || field.HasActions {
			checks[col.Name] = &FormCheck{Name: col.Name, Issue: "unsupported"}
			continue
		}
		calc := field.scripts.calc
		if calc == nil {
			continue
		}
		item := &FormCheck{Name: col.Name, Operation: calc.fn, Order: order[col.Name]}
		checks[col.Name] = item
		if len(col.Values) == 1 {
			item.Actual = col.Values[0]
		}
		if col.Issue != "" || field.Type != FieldText {
			item.Issue = "invalid"
			continue
		}
		for _, name := range calc.names {
			if operations <= 0 {
				item.Issue = "limit"
				break
			}
			operands := f.named(name)
			if len(operands) == 0 {
				item.Issue = "unknown"
				break
			}
			operations -= len(operands)
			if operations < 0 {
				item.Issue = "limit"
				break
			}
			for _, input := range operands {
				if _, visible := fields[input.Name]; !visible {
					item.Issue = "unavailable"
					continue
				}
				item.Inputs = append(item.Inputs, input.Name)
				if order[input.Name] > item.Order {
					item.Late = true
				}
			}
		}
		if len(item.Inputs) == 0 && item.Issue == "" {
			item.Issue = "unknown"
		}
	}
	memo := map[string]*big.Rat{}
	pending := map[string]bool{}
	var eval func(string, int) (*big.Rat, string)
	eval = func(name string, depth int) (*big.Rat, string) {
		if pending[name] {
			return nil, "cycle"
		}
		if depth > 128 || ctx.Err() != nil {
			return nil, "limit"
		}
		if n := memo[name]; n != nil {
			return n, ""
		}
		col := fields[name]
		item := checks[name]
		if item == nil {
			if !col.Present || len(col.Values) == 0 {
				return nil, "missing"
			}
			if col.Issue != "" || len(col.Values) != 1 {
				return nil, "invalid"
			}
			n, ok := formDecimal(col.Values[0])
			if !ok {
				return nil, "invalid"
			}
			memo[name] = n
			return n, ""
		}
		if item.Issue != "" {
			return nil, item.Issue
		}
		pending[name] = true
		defer delete(pending, name)
		total := new(big.Rat)
		for i, operand := range item.Inputs {
			v, issue := eval(operand, depth+1)
			if issue != "" {
				item.Issue = issue
				return nil, issue
			}
			if i == 0 {
				total.Set(v)
				continue
			}
			switch item.Operation {
			case "SUM", "AVG":
				total.Add(total, v)
			case "PRD":
				total.Mul(total, v)
			case "MIN":
				if total.Cmp(v) > 0 {
					total.Set(v)
				}
			case "MAX":
				if total.Cmp(v) < 0 {
					total.Set(v)
				}
			default:
				item.Issue = "unsupported"
				return nil, "unsupported"
			}
			if total.Num().BitLen() > 4096 || total.Denom().BitLen() > 4096 {
				item.Issue = "limit"
				return nil, item.Issue
			}
		}
		if item.Operation == "AVG" {
			total.Quo(total, big.NewRat(int64(len(item.Inputs)), 1))
		}
		// The supported form writer stores at most six fractional digits.
		item.Expected = strings.TrimRight(strings.TrimRight(total.FloatString(6), "0"), ".")
		if item.Expected == "-0" {
			item.Expected = "0"
		}
		rounded, _ := new(big.Rat).SetString(item.Expected)
		memo[name] = rounded
		actual, valid := formDecimal(item.Actual)
		switch {
		case !col.Present || item.Actual == "":
			item.Issue = "unsaved"
		case !valid:
			item.Issue = "invalid"
		case actual.Cmp(rounded) != 0:
			item.Issue = "mismatch"
		}
		return rounded, ""
	}
	var out []FormCheck
	for _, col := range ret.Fields {
		if c := checks[col.Name]; c != nil {
			eval(col.Name, 0)
			out = append(out, *c)
		}
	}
	if err := ctx.Err(); err != nil {
		return FormReturn{}, nil, err
	}
	return ret, out, nil
}
