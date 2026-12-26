package cera

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

type xfReview struct {
	XMLName xml.Name `xml:"xfdf"`
	NS      string   `xml:"xmlns,attr"`
	Space   string   `xml:"xml:space,attr,omitempty"`
	Annots  struct {
		Marks []xfMark `xml:",any"`
	} `xml:"annots"`
}

type xfMark struct {
	XMLName    xml.Name
	Page       *int     `xml:"page,attr"`
	Rect       string   `xml:"rect,attr"`
	Name       string   `xml:"name,attr,omitempty"`
	Author     string   `xml:"title,attr,omitempty"`
	Subject    string   `xml:"subject,attr,omitempty"`
	Created    string   `xml:"creationdate,attr,omitempty"`
	Modified   string   `xml:"date,attr,omitempty"`
	Intent     string   `xml:"intent,attr,omitempty"`
	Flags      string   `xml:"flags,attr,omitempty"`
	Color      string   `xml:"color,attr,omitempty"`
	Interior   string   `xml:"interior-color,attr,omitempty"`
	Width      *float64 `xml:"width,attr,omitempty"`
	Opacity    *float64 `xml:"opacity,attr,omitempty"`
	Style      string   `xml:"style,attr,omitempty"`
	Dash       string   `xml:"dashes,attr,omitempty"`
	Coords     string   `xml:"coords,attr,omitempty"`
	LineStart  string   `xml:"start,attr,omitempty"`
	LineEnd    string   `xml:"end,attr,omitempty"`
	Head       string   `xml:"head,attr,omitempty"`
	Tail       string   `xml:"tail,attr,omitempty"`
	Callout    string   `xml:"callout,attr,omitempty"`
	Icon       string   `xml:"icon,attr,omitempty"`
	State      string   `xml:"state,attr,omitempty"`
	StateModel string   `xml:"statemodel,attr,omitempty"`
	Parent     string   `xml:"inreplyto,attr,omitempty"`
	ReplyType  string   `xml:"replyType,attr,omitempty"`
	Alignment  string   `xml:"justification,attr,omitempty"`
	Contents   string   `xml:"contents,omitempty"`
	Vertices   string   `xml:"vertices,omitempty"`
	Ink        *xfInk   `xml:"inklist,omitempty"`
	Appearance string   `xml:"defaultappearance,omitempty"`
	Popup      *xfPopup `xml:"popup,omitempty"`
	// This extension holds only selected characters, no nearby context.
	Quote string `xml:"muwork-quote,attr,omitempty"`
}

type xfInk struct {
	Gestures []string `xml:"gesture"`
}
type xfPopup struct {
	Rect string `xml:"rect,attr"`
	Open bool   `xml:"open,attr"`
}

var xfKinds = map[string]string{
	"text": "Text", "freetext": "FreeText", "line": "Line", "square": "Square", "circle": "Circle",
	"polygon": "Polygon", "polyline": "PolyLine", "highlight": "Highlight", "underline": "Underline",
	"squiggly": "Squiggly", "strikeout": "StrikeOut", "caret": "Caret", "stamp": "Stamp", "ink": "Ink",
}
var xfFlags = []string{"invisible", "hidden", "print", "nozoom", "norotate", "noview", "readonly", "locked", "togglenoview", "lockedcontents"}
var xfStyles = []string{"solid", "dash", "bevelled", "inset", "underline"}
var xfAlign = []string{"left", "center", "right"}

