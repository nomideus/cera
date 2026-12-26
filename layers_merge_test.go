package cera

import "testing"

// Both inputs use the same object numbers. Base states differ, one group
// is explicitly enabled and the print overrides point in opposite directions.
func TestMergeLayerDefaults(t *testing.T) {
	const content = "0 0 1 rg /OC /a BDC 0 0 40 100 re f EMC /OC /b BDC 40 0 40 100 re f EMC /OC /c BDC 80 0 40 100 re f EMC"
	const resources = "/Resources << /Properties << /a 100 0 R /b 101 0 R /c 102 0 R >> >>"
	makeDoc := func(defaults, printState, intent string) *Document {
		catalog := "/OCProperties << /OCGs [100 0 R 101 0 R 102 0 R] /D << " + defaults + " /AS [103 0 R] >> >>"
		return editOpen(t, buildPDFCatalog(catalog, []string{content}, resources,
			"<< /Type /OCG /Name (Base) >>",
			"<< /Type /OCG /Name (Explicit) /Usage << /Print << /PrintState /"+printState+" >> >> >>",
			"<< /Type /OCG /Name (Other intent) /Intent /"+intent+" /Usage << /Print << /PrintState /OFF >> >> >>",
			"<< /Event /Print /OCGs [101 0 R 102 0 R] /Category [/Print] >>"))
	}
	first := makeDoc("/OFF [101 0 R]", "ON", "Design")
	second := makeDoc("/BaseState /OFF /ON [101 0 R] /Intent [/View /Design]", "OFF", "Design")
	for _, sources := range [][2]*Document{{first, second}, {second, first}} {
		editor := NewEditor()
		for _, src := range sources {
			if err := editor.ImportPages(editor.NumPages(), src, EditPage{Index: 0}); err != nil {
				t.Fatal(err)
			}
		}
		doc := editOpen(t, editSave(t, editor))
		if doc.Layers() == nil || len(doc.Layers().Layers) != 6 {
			t.Fatal("lost source layers")
		}
		for i, src := range sources {
			before, err := src.Page(0)
			if err != nil {
				t.Fatal(err)
			}
			after, err := doc.Page(i)
			if err != nil {
				t.Fatal(err)
			}
			for _, usage := range []Usage{UsageView, UsagePrint, UsageExport} {
				opt := RenderOptions{Usage: usage}
				want, _ := columns(t, before, opt)
				got, _ := columns(t, after, opt)
				if got != want {
					t.Errorf("page %d, usage %v: visible columns %v, want %v", i, usage, got, want)
				}
			}
		}
	}
}
