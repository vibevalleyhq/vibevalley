import { z } from "zod";

import type {
  ActivitySummary,
  BoardTextToken,
  ChatFeedItem,
  ChatSessionProjection,
  EventTokens,
  Priority,
  RuntimeInfo as ProtocolRuntimeInfo,
  SessionChildStep,
  SessionEvent,
  SessionOpenWorkspaceInput,
  SessionSetConfigInput,
  SessionInteractionRequest,
  SessionPermissionDecision,
  SessionPermissionMode,
  SessionPermissionRequest,
  SessionSwarmMember,
  SessionSwarmMemberState,
  SessionSwarmMessage,
  SessionSwarmOverview,
  SessionSwarmState,
  SessionSwarmThread,
  SessionWatchEvent,
  SessionWorkspace,
  TodoChecklist,
  TodoStep,
  ToolDetails,
} from "@vibevalley/protocol";
import { PriorityValues } from "@vibevalley/protocol";
import { BoardTextToken as BoardTextTokenSchema, jsonString } from "@vibevalley/protocol/schema";

import { api, reasonOf } from "../infra/api";
import { formatTokens } from "../infra/base/format";
import { coreBridge } from "../infra/rich";
import { transport } from "../infra/transport";

export {
  formatTokens,
  type ActivitySummary,
  type BoardTextToken,
  type ChatFeedItem,
  type ChatSessionProjection,
  type EventTokens,
  type SessionChildStep,
  type SessionEvent,
  type SessionInteractionRequest,
  type SessionPermissionDecision,
  type SessionPermissionMode,
  type SessionPermissionRequest,
  type SessionSwarmMember,
  type SessionSwarmMemberState,
  type SessionSwarmMessage,
  type SessionSwarmOverview,
  type SessionSwarmState,
  type SessionSwarmThread,
  type SessionWatchEvent,
  type SessionWorkspace,
  type TodoChecklist,
  type TodoStep,
  type ToolDetails,
};

export interface ComposerFile {
  readonly path: string;
  readonly name: string;
  readonly mime: string;
}

export type ThoughtLevel = "minimal" | "low" | "medium" | "high" | "xhigh" | "max";
export type ChatPhase = "starting" | "ready" | "working" | "waiting" | "error";

export interface RuntimeModelOption {
  readonly id: string;
  readonly label: string;
  readonly effortLevels: readonly ThoughtLevel[];
  readonly defaultEffort?: ThoughtLevel | undefined;
  readonly isDefault?: boolean | undefined;
}

export interface WorkspaceRuntimeOption {
  readonly id: string;
  readonly name: string;
  readonly available: boolean;
  readonly models: readonly RuntimeModelOption[];
  readonly defaultModel?: string | undefined;
  readonly quotaPct?: number | undefined;
  readonly quotaText?: string | undefined;
  readonly supportsSteer: boolean;
  readonly supportsConfig: boolean;
}

const DEFAULT_EFFORTS: readonly ThoughtLevel[] = PriorityValues.filter((p): p is Exclude<Priority, "urgent"> => p !== "urgent").toReversed();
const BoardTokenArraySchema = z.array(BoardTextTokenSchema);

export function asThoughtLevel(value: string | undefined): ThoughtLevel | undefined {
  switch (value) {
    case "minimal":
    case "low":
    case "medium":
    case "high":
    case "xhigh":
    case "max":
      return value;
    default:
      return undefined;
  }
}

