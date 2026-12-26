package cera

import (
	"bytes"
	"image/color"
	"testing"
)

func TestTaggedCanvasRoundTrip(t *testing.T) {
	e := NewEditor()
	f, err := StandardFont("Helvetica")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if err = e.AddPage(i, 300, 300); err != nil {
			t.Fatal(err)
		}
		if err = e.Draw(i, true, func(c *Canvas) {
			c.Artifact(func() { c.DrawText("Header", 5, 14, f, 10, color.Black) })
			c.Tag(ContentTag{Role: "H1", Language: "en"}, func() { c.DrawText("Heading", 20, 40, f, 12, color.Black) })
			table := c.Tag(ContentTag{Role: "Table"}, nil)
			row := c.Tag(ContentTag{Role: "TR", Parent: table}, nil)
			c.Tag(ContentTag{Role: "TH", Scope: "Column", Parent: row}, func() { c.DrawText("Count", 20, 65, f, 10, color.Black) })
		}); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err = e.Save(&out); err != nil {
		t.Fatal(err)
	}
	d := editOpen(t, out.Bytes())
	tree := d.Structure()
	if tree == nil || !tree.Marked || len(tree.Elems) != 1 || len(tree.Elems[0].Kids) != 4 {
		t.Fatalf("tree %#v", tree)
	}
	for i := range 2 {
		p, _ := d.Page(i)
		tx, err := p.Text(t.Context())
		if err != nil || len(tx.Chars) < 8 {
			t.Fatal(tx, err)
		}
		ids := map[int]bool{}
		artifact := false
		for _, c := range tx.Chars {
			ids[c.MCID] = true
			artifact = artifact || c.Artifact
		}
		if !ids[0] || !ids[1] || !artifact {
			t.Fatalf("ids %v, artifact %t", ids, artifact)
		}
		nodes := tree.OnPage(i)
		if len(nodes) != 5 || nodes[1].Page != i || nodes[4].Attr().Scope != "Column" {
			t.Fatal(nodes)
		}
	}
	var fixed bytes.Buffer
	edit := TagCorrection{Element: tree.OnPage(0)[1], Role: "H2", Language: "zh-CN", Alt: "合计"}
	if err := d.WriteTagCorrections(&fixed, []TagCorrection{edit}); err != nil {
		t.Fatal(err)
	}
	node := editOpen(t, fixed.Bytes()).Structure().OnPage(0)[1]
	if node.Role != "H2" || node.Lang != "zh-CN" || node.Alt != "合计" || node.Kids[0].MCID != 0 {
		t.Fatalf("%+v", node)
	}
	if d.WriteTagCorrections(&fixed, []TagCorrection{{Element: node, Role: "P"}}) == nil {
		t.Fatal("foreign element accepted")
	}
}
func TestTaggedCanvasRejectsInvalidParent(t *testing.T) {
	e := NewEditor()
	_ = e.AddPage(0, 100, 100)
	if e.Draw(0, true, func(c *Canvas) { c.Tag(ContentTag{Role: "TH", Parent: 99}, nil) }) == nil {
		t.Fatal("invalid parent accepted")
	}
}

func TestStructureAudit(t *testing.T) {
	e := NewEditor()
	if err := e.AddPage(0, 100, 100); err != nil {
		t.Fatal(err)
	}
	if err := e.Draw(0, true, func(c *Canvas) {
		c.Tag(ContentTag{Role: "H3"}, func() {})
		c.Tag(ContentTag{Role: "Figure"}, func() { c.FillRect(Rect{0, 0, 30, 30}, color.Black) })
		c.Tag(ContentTag{Role: "Table"}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	var w bytes.Buffer
	if err := e.Save(&w); err != nil {
		t.Fatal(err)
	}
	d := editOpen(t, w.Bytes())
	entries, err := d.AuditTags(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, v := range entries {
		for _, issue := range v.Issues {
			got[issue] = true
		}
	}
	for _, key := range []string{"language", "heading-gap", "alternate-text", "no-headers"} {
		if !got[key] {
			t.Fatal(key, got)
		}
	}
}
