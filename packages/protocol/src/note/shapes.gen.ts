// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import type { IssueId, MessageId, NoteId, SessionId, SuggestionId } from "../common/shapes.gen";
import type { IssueStatus } from "../issue/shapes.gen";

/**
 * Four consolidated note primitives (`doc`, `base`, `canvas`, `media`).
 */
export const NoteTypeValues = ["doc", "base", "canvas", "media"] as const;
/**
 * Four consolidated note primitives (`doc`, `base`, `canvas`, `media`).
 */
export type NoteType = (typeof NoteTypeValues)[number];

/**
 * Static directory layout specification for one of the 4 `NoteType` primitives.
 */
export type NoteTypeSpec = { noteType: NoteType,
/**
 * Kebab-case slug matching `crates/server/assets/note/types/<slug>/`.
 */
slug: string,
/**
 * Primary entry file path inside `<storage>/note/<id>/`.
 */
entryPath: string,
/**
 * MIME type of the primary entry file.
 */
entryMime: string,
/**
 * Relative directories created inside `<storage>/note/<id>/`.
 */
defaultDirs: Array<string>,
/**
 * Default suffix when exporting a single file for the user.
 */
exportSuffix: string, };

export const NOTE_TYPES = ["doc", "base", "canvas", "media"] as const;

export const NOTE_TYPE_SPECS: Readonly<Record<NoteType, NoteTypeSpec>> = {
  "doc": { noteType: "doc", slug: "doc", entryPath: "structure/doc.json", entryMime: "application/json", defaultDirs: ["structure","asset"], exportSuffix: ".md" },
  "base": { noteType: "base", slug: "base", entryPath: "structure/base.json", entryMime: "application/json", defaultDirs: ["structure","asset"], exportSuffix: ".base.json" },
  "canvas": { noteType: "canvas", slug: "canvas", entryPath: "structure/board.json", entryMime: "application/json", defaultDirs: ["structure","asset"], exportSuffix: ".canvas.json" },
  "media": { noteType: "media", slug: "media", entryPath: "structure/media.json", entryMime: "application/json", defaultDirs: ["structure","asset","asset/audio","asset/video","asset/image"], exportSuffix: ".media.json" },
};

export const NoteFileEncodingValues = ["utf8", "base64"] as const;
export type NoteFileEncoding = (typeof NoteFileEncodingValues)[number];

export type NoteCard = { id: NoteId, title: string, noteType: NoteType, version: number, note: string, };

export type NoteVersion = { version: number, size: number, note: string, by: string, byName: string, at: number, };

export type NoteCover = {
/**
 * Absolute local filesystem path on the desktop host (for `file://` rendering).
 */
path: string,
/**
 * Authenticated HTTP URL path for remote clients (e.g. `/api/v1/note/<id>/cover?v=<updatedAt>`).
 */
url: string,
/**
 * Stored cover MIME type (`image/png`, `image/jpeg`, or `image/webp`).
 */
mime: string,
/**
 * Collaborative `seq` the cover was captured or saved from.
 */
seq: number, width?: number, height?: number,
/**
 * Note-relative asset path when persisted in `<note>/asset/cover.<hash>.<ext>` (the hash names each replacement apart).
 */
assetPath?: string,
/**
 * Normalized vertical crop focal point (`0.0..=1.0`).
 */
focalY?: number,
/**
 * Origin kind (`"upload" | "preset" | "ai" | "library" | "capture" | "asset"`).
 */
source?: string,
/**
 * AI generation prompt when created via AI image generation.
 */
prompt?: string, updatedAt: number, };

export type NoteCoverSetRequest = { id: NoteId,
/**
 * Collaborative `seq` rendered when capturing this cover.
 */
seq?: number,
/**
 * Image MIME type (`image/png`, `image/jpeg`, or `image/webp`).
 */
mime?: string,
/**
 * Base64-encoded image bytes (max 2 MiB decoded).
 */
data?: string, width?: number, height?: number,
/**
 * Note-relative `asset/...` path or Papertrails preset (`preset:morning|day|evening|night|paper`).
 */
assetPath?: string,
/**
 * Vertical crop focal point (`0.0..=1.0`).
 */
focalY?: number, source?: string, prompt?: string,
/**
 * When `true`, removes any cover image from the note.
 */
clear?: boolean, };

export type NoteAssetImportRequest = { id: NoteId, sourcePath?: string, attachmentId?: string, mediaJobId?: string, url?: string, targetPath?: string, appendMediaBlock?: boolean, afterBlockId?: string, setAsCover?: boolean, focalY?: number, source?: string, prompt?: string, caption?: string, origin?: string, };

export type NoteAssetImportResult = { note: Note, assetPath: string, file: NoteFileMeta, cover?: NoteCover, appendedBlockId?: string, };

/**
 * The page layout of an export: A4 portrait pages, or 16:9 slides cut at each `pageBreak`.
 */
export const NoteExportPresetValues = ["doc", "slides"] as const;
/**
 * The page layout of an export: A4 portrait pages, or 16:9 slides cut at each `pageBreak`.
 */
export type NoteExportPreset = (typeof NoteExportPresetValues)[number];

export type NoteExportHtmlRequest = { id: NoteId, version?: number, preset?: NoteExportPreset, includeSpeakerNotes?: boolean,
/**
 * The page opens the browser's print dialog once it loads, so the user saves it as PDF.
 */
print?: boolean, };

export type NoteExportHtmlResult = { path: string, url: string, filename: string, bytes: number, };

export type NotePreviewOutlineItem = { depth: number, text: string, kind: string, checked?: boolean, };

export type NotePreviewSwatch = { name: string, light: string, dark?: string, };

export type NotePreviewKpi = { label: string, value: string, };

export type NotePreviewMinimapShape = { x: number, y: number, w: number, h: number, kind: string, label?: string, };

/**
 * Lightweight structured content preview extracted from a note's `structure/` and `asset/` files.
 */
