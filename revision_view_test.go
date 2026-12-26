package cera

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestOpenRevision(t *testing.T) {
	raw := viewFile()
	e := editOpen(t, raw).Edit()
	if _, err := e.AddAnnotation(0, NewAnnotation{Subtype: "Text", Contents: "during review %%EOF", Markup: Markup{Bounds: Rect{1, 2, 21, 23}}}); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := e.Update(&b); err != nil {
		t.Fatal(err)
	}
	for _, reader := range []bool{true, false} {
		d := editOpen(t, b.Bytes())
		if reader {
			var err error
			d, err = OpenReaderAt(bytes.NewReader(b.Bytes()), int64(b.Len()), OpenOptions{NaiveCMYK: true})
			if err != nil {
				t.Fatal(err)
			}
		}
		old, err := d.OpenRevision(t.Context(), 0)
		if err != nil {
			t.Fatal(err)
		}
		latest, err := d.OpenRevision(t.Context(), 1)
		if err != nil {
			t.Fatal(err)
		}
		before, err := old.ReviewItems(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		after, err := latest.ReviewItems(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(before)+1 != len(after) || old.id == latest.id || latest.id == d.id || old.naiveCMYK != d.naiveCMYK {
			t.Fatal(before, after)
		}
		old.Trim()
		if _, err := latest.Page(0); err != nil {
			t.Fatal(err)
		}
		for _, i := range []int{-1, 2, len(raw)} {
			if _, err := d.OpenRevision(t.Context(), i); err == nil {
				t.Fatal("accepted invalid index", i)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := d.OpenRevision(ctx, 0); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
}
