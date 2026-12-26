package cera

import (
	"errors"
	"fmt"
	"strings"

	"github.com/timzifer/cera/internal/cmyk"
	"github.com/timzifer/cera/internal/pdf"
)

// OutputCondition is a PDF declaration, not a guarantee that the requested
// profile can be used. Scope is "page" or "document".
type OutputCondition struct {
	Scope, Subtype, Identifier, Description string
	Active                                  bool
}

// ICCStatus describes the DeviceCMYK conversion. Embedded ICCBased spaces
// can use their own profiles. ReverseTable reports support for converting
// RGB to CMYK with the selected profile's B2A table.
type ICCStatus struct {
	Source       string // page, document, bundled, custom or naive
	Conditions   []OutputCondition
	Fallback     []string
	ReverseTable bool
}

// ProofView makes an independent read view with a different DeviceCMYK
// conversion, over the same immutable file. A nil profile selects bundled
// SWOP. Invalid or unsupported CMYK profiles are rejected, never replaced
// silently. Keep the original reader available while using the view.
func (d *Document) ProofView(profile []byte) (view *Document, err error) {
	defer recoverPanic(&err)
	if len(profile) > 32<<20 {
		return nil, errors.New("cera: proof profile exceeds 32 MiB")
	}
	v := newDocument(d.r)
	v.sourceID = d.sourceID
	v.imgs, v.sharedCache, v.fontProvider = d.imgs, true, d.fontProvider
	v.ignoreIntent = true
	if profile != nil {
		t, err := cmyk.Load(profile)
		if err != nil {
			return nil, fmt.Errorf("cera: proof profile: %w", err)
		}
		v.devCMYK = &colorSpace{kind: csCMYK, n: 4, cmyk: t}
	}
	v.dropWithCache()
	return v, nil
}

func conditionText(s string) string {
	if len(s) > 512 {
		s = s[:512]
	}
	return strings.ToValidUTF8(s, "�")
}

// ICCStatus follows the same intent-selection rules as page drawing,
// including the page override and the document fallback for invalid data.
func (p *Page) ICCStatus() (out ICCStatus, err error) {
	defer recoverPanic(&err)
	d := p.doc
	cat, err := d.r.Catalog()
	if err != nil {
		return out, err
	}
	effective, _ := p.cmykDoc().deviceCMYK()
	if effective.cmyk != nil {
		profile := effective.cmyk.Profile()
		out.ReverseTable = profile != nil && profile.B2A != nil
	}
	switch {
	case d.naiveCMYK:
		out.Source = "naive"
	case d.devCMYK != nil:
		out.Source = "custom"
	case d.ignoreIntent:
		out.Source = "bundled"
	}
	collect := func(scope string, o pdf.Object) {
		list, _ := d.resolve(o).Array()
		if len(list) == 0 {
			return
		}
		active := -1
		if out.Source == "" {
			cs, reason, i := d.intentChoice(o)
			switch {
			case cs != nil:
				out.Source, active = scope, i
			case reason != "":
				out.Fallback = append(out.Fallback, scope+":"+reason)
			default:
				out.Fallback = append(out.Fallback, scope+":no-cmyk")
			}
		}
		for i, item := range list[:min(len(list), maxIntents)] {
			it := d.dict(item)
			kind, _ := d.name(it.Get("S"))
			field := func(k pdf.Name) string { return conditionText(textString(d.resolve(it.Get(k)))) }
			out.Conditions = append(out.Conditions, OutputCondition{Scope: scope, Active: i == active, Subtype: conditionText(string(kind)), Identifier: field("OutputConditionIdentifier"), Description: field("OutputCondition")})
		}
	}
	collect("page", p.dict.Get("OutputIntents"))
	collect("document", cat.Get("OutputIntents"))
	if out.Source == "" {
		out.Source = "bundled"
		if len(out.Fallback) == 0 {
			out.Fallback = []string{"no-output-intent"}
		}
	}
	return out, nil
}
