package cera

import "testing"

func TestReplyLayers(t *testing.T) {
	const cat = "/OCProperties << /OCGs [100 0 R] /D << /OFF [100 0 R] >> >>"
	src := buildPDFCatalog(cat, []string{""}, "/Annots [101 0 R]", "<< /Type /OCG /Name (Draft) >>", "<< /Type /Annot /Subtype /Text /Rect [0 0 10 10] /OC 100 0 R /Contents (issue) >>")
	doc := editOpen(t, src)
	e := doc.Edit()
	parent := 0
	for _, text := range []string{"answer", "done"} {
		var err error
		parent, err = e.AddAnnotation(0, NewAnnotation{Subtype: "Text", Contents: text, Markup: Markup{Bounds: Rect{10, 10, 30, 30}, Reply: &Reply{To: parent}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	free, err := e.AddAnnotation(0, NewAnnotation{Subtype: "Square", Markup: Markup{Bounds: Rect{50, 10, 90, 30}, BorderWidth: 1}})
	if err != nil {
		t.Fatal(err)
	}
	for _, encoded := range [][]byte{editSave(t, e), editUpdate(t, e, src)} {
		got := editOpen(t, encoded)
		p, err := got.Page(0)
		if err != nil {
			t.Fatal(err)
		}
		c := got.Layers()
		on := c.Visibility().With(c.Layers[0], true)
		if len(p.Annotations()) != 6 {
			t.Fatal("missing replies or popups")
		}
		for _, a := range p.Annotations() {
			if p.AnnotationVisible(a.Index, nil) != (a.Index == free) || !p.AnnotationVisible(a.Index, &on) {
				t.Fatalf("unexpected visibility on %s %d", a.Subtype, a.Index)
			}
		}
	}
}
