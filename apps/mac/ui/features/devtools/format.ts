import { t } from "@vibevalley/i18n";
import {
  type DebugResponsiveness,
  type DebugResponsivenessStatus,
  type DebugRouteState,
  type DebugTimelineEvent,
  type DebugTimelineLane,
  DebugTimelineLaneValues,
  type DebugTrajectoryKind,
  type EventTokens,
  SliceKindValues,
  VibeValleyApiError,
} from "@vibevalley/protocol";
import { BizCode } from "@vibevalley/protocol/api";

import type { TagTone } from "../../design/Tag";
import { formatDurationMs as formatDuration } from "../../infra/base/format";
import { encodePrettyJson } from "../../infra/base/json";

export type DevToolsTab = "overview" | "routes" | "timeline" | "trajectory" | "state" | "lab" | "remote";

export type TimelineLaneFilter = "all" | DebugTimelineLane;

export interface TimelineJumpFocus {
  readonly traceId?: string | undefined;
  readonly timestampMs?: number | undefined;
  readonly search?: string | undefined;
  readonly key: number;
}

export interface TrajectoryJumpFocus {
  readonly sessionId?: string | undefined;
  readonly traceId?: string | undefined;
  readonly timestampMs?: number | undefined;
  readonly key: number;
}

export const DEVTOOLS_TABS: readonly DevToolsTab[] = ["overview", "routes", "timeline", "trajectory", "state", "lab", "remote"];

export const TIMELINE_LANES: readonly TimelineLaneFilter[] = ["all", ...DebugTimelineLaneValues];

export const QUICK_ROUTES: readonly string[] = ["/issues", "/chat", "/repos", "/workspace", "/library", "/agents", "/farm", "/settings"];

export const SLICE_NAMES = SliceKindValues;

export const LATENCY_PRESETS_MS: readonly number[] = [0, 300, 1000];

export const DISCONNECT_TOPICS: readonly string[] = ["slice:board", "slice:sessions", "slice:collab", "channel.follow"];

export type RouteStateInfo = DebugRouteState;

export function parseRouteState(raw: DebugRouteState | undefined): RouteStateInfo | undefined {
  if (!raw) return undefined;
  if (
    raw.current === undefined &&
    raw.nativeWorkspace === undefined &&
    raw.panel === undefined &&
    raw.inspectorOpen === undefined &&
    (raw.projects === undefined || raw.projects.length === 0)
  ) {
    return undefined;
  }
  return raw;
}

export function isDisabledError(err: unknown): boolean {
  if (!(err instanceof VibeValleyApiError)) return false;
  return err.bizCode === BizCode.Forbidden || err.bizCode === BizCode.Refused || err.tag === "Forbidden";
}

export function laneLabel(lane: TimelineLaneFilter): string {
  switch (lane) {
    case "all":
      return t("web.devtools.lanes.all");
    case "core_apply":
      return t("web.devtools.lanes.coreApply");
    case "bridge_rpc":
      return t("web.devtools.lanes.bridgeRpc");
    case "oar_wire":
      return t("web.devtools.lanes.oarWire");
    case "gpui_frame":
      return t("web.devtools.lanes.gpuiFrame");
  }
}

export function laneTone(lane: DebugTimelineLane): TagTone {
  switch (lane) {
    case "core_apply":
      return "ok";
    case "bridge_rpc":
      return "info";
    case "oar_wire":
      return "wait";
    case "gpui_frame":
      return "neutral";
  }
}

export function trajectoryKindLabel(kind: DebugTrajectoryKind): string {
  switch (kind) {
    case "issue_session":
      return t("web.devtools.trajectory.kind.issueSession");
    case "workspace_chat":
      return t("web.devtools.trajectory.kind.workspaceChat");
    case "orchestrator":
      return t("web.devtools.trajectory.kind.orchestrator");
  }
}

export function trajectoryKindTone(kind: DebugTrajectoryKind): TagTone {
  switch (kind) {
    case "issue_session":
      return "info";
    case "workspace_chat":
      return "ok";
    case "orchestrator":
      return "wait";
  }
}

export function isSlowEvent(event: DebugTimelineEvent): boolean {
  return event.slow === true || (event.durationUs !== undefined && event.durationUs >= 16_000);
}

export function slowBadgeTone(event: DebugTimelineEvent): TagTone {
  if (event.durationUs !== undefined && event.durationUs >= 50_000) return "bad";
  return "wait";
}

export function totalTokens(tokens: EventTokens): number {
  return tokens.input + tokens.cacheRead + tokens.output + (tokens.cacheWrite ?? 0) + (tokens.reasoning ?? 0);
}

export function formatTokenBreakdown(tokens: EventTokens): readonly string[] {
  const parts: string[] = [`in:${tokens.input}`, `cacheR:${tokens.cacheRead}`];
  if (tokens.cacheWrite !== undefined && tokens.cacheWrite > 0) parts.push(`cacheW:${tokens.cacheWrite}`);
  if (tokens.reasoning !== undefined && tokens.reasoning > 0) parts.push(`reason:${tokens.reasoning}`);
  parts.push(`out:${tokens.output}`);
  if (tokens.contextUsed !== undefined && tokens.contextWindow !== undefined && tokens.contextWindow > 0) {
    const pct = Math.min(100, Math.round((tokens.contextUsed / tokens.contextWindow) * 100));
    parts.push(`ctx:${pct}%`);
  }
  return parts;
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export function formatFrameMs(ms: number | undefined): string {
  if (ms === undefined) return "—";
  return `${ms.toFixed(1)} ms`;
}

export function formatDurationMs(ms: number | undefined): string {
  return formatDuration(ms) ?? "—";
}

export function formatJson(value: unknown): string {
  if (typeof value === "string") return value;
  try {
    return encodePrettyJson(value);
  } catch {
    return String(value);
  }
}

export function formatPerfMs(ms: number | undefined): string {
  if (ms === undefined || !Number.isFinite(ms)) return "0ms";
  return ms >= 100 ? `${Math.round(ms)}ms` : `${ms.toFixed(1)}ms`;
}

export function responsivenessTone(status: DebugResponsivenessStatus): TagTone {
  switch (status) {
    case "stalled":
      return "bad";
    case "degraded":
      return "wait";
    case "healthy":
      return "ok";
  }
}

export function responsivenessLabel(r: DebugResponsiveness): string {
  if (r.status === "stalled") {
    return t("web.devtools.perf.stalledBadge", { n: r.severeFreezeCount200ms });
  }
  if (r.status === "degraded") {
    return t("web.devtools.perf.degradedBadge", { n: r.hitchCount50ms });
  }
  const p95 = r.inputToPaint.p95Ms;
  if (Number.isFinite(p95) && p95 > 0) {
    return `${t("web.devtools.perf.healthyBadge")} · ${formatPerfMs(p95)}`;
  }
  return t("web.devtools.perf.healthyBadge");
}

export function offenderKindLabel(kind: string): string {
  switch (kind) {
    case "input_to_paint":
      return t("web.devtools.perf.kindInput");
    case "main_thread_heartbeat":
      return t("web.devtools.perf.kindHeartbeat");
    case "sync_host_op":
      return t("web.devtools.perf.kindHostOp");
    default:
      return kind;
  }
}
