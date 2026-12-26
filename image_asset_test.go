package cera

import (
	"bytes"
	"context"
	"crypto/sha256"
	"image"
	"image/jpeg"
	"testing"

	"github.com/timzifer/cera/internal/testpdf"
)

func TestImageAsset(t *testing.T) {
	var src bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 24, 24))
	if err := jpeg.Encode(&src, img, nil); err != nil {
		t.Fatal(err)
	}
	const head = "/Type /XObject /Subtype /Image /Width 24 /Height 24 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode"
	img1 := testpdf.Stream(head, src.Bytes())
	d := editOpen(t, imagePage("q 25 0 0 25 0 0 cm /Im0 Do /Im1 Do /Im2 Do Q", []string{img1, img1, testpdf.Stream(head+" /Decode [0 1 0 1 0 1]", src.Bytes())}, nil, "", ""))
	p, err := d.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	var all []ImageAsset
	err = p.VisitImages(t.Context(), nil, func(v ImagePlacement) error {
		a, err := d.ImageAsset(t.Context(), v.Image)
		if err != nil {
			return err
		}
		var b bytes.Buffer
		err = d.WriteImageJPEG(t.Context(), &b, v.Image)
		if len(all) < 2 {
			if err != nil || !bytes.Equal(b.Bytes(), src.Bytes()) || a.JPEGDigest != sha256.Sum256(src.Bytes()) {
				t.Fatal(err, a)
			}
		} else if err == nil || a.JPEGBytes != 0 {
			t.Fatal("accepted Decode remapping")
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if _, err := d.ImageAsset(ctx, v.Image); err == nil {
			t.Fatal("ignored cancellation")
		}
		all = append(all, a)
		return nil
	})
	if err != nil || len(all) != 3 || all[0].Digest != all[1].Digest || all[0].Encoding != "JPEG" {
		t.Fatal(all, err)
	}
}

func TestImageAssetAcrossOutputIntents(t *testing.T) {
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	const desc = "/Type /XObject /Subtype /Image /Width 8 /Height 8 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode"
	data := buildPDF([]string{"q 25 0 0 25 0 0 cm /Image Do Q"},
		"/Resources << /XObject << /Image 100 0 R >> >> /OutputIntents [<< /S /GTS_PDFX /DestOutputProfile 101 0 R >>]",
		testpdf.Stream(desc, jpegBytes.Bytes()), testpdf.Stream("/N 4", readToyProfile(t)))
	d := editOpen(t, data)
	other := editOpen(t, data)
	local, err := d.ProofView(readToyProfile(t))
	if err != nil {
		t.Fatal(err)
	}
	page, _ := d.Page(0)
	if page.cmykDoc() == d {
		t.Fatal("fixture must use a page-specific view")
	}
	var im *Image
	err = page.VisitImages(t.Context(), nil, func(v ImagePlacement) error { im = v.Image; return nil })
	if err != nil || im == nil {
		t.Fatal(err)
	}
	for _, view := range []*Document{d, local} {
		a, err := view.ImageAsset(t.Context(), im)
		if err != nil || a.JPEGDigest != sha256.Sum256(jpegBytes.Bytes()) {
			t.Errorf("own image rejected: %v %+v", err, a)
		}
		var b bytes.Buffer
		if err := view.WriteImageJPEG(t.Context(), &b, im); err != nil || !bytes.Equal(b.Bytes(), jpegBytes.Bytes()) {
			t.Errorf("original JPEG unavailable: %v", err)
		}
	}
	if _, err := other.ImageAsset(t.Context(), im); err == nil {
		t.Fatal("foreign document accepted cached digest")
	}
	if err := other.WriteImageJPEG(t.Context(), &bytes.Buffer{}, im); err == nil {
		t.Fatal("foreign document accepted object reference")
	}
}

func TestImageAssetColorViewCacheIsolation(t *testing.T) {
	d := editOpen(t, pageIntentPDF("", [3]string{"<< /S /GTS_PDFX /DestOutputProfile 100 0 R >>", "", ""}, readToyProfile(t)))
	digest := func(n int) [32]byte {
		p, _ := d.Page(n)
		var got ImageAsset
		err := p.VisitImages(t.Context(), nil, func(v ImagePlacement) error {
			var err error
			got, err = d.ImageAsset(t.Context(), v.Image)
			return err
		})
		if err != nil || got.Digest == ([32]byte{}) {
			t.Fatal(err)
		}
		return got.Digest
	}
	if digest(0) == digest(1) || digest(1) != digest(2) {
		t.Fatal("decoded samples must be cached by colour view")
	}
}
