package cera

import "iter"

// FilteredOffsets yields disjoint byte intervals of String with the glyphs
// accepted by keep. Separators survive only between accepted characters.
// Offsets always refer to the original page. Rejected text cannot join
// neighboring words or provide context for a hit. ActualText substitutions
// are indivisible, including when layout separates their glyphs.
func (t *PageText) FilteredOffsets(keep func(TextChar) bool) iter.Seq2[int, int] {
	return func(yield func(int, int) bool) {
		plain := t.plainText()
		var blocked map[int32]bool
		for i := range t.Chars {
			c := &t.Chars[i]
			if c.group != 0 && !keep(*c) {
				if blocked == nil {
					blocked = make(map[int32]bool)
				}
				blocked[c.group] = true
			}
		}
		start, end := -1, 0
		for i := range t.Chars {
			c := &t.Chars[i]
			if c.group != 0 && !blocked[c.group] || c.group == 0 && keep(*c) {
				if start < 0 {
					start = int(plain.starts[i])
				}
				end = int(plain.ends[i])
			} else if start >= 0 {
				if end > start && !yield(start, end) {
					return
				}
				start = -1
			}
		}
		if start >= 0 && end > start {
			yield(start, end)
		}
	}
}
