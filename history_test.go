package cera

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestRevisionHistory(t *testing.T) {
	raw := viewFile()
	first := signWith(t, editOpen(t, raw).Edit(), raw, signOptions(ecSigner(t, "One")))
	second := signWith(t, editOpen(t, first).Edit(), first, signOptions(ecSigner(t, "Two")))
	d := editOpen(t, second)
	h, err := d.History(t.Context())
	if err != nil || len(h) != 3 || h[0].Bytes != int64(len(raw)) || h[1].Bytes != int64(len(first)) || len(h[1].Signatures) != 1 || len(h[2].Signatures) != 1 {
		t.Fatal(h, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.History(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, opt := range []SaveOptions{{Linearize: true}, {ObjectStreams: ObjectStreamsAlways}, {}} {
		var buf bytes.Buffer
		if err := editOpen(t, raw).Edit().SaveWith(&buf, opt); err != nil {
			t.Fatal(err)
		}
		e := editOpen(t, buf.Bytes()).Edit()
		if _, err := e.AddAnnotation(0, NewAnnotation{Subtype: "Text", Contents: "dummy %%EOF", Markup: Markup{Bounds: Rect{1, 2, 22, 24}}}); err != nil {
			t.Fatal(err)
		}
		var after bytes.Buffer
		if err := e.Update(&after); err != nil {
			t.Fatal(err)
		}
		doc := editOpen(t, after.Bytes())
		h, err := doc.History(t.Context())
		if err != nil || len(h) != 2 || !h[1].Changes.Annotated || h[0].Bytes != int64(buf.Len()) {
			t.Fatal(opt, h, err)
		}
	}
}
