// Generated from crates/rich/src (vpx scripts/gen/rich.ts). Do not edit.
/* oxlint-disable vibevalley/one-absent -- Rust Option<T> native props accept either null or omission from JS */
import type { ComponentHostProps, JSX, Modifiers } from "nsh";
import type { TextViewClasses, TextViewLinks, TextViewStyles } from "nsh/base";
import type { ActivityFoldEntry, ActivityFoldRow, BaseCellValue, BaseColumnConstraints, BaseDateBounds, BaseRatingRange, BaseRow, BoardTextToken, CompareMarkdownSegment, CompareSpec, DocBlock, Issue, IssueCanceled, IssueRef, IssueStatus, Landing, MediaAnnotation, MediaAnnotationRect, ToolPreview, WikiSegment } from "@vibevalley/protocol";

/** Text scale preset for `VvMarkdown`, matching VibeValley's `Markdown.tsx` and `MarkdownPane.tsx`. */
export type VvMarkdownSize = "base" | "sm" | "doc";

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

/** Payload emitted when an interactive control inside `VvGenUi` triggers an action or state update. */
export interface VvGenUiActionEvent {
  /** Logical action identifier (e.g. `"state_change"` or custom renderer action name). */
  action: string;
  /** Serialized string payload associated with the action. */
  payload: string;
  /** Serialized full JSON state object snapshot after the action. */
  stateJson: string;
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

/** Payload for `VvMarkdownEvent::MentionPress`. */
export interface VvMentionPressEvent {
  /** Mentioned handle parsed from `@name`. */
  name: string;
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

/** Payload emitted when local whiteboard edits need persistence via `artifact.file.write` or `artifact.collab.import`. */
export interface VvWhiteboardBatchEvent {
  /** Serialized JSON array of whiteboard write operations for directory persistence. */
  writesJson: string;
  /** Base64-encoded incremental Loro CRDT update exported from the in-process replica. */
  collabUpdateB64: string;
  /** Base64-encoded Loro `VersionVector` after the local replica commit. */
  versionVectorB64: string;
}

/** Payload emitted when the user asks the orchestrator about the current selection. */
export interface VvWhiteboardChatEvent {
  /** Serialized JSON array of selected element IDs passed as view context. */
  selectedIdsJson: string;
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
  /** Serialized JSON array of selected element ID strings. */
  idsJson: string;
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

/** Payload emitted when a `VvWidget` control or fault card invokes `vv.action.*`. */
export interface VvWidgetActionEvent {
  /** Action identifier (`"copy"`, `"navigate"`, `"suggest"`, `"askAgentFix"`, `"resetState"`, or custom). */
  action: string;
  /** Serialized JSON payload associated with the action. */
  payloadJson: string;
  /** Serialized full JSON object snapshot of `vv.state` when the action fired. */
  stateJson: string;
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

/** Props of `VvMarkdown`. */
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

/** Props of `VvCodeBlock`. */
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

/** Props of `VvDiagram`. */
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

/** Props of `VvCanvas`. */
export interface VvCanvasProps extends ComponentHostProps {
  /** JSON Canvas 1.0 document string. */
  data: string;
  /** Show the subtle dot grid behind nodes (default true). */
  showGrid?: boolean;
  /** Outer canvas padding in points around content bounds (default 32). */
  padding?: number;
  /**
   * When true, incomplete JSON while token-streaming shows a lightweight loading placeholder
   * without polluting the cache or highlighting incomplete JSON on every token.
   */
  streaming?: boolean;
}

/** Props of `VvChart`. */
export interface VvChartProps extends ComponentHostProps {
  /** Chart specification text (JSON / JSONC chart spec consumed by `vibevalley-chart`). */
  spec: string;
  /** Optional caption or fallback title for accessibility. */
  title?: string | null;
  /**
   * When true, incomplete JSON while token-streaming shows a lightweight loading placeholder
   * instead of highlighting incomplete JSON on every token.
   */
  streaming?: boolean;
}

/** Props of `VvGenUi`. */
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

/** Props of `VvIcon`. */
export interface VvIconProps extends ComponentHostProps {
  /** Workbench icon name from `ICON_NAMES`. */
  name: string;
  /** Square icon edge length in points (default: `16.0`). */
  size?: number;
  /** CSS color string (hex, `rgb()`, `rgba()`, `hsl()`, or named color); empty falls back to theme ink. */
  color?: string;
  /** Optional accessible label; when non-empty, exposes the icon as an accessible image. */
  label?: string | null;
}

/** Props of `VvSvgStage`. */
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

/** Props of `VvWhiteboard`. */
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

/** Props of `VvWidget`. */
export interface VvWidgetProps extends ComponentHostProps {
  /** Stable widget identifier used for test IDs and host-side state correlation. */
  widgetId?: string;
  /** Optional display title shown in the widget header or diagnostic fault card. */
  title?: string | null;
  /** JavaScript widget source exporting `render(state, ctx)` or returning a `vv.ui` node. */
  source: string;
  /** Optional JSON object string of read-only props exposed at `vv.context.props`. */
  propsJson?: string | null;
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
  VvMarkdown: (props: VvMarkdownProps) => JSX.Element;
  VvCodeBlock: (props: VvCodeBlockProps) => JSX.Element;
  VvDiagram: (props: VvDiagramProps) => JSX.Element;
  VvCanvas: (props: VvCanvasProps) => JSX.Element;
  VvChart: (props: VvChartProps) => JSX.Element;
  VvGenUi: (props: VvGenUiProps) => JSX.Element;
  VvIcon: (props: VvIconProps) => JSX.Element;
  VvSvgStage: (props: VvSvgStageProps) => JSX.Element;
  VvWhiteboard: (props: VvWhiteboardProps) => JSX.Element;
  VvWidget: (props: VvWidgetProps) => JSX.Element;
}

/** Synchronous i18n dictionary lookup and formatting exported on `"vibevalley/rich"`. */
export interface VvI18nModule {
  /**
   * Translates `key` in `locale` (`"zh"` or `"en"`, falling back to `"zh"` then `key`),
   * optionally filling placeholders from an object of string, number, or boolean values.
   */
  translate: (locale: string, key: string, params?: Readonly<Record<string, unknown>> | null) => string;
}

/** Synchronous Hanyu Pinyin search matching exported on `"vibevalley/rich"`. */
export interface VvPinyinModule {
  /** Returns `true` when `query` continuously matches `text` by case-insensitive substring or Hanyu Pinyin. */
  matchPinyin: (text: string, query: string) => boolean;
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
  /**
   * What a permission request for `tool` with JSON `input` asks to do: a command line, the patch, the path, or
   * key/value lines (`vibevalley_core::tool_preview::permission_preview`); none when the input says nothing more.
   */
  permissionPreview: (tool: string, input?: string | null) => ToolPreview | null;
  /**
   * Hands the board's issues to Markdown `#12` chips (status dot, number, short title); returns the revision a
   * `VvMarkdown` takes as `issueRevision` so its chips redraw.
   */
  setIssueDirectory: (issues: Issue[]) => number;
  /** `text` cut at its wikilinks by the one Rust parser (`vibevalley_core::note::links::wikilink_segments`). */
  wikilinkSegments: (text: string) => WikiSegment[];
  /** Converts Markdown text into canonical doc blocks via `vibevalley_core::note::doc::markdown_to_blocks`. */
  markdownToBlocks: (markdown: string) => DocBlock[];
  /** Renders doc blocks as Markdown via `vibevalley_core::note::doc::blocks_to_markdown`. */
  blocksToMarkdown: (blocks: DocBlock[]) => string;
  /** The issues a doc `issueList` block with these fields shows. */
  issueListIssues: (issues: Issue[], repo?: string | null, status?: string | null, tag?: string | null, limit?: number | null) => Issue[];
  /** A base cell as display text; no cell is `""`. */
  baseCellText: (cell?: BaseCellValue | null) => string;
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
  /**
   * Groups merged issue activity entries by calendar day and folds runs of 3+ quiet milestones
   * (`vibevalley_core::brief::fold_activity`).
   */
  foldActivity: (entries: ActivityFoldEntry[], commentsOnly: boolean, expanded: string[]) => ActivityFoldRow[];
  /** True when either `mime` or `path` indicates UTF-8 text content (`vibevalley_core::note::path::is_text_file`). */
  isTextMime: (mime: string, path: string) => boolean;
  /** Formats closed issue status text from status and optional delivery/cancel reason (`vibevalley_core::rules::closed_text_parts`). */
  closedText: (status: IssueStatus, delivered?: Landing | null, canceled?: IssueCanceled | null) => string;
  /** UTF-16 character boundary in `line` nearest to `x` points from its start using `x_height`. */
  boundaryAtX: (line: string, x: number, xHeight: number) => number;
}

/** Native SVG & PNG export helpers for charts and Mermaid diagrams, registered on `"vibevalley/rich"`. */
export interface VvRichExportModule {
  /** Renders a chart spec to SVG and optional retina PNG data URL (`include_png`). */
  exportChart: (spec: string, dark: boolean, includePng: boolean) => string;
  /** Renders a Mermaid diagram to SVG and optional retina PNG data URL (`include_png`). */
  exportDiagram: (source: string, dark: boolean, includePng: boolean) => string;
  /** Renders a Mermaid preview SVG payload (used by interactive split editor & lightbox). */
  renderDiagramPreview: (source: string, dark: boolean) => string;
  /** Compiles a standalone Typst snippet to SVG + retina PNG preview and structured diagnostics. */
  renderTypstSvg: (source: string, noteDir: string | null | undefined, dark: boolean, maxWidth?: number | null) => string;
  /** Typesets a LaTeX formula and returns `{ ok }` or `{ ok: false, error }` so editors can show why it stays source. */
  checkMath: (source: string, display: boolean) => string;
  /**
   * Instruments an interactive SVG stage with theme tokens, `state_json`, and `active_step`
   * and returns `{ ok, svg, width, height, hitMap }` JSON.
   */
  inspectSvgStage: (svgMarkup: string, stateJson: string | null | undefined, activeStep: number | null | undefined, dark: boolean) => string;
}
