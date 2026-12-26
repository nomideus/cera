package cera

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/timzifer/cera/internal/pdf"
)

// DrawingScale maps displayed points into the unit named by a rectilinear
// measure. Width and height scaling are independent and follow page rotation.
type DrawingScale struct {
	Bounds      Rect
	Unit, Ratio string
	X, Y        float64
}

func validDrawingUnit(s string) bool {
	return strings.TrimSpace(s) != "" && len(s) <= 32 && utf8.ValidString(s) && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0
}
func validDrawingScale(x float64) bool { return x > 1e-12 && x < 1e12 }

func (p *Page) drawingScales(v *VectorDrawing) {
	d := p.doc
	port, _ := d.resolve(p.dict.Get("VP")).Array()
	if len(port) > 256 {
		v.Skipped++
		return
	}
	for _, raw := range port {
		vp := d.dict(raw)
		b, ok := d.rect(vp.Get("BBox"))
		if !ok {
			v.Skipped++
			continue
		}
		b = QuadOf(b).Transform(p.DisplayMatrix()).Bounds()
		b = Rect{max(0, b.X0), max(0, b.Y0), min(v.Width, b.X1), min(v.Height, b.Y1)}
		if b.Dx() <= 0 || b.Dy() <= 0 {
			continue
		}
		m := d.dict(vp.Get("Measure"))
		if subtype, _ := d.name(m.Get("Subtype")); subtype != "" && subtype != "RL" {
			v.Skipped++
			continue
		}
		format := func(k pdf.Name) (string, float64) {
			arr, _ := d.resolve(m.Get(k)).Array()
			if len(arr) == 0 {
				return "", 0
			}
			first := d.dict(arr[0])
			c, _ := d.num(first.Get("C"))
			return strings.TrimSpace(textString(d.resolve(first.Get("U")))), c
		}
		unit, x := format("X")
		yUnit, y := format("Y")
		if m.Get("Y").IsNull() {
			yUnit, y = unit, x
		}
		if yUnit != unit {
			// CYX converts the largest Y units to the largest X units.
			c, ok := d.num(m.Get("CYX"))
			if !ok || !validDrawingUnit(yUnit) {
				v.Skipped++
				continue
			}
			y *= c
		}
		// Use the first distance unit, when present, for both axes.
		if !m.Get("D").IsNull() {
			u, k := format("D")
			unit, x, y = u, x*k, y*k
		}
		x, y = x/p.unit, y/p.unit
		if p.Rotate == 90 || p.Rotate == 270 {
			x, y = y, x
		}
		if !validDrawingUnit(unit) || !validDrawingScale(x) || !validDrawingScale(y) {
			v.Skipped++
			continue
		}
		ratio := textString(d.resolve(m.Get("R")))
		if len(ratio) > 128 || strings.IndexFunc(ratio, unicode.IsControl) >= 0 {
			ratio = ""
		}
		v.Scales = append(v.Scales, DrawingScale{Bounds: b, Unit: unit, Ratio: ratio, X: x, Y: y})
	}
}

func inDrawingRect(p VectorPoint, b Rect) bool {
	return p[0] >= b.X0 && p[0] <= b.X1 && p[1] >= b.Y0 && p[1] <= b.Y1
}

func (v *VectorDrawing) Calibrate(a, b VectorPoint, known float64, unit string) (DrawingScale, error) {
	box := Rect{0, 0, v.Width, v.Height}
	factor := known / vectorDistance(a, b)
	if !inDrawingRect(a, box) || !inDrawingRect(b, box) || !validDrawingScale(factor) || !validDrawingUnit(unit) {
		return DrawingScale{}, errors.New("cera: invalid calibration points, length or unit")
	}
	return DrawingScale{Bounds: box, X: factor, Y: factor, Unit: unit}, nil
}

func edgeCross(a, b, c, d VectorPoint) (VectorPoint, bool) {
	x, y := b[0]-a[0], b[1]-a[1]
	u, v := d[0]-c[0], d[1]-c[1]
	det := x*v - y*u
	if math.Abs(det) < 1e-10 {
		return VectorPoint{}, false
	}
	dx, dy := c[0]-a[0], c[1]-a[1]
	t, s := (dx*v-dy*u)/det, (dx*y-dy*x)/det
	if t < 0 || t > 1 || s < 0 || s > 1 {
		return VectorPoint{}, false
	}
	return along(a, b, t), true
}

