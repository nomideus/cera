package cera

import (
	"context"
	"math"
	"slices"
	"strings"
)

// TextChar is one glyph of the text of a page.
type TextChar struct {
	// Revised marks an explicit local transcription in a reading copy.
	Revised bool
	trace   *FontTrace
	gid     int32
	// Text is what the glyph stands for, usually one character; empty when
	// the font does not say. A glyph standing for several characters, such
	// as a ligature, is split into one TextChar per character. Inside a
	// sequence with /ActualText, the first glyph has that text and the
	// others none.
	Text string
	// Code is the character code shown.
	Code int
	// Origin is the pen position of the glyph, Quad the box of its em
	// square (ascent to descent, origin to advance) and Box the bounds of
	// Quad, in points of the displayed page: y down, origin at the top-left
	// corner, after /Rotate and /UserUnit (see Page.DisplayMatrix).
	Origin [2]float64
	Quad   Quad
	Box    Rect
	// Dir is the unit vector the pen moves along, and Advance how far it
	// moves for this glyph, in points, before character and word spacing.
	Dir     [2]float64
	Advance float64
	// Size is the em size in points.
	Size    float64
	Font    string
	Mode    TextMode
	Mapping TextMapping
	// Appearance is one plus the page annotation index, zero for page
	// content. Widget identifies a form appearance.
	Appearance int32
	Widget     bool
	// Repeated reports a coincident copy suppressed during layout.
	Repeated bool
	// MCID is the marked-content identifier of the innermost sequence
	// around the glyph that has one, which ties it to the structure tree
	// of a tagged PDF; -1 when there is none.
	MCID int
	// Artifact reports that the glyph is inside an Artifact sequence:
	// page furniture such as running heads, page numbers or watermarks.
	Artifact bool

	// rtl says that the character reads from the right: the one after it
	// in Chars stands left of it (textbidi.go). On a line with such
	// characters, gapL and gapR say that a word space lies left and right
	// of the character on the page. (Here, they fill the room beside
	// Artifact.)
	rtl, gapL, gapR bool
	interpolated    bool // revised reading without a one-to-one source position
	tracked         bool // character spacing to the next glyph on this baseline
	trackedWord     bool // word gap after wide character spacing
	// group numbers the /ActualText sequence the glyph is in, from 1; 0
	// for none. Its glyphs are selected together.
	group int32
}

// PageText is the text of a page laid out in lines and blocks, in reading
// order. It is not changed after Page.Text returns it and may be used
// from several goroutines.
type PageText struct {
	// Chars are the characters in reading order: the characters of a line
	// follow each other, and the lines of a block. Right-to-left text is
	// in logical order too, the order it is read and typed in, with the
	// letters its presentation forms stand for; on the page the character
	// after one of its characters stands left of it.
	Chars []TextChar
	// Lines are the lines of text, in reading order.
	Lines []TextLine
	// Blocks are the blocks of lines, such as paragraphs or table cells,
	// in reading order.
	Blocks []TextBlock
	// HasActualText reports whether extraction encountered /ActualText,
	// even if ignored, empty or clipped out of the final layout.
	HasActualText bool
	// HasNonPainting reports an invisible, clip-only or transparent run,
	// including runs subsequently removed by layout or PaintedOnly.
	HasNonPainting bool

	omitGaps, joinTracking bool
	plain                  *plainText   // String and offsets, made on first use
	search                 *searchCache // text to search, made on first use
}

// TextLine is a line of text: characters on one baseline, close enough to
// read as one line.
type TextLine struct {
	// Chars[Start:End] of the PageText are the characters of the line.
	Start, End int
	// Quad is the box of the line, from the start of its first character
	// to the end of its last, and from the highest ascent to the lowest
	// descent; Dir is the direction of the text.
	Quad Quad
	Dir  [2]float64
	// Block is the index of the line's block.
	Block int
	// RTL reports a line that reads from right to left, as most of its
	// letters do: its first character is at its right end, at the end of
	// Quad along Dir.
	RTL bool
	// Hyphenated reports that the line ends in a hyphen that breaks a word
	// continued on the next line of the block.
	Hyphenated bool
}

// TextBlock is a block of lines with the same direction, one below the
// other.
type TextBlock struct {
	// Lines[Start:End] of the PageText are the lines of the block.
	Start, End int
	// Bounds is the box around the block.
	Bounds Rect
}

