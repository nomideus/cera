# Comparing review branches

Take a `Document.ReviewSnapshot` of the saved common ancestor and both reviewed PDFs. Snapshots use visible portable marks, keyed by page and annotation name. Unnamed marks receive a content-derived fallback, so editing them in another reader can appear as a missing item plus an addition. Page stream bytes, dimensions, display transforms and page resources must agree. Re-encoding a resource can require migration even if the page still looks the same. Align different editions before importing reviews.

A branch can instead supply a `ReviewSnapshot` with the ancestor's `Body`, `Partial: true` and `Items` from `ReadReviewXFDF`. Omitted marks are inherited. A complete PDF with missing marks requires a decision. Only a delta records explicit deletions.

1. Call `MergeReviewSnapshots` and inspect the suggested picks, changes, missing entries, explicit removals and thread state. Incompatible edits and status replies need decisions. Only explicit Completed states suggest resolution.
2. Pass one pick per row to `ResolveReview`. It validates the entire parent graph. Call `ReconcileReviews` on a fresh editor of the intended destination. On error discard the editor. A false result with nil error means the changes are already present.
3. To exchange only changes, call the ancestor's `WriteReviewDelta` with the resolved snapshot and the IDs explicitly chosen for removal. Keep the plaintext file private. `Document.ReadReviewDelta` verifies the exact ancestor version and rebuilds the reply graph. This version check does not authenticate the reviewer.
4. Save to a separate file, preserving any required signed incremental history. Reopen and verify the output before publishing.
