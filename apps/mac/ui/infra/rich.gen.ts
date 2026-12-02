// Generated from crates/rich via Rust registry metadata (just gen-rich). Do not edit.
/* oxlint-disable vibevalley/one-absent -- Rust Option<T> native props accept either null or omission from JS */
import type { ComponentHostProps, JSX, Modifiers } from "nsh";
import type { TextViewClasses, TextViewLinks, TextViewStyles } from "nsh/base";
import type { ActivityFoldEntry, ActivityFoldRow, BaseCellValue, BaseColumnConstraints, BaseColumnKind, BaseDateBounds, BaseRatingRange, BaseRow, BoardTextToken, CompareMarkdownSegment, CompareSpec, DocBlock, FeedFoldEntry, FeedFoldRow, Issue, IssueCanceled, IssueRef, IssueStatus, Landing, MediaAnnotation, MediaAnnotationRect, SwitchTarget, ToolPreview, WikiSegment } from "@vibevalley/protocol";

/** One pre-formatted cell display payload passed to `VvBaseGrid`. */
export interface VvBaseGridCell {
  colId: string;
  text: string;
  /** Optional semantic tone (`"ok"`, `"warn"`, `"bad"`, `"info"`, `"muted"`). */
  tone?: string | null;
  checked?: boolean | null;
  badge?: boolean | null;
}

/** Payload emitted when a cell is pressed so the TSX shell can open a popover or inline editor. */
export interface VvBaseGridCellEvent {
  rowId: string;
  colId: string;
  rowIndex: number;
  colIndex: number;
  anchorX: number;
  anchorY: number;
  anchorW: number;
  anchorH: number;
}

/** One column definition passed to `VvBaseGrid` without JSON serialization. */
export interface VvBaseGridColumn {
  id: string;
  name: string;
  kind: string;
  width: number;
  frozen?: boolean | null;
  summary?: string | null;
}

/** Payload emitted when a column header is pressed (sort/filter menu). */
export interface VvBaseGridColumnEvent {
  colId: string;
}

/** Payload emitted when a column width is adjusted. */
export interface VvBaseGridResizeEvent {
  colId: string;
  width: number;
}

/** One table row passed to `VvBaseGrid`. */
export interface VvBaseGridRow {
  id: string;
  index: number;
  cells: VvBaseGridCell[];
  selected?: boolean | null;
}

/** Payload emitted when a row gutter or row opener is pressed. */
export interface VvBaseGridRowEvent {
  rowId: string;
}

/** Tabular labels and series extracted from a chart specification. */
export interface VvChartTableData {
  /** Category labels along the primary axis. */
  labels: string[];
  /** Numeric series columns. */
  series: VvChartTableSeries[];
}

/** One tabular series extracted from a chart specification for CSV/table preview. */
export interface VvChartTableSeries {
  /** Series display name. */
  name: string;
  /** Numeric values aligned with `labels`. */
  data: number[];
}

/** Payload emitted when a user copies a code block. */
export interface VvCodeCopyEvent {
  /** Copied code text. */
  code: string;
  /** Language of the code block, if specified. */
  language?: string | null;
}

/** Payload emitted when an interactive Mermaid diagram node with metadata/links is pressed. */
export interface VvDiagramNodePressEvent {
  nodeId: string;
  label: string;
  /** `"issue" | "note" | "url" | ""` */
  linkKind: string;
  linkTarget: string;
  source: string;
}

/** Payload emitted when an interactive Mermaid diagram preview is pressed. */
export interface VvDiagramPressEvent {
  /** Raw Mermaid source text of the pressed diagram. */
  source: string;
}

/** Typed Mermaid preview result returned by `VvRichExport::render_diagram_preview`. */
export interface VvDiagramPreviewResult {
  /** Whether Mermaid rendering succeeded. */
  ok: boolean;
  /** Rendered SVG markup when `ok` is `true`. */
  svg?: string | null;
  /** Intrinsic SVG width in points. */
  width?: number | null;
  /** Intrinsic SVG height in points. */
  height?: number | null;
  /** Human-readable parse/layout error when `ok` is `false`. */
  error?: string | null;
}

/** Payload emitted when a table cell or header cell is selected. */
export interface VvDocTableCellEvent {
  rowIndex: number;
  colIndex: number;
  isHeader: boolean;
  value: string;
  anchorX: number;
  anchorY: number;
  anchorW: number;
  anchorH: number;
}

/** One column specification passed to `VvDocTable` without JSON serialization. */
export interface VvDocTableColumn {
  header: string;
  /** Optional explicit width in logical points. */
  width?: number | null;
  /** Optional explicit text alignment (`"left"`, `"center"`, `"right"`). */
  align?: string | null;
  /** Optional active sort indicator (`"asc"`, `"desc"`). */
  sortDir?: string | null;
}

/** Payload emitted when a column header is pressed (sort / alignment menu). */
export interface VvDocTableColumnEvent {
  colIndex: number;
  sortDir?: string | null;
}

/** Payload emitted when a column width is resized. */
export interface VvDocTableResizeEvent {
  colIndex: number;
  width: number;
}

/** One table row passed to `VvDocTable` without JSON serialization. */
export interface VvDocTableRow {
  cells: string[];
  /** Optional explicit row height in logical points. */
  height?: number | null;
  selected?: boolean | null;
}

/** Payload emitted when an interactive control inside `VvGenUi` triggers an action or state update. */
export interface VvGenUiActionEvent {
  /** Logical action identifier (e.g. `"state_change"` or custom renderer action name). */
  action: string;
  /** Serialized string payload associated with the action. */
  payload: string;
  /** Serialized full JSON state object snapshot after the action. */
  stateJson: string;
}

