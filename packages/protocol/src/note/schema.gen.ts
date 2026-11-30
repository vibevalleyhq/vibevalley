// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import { IssueId, NoteId, SessionId, SuggestionId } from "../common/schema.gen";
import * as T from "./shapes.gen";

export const NoteType = z.enum(T.NoteTypeValues) satisfies Codec<T.NoteType>;
export const NoteFileEncoding = z.enum(T.NoteFileEncodingValues) satisfies Codec<T.NoteFileEncoding>;
export const NotePdfPreset = z.enum(T.NotePdfPresetValues) satisfies Codec<T.NotePdfPreset>;
export const SuggestionStatus = z.enum(T.SuggestionStatusValues) satisfies Codec<T.SuggestionStatus>;
export const SuggestionEventKind = z.enum(T.SuggestionEventKindValues) satisfies Codec<T.SuggestionEventKind>;
export const NotePresenceKind = z.enum(T.NotePresenceKindValues) satisfies Codec<T.NotePresenceKind>;
export const EntityKind = z.enum(T.EntityKindValues) satisfies Codec<T.EntityKind>;
export const RelationKind = z.enum(T.RelationKindValues) satisfies Codec<T.RelationKind>;
export const LinkOrigin = z.enum(T.LinkOriginValues) satisfies Codec<T.LinkOrigin>;
export const MediaAnnotationKind = z.enum(T.MediaAnnotationKindValues) satisfies Codec<T.MediaAnnotationKind>;
export const MediaAnnotationSeverity = z.enum(T.MediaAnnotationSeverityValues) satisfies Codec<T.MediaAnnotationSeverity>;
export const MediaAnnotationStatus = z.enum(T.MediaAnnotationStatusValues) satisfies Codec<T.MediaAnnotationStatus>;
export const MediaAnnotationSide = z.enum(T.MediaAnnotationSideValues) satisfies Codec<T.MediaAnnotationSide>;
export const ReviewSyncDirection = z.enum(T.ReviewSyncDirectionValues) satisfies Codec<T.ReviewSyncDirection>;
export const EmbedKind = z.enum(T.EmbedKindValues) satisfies Codec<T.EmbedKind>;
export const EmbedDisplayMode = z.enum(T.EmbedDisplayModeValues) satisfies Codec<T.EmbedDisplayMode>;
export const BaseColumnKind = z.enum(T.BaseColumnKindValues) satisfies Codec<T.BaseColumnKind>;
export const BaseViewKind = z.enum(T.BaseViewKindValues) satisfies Codec<T.BaseViewKind>;
export const BaseSummaryOp = z.enum(T.BaseSummaryOpValues) satisfies Codec<T.BaseSummaryOp>;
export const BaseFilterOp = z.enum(T.BaseFilterOpValues) satisfies Codec<T.BaseFilterOp>;
export const BaseFilterConjunction = z.enum(T.BaseFilterConjunctionValues) satisfies Codec<T.BaseFilterConjunction>;
export const BaseGalleryAspectRatio = z.enum(T.BaseGalleryAspectRatioValues) satisfies Codec<T.BaseGalleryAspectRatio>;
export const BaseGalleryFit = z.enum(T.BaseGalleryFitValues) satisfies Codec<T.BaseGalleryFit>;
export const BaseGalleryCardSize = z.enum(T.BaseGalleryCardSizeValues) satisfies Codec<T.BaseGalleryCardSize>;
export const BaseTemplateKind = z.enum(T.BaseTemplateKindValues) satisfies Codec<T.BaseTemplateKind>;
export const BaseMutateOp = z.enum(T.BaseMutateOpValues) satisfies Codec<T.BaseMutateOp>;

export const NoteTypeSpec = z.object({
  noteType: NoteType,
  slug: z.string(),
  entryPath: z.string(),
  entryMime: z.string(),
  defaultDirs: z.array(z.string()),
  exportSuffix: z.string(),
}) satisfies Codec<T.NoteTypeSpec>;

export const NoteCard = z.object({
  id: NoteId,
  title: z.string(),
  noteType: NoteType,
  version: z.number(),
  note: z.string(),
}) satisfies Codec<T.NoteCard>;

export const NoteVersion = z.object({
  version: z.number(),
  size: z.number(),
  note: z.string(),
  by: z.string(),
  byName: z.string(),
  at: z.number(),
}) satisfies Codec<T.NoteVersion>;

