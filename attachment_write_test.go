package cera

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestAttachmentWriteLimited(t *testing.T) {
	doc := editOpen(t, attachmentsFile())
	for _, a := range doc.Attachments() {
		want := readAttachment(t, a)
		var buf bytes.Buffer
		n, err := a.WriteLimited(t.Context(), &buf, int64(len(want)))
		if err != nil || n != int64(len(want)) || buf.String() != want {
			t.Fatalf("%s: %d %v", a.Name, n, err)
		}
		buf.Reset()
		if n, err = a.WriteLimited(t.Context(), &buf, int64(len(want)-1)); !errors.Is(err, ErrAttachmentTooLarge) || n >= int64(len(want)) || buf.Len() >= len(want) {
			t.Fatalf("%s: %d %v", a.Name, n, err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := a.WriteLimited(ctx, &buf, 10); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
}