export function toWorkspaceRuntime(rt: ProtocolRuntimeInfo): WorkspaceRuntimeOption {
  const refusedEffort = rt.support.refused.effort !== undefined;
  const rawModels = rt.models ?? [];
  const hasPerModelEfforts = rawModels.some((m) => m.effortLevels.some((l) => asThoughtLevel(l) !== undefined));
  const models: RuntimeModelOption[] = rawModels.map((m) => {
    const levels = refusedEffort ? [] : m.effortLevels.map(asThoughtLevel).filter((v): v is ThoughtLevel => v !== undefined);
    const effortLevels: readonly ThoughtLevel[] = levels.length > 0 ? levels : !hasPerModelEfforts && !refusedEffort ? DEFAULT_EFFORTS : [];
    const parsedDefault = asThoughtLevel(m.defaultEffort);
    const defaultEffort = parsedDefault !== undefined && effortLevels.includes(parsedDefault) ? parsedDefault : undefined;
    return {
      id: m.id,
      label: m.name || m.id,
      effortLevels,
      defaultEffort,
      isDefault: m.isDefault,
    };
  });
  const firstWindow = rt.usage?.status === "ok" ? rt.usage.windows[0] : undefined;
  const quotaPct =
    rt.quota?.left !== undefined
      ? Math.max(0, Math.min(100, Math.round(rt.quota.left)))
      : firstWindow !== undefined
        ? Math.max(0, Math.min(100, Math.round(100 - firstWindow.usedPercent)))
        : undefined;
  return {
    id: rt.id,
    name: rt.preset.label || rt.id,
    available: rt.installation.status === "available",
    models,
    defaultModel: rt.settings.defaultModel.trim() || undefined,
    quotaPct,
    quotaText: rt.quota?.text ?? firstWindow?.label,
    supportsSteer: rt.support.steer,
    supportsConfig: rt.support.inSessionConfig ?? true,
  };
}

export function preferredModelFor(rt: WorkspaceRuntimeOption | undefined): RuntimeModelOption | undefined {
  if (!rt) return undefined;
  return rt.models.find((m) => m.id === rt.defaultModel) ?? rt.models.find((m) => m.isDefault === true) ?? rt.models[0];
}

export function defaultThoughtLevelFor(model: RuntimeModelOption | undefined): ThoughtLevel | undefined {
  if (!model || model.effortLevels.length === 0) return undefined;
  if (model.defaultEffort !== undefined && model.effortLevels.includes(model.defaultEffort)) return model.defaultEffort;
  return model.effortLevels[0];
}

export function clampThoughtLevel(model: RuntimeModelOption | undefined, current: ThoughtLevel | undefined): ThoughtLevel | undefined {
  if (!model || model.effortLevels.length === 0) return undefined;
  if (current !== undefined && model.effortLevels.includes(current)) return current;
  return defaultThoughtLevelFor(model);
}

export async function fetchWorkspaceRuntimes(): Promise<readonly WorkspaceRuntimeOption[]> {
  try {
    return (await api.runtime.list()).map(toWorkspaceRuntime);
  } catch {
    return [];
  }
}

type Outcome<T = object> = ({ readonly ok: true } & T) | { readonly ok: false; readonly reason: string };

/** A call's answer, or the reason it was refused or not reached. */
async function outcome<T extends object>(pending: Promise<T>): Promise<Outcome<T>> {
  try {
    return { ok: true, ...(await pending) };
  } catch (e) {
    return { ok: false, reason: reasonOf(e) };
  }
}

const done = (pending: Promise<unknown>): Promise<Outcome> => outcome(pending.then(() => ({})));

export function formatDurationMs(ms: number | undefined): string | undefined {
  if (ms === undefined || !Number.isFinite(ms) || ms < 0) return undefined;
  if (ms < 1_000) return `${Math.round(ms)}ms`;
  if (ms < 60_000) return `${(ms / 1_000).toFixed(1)}s`;
  const totalSeconds = Math.floor(ms / 1_000);
  const minutes = Math.floor(totalSeconds / 60);
  const seconds = totalSeconds % 60;
  return `${minutes}m ${seconds}s`;
}

/** Single-line collapsed preview for thinking traces. */
export function thinkingPreview(text: string, maxChars = 96): string {
  const collapsed = text.replaceAll(/\s+/gu, " ").trim();
  if (collapsed.length === 0) return "";
  if (collapsed.length <= maxChars) return collapsed;
  return `${collapsed.slice(0, Math.max(1, maxChars - 1)).trimEnd()}…`;
}

/** Extracts a scannable headline, formatted input, and output line count for a tool step (matching `vibevalley_core::trajectory::format_tool_details`). */
export interface OpenWorkspaceParams {
  readonly sessionId?: string | undefined;
  readonly cwd?: string | undefined;
  readonly repo?: string | undefined;
  readonly runtime: string;
  readonly model?: string | undefined;
  readonly effort?: ThoughtLevel | undefined;
  readonly permissionMode?: SessionPermissionMode | undefined;
  readonly title?: string | undefined;
}

