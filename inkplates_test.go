package cera

import (
	"bytes"
	"context"
	"errors"
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/timzifer/cera/internal/testpdf"
)

const inkResources = `/Resources << /ColorSpace <<
 /GoldInk [/Separation /Gold /DeviceCMYK <</FunctionType 2 /Domain [0 1] /C0 [0 0 0 0] /C1 [1 1 1 1] /N 1>>]
 /M [/DeviceN [/Magenta /Gold /Silver /None] /DeviceCMYK << /FunctionType 4 /Domain [0 1 0 1 0 1 0 1] /Range [0 1 0 1 0 1 0 1] >>]
 /Reg [/Separation /All /DeviceGray <</FunctionType 2 /Domain [0 1] /C0 [1] /C1 [0] /N 1>>]
 >> /ExtGState << /OP1 << /op true /OPM 1 >> /OP0 << /op true /OPM 0 >> >>
 /XObject << /Img 100 0 R >> >>`

func TestInkSeparations(t *testing.T) {
	stream := testpdf.Stream("/Subtype /Image /Width 1 /Height 1 /ColorSpace /GoldInk /BitsPerComponent 8", []byte{128})
	data := buildPDF([]string{`
 1 0 0 0 k 0 0 200 100 re f
 /OP1 gs
 /GoldInk cs .5 scn 0 0 20 100 re f
 /M cs .4 .8 .2 .9 scn 20 0 20 100 re f
 0 0 0 .7 k 40 0 20 100 re f
 /Reg cs .25 scn 60 0 20 100 re f
 q 20 0 0 100 80 0 cm /Img Do Q
 /OP0 gs 0 0 0 .7 k 100 0 20 100 re f
 /GoldInk cs .7 scn 120 0 20 100 re f
 0 0 .5 0 k 120 0 20 100 re f
 `}, inkResources, stream)
	doc, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []bool{false, true} {
		s, err := p.RenderInks(t.Context(), RenderOptions{SimulateOverprint: op}, InkOptions{Limit: 200, IncludeSpots: true}, func(b InkBand) error {
			if !slices.Equal(b.Names, []string{"Cyan", "Magenta", "Yellow", "Black", "Gold", "Silver"}) {
				t.Fatal(b.Names)
			}
			for x, want := range map[int][]byte{10: {0, 0, 0, 0, 128, 0}, 30: {0, 102, 0, 0, 204, 51}, 50: {0, 0, 0, 179, 0, 0}, 70: {64, 64, 64, 64, 64, 64}, 90: {0, 0, 0, 0, 128, 0}, 110: {0, 0, 0, 179, 0, 0}, 130: {0, 0, 128, 0, 0, 0}} {
				if op && (x < 60 || x == 90) {
					want[0] = 255
				}
				if op && x == 130 {
					want[4] = 179
				}
				for i, channel := range b.Planes {
					if d := int(channel[x]) - int(want[i]); d < -1 || d > 1 {
						t.Errorf("overprint=%v pixel=%d %s=%d want %d", op, x, b.Names[i], channel[x], want[i])
					}
				}
			}
			return nil
		})
		if err != nil || s.Pixels != 20000 || op && (s.Peak < 239 || s.Peak > 241 || s.Exceeded != 2000 || s.ExcessBounds != image.Rect(20, 0, 40, 100)) {
			t.Fatal(s, err)
		}
	}
	if len(p.doc.views) != 0 {
		t.Fatal("private ink projections leaked into document views")
	}
}