// WriteReviewXFDF writes review markup only, never form data or actions.
// XML uses zero-based pages and PDF default user-space coordinates.
func (d *Document) WriteReviewXFDF(ctx context.Context, w io.Writer, items []ReviewItem) error {
	if d.Permissions()&PermCopy == 0 {
		return ErrNotPermitted
	}
	if len(items) > maxReviewItems {
		return errors.New("cera: too many review items")
	}
	ordered, err := orderReview(items)
	if err != nil {
		return err
	}
	doc := xfReview{NS: xfdfNS, Space: "preserve"}
	var size int
	for _, r := range ordered {
		if err := ctx.Err(); err != nil {
			return err
		}
		p, err := d.Page(r.Page)
		if err != nil {
			return err
		}
		if err := r.check(); err != nil {
			return err
		}
		inv, ok := p.DisplayMatrix().Invert()
		if !ok {
			return errors.New("cera: invalid review page")
		}
		x := xfEncode(r.Mapped(inv))
		size += len(x.Contents) + len(x.Quote) + len(x.Coords) + len(x.Vertices) + len(x.Callout)
		if x.Ink != nil {
			for _, g := range x.Ink.Gestures {
				size += len(g)
			}
		}
		if size > maxReviewBytes {
			return errors.New("cera: review file too large")
		}
		doc.Annots.Marks = append(doc.Annots.Marks, x)
	}
	b, err := xml.Marshal(doc)
	if err != nil {
		return err
	}
	if len(b)+len(xml.Header) > maxReviewBytes {
		return errors.New("cera: review file too large")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err = io.WriteString(w, xml.Header); err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

func xfEncode(r ReviewItem) xfMark {
	a := &r.Mark
	rect := func(b Rect) string { return xfNumbers(b.X0, b.Y0, b.X1, b.Y1) }
	date := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return pdfDate(t)
	}
	x := xfMark{XMLName: xml.Name{Local: strings.ToLower(a.Subtype)}, Page: &r.Page, Name: a.Name, Rect: rect(a.Bounds),
		Author: a.Author, Subject: a.Subject, Created: date(a.Created), Modified: date(a.Modified), Contents: a.Contents, Intent: a.Intent, Icon: a.Icon,
		Color: xfColor(a.Color), Interior: xfColor(a.Interior), Width: &a.BorderWidth, Opacity: &a.Opacity, Style: xfStyles[a.BorderStyle], Dash: xfNumbers(a.Dash...),
		Parent: r.Parent, State: a.State, StateModel: a.StateModel, Head: a.LineEndings[0], Tail: a.LineEndings[1], Callout: xfPoints(a.Callout), Vertices: xfPoints(a.Vertices), Appearance: a.DefaultAppearance, Quote: r.Quote}
	if a.Subtype == "FreeText" {
		x.Alignment = xfAlign[a.Align]
	}
	if r.Group {
		x.ReplyType = "group"
	}
	var flags []string
	for i, name := range xfFlags {
		if a.Flags&(1<<i) != 0 {
			flags = append(flags, name)
		}
	}
	x.Flags = strings.Join(flags, ",")
	if a.Popup != nil {
		x.Popup = &xfPopup{rect(a.Popup.Bounds), a.Popup.Open}
	}
	if len(a.Line) == 2 {
		x.LineStart = xfNumbers(a.Line[0][:]...)
		x.LineEnd = xfNumbers(a.Line[1][:]...)
	}
	var coords []string
	for _, q := range a.Quads {
		coords = append(coords, xfPoints(q.P[:]))
	}
	x.Coords = strings.Join(coords, ",")
	if len(a.Ink) > 0 {
		x.Ink = &xfInk{}
		for _, stroke := range a.Ink {
			x.Ink.Gestures = append(x.Ink.Gestures, xfPoints(stroke))
		}
	}
	return x
}

func xfNumbers(ns ...float64) string {
	var b strings.Builder
	for i, v := range ns {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(v, 'f', -1, 64))
	}
	return b.String()
}
func xfPoints(pts [][2]float64) string {
	var b strings.Builder
	for i, p := range pts {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(xfNumbers(p[:]...))
	}
	return b.String()
}
func xfColor(c []float64) string {
	switch len(c) {
	case 0:
		return ""
	case 1:
		c = []float64{c[0], c[0], c[0]}
	case 4:
		c = []float64{1 - min(1, c[0]+c[3]), 1 - min(1, c[1]+c[3]), 1 - min(1, c[2]+c[3])}
	}
	rgb := [3]byte{}
	for i, v := range c {
		rgb[i] = byte(math.Round(v * 255))
	}
	return fmt.Sprintf("#%02X%02X%02X", rgb[0], rgb[1], rgb[2])
}

