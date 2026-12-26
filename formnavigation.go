package cera

import (
	"maps"
	"slices"
)

// TabOrder returns the visible, editable widgets in the document's tab
// order. Each populated page is sorted once, including when walking backwards.
func (d *Document) TabOrder(state *FormState, layers *Visibility) []*Widget {
	f := d.Form()
	if f == nil || state != nil && state.Form() != f {
		return nil
	}
	var out []*Widget
	for _, n := range slices.Sorted(maps.Keys(f.pages)) {
		if n < 0 || n >= d.NumPages() {
			continue
		}
		for _, w := range d.tabOrder(f, n) {
			if w.Field.Flags&FfReadOnly == 0 && w.Visible(state, layers, 1) {
				out = append(out, w)
			}
		}
	}
	return out
}

// FieldsFor returns the terminal fields selected by a reset or submission,
// resolving parent names and exclusions. Hosts may narrow them further.
func (a WidgetAction) FieldsFor(f *Form) []*Field {
	if a.Kind != "ResetForm" && a.Kind != "SubmitForm" {
		return nil
	}
	return a.fields(f)
}

// CanShow reports that some push button has an explicit show action for w.
// It does not change visibility. Hosts use it to distinguish initially
// hidden inputs from fields that never have an interactive representation.
func (f *Form) CanShow(w *Widget) bool {
	if f == nil || w == nil || w.Field == nil || w.Field.form != f {
		return false
	}
	f.showOnce.Do(func() {
		s := f.NewState()
		for _, field := range f.Fields {
			if field.Type != FieldPushButton || field.Flags&FfReadOnly != 0 {
				continue
			}
			for _, button := range field.Widgets {
				if button.Flags&AnnotNoView != 0 || button.Page < 0 {
					continue
				}
				for _, a := range button.Actions {
					if a.Kind == "Hide" && !a.Hide {
						s.Do(a)
					}
				}
			}
		}
		f.showable = s.hidden()
	})
	_, ok := f.showable[w]
	return ok
}