export type NotePreview = { "_tag": "doc", heading?: string, excerpt: string, blockCount: number, slideCount: number, outline: Array<NotePreviewOutlineItem>, } | { "_tag": "base", sheetName?: string, columns: Array<string>, rows: Array<Array<string>>, totalRows: number, totalCols: number, } | { "_tag": "canvas", shapes: Array<NotePreviewMinimapShape>, nodeCount: number, theme?: string, } | { "_tag": "media", mediaKind: string, caption?: string, durationSec?: number, frameAsset?: string, framePath?: string, };

export type Note = { id: NoteId, title: string, noteType: NoteType, parentId?: NoteId, sortOrder: number,
/**
 * When `Some(false)`, hides internal backing pages (e.g. embedded issue body notes or BaseRow pages) from the PageTree by default.
 */
inTree?: boolean, by: string, byName: string,
/**
 * Latest immutable snapshot version number; 0 before any snapshot is cut.
 */
version: number,
/**
 * Monotonic collaborative revision sequence bumped on each committed file or collab write.
 */
seq: number,
/**
 * Immutable version snapshots, oldest first.
 */
versions: Array<NoteVersion>, at: number, updated: number,
/**
 * Derived lightweight content preview extracted from `structure/` and `asset/`.
 */
preview?: NotePreview,
/**
 * Derived auto-captured cover image stored outside the note directory and CRDT.
 */
cover?: NoteCover, };

export type NoteFileMeta = {
/**
 * Relative path inside `<storage>/note/<id>/` (e.g. `manifest.json`, `structure/doc.json`, `asset/hero.png`).
 */
path: string, mime: string, size: number,
/**
 * Content SHA-256 hex digest.
 */
hash: string, updatedAt: number, };

export type NoteFileListRequest = { id: NoteId,
/**
 * Optional relative prefix filter (e.g. `structure/` or `asset/`).
 */
prefix?: string, };

export type NoteFileListResult = { noteId: NoteId, seq: number, files: Array<NoteFileMeta>, };

export type NoteFileGetRequest = { id: NoteId, path: string,
/**
 * Optional immutable version snapshot number to read from.
 */
version?: number, };

export type NoteFileContent = { noteId: NoteId, path: string, mime: string, encoding: NoteFileEncoding, content: string, size: number, hash: string, updatedAt: number, };

export type NoteFileWriteItem = {
/**
 * Relative path inside `<storage>/note/<id>/` (`manifest.json`, `structure/*`, or `asset/*`).
 */
path: string,
/**
 * UTF-8 text (default) or base64-encoded bytes when `encoding` is `base64`.
 */
content: string, encoding?: NoteFileEncoding, mime?: string,
/**
 * Optional optimistic concurrency guard matching the file's current SHA-256 hash (`""` requires absent).
 */
expectedHash?: string, };

export type NoteFileWriteRequest = { id: NoteId, files: Array<NoteFileWriteItem>,
/**
 * Attribution origin (e.g. `user`, `session:<id>:turn:<n>`); defaults to caller identity.
 */
origin?: string, summary?: string, announce?: boolean, };

export type NoteFileWriteResult = { noteId: NoteId, seq: number, files: Array<NoteFileMeta>, frontiers?: string,
/**
 * Populated when an agent write to a human-owned region was diverted into review suggestions.
 */
suggestions?: Array<Suggestion>, };

export type NoteFileDeleteRequest = { id: NoteId,
/**
 * Relative path under `structure/` or `asset/` to delete.
 */
path: string, origin?: string, summary?: string, };

export type NoteFileDeleteResult = { noteId: NoteId, seq: number, path: string, frontiers?: string, };

export type NoteTypeInfo = { type: NoteType, title: string, summary: string,
/**
 * Canonical primary entry path inside `<storage>/note/<id>/`.
 */
entry: string, references: Array<string>, };

export type NoteTypeReadRequest = { type: NoteType, reference?: string, };

export type NoteTypeGuide = { type: NoteType, title: string, reference: string | null, content: string, references: Array<string>, };

export type NoteViewContext = { noteId: NoteId, noteType: NoteType, title: string, seq?: number, version?: number,
/**
 * Active relative file path inside `structure/` (e.g. `structure/doc.json`).
 */
activePath?: string, slideId?: string, slideIndex?: number, time?: number, activeArtboard?: string, activeDataset?: string, activeTab?: string, selectedIds?: Array<string>, summary?: string, };

/**
 * Creates a new directory-backed note seeded with starter files for `note_type`
 * (and optional initial `content` for the entry file or additional `files`).
 */
export type NoteRequest = { title: string, noteType: NoteType, parentId?: NoteId, sortOrder?: number, inTree?: boolean, content?: string,
/**
 * Markdown the server writes into the type's entry (doc blocks, a base row, a canvas sticky, a media caption);
 * ignored when `content` or `files` already hold the entry.
 */
markdown?: string, files?: Array<NoteFileWriteItem>, announce?: boolean, note?: string, channel?: string, issue?: string, };

export type NoteVersionRequest = { id: NoteId,
/**
 * Optional updated primary entry content before snapshotting; omit to snapshot current directory state.
 */
content?: string, note?: string, };

export type NoteUpdateRequest = { id: NoteId, title?: string,
/**
 * Parent note id; "" clears parent (moves to root).
 */
parentId?: string, sortOrder?: number, inTree?: boolean,
/**
 * Linked issue id or number; "" clears the linked issue.
 */
issue?: string, };

export type NoteListRequest = { channel?: string, issue?: string, noteType?: NoteType, parentId?: NoteId, };

export type NoteReadRequest = { id: NoteId, version?: number, };

export type NoteContent = { version: number, content: string, };

export type NoteGetInput = { id: NoteId, };

export type NoteDeleteInput = { id: NoteId, };

export type NoteFollowPayload = { id: NoteId, after: number, };

/**
 * Reset is sent when the subscriber falls too far behind the collaborative change log.
 */
export type NoteEvent = { "_tag": "Files", seq: number, files: Array<NoteFileMeta>, deleted: Array<string>, origin?: string, frontiers?: string, } | { "_tag": "Reset", };

export const SuggestionStatusValues = ["open", "accepted", "rejected"] as const;
export type SuggestionStatus = (typeof SuggestionStatusValues)[number];

