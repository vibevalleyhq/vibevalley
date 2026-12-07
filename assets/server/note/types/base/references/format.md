# Base JSON Format (`structure/base.json`)

`structure/base.json` stores a serialized `BaseDocument` (`crates/protocol/src/contract/note.rs`, evaluated by `crates/core/src/note/base.rs`). Every key is camelCase.

## Top-Level Shape

```json
{
  "version": 1,
  "sheets": [
    {
      "id": "sheet1",
      "name": "Personal Bookshelf",
      "decoration": {
        "coverAsset": "preset:morning",
        "coverFocalY": 0.45,
        "icon": "notes",
        "accent": "wheat",
        "subtitle": "Curated reading shelf"
      },
      "columns": [
        {
          "id": "c_title",
          "name": "Title",
          "kind": "text",
          "isPrimary": true,
          "frozen": true,
          "constraints": { "required": true },
          "width": 250
        },
        {
          "id": "c_verdict",
          "name": "Status",
          "kind": "select",
          "options": [
            { "value": "reading", "label": "Reading", "color": "amber" },
            { "value": "finished", "label": "Finished", "color": "green" }
          ],
          "constraints": { "strictOptions": true },
          "width": 140
        },
        { "id": "c_tags", "name": "Tags", "kind": "multiSelect", "options": [{ "value": "systems", "label": "Systems", "color": "blue" }] },
        { "id": "c_rating", "name": "Rating", "kind": "rating", "constraints": { "ratingMax": 5 }, "width": 120 },
        { "id": "c_progress", "name": "Progress", "kind": "progress", "width": 150 },
        { "id": "c_url", "name": "Link", "kind": "url", "width": 190 },
        { "id": "c_before", "name": "Before", "kind": "number", "width": 100 },
        { "id": "c_after", "name": "After", "kind": "number", "width": 100 },
        { "id": "c_delta", "name": "Delta", "kind": "formula", "formula": "{c_after} - {c_before}", "width": 100 },
        { "id": "c_date", "name": "Date", "kind": "date", "width": 120 },
        { "id": "c_verified", "name": "Verified", "kind": "checkbox", "width": 90 },
        { "id": "c_shot", "name": "Cover", "kind": "media", "width": 140 },
        { "id": "c_issue", "name": "Issue", "kind": "issueRef", "width": 120 },
        { "id": "c_owner", "name": "Agent", "kind": "agentRef", "width": 120 },
        { "id": "c_note", "name": "Evidence Note", "kind": "noteRef", "width": 140 },
        {
          "id": "c_action",
          "name": "Spawn Fix",
          "kind": "agentAction",
          "agentConfig": {
            "agentId": "backend",
            "promptTemplate": "Investigate {{Title}} (delta={{c_delta}}, row={{row_id}})",
            "targetColumnId": "c_title",
            "spawnIssueRepo": "vibevalley"
          }
        }
      ],
      "rows": [
        {
          "id": "r1",
          "cells": {
            "c_title": { "_tag": "text", "value": "Designing Data-Intensive Applications" },
            "c_verdict": { "_tag": "text", "value": "reading" },
            "c_tags": { "_tag": "strings", "items": ["systems"] },
            "c_rating": { "_tag": "number", "value": 5 },
            "c_progress": { "_tag": "progress", "current": 340, "total": 610 },
            "c_url": { "_tag": "text", "value": "https://dataintensive.net" },
            "c_before": { "_tag": "number", "value": 131 },
            "c_after": { "_tag": "number", "value": 124 },
            "c_date": { "_tag": "dateRange", "start": "2026-11-01", "end": "2026-11-28" },
            "c_verified": { "_tag": "bool", "value": true },
            "c_shot": { "_tag": "text", "value": "asset/cover.png" },
            "c_issue": { "_tag": "issueRef", "issueId": "i161" },
            "c_owner": { "_tag": "agentRef", "agentId": "backend" },
            "c_note": { "_tag": "noteRef", "noteId": "note_01..." }
          },
          "noteId": "note_01_row_page",
          "createdAt": 1732752000000,
          "updatedAt": 1732752000000
        }
      ],
      "views": [
        {
          "id": "v_table",
          "name": "All Rows",
          "kind": "table",
          "hiddenColumns": [],
          "columnOrder": ["c_title", "c_verdict", "c_rating"],
          "filterGroup": {
            "conjunction": "and",
            "rules": [{ "columnId": "c_title", "op": "notEmpty" }]
          },
          "sorts": [{ "columnId": "c_delta", "desc": false }],
          "rowDensity": "compact",
          "summaries": [
            { "columnId": "c_title", "op": "count" },
            { "columnId": "c_delta", "op": "sum" }
          ]
        },
        {
          "id": "v_board",
          "name": "By Status",
          "kind": "board",
          "groupBy": "c_verdict",
          "hideEmptyGroups": false,
          "showEmptyFields": false
        },
        {
          "id": "v_gallery",
          "name": "Shelf",
          "kind": "gallery",
          "gallery": {
            "coverColumnId": "c_shot",
            "aspectRatio": "2:3",
            "fit": "cover",
            "cardSize": "md",
            "showSubtitle": true
          }
        },
        {
          "id": "v_timeline",
          "name": "Timeline",
          "kind": "timeline"
        }
      ]
    }
  ]
}
```