// Measure accepts distance, ruler, angle (vertex second), perimeter and area. The
// last two close the supplied polygon. Angles use degrees, area square units.
func (v *VectorDrawing) Measure(kind string, points []VectorPoint, scale DrawingScale) (float64, string, error) {
	invalid := errors.New("cera: invalid points, crossing polygon or measurement scale")
	if !validDrawingScale(scale.X) || !validDrawingScale(scale.Y) || !validDrawingUnit(scale.Unit) || len(points) > 1024 {
		return 0, "", invalid
	}
	q := slices.Clone(points)
	for i, p := range points {
		if !inDrawingRect(p, scale.Bounds) || !inDrawingRect(p, Rect{0, 0, v.Width, v.Height}) || i > 0 && p == points[i-1] {
			return 0, "", invalid
		}
		q[i] = VectorPoint{(p[0] - points[0][0]) * scale.X, (p[1] - points[0][1]) * scale.Y}
	}
	switch kind {
	case "distance", "ruler":
		if len(q) == 2 {
			return vectorDistance(q[0], q[1]), scale.Unit, nil
		}
	case "angle":
		if len(q) == 3 {
			a, b, c := q[0], q[1], q[2]
			x, y := a[0]-b[0], a[1]-b[1]
			u, w := c[0]-b[0], c[1]-b[1]
			return math.Atan2(math.Abs(x*w-y*u), x*u+y*w) * 180 / math.Pi, "°", nil
		}
	case "perimeter", "area":
		if len(q) > 1 && q[0] == q[len(q)-1] {
			q = q[:len(q)-1]
		}
		if len(q) < 3 {
			return 0, "", invalid
		}
		var length, area float64
		for i, a := range q {
			b := q[(i+1)%len(q)]
			for j := i + 2; j < len(q); j++ {
				if i == 0 && j == len(q)-1 {
					continue
				}
				c, d := q[j], q[(j+1)%len(q)]
				if _, ok := edgeCross(a, b, c, d); ok || distanceToEdge(a, b, c) == 0 || distanceToEdge(c, d, a) == 0 {
					return 0, "", invalid
				}
			}
			length += vectorDistance(a, b)
			area += a[0]*b[1] - a[1]*b[0]
		}
		if area == 0 {
			return 0, "", invalid
		}
		if kind == "perimeter" {
			return length, scale.Unit, nil
		}
		return math.Abs(area) / 2, scale.Unit + "²", nil
	}
	return 0, "", invalid
}

type DrawingSnap struct {
	Point  VectorPoint
	Kind   string
	Object int
}

// Snap prefers explicit vertices, then crossings, midpoints and projections
// within radius. A dense neighbourhood bounds intersection work to 128 edges.
func (v *VectorDrawing) Snap(p VectorPoint, radius float64) DrawingSnap {
	out := DrawingSnap{Point: p, Object: -1}
	if !(radius > 0) {
		return out
	}
	rank, best := 5, radius
	type segment struct {
		a, b VectorPoint
		id   int
	}
	var near []segment
	add := func(q VectorPoint, priority, id int, k string) {
		dist := vectorDistance(q, p)
		if dist <= radius && (priority < rank || priority == rank && (dist < best || dist == best && id < out.Object)) {
			rank, best = priority, dist
			out = DrawingSnap{Point: q, Kind: k, Object: id}
		}
	}
	v.nearEdges(p, radius, func(i int, path []VectorPoint, j int) {
		a, b := path[j-1], path[j]
		q := projectionOnEdge(a, b, p)
		if vectorDistance(q, p) > radius {
			return
		}
		curved := v.Objects[i].Curved
		if !curved || j == 1 {
			add(a, 0, i, "end")
		}
		if !curved || j == len(path)-1 {
			add(b, 0, i, "end")
		}
		if !curved {
			add(midpointOf(a, b), 2, i, "mid")
		}
		add(q, 3, i, "edge")
		if len(near) < 128 {
			near = append(near, segment{a, b, i})
		}
	})
	if rank != 0 {
		for i, a := range near {
			for _, b := range near[:i] {
				if a.a == b.a || a.a == b.b || a.b == b.a || a.b == b.b {
					continue
				}
				if q, ok := edgeCross(a.a, a.b, b.a, b.b); ok {
					add(q, 1, a.id, "cross")
				}
			}
		}
	}
	return out
}

