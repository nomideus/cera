package cera

import (
	"bytes"
	"errors"
	"testing"

	"github.com/timzifer/cera/internal/testpdf"
)

func TestEmbeddedEdit(t *testing.T) {
	e := NewEditor()
	if err := e.AddPage(0, 300, 400); err != nil {
		t.Fatal(err)
	}
	if err := e.CreatePortfolio(); err != nil {
		t.Fatal(err)
	}
	data := []byte("120")
	if err := e.AddAttachment(EmbeddedFile{Name: "价格.csv", MIME: "text/csv", Data: data, Relationship: "Data"}); err != nil {
		t.Fatal(err)
	}
	data[0] = '9'
	if err := e.AddAttachment(EmbeddedFile{Name: "a.txt", Data: data}); err != nil {
		t.Fatal(err)
	}
	if err := e.AddAttachment(EmbeddedFile{Name: "a.txt"}); err == nil {
		t.Fatal("duplicate")
	}
	if err := e.AddAttachment(EmbeddedFile{Name: "../x"}); err == nil {
		t.Fatal("path")
	}
	save := func(e *Editor) *Document {
		var b bytes.Buffer
		if err := e.Save(&b); err != nil {
			t.Fatal(err)
		}
		return editOpen(t, b.Bytes())
	}
	d := save(e)
	a := d.Attachments()
	if len(a) != 2 || a[0].Name != "a.txt" || a[1].Key != "价格.csv" || a[1].Relationship != "Data" || a[1].MIME != "text/csv" || readAttachment(t, a[1]) != "120" {
		t.Fatalf("bad package %+v", a)
	}
	links, err := d.AssociatedFiles(t.Context())
	if err != nil || len(links) != 2 || !links[0].File.SameFile(a[1]) {
		t.Fatal(links, err)
	}
	edit := d.Edit()
	if err := edit.RemoveAttachment(a[0]); err != nil {
		t.Fatal(err)
	}
	if err := edit.ReplaceAttachment(a[1], EmbeddedFile{Data: []byte("150")}); err != nil {
		t.Fatal(err)
	}
	if err := edit.Update(&bytes.Buffer{}); !errors.Is(err, ErrNoUpdate) {
		t.Fatal(err)
	}
	b := save(edit).Attachments()
	if len(b) != 1 || readAttachment(t, b[0]) != "150" || b[0].Relationship != "Data" || readAttachment(t, a[1]) != "120" {
		t.Fatal("edited contents")
	}
}

func TestPortfolioLinks(t *testing.T) {
	d := editOpen(t, testpdf.File{Objs: map[int]string{
		1: "<</Type /Catalog /Pages 2 0 R /Collection <</D (alias) /Schema <</Price <</Subtype /N /N (Unit Price) /O 1>>>> /Sort <</S [/Price] /A [false]>>>> /Names <</EmbeddedFiles <</Names [(alias) 4 0 R]>>>> /StructTreeRoot <</K [<</S /Figure /Pg 3 0 R /AF [4 0 R]>>]>>>>",
		2: "<</Type /Pages /Kids [3 0 R] /Count 1 /MediaBox [0 0 200 100]>>",
		3: "<</Type /Page /Parent 2 0 R /AF [4 0 R] /Annots [6 0 R]>>",
		4: "<</Type /Filespec /F (price.csv) /EF <</F 5 0 R>> /CI <</Price <</P ($) /D 50>>>>>>",
		5: testpdf.Stream("/Type /EmbeddedFile", []byte("name,price")),
		6: "<</Type /Annot /Subtype /FileAttachment /Rect [10 10 30 30] /NM (price) /FS 4 0 R>>",
	}, Trailer: "/Root 1 0 R"}.Bytes())
	p := d.Portfolio()
	if p == nil || p.Initial != "alias" || len(p.Fields) != 1 || p.Fields[0].Name != "Unit Price" || len(p.Sort) != 1 || !p.Sort[0].Descending {
		t.Fatal(p)
	}
	a := d.Attachments()[0]
	if v := a.CollectionValues()["Price"]; v.Value != "50" || v.Prefix != "$" {
		t.Fatal(v)
	}
	links, err := d.AssociatedFiles(t.Context())
	if err != nil || len(links) != 3 || links[2].Scope != "structure" || links[2].Label != "Figure" || links[2].Page != 0 {
		t.Fatal(links, err)
	}
	for _, step := range []EmbeddedTarget{{Key: "alias"}, {Page: 0, AnnotationName: "price"}, {Page: 0, Annotation: 0}} {
		got, err := d.ResolveEmbeddedTarget(t.Context(), step)
		if err != nil || !got.SameFile(a) {
			t.Fatal(step, err)
		}
	}
	e := d.Edit()
	if err := e.RemoveAttachment(a); err != nil {
		t.Fatal(err)
	}
	if err := e.Save(&bytes.Buffer{}); err == nil {
		t.Fatal("dropped live link")
	}
}