// ReadReviewXFDF parses standalone review XFDF for this document. No
// paths or URLs in the XML are followed. Do not use this for FDF forms.
func (d *Document) ReadReviewXFDF(ctx context.Context, in io.Reader) ([]ReviewItem, error) {
	if d.Permissions()&PermCopy == 0 {
		return nil, ErrNotPermitted
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(in, maxReviewBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxReviewBytes {
		return nil, errors.New("cera: review file too large")
	}
	b = bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})
	if err := xfCheckXML(ctx, b); err != nil {
		return nil, err
	}
	var doc xfReview
	if err := xml.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	var out []ReviewItem
	for i, x := range doc.Annots.Marks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if x.Page == nil || *x.Page < 0 || *x.Page >= d.NumPages() {
			return nil, fmt.Errorf("cera: XFDF annotation %d: page out of range", i+1)
		}
		p, err := d.Page(*x.Page)
		if err != nil {
			return nil, err
		}
		item, err := x.decode()
		if err != nil {
			return nil, fmt.Errorf("cera: XFDF annotation %d: %w", i+1, err)
		}
		item = item.Mapped(p.DisplayMatrix())
		if err := item.check(); err != nil {
			return nil, err
		}
		if err := p.ValidateReview(item); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return orderReview(out)
}

// Validate the shape before decoding. Refuse directives, mixed namespaces,
// nested markup and unexpected payloads instead of attempting repair.
func xfCheckXML(ctx context.Context, b []byte) error {
	d := xml.NewDecoder(bytes.NewReader(b))
	var stack []string
	children := map[string]bool{}
	var root, annots bool
	count, tokens := 0, 0
	bad := errors.New("cera: invalid or unsupported annotation XFDF")
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		tokens++
		if tokens > 500000 {
			return bad
		}
		switch t := token.(type) {
		case xml.Directive:
			return bad
		case xml.ProcInst:
			if t.Target != "xml" || root {
				return bad
			}
		case xml.CharData:
			if len(stack) < 4 && len(bytes.TrimSpace(t)) > 0 {
				return bad
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.StartElement:
			if t.Name.Space != "" && t.Name.Space != xfdfNS || len(t.Attr) > 64 {
				return bad
			}
			seen := map[string]bool{}
			for _, a := range t.Attr {
				if seen[a.Name.Local] || a.Name.Space != "" && a.Name.Space != "xmlns" && a.Name.Space != "http://www.w3.org/XML/1998/namespace" {
					return bad
				}
				seen[a.Name.Local] = true
			}
			n := t.Name.Local
			switch len(stack) {
			case 0:
				if root || n != "xfdf" {
					return bad
				}
				root = true
			case 1:
				if n == "annots" {
					if annots {
						return bad
					}
					annots = true
				} else if n != "f" && n != "ids" {
					return bad
				}
			case 2:
				clear(children)
				count++
				if stack[1] != "annots" || xfKinds[n] == "" || count > maxReviewItems {
					return bad
				}
			case 3:
				if children[n] {
					return bad
				}
				children[n] = true
				switch n {
				case "contents", "vertices", "inklist", "defaultappearance", "popup":
				default:
					return bad
				}
			case 4:
				if stack[3] != "inklist" || n != "gesture" {
					return bad
				}
			default:
				return bad
			}
			stack = append(stack, n)
		}
	}
	if !root || !annots || len(stack) != 0 {
		return bad
	}
	return nil
}

