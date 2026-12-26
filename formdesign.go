package cera

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/timzifer/cera/internal/pdf"
	"github.com/timzifer/cera/internal/pdfedit"
)

// FieldChange updates one existing field without deleting and re-creating
// it. Rectangles are in displayed points of each widget's own page and
// indexed by position in Field.Widgets. An omitted property is preserved.
type FieldChange struct {
	Alt        *string
	Required   *bool
	Rectangles map[int]Rect
}

func (e *Editor) ChangeField(name string, change FieldChange) error {
	if e.base == nil || e.delFields[name] {
		return errors.New("cera: missing field")
	}
	f := e.base.Form().Field(name)
	if f == nil || f.ref.Num <= 0 {
		return fmt.Errorf("cera: no indirect field %q", name)
	}
	if e.base.signing().signed {
		return ErrSigned
	}
	if f.Flags&FfReadOnly != 0 {
		return ErrLocked
	}
	if e.base.Permissions()&PermModify == 0 {
		return ErrNotPermitted
	}
	delta := FieldChange{Rectangles: make(map[int]Rect)}
	if change.Required != nil {
		delta.Required = new(*change.Required)
	}
	if change.Alt != nil {
		delta.Alt = new(*change.Alt)
	}
	for i, b := range change.Rectangles {
		if i < 0 || i >= len(f.Widgets) {
			return fmt.Errorf("cera: widget index %d out of range", i)
		}
		widget := f.Widgets[i]
		if widget.ref.Num <= 0 || widget.Flags&(AnnotLocked|AnnotReadOnly|AnnotLockedContents) != 0 {
			return ErrLocked
		}
		page, err := e.base.Page(widget.Page)
		if err != nil {
			return err
		}
		w, h := page.Size()
		inv, ok := page.DisplayMatrix().Invert()
		if !ok || !(b.X0 >= 0 && b.Y0 >= 0 && b.X1 <= w+1e-6 && b.Y1 <= h+1e-6 && b.Dx() > 0 && b.Dy() > 0) {
			return errors.New("cera: widget outside page")
		}
		delta.Rectangles[i] = QuadOf(b).Transform(inv).Bounds()
	}
	if e.changeFields == nil {
		e.changeFields = make(map[*Field]FieldChange)
	}
	e.changeFields[f] = delta
	return nil
}

func (e *Editor) changeFieldPlan(doc *pdfedit.Doc, f *Field) {
	delta, ok := e.changeFields[f]
	if !ok || e.delFields[f.Name] {
		return
	}
	set := []pdf.Entry{}
	if delta.Required != nil {
		flags := f.Flags &^ FfRequired
		if *delta.Required {
			flags |= FfRequired
		}
		set = append(set, pdf.Entry{Key: "Ff", Val: pdf.Integer(int64(flags))})
	}
	if delta.Alt != nil {
		set = append(set, pdf.Entry{Key: "TU", Val: pdf.String(encodeText(*delta.Alt))})
	}
	for i, w := range f.Widgets {
		if r, ok := delta.Rectangles[i]; ok {
			entry := pdf.Entry{Key: "Rect", Val: rectArray(r)}
			if w.ref == f.ref {
				set = append(set, entry)
			} else {
				doc.Patches = append(doc.Patches, pdfedit.Patch{Ref: w.ref, Set: []pdf.Entry{entry}})
			}
		}
	}
	if len(set) > 0 {
		doc.Patches = append(doc.Patches, pdfedit.Patch{Ref: f.ref, Set: set})
	}
}

// FieldRules is a restricted set of Acrobat functions understood by
// FormState. No arbitrary expressions or script bodies are accepted.
type FieldRules struct {
	Format    string // "", "date" (yyyy-mm-dd), "number", "currency" (¥), "percent"
	Decimals  int
	Min, Max  *float64
	Calculate string   // "", SUM, PRD, AVG, MIN, MAX
	Names     []string // operands in calculation order
}

func (r *FieldRules) actions(name string) (pdf.Object, error) {
	var entries []pdf.Entry
	add := func(key pdf.Name, call string) {
		v := pdf.NewDict(pdf.Entry{Key: "S", Val: pdf.Name("JavaScript").Object()}, pdf.Entry{Key: "JS", Val: pdf.String(encodeText(call))})
		entries = append(entries, pdf.Entry{Key: key, Val: v.Object()})
	}
	if r.Decimals < 0 || r.Decimals > 20 {
		return pdf.Object{}, errors.New("cera: invalid decimal places")
	}
	switch r.Format {
	case "":
	case "date":
		add("F", `AFDate_FormatEx("yyyy-mm-dd");`)
	case "number", "currency":
		currency := ""
		if r.Format == "currency" {
			currency = "¥"
		}
		add("F", fmt.Sprintf(`AFNumber_Format(%d,0,0,0,%q,true);`, r.Decimals, currency))
	case "percent":
		add("F", fmt.Sprintf("AFPercent_Format(%d,0);", r.Decimals))
	default:
		return pdf.Object{}, errors.New("cera: invalid field format")
	}
	if r.Min != nil || r.Max != nil {
		var lo, hi float64
		if r.Min != nil {
			lo = *r.Min
		}
		if r.Max != nil {
			hi = *r.Max
		}
		if r.Format == "date" || math.IsNaN(lo) || math.IsNaN(hi) || math.IsInf(lo, 0) || math.IsInf(hi, 0) || r.Min != nil && r.Max != nil && lo > hi {
			return pdf.Object{}, errors.New("cera: invalid field range")
		}
		add("V", fmt.Sprintf("AFRange_Validate(%t,%g,%t,%g);", r.Min != nil, lo, r.Max != nil, hi))
	}
	if r.Calculate != "" || len(r.Names) > 0 {
		if !slices.Contains([]string{"SUM", "PRD", "AVG", "MIN", "MAX"}, r.Calculate) || len(r.Names) == 0 || len(r.Names) > 256 || r.Format == "date" {
			return pdf.Object{}, errors.New("cera: invalid calculation")
		}
		var quoted []string
		for _, s := range r.Names {
			if s == "" || len(s) > 256 || s == name || strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
				return pdf.Object{}, errors.New("cera: invalid field operand")
			}
			quoted = append(quoted, strconv.Quote(s))
		}
		add("C", fmt.Sprintf(`AFSimple_Calculate("%s",[%s]);`, r.Calculate, strings.Join(quoted, ",")))
	}
	if len(entries) == 0 {
		return pdf.Object{}, errors.New("cera: missing field rules")
	}
	return pdf.NewDict(entries...).Object(), nil
}

// CalculationInputs lists the fields a supported calculation reads,
// expanding any references to groups of fields.
func (f *Field) CalculationInputs() []string {
	if f == nil || f.scripts.calc == nil || f.form == nil {
		return nil
	}
	var names []string
	for _, operand := range f.scripts.calc.names {
		for _, source := range f.form.named(operand) {
			names = append(names, source.Name)
		}
	}
	return names
}
