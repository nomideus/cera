package pdfedit

import (
	"context"
	"errors"

	"github.com/timzifer/cera/internal/pdf"
)

// VisitImportNames follows the same two catalogue structures and dictionary
// wrappers as mergeDests. A direct page number is not a portable page reference.
func VisitImportNames(ctx context.Context, d *pdf.Document, visit func([]byte, pdf.Ref) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	entries := (&source{d: d}).dests()
	if len(entries) >= maxDests {
		return errors.New("cera: destination inventory limit reached")
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		obj := d.Resolve(entry.val)
		if dict, ok := obj.Dict(); ok {
			obj = d.Resolve(dict.Get("D"))
		}
		a, _ := obj.Array()
		if len(a) == 0 {
			continue
		}
		if ref, ok := a[0].Ref(); ok {
			if err := visit(entry.name, ref); err != nil {
				return err
			}
		}
	}
	return nil
}
