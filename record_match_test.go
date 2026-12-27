package cera

import (
	"context"
	"errors"
	"testing"
)

func TestLocateRecords(t *testing.T) {
	span := func(x, y float64, v string) RecordSpan {
		return RecordSpan{Text: v, Bounds: Rect{x, y, x + .12, y + .03}}
	}
	rules := []RecordProbe{
		{Labels: []string{"weight", "克重", "GSM"}, Section: "性能", Pattern: "[0-9.]+"},
		{Labels: []string{"Company"}, Relation: "below"},
		{Labels: []string{"quantity", "Qty"}, Relation: "column"},
		{Relation: "area", Pattern: "ID-(\\d+)", Region: Rect{0, 0, 1, .25}},
	}
	load := func(_ context.Context, n int) (RecordPage, error) {
		if n == 1 {
			return RecordPage{Lines: []RecordSpan{span(.1, .1, "GSM: 10"), span(.2, .3, "ID-222")}}, nil
		}
		if n == 3 {
			return RecordPage{Lines: []RecordSpan{span(.2, .1, "ID-786"), span(.1, .4, "GSM：12.5")}}, nil
		}
		return RecordPage{
			Headings: []RecordSpan{span(.1, .05, "三、性能指标")},
			Lines:    []RecordSpan{span(.1, .3, "克 重"), span(.29, .3, "250 g"), span(.1, .5, "Company"), span(.1, .58, "Vendor")},
			Tables:   []RecordTable{{Rows: [][]RecordSpan{{span(.1, .7, "Code"), span(.5, .7, "QTY")}, {span(.1, .8, "X"), span(.5, .8, "40")}, {span(.1, .9, "Y"), span(.5, .9, "50")}}}},
		}, nil
	}
	rows, err := LocateRecords(t.Context(), rules, 3, load)
	if err != nil || len(rows) != 2 {
		t.Fatal(err, rows)
	}
	a := rows[1].Cells
	if len(a[0]) != 2 || a[0][0].Text != "250" || a[0][1].Text != "12.5" || a[0][1].Page != 3 || a[1][0].Text != "Vendor" || a[2][0].Text != "50" || len(a[3]) != 1 || a[3][0].Text != "786" {
		t.Fatal(a)
	}
	c, stop := context.WithCancel(t.Context())
	stop()
	if _, e := LocateRecords(c, rules, 1, load); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if _, e := LocateRecords(t.Context(), []RecordProbe{{Relation: "area", Pattern: "[bad"}}, 1, load); e == nil {
		t.Fatal("bad expression")
	}
}

func TestLocateRecordsInvalidCell(t *testing.T) {
	span := func(s string) RecordSpan { return RecordSpan{Text: s, Bounds: Rect{.1, .2, .3, .4}} }
	load := func(context.Context, int) (RecordPage, error) {
		return RecordPage{Tables: []RecordTable{{Headers: 1, Rows: [][]RecordSpan{{span("Qty")}, {span("5")}, {span("N/A")}, {span("7")}}}}}, nil
	}
	rows, err := LocateRecords(t.Context(), []RecordProbe{{Labels: []string{"Qty"}, Relation: "column", Pattern: "[0-9]+"}}, 1, load)
	if err != nil || len(rows) != 3 || len(rows[1].Cells[0]) != 0 || rows[2].Cells[0][0].Text != "7" {
		t.Fatal(rows, err)
	}
}
