package cera

import (
	"bytes"
	"context"
	"crypto/sha256"
	"github.com/timzifer/cera/internal/testpdf"
	"image"
	"image/jpeg"
	"testing"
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
