# Doc JSON Format (`structure/doc.json`)

`structure/doc.json` stores a serialized `DocDocument` (`crates/protocol/src/contract/note.rs`):

```json
{
  "version": 1,
  "blocks": [
    {
      "id": "b1",
      "type": "heading",
      "level": 1,
      "text": "Architecture Overview"
    },
    {
      "id": "b2",
      "type": "prose",
      "text": "See [[note:note_01]] and #42 for context."
    }
  ]
}
```

## `DocBlock` Wrapper

Every block in `blocks` (or passed as `block` to `note_doc_append_block` / `vv_doc_append_block`) uses camelCase wire keys:

- `id` (`string`, required): stable block identifier (e.g. `"b1"`, `"b_kpi_1"`).
- `type` (`string`, required): one of the 30 `BlockKind` wire discriminators below; its variant fields are flattened at the top level of the block object.
- `collapsed` (`boolean`, optional): fold state; any block may carry it and it hides that block's `children` (commonly `true` on `toggle` blocks holding long logs).
- `children` (`DocBlock[]`, optional): the only nesting in a doc. Sub-items of a list item, the body of a `toggle`, the `column` blocks of `columns` and each column's content all live here; every block may have children.

### Closed vocabularies

These fields take one of a fixed set of values; anything else is rejected when the block is written, with an error naming the bad value and the allowed ones.

<!-- vocabulary:begin -->
| Field | Allowed values |
|---|---|
| `callout.tone` | `info`, `tip`, `warn`, `danger`, `note` |
| `kpi.items[].tone` | `info`, `ok`, `warn`, `bad` |
| `chart.kind` | `bar`, `line`, `area` |
| `table.alignments[]` | `left`, `center`, `right` |
| `media.mediaKind` | `image`, `audio`, `video` |
| `issueList.status` | `backlog`, `todo`, `in_progress`, `in_review`, `done`, `canceled` |
<!-- vocabulary:end -->

### Nesting rules

- A list is a run of sibling item blocks, one block per item: `bulleted`, `numbered` or `todo`. Nested items go in the item's `children`.
- `numbered` items count themselves: an item's number is 1 plus the number of adjacent `numbered` siblings right before it. Any other block between them restarts the count.
- `toggle` holds only its `title`; its body is its `children`.
- `columns` has no fields; its `children` are `column` blocks only, and each `column`'s `children` are that column's content.

```json
{
  "id": "b_steps",
  "type": "numbered",
  "text": "Reproduce the lock wait",
  "children": [
    { "id": "b_steps_a", "type": "bulleted", "text": "Run `just vdp note`" },
    { "id": "b_steps_b", "type": "todo", "checked": false, "text": "Attach the trace" }
  ]
}
```

Incremental append call shape (`note_doc_append_block` / `vv_doc_append_block`):

```json
{
  "id": "note_01...",
  "afterBlockId": "b2",
  "block": {
    "id": "b_kpi_1",
    "type": "kpi",
    "items": [
      { "label": "Lock Sites", "value": "92", "delta": "-39", "tone": "ok" }
    ]
  }
}
```

## All 30 `BlockKind` Contracts

### Basic (7)

| `type` | Required Fields | Optional Fields | Notes |
|---|---|---|---|
| `prose` | `text: string` | — | Paragraph; extracts `[[note:<id>]]`, `[[issue:<id>]]`, `#<num>` links |
| `heading` | `level: 1\|2\|3`, `text: string` | — | Drives `toc` and `NotePreview.Doc.outline` |
| `bulleted` | `text: string` | — | One bulleted list item; sub-items in `children` |
| `numbered` | `text: string` | — | One numbered list item; number counts adjacent `numbered` siblings; sub-items in `children` |
| `todo` | `checked: boolean`, `text: string` | — | Checklist item; indexed into outline; sub-tasks in `children` |
| `quote` | `text: string` | `attribution?: string` | Block quote with optional attribution |
| `divider` | — | — | Horizontal rule (`---`) |

```json
{ "id": "b_prose", "type": "prose", "text": "Linked to [[note:note_01]] and #162." }
```

```json
{ "id": "b_h2", "type": "heading", "level": 2, "text": "Key Findings" }
```

```json
{ "id": "b_item_1", "type": "bulleted", "text": "Check [[issue:i162]]" }
```

```json
{ "id": "b_item_2", "type": "numbered", "text": "Run just check", "children": [{ "id": "b_item_2a", "type": "numbered", "text": "Then just pr" }] }
```

