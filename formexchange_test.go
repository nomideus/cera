package cera

import (
	"bytes"
	"errors"
	"testing"
)

func TestExchangeSelectedFields(t *testing.T) {
	for _, xml := range []bool{false, true} {
		s := dataState(t)
		form := s.Form()
		form.Field("fixed").Flags |= FfNoExport
		all := FormDataSelection{XFDF: xml, Allow: func(*Field) bool { return true }}
		var b bytes.Buffer
		if err := s.ExportSelected(&b, all); err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"fixed", "secret", "const"} {
			if bytes.Contains(b.Bytes(), []byte(bad)) {
				t.Fatal("leaked", bad)
			}
		}
		dst := form.NewState()
		o := FormDataSelection{XFDF: xml, Allow: func(f *Field) bool { return f.Name == "langs" }}
		var refused *FormDataError
		if err := dst.ImportSelected(&b, o); !errors.As(err, &refused) || len(refused.Refused) != 3 {
			t.Fatal(refused, err)
		}
		for _, f := range form.Fields {
			want := f.Saved
			if o.Allow(f) {
				want = s.Value(f)
			}
			if !dst.Value(f).Equal(want) {
				t.Fatal("wrong field", f.Name)
			}
		}
		b.Reset()
		if err := s.ExportSelected(&b, o); err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b.Bytes(), []byte("address")) || !bytes.Contains(b.Bytes(), []byte("langs")) {
			t.Fatal(b.String())
		}
		if err := s.ExportSelected(&b, FormDataSelection{}); err == nil {
			t.Fatal("nil selection admitted")
		}
	}
}

func TestFormViewAndCalculated(t *testing.T) {
	doc := editOpen(t, scriptForm())
	f := doc.Form()
	if !f.Field("sum").Calculated() || f.Field("qty").Calculated() || f.Field("price").Calculated() {
		t.Fatal("expected only outputs to be calculated")
	}
	s := f.NewState()
	w := f.Field("qty").Widgets[0]
	if !w.Visible(s, nil, 1) {
		t.Fatal("not visible")
	}
	s.SetHidden(w, true)
	if w.Visible(s, nil, 1) {
		t.Fatal("still visible")
	}
}

func TestValidateFormFormat(t *testing.T) {
	fields := editOpen(t, scriptForm()).Form()
	for _, sample := range []struct{ name, valid, invalid string }{
		{"price", "3.5", "$3.5"}, {"rate", "0,2", "NaN"}, {"when", "2024-02-29", "2023-02-29"}, {"qty", "2", "11"}, {"qty", "7", "text"},
	} {
		f := fields.Field(sample.name)
		if err := f.ValidateFormat(TextValue(sample.valid)); err != nil {
			t.Fatal(err)
		}
		if err := f.ValidateFormat(TextValue(sample.invalid)); !errors.Is(err, ErrInvalidValue) {
			t.Fatalf("%s: %v", sample.name, err)
		}
		if err := f.ValidateFormat(TextValue("")); err != nil {
			t.Fatal(err)
		}
	}
	for _, sample := range []struct {
		spec      formatScript
		good, bad string
	}{
		{formatScript{kind: 's', special: 2}, "(123) 456-7890", "123"},
		{formatScript{kind: 't', pattern: "HH:MM"}, "11:11", "25:00"},
	} {
		f := &Field{Type: FieldText, scripts: fieldScripts{format: &sample.spec}}
		if f.ValidateFormat(TextValue(sample.good)) != nil || f.ValidateFormat(TextValue(sample.bad)) == nil {
			t.Fatal(sample)
		}
	}
}