/** The difference mask of a before/after pair, returned by `VvRichExport::image_diff_mask`. */
export interface VvImageDiffMask {
  ok: boolean;
  /** The mask as a PNG data URL, `width` by `height`: changed pixels in red, the rest transparent. */
  maskDataUrl?: string | null;
  width: number;
  height: number;
  beforeWidth: number;
  beforeHeight: number;
  afterWidth: number;
  afterHeight: number;
  /** The share of the mask's pixels that changed, 0 to 1. */
  changed: number;
  error?: string | null;
}

/** One formatting or link mark on a `VvInlineSpan` returned across `"vibevalley/rich"`. */
export interface VvInlineMark {
  /** Mark kind (`"bold"`, `"italic"`, `"strike"`, `"code"`, or `"link"`). */
  kind: string;
  /** Link destination URL when `kind == "link"`. */
  href?: string | null;
}

/** Entity reference payload carried by a `VvInlineSpan` when `kind == "ref"`. */
export interface VvInlineRef {
  /** Entity reference kind (`"note"`, `"issue"`, `"issueNumber"`, `"channel"`, or `"project"`). */
  kind: string;
  /** Target identifier or numeric issue string. */
  id: string;
  /** Display label or explicit alias. */
  label: string;
  /** Whether the reference was written as an embed (`![[...]]`). */
  embed: boolean;
  /** Original Markdown source token (`[[note:...]]`, `#42`, etc.). */
  raw: string;
}

/** One structured inline Markdown span exported by `VvCore::parse_inline_spans`. */
export interface VvInlineSpan {
  /** Span kind (`"text"`, `"ref"`, or `"hardBreak"`). */
  kind: string;
  /** Literal text content when `kind == "text"`. */
  text?: string | null;
  /** Entity reference payload when `kind == "ref"`. */
  target?: VvInlineRef | null;
  /** Canonical sorted marks applied to this span (`link`, `bold`, `strike`, `italic`, `code`). */
  marks: VvInlineMark[];
}

/** Payload for `VvMarkdownEvent::IssuePress`. */
export interface VvIssuePressEvent {
  /** Issue number parsed from `#12`. */
  number: number;
}

/** Payload for `VvMarkdownEvent::LinkPress`. */
export interface VvLinkPressEvent {
  /** Target URL or document anchor (`#...`). */
  url: string;
  /** Modifier keys held during the press. */
  modifiers: Modifiers;
}

/** Text scale preset for `VvMarkdown`, matching VibeValley's `Markdown.tsx` and `MarkdownPane.tsx`. */
export type VvMarkdownSize = "base" | "sm" | "doc";

/** Typed LaTeX check result returned by `VvRichExport::check_math`. */
export interface VvMathCheckResult {
  /** Whether the LaTeX expression typesets cleanly. */
  ok: boolean;
  /** Typesetting error detail when `ok` is `false`. */
  error?: string | null;
}

/** Payload for `VvMarkdownEvent::MentionPress`. */
export interface VvMentionPressEvent {
  /** Mentioned handle parsed from `@name`. */
  name: string;
}

/** Typed SVG & optional retina PNG export result returned by `VvRichExport`. */
export interface VvRichExportResult {
  /** Whether rendering succeeded. */
  ok: boolean;
  /** Rendered SVG markup when `ok` is `true`. */
  svg?: string | null;
  /** Optional 2x retina PNG data URL when `include_png` was requested. */
  pngDataUrl?: string | null;
  /** Intrinsic SVG width in points. */
  width?: number | null;
  /** Intrinsic SVG height in points. */
  height?: number | null;
  /** Human-readable error message when `ok` is `false`. */
  error?: string | null;
}

/** Payload emitted when a user clicks an annotated node inside `VvSvgStage`. */
export interface VvSvgNodeSelectEvent {
  /** Logical `data-node` / `data-node-id` identifier of the clicked node. */
  nodeId: string;
  /** Optional `data-group` identifier of the clicked node (`""` when absent). */
  group: string;
  /** First associated `data-step` number (`0` when present on all steps). */
  step: number;
}

/** Payload for `VvMarkdownEvent::TaskPress`. */
export interface VvTaskPressEvent {
  /** Zero-based task checkbox index in reading order. */
  index: number;
  /** Requested checked state after toggling. */
  checked: boolean;
}

/** One scheduled item/lane rendered in `VvTimeline`. */
export interface VvTimelineItem {
  id: string;
  title: string;
  subtitle?: string | null;
  /** Offset in days from timeline origin `0.0`. */
  startDay: number;
  /** Span length in days (clamped to a clickable minimum). */
  durationDays: number;
  /** Optional semantic bar tone (`"leaf"`, `"wheat"`, `"berry"`, `"water"`, `"ok"`, `"warn"`, `"bad"`, `"info"`, `"muted"`). */
  tone?: string | null;
  /** Tree nesting level for parent/sub-issue hierarchy. */
  depth?: number | null;
  isParent?: boolean | null;
  collapsed?: boolean | null;
  selected?: boolean | null;
  overdue?: boolean | null;
  /** Optional completion ratio in `0.0..=1.0`. */
  progress?: number | null;
}

/** Payload emitted when a timeline item bar or label row is pressed. */
export interface VvTimelineItemEvent {
  id: string;
  rowIndex: number;
  anchorX: number;
  anchorY: number;
  anchorW: number;
  anchorH: number;
}

/** Payload emitted when an item is shifted by an integer number of days. */
export interface VvTimelineShiftEvent {
  id: string;
  deltaDays: number;
}

/** One day tick in the timeline header passed without JSON serialization. */
export interface VvTimelineTick {
  dayIndex: number;
  label: string;
  monthLabel?: string | null;
  weekend?: boolean | null;
  today?: boolean | null;
}

