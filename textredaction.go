package cera

import "math"

// trackGap recognizes declared character spacing and regular TJ tracking
// before lines are formed. A large Tc can otherwise put every character
// of the same word in its own column. Do not join independent columns or
// erase an extra word-sized movement after the final tracked glyph.
func (d *textDevice) trackGap(inRun int, c *TextChar, lastGap float64) float64 {
	n := len(d.chars)
	prev := &d.chars[n-1]
	if inRun == 0 && d.prevSpacing == 0 || !sameDir(prev.Dir, c.Dir) {
		return 0
	}
	f := frame{prev.Dir}
	delta := [2]float64{c.Origin[0] - prev.Origin[0], c.Origin[1] - prev.Origin[1]}
	size := max(prev.Size, c.Size)
	gap := f.u(delta) - prev.Advance
	if size <= 0 || gap <= .15*size || math.Abs(f.v(delta)) > .05*size {
		return 0
	}
	prev.trackedWord = gap > lineGapEm*size && math.Abs(gap-d.prevSpacing) <= lineGapEm*size
	if isSpace(prev.Text) || isSpace(c.Text) {
		return 0
	}
	// A TJ adjustment just over the layout threshold can split a word.
	// Wider adjustments must be declared as Tc or repeat on adjacent
	// glyphs in the same show operation. An isolated word gap stays.
	if math.Abs(gap-d.prevSpacing) <= .15*size || inRun > 0 && gap <= .2*size {
		prev.tracked = true
	}
	if inRun > 1 && n >= 2 && lastGap > 0 && math.Abs(gap-lastGap) <= .02*size {
		d.chars[n-2].tracked, prev.tracked = true, true
	}
	return gap
}

// JoinTrackedText returns the glyph reading for redaction while retaining
// word boundaries. Only declared or inferred character tracking is joined.
// Explicit spaces, independently positioned words and line breaks remain.
func (t *PageText) JoinTrackedText() *PageText {
	if t.joinTracking {
		return t
	}
	for i := range t.Chars {
		if t.Chars[i].tracked {
			view := *t
			view.joinTracking = true
			view.plain, view.search = new(plainText), new(searchCache)
			return &view
		}
	}
	return t
}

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