// TextOptions control Page.TextWith.
type TextOptions struct {
	// Layers and Usage select the optional content whose text is
	// extracted, as for RenderOptions.
	Layers *Visibility
	Usage  Usage
	// Annotations selects the annotations whose appearances add text, as
	// for RenderOptions.
	Annotations AnnotMode
	// Form supplies field values, whose generated appearances add text.
	Form *FormState
	// ClipToBox excludes glyphs outside the displayed page box and the
	// current clipping path. It tests glyph boxes, conservatively keeping
	// partial intersections. Partially cropped replacement spans use the
	// text of their remaining glyphs. Invisible OCR text inside is kept.
	ClipToBox bool
	// IgnoreStructure orders the text by its layout alone. Otherwise the
	// structure tree of a tagged PDF orders the blocks it covers.
	IgnoreStructure bool
	// IgnoreActualText keeps the font-decoded text for each glyph instead
	// of replacing a marked sequence with its /ActualText. This lets a
	// redaction review check both readings. Font mappings may themselves
	// be missing or incorrect.
	IgnoreActualText bool
	// PaintedOnly skips invisible and clip-only runs (Tr 3 and 7), and
	// runs with zero constant paint or group opacity. It does not detect
	// occlusion, matching backgrounds or soft masks. For redaction,
	// always check the ordinary reading too.
	PaintedOnly bool
}

// Text extracts the text of the page, including invisible text (such as
// the OCR layer of a scan), and lays it out in lines and blocks.
func (p *Page) Text(ctx context.Context) (*PageText, error) {
	return p.TextWith(ctx, TextOptions{})
}

// TextWith is Text with options. When ctx ends first, the text shown until
// then is laid out and returned with ErrDeadline.
func (p *Page) TextWith(ctx context.Context, opt TextOptions) (*PageText, error) {
	td := &textDevice{ignoreActualText: opt.IgnoreActualText, paintedOnly: opt.PaintedOnly, clipToBox: opt.ClipToBox}
	err := p.RunWith(ctx, td, RunOptions{Scale: 1, Layers: opt.Layers, Usage: opt.Usage, Annotations: opt.Annotations, Form: opt.Form})
	var ranks map[int]int
	if !opt.IgnoreStructure {
		ranks = p.doc.structRanks(p.index)
	}
	t := layoutText(td.finish(), ranks, p.doc.rightToLeft())
	t.HasNonPainting = td.hasNonPainting
	t.HasActualText = td.hasActualText
	return t, err
}

// HasOnlyBodyText reports whether the page shows at least one text glyph
// and every one is ordinary page content with an explicit character
// mapping. It uses the same page, layer and annotation traversal as TextWith
// without building lines, character arrays or a reading order. It returns
// false on ambiguous input, including clipped glyphs, marked replacements,
// artifacts, appearances, nonpainting text and missing or fallback mappings.
// Check visibility and copy permissions separately. Supply the same layer,
// usage and form settings as the target view.
func (p *Page) HasOnlyBodyText(ctx context.Context, opt RunOptions) (bool, error) {
	probe := new(bodyTextProbe)
	td := &textDevice{probe: probe, clipToBox: true}
	if opt.Stats == nil {
		opt.Stats = new(Stats)
	}
	err := p.RunWith(ctx, td, opt)
	return err == nil && probe.found && !probe.mixed && opt.Stats.Errors == 0 && len(opt.Stats.Unsupported) == 0, err
}

type bodyTextProbe struct{ found, mixed bool }

// rightToLeft reports a document that says it reads from right to left
// (/ViewerPreferences /Direction /R2L).
func (d *Document) rightToLeft() bool {
	cat, err := d.r.Catalog()
	if err != nil {
		return false
	}
	dir, _ := d.name(d.dict(cat.Get("ViewerPreferences")).Get("Direction"))
	return dir == "R2L"
}

// String returns the text: lines are separated by a line break, blocks by
// an empty line, and a space stands where characters on a line are further
// apart than a word space. A character the font gives no text for is
// U+FFFD. White space starting a line is left out, and so are lines
// without text, such as the rest of a word whose /ActualText is on an
// earlier line.
func (t *PageText) String() string {
	if len(t.Lines) == 0 && len(t.Chars) > 0 {
		return layoutText(slices.Clone(t.Chars), nil, false).String() // made by hand
	}
	return t.plainText().s
}

