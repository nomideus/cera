package cera

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestCollectForm(t *testing.T) {
	d := editOpen(t, dataForm())
	d.Form().Field("fixed").Flags |= FfNoExport
	d.Form().Field("agree").Widgets[0].Flags |= AnnotHidden
	get := func(o ReturnOptions) map[string]ReturnedField {
		r, err := d.CollectForm(t.Context(), o)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]ReturnedField{}
		for _, f := range r.Fields {
			m[f.Name] = f
		}
		if len(m) != 3 || m["fixed"].Name != "" || m["secret"].Name != "" || m["agree"].Name != "" {
			t.Fatalf("%+v", r)
		}
		return m
	}
	a := get(ReturnOptions{})
	if a["address.street"].Widgets[0].Bounds.Y0 != 20 || a["address.city"].Values[0] != "B" {
		t.Fatal(a)
	}
	src := `<xfdf><fields><field name="road"><value></value></field><field name="langs"><value>de</value></field><field name="langs"><value>fr</value></field><field name="secret"><value>hidden</value></field></fields></xfdf>`
	m := get(ReturnOptions{Data: strings.NewReader(src), XFDF: true, Aliases: map[string]string{"road": "address.street", "secret": "address.city"}})
	if !m["address.street"].Present || m["address.street"].Values[0] != "" || m["address.city"].Present || m["langs"].Issue != "duplicate" {
		t.Fatal(m)
	}
	var b bytes.Buffer
	if err := dataState(t).ExportFDF(&b); err != nil {
		t.Fatal(err)
	}
	if v := get(ReturnOptions{Data: &b})["langs"].Values; strings.Join(v, "|") != "de|fr" {
		t.Fatal(v)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := d.CollectForm(ctx, ReturnOptions{}); err == nil {
		t.Fatal("expected cancellation")
	}
}

func TestCollectFormExplicitDefault(t *testing.T) {
	buf := bytes.Replace(dataForm(), []byte("/V (Main St)"), []byte("/DV (test)  "), 1)
	d := editOpen(t, buf)
	r, err := d.CollectForm(t.Context(), ReturnOptions{})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Fields[0]
	if f.Present || !f.HasDefault || f.Defaults[0] != "test" {
		t.Fatalf("%+v", f)
	}
}
