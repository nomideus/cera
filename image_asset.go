package cera

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"image/jpeg"
	"io"

	"github.com/timzifer/cera/internal/pdf"
)

// ImageAsset distinguishes decoded samples from their encoded source.
// Digest is stable across object renumbering, placement, and compression.
// JPEGDigest is only present for an eligible standalone stream and also
// distinguishes original metadata. Both refer to the full uncropped image.
type ImageAsset struct {
	Digest     [32]byte
	Encoding   string
	JPEGDigest [32]byte
	JPEGBytes  int
}

func (d *Document) imageEncoding(dict pdf.Dict) string {
	f := d.resolve(dict.Get("Filter"))
	if a, ok := f.Array(); ok && len(a) > 0 {
		f = d.resolve(a[len(a)-1])
	}
	name, _ := f.Name()
	switch name {
	case "DCT", "DCTDecode":
		return "JPEG"
	case "JPXDecode":
		return "JPEG 2000"
	case "Fl", "FlateDecode":
		return "Flate"
	case "CCITTFaxDecode", "CCF":
		return "CCITT"
	case "JBIG2Decode":
		return "JBIG2"
	case "RunLengthDecode", "RL":
		return "RLE"
	case "LZWDecode", "LZW":
		return "LZW"
	case "":
		return "Raw"
	default:
		return "Other"
	}
}

// ImageAsset describes the image without allocating a second full decoded bitmap.
// Only successful reads are memoized. Concurrent callers may compute the
// same digest before the first one publishes it.
func (d *Document) ImageAsset(ctx context.Context, im *Image) (ImageAsset, error) {
	var out ImageAsset
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if d.Permissions()&PermCopy == 0 {
		return out, ErrNotPermitted
	}
	if im == nil || im.W <= 0 || im.H <= 0 || im.W > 1<<22 || im.color == nil && im.mask == nil || im.resource.doc != 0 && im.resource.doc != d.id {
		return out, errors.New("cera: invalid image")
	}
	if known := im.asset.Load(); known != nil {
		return *known, nil
	}
	out.Encoding = im.encoding
	if out.Encoding == "" {
		out.Encoding = "Rendered"
	}
	h := sha256.New()
	for _, n := range []int{im.W, im.H} {
		h.Write(binary.BigEndian.AppendUint64(nil, uint64(n)))
	}
	if im.Stencil {
		h.Write([]byte{1})
	} else {
		h.Write([]byte{0})
	}
	row := make([]byte, im.W*4)
	for y := range im.H {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		im.rgbaRow(row, y)
		h.Write(row)
	}
	h.Sum(out.Digest[:0])
	if raw := d.originalJPEG(im); len(raw) > 0 {
		out.JPEGBytes = len(raw)
		out.JPEGDigest = sha256.Sum256(raw)
	}
	if err := ctx.Err(); err != nil {
		return ImageAsset{}, err
	}
	im.asset.Store(&out)
	return out, nil
}

// Only pass through plain DCT image XObjects. Do not export inline data,
// CMYK inversions, transfer functions, masks or component remapping.
func (d *Document) originalJPEG(im *Image) []byte {
	if im == nil || im.resource.doc != d.id || im.resource.ref == (pdf.Ref{}) || im.encoding != "JPEG" || im.Stencil || im.mask != nil {
		return nil
	}
	s := d.stream(im.resource.ref.Object())
	if s == nil {
		return nil
	}
	f, _ := d.name(s.Dict.Get("Filter"))
	cs, _ := d.name(s.Dict.Get("ColorSpace"))
	if f != "DCTDecode" || cs != "DeviceRGB" && cs != "DeviceGray" {
		return nil
	}
	for _, key := range []pdf.Name{"Decode", "DecodeParms", "Mask", "SMask", "F"} {
		if _, ok := s.Dict.Lookup(key); ok {
			return nil
		}
	}
	raw := d.r.Raw(s)
	if len(raw) < 4 || len(raw) > 64<<20 || !bytes.HasSuffix(raw, []byte{255, 217}) {
		return nil
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width != im.W || cfg.Height != im.H {
		return nil
	}
	return raw
}

// WriteImageJPEG copies the original encoded bytes with no transcoding.
// May contain metadata or cropped-out pixels. Never use for redaction.
func (d *Document) WriteImageJPEG(ctx context.Context, w io.Writer, im *Image) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d.Permissions()&PermCopy == 0 {
		return ErrNotPermitted
	}
	raw := d.originalJPEG(im)
	if len(raw) == 0 || w == nil {
		return errors.New("cera: no standalone JPEG for this image")
	}
	for len(raw) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(65536, len(raw))
		m, err := w.Write(raw[:n])
		if err != nil {
			return err
		}
		if m != n {
			return io.ErrShortWrite
		}
		raw = raw[n:]
	}
	return ctx.Err()
}