/** Payload emitted when a parent row's disclosure control is toggled. */
export interface VvTimelineToggleEvent {
  id: string;
}

/** Payload emitted when a turn/run group header is pressed. */
export interface VvTrajectoryGroupEvent {
  groupId: string;
}

/** One trajectory step or tool call passed to `VvTrajectory` without JSON serialization. */
export interface VvTrajectoryStep {
  seq: number;
  groupId?: string | null;
  groupTitle?: string | null;
  /** Semantic step kind (`"turn"`, `"thought"`, `"tool"`, `"message"`, `"error"`, `"subagent"`, `"status"`). */
  kind: string;
  title: string;
  subtitle?: string | null;
  detail?: string | null;
  /** Optional semantic tone (`"ok"`, `"warn"`, `"bad"`, `"info"`, `"muted"`, `"leaf"`, `"wheat"`, `"berry"`, `"water"`). */
  tone?: string | null;
  /** Nesting level for subagent / child tool steps. */
  depth?: number | null;
  /** Relative start offset in milliseconds from trajectory start for waterfall placement. */
  startMs?: number | null;
  /** Step duration in milliseconds. */
  durationMs?: number | null;
  /** Optional pre-formatted duration label; auto-formatted from `duration_ms` when absent. */
  durationLabel?: string | null;
  /** Optional token summary label (e.g. `"1.4k tok"`). */
  tokensLabel?: string | null;
  expanded?: boolean | null;
  selected?: boolean | null;
  error?: boolean | null;
  running?: boolean | null;
}

/** Payload emitted when a step row or its expand disclosure is pressed. */
export interface VvTrajectoryStepEvent {
  seq: number;
  kind: string;
  groupId?: string | null;
}

/** Payload emitted when local whiteboard edits need persistence via `artifact.file.write` or `artifact.collab.import`. */
export interface VvWhiteboardBatchEvent {
  /** Typed list of whiteboard write operations for directory persistence. */
  writes: VvWhiteboardWrite[];
  /** Base64-encoded incremental Loro CRDT update exported from the in-process replica. */
  collabUpdateB64: string;
  /** Base64-encoded Loro `VersionVector` after the local replica commit. */
  versionVectorB64: string;
}

/** Payload emitted when the user asks the orchestrator about the current selection. */
export interface VvWhiteboardChatEvent {
  /** Selected element IDs passed as view context. */
  selectedIds: string[];
}

/** Payload emitted (throttled) when the local pointer moves in whiteboard world coordinates. */
export interface VvWhiteboardCursorEvent {
  /** Local pointer X coordinate in world space. */
  x: number;
  /** Local pointer Y coordinate in world space. */
  y: number;
  /** Visible world viewport left X coordinate. */
  viewportX: number;
  /** Visible world viewport top Y coordinate. */
  viewportY: number;
  /** Visible world viewport width. */
  viewportW: number;
  /** Visible world viewport height. */
  viewportH: number;
  /** Current camera zoom factor (`1.0` = 100%). */
  zoom: number;
}

/** Payload emitted when the user exports the whiteboard (`svg`, `png`, `json`, or `json-canvas`). */
export interface VvWhiteboardExportEvent {
  /** Export format identifier (`"svg"`, `"png"`, `"json"`, or `"json-canvas"`). */
  format: string;
  /** Suggested file name including extension. */
  filename: string;
  /** MIME type of `content` (`"image/svg+xml"`, `"image/png"`, `"application/json"`). */
  mime: string;
  /** Exported payload text (UTF-8 for SVG/JSON, base64-encoded binary for PNG). */
  content: string;
}

/** One live collaborator presence passed directly into `VvWhiteboard` without JSON encoding. */
export interface VvWhiteboardPresence {
  id: string;
  name: string;
  color?: string | null;
  kind?: string | null;
  x?: number | null;
  y?: number | null;
  w?: number | null;
  h?: number | null;
  status?: string | null;
  selectedIds?: string[] | null;
  viewport?: VvWhiteboardPresenceViewport | null;
  updatedAt?: number | null;
  hideLabel?: boolean | null;
}

/** Camera viewport rectangle of a live whiteboard collaborator. */
export interface VvWhiteboardPresenceViewport {
  x: number;
  y: number;
  w: number;
  h: number;
  zoom?: number | null;
}

/** Payload emitted when the whiteboard selection changes. */
export interface VvWhiteboardSelectionEvent {
  /** Selected element ID strings. */
  ids: string[];
  /** Number of currently selected elements. */
  count: number;
}

/** Payload emitted (throttled) when the local whiteboard camera viewport changes. */
export interface VvWhiteboardViewportEvent {
  /** Visible world viewport left X coordinate. */
  x: number;
  /** Visible world viewport top Y coordinate. */
  y: number;
  /** Visible world viewport width. */
  w: number;
  /** Visible world viewport height. */
  h: number;
  /** Current camera zoom factor (`1.0` = 100%). */
  zoom: number;
}

/** One typed whiteboard directory write operation emitted in `VvWhiteboardBatchEvent`. */
export interface VvWhiteboardWrite {
  /** Directory write operation (`"set"`, `"patch"`, `"delete"`, or `"copy"`). */
  op: string;
  /** Relative note file path (e.g. `"structure/board.json"`). */
  path: string;
  /** Optional file kind (`"text"`, `"json"`, or `"asset"`). */
  kind?: string | null;
  /** Optional serialized file contents. */
  value?: string | null;
  /** Optional source path for `"copy"` operations. */
  from?: string | null;
  /** Optional MIME type for asset writes. */
  mime?: string | null;
  /** Optional optimistic concurrency revision. */
  ifRev?: number | null;
}