/**
 * Proposed edit to a file or structured target inside a note directory.
 * At least one of `content`, `patch`, or `delete` must be set.
 */
export type SuggestionChange = { content?: string, patch?: string, target?: string, delete?: boolean, summary?: string, };

export type Suggestion = { id: SuggestionId, noteId: NoteId,
/**
 * Relative path inside `<storage>/note/<id>/` (e.g. `structure/doc.json`).
 */
path: string, author: string, baseRev: number, baseHash?: string, change: SuggestionChange, status: SuggestionStatus, createdAt: number, resolvedAt?: number, resolvedBy?: string, cursorStart?: string, cursorEnd?: string, startOffset?: number, endOffset?: number, };

export type SuggestionCreate = { path: string, baseRev: number, baseHash?: string, change: SuggestionChange, cursorStart?: string, cursorEnd?: string, startOffset?: number, endOffset?: number, };

export const SuggestionEventKindValues = ["Suggestions"] as const;
export type SuggestionEventKind = (typeof SuggestionEventKindValues)[number];

export type SuggestionEvent = { _tag: SuggestionEventKind, suggestions: Array<Suggestion>, };

export type NoteSuggestionListInput = { id: NoteId, };

export type NoteSuggestionCreateInput = { id: NoteId, path: string, baseRev: number, baseHash?: string, change: SuggestionChange, cursorStart?: string, cursorEnd?: string, startOffset?: number, endOffset?: number, };

export type NoteSuggestionAcceptInput = { id: NoteId, suggestion: SuggestionId, };

export type NoteSuggestionFollowPayload = { id: NoteId, };

export const NotePresenceKindValues = ["cursor", "selection", "highlight", "viewport"] as const;
export type NotePresenceKind = (typeof NotePresenceKindValues)[number];

export const CanvasGuidanceKindValues = ["focus", "highlight"] as const;
export type CanvasGuidanceKind = (typeof CanvasGuidanceKindValues)[number];

export type CanvasGuidance = { kind: CanvasGuidanceKind, elementIds: Array<string>, fitAll?: boolean, zoom?: number, dimOthers?: boolean, clear?: boolean, };

export type ViewportRect = { x: number, y: number, w: number, h: number, zoom?: number, };

export type NotePresence = {
/**
 * Stable actor/peer identifier (e.g. "user" or "session:<id>").
 */
id: string, name: string, color?: string, avatar?: string, kind: NotePresenceKind, x?: number, y?: number, w?: number, h?: number, status?: string,
/**
 * Focused block, canvas node, or cell identifier inside `path`.
 */
nodeId?: string, offset?: number, endOffset?: number, selector?: string, selectedIds?: Array<string>, guidance?: CanvasGuidance, path?: string, viewport?: ViewportRect, sessionId?: SessionId, updatedAt: number, };

/**
 * Omit `presence` to remove the caller's live presence entry immediately.
 */
export type NotePresenceUpdateRequest = { id: NoteId, presence?: NotePresence, peerId?: string, };

export type NotePresenceFollowRequest = { id: NoteId, };

export type NotePresenceEvent = { "_tag": "Snapshot", peers: Array<NotePresence>, } | { "_tag": "Upsert", peer: NotePresence, } | { "_tag": "Remove", peerId: string, };

export type NoteHistoryEntry = {
/**
 * Encoded Loro frontiers identifying this commit snapshot.
 */
frontiers: string, author: string, agent?: string, sessionId?: SessionId, turn?: number, origin: string, summary?: string, at: number, };

export type NoteHistoryListRequest = { id: NoteId, limit?: number, };

export type NoteHistoryPreviewRequest = { id: NoteId, frontiers: string, };

export type NoteHistoryPreviewResult = { noteId: NoteId, noteType: NoteType, frontiers: string, entry?: NoteHistoryEntry, files: Array<NoteFileContent>, };

export type NoteHistoryRestoreRequest = { id: NoteId, frontiers: string, note?: string, };

export type NoteHistoryForkRequest = { id: NoteId, frontiers: string, title?: string, channel?: string, };

export type NoteHistoryUndoOriginRequest = { id: NoteId, origin: string, };

export type NoteHistoryCompactRequest = { id: NoteId, };

export type NoteCollabExportRequest = { id: NoteId,
/**
 * Base64-encoded Loro `VersionVector` (`LoroDoc::version`); omit for full snapshot.
 */
versionVector?: string, };

export type NoteCollabExportResult = { noteId: NoteId, seq: number,
/**
 * Server's current Loro `VersionVector` encoded as base64.
 */
versionVector: string,
/**
 * Server's current Loro `Frontiers` encoded as base64.
 */
frontiers: string,
/**
 * True when `update` contains a full Loro snapshot rather than an incremental delta.
 */
snapshot: boolean,
/**
 * Base64-encoded Loro update or snapshot bytes compatible with `loro-crdt` WASM/JS.
 */
update: string, };

export type NoteCollabImportRequest = { id: NoteId,
/**
 * Base64-encoded Loro update or snapshot bytes compatible with `loro-crdt` WASM/JS.
 */
update: string,
/**
 * Optional client Loro `VersionVector` (base64); when provided, returns missing `server_update`.
 */
clientVersionVector?: string, origin?: string, summary?: string, };

export type NoteCollabImportResult = { noteId: NoteId, seq: number, versionVector: string, frontiers: string, files: Array<NoteFileMeta>, deleted: Array<string>,
/**
 * Base64-encoded server updates missing from `client_version_vector`, when requested.
 */
serverUpdate?: string, serverSnapshot?: boolean, };

export const EntityKindValues = ["channel", "message", "issue", "project", "note", "session", "pull"] as const;
export type EntityKind = (typeof EntityKindValues)[number];

export const RelationKindValues = ["link", "embed", "mentions", "primary_thread", "discusses", "primary_project", "in_project", "related", "duplicate", "helper_session"] as const;
export type RelationKind = (typeof RelationKindValues)[number];

export const LinkOriginValues = ["parsed", "explicit", "agent"] as const;
export type LinkOrigin = (typeof LinkOriginValues)[number];