// spaceBefore reports whether a word space stands between Chars[i-1] and
// Chars[i] of one line: a gap of more than 0.15 em without a space glyph.
func (t *PageText) spaceBefore(i int) bool {
	prev, next := &t.Chars[i-1], &t.Chars[i]
	return !t.omitGaps && !(t.joinTracking && prev.tracked) && !next.Revised && spaceBetween(prev, next)
}

// spaceBetween reports whether a word space stands between prev and c,
// which follow each other on one line.
func spaceBetween(prev, c *TextChar) bool {
	if isSpace(prev.Text) || isSpace(c.Text) {
		return false
	}
	if prev.rtl || c.rtl {
		// One of them reads from the right, and they need not stand
		// side by side: there is a space where one is left for the next,
		// or where the other is entered.
		left, entered := prev.gapR, c.gapL
		if prev.rtl {
			left = prev.gapL
		}
		if c.rtl {
			entered = c.gapR
		}
		return left || entered
	}
	along := (c.Origin[0]-prev.Origin[0])*prev.Dir[0] + (c.Origin[1]-prev.Origin[1])*prev.Dir[1]
	return along-prev.Advance > 0.15*max(prev.Size, c.Size)
}

// isSpace reports whether s is white space and nothing else.
func isSpace(s string) bool {
	return s != "" && strings.TrimSpace(s) == ""
}

// textDevice collects the text a page shows and draws nothing.
type textDevice struct {
	probe                       *bodyTextProbe
	clipToBox                   bool
	clips                       []textClip
	paintedOnly, hasNonPainting bool
	transparent                 bool
	transparentGroups           int
	tracking, prevSpacing       float64
	ignoreActualText            bool
	hasActualText               bool
	appearance                  int32
	widget                      bool
	chars                       []TextChar
	// mc is the open marked content, innermost last.
	mc []textMarked
	// spans are the /ActualText sequences, numbered from 1 by group.
	spans []actualSpan
}

// textMarked is what an open marked-content sequence says about the
// glyphs inside it, with the sequences around it.
type textMarked struct {
	mcid     int
	artifact bool
	group    int32 // the /ActualText around, 0 for none
	opens    bool  // this sequence has the /ActualText
}

// actualSpan is the /ActualText of the glyphs chars[start:end].
type actualSpan struct {
	text       string
	start, end int
	clipped    bool
}

func (d *textDevice) BeginMarkedContent(mc *MarkedContent) {
	m := textMarked{mcid: -1}
	if n := len(d.mc); n > 0 {
		m = d.mc[n-1]
		m.opens = false
	}
	if mc.MCID >= 0 {
		m.mcid = mc.MCID
	}
	m.artifact = m.artifact || mc.Tag == "Artifact"
	d.hasActualText = d.hasActualText || mc.HasActualText
	if mc.HasActualText && !d.ignoreActualText && m.group == 0 {
		// An /ActualText inside another is replaced with it.
		d.spans = append(d.spans, actualSpan{text: mc.ActualText, start: len(d.chars)})
		m.group, m.opens = int32(len(d.spans)), true
	}
	d.mc = append(d.mc, m)
}

func (d *textDevice) EndMarkedContent() {
	if n := len(d.mc); n > 0 {
		if m := d.mc[n-1]; m.opens {
			d.spans[m.group-1].end = len(d.chars)
		}
		d.mc = d.mc[:n-1]
	}
}

// finish puts the /ActualText on the glyphs it replaces and returns them.
func (d *textDevice) finish() []TextChar {
	for _, m := range d.mc {
		if m.opens {
			d.spans[m.group-1].end = len(d.chars)
		}
	}
	for _, s := range d.spans {
		if s.clipped {
			for i := s.start; i < s.end; i++ {
				d.chars[i].group = 0
			}
		} else if s.end > s.start {
			d.chars[s.start].Text = s.text
			for i := s.start; i < s.end; i++ {
				d.chars[i].Mapping = MappingActualText
			}
			for i := s.start + 1; i < s.end; i++ {
				d.chars[i].Text = ""
			}
		}
	}
	return d.chars
}