/** Payload emitted when a `VvWidget` control or fault card invokes `vv.action.*`. */
export interface VvWidgetActionEvent {
  /** Action identifier (`"copy"`, `"navigate"`, `"suggest"`, `"askAgentFix"`, `"resetState"`, or custom). */
  action: string;
  /** Typed action payload decoded once on the Rust side. */
  payload: VvWidgetActionPayload;
  /** Serialized full JSON object snapshot of `vv.state` when the action fired. */
  stateJson: string;
}

/** Typed action payload fields emitted by `VvWidgetActionEvent`. */
export interface VvWidgetActionPayload {
  /** Text to copy for `"copy"` actions. */
  text?: string | null;
  /** Target route or file path for `"navigate"` / `"suggest"` actions. */
  path?: string | null;
  /** Target URL or href for `"navigate"` actions. */
  href?: string | null;
  /** Proposed file content for `"suggest"` actions. */
  content?: string | null;
  /** Proposed patch text for `"suggest"` actions. */
  patch?: string | null;
  /** Human-readable summary for `"suggest"` actions. */
  summary?: string | null;
  /** Fault kind identifier for `"askAgentFix"` actions. */
  kind?: string | null;
  /** Fault error message for `"askAgentFix"` actions. */
  message?: string | null;
  /** Fault source line number for `"askAgentFix"` actions. */
  line?: number | null;
  /** Fault source column number for `"askAgentFix"` actions. */
  column?: number | null;
  /** Widget source code attached to `"askAgentFix"` actions. */
  source?: string | null;
}

/** Payload emitted when an interactive control inside `VvWidget` mutates `vv.state`. */
export interface VvWidgetStateEvent {
  /** Identifier of the widget instance emitting this state update. */
  widgetId: string;
  /** Serialized full JSON object snapshot of `vv.state` after the interaction. */
  stateJson: string;
  /** Serialized JSON array of incremental `set`/`delete` operations for Loro CRDT sync. */
  patchJson: string;
}

/** Native viewport-culled 2D data grid for VibeValley Base tables. Renders sticky column headers, row-index selection gutters, viewport-culled rows, and an optional summary footer in Rust, emitting narrow cell/row/column events back to the thin TSX shell. */
export interface VvBaseGridProps extends ComponentHostProps {
  /** Ordered column definitions with clamped widths, freeze markers, and optional footer summaries. */
  columns: VvBaseGridColumn[];
  /** Pre-formatted rows to display inside the viewport-culled grid. */
  rows: VvBaseGridRow[];
  /** Row height in logical points (default `34.0`). */
  rowHeight?: number;
  /** Number of leading columns visually pinned with a freeze boundary (default `1`). */
  frozenCount?: number;
  /** Disables interactive edits when `true`. */
  readOnly?: boolean;
  /** Fired when a cell is pressed so the TSX shell can anchor a popover or inline editor. */
  onPressCell?: (event: VvBaseGridCellEvent) => void;
  /** Fired when a row's leading index gutter is pressed to toggle row selection. */
  onToggleRowSelect?: (event: VvBaseGridRowEvent) => void;
  /** Fired when a row is opened for detailed inspection in the side drawer. */
  onOpenRow?: (event: VvBaseGridRowEvent) => void;
  /** Fired when a column header is pressed to open sort/filter actions. */
  onPressHeader?: (event: VvBaseGridColumnEvent) => void;
  /** Fired when a column width is resized. */
  onResizeColumn?: (event: VvBaseGridResizeEvent) => void;
}

/** Native static JSON Canvas view rendered via `vibevalley-canvas` and `ImageSrc::svg_markup`. Reacts to `dark()`, caches rendered SVGs in an LRU cache, offloads large uncached payloads off the UI thread, and falls back to `VvCodeBlock` plus an error message when invalid. */
export interface VvCanvasProps extends ComponentHostProps {
  /** JSON Canvas 1.0 document string. */
  data: string;
  /** Show the subtle dot grid behind nodes (default true). */
  showGrid?: boolean;
  /** Outer canvas padding in points around content bounds (default 32). */
  padding?: number;
  /** When true, incomplete JSON while token-streaming shows a lightweight loading placeholder without polluting the cache or highlighting incomplete JSON on every token. */
  streaming?: boolean;
}

/** Native chart view backed by `vibevalley-chart`. Renders via `ImageSrc::svg_markup` with intrinsic sizing so labels rasterize crisply, offloads large uncached specs off the UI thread, and falls back cleanly to a labeled JSON code block + error message on invalid specs. */
export interface VvChartProps extends ComponentHostProps {
  /** Chart specification text (JSON / JSONC chart spec consumed by `vibevalley-chart`). */
  spec: string;
  /** Optional caption or fallback title for accessibility. */
  title?: string | null;
  /** When true, incomplete JSON while token-streaming shows a lightweight loading placeholder instead of highlighting incomplete JSON on every token. */
  streaming?: boolean;
}

/** Syntax-highlighted fenced code block rendered natively via `vibevalley-shiki` (`vibevalley-onig`). Tracks the surface's light/dark appearance reactively, folds long blocks past `foldLines` (default 16), copies to the clipboard with feedback, and offloads large blocks onto a worker thread while showing plain text immediately. */
export interface VvCodeBlockProps extends ComponentHostProps {
  /** Raw source code to display. */
  code: string;
  /** Optional language identifier (e.g. `"rust"`, `"tsx"`, `"json"`). */
  language?: string | null;
  /** Collapse blocks taller than this many lines (default 16; 0 disables folding). */
  foldLines?: number;
  /** Allow text selection across the code block (default true). */
  selectable?: boolean;
  /** Wrap long lines instead of scrolling horizontally (default false). */
  wrap?: boolean;
  /** Fired after writing the code block's source text to the system clipboard. */
  onCopy?: (event: VvCodeCopyEvent) => void;
}

