# Collecting AcroForm returns

Call Document.CollectForm with an empty ReturnOptions to inspect saved values. With Data set, the open document supplies the schema for the FDF or XFDF. The read never fills omitted values, applies calculations or mutates a FormState. The caller can map an unknown submitted name to an existing template field through Aliases. Known excluded fields cannot be redirected.

Check Present separately from HasDefault. A saved value equal to the default is still explicit. Choice lists use export codes. Duplicate or invalid entries carry an Issue and no submitted values. Ignored counts unmapped input keys without exposing their contents. Widget bounds use the default displayed page in points. The document must allow copying. Password, NoExport, invisible and unsupported control types are excluded. XFA is rejected.

## Independent checks

Document.AuditForm accepts the same options and returns the collected values alongside one FormCheck per calculated field or unrecognized action. Operation and Inputs describe the recognized AFSimple_Calculate rule (SUM, PRD, AVG, MIN, MAX). Order gives the declared calculation order. Late flags prerequisites listed after a result. Evaluation follows the prerequisites even if the order is wrong, using decimal arithmetic and rounding each calculated field to six fractional digits like the supported writer. A downstream result uses the independently computed intermediate even when the saved intermediate is missing or disagrees.

An empty Issue means numeric agreement. The other results distinguish a mismatch, an unsaved result, unsupported action, cycle, evaluation limit, missing or invalid input, unknown operand or unavailable protected input. The latter never includes the protected operand's name or value. Unsupported actions never run. Missing inputs are never replaced by zero or a template default.