// AddDimension places ordinary editable PDF annotations on an owned page.
// Labels are explicit FreeText so a reader need not implement dimension
// measurement or run scripts to show the chosen value.
func (e *Editor) AddDimension(page int, kind string, points []VectorPoint, label string) error {
	if err := e.check(page); err != nil {
		return err
	}
	if e.base == nil || !e.pages[page].own || strings.TrimSpace(label) == "" || len(label) > 192 || !utf8.ValidString(label) || strings.IndexFunc(label, unicode.IsControl) >= 0 || len(points) < 1 || len(points) > 1024 {
		return errors.New("cera: invalid dimension")
	}
	p, err := e.base.Page(e.pages[page].index)
	if err != nil {
		return err
	}
	w, h := p.Size()
	line := NewAnnotation{Contents: label, Markup: Markup{Subject: "Dimension", Color: []float64{.02, .39, .57}, BorderWidth: 1.25}}
	anchor := points[0]
	pts := make([][2]float64, len(points))
	for i, pt := range points {
		if !inDrawingRect(pt, Rect{0, 0, w, h}) {
			return errors.New("cera: dimension outside page")
		}
		pts[i] = pt
	}
	switch kind {
	case "ruler":
		strokes, err := scaleBarStrokes(w, h, points)
		if err != nil {
			return err
		}
		line.Subtype = "Ink"
		line.Subject = "Scale bar"
		line.Ink = strokes
		anchor = midpointOf(points[0], points[1])
	case "distance", "leader":
		if len(points) != 2 || points[0] == points[1] {
			return errors.New("cera: two distinct points required")
		}
		line.Subtype = "Line"
		line.Line = pts
		line.LineEndings = [2]string{"ClosedArrow", "ClosedArrow"}
		anchor = midpointOf(points[0], points[1])
		if kind == "leader" {
			line.LineEndings[1] = "None"
			anchor = points[1]
		}
	case "perimeter", "area", "angle":
		if len(points) < 3 || kind == "angle" && len(points) != 3 {
			return errors.New("cera: incomplete dimension")
		}
		line.Subtype = "Polygon"
		line.Vertices = pts
		if kind == "angle" {
			line.Subtype = "PolyLine"
			anchor = points[1]
		}
	case "number":
		if len(points) != 1 {
			return errors.New("cera: one point required")
		}
	default:
		return fmt.Errorf("cera: unknown dimension type %s", kind)
	}
	tw, th := min(w, 10+9*float64(utf8.RuneCountInString(label))), min(h, 18.)
	x, y := max(0, min(w-tw, anchor[0]-tw*.5)), max(0, min(h-th, anchor[1]-th-3))
	if kind == "ruler" {
		if anchor[1] < th+9 {
			y = min(h-th, anchor[1]+9)
		} else {
			y = anchor[1] - th - 9
		}
	}
	if kind == "number" {
		y = max(0, min(h-th, anchor[1]-th/2))
	}
	text := NewAnnotation{Subtype: "FreeText", Contents: label, Markup: Markup{Subject: "Dimension", Bounds: Rect{x, y, x + tw, y + th}, Color: []float64{.91, .97, 1}, BorderWidth: .4, DefaultAppearance: "/Helv 10 Tf 0 .19 .29 rg", Align: AlignCenter}}
	if kind == "ruler" {
		text.Subject = "Scale bar"
	}
	if line.Subtype != "" {
		if _, err := e.AddAnnotation(page, line); err != nil {
			return err
		}
	}
	_, err = e.AddAnnotation(page, text)
	return err
}

// RulerStrokes returns a baseline and six tick marks for a five-division
// scale bar. The preview and the editable Ink annotation share this geometry.
func (v *VectorDrawing) RulerStrokes(points []VectorPoint) ([][][2]float64, error) {
	return scaleBarStrokes(v.Width, v.Height, points)
}

func scaleBarStrokes(w, h float64, points []VectorPoint) ([][][2]float64, error) {
	if len(points) != 2 || !inDrawingRect(points[0], Rect{0, 0, w, h}) || !inDrawingRect(points[1], Rect{0, 0, w, h}) || points[0] == points[1] {
		return nil, errors.New("cera: a scale bar needs two distinct points on the sheet")
	}
	a, b := points[0], points[1]
	length := vectorDistance(a, b)
	nx, ny := (b[1]-a[1])/length, (a[0]-b[0])/length
	strokes := [][][2]float64{{a, b}}
	for i := 0; i <= 5; i++ {
		p := along(a, b, float64(i)/5)
		half := min(5, length*.08)
		if i > 0 && i < 5 {
			half *= .6
		}
		at := func(s float64) [2]float64 { return [2]float64{max(0, min(w, p[0]+nx*s)), max(0, min(h, p[1]+ny*s))} }
		strokes = append(strokes, [][2]float64{at(-half), at(half)})
	}
	return strokes, nil
}