## All 16 `BaseColumnKind` Values

`BaseColumn` fields: `id`, `name`, `kind`, optional `options?: BaseSelectOption[]`, `agentConfig?: BaseAgentColumnConfig`, `formula?: string`, `width?: number`, `isPrimary?: boolean`, `description?: string`, `defaultValue?: BaseCellValue`, `constraints?: BaseColumnConstraints`, `frozen?: boolean`.

| `kind` | Cell `_tag` | Column Config & Semantics |
|---|---|---|
| `text` | `text` | Plain text or Markdown with `[[note:...]]` / `[[issue:...]]` links |
| `number` | `number` | Numeric scalar; supports `min`, `max`, `precision`, and `sum`/`avg`/`min`/`max` summaries |
| `select` | `text` | Single choice; `options: [{ value, label?, color? }]`; `strictOptions` defaults `true` unless `allowCreateOption` |
| `multiSelect` | `strings` | Multiple choice tags; supports `maxSelected` and `strictOptions` |
| `date` | `text` or `dateRange` | ISO-8601 date (`"2026-11-28"`) or `{ _tag: "dateRange", start, end? }`; drives `timeline` view |
| `checkbox` | `bool` | Boolean toggle (`true` -> `1.0`, `false` -> `0.0` in numeric formulas) |
| `media` | `text` or `strings` | Relative `asset/...` path(s) or attachment id; drives `gallery` cover |
| `issueRef` | `issueRef` | Live link to an `Issue` (`issueId`); optional `allowedRepo` constraint |
| `agentRef` | `agentRef` | Reference to an `Agent` profile (`agentId`) |
| `agentAction` | `agentRun` | Batch agent execution column configured by `agentConfig` |
| `noteRef` | `noteRef` | Link to another `Note` (`noteId`); optional `allowedNoteTypes` constraint |
| `formula` | computed | Pure Rust deterministic projection from `formula` expression; not stored in `row.cells` |
| `rating` | `number` | 1..N star rating bounded by `constraints.ratingMax` (default 5) |
| `progress` | `progress` or `number` | `{ _tag: "progress", current, total? }` progress bar or percentage `0..=100` |
| `url` | `text` | Validated `http://` or `https://` URL |
| `compare` | `compare` | Before/after screenshot pairs grouped by `label` (浅色, 深色, 窄屏); each pair `{ label, before?, after, annotations? }` names `asset/...` paths or attachment URLs like the `compare` doc block |

## All 11 `BaseCellValue` (`_tag`) Variants

Every cell in `BaseRow.cells`, `vv_base_row_mutate`, or `vv_base_upsert_row` MUST carry `_tag`:

```json
{ "_tag": "text", "value": "Summary text" }
{ "_tag": "number", "value": 42.5 }
{ "_tag": "bool", "value": true }
{ "_tag": "strings", "items": ["rust", "perf"] }
{ "_tag": "progress", "current": 340, "total": 610 }
{ "_tag": "dateRange", "start": "2026-11-01", "end": "2026-11-28" }
{ "_tag": "issueRef", "issueId": "i162" }
{ "_tag": "noteRef", "noteId": "note_01..." }
{ "_tag": "agentRef", "agentId": "backend" }
{
  "_tag": "agentRun",
  "status": "spawned",
  "summary": "Spawned issue #188",
  "sessionId": "s_01...",
  "spawnedIssueId": "i188",
  "updatedAt": 1732752000000
}
{
  "_tag": "compare",
  "shots": [{ "label": "浅色", "before": "asset/before-light.png", "after": "asset/after-light.png" }]
}
```

## All `BaseViewKind`, 16 `BaseFilterOp`, and 9 `BaseSummaryOp` Values

- **`BaseViewKind` (`view.kind`)**: `table`, `board`, `gallery`, `timeline`.
- **`BaseFilterOp`**: `eq`, `neq`, `contains`, `notContains`, `startsWith`, `gt`, `gte`, `lt`, `lte`, `isAnyOf`, `isNoneOf`, `before`, `after`, `isBetween`, `notEmpty`, `empty`.
- **`BaseFilterGroup`**: recursive `{ "conjunction": "and" | "or", "rules": [...], "groups"?: [...] }`.
- **`BaseSummaryOp`**: `count`, `countEmpty`, `countFilled`, `percentFilled`, `unique`, `sum`, `avg`, `min`, `max`.
- **`BaseSortRule` (`sorts[]`)**: `{ "columnId": "...", "desc": true | false }`.

## Row = Page (`BaseRow.noteId`) & Mutations

- Every row binds a first-class `NoteType::Doc` page (`BaseRow.noteId`, created with `parentId: <base_note_id>`, `inTree: false`).
- Updating a row's primary column syncs `Note.title`; renaming the backing `Doc` note syncs `row.cells[primaryCol]`.
- Deleting a row via `vv_base_row_mutate` (`op: "delete"`) cleans up its hidden backing `Doc` note and links.
- Use `vv_base_create`, `vv_base_schema_mutate`, `vv_base_view_mutate`, `vv_base_row_mutate`, `vv_base_upsert_row`, and `vv_base_run_agent_column` instead of rewriting raw `structure/base.json`.
