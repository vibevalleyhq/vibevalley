---
name: canvas
description: Spatial canvas and diagramming primitive for whiteboards, architecture diagrams, flows, and visual frames stored in structure/board.json.
tags: [note, visual, canvas]
---

# canvas: Spatial Canvas & Diagrams

`canvas` stores spatial `elements` (keyed by element `id`), `grid`, `theme`, and `viewport` metadata in `structure/board.json` with companion assets under `asset/`.

- Read and update files incrementally with `note_file_list`, `note_file_get`, and `note_file_write`.
- Propose non-destructive edits on user-authored regions via `note_suggestion_create`.

## Semantic Palette & Card Sizing

- `leaf`: completed, passed, healthy, or ready items (never use `water` or `berry` for completed items).
- `water`: in-progress, active, or primary flow items only.
- `berry`: alerts, errors, blocked, or critical warnings only (never use for normal metrics).
- `sun` / `peach`: pending, caution, decision, or fallback items.
- `lavender`: observability, audit, or metadata items.
- `default` / `side`: neutral cards and containers.
- Size card `w >= 240` (or `max(240, textWidth + 32)`) so titles and CJK body copy wrap cleanly without single-character orphan lines.