/**
 * Strongly typed entity reference in the unified cross-system `entity_link` graph.
 */
export type EntityRef = { "kind": "channel", id: string, } | { "kind": "message", id: MessageId, } | { "kind": "issue", id: IssueId, } | { "kind": "project", id: string, } | { "kind": "note", id: NoteId, } | { "kind": "session", id: SessionId, } | { "kind": "pull", id: string, };

export type NoteLinkRef = { kind: EntityKind, id: string, relation: RelationKind, title?: string, };

/**
 * A piece of Markdown text cut at its wikilinks (`[[…]]`, `![[…]]`) by the one Rust parser; fenced and inline code
 * stay text. Pages compose what they show from these instead of matching wikilinks themselves.
 */
export type WikiSegment = { "kind": "text", text: string, } | { "kind": "wiki",
/**
 * The link as written, `[[` to `]]`.
 */
raw: string,
/**
 * What is inside, before any `|`.
 */
target: string, alias?: string, embed: boolean,
/**
 * The entity a `note:` / `issue:` / `channel:` / `project:` target names; none for a bare target.
 */
link?: NoteLinkRef, };

export type NoteTreeMoveRequest = { id: NoteId, parentId?: NoteId, sortOrder: number, };

export type EntityLink = { id: string, sourceKind: EntityKind, sourceId: string, kind: RelationKind, targetKind: EntityKind, targetId: string, origin: LinkOrigin, reason?: string, createdBy: string, title?: string, noteType?: NoteType, createdAt: number, };

export type EntityLinkListRequest = { entityKind: EntityKind, entityId: string, kind?: RelationKind, origin?: LinkOrigin, };

export type EntityLinkListResult = { outgoing: Array<EntityLink>, backlinks: Array<EntityLink>, };

export type EntityLinkUpsertRequest = { source: EntityRef, kind: RelationKind, target: EntityRef, origin?: LinkOrigin, reason?: string, };

export type EntityLinkDeleteRequest = { source: EntityRef, kind: RelationKind, target: EntityRef, };

export const MediaAnnotationKindValues = ["pin", "rect", "arrow", "callout"] as const;
export type MediaAnnotationKind = (typeof MediaAnnotationKindValues)[number];

export const MediaAnnotationSeverityValues = ["p0", "p1", "p2", "ux"] as const;
export type MediaAnnotationSeverity = (typeof MediaAnnotationSeverityValues)[number];

export const MediaAnnotationStatusValues = ["open", "resolved"] as const;
export type MediaAnnotationStatus = (typeof MediaAnnotationStatusValues)[number];

export const MediaAnnotationSideValues = ["before", "after"] as const;
export type MediaAnnotationSide = (typeof MediaAnnotationSideValues)[number];

/**
 * Normalized `0..=1` bounding rectangle over an image, immune to Retina 2x and viewport scaling.
 */
export type MediaAnnotationRect = { x: number, y: number, w: number, h: number, };

/**
 * Normalized `0..=1` coordinate point (used for arrow endpoints or pin anchors).
 */
export type MediaAnnotationPoint = { x: number, y: number, };

/**
 * Non-destructive interactive image annotation stored cleanly in JSON/CRDT without touching image pixels.
 */
export type MediaAnnotation = { id: string, number: number, kind?: MediaAnnotationKind, rect: MediaAnnotationRect, to?: MediaAnnotationPoint, side?: MediaAnnotationSide, severity: MediaAnnotationSeverity, title: string, body?: string, status: MediaAnnotationStatus, issueId?: IssueId, baseRowId?: string, author?: string, createdAt?: number, updatedAt?: number, };

/**
 * Aggregate review rollup across all [`MediaAnnotation`]s in a block or note.
 */
export type MediaAnnotationSummary = { total: number, open: number, resolved: number, p0: number, p1: number, p2: number, ux: number, linkedRows: number, linkedIssues: number, };

/**
 * Back-reference from a `BaseRow` to a specific `MediaAnnotation` in a `doc` or `media` note.
 */
export type BaseAnnotationRef = { noteId: NoteId, blockId: string, annotationId: string, number?: number, };

export const ReviewSyncDirectionValues = ["docToBase", "baseToDoc"] as const;
export type ReviewSyncDirection = (typeof ReviewSyncDirectionValues)[number];

export type NoteAnnotationUpsertRequest = { id: NoteId,
/**
 * Target `DocBlock.id` for `doc` notes (`media` or `compare` block),
 * or optional `media.json` item id for `media` notes.
 */
blockId?: string, annotation: MediaAnnotation,
/**
 * Optional linked `base` note id to keep `BaseRow.annotationRef` and review status in sync.
 */
baseNoteId?: NoteId, baseSheetId?: string, origin?: string, };

export type NoteAnnotationDeleteRequest = { id: NoteId, blockId?: string, annotationId: string, baseNoteId?: NoteId, baseSheetId?: string, origin?: string, };

export type NoteAnnotationMutationResult = { noteId: NoteId, blockId?: string, annotations: Array<MediaAnnotation>, summary: MediaAnnotationSummary, syncedBaseNoteId?: NoteId, syncedBaseRowId?: string, };

export type NoteReviewSyncRequest = {
/**
 * The `doc` note whose `media`/`compare` annotations sync with an embedded `base` review checklist.
 */
id: NoteId,
/**
 * Optional target `base` note id; omit to reuse the first `baseEmbed` in `id` or create a UI review acceptance table.
 */
baseNoteId?: NoteId, sheetId?: string, spawnIssueRepo?: string, direction?: ReviewSyncDirection, origin?: string, };

export type NoteReviewSyncResult = { docNoteId: NoteId, baseNoteId: NoteId, sheetId: string, createdBase: boolean, linkedCount: number, updatedAnnotations: number, updatedRows: number, summary: MediaAnnotationSummary, baseSnapshot: BaseViewSnapshot, };

/**
 * A callout's color and icon.
 */
export const CalloutToneValues = ["info", "tip", "warn", "danger", "note"] as const;
/**
 * A callout's color and icon.
 */
export type CalloutTone = (typeof CalloutToneValues)[number];