func TestInkBandRegions(t *testing.T) {
	d, err := Open(buildPDF([]string{"1 1 1 1 k 0 0 200 100 re f"}, ""))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := d.Page(0)
	r := image.Rect(11, 12, 992, 495)
	var bands, total int
	s, err := p.RenderInks(t.Context(), RenderOptions{Scale: 5, Region: r}, InkOptions{Limit: 300}, func(b InkBand) error {
		bands++
		total += len(b.TAC)
		if b.TAC[0] != 1020 || b.Bounds.Min.X != 11 {
			t.Fatal(b.Bounds, b.TAC[0])
		}
		return nil
	})
	if err != nil || s.Exceeded != int64(total) || s.ExcessBounds != r || bands < 2 || s.Peak != 400 {
		t.Fatal(s, bands, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	_, err = p.RenderInks(ctx, RenderOptions{Scale: 5}, InkOptions{}, func(InkBand) error { cancel(); return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestICCProof(t *testing.T) {
	toy := readToyProfile(t)
	bad := bytes.Clone(toy)
	copy(bad[132+12+4:], []byte{0xff, 0xff, 0xff, 0xff})
	copy(bad[132+24+4:], []byte{0xff, 0xff, 0xff, 0xff})
	d, err := Open(pageIntentPDF("<</S /GTS_PDFX /OutputConditionIdentifier (Test-Doc) /DestOutputProfile 100 0 R>>", [3]string{"<</S /GTS_PDFX /DestOutputProfile 101 0 R>>", "<</S /GTS_PDFX /DestOutputProfile 100 0 R>>", ""}, toy, bad))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"document", "page", "document"} {
		p, _ := d.Page(i)
		info, err := p.ICCStatus()
		if err != nil || info.Source != want || i == 0 && (!slices.Contains(info.Fallback, "page:icc-lut") || info.Conditions[1].Identifier != "Test-Doc" || !info.Conditions[1].Active) {
			t.Fatal(i, info, err)
		}
	}
	if _, err = d.ProofView(bad); err == nil {
		t.Fatal("accepted invalid ICC")
	}
	for _, profile := range [][]byte{nil, toy} {
		v, err := d.ProofView(profile)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := v.Page(0)
		info, err := p.ICCStatus()
		if err != nil || profile == nil && info.Source != "bundled" || profile != nil && info.Source != "custom" {
			t.Fatal(info, err)
		}
		pixels := image.NewRGBA(p.Bounds(1))
		if err = p.Render(t.Context(), pixels, RenderOptions{}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInkNoAlternateOrSilentTruncation(t *testing.T) {
	bad := "/Resources << /ColorSpace << /M [/DeviceN [" + strings.Repeat("/Gold ", maxComps+1) + "] /DeviceGray <<>>] >> >>"
	doc, err := Open(buildPDF([]string{"/M cs 10 10 20 20 re f"}, bad))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := doc.Page(0)
	if _, err := p.RenderInks(t.Context(), RenderOptions{}, InkOptions{}, nil); !errors.Is(err, errInvalidColorants) {
		t.Fatal("failed to reject overlong DeviceN", err)
	}
}

func TestInkNoneCannotKnockOut(t *testing.T) {
	const resources = `/Resources <<
 /ColorSpace <<
 /Blank [/Separation /None /DeviceGray <</FunctionType 2 /Domain [0 1] /C0 [1] /C1 [0] /N 1>>]
 /Unused [/DeviceN [/None] /DeviceGray <</FunctionType 2 /Domain [0 1] /C0 [1] /C1 [0] /N 1>>]
 /BlankIndex [/Indexed /Blank 1 <00ff>]
 >>
 /XObject << /Im 100 0 R >>
 /Shading << /Shade << /ShadingType 2 /ColorSpace /Unused /Coords [0 0 200 0] /Function << /FunctionType 2 /Domain [0 1] /C0 [1] /C1 [1] /N 1 >> >> >>
 >>`
	stream := testpdf.Stream("/Subtype /Image /Width 1 /Height 1 /ColorSpace /Blank /BitsPerComponent 8", []byte{255})
	for _, mark := range []string{"q 200 0 0 100 0 0 cm /Im Do Q", "/Shade sh", "/BlankIndex cs 1 scn 0 0 200 100 re f"} {
		d, err := Open(buildPDF([]string{"1 0 0 0 k 0 0 200 100 re f " + mark}, resources, stream))
		if err != nil {
			t.Fatal(err)
		}
		page, _ := d.Page(0)
		result, err := page.RenderInks(t.Context(), RenderOptions{}, InkOptions{Limit: 90}, nil)
		if err != nil || result.Exceeded != 20000 || result.Peak != 100 {
			t.Errorf("mark %s: %+v %v", mark, result, err)
		}
	}
}

func TestInkRegionalPeakOnBlank(t *testing.T) {
	d, err := Open(buildPDF([]string{"q Q"}, ""))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := d.Page(0)
	reg := image.Rect(9, 3, 70, 65)
	s, err := p.RenderInks(t.Context(), RenderOptions{Region: reg}, InkOptions{}, nil)
	if err != nil || !s.PeakAt.In(reg) || s.Peak != 0 {
		t.Fatal(s, err)
	}
}

func TestICCProofViewConversion(t *testing.T) {
	d, err := Open(toyPatchPDF("", ""))
	if err != nil {
		t.Fatal(err)
	}
	v, err := d.ProofView(readToyProfile(t))
	if err != nil {
		t.Fatal(err)
	}
	extract := func(d *Document) []byte {
		p, _ := d.Page(0)
		img := image.NewRGBA(p.Bounds(1))
		if err := p.Render(t.Context(), img, RenderOptions{}); err != nil {
			t.Fatal(err)
		}
		return img.Pix
	}
	baseline := extract(d)
	if bytes.Equal(extract(v), baseline) || !bytes.Equal(extract(d), baseline) {
		t.Fatal("proof must affect only the selected view")
	}
}