export async function openWorkspaceSession(params: OpenWorkspaceParams): Promise<Outcome<{ workspace: SessionWorkspace }>> {
  const input: SessionOpenWorkspaceInput = {
    runtime: params.runtime,
    ...(params.cwd ? { cwd: params.cwd } : {}),
    ...(params.sessionId ? { sessionId: params.sessionId } : {}),
    ...(params.repo ? { repo: params.repo } : {}),
    ...(params.model ? { model: params.model } : {}),
    ...(params.effort ? { effort: params.effort } : {}),
    ...(params.permissionMode ? { permissionMode: params.permissionMode } : {}),
    ...(params.title ? { title: params.title } : {}),
  };
  return outcome(api.session.openWorkspace(input).then((workspace) => ({ workspace })));
}

export async function pickWorkspaceFile(): Promise<ComposerFile | undefined> {
  const file = await api.host.pickFile().catch(() => null);
  return file ? { path: file.path, name: file.name, mime: file.type } : undefined;
}

export async function sendWorkspaceMessage(id: string, text: string, contextFiles?: readonly { readonly path: string }[]): Promise<Outcome> {
  const files = contextFiles?.map((f) => ({ path: f.path })) ?? [];
  return done(api.session.send({ id, text, ...(files.length > 0 ? { contextFiles: files } : {}) }));
}

export async function fetchChildTranscript(id: string, conversationId: string, limit = 25): Promise<Outcome<{ steps: SessionChildStep[] }>> {
  return outcome(api.session.childTranscript({ id, conversationId, limit }).then((t) => ({ steps: t.steps })));
}

const BoardTokenArrayJsonSchema = jsonString(BoardTokenArraySchema);

/** Splits swarm board message tokens (`@mention`, `#seq`, `[done]`/`[stall]`) via Rust `VvCore`. */
export function parseBoardTokens(text: string): BoardTextToken[] {
  const json = coreBridge()?.parseBoardTokens?.(text);
  if (json !== undefined) {
    const parsed = BoardTokenArrayJsonSchema.safeParse(json);
    if (parsed.success && parsed.data.length > 0) return parsed.data;
  }
  return [{ kind: "text", value: text }];
}

export async function stopWorkspaceSession(id: string): Promise<Outcome> {
  return done(api.session.stop({ id }));
}

export async function setWorkspaceConfig(
  id: string,
  config: { model?: string; effort?: ThoughtLevel; permissionMode?: SessionPermissionMode },
): Promise<Outcome<{ workspace: SessionWorkspace }>> {
  const input: SessionSetConfigInput = {
    id,
    ...(config.model !== undefined ? { model: config.model } : {}),
    ...(config.effort !== undefined ? { effort: config.effort } : {}),
    ...(config.permissionMode !== undefined ? { permissionMode: config.permissionMode } : {}),
  };
  return outcome(api.session.setConfig(input).then((workspace) => ({ workspace })));
}

export async function respondWorkspaceInteraction(
  id: string,
  requestId: string,
  decision: { kind: "select"; optionId: string } | { kind: "custom"; text: string } | { kind: "cancel" },
): Promise<Outcome> {
  const answer = decision.kind === "select" ? { optionId: decision.optionId } : decision.kind === "custom" ? { text: decision.text } : { cancelled: true };
  return done(api.session.respondInteraction({ id, requestId, ...answer }));
}

export async function respondWorkspacePermission(id: string, requestId: string, decision: SessionPermissionDecision): Promise<Outcome> {
  return done(api.session.respondPermission({ id, requestId, decision }));
}

export function watchWorkspaceSession(id: string, onEvent: (event: SessionWatchEvent) => void, onEnd?: () => void, afterSeq?: number): () => void {
  return transport().subscribe("session.watch", afterSeq !== undefined ? { id, afterSeq } : { id }, onEvent, () => onEnd?.());
}
