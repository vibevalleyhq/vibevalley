// Generated from crates/rich via Rust registry metadata (just gen-rich). Do not edit.
import type { ComponentHostProps, JSX, Modifiers } from "nsh";
import type { TextViewClasses, TextViewLinks, TextViewStyles } from "nsh/base";
import type { ActivityFoldEntry, ActivityFoldRow, BaseCellValue, BaseColumnConstraints, BaseColumnKind, BaseDateBounds, BaseRatingRange, BaseRow, BoardTextToken, ColumnAlign, CompareMarkdownSegment, CompareSpec, DocBlock, DocMutationOp, FeedFoldEntry, FeedFoldRow, Issue, IssueCanceled, IssueRef, IssueScheduleSpan, IssueStatus, Landing, MediaAnnotation, MediaAnnotationRect, Note, RepoSummary, Session, SessionView, SwitchTarget, ToolField, ToolPreview, WikiSegment } from "@vibevalley/protocol";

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
  anchorX: number;
  anchorW: number;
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

/** Payload emitted when the horizontal or vertical scroll offset changes. */
export interface VvBaseGridScrollEvent {
  scrollX: number;
  scrollY: number;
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

/** Detected `@name` or `#ref` trigger before a caret offset. */
export interface VvComposerTrigger {
  /** UTF-16 offset of the trigger prefix (`@` or `#`). */
  start: number;
  /** Query substring typed after the trigger prefix. */
  query: string;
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

/** Updated doc block list paired with a post-edit focus target. */
export interface VvDocBlocksWithFocus {
  /** Updated block tree. */
  blocks: DocBlock[];
  /** Target block and caret position to focus. */
  focus: VvDocFocusTarget;
}

/** Result of removing a block by ID from a doc tree. */
export interface VvDocFindRemoved {
  /** Remaining block tree after removal. */
  blocks: DocBlock[];
  /** Removed block, or `null` when not found. */
  removed?: DocBlock | null;
}

/** Focus target returned by block split/merge operations. */
export interface VvDocFocusTarget {
  /** Block ID to focus. */
  blockId: string;
  /** Optional caret kind: `"start"`, `"end"`, or `"offset"`. */
  caretKind?: string | null;
  /** Numeric UTF-16 caret offset when `caret_kind == "offset"`. */
  caretOffset?: number | null;
}

/** Result of matching a Notion-style Markdown prefix input rule. */
export interface VvDocMarkdownRule {
  /** Directly constructed replacement block, when standard. */
  block?: DocBlock | null;
  /** Rich block default type name (`svgArtifact`, `motionScene`, `embed`) when caller builds its starter template. */
  defaultType?: string | null;
}

/** Result of replacing a block with one or more blocks. */
export interface VvDocReplaceMany {
  /** Updated block tree. */
  blocks: DocBlock[];
  /** Block ID to focus after replacement. */
  focusBlockId?: string | null;
}

/** Active `/query` slash trigger located before the caret. */
export interface VvDocSlashTrigger {
  /** Query text after `/`. */
  query: string;
  /** UTF-16 offset of the `/` character. */
  triggerIndex: number;
}

/** Slide index mapping for one `pageBreak` block. */
export interface VvDocSlideIndex {
  /** `pageBreak` block ID. */
  blockId: string;
  /** 1-based slide number starting after this page break. */
  slide: number;
}

/** Aggregate block, word, and slide counts for a Block Doc. */
export interface VvDocStats {
  /** Total number of blocks in the tree. */
  blockCount: number;
  /** Total whitespace-delimited words across text-bearing blocks. */
  wordCount: number;
  /** Total slide count (`pageBreak` count + 1). */
  slideCount: number;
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

/** Next cell coordinates produced by table keyboard navigation. */
export interface VvDocTableNavTarget {
  /** Target body row index (`-1` for header). */
  row: number;
  /** Target column index. */
  col: number;
  /** Whether navigating past the end should append a new row. */
  addRow: boolean;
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

/** One extracted heading entry for a Table of Contents. */
export interface VvDocTocEntry {
  /** Heading block ID. */
  blockId: string;
  /** Heading level (`1..=6`). */
  level: number;
  /** Trimmed heading text. */
  text: string;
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

/** Message ID paired with automated participants whose latest `👀` landed on it. */
export interface VvHandedReceiptGroup {
  /** Target message ID. */
  messageId: string;
  /** Automated non-human participant IDs. */
  participants: string[];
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

/** One grouped bucket of indices into the caller's card slice. */
export interface VvIssueGroupBucket {
  /** Group key (`repo`, `owner`, `agent`, `priority`, `parent`, or `""`). */
  key: string;
  /** Indices into the input card slice belonging to this group. */
  indices: number[];
}

/** Payload for `VvMarkdownEvent::IssuePress`. */
export interface VvIssuePressEvent {
  /** Issue number parsed from `#12`. */
  number: number;
}

/** Lightweight row sorting/grouping key passed from the board view. */
export interface VvIssueRowSortKey {
  /** Optional priority string (`urgent`, `high`, `medium`, `low`). */
  priority?: string | null;
  /** Issue creation timestamp in Unix ms. */
  createdAt: number;
  /** Latest update timestamp in Unix ms. */
  updatedAt: number;
  /** Optional repository name. */
  repo?: string | null;
  /** Optional encoded owner ref (`user:self`, `agent:id`, etc.). */
  owner?: string | null;
  /** Optional assigned agent ID. */
  agent?: string | null;
  /** Optional parent issue ID. */
  parent?: string | null;
}

/** Payload for `VvMarkdownEvent::LinkPress`. */
export interface VvLinkPressEvent {
  /** Target URL or document anchor (`#...`). */
  url: string;
  /** Modifier keys held during the press. */
  modifiers: Modifiers;
}

/** Extracted internal `/chat/...?m=N` message link. */
export interface VvLinkedChatMessage {
  /** Target channel ID. */
  channel: string;
  /** Message sequence number inside `channel`. */
  number: number;
}

/** One extracted inline attachment image returned by `VvCore::split_attachment_images`. */
export interface VvMarkdownAttachmentImage {
  /** Attachment ID decoded from `/api/v1/attachment/<id>`. */
  id: string;
  /** Trimmed, unescaped alt text. */
  alt: string;
  /** Original URL token from the Markdown or HTML image tag. */
  rawUrl: string;
}

/** One segment produced by `VvCore::split_attachment_images`. */
export interface VvMarkdownSegment {
  /** Segment kind (`"markdown"` or `"images"`). */
  kind: string;
  /** Markdown text when `kind == "markdown"`. */
  text?: string | null;
  /** Consecutive attachment images when `kind == "images"`. */
  items: VvMarkdownAttachmentImage[];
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

/** Lightweight message receipt input passed to `VvCore::channel_latest_handed_by_message`. */
export interface VvMessageReceipts {
  /** Message ID. */
  id: string;
  /** Reactions attached to the message. */
  reactions: VvReactionReceipt[];
}

/** One cell in a Mon–Sun UTC calendar month grid. */
export interface VvMonthCell {
  /** UTC midnight timestamp in Unix ms. */
  dayMs: number;
  /** ISO date string (`YYYY-MM-DD`). */
  dateKey: string;
  /** Full year. */
  year: number;
  /** 1-based month (`1..=12`). */
  month: number;
  /** Day of month (`1..=31`). */
  day: number;
  /** Monday-first weekday index (`0..=6`). */
  weekdayIndex: number;
  /** True when inside the target month. */
  inMonth: boolean;
  /** True when equal to `today_day_ms`. */
  isToday: boolean;
  /** True when Saturday or Sunday. */
  isWeekend: boolean;
}

/** Mon–Sun calendar month grid projected in Rust. */
export interface VvMonthGrid {
  /** Normalized target year. */
  year: number;
  /** Normalized 1-based target month (`1..=12`). */
  month: number;
  /** First cell UTC day in Unix ms. */
  startMs: number;
  /** Last cell UTC day in Unix ms. */
  endMs: number;
  /** Reference today UTC day in Unix ms. */
  todayDayMs: number;
  /** Flat cells (length is always a multiple of 7). */
  cells: VvMonthCell[];
}

/** Typed validation and inspection summary returned to TSX by `VvRichExport::inspect_dolly`. */
export interface VvMotionInspectResult {
  /** Whether the Dolly source parsed and rendered cleanly. */
  ok: boolean;
  /** Resolved scene duration in seconds. */
  durationSecs: number;
  /** Intrinsic stage width in points. */
  width: number;
  /** Intrinsic stage height in points. */
  height: number;
  /** Total node count evaluated in the scene tree. */
  nodeCount: number;
  /** Human-readable validation or runtime error when `ok` is `false`. */
  error?: string | null;
}

/** Ranked palette matches returned by `VvCore::rank_palette_entities`. */
export interface VvPaletteRanking {
  /** Indices into the input `issues` slice, best first. */
  issueIndices: number[];
  /** Indices into the input `notes` slice, best first. */
  noteIndices: number[];
  /** Session IDs across merged `sessions` + `live_sessions`, best first. */
  runIds: string[];
}

/** One parent issue number entry for `parent` grouping order. */
export interface VvParentNumber {
  /** Parent issue ID. */
  id: string;
  /** Parent issue number. */
  number: number;
}

/** Picked display mention mapped to its canonical wire token. */
export interface VvPickedMention {
  /** Display form in draft text (e.g. `@沈括`). */
  shown: string;
  /** Wire token sent to server (e.g. `@agent:arch`). */
  token: string;
}

/** Prepared syntax-highlighted tool output returned by `VvCore::prepare_tool_output_code`. */
export interface VvPreparedToolOutputCode {
  code: string;
  language?: string | null;
  meta?: string | null;
}

/** One reaction entry passed to `VvCore::channel_latest_handed_by_message`. */
export interface VvReactionReceipt {
  /** Reaction emoji (e.g. `👀`). */
  emoji: string;
  /** Participants who reacted. */
  by: string[];
}

/** One `(path, hint)` entry returned by `VvCore::disambiguate_repo_paths`. */
export interface VvRepoDisambiguator {
  path: string;
  hint: string;
}

/** One `(name, path)` pair passed into `VvCore::disambiguate_repo_paths`. */
export interface VvRepoNamePath {
  name: string;
  path: string;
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

/** Complete schedule timeline axis range, ticks, and month bands. */
export interface VvScheduleAxis {
  /** Inclusive UTC start day in Unix ms. */
  rangeStartMs: number;
  /** Inclusive UTC end day in Unix ms. */
  rangeEndMs: number;
  /** Total days covered. */
  totalDays: number;
  /** Ordered daily ticks. */
  ticks: VvScheduleTick[];
  /** Ordered month header bands. */
  months: VvScheduleMonthBand[];
}

/** Result of dragging or resizing a timeline bar. */
export interface VvScheduleDragResult {
  /** Updated start day in Unix ms. */
  startMs: number;
  /** Updated end day in Unix ms. */
  endMs: number;
  /** Updated inclusive duration in days. */
  durationDays: number;
  /** Optional `startAt` patch value. */
  startAt?: number | null;
  /** Optional `dueAt` patch value. */
  dueAt?: number | null;
  /** Updated `IssueScheduleSpan`. */
  span: IssueScheduleSpan;
}

/** One month header band along the schedule timeline axis. */
export interface VvScheduleMonthBand {
  /** Stable band key (`YYYY-M`). */
  key: string;
  /** Full year. */
  year: number;
  /** 1-based month (`1..=12`). */
  month: number;
  /** Index of the first tick belonging to this month. */
  startIndex: number;
  /** Number of daily ticks spanned by this month. */
  spanDays: number;
}

/** One daily tick along the schedule timeline horizontal axis. */
export interface VvScheduleTick {
  /** UTC midnight timestamp in Unix ms. */
  dayMs: number;
  /** ISO date string (`YYYY-MM-DD`). */
  dateKey: string;
  /** Day of month (`1..=31`). */
  dayOfMonth: number;
  /** Monday-first weekday index (`0..=6`). */
  weekdayIndex: number;
  /** True when Monday. */
  isMonday: boolean;
  /** True when Saturday or Sunday. */
  isWeekend: boolean;
  /** True when equal to `today_day_ms`. */
  isToday: boolean;
  /** True when first day of month. */
  isFirstOfMonth: boolean;
}

/** Minimal host rail project passed into `VvCore::project_sidebar_tree`. */
export interface VvSidebarProjectInput {
  id: number;
  name: string;
  path: string;
  mainRoot?: string | null;
  branch?: string | null;
  worktrees?: VvSidebarWorktreeInput[] | null;
}

/** One projected repository node returned by `VvCore::project_sidebar_tree`. */
export interface VvSidebarRepoNode {
  projectId?: number | null;
  name: string;
  path: string;
  branch?: string | null;
  active: boolean;
  groups: VvSidebarWorktreeGroup[];
  vibevalley: boolean;
}

/** One projected worktree/session group returned by `VvCore::project_sidebar_tree`. */
export interface VvSidebarWorktreeGroup {
  id: string;
  label: string;
  branch?: string | null;
  path: string;
  isMain: boolean;
  active: boolean;
  sessionAgent?: string | null;
  sessionRunning: boolean;
  agentName?: string | null;
  issueLabel?: string | null;
  shortHash?: string | null;
}

/** Minimal worktree entry passed into `VvCore::project_sidebar_tree`. */
export interface VvSidebarWorktreeInput {
  path: string;
  branch?: string | null;
  main: boolean;
}

/** Lightweight channel projection passed to `VvCore::channel_active_stop_target`. */
export interface VvStopChannel {
  /** Channel ID. */
  id: string;
  /** Channel kind (`channel`, `direct`, `thread`). */
  kind: string;
  /** Optional DM peer participant ID. */
  peer?: string | null;
}

/** Lightweight session projection passed to `VvCore::channel_active_stop_target`. */
export interface VvStopSession {
  /** Session ID. */
  id: string;
  /** Optional agent role (`worker`, `orchestrator`). */
  role?: string | null;
  /** Optional profile ID. */
  profile?: string | null;
  /** Optional bound channel ID. */
  channel?: string | null;
  /** True for interactive user sessions excluded from stop routing. */
  freeUser: boolean;
  /** True when the session phase is actively working. */
  working: boolean;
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
  /** Turn header primary label (e.g. `"第 5 轮"`). Rendered once per contiguous group. */
  groupTitle?: string | null;
  /** Optional first-line prompt/ask preview displayed inside the turn group header. */
  groupSummary?: string | null;
  /** Compact metadata displayed on the right side of the turn group header (e.g. `"3 工具 · 2.4s · 1.2k/300"`). */
  groupMeta?: string | null;
  /** Whether this turn group is currently collapsed (controls chevron icon & hides body rows). */
  groupCollapsed?: boolean | null;
  /** Whether this turn group contains an error step. */
  groupError?: boolean | null;
  /** Whether this turn group is currently running live. */
  groupRunning?: boolean | null;
  /** Semantic step kind (`"turn"`, `"thought"`, `"tool"`, `"message"`, `"error"`, `"subagent"`, `"status"`). */
  kind: string;
  /** Localized badge label displayed instead of the internal `kind` identifier. */
  kindLabel?: string | null;
  /** Native `vv_icon` name rendered inside the semantic badge (e.g. `"terminal"`, `"chat"`, `"idea"`). */
  kindIcon?: string | null;
  title: string;
  subtitle?: string | null;
  /** Canonical short monospace tool name (e.g. `"read"`, `"edit"`, `"bash"`, `"grep"`). */
  toolName?: string | null;
  /** Compact 1-line parsed result summary rendered after `→` on the right side of the row. */
  resultSummary?: string | null;
  /** Primary message/body detail when expanded. */
  detail?: string | null;
  /** Structured tool input detail when expanded. */
  detailInput?: string | null;
  /** Structured tool output detail when expanded. */
  detailOutput?: string | null;
  /** Localized label for the structured input section (default `"Input"`). */
  detailInputLabel?: string | null;
  /** Localized label for the structured output section (default `"Output"`). */
  detailOutputLabel?: string | null;
  /** Localized label for the copy action button in the expanded detail header. */
  detailCopyLabel?: string | null;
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
  /** Optional token summary label (e.g. `"1.4k/300"`). */
  tokensLabel?: string | null;
  /** Explicitly indicates this row can be expanded even while collapsed (detail omitted until opened). */
  expandable?: boolean | null;
  expanded?: boolean | null;
  selected?: boolean | null;
  error?: boolean | null;
  running?: boolean | null;
  /** Whether the orchestrator eval "mark wrong" action is available on this step. */
  markable?: boolean | null;
  /** Localized label for the mark-wrong action button. */
  markLabel?: string | null;
}

/** Payload emitted when a step row, disclosure, copy, or mark-wrong control is pressed. */
export interface VvTrajectoryStepEvent {
  seq: number;
  kind: string;
  groupId?: string | null;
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
  /** Fired when the grid viewport scrolls horizontally or vertically so overlays stay aligned. */
  onScroll?: (event: VvBaseGridScrollEvent) => void;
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
  /** When true, uses an incremental line-frontier TextMate highlighter that tokenizes only newly arrived lines and bypasses the global LRU cache until the block finishes streaming. */
  streaming?: boolean;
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
  /** When true, defers Mermaid layout/SVG rendering while tokens are still streaming in so partial syntax never flashes red error states or churns the render cache. */
  streaming?: boolean;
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

/** Native GPUI/`nsh` component rendering `v-dolly` motion scenes (both pure-Rust SVG and Metal `DollyEngine` RGBA) without any WebView. */
export interface VvMotionStageProps extends ComponentHostProps {
  /** Dolly 2D JSON spec or sandboxed QuickJS-JIT `@dolly/2d` script source. */
  source?: string;
  /** Optional local Dolly TSX project directory rendered via native Metal `DollyEngine` (`project.tsx`). */
  projectRoot?: string | null;
  /** Monotonic revision bumped after saving TSX files to invalidate Metal frame cache. */
  revision?: number;
  /** Preview raster width in pixels for Metal `DollyEngine` frames (default 960). */
  previewWidth?: number;
  /** Evaluation timestamp in seconds (default 0.0). */
  timeSecs?: number;
  /** Target viewport height in points (default 240.0). */
  height?: number;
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
  /** Fired when the copy button in an expanded step detail panel is clicked. */
  onCopyDetail?: (event: VvTrajectoryStepEvent) => void;
  /** Fired when the mark-wrong eval button in an expanded step detail panel is clicked. */
  onMarkWrong?: (event: VvTrajectoryStepEvent) => void;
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
  VvMotionStage: (props: VvMotionStageProps) => JSX.Element;
  VvSvgStage: (props: VvSvgStageProps) => JSX.Element;
  VvTimeline: (props: VvTimelineProps) => JSX.Element;
  VvTrajectory: (props: VvTrajectoryProps) => JSX.Element;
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
  /** Parses a compact JSON object (1..=6 flat scalar keys) into key/value rows for tool call cards. */
  parseCompactInputFields: (raw: string) => ToolField[] | null;
  /** Prepares tool output text for syntax-highlighted rendering (header/line-number stripping and language inference). */
  prepareToolOutputCode: (raw: string, headline: string, targetPath?: string | null) => VvPreparedToolOutputCode | null;
  /** Hands the board's issues to Markdown `#12` chips (status dot, number, short title); returns the revision a `VvMarkdown` takes as `issueRevision` so its chips redraw. */
  setIssueDirectory: (issues: Issue[]) => number;
  /** Current revision of the Rust-fed issue chip directory (updated directly from `StateFeed` in the desktop host). */
  issueDirectoryRevision: () => number;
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
  /** Extracts a VibeValley attachment ID from `/api/v1/attachment/<id>` or `http(s)://.../api/v1/attachment/<id>`. */
  extractAttachmentId: (rawUrl: string) => string | null;
  /** Splits Markdown text around inline `/api/v1/attachment/<id>` images outside fenced/inline code blocks. */
  splitAttachmentImages: (text: string) => VvMarkdownSegment[];
  /** Filters and ranks issues, notes, and agent runs for the workspace command palette using Rust pinyin matching. */
  rankPaletteEntities: (issues: Issue[], notes: Note[], sessions: Session[], liveSessions: SessionView[], query: string, max: number) => VvPaletteRanking;
  /** Computes parent/grandparent disambiguation hints for repositories sharing the same basename. */
  disambiguateRepoPaths: (repos: VvRepoNamePath[]) => VvRepoDisambiguator[];
  /** Projects the workspace sidebar repository & worktree tree in pure Rust. */
  projectSidebarTree: (projects: VvSidebarProjectInput[], vvRepos: RepoSummary[], sessions: SessionView[], issues: Issue[], gitWorktrees: VvSidebarWorktreeInput[] | null | undefined, activePath: string) => VvSidebarRepoNode[];
  /** Deep-clones a doc block assigning fresh unique IDs to every node (`vibevalley_note::doc_ops::clone_block_with_fresh_ids`). */
  docCloneBlock: (block: DocBlock) => DocBlock;
  /** Inserts a doc block before or after `anchor_id` (or at root head/tail when absent). */
  docInsertBlock: (blocks: DocBlock[], anchorId: string | null | undefined, newBlock: DocBlock, before: boolean) => DocBlock[];
  /** Deletes the block with `id` anywhere in the doc tree. */
  docDeleteBlock: (blocks: DocBlock[], id: string) => DocBlock[];
  /** Moves the block with `id` one slot up or down among its siblings. */
  docMoveBlock: (blocks: DocBlock[], id: string, up: boolean) => DocBlock[];
  /** Duplicates the block with `id` immediately after itself with fresh IDs. */
  docDuplicateBlock: (blocks: DocBlock[], id: string) => DocBlock[];
  /** Removes `target_id` from the doc tree and returns both the remaining tree and removed block. */
  docFindAndRemoveBlock: (blocks: DocBlock[], targetId: string) => VvDocFindRemoved;
  /** Prunes any `columns` containers whose child columns are all empty. */
  docPruneEmptyColumns: (blocks: DocBlock[]) => DocBlock[];
  /** Indents `id` as the last child of its preceding sibling; returns `null` when disallowed. */
  docIndentBlock: (blocks: DocBlock[], id: string) => DocBlock[] | null;
  /** Outdents `id` out of its parent to land immediately after it; returns `null` when disallowed. */
  docOutdentBlock: (blocks: DocBlock[], id: string) => DocBlock[] | null;
  /** Handles Enter inside a list item (`bulleted`, `numbered`, `todo`) via Rust edit rules. */
  docSplitListItem: (blocks: DocBlock[], id: string, beforeText: string, afterText: string, newId?: string | null) => VvDocBlocksWithFocus | null;
  /** Splits a text block at UTF-16 selection `[sel_start, sel_end]`. */
  docSplitBlock: (blocks: DocBlock[], blockId: string, selStart: number, selEnd: number, newId?: string | null) => VvDocBlocksWithFocus | null;
  /** Handles Backspace at start of `block_id` via Rust edit rules. */
  docMergeBackward: (blocks: DocBlock[], blockId: string) => VvDocBlocksWithFocus | null;
  /** Replaces `target_id` with `inserted` blocks, preserving optional `before_text` / `after_text`. */
  docReplaceWithMany: (blocks: DocBlock[], targetId: string, inserted: DocBlock[], beforeText: string, afterText: string) => VvDocReplaceMany;
  /** Extracts Table-of-Contents heading entries up to `max_level`. */
  docTocEntries: (blocks: DocBlock[], maxLevel: number) => VvDocTocEntry[];
  /** Computes aggregate block, word, and slide counts for a Block Doc. */
  docStats: (blocks: DocBlock[]) => VvDocStats;
  /** Computes 1-based slide numbers after each `pageBreak` block. */
  docSlideIndices: (blocks: DocBlock[]) => VvDocSlideIndex[];
  /** Finds the previous or next block ID in document traversal order. */
  docNeighborId: (blocks: DocBlock[], currentId: string, prev: boolean) => string | null;
  /** Extracts displayable plain text from any `DocBlock`. */
  docExtractBlockText: (block: DocBlock) => string;
  /** Transforms a `DocBlock` into another text/layout block type; returns `null` when a fresh default block should be created. */
  docTurnBlockInto: (block: DocBlock, targetType: string, headingLevel?: number | null) => DocBlock | null;
  /** Matches Notion-style Markdown prefix shortcuts in a `prose` block. */
  docMatchMarkdownRule: (text: string, blockId: string, onEnter: boolean) => VvDocMarkdownRule | null;
  /** Detects an active `/query` slash trigger before optional UTF-16 `caret_offset`. */
  docDetectSlashTrigger: (text: string, caretOffset?: number | null) => VvDocSlashTrigger | null;
  /** Strips the `/query` trigger spanning UTF-16 `[trigger_index, end_index)` from `text`. */
  docStripSlashTrigger: (text: string, triggerIndex: number, endIndex?: number | null) => string;
  /** Computes minimal CRDT `DocMutationOp`s turning `prev_blocks` into `next_blocks`. */
  docComputeMutationOps: (prevBlocks: DocBlock[], nextBlocks: DocBlock[]) => DocMutationOp[];
  /** Applies `DocMutationOp`s to `blocks` (used by local undo/redo). */
  docApplyMutationOps: (blocks: DocBlock[], ops: DocMutationOp[]) => DocBlock[];
  /** Filters slash command candidate field lists using Rust case-insensitive substring and pinyin matching. */
  docFilterSlashCommands: (candidates: (string[])[], query: string) => number[];
  /** Adjusts a `columns` block's column count (`2..=4`), preserving overflow blocks. */
  docSetColumnsCount: (block: DocBlock, count: number) => DocBlock;
  /** Inserts a new empty column at `index` inside a `columns` block (capped at 4). */
  docInsertColumnAt: (block: DocBlock, index: number) => DocBlock;
  /** Removes a column from `columns_block_id`, merging its children or dissolving a 2-column row. */
  docRemoveColumnAt: (blocks: DocBlock[], columnsBlockId: string, colIndex: number) => DocBlock[];
  /** Updates or resets width ratios on a `columns` block (`mode`: `"preset"`, `"reset"`, `"update"`). */
  docColumnsRatios: (block: DocBlock, mode: string, ratios: number[]) => DocBlock;
  /** Unstacks a `columns` block by flattening all column children into its parent list. */
  docUnstackColumns: (blocks: DocBlock[], columnsBlockId: string) => DocBlock[];
  /** Moves `dragged_id` onto a drag-drop target (`before`, `after`, `column-left`, `column-right`, `into-column`). */
  docMoveToDropTarget: (blocks: DocBlock[], draggedId: string, kind: string, targetId: string) => DocBlock[];
  /** Computes proportional table column content weights using Rust plain text and CJK width rules. */
  docTableContentWeights: (headers: string[], rows: (string[])[]) => number[];
  /** True when every non-empty cell in `col` parses as a formatted number. */
  docTableIsNumericCol: (rows: (string[])[], col: number) => boolean;
  /** Computes effective column alignment, right-aligning numeric columns unless explicitly centered/right-aligned. */
  docTableEffectiveAlign: (align: ColumnAlign | null | undefined, numeric: boolean) => ColumnAlign;
  /** Distributes table column widths across `container_width` respecting explicit widths, min widths, and content weights. */
  docTableColumnWidths: (colCount: number, explicitWidths: number[] | null | undefined, containerWidth: number, minColWidth: number, defaultColWidth: number, contentWeights?: number[] | null) => number[];
  /** Computes adjusted table column widths while dragging divider `col_idx` by `delta_x`. */
  docTableDraggedWidths: (displayedWidths: number[], colIdx: number, deltaX: number, containerWidth: number, minColWidth: number) => number[];
  /** Computes displayed-to-source row index mapping for a sorted table column. */
  docTableSortOrder: (rows: (string[])[], colCount: number, sortCol: number | null | undefined, descending: boolean) => number[];
  /** Computes next cell target for table keyboard navigation (`next`, `prev`, `down`, `up`). */
  docTableNextCell: (rowCount: number, colCount: number, row: number, col: number, dir: string) => VvDocTableNavTarget | null;
  /** Applies a structural table mutation (`addRow`, `insertRowAt`, `moveRow`, `removeRow`, `addColumn`, `insertColumnAt`, `moveColumn`, `removeColumn`, `updateHeader`, `updateCell`, `cycleAlignment`). */
  docTableMutate: (block: DocBlock, op: string, a: number, b: number, text?: string | null) => DocBlock;
  /** Eligible parent issue IDs for `issue_id`, excluding self and transitive descendants, ordered by number. */
  issueEligibleParentIds: (issueId: string, allIssues: Issue[]) => string[];
  /** Eligible blocker issue IDs for `issue_id`, excluding self and any issue that would form a dependency cycle. */
  issueEligibleBlockerIds: (issueId: string, allIssues: Issue[]) => string[];
  /** Eligible non-blocking relation issue IDs for `issue_id`, excluding self, ordered by number. */
  issueEligibleRelationIds: (issueId: string, allIssues: Issue[]) => string[];
  /** Groups issue board card indices by `group_by` (`none`, `repo`, `owner`, `agent`, `priority`, `parent`) in canonical display order. */
  issueGroupCards: (entries: VvIssueRowSortKey[], groupBy: string, parentNumbers: VvParentNumber[]) => VvIssueGroupBucket[];
  /** Returns stable ordered indices for issue rows according to `ordering` (`manual`, `priority`, `updated`, `created`). */
  issueOrderRows: (entries: VvIssueRowSortKey[], ordering: string) => number[];
  /** Formats UTC milliseconds as `YYYY-MM-DD`, or `""` when `ms <= 0`. */
  issueFormatIsoDate: (ms: number) => string;
  /** Builds the timeline horizontal axis (range bounds, daily ticks, and month bands) for `scale` (`week`, `month`, `quarter`). */
  issueBuildTimelineAxis: (scale: string, minDayMs: number, maxDayMs: number, todayDayMs: number) => VvScheduleAxis;
  /** Builds a Mon–Sun UTC calendar grid for `(year, month)` (`month` is 1-based and normalized across year overflow/underflow). */
  issueBuildMonthGrid: (year: number, month: number, todayDayMs: number) => VvMonthGrid;
  /** Computes snapped `[start_ms, end_ms]` and API date patch for timeline bar drag/resize (`move`, `resize-start`, `resize-end`). */
  issueComputeTimelineDrag: (span: IssueScheduleSpan, mode: string, deltaDays: number) => VvScheduleDragResult;
  /** Replaces each picked `@display` mention in `text` (at word/punctuation boundaries) with its canonical wire token. */
  channelSpelledOut: (text: string, picked: VvPickedMention[]) => string;
  /** Detects an active `@query` mention trigger before a UTF-16 `caret` offset. */
  channelTypedMention: (text: string, caretUtf16: number) => VvComposerTrigger | null;
  /** Detects an active `#query` reference trigger before a UTF-16 `caret` offset. */
  channelTypedHashRef: (text: string, caretUtf16: number) => VvComposerTrigger | null;
  /** Extracts up to 3 distinct internal `/chat[/<uuid>]?m=<N>` message links from `text`. */
  channelExtractLinkedMessages: (text: string, validChannelIds: string[], defaultChannelId: string | null | undefined, host: string) => VvLinkedChatMessage[];
  /** Groups automated non-human participants by the message ID where their latest `👀` receipt landed. */
  channelLatestHandedByMessage: (messages: VvMessageReceipts[]) => VvHandedReceiptGroup[];
  /** Resolves the active running session ID inside `channel` (worker or channel-scoped orchestrator), never crossing channels. */
  channelActiveStopTarget: (sessions: VvStopSession[], channel: VvStopChannel | null | undefined, orchestrator: string) => string | null;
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
  /** Validates and inspects a Dolly 2D scene spec or `@dolly/2d` script via pure-Rust `v-dolly`. */
  inspectDolly: (source: string, timeSecs: number, dark: boolean) => VvMotionInspectResult;
  /** Instruments an interactive SVG stage with theme tokens, `state_json`, and `active_step` and returns `{ ok, svg, width, height, hitMap }` JSON. */
  inspectSvgStage: (svgMarkup: string, stateJson: string | null | undefined, activeStep: number | null | undefined, dark: boolean) => string;
}