/** Native Mermaid diagram view rendered via `vibevalley-pele` and `ImageSrc::svg_markup`. Reacts to `dark()`, hits the LRU cache synchronously, offloads uncached layout/SVG rendering off the UI thread, and falls back to `VvCodeBlock` plus a localized error message when the Mermaid source cannot be rendered. */
export interface VvDiagramProps extends ComponentHostProps {
  /** Mermaid diagram source text (flowchart, sequence, pie, etc.). */
  source: string;
  /** Optional maximum width hint in points for responsive layout. */
  maxWidth?: number | null;
  /** When true, renders a compact height-capped preview card that emits `onPress` on click. */
  interactive?: boolean;
  /** Fired when an interactive diagram preview or its expand trigger is pressed. */
  onPress?: (event: VvDiagramPressEvent) => void;
  /** Fired when a node inside an interactive diagram is clicked. */
  onNodePress?: (event: VvDiagramNodePressEvent) => void;
}

/** Native viewport-culled document table with horizontal scroll, overflow-safe truncation, auto-numeric alignment, and narrow cell/header events. */
export interface VvDocTableProps extends ComponentHostProps {
  /** Ordered column headers, widths, alignments, and sort indicators. */
  columns: VvDocTableColumn[];
  /** Ordered body rows to render inside the viewport-culled table. */
  rows: VvDocTableRow[];
  /** Default body row height in logical points (default `34.0`). */
  rowHeight?: number;
  /** Optional currently-selected body row index for active cell highlighting. */
  selectedRow?: number | null;
  /** Optional currently-selected column index for active cell highlighting. */
  selectedCol?: number | null;
  /** Renders the header row when `true` (default `true`). */
  showHeader?: boolean;
  /** Alternates subtle row shading when `true`. */
  striped?: boolean;
  /** Disables interactive edit cues when `true`. */
  readOnly?: boolean;
  /** Fired when a table body cell is clicked so the TSX shell can anchor an inline editor. */
  onSelectCell?: (event: VvDocTableCellEvent) => void;
  /** Fired when a column header is clicked to trigger sorting or open column controls. */
  onPressHeader?: (event: VvDocTableColumnEvent) => void;
  /** Fired when a column width is updated. */
  onResizeColumn?: (event: VvDocTableResizeEvent) => void;
}

/** Native generative UI surface backed by `vibevalley-genui`. Renders all 19 `ResolvedNodeKind` variants natively using `nsh_core` / `nsh_base` elements with reactive signals and embedded `VvChart` / `VvDiagram` / `VvCanvas` / `VvCodeBlock`, falling back cleanly to a JSON code block + error readout when the spec cannot be decoded. */
export interface VvGenUiProps extends ComponentHostProps {
  /** Generative UI specification string (JSONL patch stream or standalone `GenUiSpec` JSON). */
  spec: string;
  /** When true, streams incremental JSONL prefixes without finalizing an incomplete trailing line. */
  streaming?: boolean;
  /** Optional external state object synced bidirectionally into the runtime store. */
  state?: Readonly<Record<string, unknown>> | null;
  /** Fired when a rendered GenUI control dispatches an action or mutates reactive state. */
  onAction?: (event: VvGenUiActionEvent) => void;
}

/** Native vector icon view backed by the static reicon path registry in `vibevalley-rich`. Draws directly on `nsh_core::prelude::canvas` with lazily cached parsed SVG paths, scaling crisply to any `size` and repainting reactively on `name`, `size`, `color`, `tone`, `alpha`, theme tokens, or light/dark appearance changes. */
export interface VvIconProps extends ComponentHostProps {
  /** Workbench icon name from `ICON_NAMES`. */
  name: string;
  /** Square icon edge length in points (default: `16.0`). */
  size?: number;
  /** CSS color string (hex, `rgb()`, `rgba()`, `hsl()`, or named color); wins over `tone` when set. */
  color?: string;
  /** Theme color name (`ink`, `muted`, `on-rail`, ...) resolved natively for the appearance shown, so a light/dark switch repaints without JS pushing a new `color`; unknown or empty falls back to ink. */
  tone?: string;
  /** Opacity multiplier (0..1) applied to the resolved color (default: `1.0`). */
  alpha?: number;
  /** Optional accessible label; when non-empty, exposes the icon as an accessible image. */
  label?: string | null;
}

/** VibeValley's native Markdown renderer wrapping `nsh_base::text_view()`. Supports GitHub Flavored Markdown, `ratex` math, GitHub alerts, incremental streaming, `#12` issue references, `@mentions`, pure-Rust Shiki code blocks, Mermaid diagrams, JSON Canvas, native SVG Charts, reactive GenUI surfaces, and QuickJS widgets with zero JS string-splicing. */
export interface VvMarkdownProps extends ComponentHostProps {
  /** Markdown source text to render. */
  text: string;
  /** Typography scale (`"base"`, `"sm"`, or `"doc"`). */
  size?: VvMarkdownSize;
  /** Optional base directory used to resolve relative image paths (e.g. parent dir of a `.md` file). */
  baseDir?: string | null;
  /** Enable `@mention` inline parsing (default false). */
  mentions?: boolean;
  /** Stream-repair mode for AI replies still arriving token by token (preserves incremental parsing). */
  streaming?: boolean;
  /** Allow text selection across rendered blocks (default true). */
  selectable?: boolean;
  /** The `VvCore.setIssueDirectory` revision `#12` chips are drawn from; chips redraw when it changes. */
  issueRevision?: number;
  /** How link presses behave (`"report"` default, or `"open"`). */
  links?: TextViewLinks;
  /** Optional Tailwind class overrides per `TextView` part. */
  classes?: TextViewClasses;
  /** Optional inline style overrides per `TextView` part. */
  styles?: TextViewStyles;
  /** Fired when a standard Markdown link is pressed. */
  onLinkPress?: (event: VvLinkPressEvent) => void;
  /** Fired when an inline `#12` issue reference is pressed. */
  onIssuePress?: (event: VvIssuePressEvent) => void;
  /** Fired when an inline `@mention` is pressed. */
  onMentionPress?: (event: VvMentionPressEvent) => void;
  /** Fired when a GFM task list checkbox is toggled. */
  onTaskPress?: (event: VvTaskPressEvent) => void;
  /** Fired when a fenced code block inside the Markdown is copied. */
  onCodeCopy?: (event: VvCodeCopyEvent) => void;
  /** Fired when an embedded ` ```genui ` block emits an action. */
  onGenUiAction?: (event: VvGenUiActionEvent) => void;
  /** Fired when an embedded ` ```mermaid ` diagram preview is pressed. */
  onDiagramPress?: (event: VvDiagramPressEvent) => void;
  /** Fired when an embedded ` ```widget ` block mutates `vv.state`. */
  onWidgetStateChange?: (event: VvWidgetStateEvent) => void;
  /** Fired when an embedded ` ```widget ` block dispatches `vv.action.*`. */
  onWidgetAction?: (event: VvWidgetActionEvent) => void;
}

