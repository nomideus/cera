package cera

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
)

// EmbeddedContent owns an immutable copy of an attachment's decoded bytes.
// Bytes must stay unchanged while any document opened from it is in use.
// SHA256 identifies these bytes, not the FileSpec's declared size or name.
type EmbeddedContent struct {
	Bytes  []byte
	SHA256 [32]byte
}

// ReadContent is for previews and nested readers. Unlike Open, it refuses
// uncommon filter chains which require a potentially much larger intermediate
// decoded stream. WriteLimited remains available for explicit export.
func (a *Attachment) ReadContent(ctx context.Context, limit int64) (EmbeddedContent, error) {
	var zero EmbeddedContent
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if err := a.streamable(); err != nil {
		return zero, err
	}
	var b bytes.Buffer
	if _, err := a.WriteLimited(ctx, &b, limit); err != nil {
		return zero, err
	}
	content := EmbeddedContent{Bytes: b.Bytes(), SHA256: sha256.Sum256(b.Bytes())}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	return content, nil
}

// OpenDocument reuses the snapshot directly, without following names or
// external paths. The child does not inherit its parent's password.
func (s EmbeddedContent) OpenDocument(ctx context.Context, opt OpenOptions) (*Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(s.Bytes) == 0 || sha256.Sum256(s.Bytes) != s.SHA256 {
		return nil, errors.New("cera: stale embedded file")
	}
	d, err := OpenReaderAt(bytes.NewReader(s.Bytes), int64(len(s.Bytes)), opt)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return d, nil
}

func (a *Attachment) streamable() error {
	if a == nil || a.stream == nil || a.doc == nil {
		return errors.New("cera: missing embedded file")
	}
	if a.doc.Permissions()&PermCopy == 0 {
		return ErrNotPermitted
	}
	if a.doc.r.FilesLocked() {
		return ErrPassword
	}
	filter := a.doc.r.Resolve(a.stream.Dict.Get("Filter"))
	kind, _ := filter.Name()
	if !filter.IsNull() && !((kind == "FlateDecode" || kind == "Fl") && a.doc.r.Resolve(a.stream.Dict.Get("DecodeParms")).IsNull()) {
		return errors.New("cera: embedded file requires a non-streaming filter")
	}
	return nil
}

// ContentDigest hashes the decoded payload in bounded chunks without retaining
// the entire attachment. On failure no partial digest is returned.
func (a *Attachment) ContentDigest(ctx context.Context, limit int64) (sum [32]byte, n int64, err error) {
	if err = ctx.Err(); err != nil {
		return
	}
	if err = a.streamable(); err != nil {
		return
	}
	h := sha256.New()
	n, err = a.WriteLimited(ctx, h, limit)
	if err == nil {
		copy(sum[:], h.Sum(nil))
	}
	return
}
