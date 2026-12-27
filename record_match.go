package cera

import (
	"cmp"
	"context"
	"errors"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// RecordProbe locates a scalar (auto, right, below or area) or one column
// of a repeating table. All coordinates are fractions of the displayed page.
// Pattern uses Go regexp syntax. Its first capture, when present, is the value.
type RecordProbe struct {
	Labels                     []string
	Relation, Section, Pattern string
	Region                     Rect
}
type RecordSpan struct {
	Text   string
	Bounds Rect
	OCR    bool
	// Page is one-based for cross-page table cells. Zero uses the page being read.
	Page int
}
type RecordTable struct {
	Title   string
	Headers int
	Rows    [][]RecordSpan
}
type RecordPage struct {
	Lines, Headings []RecordSpan
	Tables          []RecordTable
}
type RecordValue struct {
	RecordSpan
	Label, Method string
}
type RecordRow struct {
	// Cells contains *all* viable candidates per probe. Never select a tie
	// implicitly. Empty slots retain the distinction between missing and zero.
	Cells [][]RecordValue
}
type recordMatcher struct {
	RecordProbe
	rx     *regexp.Regexp
	labels []string
}

var errRecordSize = errors.New("cera: record search too large")

func recordKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == ':' || r == '：' {
			return -1
		}
		if r >= 0xff01 && r <= 0xff5e {
			r -= 0xfee0
		}
		return unicode.ToLower(r)
	}, s)
}

func (r recordMatcher) within(b Rect) bool {
	x, y := (b.X0+b.X1)/2, (b.Y0+b.Y1)/2
	if !(x >= 0 && y >= 0 && x <= 1 && y <= 1 && b.X1 > b.X0 && b.Y1 > b.Y0) {
		return false
	}
	a := r.Region
	return a == (Rect{}) || x >= a.X0 && x <= a.X1 && y >= a.Y0 && y <= a.Y1
}
func (r recordMatcher) values(s RecordSpan, page int, label, how string) (out []RecordValue) {
	if !r.within(s.Bounds) || s.Page < 0 {
		return nil
	}
	if s.Page == 0 {
		s.Page = page
	}
	s.Text = strings.TrimSpace(s.Text)
	if s.Text == "" {
		return nil
	}
	if r.rx == nil {
		return []RecordValue{{s, label, how}}
	}
	for _, match := range r.rx.FindAllStringSubmatch(s.Text, 33) {
		v := s
		v.Text = match[min(1, len(match)-1)]
		if v.Text != "" {
			out = append(out, RecordValue{v, label, how})
		}
	}
	return out
}

// Keep byte positions in the original text when folding labels. A prefix
// inside a longer word is not a key (e.g. "Net" in "Network").
func (r recordMatcher) prefix(raw string) (string, string, bool) {
	raw = strings.TrimSpace(raw)
	for _, want := range r.labels {
		n := 0
		for i, c := range raw {
			if c == ':' || c == '：' || unicode.IsSpace(c) {
				continue
			}
			if c >= 0xff01 && c <= 0xff5e {
				c -= 0xfee0
			}
			part := string(unicode.ToLower(c))
			if !strings.HasPrefix(want[n:], part) {
				break
			}
			n += len(part)
			if n == len(want) {
				_, width := utf8.DecodeRuneInString(raw[i:])
				end := i + width
				suffix := raw[end:]
				if suffix == "" || strings.ContainsAny(suffix[:1], ":= \t") || strings.HasPrefix(suffix, "：") || strings.HasPrefix(suffix, "　") {
					return raw[:end], strings.TrimSpace(strings.TrimLeft(suffix, " \t　：:=")), true
				}
				break
			}
		}
	}
	return "", "", false
}

