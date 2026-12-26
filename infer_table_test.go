package cera

import (
	"context"
	"errors"
	"testing"

	"github.com/timzifer/cera/internal/testpdf"
)

func TestInferTables(t *testing.T) {
	const contents = `BT /F 9 Tf 10 90 Td (Sales) Tj ET
 BT /F 9 Tf 15 70 Td (Part) Tj 80 0 Td (Count) Tj ET
 BT /F 9 Tf 15 50 Td (A) Tj 80 0 Td (4) Tj ET
 BT /F 9 Tf 15 30 Td (B) Tj ET`
	const lines = `10 20 160 60 re S 10 40 m 170 40 l 10 60 m 170 60 l S 89.75 20 0.5 60 re f`
	for _, ruled := range []bool{false, true} {
		stream := contents
		if ruled {
			stream += "\n" + lines
		}
		doc := editOpen(t, testpdf.Page(stream, "/Font << /F 100 0 R >>", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"))
		p, err := doc.Page(0)
		if err != nil {
			t.Fatal(err)
		}
		text, err := p.Text(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		grids, err := p.InferTables(t.Context(), text, nil)
		if err != nil || len(grids) != 1 || grids[0].Ruled != ruled || grids[0].UsesOCR {
			t.Fatalf("ruled=%v %+v: %v", ruled, grids, err)
		}
		rows := grids[0].Rows
		if len(rows) < 2 || len(rows[0]) != 2 || rows[0][0].Text != "Part" || rows[1][1].Text != "4" {
			t.Fatal(rows)
		}
		if ruled && (len(rows) != 3 || rows[2][1].Text != "" || rows[2][1].Bounds != (Rect{90, 60, 170, 80})) {
			t.Fatal(rows)
		}
		if !ruled && len(rows) != 2 {
			t.Fatal(rows)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := p.InferTables(ctx, text, nil); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
}

func TestInferTablesOCR(t *testing.T) {
	p, err := editOpen(t, testpdf.Page("", "")).Page(0)
	if err != nil {
		t.Fatal(err)
	}
	items := []TableFragment{{"A", Rect{5, 10, 10, 20}}, {"B", Rect{65, 10, 70, 20}}, {"14", Rect{5, 30, 15, 40}}, {"155", Rect{65, 30, 80, 40}}}
	got, err := p.InferTables(t.Context(), nil, items)
	if err != nil || len(got) != 1 || !got[0].UsesOCR || got[0].Rows[1][1] != items[3] {
		t.Fatalf("%+v %v", got, err)
	}
	items[3].Bounds = Rect{110, 30, 130, 40}
	if got, err := p.InferTables(t.Context(), nil, items); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestTableWithLimits(t *testing.T) {
	doc := editOpen(t, tableFile())
	table := doc.Structure().Elems[0].Kids[0].Elem
	grid, err := doc.TableWithLimits(t.Context(), table, TableLimits{Rows: 3, Columns: 4, Slots: 12, TextBytes: 5})
	if err != nil || !grid.Truncated || len(grid.Rows) != 3 || grid.Cols != 4 || grid.Rows[0].Cells[0].Text != "Param" || grid.Rows[0].Cells[1].Text != "" {
		t.Fatalf("%+v %v", grid, err)
	}
}