/** Native interactive SVG architecture stage rendered via `ImageSrc::svg_markup` + hit-test overlay. */
export interface VvSvgStageProps extends ComponentHostProps {
  /** Raw SVG markup containing `data-node`, `data-step`, `data-edge-*`, or `data-bind-*` annotations. */
  svgMarkup: string;
  /** Optional state object binding dynamic SVG text, visibility, and stroke tones. */
  state?: Readonly<Record<string, unknown>> | null;
  /** Optional active walkthrough step number (`0` or omitted shows all steps at full opacity). */
  activeStep?: number | null;
  /** Optional maximum display width in points. */
  maxWidth?: number | null;
  /** Fired when a user clicks a node inside the interactive SVG architecture stage. */
  onNodeSelect?: (event: VvSvgNodeSelectEvent) => void;
}

/** Native viewport-culled 2D schedule / Gantt timeline for VibeValley issues and Bases. */
export interface VvTimelineProps extends ComponentHostProps {
  /** Ordered timeline lanes to display inside the viewport-culled canvas. */
  items: VvTimelineItem[];
  /** Ordered day ticks covering `[0, ticks.len())`. */
  ticks: VvTimelineTick[];
  /** Horizontal width per day in logical points (default `28.0`). */
  dayWidth?: number;
  /** Lane height in logical points (default `36.0`). */
  rowHeight?: number;
  /** Pinned left label column width in logical points (default `220.0`). */
  labelWidth?: number;
  /** Optional fractional day offset for the vertical today hairline marker. */
  todayDay?: number | null;
  /** Disables interactive schedule shifts when `true`. */
  readOnly?: boolean;
  /** Fired when a timeline row or Gantt bar is clicked. */
  onSelectItem?: (event: VvTimelineItemEvent) => void;
  /** Fired when a parent item's expand/collapse chevron is pressed. */
  onToggleCollapse?: (event: VvTimelineToggleEvent) => void;
  /** Fired when an item's schedule is shifted by `delta_days`. */
  onShiftItem?: (event: VvTimelineShiftEvent) => void;
}

/** Native viewport-culled agent execution trajectory & waterfall viewer. */
export interface VvTrajectoryProps extends ComponentHostProps {
  /** Ordered trajectory steps to display inside the viewport-culled container. */
  steps: VvTrajectoryStep[];
  /** Total duration span in ms used to normalize waterfall bars (derived from steps when omitted). */
  totalDurationMs?: number | null;
  /** Base row height in logical points (default `34.0`). */
  rowHeight?: number;
  /** Shows proportional waterfall bars on the right side of each step (default `true`). */
  showWaterfall?: boolean;
  /** Uses denser padding for sidebar/embedded trajectory logs. */
  compact?: boolean;
  /** Optional empty-state placeholder message. */
  emptyLabel?: string | null;
  /** Fired when a step row is selected. */
  onSelectStep?: (event: VvTrajectoryStepEvent) => void;
  /** Fired when a step's expand/collapse disclosure is toggled. */
  onToggleExpand?: (event: VvTrajectoryStepEvent) => void;
  /** Fired when a turn/run group header is clicked. */
  onToggleGroup?: (event: VvTrajectoryGroupEvent) => void;
}

/** Interactive native whiteboard canvas with single-pass rendering, dock tools, minimap, and inspector. */
export interface VvWhiteboardProps extends ComponentHostProps {
  /** Raw text of the note's `structure/board.json`, decoded here once; empty reads as an empty board. */
  boardJson: string;
  /** Optional live collaborator presences (e.g. remote peers and working agents). */
  presences?: VvWhiteboardPresence[];
  /** Optional base64-encoded Loro CRDT update or snapshot bytes for incremental replica sync. */
  collabUpdateB64?: string;
  /** Monotonic artifact store sequence number reported by the server. */
  seq?: number;
  /** Board title used in default export filenames and accessibility labels. */
  title?: string;
  /** Disables local element mutations when `true` while preserving navigation, inspect, and export. */
  readOnly?: boolean;
  /** UI locale code (`"zh"` or `"en"`) driving labels and template starter copy. */
  locale?: string;
  /** Local edits produced store writes and an incremental Loro replica delta for persistence. */
  onBatch?: (event: VvWhiteboardBatchEvent) => void;
  /** Active selection changed on the board. */
  onSelectionChange?: (event: VvWhiteboardSelectionEvent) => void;
  /** User clicked the native chat CTA to discuss or co-edit the board with the orchestrator. */
  onOpenChat?: (event: VvWhiteboardChatEvent) => void;
  /** User triggered SVG, 2x retina PNG, structured JSON, or JSON Canvas export. */
  onExport?: (event: VvWhiteboardExportEvent) => void;
  /** Local pointer moved over the canvas (throttled for live presence reporting). */
  onCursorMove?: (event: VvWhiteboardCursorEvent) => void;
  /** Local whiteboard camera viewport changed (throttled during pan/zoom, immediate on settle). */
  onViewportChange?: (event: VvWhiteboardViewportEvent) => void;
}