// Compare geometry after resolving inline labels. Whitespace between columns
// and different vendor margins must not require copying a page number or grid.
func (r recordMatcher) near(lines []RecordSpan, i, page int, label string, budget *int) ([]RecordValue, error) {
	a := lines[i].Bounds
	best := math.Inf(1)
	var out []RecordValue
	for j, line := range lines {
		*budget--
		if *budget < 0 {
			return nil, errRecordSize
		}
		if i == j {
			continue
		}
		b := line.Bounds
		dx, dy := b.X0-a.X1, b.Y0-a.Y1
		right := dx >= -0.002 && dx < .45 && min(a.Y1, b.Y1) > max(a.Y0, b.Y0)
		below := dy >= -0.002 && dy < .12 && min(a.X1, b.X1) > max(a.X0, b.X0)
		var distance float64
		var how string
		switch {
		case right && r.Relation != "below":
			distance = math.Abs(dx) + math.Abs(b.Y0-a.Y0)
			how = "right"
		case below && r.Relation != "right":
			distance = math.Abs(dy) + math.Abs(a.X0-b.X0)
			how = "below"
		default:
			continue
		}
		if distance > best+.002 {
			continue
		}
		vals := r.values(line, page, label, how)
		if len(vals) == 0 {
			continue
		}
		if distance < best-.002 {
			out = nil
		}
		best = min(best, distance)
		out = append(out, vals...)
		if len(out) > 32 {
			return nil, errRecordSize
		}
	}
	return out, nil
}

func compileRecordProbes(probes []RecordProbe) ([]recordMatcher, error) {
	if len(probes) == 0 || len(probes) > 64 {
		return nil, errRecordSize
	}
	out := make([]recordMatcher, len(probes))
	for i, p := range probes {
		if len(p.Labels) > 32 || len(p.Section) > 512 || len(p.Pattern) > 512 {
			return nil, errRecordSize
		}
		m := recordMatcher{RecordProbe: p}
		switch p.Relation {
		case "", "auto", "below", "right", "column", "area":
		default:
			return nil, errors.New("cera: unknown record relation")
		}
		if b := p.Region; b != (Rect{}) && !(b.X0 >= 0 && b.Y0 >= 0 && b.X1 <= 1 && b.Y1 <= 1 && b.X1 > b.X0 && b.Y1 > b.Y0) {
			return nil, errors.New("cera: invalid record region")
		}
		if p.Pattern != "" {
			rx, err := regexp.Compile(p.Pattern)
			if err != nil {
				return nil, err
			}
			if rx.NumSubexp() > 8 {
				return nil, errRecordSize
			}
			m.rx = rx
		}
		for _, s := range p.Labels {
			if len(s) > 256 {
				return nil, errRecordSize
			}
			if v := recordKey(s); v != "" {
				m.labels = append(m.labels, v)
			}
		}
		if len(m.labels) == 0 && p.Relation != "area" {
			return nil, errors.New("cera: missing record label")
		}
		slices.SortStableFunc(m.labels, func(a, b string) int { return len(b) - len(a) })
		out[i] = m
	}
	return out, nil
}

