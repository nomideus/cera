package cera

import (
	"math"
	"testing"
)

func TestRetargetView(t *testing.T) {
	const link = "<< /Subtype /Link /Rect [1 5 10 20] /A << /S /GoToR /F (other.pdf) /D (missing) >> >>"
	src := editOpen(t, buildPDFCatalog("", []string{"", ""}, "/Annots ["+link+" "+link+"]"))
	e := src.Edit()
	params := []float64{21, math.NaN(), 1.75}
	if err := e.RetargetView(0, 0, 1, "XYZ", params...); err != nil {
		t.Fatal(err)
	}
	params[0] = 65
	if err := e.RetargetView(0, 1, 1, "FitR", 11, 16, 31, 44); err != nil {
		t.Fatal(err)
	}
	for _, v := range []LinkTarget{{Fit: "FitR", Params: []float64{1, 2, 0, 2}}, {Fit: "XYZ", Params: []float64{1, 2, -1}}, {Fit: "XYZ", Params: []float64{math.Inf(1), 2, 2}}, {Fit: "FitBH"}, {Fit: "FitB", Params: []float64{1}}, {Fit: "Other"}} {
		if err := e.RetargetView(0, 1, 0, v.Fit, v.Params...); err == nil {
			t.Fatal(v)
		}
	}
	pg, _ := src.Page(1)
	w, h := pg.Size()
	if err := e.ResizeTaggedPage(1, 2*w, 2*h, FitInside); err != nil {
		t.Fatal(err)
	}
	d := editOpen(t, editSave(t, e))
	p, _ := d.Page(0)
	ls, err := p.InspectLinks(t.Context())
	if err != nil || len(ls) != 2 {
		t.Fatal(err, ls)
	}
	for _, l := range ls {
		if l.Target == nil || l.Target.Page != 1 || len(l.Actions) > 0 || l.Target.External {
			t.Fatal(l)
		}
	}
	if q := ls[0].Target; q.Fit != "XYZ" || len(q.Params) != 3 || q.Params[0] != 42 || !math.IsNaN(q.Params[1]) || q.Params[2] != 1.75 {
		t.Fatal(q)
	}
	if q := ls[1].Target; q.Fit != "FitR" || len(q.Params) != 4 || q.Params[0] != 22 || q.Params[3] != 88 {
		t.Fatal(q)
	}
}
