package cera

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"io"
)

// WriteLimited copies an embedded file without trusting the PDF's declared
// size. Unfiltered and plain Flate attachments are streamed from the encoded
// bytes. Other filter chains use Open and its normal decoder budgets. On
// error the writer may contain a prefix; publish its contents only on success.
func (a *Attachment) WriteLimited(ctx context.Context, w io.Writer, limit int64) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if a == nil || a.stream == nil || w == nil {
		return 0, errors.New("cera: missing attachment or writer")
	}
	if limit < 0 {
		return 0, ErrAttachmentTooLarge
	}
	limit = min(limit, maxAttachmentBytes)
	doc := a.doc.r
	if doc.FilesLocked() {
		return 0, ErrPassword
	}
	var src io.Reader
	filter := doc.Resolve(a.stream.Dict.Get("Filter"))
	kind, _ := filter.Name()
	switch {
	case filter.IsNull():
		src = bytes.NewReader(doc.Raw(a.stream))
	case (kind == "FlateDecode" || kind == "Fl") && doc.Resolve(a.stream.Dict.Get("DecodeParms")).IsNull():
		z, err := zlib.NewReader(bytes.NewReader(doc.Raw(a.stream)))
		if err != nil {
			return 0, err
		}
		defer z.Close()
		src = z
	default:
		r, err := a.Open()
		if err != nil {
			return 0, err
		}
		defer r.Close()
		src = r
	}
	var total int64
	buf := make([]byte, 32<<10)
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, err := src.Read(buf[:min(int64(len(buf)), limit-total+1)])
		if total+int64(n) > limit {
			return total, ErrAttachmentTooLarge
		}
		if n > 0 {
			m, e := w.Write(buf[:n])
			total += int64(m)
			if e != nil {
				return total, e
			}
			if m != n {
				return total, io.ErrShortWrite
			}
		}
		if err == io.EOF {
			return total, ctx.Err()
		}
		if err != nil {
			return total, err
		}
	}
}
