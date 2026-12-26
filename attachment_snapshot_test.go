package cera

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
)

func TestEmbeddedContent(t *testing.T) {
	ctx := t.Context()
	d := editOpen(t, attachmentsFile())
	a := d.Attachments()[1]
	raw := readAttachment(t, a)
	if c, err := a.ReadContent(ctx, int64(len(raw)-1)); !errors.Is(err, ErrAttachmentTooLarge) || len(c.Bytes) > 0 {
		t.Fatal(c, err)
	}
	c, err := a.ReadContent(ctx, int64(len(raw)))
	if err != nil || string(c.Bytes) != raw || c.SHA256 != sha256.Sum256([]byte(raw)) {
		t.Fatal(err)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := a.ReadContent(stopped, 10000); err != context.Canceled {
		t.Fatal(err)
	}
	c.Bytes = attachmentsFile()
	if _, err := c.OpenDocument(ctx, OpenOptions{}); err == nil {
		t.Fatal("accepted changed content")
	}
	c.SHA256 = sha256.Sum256(c.Bytes)
	next, err := c.OpenDocument(ctx, OpenOptions{})
	if err != nil || len(next.Attachments()) != 4 {
		t.Fatal(err)
	}
}

func TestAttachmentContentDigest(t *testing.T) {
	d := editOpen(t, attachmentsFile())
	for _, a := range d.Attachments() {
		raw := readAttachment(t, a)
		sum, n, err := a.ContentDigest(t.Context(), int64(len(raw)))
		if err != nil || sum != sha256.Sum256([]byte(raw)) || n != int64(len(raw)) {
			t.Fatalf("%s: %v %d", a.Name, err, n)
		}
		if got, _, err := a.ContentDigest(t.Context(), int64(len(raw)-1)); err == nil || got != [32]byte{} {
			t.Fatal("partial fingerprint")
		}
	}
}
