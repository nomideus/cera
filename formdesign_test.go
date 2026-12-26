package cera

import (
	"bytes"
	"testing"
)

func TestFieldDesign(t *testing.T) {
	e := editOpen(t, viewFile()).Edit()
	for i, name := range []string{"price", "qty", "total"} {
		rule := &FieldRules{Format: "number", Decimals: 2, Min: new(0.0)}
		if i == 2 {
			rule.Calculate = "PRD"
			rule.Names = []string{"price", "qty"}
		}
		y := float64(i*30 + 20)
		if err := e.AddField(1, Rect{20, y, 100, y + 20}, NewField{Name: name, Type: FieldText, Rules: rule}); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.AddField(1, Rect{20, 130, 100, 150}, NewField{Name: "oops", Type: FieldText, Rules: &FieldRules{Calculate: "SUM", Names: []string{"oops"}}}); err == nil {
		t.Fatal("self-reference")
	}
	doc := editOpen(t, editSave(t, e))
	e = doc.Edit()
	box := Rect{22, 21, 120, 44}
	if err := e.ChangeField("price", FieldChange{Alt: new("Unit price"), Required: new(true), Rectangles: map[int]Rect{0: box}}); err != nil {
		t.Fatal(err)
	}
	doc = editOpen(t, editSave(t, e))
	form := doc.Form()
	price := form.Field("price")
	pg, _ := doc.Page(1)
	if price.Alt != "Unit price" || price.Flags&FfRequired == 0 || !sameRect(QuadOf(price.Widgets[0].Rect).Transform(pg.DisplayMatrix()).Bounds(), box) {
		t.Fatal("field properties not retained")
	}
	if inputs := form.Field("total").CalculationInputs(); len(inputs) != 2 || inputs[0] != "price" || inputs[1] != "qty" {
		t.Fatal(inputs)
	}
	st := form.NewState()
	if err := st.SetValue(price, TextValue("-1")); err == nil {
		t.Error("range not checked")
	}
	for name, v := range map[string]string{"price": "5", "qty": "2"} {
		if err := st.SetValue(form.Field(name), TextValue(v)); err != nil {
			t.Fatal(err)
		}
	}
	if got := st.Value(form.Field("total")).Text(); got != "10" {
		t.Errorf("total = %q", got)
	}
}

func TestFieldMDPTransform(t *testing.T) {
	src := signedFile(false, 0, false)
	opt := signOptions(ecSigner(t, "Test"))
	opt.Lock = &FieldLock{Action: "Include", Fields: []string{"name"}}
	signed := signWith(t, editOpen(t, src).Edit(), src, opt)
	// Remove only the redundant field /Lock. This tests permission parsing,
	// independently of signature integrity.
	d := editOpen(t, bytes.ReplaceAll(signed, []byte("/Lock"), []byte("/None")))
	if !d.signing().locked("name.child") || !d.Signatures()[0].LocksField("name") || d.Signatures()[0].LocksField("other") {
		t.Fatal("FieldMDP not respected")
	}
}