```json
{ "id": "b_todo", "type": "todo", "checked": true, "text": "Update doc/base format contracts" }
```

```json
{ "id": "b_quote", "type": "quote", "text": "Evidence first; drop unverified claims.", "attribution": "Engineering Governance" }
```

```json
{ "id": "b_div", "type": "divider" }
```

### Structure & Writing (10)

| `type` | Required Fields | Optional Fields | Notes |
|---|---|---|---|
| `toggle` | `title: string` | wrapper `collapsed?: boolean`, `children?: DocBlock[]` | Collapsible section; body in `children`; use `collapsed: true` for verbose build/test logs |
| `callout` | `tone` (closed vocabulary), `text: string` | `title?: string` | Highlighted banner; use at top for Attention / user decisions |
| `code` | `code: string` | `language?: string` | Syntax-highlighted code block; links are not extracted from code |
| `table` | `headers: string[]`, `rows: string[][]` | `alignments?` (one closed-vocabulary value per column) | Simple static table; use `NoteType::Base` + `baseEmbed` for multi-view/formula datasets |
| `bookmark` | `url: string` | `title?: string`, `description?: string` | Rich external link card |
| `toc` | — | `maxLevel?: number` | Dynamic table of contents from `heading` blocks (default `1..=3`) |
| `math` | `expression: string` | `display?: boolean` | LaTeX math block (`display: true`) or inline formula |
| `columns` | — | wrapper `children: column[]` | 2–4 side-by-side columns; its `children` are `column` blocks only |
| `column` | — | `widthRatio?: number`, wrapper `children?: DocBlock[]` | One column inside `columns`; its `children` are the column content |
| `pageBreak` | — | `title?: string`, `speakerNotes?: string` | Slide boundary in Presenter Mode (`slideCount + 1`) |

```json
{
  "id": "b_toggle",
  "type": "toggle",
  "title": "Raw verification log (42 lines)",
  "collapsed": true,
  "children": [{ "id": "b_toggle_log", "type": "code", "language": "text", "code": "vp run docs:verify -> ok\nvp run scripts:test -> 100% pass" }]
}
```

```json
{
  "id": "b_callout",
  "type": "callout",
  "tone": "warn",
  "title": "Attention: Decision Needed",
  "text": "Option A (Recommended): Keep HTTP v1 wire shape unchanged."
}
```

```json
{ "id": "b_code", "type": "code", "language": "bash", "code": "make verify-fast BASE=origin/main" }
```

```json
{
  "id": "b_table",
  "type": "table",
  "headers": ["Gate", "Result"],
  "rows": [["docs:verify", "pass"], ["scripts:test", "pass"]],
  "alignments": ["left", "right"]
}
```

```json
{
  "id": "b_bookmark",
  "type": "bookmark",
  "url": "https://vibevalley.dev",
  "title": "VibeValley",
  "description": "Local-first AI engineering workbench"
}
```

```json
{ "id": "b_toc", "type": "toc", "maxLevel": 3 }
```

```json
{ "id": "b_math", "type": "math", "expression": "S = \\frac{1}{(1 - p) + p / s}", "display": true }
```

```json
{
  "id": "b_cols",
  "type": "columns",
  "children": [
    { "id": "b_col_l", "type": "column", "widthRatio": 2, "children": [{ "id": "b_c1", "type": "prose", "text": "Left summary" }] },
    { "id": "b_col_r", "type": "column", "widthRatio": 1, "children": [{ "id": "b_c2", "type": "prose", "text": "Right evidence" }] }
  ]
}
```

```json
{ "id": "b_slide", "type": "pageBreak", "title": "Benchmark Results", "speakerNotes": "Median of 5 interleaved release runs." }
```

### Data & VibeValley (9)

