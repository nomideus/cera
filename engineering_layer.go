package cera

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// optionalContentObserver receives the same nesting boundaries for BDC and
// XObjects. An expression describes membership, not just a list of enabled
// layers. For instance a visible object can depend on another layer being off.
type optionalContentObserver interface {
	enterMembership(depth int, config *LayerConfig, expr *ocExpr)
	leaveMembership(depth int)
}

type drawingMembership struct {
	depth int
	name  string
}

func (d *vectorDevice) leaveMembership(depth int) {
	for n := len(d.memberships); n > 0 && d.memberships[n-1].depth > depth; n-- {
		d.memberships = d.memberships[:n-1]
	}
}

func (d *vectorDevice) enterMembership(depth int, config *LayerConfig, expr *ocExpr) {
	if config == nil || expr == nil || len(d.memberships) >= 32 {
		return
	}
	var buf strings.Builder
	if n := len(d.memberships); n > 0 {
		parent := d.memberships[n-1].name
		if len(parent) >= 1024 {
			return
		}
		buf.WriteString(parent)
		buf.WriteString(" ∧ ")
	}
	left := 64
	var write func(*ocExpr)
	write = func(e *ocExpr) {
		if left <= 0 || buf.Len() >= 1024 {
			return
		}
		left--
		switch e.op {
		case ocLeaf:
			if e.ocg < 0 || e.ocg >= len(config.Layers) {
				buf.WriteString("?")
				return
			}
			name := config.Layers[e.ocg].Name
			if name == "" {
				name = "#" + strconv.Itoa(e.ocg+1)
			}
			if len(name) > 256 {
				name = strings.ToValidUTF8(name[:256], string(utf8.RuneError)) + "…"
			}
			buf.WriteString(name)
		case ocNot:
			buf.WriteString("¬")
			write(&e.args[0])
		case ocAnd, ocOr:
			buf.WriteString("(")
			for i := range e.args {
				if left <= 0 || buf.Len() >= 1024 {
					buf.WriteString("…")
					break
				}
				if i > 0 {
					if e.op == ocAnd {
						buf.WriteString(" ∧ ")
					} else {
						buf.WriteString(" ∨ ")
					}
				}
				write(&e.args[i])
			}
			buf.WriteString(")")
		default:
			buf.WriteString("*")
		}
	}
	write(expr)
	d.memberships = append(d.memberships, drawingMembership{depth, buf.String()})
}