// LocateRecords pulls one page at a time. The provider controls which
// layers, OCR observations, tagged headings and tables are authorized.
// A table must be supplied only on its first page. A document scalar is
// joined to every matching detail row even if the scalar appears later.
func LocateRecords(ctx context.Context, probes []RecordProbe, count int, load func(context.Context, int) (RecordPage, error)) ([]RecordRow, error) {
	match, err := compileRecordProbes(probes)
	if err != nil {
		return nil, err
	}
	if load == nil || count < 1 || count > 10000 {
		return nil, errRecordSize
	}
	var rows []RecordRow
	scalars := make([][]RecordValue, len(match))
	previous := ""
	budget := 16000000
	textLeft := 32 << 20
	for n := 1; n <= count; n++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		page, err := load(ctx, n)
		if err != nil {
			return nil, err
		}
		if len(page.Lines) > 32768 || len(page.Headings) > 4096 || len(page.Tables) > 256 {
			return nil, errRecordSize
		}
		headings := slices.Clone(page.Headings)
		slices.SortStableFunc(headings, func(a, b RecordSpan) int { return cmp.Compare(a.Bounds.Y0, b.Bounds.Y0) })
		for _, set := range [][]RecordSpan{page.Lines, headings} {
			for _, s := range set {
				textLeft -= len(s.Text)
				if textLeft < 0 || len(s.Text) > 65536 {
					return nil, errRecordSize
				}
			}
		}
		section := func(y float64) string {
			j := sort.Search(len(headings), func(j int) bool { return headings[j].Bounds.Y0 > y })
			if j == 0 {
				return previous
			}
			return headings[j-1].Text
		}
		for k, m := range match {
			if m.Relation == "column" {
				continue
			}
			for i, s := range page.Lines {
				if i%128 == 0 && ctx.Err() != nil {
					return nil, ctx.Err()
				}
				budget--
				if budget < 0 {
					return nil, errRecordSize
				}
				if !m.within(s.Bounds) || m.Section != "" && !strings.Contains(recordKey(section(s.Bounds.Y0)), recordKey(m.Section)) {
					continue
				}
				var vals []RecordValue
				if m.Relation == "area" {
					vals = m.values(s, n, "", "area")
				} else if label, inline, ok := m.prefix(s.Text); ok {
					if inline != "" && m.Relation != "below" {
						s.Text = inline
						vals = m.values(s, n, label, "inline")
					} else {
						vals, err = m.near(page.Lines, i, n, label, &budget)
						if err != nil {
							return nil, err
						}
					}
				}
				scalars[k] = append(scalars[k], vals...)
				if len(scalars[k]) > 32 {
					return nil, errRecordSize
				}
			}
		}
		for _, table := range page.Tables {
			if len(table.Title) > 4096 {
				return nil, errRecordSize
			}
			if len(table.Rows) < 2 {
				continue
			}
			if table.Headers < 0 || table.Headers > len(table.Rows) || len(table.Rows) > 8192 {
				return nil, errRecordSize
			}
			headers := max(1, table.Headers)
			var y float64
			cols := make([][]int, len(match))
			found := false
			for i, row := range table.Rows {
				if i%128 == 0 && ctx.Err() != nil {
					return nil, ctx.Err()
				}
				if len(row) > 256 {
					return nil, errRecordSize
				}
				if i == 0 && len(row) > 0 {
					y = row[0].Bounds.Y0
				}
				for j, cell := range row {
					textLeft -= len(cell.Text)
					if textLeft < 0 || len(cell.Text) > 65536 || cell.Page > count {
						return nil, errRecordSize
					}
					if i >= headers {
						continue
					}
					name := recordKey(cell.Text)
					for k, m := range match {
						budget--
						if budget < 0 {
							return nil, errRecordSize
						}
						if m.Relation != "column" || !slices.Contains(m.labels, name) {
							continue
						}
						if m.Section != "" && !strings.Contains(recordKey(table.Title+" "+section(y)), recordKey(m.Section)) {
							continue
						}
						if !slices.Contains(cols[k], j) {
							cols[k] = append(cols[k], j)
						}
						found = true
					}
				}
			}
			if !found {
				continue
			}
			for rownum, row := range table.Rows[headers:] {
				if rownum%128 == 0 && ctx.Err() != nil {
					return nil, ctx.Err()
				}
				rec := RecordRow{Cells: make([][]RecordValue, len(match))}
				has := false
				for k, indices := range cols {
					for _, j := range indices {
						if j >= len(row) {
							continue
						}
						c := row[j]
						vals := match[k].values(c, n, match[k].Labels[0], "column")
						rec.Cells[k] = append(rec.Cells[k], vals...)
						if len(rec.Cells[k]) > 32 {
							return nil, errRecordSize
						}
						// A populated row that fails validation still needs review.
						has = has || (match[k].within(c.Bounds) && strings.TrimSpace(c.Text) != "")
					}
				}
				if has {
					rows = append(rows, rec)
				}
				if len(rows) > 4096 || len(rows)*len(match) > 65536 {
					return nil, errRecordSize
				}
			}
		}
		previous = section(1)
	}
	if len(rows) == 0 {
		rows = []RecordRow{{Cells: make([][]RecordValue, len(match))}}
	}
	for _, r := range rows {
		for i, p := range match {
			if p.Relation != "column" {
				r.Cells[i] = scalars[i]
			}
		}
	}
	return rows, ctx.Err()
}