/**
 * How a KPI item's delta reads: good, bad, a warning, or plain information.
 */
export const KpiToneValues = ["info", "ok", "warn", "bad"] as const;
/**
 * How a KPI item's delta reads: good, bad, a warning, or plain information.
 */
export type KpiTone = (typeof KpiToneValues)[number];

/**
 * The chart families a `chart` block draws.
 */
export const ChartKindValues = ["bar", "line", "area"] as const;
/**
 * The chart families a `chart` block draws.
 */
export type ChartKind = (typeof ChartKindValues)[number];

/**
 * Horizontal alignment of one `table` column.
 */
export const ColumnAlignValues = ["left", "center", "right"] as const;
/**
 * Horizontal alignment of one `table` column.
 */
export type ColumnAlign = (typeof ColumnAlignValues)[number];

/**
 * What a `media` block plays or shows.
 */
export const MediaKindValues = ["image", "audio", "video"] as const;
/**
 * What a `media` block plays or shows.
 */
export type MediaKind = (typeof MediaKindValues)[number];

export type DocKpiItem = { label: string, value: string, delta?: string, tone?: KpiTone, };

export type DocChartSeries = { name: string, data: Array<number>, };

export type SvgArtifactStep = { step: number, title: string, summary?: string, focusNodes?: Array<string>, };

export type SvgNodeAnnotation = { nodeId: string, title: string, detail: string, badge?: string, link?: string, statePatchJson?: string, };

export const EmbedKindValues = ["youtube", "bilibili", "twitter", "github", "figma", "web"] as const;
export type EmbedKind = (typeof EmbedKindValues)[number];

export const EmbedDisplayModeValues = ["card", "player"] as const;
export type EmbedDisplayMode = (typeof EmbedDisplayModeValues)[number];

export type EmbedMeta = { provider: EmbedKind, canonicalUrl: string, embedUrl?: string, title?: string, description?: string, authorName?: string, authorHandle?: string, avatarUrl?: string, siteName?: string, thumbnailUrl?: string, faviconUrl?: string, publishedAt?: string, durationSecs?: number, startSecs?: number, pageNum?: number, bvid?: string, statsLabel?: string, };

export type NoteEmbedUnfurlRequest = { url: string, };

export type BlockKind = { "type": "prose", text: string, } | { "type": "heading", level: number, text: string, } | { "type": "bulleted", text: string, } | { "type": "numbered", text: string, } | { "type": "todo", checked: boolean, text: string, } | { "type": "callout", tone: CalloutTone, title?: string, text: string, } | { "type": "code", language?: string, code: string, } | { "type": "kpi", items: Array<DocKpiItem>, } | { "type": "chart", title?: string, kind: ChartKind, labels: Array<string>, series: Array<DocChartSeries>, } | { "type": "diagram", title?: string, source: string, } | { "type": "compare", title?: string, beforeLabel: string, afterLabel: string, beforeAsset: string, afterAsset: string, annotations?: Array<MediaAnnotation>, } | { "type": "media", mediaKind: MediaKind, src: string, caption?: string, annotations?: Array<MediaAnnotation>, } | { "type": "preview", entry: string, height?: number, title?: string, } | { "type": "baseEmbed", noteId: NoteId, sheetId?: string, viewId?: string, } | { "type": "issueCard", issueId: IssueId, } | { "type": "issueList", repo?: string, status?: IssueStatus, tag?: string, limit?: number, } | { "type": "columns" } | { "type": "column",
/**
 * Flex ratio (e.g. `1`, `2`) normalized across sibling columns.
 */
widthRatio?: number, } | { "type": "pageBreak", title?: string, speakerNotes?: string, } | { "type": "divider" } | { "type": "quote", text: string, attribution?: string, } | { "type": "toggle", title: string, } | { "type": "table", headers: Array<string>, rows: Array<Array<string>>, alignments?: Array<ColumnAlign>, columnWidths?: Array<number>, rowHeights?: Array<number>, } | { "type": "bookmark", url: string, title?: string, description?: string, } | { "type": "toc", maxLevel?: number, } | { "type": "math", expression: string, display?: boolean, } | { "type": "svgArtifact", title?: string, svgMarkup: string, steps?: Array<SvgArtifactStep>, annotations?: Array<SvgNodeAnnotation>, widgetSpec?: string, } | { "type": "embed", url: string, mode?: EmbedDisplayMode, meta?: EmbedMeta, caption?: string, } | { "type": "motionScene", title?: string, source: string, durationSecs?: number, posterTimeSecs?: number, height?: number, autoplay?: boolean, loopPlayback?: boolean, } | { "type": "widget", widgetId: string, title?: string, source?: string,
/**
 * The object the widget script reads as its props.
 */
props?: Record<string, unknown>, stateKey?: string, height?: number, };