func (x xfMark) decode() (ReviewItem, error) {
	var parseErr error
	fail := func() { parseErr = errors.New("invalid geometry or annotation properties") }
	numbers := func(s string) []float64 {
		if s == "" {
			return nil
		}
		var out []float64
		for part := range strings.FieldsFuncSeq(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t' || r == '\r' }) {
			v, err := strconv.ParseFloat(part, 64)
			if err != nil || !(math.Abs(v) <= 1e7) || len(out) >= maxReviewPoints*2 {
				fail()
				return nil
			}
			out = append(out, v)
		}
		return out
	}
	points := func(s string) [][2]float64 {
		nums := numbers(s)
		if len(nums)%2 != 0 {
			fail()
			return nil
		}
		pts := make([][2]float64, len(nums)/2)
		for i := range pts {
			pts[i] = [2]float64{nums[2*i], nums[2*i+1]}
		}
		return pts
	}
	rect := func(s string) Rect {
		v := numbers(s)
		if len(v) != 4 {
			fail()
			return Rect{}
		}
		return Rect{min(v[0], v[2]), min(v[1], v[3]), max(v[0], v[2]), max(v[1], v[3])}
	}
	date := func(s string) time.Time {
		v := parseDate(s)
		if s != "" && v.IsZero() {
			fail()
		}
		return v
	}
	color := func(s string) []float64 {
		if s == "" {
			return nil
		}
		b, err := hex.DecodeString(strings.TrimPrefix(s, "#"))
		if err != nil || len(b) != 3 {
			fail()
			return nil
		}
		return []float64{float64(b[0]) / 255, float64(b[1]) / 255, float64(b[2]) / 255}
	}
	r := ReviewItem{Page: *x.Page, Index: -1, Parent: x.Parent, Group: strings.EqualFold(x.ReplyType, "group"), Quote: x.Quote}
	a := &r.Mark
	a.Subtype = xfKinds[x.XMLName.Local]
	a.Name, a.Contents = x.Name, x.Contents
	a.Markup = Markup{Bounds: rect(x.Rect), Author: x.Author, Subject: x.Subject, Created: date(x.Created), Modified: date(x.Modified), Intent: x.Intent, Icon: x.Icon,
		Color: color(x.Color), Interior: color(x.Interior), BorderWidth: 1, Opacity: 1, Dash: numbers(x.Dash), LineEndings: [2]string{x.Head, x.Tail}, Callout: points(x.Callout), Vertices: points(x.Vertices),
		State: x.State, StateModel: x.StateModel, DefaultAppearance: x.Appearance}
	if x.Width != nil {
		a.BorderWidth = *x.Width
	}
	if x.Opacity != nil {
		a.Opacity = *x.Opacity
	}
	if x.Popup != nil {
		a.Popup = &Popup{Bounds: rect(x.Popup.Rect), Open: x.Popup.Open}
	}
	if x.Alignment != "" {
		a.Align = Align(slices.Index(xfAlign, strings.ToLower(x.Alignment)))
	}
	if x.Style != "" {
		style := strings.ToLower(x.Style)
		if style == "dashed" {
			style = "dash"
		}
		a.BorderStyle = BorderStyle(slices.Index(xfStyles, style))
	}
	for flag := range strings.SplitSeq(strings.ToLower(x.Flags), ",") {
		if flag = strings.TrimSpace(flag); flag != "" {
			i := slices.Index(xfFlags, flag)
			if i < 0 {
				fail()
			} else {
				a.Flags |= 1 << i
			}
		}
	}
	if x.LineStart != "" || x.LineEnd != "" {
		start, end := points(x.LineStart), points(x.LineEnd)
		if len(start) != 1 || len(end) != 1 {
			fail()
		} else {
			a.Line = [][2]float64{start[0], end[0]}
		}
	}
	coords := points(x.Coords)
	if len(coords)%4 != 0 {
		fail()
	} else {
		for i := 0; i < len(coords); i += 4 {
			a.Quads = append(a.Quads, Quad{[4][2]float64(coords[i : i+4])})
		}
	}
	if x.Ink != nil {
		for _, g := range x.Ink.Gestures {
			a.Ink = append(a.Ink, points(g))
		}
	}
	return r, parseErr
}
