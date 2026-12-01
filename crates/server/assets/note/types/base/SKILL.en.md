---
name: base
description: Multi-dimensional database primitive with Row=Page Doc backing, 15 typed column kinds with strict BaseColumnConstraints, Table/Board/Gallery/Timeline views, bookshelf/game-library decoration, and full Base MCP tools.
tags: [note, database, base]
---

# base: Multi-Dimensional Database & Row=Page SSOT

`base` stores multi-sheet structured tables in `structure/base.json`. Every row binds a first-class `NoteType::Doc` page (`BaseRow.noteId`, hidden from the root PageTree via `inTree: false` unless promoted).

## Core MCP & Agent Tool Matrix

- **Create from template (`vv_base_create` / `note_base_create`)**: Instantiate `blank`, `book_shelf`, `game_library`, `acceptance`, `ui_review`, or `watchlist` with `decoration` and automatic Row=Page Doc creation.
- **Project views (`vv_base_view` / `note_base_view`)**: Query Rust-computed `BaseViewSnapshot` (recursive `AND`/`OR` `filterGroup`, 16 `BaseFilterOp`s, multi-sorts, `hideEmptyGroups`, 9 `BaseSummaryOp`s, `gallery`, and `decoration`).
- **Mutate schema (`vv_base_schema_mutate` / `note_base_schema_mutate`)**: Add, update, upsert, delete, or reorder columns across all 15 `BaseColumnKind`s and `BaseColumnConstraints` (`required`, `unique`, `strictOptions`, `allowCreateOption`, `min`/`max`, `pattern`, `ratingMax`, `frozen`). Primary column (`isPrimary: true`) cannot be deleted.
- **Mutate views (`vv_base_view_mutate` / `note_base_view_mutate`)**: Configure `table`/`board`/`gallery`/`timeline` views, table `rowDensity` (`compact`/`default`/`comfortable`), card `showEmptyFields` (cards hide empty fields unless `true`), gallery aspect ratios (`2:3`, `16:9`, `1:1`, `auto`), and `sheetDecoration`.
- **Mutate rows (`vv_base_row_mutate` / `vv_base_upsert_row`)**: Add, update, upsert, delete, or reorder rows with strict schema validation, automatic `noteId` Doc page creation/title sync/cleanup, optional `docBlocks`, and `coverAssetPath`.
- **Execute Agent columns (`vv_base_run_agent_column` / `note_base_run_agent_column`)**: Render `promptTemplate` per row, optionally spawn Issues, and record outcomes.

See `note_type_read({ type: "base", reference: "format" })` for full JSON schema details.
