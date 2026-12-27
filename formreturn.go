package cera

import (
	"context"
	"errors"
	"io"
	"strings"
)

// FormReturn is a read-only view of submitted data before calculations or
// defaults are applied. Omitted and explicitly cleared values remain distinct.
// Field and widget page numbers follow cera conventions, starting at zero.
type FormReturn struct {
	Fields  []ReturnedField
	Ignored int
}
type ReturnedField struct {
	Name, Label                           string
	Type                                  FieldType
	Required, Multi, Calculated, ReadOnly bool
	Options                               []string
	Widgets                               []ReturnedWidget
	Present, HasDefault                   bool
	Values, Defaults                      []string
	// Issue is "duplicate", "format", "unsupported" or empty.
	Issue string
}
type ReturnedWidget struct {
	Page   int
	Bounds Rect
}
type ReturnOptions struct {
	Layers *Visibility
	// Data selects an FDF/XFDF submission against this document as template.
	// nil reads the saved document itself.
	Data io.Reader
	XFDF bool
	// Aliases apply only to unknown names in the data. A protected field
	// already in the template cannot be redirected to a different field.
	Aliases map[string]string
}

func (d *Document) CollectForm(ctx context.Context, opt ReturnOptions) (FormReturn, error) {
	var out FormReturn
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if d.Permissions()&PermCopy == 0 {
		return out, ErrNotPermitted
	}
	f := d.Form()
	if f == nil || f.XFA {
		return out, errors.New("cera: expected an AcroForm without XFA")
	}
	layers := opt.Layers
	if layers == nil {
		v := d.Layers().Visibility().AtScale(1)
		layers = &v
	}
	known := map[string]int{}
	for _, field := range f.Fields {
		known[field.Name]++
	}
	data := map[string]formDatum{}
	duplicate := map[string]bool{}
	if opt.Data != nil {
		raw, err := readFormData(opt.Data)
		if err != nil {
			return out, err
		}
		parse := parseFDF
		if opt.XFDF {
			parse = parseXFDF
		}
		list, err := parse(raw)
		if err != nil {
			return out, err
		}
		for _, e := range list {
			name := e.name
			if known[name] == 0 && opt.Aliases[name] != "" {
				name = opt.Aliases[name]
			}
			if _, ok := data[name]; ok {
				duplicate[name] = true
			}
			data[name] = e
		}
	}
	for _, field := range f.Fields {
		if err := ctx.Err(); err != nil {
			return FormReturn{}, err
		}
		if field.Name == "" || field.Type == FieldPushButton || field.Type == FieldSignature || field.Flags&(FfPassword|FfNoExport) != 0 {
			continue
		}
		entry := ReturnedField{Name: field.Name, Label: field.Alt, Type: field.Type, Required: field.Flags&FfRequired != 0, ReadOnly: field.Flags&FfReadOnly != 0, Multi: field.Flags&FfMultiSelect != 0, Calculated: field.Calculated()}
		for _, w := range field.Widgets {
			if w.Page < 0 || w.Flags&AnnotInvisible != 0 || !w.Visible(nil, layers, 1) {
				continue
			}
			p, err := d.Page(w.Page)
			if err != nil {
				return FormReturn{}, err
			}
			bounds := QuadOf(w.Rect).Transform(p.deviceMatrix(1)).Bounds()
			width, height := p.Size()
			bounds = Rect{max(0, bounds.X0), max(0, bounds.Y0), min(width, bounds.X1), min(height, bounds.Y1)}
			if bounds.X0 >= bounds.X1 || bounds.Y0 >= bounds.Y1 {
				continue
			}
			entry.Widgets = append(entry.Widgets, ReturnedWidget{w.Page, bounds})
			if w.OnState != "" {
				entry.Options = append(entry.Options, w.OnState)
			}
		}
		if len(entry.Widgets) == 0 {
			continue
		}
		datum, has := data[field.Name]
		delete(data, field.Name)
		if known[field.Name] > 1 || duplicate[field.Name] {
			entry.Issue = "duplicate"
			out.Fields = append(out.Fields, entry)
			continue
		}
		for _, o := range field.Options {
			entry.Options = append(entry.Options, o.Export)
		}
		entry.HasDefault = field.defaultPresent
		if entry.HasDefault {
			entry.Defaults = returnValues(field, field.Default)
		}
		var value Value
		var err error
		if opt.Data == nil {
			entry.Present = field.savedPresent
			value = field.Saved
		} else if has {
			entry.Present = true
			value, err = returnValue(field, datum)
		}
		if entry.Present {
			if err == nil {
				value, err = field.check(value)
			}
			if err == nil {
				err = field.ValidateFormat(value)
			}
			if err != nil {
				entry.Issue = "format"
			} else {
				entry.Values = returnValues(field, value)
			}
		}
		if field.HasActions && entry.Issue == "" {
			entry.Issue = "unsupported"
		}
		out.Fields = append(out.Fields, entry)
	}
	out.Ignored = len(data)
	if err := ctx.Err(); err != nil {
		return FormReturn{}, err
	}
	return out, nil
}

func returnValue(f *Field, d formDatum) (Value, error) {
	if d.unread != "" {
		return Value{}, ErrInvalidValue
	}
	if len(d.values) == 1 {
		if d.values[0] == "" && (f.Type == FieldRadio || f.Type == FieldCheckBox) {
			return StateValue("Off"), nil
		}
		return TextValue(d.values[0]), nil
	}
	if f.Type != FieldListBox || f.Flags&FfMultiSelect == 0 {
		return Value{}, ErrInvalidValue
	}
	var indices []int
	for _, s := range d.values {
		i := f.option(s)
		if i < 0 {
			return Value{}, ErrInvalidValue
		}
		indices = append(indices, i)
	}
	return ChoiceValue(indices...), nil
}

func returnValues(f *Field, v Value) []string {
	switch v.Kind() {
	case ValueText:
		return []string{strings.Clone(v.Text())}
	case ValueState:
		return []string{v.State()}
	case ValueChoice:
		out := make([]string, 0, len(v.Selected()))
		for _, i := range v.Selected() {
			if i >= 0 && i < len(f.Options) {
				out = append(out, f.Options[i].Export)
			}
		}
		return out
	}
	return nil
}
