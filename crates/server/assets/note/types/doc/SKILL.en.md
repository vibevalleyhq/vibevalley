---
name: doc
description: Structured Block Document primitive supporting nested blocks, charts, GenUI, bidirectional links, and real-time Loro CRDT collaboration.
tags: [note, writing, doc]
---

# doc: Structured Block Document

`doc` is the unified Notion-style block document primitive in VibeValley stored at `<storage>/note/<id>/`, with primary entry `structure/doc.json`.

## Operations

- Inspect blocks and extracted links via `note_doc_view`.
- Append or insert any of the 28 `BlockKind` blocks via `note_doc_append_block` (including `typst`, `svgArtifact`, `embed`, and `motionScene`).
- Use `svgArtifact` with `data-node`, `data-step`, `data-bind-*`, Papertrails `var(--vv-*)` palette tokens, and an optional linked `widgetSpec` GenUI panel for interactive explainable architecture diagrams.
- Use `embed` for privacy-first external links (YouTube/Bilibili click-to-load facades, zero-WebView X/Twitter cards, OpenGraph web/GitHub/Figma cards).
- Reference other notes or issues with `[[note:<id>]]`, `[[issue:<id>]]`, or `#123`; backlinks are indexed automatically (`note_link_list`).
- Propose non-destructive edits on human-authored blocks using `note_suggestion_create`.
