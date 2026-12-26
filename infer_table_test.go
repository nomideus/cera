package cera

import (
	"context"
	"errors"
	"strings"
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

func tablePage(t *testing.T, stream string) []InferredTable {
	t.Helper()
	doc := editOpen(t, testpdf.Page(stream, "/Font << /F 100 0 R >>", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"))
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	text, err := p.Text(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.InferTables(t.Context(), text, nil)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestInferPartialGrid(t *testing.T) {
	// First row has a group heading. First column has a two-row label.
	const data = `BT /F 8 Tf 14 77 Td (Group) Tj 120 0 Td (Qty) Tj ET
 BT /F 8 Tf 14 57 Td (North) Tj 60 0 Td (Blue) Tj 60 0 Td (42) Tj ET
 BT /F 8 Tf 74 37 Td (Green) Tj 60 0 Td (3) Tj ET
 BT /F 8 Tf 14 17 Td (West) Tj 60 0 Td (White) Tj ET
 70 10 m 70 70 l 130 10 m 130 90 l 10 70 m 190 70 l
 70 50 m 190 50 l 10 30 m 190 30 l S `
	for _, frame := range []string{"10 10 180 80 re S", "10 10 m 10 90 l 190 90 l 190 10 l S"} {
		got := tablePage(t, data+frame)
		if len(got) != 1 || !got[0].Ruled || len(got[0].Spans) != 2 {
			t.Fatalf("%s %+v", frame, got)
		}
		g := got[0]
		if g.Spans[0] != (TableSpan{0, 0, 1, 2}) || g.Spans[1] != (TableSpan{1, 0, 2, 1}) || g.Rows[1][0].Bounds != (Rect{10, 30, 70, 70}) || g.Rows[2][0] != (TableFragment{}) || g.Rows[2][1].Text != "Green" || g.Rows[3][2].Bounds.Dx() <= 0 {
			t.Fatalf("%+v", g)
		}
	}
	// Removing the upper-left horizontal divider creates a nonrectangular cell.
	for _, g := range tablePage(t, strings.Replace(data, "10 70 m", "70 70 m", 1)+"10 10 180 80 re S") {
		if len(g.Spans) > 0 {
			t.Fatalf("overlapping merges: %+v", g)
		}
	}
}

func TestInferAlignedMissingAndWrapped(t *testing.T) {
	const content = `BT /F 8 Tf 10 88 Td (Part) Tj 70 0 Td (Units) Tj 70 0 Td (Qty) Tj ET
 BT /F 8 Tf 10 68 Td (Deep) Tj 70 0 Td (kg) Tj 70 0 Td (16) Tj ET
 BT /F 8 Tf 10 58 Td (blue) Tj ET
 BT /F 8 Tf 10 38 Td (Green) Tj 140 0 Td (5) Tj ET
 BT /F 8 Tf 10 18 Td (White) Tj 70 0 Td (kg) Tj 70 0 Td (7) Tj ET`
	got := tablePage(t, content)
	if len(got) != 1 || got[0].Ruled || len(got[0].Rows) != 4 {
		t.Fatalf("%+v", got)
	}
	rows := got[0].Rows
	if rows[1][0].Text != "Deep blue" || rows[1][0].Bounds.Dy() <= rows[1][1].Bounds.Dy() || rows[2][1].Text != "" || rows[2][2].Text != "5" || len(got[0].Spans) != 0 {
		t.Fatal(rows)
	}
}

func TestInferJoin(t *testing.T) {
	makeGrid := func(index int, name string) InferredTable {
		return InferredTable{Page: index, Width: 200, Height: 100, Rows: [][]TableFragment{
			{{"Part", Rect{10, 10, 25, 20}}, {"Qty", Rect{80, 10, 95, 20}}},
			{{name, Rect{10, 80, 25, 90}}, {"12", Rect{80, 80, 95, 90}}},
		}}
	}
	load := func(_ context.Context, n int) ([]InferredTable, error) {
		if n < 3 {
			return []InferredTable{makeGrid(n, []string{"A", "B", "C"}[n])}, nil
		}
		return nil, nil
	}
	mid := makeGrid(1, "B")
	got, err := JoinInferredTables(t.Context(), []InferredTable{mid}, load)
	if err != nil || len(got) != 1 || len(got[0]) != 3 || got[0][0].Page != 0 || got[0][1].Rows[0][0].Text != "B" || got[0][2].Page != 2 || len(got[0][2].Rows) != 1 || len(mid.Rows) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	shifted, other, away := makeGrid(1, "B"), makeGrid(1, "C"), makeGrid(1, "D")
	shifted.Rows[0][0].Bounds.X0 += 10
	other.Rows[0][0].Text = "Verse"
	away.Rows[0][0].Bounds.Y0, away.Rows[0][1].Bounds.Y0 = 35, 35
	for _, adjacent := range [][]InferredTable{{mid, mid}, {shifted}, {other}, {away}, {makeGrid(1, "A")}} {
		got, err := JoinInferredTables(t.Context(), []InferredTable{makeGrid(0, "A")}, func(context.Context, int) ([]InferredTable, error) { return adjacent, nil })
		if err != nil || len(got) != 1 || len(got[0]) != 1 {
			t.Fatalf("unrelated pages joined %+v %v", got, err)
		}
	}
}

func TestInferLimits(t *testing.T) {
	p, err := editOpen(t, testpdf.Page("", "")).Page(0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.InferTables(t.Context(), nil, []TableFragment{{strings.Repeat("z", (4<<20)+1), Rect{10, 10, 20, 20}}}); !errors.Is(err, errTableBudget) {
		t.Fatal(err)
	}
	if _, err := JoinInferredTables(t.Context(), []InferredTable{{Rows: [][]TableFragment{make([]TableFragment, 65537)}}}, nil); !errors.Is(err, errTableBudget) {
		t.Fatal(err)
	}
}

func TestStructBounds(t *testing.T) {
	doc := editOpen(t, tableFile())
	table := doc.Structure().Elems[0].Kids[0].Elem
	boxes, err := doc.StructBounds(t.Context(), table)
	if err != nil || len(boxes) == 0 || boxes[0].Bounds.Dx() <= 0 || boxes[0].Bounds.Dy() <= 0 {
		t.Fatal(boxes, err)
	}
	chars, err := doc.StructChars(t.Context(), table)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range chars {
		if c.Page != boxes[0].Page || c.Box.Dx() <= 0 || c.Box.Dy() <= 0 {
			continue
		}
		b := boxes[0].Bounds
		if b.X0 > c.Box.X0 || b.Y0 > c.Box.Y0 || b.X1 < c.Box.X1 || b.Y1 < c.Box.Y1 {
			t.Fatal(b, c.Box)
		}
	}
}
