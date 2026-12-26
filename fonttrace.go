package cera

import "errors"

// FontSelector identifies a missing font. Two CJK collections or writing
// modes may use the same BaseFont with incompatible character codes.
type FontSelector struct {
	Name, Ordering string
	Vertical       bool
}

// FontRule binds a selector to one immutable program for this document.
// Rules never override a readable embedded program or Type 3 procedures.
type FontRule struct {
	FontSelector
	Program []byte
}

type ruleProvider struct {
	fallback FontProvider
	programs map[FontSelector][]byte
}

// WithFontRules validates programs before replacing the current view.
// Programs, like those from a regular provider, must not be modified.
func WithFontRules(base FontProvider, rules ...FontRule) (FontProvider, error) {
	if len(rules) == 0 {
		return base, nil
	}
	p := &ruleProvider{fallback: base, programs: make(map[FontSelector][]byte, len(rules))}
	for _, r := range rules {
		if r.Name == "" || p.programs[r.FontSelector] != nil || len(r.Program) == 0 || parseProgram(r.Program) == nil {
			return nil, errors.New("cera: invalid or duplicate font rule")
		}
		p.programs[r.FontSelector] = r.Program
	}
	return p, nil
}

func (p *ruleProvider) Font(req FontRequest) ([]byte, bool) {
	if data, ok := p.programs[FontSelector{req.Name, req.Ordering, req.Vertical}]; ok {
		return data, true
	}
	if p.fallback != nil {
		return p.fallback.Font(req)
	}
	return nil, false
}

// FontSource identifies how the drawing program was obtained.
type FontSource uint8

const (
	FontUnavailable FontSource = iota
	FontEmbedded
	FontProviderMatch
	FontRuleMatch
	FontBuiltIn
)

// FontTrace is an immutable snapshot of the selected program. Encoding is
// the PDF name, "Custom" for a dictionary or stream, empty if implicit.
type FontTrace struct {
	FontSelector
	Type, Encoding, DrawnWith string
	Source                    FontSource
	Unreadable, ToUnicode     bool
}

func (f *Font) trace() *FontTrace {
	f.traceOnce.Do(func() {
		source := FontUnavailable
		switch {
		case f.Type3() || f.program != nil && !f.substituted:
			source = FontEmbedded
		case f.provider != 0:
			source = f.provider
		case f.program != nil:
			source = FontBuiltIn
		}
		f.traced = &FontTrace{FontSelector: FontSelector{f.name, f.ordering, f.vertical}, Type: f.kind, Encoding: f.encodingName, DrawnWith: f.DrawnWith(), Source: source, Unreadable: f.bad, ToUnicode: f.hasToUnicode}
	})
	return f.traced
}

// GlyphInfo reports the actual glyph index after CMap and vertical GSUB
// substitution. Do not infer coverage from the presence of Unicode text:
// a valid ToUnicode entry can refer to an absent glyph, and an empty
// outline can be a real space. Type 3 codes are not font program indices.
func (c TextChar) GlyphInfo() (font FontTrace, gid int, missing bool) {
	if c.trace == nil {
		return FontTrace{}, 0, false
	}
	return *c.trace, int(c.gid), c.trace.Type != "Type3" && (c.gid == 0 || c.trace.Source == FontUnavailable)
}
