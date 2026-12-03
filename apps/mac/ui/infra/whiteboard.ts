// Lazy accessor for the native Rust `vibevalley/whiteboard` UI set registered by apps/mac.
// Stock `nsh test` loads only `nsh/base`, where `nativeModule("vibevalley/whiteboard")` throws
// ReferenceError; catching once lets declarative TS wrappers fall back cleanly in tests.
import { nativeModule, type ComponentHostProps, type JSX } from "nsh";

/** One typed whiteboard directory write operation emitted in `VvWhiteboardBatchEvent`. */
export interface VvWhiteboardWrite {
  op: string;
  path: string;
  kind?: string | null;
  value?: string | null;
  from?: string | null;
  mime?: string | null;
  ifRev?: number | null;
}

/** Payload emitted when local whiteboard edits need persistence via `artifact.file.write` or `artifact.collab.import`. */
export interface VvWhiteboardBatchEvent {
  writes: VvWhiteboardWrite[];
  collabUpdateB64: string;
  versionVectorB64: string;
}

/** Payload emitted when the user asks the orchestrator about the current selection. */
export interface VvWhiteboardChatEvent {
  selectedIds: string[];
}

/** Payload emitted (throttled) when the local pointer moves in whiteboard world coordinates. */
export interface VvWhiteboardCursorEvent {
  x: number;
  y: number;
  viewportX: number;
  viewportY: number;
  viewportW: number;
  viewportH: number;
  zoom: number;
}

/** Payload emitted when the user exports the whiteboard (`svg`, `png`, `json`, or `json-canvas`). */
export interface VvWhiteboardExportEvent {
  format: string;
  filename: string;
  mime: string;
  content: string;
}

/** Camera viewport rectangle of a live whiteboard collaborator. */
export interface VvWhiteboardPresenceViewport {
  x: number;
  y: number;
  w: number;
  h: number;
  zoom?: number | null;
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

/** Payload emitted when the whiteboard selection changes. */
export interface VvWhiteboardSelectionEvent {
  ids: string[];
  count: number;
}

/** Payload emitted (throttled) when the local whiteboard camera viewport changes. */
export interface VvWhiteboardViewportEvent {
  x: number;
  y: number;
  w: number;
  h: number;
  zoom: number;
}

/** Interactive native whiteboard canvas with single-pass rendering, dock tools, minimap, and inspector. */
export interface VvWhiteboardProps extends ComponentHostProps {
  boardJson: string;
  presences?: VvWhiteboardPresence[];
  collabUpdateB64?: string;
  seq?: number;
  title?: string;
  readOnly?: boolean;
  locale?: string;
  onBatch?: (event: VvWhiteboardBatchEvent) => void;
  onSelectionChange?: (event: VvWhiteboardSelectionEvent) => void;
  onOpenChat?: (event: VvWhiteboardChatEvent) => void;
  onExport?: (event: VvWhiteboardExportEvent) => void;
  onCursorMove?: (event: VvWhiteboardCursorEvent) => void;
  onViewportChange?: (event: VvWhiteboardViewportEvent) => void;
}

export interface VvWhiteboardModule {
  VvWhiteboard: (props: VvWhiteboardProps) => JSX.Element;
}

let cached: VvWhiteboardModule | null | undefined;

export function whiteboardNative(): VvWhiteboardModule | undefined {
  if (cached !== undefined) return cached ?? undefined;
  try {
    cached = nativeModule<VvWhiteboardModule>("vibevalley/whiteboard");
  } catch {
    cached = null;
  }
  return cached ?? undefined;
}