export const NoteCover = z.object({
  path: z.string(),
  url: z.string(),
  mime: z.string(),
  seq: z.number(),
  width: z.exactOptional(z.number()),
  height: z.exactOptional(z.number()),
  assetPath: z.exactOptional(z.string()),
  focalY: z.exactOptional(z.number()),
  source: z.exactOptional(z.string()),
  prompt: z.exactOptional(z.string()),
  updatedAt: z.number(),
}) satisfies Codec<T.NoteCover>;

export const NoteCoverSetRequest = z.object({
  id: NoteId,
  seq: z.exactOptional(z.number()),
  mime: z.exactOptional(z.string()),
  data: z.exactOptional(z.string()),
  width: z.exactOptional(z.number()),
  height: z.exactOptional(z.number()),
  assetPath: z.exactOptional(z.string()),
  focalY: z.exactOptional(z.number()),
  source: z.exactOptional(z.string()),
  prompt: z.exactOptional(z.string()),
  clear: z.exactOptional(z.boolean()),
}) satisfies Codec<T.NoteCoverSetRequest>;

export const NoteAssetImportRequest = z.object({
  id: NoteId,
  sourcePath: z.exactOptional(z.string()),
  attachmentId: z.exactOptional(z.string()),
  mediaJobId: z.exactOptional(z.string()),
  url: z.exactOptional(z.string()),
  targetPath: z.exactOptional(z.string()),
  appendMediaBlock: z.exactOptional(z.boolean()),
  afterBlockId: z.exactOptional(z.string()),
  setAsCover: z.exactOptional(z.boolean()),
  focalY: z.exactOptional(z.number()),
  source: z.exactOptional(z.string()),
  prompt: z.exactOptional(z.string()),
  caption: z.exactOptional(z.string()),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteAssetImportRequest>;

export const NoteExportPdfRequest = z.object({
  id: NoteId,
  version: z.exactOptional(z.number()),
  preset: z.exactOptional(NotePdfPreset),
  includeSpeakerNotes: z.exactOptional(z.boolean()),
}) satisfies Codec<T.NoteExportPdfRequest>;

export const NoteExportPdfResult = z.object({
  path: z.string(),
  url: z.string(),
  filename: z.string(),
  bytes: z.number(),
  pageCount: z.number(),
  bookmarkCount: z.number(),
}) satisfies Codec<T.NoteExportPdfResult>;

export const NotePreviewOutlineItem = z.object({
  depth: z.number(),
  text: z.string(),
  kind: z.string(),
  checked: z.exactOptional(z.boolean()),
}) satisfies Codec<T.NotePreviewOutlineItem>;

export const NotePreviewSwatch = z.object({
  name: z.string(),
  light: z.string(),
  dark: z.exactOptional(z.string()),
}) satisfies Codec<T.NotePreviewSwatch>;

export const NotePreviewKpi = z.object({
  label: z.string(),
  value: z.string(),
}) satisfies Codec<T.NotePreviewKpi>;

export const NotePreviewMinimapShape = z.object({
  x: z.number(),
  y: z.number(),
  w: z.number(),
  h: z.number(),
  kind: z.string(),
  label: z.exactOptional(z.string()),
}) satisfies Codec<T.NotePreviewMinimapShape>;

export const NoteFileMeta = z.object({
  path: z.string(),
  mime: z.string(),
  size: z.number(),
  hash: z.string(),
  updatedAt: z.number(),
}) satisfies Codec<T.NoteFileMeta>;

export const NoteFileListRequest = z.object({
  id: NoteId,
  prefix: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteFileListRequest>;

export const NoteFileListResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  files: z.array(NoteFileMeta),
}) satisfies Codec<T.NoteFileListResult>;

export const NoteFileGetRequest = z.object({
  id: NoteId,
  path: z.string(),
  version: z.exactOptional(z.number()),
}) satisfies Codec<T.NoteFileGetRequest>;

export const NoteFileContent = z.object({
  noteId: NoteId,
  path: z.string(),
  mime: z.string(),
  encoding: NoteFileEncoding,
  content: z.string(),
  size: z.number(),
  hash: z.string(),
  updatedAt: z.number(),
}) satisfies Codec<T.NoteFileContent>;

export const NoteFileWriteItem = z.object({
  path: z.string(),
  content: z.string(),
  encoding: z.exactOptional(NoteFileEncoding),
  mime: z.exactOptional(z.string()),
  expectedHash: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteFileWriteItem>;

export const NoteFileWriteRequest = z.object({
  id: NoteId,
  files: z.array(NoteFileWriteItem),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
  announce: z.exactOptional(z.boolean()),
}) satisfies Codec<T.NoteFileWriteRequest>;

export const NoteFileDeleteRequest = z.object({
  id: NoteId,
  path: z.string(),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteFileDeleteRequest>;

export const NoteFileDeleteResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  path: z.string(),
  frontiers: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteFileDeleteResult>;

export const NoteTypeInfo = z.object({
  type: NoteType,
  title: z.string(),
  summary: z.string(),
  entry: z.string(),
  references: z.array(z.string()),
}) satisfies Codec<T.NoteTypeInfo>;

export const NoteTypeReadRequest = z.object({
  type: NoteType,
  reference: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteTypeReadRequest>;

export const NoteTypeGuide = z.object({
  type: NoteType,
  title: z.string(),
  reference: z.string().nullable(),
  content: z.string(),
  references: z.array(z.string()),
}) satisfies Codec<T.NoteTypeGuide>;

export const NoteViewContext = z.object({
  noteId: NoteId,
  noteType: NoteType,
  title: z.string(),
  seq: z.exactOptional(z.number()),
  version: z.exactOptional(z.number()),
  activePath: z.exactOptional(z.string()),
  slideId: z.exactOptional(z.string()),
  slideIndex: z.exactOptional(z.number()),
  time: z.exactOptional(z.number()),
  activeArtboard: z.exactOptional(z.string()),
  activeDataset: z.exactOptional(z.string()),
  activeTab: z.exactOptional(z.string()),
  selectedIds: z.exactOptional(z.array(z.string())),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteViewContext>;

export const NoteRequest = z.object({
  title: z.string(),
  noteType: NoteType,
  parentId: z.exactOptional(NoteId),
  sortOrder: z.exactOptional(z.number()),
  inTree: z.exactOptional(z.boolean()),
  content: z.exactOptional(z.string()),
  files: z.exactOptional(z.array(NoteFileWriteItem)),
  announce: z.exactOptional(z.boolean()),
  note: z.exactOptional(z.string()),
  channel: z.exactOptional(z.string()),
  issue: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteRequest>;

export const NoteVersionRequest = z.object({
  id: NoteId,
  content: z.exactOptional(z.string()),
  note: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteVersionRequest>;

export const NoteUpdateRequest = z.object({
  id: NoteId,
  title: z.exactOptional(z.string()),
  parentId: z.exactOptional(z.string()),
  sortOrder: z.exactOptional(z.number()),
  inTree: z.exactOptional(z.boolean()),
  issue: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteUpdateRequest>;

export const NoteListRequest = z.object({
  channel: z.exactOptional(z.string()),
  issue: z.exactOptional(z.string()),
  noteType: z.exactOptional(NoteType),
  parentId: z.exactOptional(NoteId),
}) satisfies Codec<T.NoteListRequest>;

export const NoteReadRequest = z.object({
  id: NoteId,
  version: z.exactOptional(z.number()),
}) satisfies Codec<T.NoteReadRequest>;

export const NoteContent = z.object({
  version: z.number(),
  content: z.string(),
}) satisfies Codec<T.NoteContent>;

export const NoteGetInput = z.object({
  id: NoteId,
}) satisfies Codec<T.NoteGetInput>;

export const NoteDeleteInput = z.object({
  id: NoteId,
}) satisfies Codec<T.NoteDeleteInput>;

export const NoteFollowPayload = z.object({
  id: NoteId,
  after: z.number(),
}) satisfies Codec<T.NoteFollowPayload>;

export const SuggestionChange = z.object({
  content: z.exactOptional(z.string()),
  patch: z.exactOptional(z.string()),
  target: z.exactOptional(z.string()),
  delete: z.exactOptional(z.boolean()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.SuggestionChange>;

export const Suggestion = z.object({
  id: SuggestionId,
  noteId: NoteId,
  path: z.string(),
  author: z.string(),
  baseRev: z.number(),
  baseHash: z.exactOptional(z.string()),
  change: SuggestionChange,
  status: SuggestionStatus,
  createdAt: z.number(),
  resolvedAt: z.exactOptional(z.number()),
  resolvedBy: z.exactOptional(z.string()),
  cursorStart: z.exactOptional(z.string()),
  cursorEnd: z.exactOptional(z.string()),
  startOffset: z.exactOptional(z.number()),
  endOffset: z.exactOptional(z.number()),
}) satisfies Codec<T.Suggestion>;

export const SuggestionCreate = z.object({
  path: z.string(),
  baseRev: z.number(),
  baseHash: z.exactOptional(z.string()),
  change: SuggestionChange,
  cursorStart: z.exactOptional(z.string()),
  cursorEnd: z.exactOptional(z.string()),
  startOffset: z.exactOptional(z.number()),
  endOffset: z.exactOptional(z.number()),
}) satisfies Codec<T.SuggestionCreate>;

export const SuggestionEvent = z.object({
  _tag: SuggestionEventKind,
  suggestions: z.array(Suggestion),
}) satisfies Codec<T.SuggestionEvent>;

export const NoteSuggestionListInput = z.object({
  id: NoteId,
}) satisfies Codec<T.NoteSuggestionListInput>;

export const NoteSuggestionCreateInput = z.object({
  id: NoteId,
  path: z.string(),
  baseRev: z.number(),
  baseHash: z.exactOptional(z.string()),
  change: SuggestionChange,
  cursorStart: z.exactOptional(z.string()),
  cursorEnd: z.exactOptional(z.string()),
  startOffset: z.exactOptional(z.number()),
  endOffset: z.exactOptional(z.number()),
}) satisfies Codec<T.NoteSuggestionCreateInput>;

export const NoteSuggestionAcceptInput = z.object({
  id: NoteId,
  suggestion: SuggestionId,
}) satisfies Codec<T.NoteSuggestionAcceptInput>;

export const NoteSuggestionFollowPayload = z.object({
  id: NoteId,
}) satisfies Codec<T.NoteSuggestionFollowPayload>;

export const ViewportRect = z.object({
  x: z.number(),
  y: z.number(),
  w: z.number(),
  h: z.number(),
  zoom: z.exactOptional(z.number()),
}) satisfies Codec<T.ViewportRect>;

export const NotePresence = z.object({
  id: z.string(),
  name: z.string(),
  color: z.exactOptional(z.string()),
  avatar: z.exactOptional(z.string()),
  kind: NotePresenceKind,
  x: z.exactOptional(z.number()),
  y: z.exactOptional(z.number()),
  w: z.exactOptional(z.number()),
  h: z.exactOptional(z.number()),
  status: z.exactOptional(z.string()),
  nodeId: z.exactOptional(z.string()),
  offset: z.exactOptional(z.number()),
  endOffset: z.exactOptional(z.number()),
  selector: z.exactOptional(z.string()),
  path: z.exactOptional(z.string()),
  viewport: z.exactOptional(ViewportRect),
  sessionId: z.exactOptional(SessionId),
  updatedAt: z.number(),
}) satisfies Codec<T.NotePresence>;

export const NotePresenceUpdateRequest = z.object({
  id: NoteId,
  presence: z.exactOptional(NotePresence),
  peerId: z.exactOptional(z.string()),
}) satisfies Codec<T.NotePresenceUpdateRequest>;

export const NotePresenceFollowRequest = z.object({
  id: NoteId,
}) satisfies Codec<T.NotePresenceFollowRequest>;

export const NoteHistoryEntry = z.object({
  frontiers: z.string(),
  author: z.string(),
  agent: z.exactOptional(z.string()),
  sessionId: z.exactOptional(SessionId),
  turn: z.exactOptional(z.number()),
  origin: z.string(),
  summary: z.exactOptional(z.string()),
  at: z.number(),
}) satisfies Codec<T.NoteHistoryEntry>;

export const NoteHistoryListRequest = z.object({
  id: NoteId,
  limit: z.exactOptional(z.number()),
}) satisfies Codec<T.NoteHistoryListRequest>;

export const NoteHistoryPreviewRequest = z.object({
  id: NoteId,
  frontiers: z.string(),
}) satisfies Codec<T.NoteHistoryPreviewRequest>;

export const NoteHistoryPreviewResult = z.object({
  noteId: NoteId,
  noteType: NoteType,
  frontiers: z.string(),
  entry: z.exactOptional(NoteHistoryEntry),
  files: z.array(NoteFileContent),
}) satisfies Codec<T.NoteHistoryPreviewResult>;

export const NoteHistoryRestoreRequest = z.object({
  id: NoteId,
  frontiers: z.string(),
  note: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteHistoryRestoreRequest>;

export const NoteHistoryForkRequest = z.object({
  id: NoteId,
  frontiers: z.string(),
  title: z.exactOptional(z.string()),
  channel: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteHistoryForkRequest>;

export const NoteHistoryUndoOriginRequest = z.object({
  id: NoteId,
  origin: z.string(),
}) satisfies Codec<T.NoteHistoryUndoOriginRequest>;

export const NoteHistoryCompactRequest = z.object({
  id: NoteId,
}) satisfies Codec<T.NoteHistoryCompactRequest>;

export const NoteCollabExportRequest = z.object({
  id: NoteId,
  versionVector: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteCollabExportRequest>;

export const NoteCollabExportResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  versionVector: z.string(),
  frontiers: z.string(),
  snapshot: z.boolean(),
  update: z.string(),
}) satisfies Codec<T.NoteCollabExportResult>;

export const NoteCollabImportRequest = z.object({
  id: NoteId,
  update: z.string(),
  clientVersionVector: z.exactOptional(z.string()),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteCollabImportRequest>;

export const NoteCollabImportResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  versionVector: z.string(),
  frontiers: z.string(),
  files: z.array(NoteFileMeta),
  deleted: z.array(z.string()),
  serverUpdate: z.exactOptional(z.string()),
  serverSnapshot: z.exactOptional(z.boolean()),
}) satisfies Codec<T.NoteCollabImportResult>;

export const NoteLinkRef = z.object({
  kind: EntityKind,
  id: z.string(),
  relation: RelationKind,
  title: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteLinkRef>;

export const NoteTreeMoveRequest = z.object({
  id: NoteId,
  parentId: z.exactOptional(NoteId),
  sortOrder: z.number(),
}) satisfies Codec<T.NoteTreeMoveRequest>;

export const EntityLink = z.object({
  id: z.string(),
  sourceKind: EntityKind,
  sourceId: z.string(),
  kind: RelationKind,
  targetKind: EntityKind,
  targetId: z.string(),
  origin: LinkOrigin,
  reason: z.exactOptional(z.string()),
  createdBy: z.string(),
  title: z.exactOptional(z.string()),
  noteType: z.exactOptional(NoteType),
  createdAt: z.number(),
}) satisfies Codec<T.EntityLink>;

export const EntityLinkListRequest = z.object({
  entityKind: EntityKind,
  entityId: z.string(),
  kind: z.exactOptional(RelationKind),
  origin: z.exactOptional(LinkOrigin),
}) satisfies Codec<T.EntityLinkListRequest>;

export const EntityLinkListResult = z.object({
  outgoing: z.array(EntityLink),
  backlinks: z.array(EntityLink),
}) satisfies Codec<T.EntityLinkListResult>;

export const MediaAnnotationRect = z.object({
  x: z.number(),
  y: z.number(),
  w: z.number(),
  h: z.number(),
}) satisfies Codec<T.MediaAnnotationRect>;

export const MediaAnnotationPoint = z.object({
  x: z.number(),
  y: z.number(),
}) satisfies Codec<T.MediaAnnotationPoint>;

export const MediaAnnotation = z.object({
  id: z.string(),
  number: z.number(),
  kind: z.exactOptional(MediaAnnotationKind),
  rect: MediaAnnotationRect,
  to: z.exactOptional(MediaAnnotationPoint),
  side: z.exactOptional(MediaAnnotationSide),
  severity: MediaAnnotationSeverity,
  title: z.string(),
  body: z.exactOptional(z.string()),
  status: MediaAnnotationStatus,
  issueId: z.exactOptional(IssueId),
  baseRowId: z.exactOptional(z.string()),
  author: z.exactOptional(z.string()),
  createdAt: z.exactOptional(z.number()),
  updatedAt: z.exactOptional(z.number()),
}) satisfies Codec<T.MediaAnnotation>;

export const MediaAnnotationSummary = z.object({
  total: z.number(),
  open: z.number(),
  resolved: z.number(),
  p0: z.number(),
  p1: z.number(),
  p2: z.number(),
  ux: z.number(),
  linkedRows: z.number(),
  linkedIssues: z.number(),
}) satisfies Codec<T.MediaAnnotationSummary>;

export const BaseAnnotationRef = z.object({
  noteId: NoteId,
  blockId: z.string(),
  annotationId: z.string(),
  number: z.exactOptional(z.number()),
}) satisfies Codec<T.BaseAnnotationRef>;

export const NoteAnnotationUpsertRequest = z.object({
  id: NoteId,
  blockId: z.exactOptional(z.string()),
  annotation: MediaAnnotation,
  baseNoteId: z.exactOptional(NoteId),
  baseSheetId: z.exactOptional(z.string()),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteAnnotationUpsertRequest>;

export const NoteAnnotationDeleteRequest = z.object({
  id: NoteId,
  blockId: z.exactOptional(z.string()),
  annotationId: z.string(),
  baseNoteId: z.exactOptional(NoteId),
  baseSheetId: z.exactOptional(z.string()),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteAnnotationDeleteRequest>;

export const NoteAnnotationMutationResult = z.object({
  noteId: NoteId,
  blockId: z.exactOptional(z.string()),
  annotations: z.array(MediaAnnotation),
  summary: MediaAnnotationSummary,
  syncedBaseNoteId: z.exactOptional(NoteId),
  syncedBaseRowId: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteAnnotationMutationResult>;

export const NoteReviewSyncRequest = z.object({
  id: NoteId,
  baseNoteId: z.exactOptional(NoteId),
  sheetId: z.exactOptional(z.string()),
  spawnIssueRepo: z.exactOptional(z.string()),
  direction: z.exactOptional(ReviewSyncDirection),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteReviewSyncRequest>;

export const DocKpiItem = z.object({
  label: z.string(),
  value: z.string(),
  delta: z.exactOptional(z.string()),
  tone: z.exactOptional(z.string()),
}) satisfies Codec<T.DocKpiItem>;

export const DocChartSeries = z.object({
  name: z.string(),
  data: z.array(z.number()),
}) satisfies Codec<T.DocChartSeries>;

export const SvgArtifactStep = z.object({
  step: z.number(),
  title: z.string(),
  summary: z.exactOptional(z.string()),
  focusNodes: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.SvgArtifactStep>;

export const SvgNodeAnnotation = z.object({
  nodeId: z.string(),
  title: z.string(),
  detail: z.string(),
  badge: z.exactOptional(z.string()),
  link: z.exactOptional(z.string()),
  statePatchJson: z.exactOptional(z.string()),
}) satisfies Codec<T.SvgNodeAnnotation>;

export const EmbedMeta = z.object({
  provider: EmbedKind,
  canonicalUrl: z.string(),
  embedUrl: z.exactOptional(z.string()),
  title: z.exactOptional(z.string()),
  description: z.exactOptional(z.string()),
  authorName: z.exactOptional(z.string()),
  authorHandle: z.exactOptional(z.string()),
  avatarUrl: z.exactOptional(z.string()),
  siteName: z.exactOptional(z.string()),
  thumbnailUrl: z.exactOptional(z.string()),
  faviconUrl: z.exactOptional(z.string()),
  publishedAt: z.exactOptional(z.string()),
  durationSecs: z.exactOptional(z.number()),
  startSecs: z.exactOptional(z.number()),
  pageNum: z.exactOptional(z.number()),
  bvid: z.exactOptional(z.string()),
  statsLabel: z.exactOptional(z.string()),
}) satisfies Codec<T.EmbedMeta>;

export const NoteEmbedUnfurlRequest = z.object({
  url: z.string(),
}) satisfies Codec<T.NoteEmbedUnfurlRequest>;

export const NoteDocViewRequest = z.object({
  id: NoteId,
}) satisfies Codec<T.NoteDocViewRequest>;

export const BaseSelectOption = z.object({
  value: z.string(),
  label: z.exactOptional(z.string()),
  color: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseSelectOption>;

export const BaseAgentColumnConfig = z.object({
  agentId: z.exactOptional(z.string()),
  promptTemplate: z.string(),
  targetColumnId: z.exactOptional(z.string()),
  spawnIssueRepo: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseAgentColumnConfig>;

export const BaseColumnConstraints = z.object({
  required: z.exactOptional(z.boolean()),
  unique: z.exactOptional(z.boolean()),
  strictOptions: z.exactOptional(z.boolean()),
  allowCreateOption: z.exactOptional(z.boolean()),
  maxSelected: z.exactOptional(z.number()),
  min: z.exactOptional(z.number()),
  max: z.exactOptional(z.number()),
  precision: z.exactOptional(z.number()),
  minLen: z.exactOptional(z.number()),
  maxLen: z.exactOptional(z.number()),
  pattern: z.exactOptional(z.string()),
  includeTime: z.exactOptional(z.boolean()),
  isRange: z.exactOptional(z.boolean()),
  minDate: z.exactOptional(z.string()),
  maxDate: z.exactOptional(z.string()),
  allowedRepo: z.exactOptional(z.string()),
  allowedNoteTypes: z.exactOptional(z.array(NoteType)),
  ratingMax: z.exactOptional(z.number()),
}) satisfies Codec<T.BaseColumnConstraints>;

export const BaseFilterRule = z.object({
  columnId: z.string(),
  op: BaseFilterOp,
  value: z.exactOptional(z.string()),
  values: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.BaseFilterRule>;

export const BaseSortRule = z.object({
  columnId: z.string(),
  desc: z.boolean(),
}) satisfies Codec<T.BaseSortRule>;

export const BaseSummaryConfig = z.object({
  columnId: z.string(),
  op: BaseSummaryOp,
}) satisfies Codec<T.BaseSummaryConfig>;

export const BaseDecoration = z.object({
  coverAsset: z.exactOptional(z.string()),
  coverFocalY: z.exactOptional(z.number()),
  icon: z.exactOptional(z.string()),
  accent: z.exactOptional(z.string()),
  subtitle: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseDecoration>;

export const BaseGalleryConfig = z.object({
  coverColumnId: z.exactOptional(z.string()),
  aspectRatio: z.exactOptional(BaseGalleryAspectRatio),
  fit: z.exactOptional(BaseGalleryFit),
  cardSize: z.exactOptional(BaseGalleryCardSize),
  visibleColumns: z.exactOptional(z.array(z.string())),
  showSubtitle: z.exactOptional(z.boolean()),
}) satisfies Codec<T.BaseGalleryConfig>;

export const BaseSheetMeta = z.object({
  id: z.string(),
  name: z.string(),
  rowCount: z.number(),
}) satisfies Codec<T.BaseSheetMeta>;

export const BaseTimelineTick = z.object({
  key: z.string(),
  label: z.string(),
  leftPct: z.number(),
}) satisfies Codec<T.BaseTimelineTick>;

export const BaseTimelineBar = z.object({
  rowId: z.string(),
  startMs: z.number(),
  endMs: z.number(),
  leftPct: z.number(),
  widthPct: z.number(),
}) satisfies Codec<T.BaseTimelineBar>;

export const BaseTimelineSpan = z.object({
  dateColumnId: z.exactOptional(z.string()),
  minMs: z.number(),
  maxMs: z.number(),
  ticks: z.array(BaseTimelineTick),
  bars: z.array(BaseTimelineBar),
}) satisfies Codec<T.BaseTimelineSpan>;

export const BaseTimeline = z.object({
  week: BaseTimelineSpan,
  month: BaseTimelineSpan,
}) satisfies Codec<T.BaseTimeline>;

export const BaseSummaryResult = z.object({
  columnId: z.string(),
  op: BaseSummaryOp,
  value: z.string(),
}) satisfies Codec<T.BaseSummaryResult>;

export const BaseViewRequest = z.object({
  id: NoteId,
  sheetId: z.exactOptional(z.string()),
  viewId: z.exactOptional(z.string()),
  query: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseViewRequest>;

export const BaseRunAgentColumnRequest = z.object({
  id: NoteId,
  sheetId: z.exactOptional(z.string()),
  columnId: z.string(),
  rowIds: z.exactOptional(z.array(z.string())),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseRunAgentColumnRequest>;

export const BaseRunAgentColumnResult = z.object({
  noteId: NoteId,
  sheetId: z.string(),
  columnId: z.string(),
  executed: z.number(),
  updatedRowIds: z.array(z.string()),
  spawnedIssueIds: z.array(z.string()),
}) satisfies Codec<T.BaseRunAgentColumnResult>;

export const NoteFileWriteResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  files: z.array(NoteFileMeta),
  frontiers: z.exactOptional(z.string()),
  suggestions: z.exactOptional(z.array(Suggestion)),
}) satisfies Codec<T.NoteFileWriteResult>;