/** Sandboxed QuickJS interactive widget component rendering `vv.ui` natively without `WKWebView`. Executes each evaluation in a fresh QuickJS `Runtime` + `Context` bounded to 16 MiB memory, 256 KiB stack, and a 25 ms interrupt watchdog (500 ms in `taskMode`), rendering a warm Papertrails fault boundary card on timeout, OOM, syntax, or runtime errors. */
export interface VvWidgetProps extends ComponentHostProps {
  /** Stable widget identifier used for test IDs and host-side state correlation. */
  widgetId?: string;
  /** Optional display title shown in the widget header or diagnostic fault card. */
  title?: string | null;
  /** JavaScript widget source exporting `render(state, ctx)` or returning a `vv.ui` node. */
  source: string;
  /** Optional read-only props object exposed at `vv.context.props`. */
  props?: Readonly<Record<string, unknown>> | null;
  /** Optional collaborative widget state object (`vv.state`). */
  state?: Readonly<Record<string, unknown>> | null;
  /** Optional JSON object string of host context (`note`, `base`, `issue`) for `vv.context`. */
  contextJson?: string | null;
  /** Optional Loro state key (`widget:<state_key>`) associated with this widget instance. */
  stateKey?: string | null;
  /** Optional suggested viewport height in points. */
  height?: number | null;
  /** Opt-in task-mode execution budget (`<= 500ms` instead of the default `25ms` limit). */
  taskMode?: boolean;
  /** Fired when a widget interaction updates collaborative `vv.state`. */
  onStateChange?: (event: VvWidgetStateEvent) => void;
  /** Fired when the widget or fault boundary triggers a host action. */
  onAction?: (event: VvWidgetActionEvent) => void;
}

/** Native components registered on `vibevalley/rich` by `crates/rich/src/lib.rs` `registry()`. */
export interface VvRichComponents {
  VvBaseGrid: (props: VvBaseGridProps) => JSX.Element;
  VvCanvas: (props: VvCanvasProps) => JSX.Element;
  VvChart: (props: VvChartProps) => JSX.Element;
  VvCodeBlock: (props: VvCodeBlockProps) => JSX.Element;
  VvDiagram: (props: VvDiagramProps) => JSX.Element;
  VvDocTable: (props: VvDocTableProps) => JSX.Element;
  VvGenUi: (props: VvGenUiProps) => JSX.Element;
  VvIcon: (props: VvIconProps) => JSX.Element;
  VvMarkdown: (props: VvMarkdownProps) => JSX.Element;
  VvSvgStage: (props: VvSvgStageProps) => JSX.Element;
  VvTimeline: (props: VvTimelineProps) => JSX.Element;
  VvTrajectory: (props: VvTrajectoryProps) => JSX.Element;
  VvWhiteboard: (props: VvWhiteboardProps) => JSX.Element;
  VvWidget: (props: VvWidgetProps) => JSX.Element;
}

