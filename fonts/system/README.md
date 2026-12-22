# Installed CJK fonts

Use the system provider with the same options for reading and editing.

```go
fonts := system.New().WithCJKFallback()
doc, err := cera.OpenWith(data, cera.OpenOptions{Fonts: fonts})
```

Share the provider across documents. It scans the usual platform directories on first use. To limit the search to particular directories, use `system.NewDirs(paths...).WithCJKFallback()`. Calling `system.New()` alone keeps exact and same-family matching.

The optional provider tries the requested face, then regional serif or sans families by Adobe character collection, weight and slope. For Identity encodings it uses known family names as language hints. It checks representative glyphs and, for CID-keyed CFF, tests their CID mappings. The request contains no page text, so rare glyph coverage and exact appearance can vary. When no suitable face exists the provider returns false so another provider or cera's missing-font diagnostics can take over.

For form appearances cera requests unnamed collections. The provider looks for TrueType outlines with editable subset embedding flags, preferring one shared face across collections. Check that your fonts allow your intended use. Additional fonts may need to be installed on minimal systems. No font binaries are shipped or downloaded by this provider.

`Resolve(req)` returns the selected face, immutable bytes and success flag. The CJK cache holds up to 16 recent entries and 64 MiB of program data. Open documents may retain bytes independently of the cache.