| `type` | Required Fields | Optional Fields | Notes |
|---|---|---|---|
| `kpi` | `items: { label, value, delta?, tone? }[]` | — | Tabular metric cards; `tone` is a closed vocabulary; leave `delta` out when there is no change to report |
| `chart` | `kind` (closed vocabulary), `labels: string[]`, `series: { name: string, data: number[] }[]` | `title?: string` | Native `vv_chart` |
| `diagram` | `source: string` | `title?: string` | Native Mermaid diagram (`flowchart`, `sequenceDiagram`, `stateDiagram-v2`, `classDiagram`, `erDiagram`) |
| `compare` | `beforeLabel`, `afterLabel`, `beforeAsset`, `afterAsset` (`string`) | `title?: string` | Visual before/after slider using relative `asset/...` paths |
| `media` | `mediaKind` (closed vocabulary), `src: string` | `caption?: string` | Media embed pointing to `asset/...` or attachment URL |
| `preview` | `entry: string` | `height?: number`, `title?: string` | Sandboxed HTML preview pointing to `structure/...` (no `allow-same-origin`) |
| `baseEmbed` | `noteId: string` | `sheetId?: string`, `viewId?: string` | Embeds a live `NoteType::Base` view; writes `LinkRelation::Embed` edge |
| `issueCard` | `issueId: string` | — | Live single-issue status card; writes `LinkRelation::Embed` edge |
| `issueList` | — | `repo?: string`, `status?` (closed vocabulary), `tag?: string`, `limit?: number` | Live filtered issue list from `BoardSlice` |

```json
{
  "id": "b_kpi",
  "type": "kpi",
  "items": [
    { "label": "Kept Commits", "value": "6", "delta": "+6", "tone": "ok" },
    { "label": "Reverted", "value": "1", "delta": "0 net debt", "tone": "info" }
  ]
}
```

```json
{
  "id": "b_chart",
  "type": "chart",
  "title": "Latency (ms)",
  "kind": "bar",
  "labels": ["Baseline", "Candidate"],
  "series": [{ "name": "p50", "data": [48.2, 21.4] }]
}
```

```json
{
  "id": "b_diagram",
  "type": "diagram",
  "title": "Patrol Loop",
  "source": "flowchart LR\n  Sensors --> Hypothesis --> Gate --> Verdict"
}
```

```json
{
  "id": "b_compare",
  "type": "compare",
  "title": "Note Editor Dark Theme",
  "beforeLabel": "Before",
  "afterLabel": "After",
  "beforeAsset": "asset/before-dark.png",
  "afterAsset": "asset/after-dark.png"
}
```

```json
{
  "id": "b_media",
  "type": "media",
  "mediaKind": "image",
  "src": "asset/vdp-note-light.png",
  "caption": "VDP verification screenshot"
}
```

```json
{
  "id": "b_preview",
  "type": "preview",
  "entry": "structure/demo.html",
  "height": 360,
  "title": "Interactive Prototype"
}
```

```json
{
  "id": "b_base",
  "type": "baseEmbed",
  "noteId": "note_01a21e90b89a721e910540c4bcf86f44",
  "sheetId": "sheet1",
  "viewId": "v_board"
}
```

```json
{ "id": "b_issue", "type": "issueCard", "issueId": "i162" }
```

```json
{ "id": "b_issues", "type": "issueList", "repo": "vibevalley", "status": "in_progress", "tag": "Note", "limit": 10 }
```

### Interactive Visuals, Typesetting & External Embeds (5)

| `type` | Required Fields | Optional Fields | Notes |
|---|---|---|---|
| `svgArtifact` | `svgMarkup: string` | `title?: string`, `steps?: SvgArtifactStep[]`, `annotations?: SvgNodeAnnotation[]`, `widgetSpec?: string` | Native `VvSvgStage` interactive architecture stage with walkthrough stepper and bidirectional `VvGenUi` state sync |
| `embed` | `url: string` | `mode?: "card"\|"player"`, `meta?: EmbedMeta`, `caption?: string` | Rich external embed (YouTube/Bilibili click-to-load facade, zero-WebView X/Twitter card, GitHub/Figma/Web OpenGraph card) |
| `motionScene` | `source: string` | `title?: string`, `durationSecs?: number`, `posterTimeSecs?: number`, `height?: number`, `autoplay?: boolean`, `loopPlayback?: boolean` | Deterministic 2D + SVG Dolly motion timeline block |
| `widget` | `widgetId: string` | `title?: string`, `source?: string`, `props?: object`, `stateKey?: string`, `height?: number` | Sandboxed QuickJS + `VvGenUi` interactive widget block |

#### Papertrails Explainable Architecture SVG Specification (`svgArtifact`)

When authoring `svgMarkup` for `svgArtifact`:

1. **Semantic CSS Palette (`var(--vv-*)`)**: Use `var(--vv-bg)`, `var(--vv-surface)`, `var(--vv-ink)`, `var(--vv-muted)`, `var(--vv-line)`, `var(--vv-accent)`, `var(--vv-accent-soft)`, `var(--vv-ok)`, `var(--vv-warn)`, and `var(--vv-water)`. `VvSvgStage` injects both Light and Dark Papertrails definitions and resolves them to concrete hex colors for retina `resvg` rasterization.
2. **Geometry & Typography Hygiene**:
   - Declare explicit `viewBox="0 0 W H"` and rounded rectangles (`rx="8"`–`12"`).
   - Keep `>= 14px` padding between `<text>` baselines and card borders; use orthogonal connectors (`M x1 y1 L x2 y1 L x2 y2`) for clean routing.
   - Never use `<foreignObject>` or external scripts.
3. **Interactive Walkthrough & State Bindings**:
   - `data-node="<id>"` (or `data-node-id`) on `<rect>` / `<g>` registers a clickable hit-target matched against `annotations[].nodeId` and `steps[].focusNodes`.
   - `data-group="<group>"` groups related nodes; `data-edge-from="<src>" data-edge-to="<dst>"` tags edges.
   - `data-step="1,2"` or `data-step="*"` drives the walkthrough stepper (non-matching steps dim to `opacity="0.24"` when `activeStep > 0`).
   - `data-bind-text="{{key}}..."`, `data-bind-visible="boolKey"` / `"!boolKey"`, `data-bind-stroke="toneKey"`, and `{{key}}` inside `<text>` bind live state from the linked `widgetSpec` (`VvGenUi`) JSONL controls.

```json
{
  "id": "b_svg_stage",
  "type": "svgArtifact",
  "title": "Outbox Pipeline",
  "svgMarkup": "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 640 200\"><rect data-node=\"gateway\" data-step=\"1\" x=\"32\" y=\"68\" width=\"150\" height=\"60\" rx=\"10\" fill=\"var(--vv-surface)\" stroke=\"var(--vv-line)\" stroke-width=\"1.5\"/><text x=\"107\" y=\"103\" text-anchor=\"middle\" fill=\"var(--vv-ink)\" font-size=\"14\" data-bind-text=\"Gateway {{qps}}/s\">Gateway</text><path data-edge-from=\"gateway\" data-edge-to=\"outbox\" data-step=\"2\" d=\"M 182 98 L 250 98\" stroke=\"var(--vv-line)\" stroke-width=\"1.5\" fill=\"none\"/><rect data-node=\"outbox\" data-step=\"2\" data-bind-stroke=\"outboxTone\" x=\"250\" y=\"68\" width=\"160\" height=\"60\" rx=\"10\" fill=\"var(--vv-surface)\" stroke=\"var(--vv-accent)\" stroke-width=\"2\"/><text x=\"330\" y=\"103\" text-anchor=\"middle\" fill=\"var(--vv-ink)\" font-size=\"14\">Service + Outbox</text></svg>",
  "steps": [
    { "step": 1, "title": "Ingress", "summary": "Boundary validation", "focusNodes": ["gateway"] },
    { "step": 2, "title": "Outbox Tx", "summary": "Atomic persistence + enqueue", "focusNodes": ["outbox"] }
  ],
  "annotations": [
    { "nodeId": "gateway", "title": "Gateway", "detail": "Boundary decode & auth", "badge": "HTTP/IPC", "statePatchJson": "{\"outboxTone\":\"water\"}" },
    { "nodeId": "outbox", "title": "Service + Outbox", "detail": "Single DB transaction", "badge": "SQLite WAL", "statePatchJson": "{\"outboxTone\":\"accent\"}" }
  ],
  "widgetSpec": "{\"op\":\"state_init\",\"state\":{\"qps\":1200,\"outboxTone\":\"accent\"}}\n{\"op\":\"set_node\",\"root\":true,\"node\":{\"id\":\"root\",\"kind\":\"select\",\"bind\":\"outboxTone\",\"label\":\"Outbox Tone\",\"options\":[{\"value\":\"accent\",\"label\":\"Normal\"},{\"value\":\"warn\",\"label\":\"Backpressure\"}]}}\n{\"op\":\"done\"}"
}
```

```json
{
  "id": "b_embed",
  "type": "embed",
  "url": "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=42",
  "mode": "player"
}
```

```json
{ "id": "b_motion", "type": "motionScene", "title": "Sweep", "source": "{}", "durationSecs": 3 }
```

```json
{ "id": "b_widget", "type": "widget", "widgetId": "counter", "title": "Counter", "height": 220 }
```
