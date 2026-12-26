package cera

import "testing"

func TestAuditTargets(t *testing.T) {
	const link = "<< /Subtype /Link /Rect [1 5 10 20] /NM (same) /A << /S /GoTo /D (missing) /Next << /S /JavaScript /JS (ignore) >> >> /AA << /U << /S /Launch >> >> >>"
	src := editOpen(t, buildPDFCatalog("", []string{"", ""}, "/Annots ["+link+" 100 0 R << /Subtype /Link >>]", link))
	p, _ := src.Page(0)
	links, err := p.InspectLinks(t.Context())
	if err != nil || len(links) != 3 || !links[2].Incomplete || links[2].Repairable || len(links[0].Actions) != 3 {
		t.Fatal(links, err)
	}
	e := src.Edit()
	if e.RetargetLink(0, 0, 2) == nil || e.RetargetLink(0, 2, 1) == nil {
		t.Fatal("invalid repair")
	}
	for i := range 2 {
		if err := e.RetargetLink(0, i, 1); err != nil {
			t.Fatal(err)
		}
	}
	d := editOpen(t, editSave(t, e))
	page, _ := d.Page(0)
	rows, err := page.InspectLinks(t.Context())
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}
	other, _ := d.Page(1)
	unchanged, err := other.InspectLinks(t.Context())
	if err != nil || len(unchanged) != 3 || len(unchanged[1].Actions) != 3 {
		t.Fatal(unchanged, err)
	}
	for _, l := range rows[:2] {
		if len(l.Actions) != 0 || l.Target == nil || l.Target.Page != 1 || l.Bounds != links[l.Index].Bounds || page.Annotations()[l.Index].Name != "same" {
			t.Fatal(l)
		}
	}
}

func TestNavigationInventory(t *testing.T) {
	d := editOpen(t, actionFile())
	p, _ := d.Page(0)
	a, err := p.InspectActions(t.Context())
	if err != nil || len(a) < 9 {
		t.Fatal(a, err)
	}
	s := d.Form().NewState()
	layers := d.Layers().Visibility()
	order := d.TabOrder(s, &layers)
	if len(order) < 3 || order[0].Field.Name != "address.street" {
		t.Fatal(order)
	}
	s.SetHidden(order[0], true)
	if got := d.TabOrder(s, &layers); len(got) != len(order)-1 || got[0] != order[1] {
		t.Fatal(got)
	}
	if fields := (WidgetAction{Kind: "ResetForm", Fields: []string{"address"}}).FieldsFor(d.Form()); len(fields) != 2 {
		t.Fatal(fields)
	}
	if _, err := d.NamedDestination("missing"); err == nil {
		t.Fatal("broken target")
	}
	index := NewTextIndex(d, TextOptions{}, 1)
	first, err := index.Page(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	index.Trim()
	second, err := index.Page(t.Context(), 0)
	if err != nil || first == second || first.String() != second.String() {
		t.Fatal(err)
	}
}

func TestLocalFormPolicy(t *testing.T) {
	form := editOpen(t, actionFile()).Form()
	if !form.CanShow(form.Field("more").Widgets[0]) {
		t.Fatal("unreachable")
	}
	a := form.Field("b5").Widgets[0].Actions[0]
	preview, err := form.NewState().PreviewSubmission(a, func(f *Field) bool { return f.Name == "address.city" })
	if err != nil || len(preview.Fields) != 1 || preview.Fields[0].Name != "address.city" || preview.Fields[0].Values[0] != "Bonn" || string(preview.Body) != "address.city=Bonn" {
		t.Fatal(preview, err)
	}
	body, _, err := form.NewState().SubmissionSelected(a, func(f *Field) bool { return f.Name == "address.city" })
	if err != nil || string(body) != "address.city=Bonn" {
		t.Fatal(string(body), err)
	}
}
