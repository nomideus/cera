package cera

// WithoutInferredSpaces returns a second reading for checking text whose
// character spacing (Tc) or positioning (TJ) resembles word spaces. Explicit
// spaces, line boundaries, source positions and replacement groups remain.
// Use the returned reading's own byte offsets. The two readings may share
// immutable data and are identical when no spaces were inferred.
func (t *PageText) WithoutInferredSpaces() *PageText {
	for _, line := range t.Lines {
		for i := line.Start + 1; i < line.End; i++ {
			if t.spaceBefore(i) {
				view := *t
				view.omitGaps = true
				view.plain, view.search = new(plainText), new(searchCache)
				return &view
			}
		}
	}
	return t
}

// RedactionQuads covers the original glyph positions for a match. Where
// a transcription was redistributed across a line, the entire original
// line is the smallest reliably known source area. Ordinary highlighting
// still uses the interpolated positions returned by Quads.
func (t *PageText) RedactionQuads(r TextRange) []Quad {
	if r.Empty() || r.Start < 0 || int(r.End) > len(t.Chars) {
		return nil
	}
	r = t.wholeGroups(r)
	if t.Chars[r.Start].interpolated {
		r.Start = TextPos(t.Lines[t.lineOf(int(r.Start))].Start)
	}
	if t.Chars[r.End-1].interpolated {
		r.End = TextPos(t.Lines[t.lineOf(int(r.End-1))].End)
	}
	return t.Quads(r)
}
