package cera

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TextObservation supplies a line recognized independently in the same
// displayed point coordinates as PageText. Its text is not ground truth.
type TextObservation struct {
	Bounds Rect
	Text   string
}

type TextProblem uint8

const (
	UnreadableMapping TextProblem = 1 << iota
	DuplicateGlyphs
	NonPaintingText
	RecognitionConflict
	PossibleDisplacement
)

// TextCheck maps a line to observations without modifying searchable text.
// Empty Range denotes recognition only. OtherBounds identifies a unique
// matching line elsewhere, a hint for review, never an automatic relocation.
type TextCheck struct {
	Range               TextRange
	Bounds, OtherBounds Rect
	Text, Observed      string
	Problems            TextProblem
}

func auditKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}
func overlapScore(a, b Rect) float64 {
	w := min(a.X1, b.X1) - max(a.X0, b.X0)
	h := min(a.Y1, b.Y1) - max(a.Y0, b.Y0)
	if !(w > 0 && h > 0) {
		return 0
	}
	return w * h / min(a.Dx()*a.Dy(), b.Dx()*b.Dy())
}

// AuditText compares one page at a time. On a dense page stop rather than
// report a partial scan as complete. Exact overdraw can be intentional,
// e.g. faux bold. NonPaintingText concerns render mode, not occlusion.
func (t *PageText) AuditText(ctx context.Context, observations []TextObservation) ([]TextCheck, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	limit := errors.New("cera: text audit budget exceeded")
	if len(observations) > 8192 || len(t.Lines) > 32768 || len(t.Chars) > 1<<20 || len(t.Lines)*len(observations) > 16<<20 {
		return nil, limit
	}
	budget := 8 << 20
	out := make([]TextCheck, 0, len(t.Lines)+len(observations))
	positions := make(map[string]int)
	raw := t.String()
	for _, line := range t.Lines {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		span := TextRange{Start: TextPos(line.Start), End: TextPos(line.End)}
		text := strings.TrimSpace(raw[t.Offset(span.Start):t.Offset(span.End)])
		budget -= len(text)
		if budget < 0 {
			return nil, limit
		}
		row := TextCheck{Range: span, Bounds: line.Quad.Bounds(), Text: text}
		for i := line.Start; i < line.End; i++ {
			c := &t.Chars[i]
			if c.Repeated {
				row.Problems |= DuplicateGlyphs
			}
			if c.Mode == TextInvisible || c.Mode == TextClip {
				row.Problems |= NonPaintingText
			}
			if c.Mapping == MappingMissing && c.Text == "" || strings.ContainsRune(c.Text, utf8.RuneError) {
				row.Problems |= UnreadableMapping
			}
		}
		key := auditKey(text)
		if key != "" {
			if _, ok := positions[key]; ok {
				positions[key] = -1
			} else {
				positions[key] = len(out)
			}
		}
		out = append(out, row)
	}
	n := len(out)
	seen := make(map[int]*strings.Builder)
	for _, obs := range observations {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		b := obs.Bounds
		budget -= len(obs.Text)
		if budget < 0 {
			return nil, limit
		}
		if !(b.X0 >= 0 && b.Y0 >= 0 && b.X1 > b.X0 && b.Y1 > b.Y0 && b.X1 <= 1e10 && b.Y1 <= 1e10) || !utf8.ValidString(obs.Text) {
			return nil, errors.New("cera: invalid text observation")
		}
		key := auditKey(obs.Text)
		if key == "" {
			continue
		}
		best, score := -1, 0.35
		for i := 0; i < n; i++ {
			if s := overlapScore(b, out[i].Bounds); s > score {
				best, score = i, s
			}
		}
		if best < 0 {
			row := TextCheck{Observed: obs.Text, Bounds: b}
			if k, ok := positions[key]; ok && k >= 0 {
				row.Problems |= PossibleDisplacement
				row.OtherBounds = out[k].Bounds
			}
			out = append(out, row)
			continue
		}
		value := seen[best]
		if value == nil {
			value = new(strings.Builder)
			seen[best] = value
		} else {
			value.WriteByte(' ')
		}
		value.WriteString(obs.Text)
	}
	for i, s := range seen {
		row := &out[i]
		row.Observed = s.String()
		key := auditKey(row.Observed)
		if key != auditKey(row.Text) {
			row.Problems |= RecognitionConflict
			if k, ok := positions[key]; ok && k >= 0 && k != i {
				row.Problems |= PossibleDisplacement
				row.OtherBounds = out[k].Bounds
			}
		}
	}
	return out, ctx.Err()
}
