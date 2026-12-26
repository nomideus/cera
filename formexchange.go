package cera

import (
	"errors"
	"io"
)

// Calculated distinguishes automatic output fields from editable inputs
// whose [Field.Computed] only indicates formatting or validation.
func (f *Field) Calculated() bool { return f.scripts.calc != nil }

// Visible reports visibility in a viewer, independent of the viewport.
// Layers should be the view's active visibility, or the document default
// obtained from LayerConfig.Visibility. With nil layers, optional content
// is excluded. Pass nil state to use the document's initial hidden flags.
func (w *Widget) Visible(s *FormState, layers *Visibility, scale float64) bool {
	return !s.Hidden(w) && w.Flags&AnnotNoView == 0 && (w.oc == nil || layers != nil && w.oc.eval(layers, normScale(scale)))
}

// FormDataSelection restricts direct import and export to selected fields.
// Password and NoExport fields are always excluded. A nil Allow admits no
// fields. Calculations triggered by imports still run as in SetValue.
type FormDataSelection struct {
	XFDF  bool
	Allow func(*Field) bool
}

func (o FormDataSelection) accepts(f *Field) bool {
	return f.Flags&FfNoExport == 0 && !(f.Type == FieldText && f.Flags&FfPassword != 0) && o.Allow != nil && o.Allow(f)
}

// ExportSelected writes only the permitted values to FDF or XFDF.
func (s *FormState) ExportSelected(w io.Writer, o FormDataSelection) error {
	if o.Allow == nil {
		return errors.New("cera: missing field selection")
	}
	data := s.filteredData(o.accepts)
	if o.XFDF {
		return s.writeXFDF(w, data)
	}
	return s.writeFDF(w, data)
}

// ImportSelected applies permitted fields to s and reports unknown,
// excluded and invalid fields in a [FormDataError]. Use a scratch state
// when a user must review changes before applying them.
func (s *FormState) ImportSelected(r io.Reader, o FormDataSelection) error {
	if o.Allow == nil {
		return errors.New("cera: missing field selection")
	}
	b, err := readFormData(r)
	if err != nil {
		return err
	}
	parse := parseFDF
	if o.XFDF {
		parse = parseXFDF
	}
	data, err := parse(b)
	if err != nil {
		return err
	}
	return s.setData(data, o.accepts)
}
