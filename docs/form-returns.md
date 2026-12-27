# Collecting AcroForm returns

Call Document.CollectForm with an empty ReturnOptions to inspect saved values. With Data set, the open document supplies the schema for the FDF or XFDF. The read never fills omitted values, applies calculations or mutates a FormState. The caller can map an unknown submitted name to an existing template field through Aliases. Known excluded fields cannot be redirected.

Check Present separately from HasDefault. A saved value equal to the default is still explicit. Choice lists use export codes. Duplicate or invalid entries carry an Issue and no submitted values. Ignored counts unmapped input keys without exposing their contents. Widget bounds use the default displayed page in points. The document must allow copying. Password, NoExport, invisible and unsupported control types are excluded. XFA is rejected.