export type DocBlock = { id: string,
/**
 * Hides `children` in the editor; any block may carry it.
 */
collapsed?: boolean,
/**
 * The only nesting in a doc: list sub-items, toggle bodies, columns and column content all live here.
 */
children?: Array<DocBlock>, } & ({ "type": "prose", text: string, } | { "type": "heading", level: number, text: string, } | { "type": "bulleted", text: string, } | { "type": "numbered", text: string, } | { "type": "todo", checked: boolean, text: string, } | { "type": "callout", tone: CalloutTone, title?: string, text: string, } | { "type": "code", language?: string, code: string, } | { "type": "kpi", items: Array<DocKpiItem>, } | { "type": "chart", title?: string, kind: ChartKind, labels: Array<string>, series: Array<DocChartSeries>, } | { "type": "diagram", title?: string, source: string, } | { "type": "compare", title?: string, beforeLabel: string, afterLabel: string, beforeAsset: string, afterAsset: string, annotations?: Array<MediaAnnotation>, } | { "type": "media", mediaKind: MediaKind, src: string, caption?: string, annotations?: Array<MediaAnnotation>, } | { "type": "preview", entry: string, height?: number, title?: string, } | { "type": "baseEmbed", noteId: NoteId, sheetId?: string, viewId?: string, } | { "type": "issueCard", issueId: IssueId, } | { "type": "issueList", repo?: string, status?: IssueStatus, tag?: string, limit?: number, } | { "type": "columns" } | { "type": "column",
/**
 * Flex ratio (e.g. `1`, `2`) normalized across sibling columns.
 */
widthRatio?: number, } | { "type": "pageBreak", title?: string, speakerNotes?: string, } | { "type": "divider" } | { "type": "quote", text: string, attribution?: string, } | { "type": "toggle", title: string, } | { "type": "table", headers: Array<string>, rows: Array<Array<string>>, alignments?: Array<ColumnAlign>, columnWidths?: Array<number>, rowHeights?: Array<number>, } | { "type": "bookmark", url: string, title?: string, description?: string, } | { "type": "toc", maxLevel?: number, } | { "type": "math", expression: string, display?: boolean, } | { "type": "svgArtifact", title?: string, svgMarkup: string, steps?: Array<SvgArtifactStep>, annotations?: Array<SvgNodeAnnotation>, widgetSpec?: string, } | { "type": "embed", url: string, mode?: EmbedDisplayMode, meta?: EmbedMeta, caption?: string, } | { "type": "motionScene", title?: string, source: string, durationSecs?: number, posterTimeSecs?: number, height?: number, autoplay?: boolean, loopPlayback?: boolean, } | { "type": "widget", widgetId: string, title?: string, source?: string,
/**
 * The object the widget script reads as its props.
 */
props?: Record<string, unknown>, stateKey?: string, height?: number, });

export type DocView = { noteId: NoteId, title: string, blocks: Array<DocBlock>, slideCount: number, wordCount: number, extractedLinks: Array<NoteLinkRef>, annotationSummary?: MediaAnnotationSummary,
/**
 * The opening H1 that repeats the note's title almost word for word; the page draws it as one quiet line.
 */
titleEchoBlockId?: string, };

export type DocMutationOp = { "op": "insertBlock", block: DocBlock, parentId?: string, afterBlockId?: string, } | { "op": "updateBlock", block: DocBlock, } | { "op": "moveBlock", blockId: string, parentId?: string, afterBlockId?: string, } | { "op": "deleteBlock", blockId: string, } | { "op": "textDiff", blockId: string, offset: number, deleteCount: number, insert: string, };

export type NoteDocViewRequest = { id: NoteId, };

export type NoteDocAppendBlockRequest = { id: NoteId, block: DocBlock, afterBlockId?: string, origin?: string, };

export type NoteDocApplyOpsRequest = { id: NoteId, ops: Array<DocMutationOp>, origin?: string, summary?: string, };

export const CanvasFramePlacementValues = ["auto", "rightOf", "below"] as const;
export type CanvasFramePlacement = (typeof CanvasFramePlacementValues)[number];

export const CanvasFlowDirectionValues = ["lr", "tb"] as const;
export type CanvasFlowDirection = (typeof CanvasFlowDirectionValues)[number];

export const CanvasStickyCategoryValues = ["topic", "decision", "risk", "todo"] as const;
export type CanvasStickyCategory = (typeof CanvasStickyCategoryValues)[number];

export const WhiteboardMeetingTemplateIdValues = ["architecture", "kickoff", "brainstorm", "retro"] as const;
export type WhiteboardMeetingTemplateId = (typeof WhiteboardMeetingTemplateIdValues)[number];

export const WhiteboardTemplateModeValues = ["apply", "organize"] as const;
export type WhiteboardTemplateMode = (typeof WhiteboardTemplateModeValues)[number];

export type CanvasRect = { x: number, y: number, w: number, h: number, };

export type CanvasAgentPresence = { id?: string, name?: string, avatar?: string, color?: string, status?: string, };

export type NoteCanvasAllocateFrameRequest = { id: NoteId, title: string, frameId?: string, width?: number, height?: number, fill?: string, placement?: CanvasFramePlacement, nearElementId?: string, agent?: CanvasAgentPresence, origin?: string, summary?: string, };

export type NoteCanvasFrameResult = { noteId: NoteId, seq: number, frameId: string, title: string, bounds: CanvasRect, };

export type CanvasFlowNodeInput = { id: string, title: string, body?: string, badge?: string, shape?: string, fill?: string, w?: number, h?: number, };

export type CanvasFlowEdgeInput = { id?: string, from: string, to: string, label?: string, style?: string, curve?: string, };

export type NoteCanvasDrawFlowchartRequest = { id: NoteId, frameId?: string, frameTitle?: string, frameFill?: string, direction?: CanvasFlowDirection, nodes: Array<CanvasFlowNodeInput>, edges: Array<CanvasFlowEdgeInput>, agent?: CanvasAgentPresence, origin?: string, summary?: string, };

export type NoteCanvasAddStickyRequest = { id: NoteId, category: CanvasStickyCategory, title: string, body?: string, stickyId?: string, frameId?: string, nearElementId?: string, x?: number, y?: number, w?: number, h?: number, agent?: CanvasAgentPresence, origin?: string, summary?: string, };

export type NoteCanvasPinImageRequest = { id: NoteId, uri: string, attachmentId?: string, alt?: string, elementId?: string, frameId?: string, nearElementId?: string, x?: number, y?: number, w?: number, h?: number, agent?: CanvasAgentPresence, origin?: string, summary?: string, };

export type NoteCanvasMutationResult = { noteId: NoteId, seq: number, frameId?: string, createdIds: Array<string>, bounds: CanvasRect, };

export type NoteCanvasMeetingWrapUpRequest = { id: NoteId, docTitle?: string, createIssues?: boolean, repo?: string, channel?: string, };

export type NoteCanvasWrapUpIssue = { id: IssueId, number: number, title: string, };

export type NoteCanvasMeetingWrapUpResult = { docId: NoteId, docTitle: string, createdIssues: Array<NoteCanvasWrapUpIssue>, };

export type NoteCanvasApplyTemplateRequest = { id: NoteId, template: WhiteboardMeetingTemplateId, mode?: WhiteboardTemplateMode, agent?: CanvasAgentPresence, origin?: string, summary?: string, };