/** Synchronous core computation and projection helpers exported on `"vibevalley/rich"`. */
export interface VvCoreModule {
  /** Parses and validates the raw JSON of a fenced `compare` block (the user's text) into its spec. */
  parseCompareSpec: (raw: string) => CompareSpec | null;
  /** Splits Markdown text around valid fenced ` ```compare ` blocks. */
  splitCompareBlocks: (text: string) => CompareMarkdownSegment[];
  /** A spec as a fenced ` ```compare ` Markdown block. */
  formatCompareBlock: (spec: CompareSpec) => string;
  /** True when a compare spec has both before and after images for dual comparison. */
  isDualCompare: (spec: CompareSpec) => boolean;
  /** Splits swarm board message text into its tokens. */
  parseBoardTokens: (text: string) => BoardTextToken[];
  /** Strips internal orchestrator prompt-injection scaffolding for collapsed trajectory rows. */
  collapsedStepSummary: (stepType: string, body: string) => string;
  /** Reads an issue reference (`i12`, `12`, `#12`) the way the server does; `None` when it is blank. */
  parseIssueRef: (raw: string) => IssueRef | null;
  /** Markdown read as plain words on one line (`vibevalley_core::rules::plain_text`). */
  plainText: (markdown: string) => string;
  /** The repository name of a GitHub home URL the user typed; none for anything else (`vibevalley_core::repo::github_repository`). */
  githubRepositoryName: (input: string) => string | null;
  /** What a permission request for `tool` with JSON `input` asks to do: a command line, the patch, the path, or key/value lines (`vibevalley_core::tool_preview::permission_preview`); none when the input says nothing more. */
  permissionPreview: (tool: string, input?: string | null) => ToolPreview | null;
  /** Hands the board's issues to Markdown `#12` chips (status dot, number, short title); returns the revision a `VvMarkdown` takes as `issueRevision` so its chips redraw. */
  setIssueDirectory: (issues: Issue[]) => number;
  /** `text` cut at its wikilinks by the one Rust parser (`vibevalley_note::links::wikilink_segments`). */
  wikilinkSegments: (text: string) => WikiSegment[];
  /** Parses inline Markdown into structured spans (nested bold/italic/strike, inline code, links, wikilinks, `#123` refs, and hard breaks). */
  parseInlineSpans: (text: string) => VvInlineSpan[];
  /** Converts Markdown text into canonical doc blocks via `vibevalley_note::doc::markdown_to_blocks`. */
  markdownToBlocks: (markdown: string) => DocBlock[];
  /** Renders doc blocks as Markdown via `vibevalley_note::doc::blocks_to_markdown`. */
  blocksToMarkdown: (blocks: DocBlock[]) => string;
  /** The number each sibling block shows in a numbered list, given whether each sibling is `numbered`, in order; 0 for a block that is not (`vibevalley_note::doc::list_ordinals`). */
  docListOrdinals: (numbered: boolean[]) => number[];
  /** The issues a doc `issueList` block with these fields shows. */
  issueListIssues: (issues: Issue[], repo?: string | null, status?: IssueStatus | null, tag?: string | null, limit?: number | null) => Issue[];
  /** A base cell as display text; no cell is `""`. */
  baseCellText: (cell?: BaseCellValue | null) => string;
  /** Whether a board or gallery card draws the cell (`vibevalley_note::base::card_shows_cell`). */
  baseCardShowsCell: (kind: BaseColumnKind, cell?: BaseCellValue | null) => boolean;
  /** A base cell as a number; a cell that holds none is 0. */
  baseCellNumber: (cell?: BaseCellValue | null) => number;
  /** The values a multi-select or media cell holds. */
  baseCellItems: (cell?: BaseCellValue | null) => string[];
  /** The days a date cell's text names. */
  baseDateBounds: (text: string) => BaseDateBounds;
  /** The stars a rating column with these constraints accepts. */
  baseRatingRange: (constraints?: BaseColumnConstraints | null) => BaseRatingRange;
  /** A row's name: its cell in the title column, else its id. */
  baseRowTitle: (row: BaseRow, titleColumnId?: string | null) => string;
  /** An annotation rect clamped into the image as the server stores it. */
  normalizeAnnotationRect: (rect: MediaAnnotationRect) => MediaAnnotationRect;
  /** The number a new annotation among `annotations` takes. */
  nextAnnotationNumber: (annotations: MediaAnnotation[]) => number;
  /** Groups merged issue activity entries by calendar day and folds runs of 3+ quiet milestones (`vibevalley_core::brief::fold_activity`). */
  foldActivity: (entries: ActivityFoldEntry[], commentsOnly: boolean, expanded: string[]) => ActivityFoldRow[];
  /** Which channel messages join the run above them and which start a day (`vibevalley_core::channel::fold_feed`). */
  foldChannelFeed: (entries: FeedFoldEntry[]) => FeedFoldRow[];
  /** The quick switcher's rows for `query`, best first, as indices into `targets`, matched by case and pinyin (`vibevalley_core::channel::rank_switch_targets`). */
  rankSwitchTargets: (targets: SwitchTarget[], query: string, max: number) => number[];
  /** True when either `mime` or `path` indicates UTF-8 text content (`vibevalley_note::path::is_text_file`). */
  isTextMime: (mime: string, path: string) => boolean;
  /** Formats closed issue status text from status and optional delivery/cancel reason (`vibevalley_core::rules::closed_text_parts`). */
  closedText: (status: IssueStatus, delivered?: Landing | null, canceled?: IssueCanceled | null) => string;
  /** UTF-16 character boundary in `line` nearest to `x` points from its start using `x_height`. */
  boundaryAtX: (line: string, x: number, xHeight: number) => number;
}

/** Synchronous i18n dictionary lookup and formatting exported on `"vibevalley/rich"`. */
export interface VvI18nModule {
  /** Translates `key` in `locale` (`"zh"` or `"en"`, falling back to `"zh"` then `key`), optionally filling placeholders from an object of string, number, or boolean values. */
  translate: (locale: string, key: string, params?: Readonly<Record<string, unknown>> | null) => string;
}

/** Synchronous Hanyu Pinyin search matching exported on `"vibevalley/rich"`. */
export interface VvPinyinModule {
  /** Returns `true` when `query` continuously matches `text` by case-insensitive substring or Hanyu Pinyin. */
  matchPinyin: (text: string, query: string) => boolean;
}

/** Native SVG & PNG export helpers for charts and Mermaid diagrams, registered on `"vibevalley/rich"`. */
export interface VvRichExportModule {
  /** Renders a chart spec to SVG and optional retina PNG data URL (`include_png`). */
  exportChart: (spec: string, dark: boolean, includePng: boolean) => VvRichExportResult;
  /** Renders a Mermaid diagram to SVG and optional retina PNG data URL (`include_png`). */
  exportDiagram: (source: string, dark: boolean, includePng: boolean) => VvRichExportResult;
  /** Renders a Mermaid preview SVG payload (used by interactive split editor & lightbox). */
  renderDiagramPreview: (source: string, dark: boolean) => VvDiagramPreviewResult;
  /** The difference mask of a before and an after screenshot (each a local path, `file://` or `data:` URI), both scaled to at most `max_width` wide; remembered per pair while neither changes. Computed off the UI thread. */
  imageDiffMask: (before: string, after: string, maxWidth: number) => Promise<VvImageDiffMask>;
  /** Extracts tabular labels and numeric series from a JSON/JSONC chart specification. */
  chartTableData: (spec: string) => VvChartTableData | null;
  /** Typesets a LaTeX formula and returns `{ ok, error? }` so editors can show why it stays source. */
  checkMath: (source: string, display: boolean) => VvMathCheckResult;
  /** Instruments an interactive SVG stage with theme tokens, `state_json`, and `active_step` and returns `{ ok, svg, width, height, hitMap }` JSON. */
  inspectSvgStage: (svgMarkup: string, stateJson: string | null | undefined, activeStep: number | null | undefined, dark: boolean) => string;
}
