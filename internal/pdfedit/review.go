package pdfedit

import (
	"hash"

	"github.com/timzifer/cera/internal/pdf"
	"github.com/timzifer/cera/internal/pdfwrite"
)

// ResourceEncoder reuses the editor's canonical, sorted resource traversal
// without assembling a new PDF. Keep it local to one snapshot so shared
// image, font and form XObjects are hashed once for all pages.
func ResourceEncoder(doc *pdf.Document) func(hash.Hash, pdf.Object) bool {
	src := &source{b: &builder{}, d: doc, im: &pdfwrite.Importer{}}
	return func(h hash.Hash, resources pdf.Object) bool { return src.encode(h, resources, 0, 0) }
}
