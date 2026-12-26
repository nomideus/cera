# Embedded files and collections

Use Document.Attachments for the name tree and catalogue, then AssociatedFiles
for page, annotation and structure associations. SameFile identifies repeated
indirect specifications. Attachment.Key can differ from the visible filename.
For GoToE, resolve one Targets step at a time with ResolveEmbeddedTarget and
open a child from ReadContent and OpenDocument. The caller owns parent
navigation, passwords, copy permission checks on each child, cancellation and
the overall depth and byte budgets. Never treat an attachment name as a path.

Portfolio describes the collection schema and ordered sort keys. Read custom
columns with CollectionValues. The presentation prefix is separate from the
value used for sorting. Standard fields use Attachment properties.

Editor.AddAttachment accepts up to 32 MiB per file and 128 MiB of new data.
CreatePortfolio enables a details view on a new document or existing reader
copy. Replacement changes the file stream and keeps the original file
specification and associations. Removal targets catalogue attachments and
rejects live page or structure references. It does not certify data erasure.
Use Save or SaveWith, then reopen the separate output and verify the expected
decoded ContentDigest. Incremental updates, signed originals and malformed name
trees are rejected.