func (*textDevice) FillPath(*Path, Matrix, FillRule, *Paint)       {}
func (*textDevice) StrokePath(*Path, Matrix, *StrokeStyle, *Paint) {}
func (*textDevice) FillShading(*Shading, Matrix, *Paint)           {}
func (*textDevice) FillTile(*Tile, Matrix, *Paint)                 {}
func (*textDevice) FillGlyphs(*GlyphRun, *Paint)                   {}
func (*textDevice) DrawImage(*Image, Matrix, *Paint)               {}

func (*textDevice) BeginMask(Rect, Matrix, *SoftMask) {}
func (*textDevice) EndMask()                          {}

func (d *textDevice) BeginGroup(_ Rect, _ Matrix, g *Group) {
	if d.transparentGroups > 0 || g.Alpha == 0 {
		d.transparentGroups++
	}
}

func (d *textDevice) EndGroup() {
	if d.transparentGroups > 0 {
		d.transparentGroups--
	}
}

func (d *textDevice) ShowText(run *GlyphRun, mode TextMode) {
	if d.probe != nil && d.probe.mixed {
		return
	}
	nonPainting := mode == TextInvisible || mode == TextClip || d.transparent || d.transparentGroups > 0
	d.hasNonPainting = d.hasNonPainting || nonPainting
	f := run.Font
	asc, desc := f.Metrics()
	name := f.Name()
	trace := f.trace()
	t3 := f.Type3()
	if need := len(d.chars) + len(run.Glyphs); d.probe == nil && need > cap(d.chars) {
		// Doubled: append grows large slices by a quarter, copying a page
		// of characters many times.
		d.chars = slices.Grow(d.chars, max(need, 2*cap(d.chars))-len(d.chars))
	}
	mc := textMarked{mcid: -1}
	if n := len(d.mc); n > 0 {
		mc = d.mc[n-1]
	}
	var lastGap float64
	for i := range run.Glyphs {
		g := &run.Glyphs[i]
		m := g.M
		c := TextChar{trace: trace, gid: int32(g.GID), Code: g.Code, Font: name, Mode: mode, MCID: mc.mcid, Artifact: mc.artifact, group: mc.group}
		c.Appearance, c.Widget = d.appearance, d.widget
		c.Text, c.Mapping = f.decode(g.Code)
		if c.Text == "" && g.Outline == nil && g.GID != 0 && !t3 {
			c.Text = " " // a blank glyph the font gives no text for, not a missing one
		}
		c.Origin[0], c.Origin[1] = m.Apply(g.Origin[0], g.Origin[1])
		c.Size = math.Sqrt(math.Abs(m.Det()))
		adv := g.Advance
		// The em box in glyph space, ascent side first, and the direction
		// the pen moves.
		q := Quad{[4][2]float64{{0, asc}, {adv, asc}, {0, desc}, {adv, desc}}}
		dx, dy := 1.0, 0.0
		if run.Vertical {
			// An em wide, centred on the pen, from the pen down; the next
			// column is to the left.
			ox, oy := g.Origin[0], g.Origin[1]
			q = Quad{[4][2]float64{{ox + 0.5, oy}, {ox + 0.5, oy - adv}, {ox - 0.5, oy}, {ox - 0.5, oy - adv}}}
			dx, dy = 0, -1
		}
		c.Quad = q.Transform(m)
		c.Box = c.Quad.Bounds()
		if d.probe != nil {
			if nonPainting || c.Appearance != 0 || c.Widget || c.Artifact || c.group != 0 ||
				c.Mapping != MappingEncoding && c.Mapping != MappingToUnicode || d.clipped(c.Box) {
				d.probe.mixed = true
				return
			}
			d.probe.found = true
			continue
		}
		if nonPainting && d.paintedOnly || d.clipped(c.Box) {
			// A partially removed sequence cannot safely supply /ActualText
			// for its remaining glyphs.
			if mc.group != 0 {
				d.spans[mc.group-1].clipped = true
			}
			continue
		}
		ux, uy := m.ApplyVec(dx, dy)
		l := math.Hypot(ux, uy)
		if l > 0 {
			c.Dir = [2]float64{ux / l, uy / l}
			c.Advance = adv * l
		} else {
			c.Dir = [2]float64{1, 0}
		}
		if n := len(d.chars); n > 0 {
			lastGap = d.trackGap(i, &c, lastGap)
		}
		d.prevSpacing = d.tracking * l
		d.chars = append(d.chars, c)
	}
}
