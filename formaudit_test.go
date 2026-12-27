package cera

import (
	"strings"
	"testing"
)

func TestAuditForm(t *testing.T) {
	d := editOpen(t, scriptForm())
	run := func(o ReturnOptions) map[string]FormCheck {
		_, checks, err := d.AuditForm(t.Context(), o)
		if err != nil {
			t.Fatal(err)
		}
		result := map[string]FormCheck{}
		for _, c := range checks {
			result[c.Name] = c
		}
		return result
	}
	a := run(ReturnOptions{})
	if a["sum"].Expected != "4" || a["sum"].Issue != "" || a["line.a"].Operation != "PRD" || a["sum"].Order != 2 || a["tax"].Issue != "unsaved" || a["tax"].Expected != "0.76" || a["custom"].Issue != "unsupported" {
		t.Fatal(a)
	}
	b := run(ReturnOptions{Data: strings.NewReader(`<xfdf><fields><field name="price"><value>2.11</value></field><field name="qty"><value>3</value></field><field name="line.a"><value>5</value></field><field name="line.b"><value>-1</value></field><field name="sum"><value>4</value></field></fields></xfdf>`), XFDF: true})
	if b["line.a"].Issue != "mismatch" || b["sum"].Expected != "5.33" || b["tax"].Issue != "missing" {
		t.Fatal(b)
	}
	if d.Form().Field("sum").Saved.Text() != "4" {
		t.Fatal("edited source")
	}
	f := d.Form().Field("line.a")
	f.scripts.calc.names = []string{"sum"}
	c := run(ReturnOptions{})
	if c["line.a"].Issue != "cycle" || !c["line.a"].Late || c["sum"].Issue != "cycle" {
		t.Fatal(c)
	}
	f.scripts.calc.names = []string{"bad"}
	if check := run(ReturnOptions{})["line.a"]; check.Issue != "unknown" {
		t.Fatal(check)
	}
	f.scripts.calc.names = []string{"price"}
	d.Form().Field("price").Flags |= FfNoExport
	if check := run(ReturnOptions{})["line.a"]; check.Issue != "unavailable" || len(check.Inputs) != 0 || check.Expected != "" {
		t.Fatal(check)
	}
}