export type NoteCanvasApplyTemplateResult = { noteId: NoteId, seq: number, template: WhiteboardMeetingTemplateId, mode: WhiteboardTemplateMode, frameIds: Array<string>, createdIds: Array<string>, movedIds: Array<string>, bounds: CanvasRect, };

export const CanvasPatchOpKindValues = ["upsertElement", "deleteElement", "setMeta"] as const;
export type CanvasPatchOpKind = (typeof CanvasPatchOpKindValues)[number];

export type CanvasPatchEntry = { op: CanvasPatchOpKind, elementId?: string, valueJson?: string, };

export type NoteCanvasPatchRequest = { id: NoteId, ops: Array<CanvasPatchEntry>, origin?: string, summary?: string, };

export const BaseColumnKindValues = ["text", "number", "select", "multiSelect", "date", "checkbox", "media", "issueRef", "agentRef", "agentAction", "noteRef", "formula", "rating", "progress", "url", "compare"] as const;
export type BaseColumnKind = (typeof BaseColumnKindValues)[number];

export const BaseViewKindValues = ["table", "board", "gallery", "timeline"] as const;
export type BaseViewKind = (typeof BaseViewKindValues)[number];

/**
 * How tall a table view's rows are; every device showing the view uses the same.
 */
export const BaseRowDensityValues = ["compact", "default", "comfortable"] as const;
/**
 * How tall a table view's rows are; every device showing the view uses the same.
 */
export type BaseRowDensity = (typeof BaseRowDensityValues)[number];

export const BaseSummaryOpValues = ["count", "countEmpty", "countFilled", "percentFilled", "unique", "sum", "avg", "min", "max"] as const;
export type BaseSummaryOp = (typeof BaseSummaryOpValues)[number];

export const BaseFilterOpValues = ["eq", "neq", "contains", "notContains", "startsWith", "gt", "gte", "lt", "lte", "isAnyOf", "isNoneOf", "before", "after", "isBetween", "notEmpty", "empty"] as const;
export type BaseFilterOp = (typeof BaseFilterOpValues)[number];

export const BaseFilterConjunctionValues = ["and", "or"] as const;
export type BaseFilterConjunction = (typeof BaseFilterConjunctionValues)[number];

export type BaseSelectOption = { value: string, label?: string, color?: string, };

export type BaseAgentColumnConfig = { agentId?: string, promptTemplate: string, targetColumnId?: string, spawnIssueRepo?: string, };

export type BaseColumnConstraints = { required?: boolean, unique?: boolean, strictOptions?: boolean, allowCreateOption?: boolean, maxSelected?: number, min?: number, max?: number, precision?: number, minLen?: number, maxLen?: number, pattern?: string, includeTime?: boolean, isRange?: boolean, minDate?: string, maxDate?: string, allowedRepo?: string, allowedNoteTypes?: Array<NoteType>, ratingMax?: number, };

export type BaseColumn = { id: string, name: string, kind: BaseColumnKind, options?: Array<BaseSelectOption>, agentConfig?: BaseAgentColumnConfig, formula?: string, width?: number, isPrimary?: boolean, description?: string, defaultValue?: BaseCellValue, constraints?: BaseColumnConstraints, frozen?: boolean, };

export type BaseCellValue = { "_tag": "text", value: string, } | { "_tag": "number", value: number, } | { "_tag": "bool", value: boolean, } | { "_tag": "strings", items: Array<string>, } | { "_tag": "progress", current: number, total?: number, } | { "_tag": "dateRange", start: string, end?: string, } | { "_tag": "issueRef", issueId: IssueId, } | { "_tag": "noteRef", noteId: NoteId, } | { "_tag": "agentRef", agentId: string, } | { "_tag": "agentRun", status: string, summary?: string, sessionId?: SessionId, spawnedIssueId?: IssueId, updatedAt: number, } | { "_tag": "compare", shots: Array<ComparePair>, };

/**
 * One before/after pair in a `compare` cell, with the same asset and annotation fields as the `compare` doc block:
 * an asset is a note-relative `asset/...` path or an `/api/v1/attachment/...` URL.
 */
export type ComparePair = {
/**
 * The group the pair belongs to, such as a theme or a viewport (浅色, 深色, 窄屏).
 */
label: string, before?: string, after: string, annotations?: Array<MediaAnnotation>, };

export type BaseRow = { id: string, cells: { [key in string]: BaseCellValue }, noteId: NoteId, annotationRef?: BaseAnnotationRef, createdAt: number, updatedAt: number, };

export type BaseFilterRule = { columnId: string, op: BaseFilterOp, value?: string, values?: Array<string>, };

export type BaseFilterGroup = { conjunction: BaseFilterConjunction, rules: Array<BaseFilterRule>, groups?: Array<BaseFilterGroup>, };

export type BaseSortRule = { columnId: string, desc: boolean, };

export type BaseSummaryConfig = { columnId: string, op: BaseSummaryOp, };

export type BaseDecoration = { coverAsset?: string, coverFocalY?: number, icon?: string, accent?: string, subtitle?: string, };

export const BaseGalleryAspectRatioValues = ["2:3", "16:9", "1:1", "auto"] as const;
export type BaseGalleryAspectRatio = (typeof BaseGalleryAspectRatioValues)[number];

export const BaseGalleryFitValues = ["cover", "contain"] as const;
export type BaseGalleryFit = (typeof BaseGalleryFitValues)[number];

export const BaseGalleryCardSizeValues = ["sm", "md", "lg"] as const;
export type BaseGalleryCardSize = (typeof BaseGalleryCardSizeValues)[number];

export type BaseGalleryConfig = { coverColumnId?: string, aspectRatio?: BaseGalleryAspectRatio, fit?: BaseGalleryFit, cardSize?: BaseGalleryCardSize, visibleColumns?: Array<string>, showSubtitle?: boolean, };

