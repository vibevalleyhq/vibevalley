// Package markdown provides pure-Go streaming Markdown primitives and a GFM AST bridge
// with zero UI or product dependencies.
//
// It combines:
//   - StreamScanner / SplitStable / ScanSafeBoundary: O(n) top-level Markdown block boundary
//     scanner and O(delta) open-fence cursor for incremental rendering.
//   - Pacer: 3-phase adaptive burst-absorbing cadence pacer for LLM token streams.
//   - HealPartialJSON / ClosePartialJSON: best-effort streaming JSON prefix healer for live
//     GenUI, tool-call previews, charts, and rich blocks.
//   - ParseInlineSpans: single-pass CommonMark-style inline span, emphasis, code, link, math,
//     image, wikilink, and issue reference parser/serializer.
//   - SplitPrefixImages: O(n) Markdown/HTML attachment image extractor and segmenter.
//   - Parser / Parse: goldmark GFM (tables, strikethrough, task lists, autolinks) AST bridge
//     producing a typed Document / Block / Inline tree ready for GPU rendering.
package markdown
