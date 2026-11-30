import type { VdpPageMetrics, VdpScreenshotResult, VdpTarget, VdpUiNode } from "@vibevalley/protocol";
// External-process boundary: remote VDP replies come over WebSocket from another process (`host.vdpCall`),
// so decode them with the codecs generated from `crates/protocol/src/vdp.rs`.
import {
  VdpLogEntriesResult as LogEntriesResultSchema,
  VdpLogEventParams as LogEventParamsSchema,
  VdpPageMetrics as PageMetricsSchema,
  VdpScreenshotResult as ScreenshotResultSchema,
  VdpShellStateSummary as ShellStateInfoSchema,
  VdpTargetListResult as TargetListResultSchema,
  VdpUiQueryResult as UiQueryResultSchema,
} from "@vibevalley/protocol/schema";

import type { TagTone } from "../../design/Tag";
import { api, reasonOf } from "../../infra/api";

export interface AttachedRemoteVdp {
  readonly label: string;
  readonly port: number;
  readonly wsUrl: string;
  readonly token: string;
  readonly channel?: string | undefined;
  readonly pid?: number | undefined;
  readonly home?: string | undefined;
}

export type RemoteTarget = VdpTarget;
export type RemoteMetrics = VdpPageMetrics;
export type RemoteScreenshot = VdpScreenshotResult;
export type RemoteUiNode = VdpUiNode;

export { LogEntriesResultSchema, LogEventParamsSchema, PageMetricsSchema, ScreenshotResultSchema, TargetListResultSchema, UiQueryResultSchema };

export interface RemoteLogRow {
  readonly key: string;
  readonly level: string;
  readonly source: string;
  readonly message: string;
  readonly time: number;
}

export function targetTone(kind: string): TagTone {
  switch (kind) {
    case "shell":
      return "ok";
    case "view":
      return "info";
    case "webview":
    case "diorama":
      return "wait";
    default:
      return "neutral";
  }
}

export function logTone(level: string): TagTone {
  const lower = level.toLowerCase();
  if (lower === "error" || lower === "fatal") return "bad";
  if (lower === "warn" || lower === "warning") return "wait";
  if (lower === "info") return "info";
  return "neutral";
}

export function extractShellRoute(state: unknown): string {
  const parsed = ShellStateInfoSchema.safeParse(state);
  if (!parsed.success) return "—";
  return parsed.data.route !== undefined && parsed.data.route.length > 0 ? parsed.data.route : "—";
}

export function extractShellDark(state: unknown): boolean | undefined {
  const parsed = ShellStateInfoSchema.safeParse(state);
  return parsed.success ? parsed.data.theme_dark : undefined;
}

export async function invokeRemoteVdp(
  conn: AttachedRemoteVdp,
  method: string,
  params: unknown = {},
): Promise<{ ok: true; data: unknown } | { ok: false; message: string }> {
  try {
    const data = await api.host.vdpCall({
      wsUrl: conn.wsUrl,
      port: conn.port,
      token: conn.token,
      method,
      params,
    });
    return { ok: true, data };
  } catch (err) {
    return { ok: false, message: reasonOf(err) || `VDP ${method} failed` };
  }
}