export type BaseViewConfig = { id: string, name: string, kind: BaseViewKind, groupBy?: string, hiddenColumns?: Array<string>, columnOrder?: Array<string>, hideEmptyGroups?: boolean, filters?: Array<BaseFilterRule>, filterGroup?: BaseFilterGroup, sorts?: Array<BaseSortRule>, summaries?: Array<BaseSummaryConfig>, gallery?: BaseGalleryConfig, decoration?: BaseDecoration,
/**
 * Table rows' height; absent is `default`.
 */
rowDensity?: BaseRowDensity,
/**
 * Board and gallery cards draw fields with no value too; absent hides them.
 */
showEmptyFields?: boolean, };

export type BaseSheet = { id: string, name: string, columns: Array<BaseColumn>, rows: Array<BaseRow>, views: Array<BaseViewConfig>, decoration?: BaseDecoration, };

export type BaseSheetMeta = { id: string, name: string, rowCount: number, };

/**
 * A tick on a timeline's scale: a short UTC date at `leftPct` of its width.
 */
export type BaseTimelineTick = { key: string, label: string, leftPct: number, };

/**
 * A row's bar on a timeline: its days (a row without a date starts the day it was made) and where it sits.
 */
export type BaseTimelineBar = { rowId: string, startMs: number, endMs: number, leftPct: number, widthPct: number, };

/**
 * A timeline at one scale: the date column it reads, its window, ticks and one bar per row in row order.
 */
export type BaseTimelineSpan = { dateColumnId?: string, minMs: number, maxMs: number, ticks: Array<BaseTimelineTick>, bars: Array<BaseTimelineBar>, };

/**
 * A timeline view's projection at both scales, so switching between them asks nothing of the server.
 */
export type BaseTimeline = { week: BaseTimelineSpan, month: BaseTimelineSpan, };

/**
 * A date cell's days as a date picker reads them: a text range splits at the first `BASE_DATE_RANGE_SEPARATORS` it
 * holds; a side that is not `YYYY-MM-DD` is left out.
 */
export type BaseDateBounds = { isRange: boolean, start?: string, end?: string, };

/**
 * The stars a rating column accepts, `min..=max`.
 */
export type BaseRatingRange = { min: number, max: number, };

/**
 * One lane of a grouped view. A row dropped on the lane takes `cell` in the group column; an `uncategorized` lane
 * (no value) clears that cell instead; a lane with neither (a group column of a kind that cannot be set by
 * dragging) is not a drop target.
 */
export type BaseGroupSnapshot = { key: string,
/**
 * The option's label; empty for the `uncategorized` lane, which the UI words in its own language.
 */
label: string, rowIds: Array<string>, count: number, cell?: BaseCellValue, uncategorized?: boolean, };

export type BaseSummaryResult = { columnId: string, op: BaseSummaryOp, value: string, };

export type BaseViewRequest = { id: NoteId, sheetId?: string, viewId?: string,
/**
 * Keeps the rows whose shown cells contain every word of it, ignoring case; groups and summaries count only them.
 */
query?: string, };

export type BaseViewSnapshot = { noteId: NoteId, sheets: Array<BaseSheetMeta>, activeSheetId: string, activeViewId: string, activeViewKind: BaseViewKind, activeView: BaseViewConfig, views: Array<BaseViewConfig>, decoration?: BaseDecoration,
/**
 * The view's shown columns, hidden ones left out and in the view's order: draw them as they come.
 */
columns: Array<BaseColumn>,
/**
 * The sheet's title column (`primary_column`), which names a row even when the view hides it.
 */
primaryColumnId?: string, rows: Array<BaseRow>,
/**
 * The column the lanes in `groups` are drawn from: the view's `groupBy`, or for a board without one, its first
 * select column, else its first agent column. Absent when the view has no lanes.
 */
groupColumnId?: string, groups: Array<BaseGroupSnapshot>, summaries: Array<BaseSummaryResult>, totalRows: number,
/**
 * Present for a timeline view: its rows laid out on the first date column it shows.
 */
timeline?: BaseTimeline, };

export type BaseUpsertRowRequest = { id: NoteId, sheetId?: string, rowId?: string,
/**
 * Cells to set; the row's other cells stay as they are.
 */
cells: { [key in string]: BaseCellValue },
/**
 * Columns whose cells to remove, leaving them empty; applied after `cells`.
 */
clearCells?: Array<string>, origin?: string, };

export const BaseTemplateKindValues = ["blank", "book_shelf", "game_library", "acceptance", "ui_review", "watchlist"] as const;
export type BaseTemplateKind = (typeof BaseTemplateKindValues)[number];

export const BaseMutateOpValues = ["add", "update", "delete", "reorder", "upsert"] as const;
export type BaseMutateOp = (typeof BaseMutateOpValues)[number];

export type BaseCreateRequest = { title: string, template?: BaseTemplateKind, decoration?: BaseDecoration, sheets?: Array<BaseSheet>, parentId?: NoteId, inTree?: boolean, channel?: string, issue?: string, announce?: boolean, };

export type BaseCreateResult = { note: Note, snapshot: BaseViewSnapshot, };

export type BaseColumnMutateRequest = { id: NoteId, sheetId?: string, op: BaseMutateOp, column?: BaseColumn, columnId?: string, columnIds?: Array<string>, origin?: string, };

export type BaseViewMutateRequest = { id: NoteId, sheetId?: string, op: BaseMutateOp, view?: BaseViewConfig, viewId?: string, sheetDecoration?: BaseDecoration, origin?: string, };

export type BaseRowMutateItem = { rowId?: string, cells: { [key in string]: BaseCellValue }, docBlocks?: Array<DocBlock>, coverAssetPath?: string, coverColumnId?: string, };

export type BaseRowMutateRequest = { id: NoteId, sheetId?: string, op: BaseMutateOp, rows?: Array<BaseRowMutateItem>, rowIds?: Array<string>, origin?: string, };

export type BaseRunAgentColumnRequest = { id: NoteId, sheetId?: string, columnId: string, rowIds?: Array<string>, origin?: string, };

export type BaseRunAgentColumnResult = { noteId: NoteId, sheetId: string, columnId: string, executed: number, updatedRowIds: Array<string>, spawnedIssueIds: Array<string>, };

export const BASE_DATE_RANGE_SEPARATORS = ["->", ".."] as const;
