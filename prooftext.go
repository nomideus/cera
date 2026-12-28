package cera

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// LineRevision binds an explicit transcription to one original line.
// Line is zero based. Both the original text and its displayed bounds must match.
type LineRevision struct {
	Line           int
	Bounds         Rect
	Original, Text string
}

// Revised returns an immutable reading copy, never changing a glyph, search
// cache or stream in the original. A changed-length line has interpolated
// character positions, within the same line box. It cannot cross structural
// or visibility boundaries. Original text remains available to the caller.
func (t *PageText) Revised(ctx context.Context, changes []LineRevision) (*PageText, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return t, nil
	}
	bad := errors.New("cera: invalid or stale line correction")
	if len(changes) > 4096 || len(t.Chars) > 1<<20 {
		return nil, bad
	}
	byLine := map[int]LineRevision{}
	limit := 1 << 20
	for _, r := range changes {
		limit -= len(r.Text)
		if _, duplicate := byLine[r.Line]; duplicate || limit < 0 || r.Line < 0 || r.Line >= len(t.Lines) || !utf8.ValidString(r.Text) || strings.TrimSpace(r.Text) == "" || strings.IndexFunc(r.Text, unicode.IsControl) >= 0 {
			return nil, bad
		}
		byLine[r.Line] = r
	}
	out := &PageText{Lines: slices.Clone(t.Lines), Blocks: slices.Clone(t.Blocks), Chars: make([]TextChar, 0, len(t.Chars)), plain: new(plainText), search: new(searchCache)}
	out.HasActualText = t.HasActualText
	out.HasNonPainting = t.HasNonPainting
	raw := t.String()
	for i, line := range t.Lines {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		out.Lines[i].Start = len(out.Chars)
		chars := t.Chars[line.Start:line.End]
		if change, ok := byLine[i]; ok {
			b := line.Quad.Bounds()
			if len(chars) == 0 || strings.TrimSpace(raw[t.Offset(TextPos(line.Start)):t.Offset(TextPos(line.End))]) != change.Original || !(math.Abs(b.X0-change.Bounds.X0) < 1e-5 && math.Abs(b.Y0-change.Bounds.Y0) < 1e-5 && math.Abs(b.X1-change.Bounds.X1) < 1e-5 && math.Abs(b.Y1-change.Bounds.Y1) < 1e-5) {
				return nil, bad
			}
			runes := []rune(change.Text)
			base := chars[0]
			exact := len(runes) == len(chars)
			for j, c := range chars {
				if c.Appearance != 0 || c.group != 0 {
					return nil, errors.New("cera: cannot revise an appearance or ActualText span")
				}
				// A reviewer can remove layout-inferred gaps without
				// changing any of the source glyphs or their positions.
				if exact && isSpace(c.Text) != unicode.IsSpace(runes[j]) {
					exact = false
				}
			}
			if !exact {
				letters := 0
				for _, r := range runes {
					if !unicode.IsSpace(r) {
						letters++
					}
				}
				for _, c := range chars {
					if c.MCID != base.MCID || (c.Mode != base.Mode && letters != len(chars)) || c.Artifact != base.Artifact || c.rtl || line.RTL {
						return nil, errors.New("cera: cannot redistribute a mixed content line")
					}
				}
			}
			source := 0
			for j, r := range runes {
				c := base
				if exact {
					c = chars[j]
				} else {
					// Inserted separators must not make non-painting text visible.
					c.interpolated = true
					c.Mode = chars[min(source, len(chars)-1)].Mode
					if !unicode.IsSpace(r) {
						source++
					}
					f, g := float64(j)/float64(len(runes)), float64(j+1)/float64(len(runes))
					q := line.Quad.P
					c.Quad = Quad{[4][2]float64{along(q[0], q[1], f), along(q[0], q[1], g), along(q[2], q[3], f), along(q[2], q[3], g)}}
					c.Box = c.Quad.Bounds()
					c.Origin = along(base.Origin, [2]float64{base.Origin[0] + q[1][0] - q[0][0], base.Origin[1] + q[1][1] - q[0][1]}, f)
					c.Advance = vectorDistance(c.Quad.P[0], c.Quad.P[1])
					c.Dir = line.Dir
				}
				c.Text = string(r)
				c.Revised = true
				out.Chars = append(out.Chars, c)
			}
			out.Lines[i].Hyphenated = false
		} else {
			out.Chars = append(out.Chars, chars...)
		}
		out.Lines[i].End = len(out.Chars)
	}
	return out, nil
}
