import { z } from "zod";

import type {
  ActivityCommandPreview,
  ActivityEditedFile,
  ActivityStep,
  ActivitySummary,
  BoardTextToken,
  ChatFeedItem,
  ChatSessionProjection,
  ChatToolStepProjection,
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
  TodoStepStatus,
  ToolDetails,
} from "@vibevalley/protocol";
import { PriorityValues } from "@vibevalley/protocol";
import { BoardTextToken as BoardTextTokenSchema, jsonString } from "@vibevalley/protocol/schema";

import { api, reasonOf } from "../infra/api";
import { coreBridge } from "../infra/rich";
import {
  computeTelemetry,
  extractToolTarget,
  firstPositiveInt,
  firstStringField,
  formatTokens,
  mergeSteps,
  parseJsonObject,
  visibleChatSteps,
} from "../infra/sessionRuns";
import { transport } from "../infra/transport";

export {
  computeTelemetry,
  extractToolTarget,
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

/** Merges chat transcript events uncapped by `(seq, revision)`, replacing equal revisions. */
export function mergeChatSteps(existing: SessionEvent[], incoming: readonly SessionEvent[]): SessionEvent[] {
  return mergeSteps(existing, incoming, { limit: null, replaceSameRevision: true });
}

function normalizeTodoStatus(raw: unknown): TodoStepStatus | undefined {
  if (typeof raw !== "string") return undefined;
  switch (raw.trim().toLowerCase()) {
    case "done":
    case "completed":
    case "complete":
      return "done";
    case "in_progress":
    case "in-progress":
    case "working":
    case "running":
      return "in_progress";
    case "pending":
    case "todo":
    case "not_started":
      return "pending";
    case "skipped":
    case "cancelled":
    case "canceled":
      return "skipped";
    case "failed":
    case "error":
      return "failed";
    default:
      return undefined;
  }
}

/** Parses `update_steps` / `TodoWrite` / `update_plan` payloads into a structured checklist (matching `vibevalley_core::trajectory::parse_todo_checklist`). */
export function parseTodoChecklist(step: Pick<SessionEvent, "seq" | "type" | "tool" | "input">): TodoChecklist | undefined {
  if (step.type !== "tool/call") return undefined;
  const obj = parseJsonObject(step.input);
  if (obj === undefined) return undefined;
  const toolLower = (step.tool ?? "").toLowerCase();
  const isTodoTool = toolLower.includes("todo") || toolLower.includes("plan") || toolLower.includes("steps");

  const rawCandidates: readonly unknown[] | undefined =
    (Array.isArray(obj.steps) ? obj.steps : undefined) ??
    (isTodoTool && Array.isArray(obj.todos) ? obj.todos : undefined) ??
    (isTodoTool && Array.isArray(obj.plan) ? obj.plan : undefined);
  if (rawCandidates === undefined || rawCandidates.length === 0) return undefined;

  const steps: TodoStep[] = [];
  for (const item of rawCandidates) {
    if (typeof item !== "object" || item === null || Array.isArray(item)) continue;
    const map = Object.fromEntries(Object.entries(item));
    const title = firstStringField(map, ["title", "content", "step", "label"]);
    if (title === undefined) continue;
    const status = normalizeTodoStatus(map.status) ?? "pending";
    steps.push({ title, status });
  }
  if (steps.length === 0) return undefined;

  let doneCount = 0;
  let inProgressCount = 0;
  let failedCount = 0;
  for (const s of steps) {
    if (s.status === "done") doneCount += 1;
    else if (s.status === "in_progress") inProgressCount += 1;
    else if (s.status === "failed") failedCount += 1;
  }
  const activeStep = steps.find((s) => s.status === "in_progress") ?? steps.find((s) => s.status === "pending");
  return activeStep !== undefined
    ? { seq: step.seq, steps, doneCount, inProgressCount, failedCount, totalCount: steps.length, activeStep }
    : { seq: step.seq, steps, doneCount, inProgressCount, failedCount, totalCount: steps.length };
}

function isIntermediateStep(step: SessionEvent): boolean {
  return step.type === "assistant/thinking" || step.type === "tool/call" || step.type === "memory/recalled";
}

function extractCommandText(step: SessionEvent): string | undefined {
  if (step.type !== "tool/call" || step.action !== "run_command") return undefined;
  const obj = parseJsonObject(step.input);
  if (obj !== undefined) {
    const cmd = firstStringField(obj, ["command", "CommandLine", "cmd"]);
    if (cmd !== undefined) return cmd.replaceAll(/\s+/gu, " ").trim();
  }
  const collapsed = step.text.replaceAll(/\s+/gu, " ").trim();
  const fallback = collapsed.startsWith("$") ? collapsed.slice(1).trimStart() : collapsed;
  return fallback.length > 0 ? fallback : undefined;
}

function summarizeActivity(run: readonly ActivityStep[], endTime: number): ActivitySummary {
  let thinkingCount = 0;
  let readCount = 0;
  let searchCount = 0;
  let editCount = 0;
  let commandCount = 0;
  let otherToolCount = 0;
  let runningCount = 0;
  let failedCount = 0;
  const editedOrder: string[] = [];
  const editedByPath = new Map<string, ActivityEditedFile>();
  let latestRunningCmd: ActivityCommandPreview | undefined;
  let latestAnyCmd: ActivityCommandPreview | undefined;

  for (const { step } of run) {
    if (step.type === "assistant/thinking") {
      thinkingCount += 1;
      continue;
    }
    if (step.type !== "tool/call") continue;
    if (step.ok === undefined) runningCount += 1;
    else if (!step.ok) failedCount += 1;

    switch (step.action) {
      case "read_file":
        readCount += 1;
        break;
      case "search":
      case "web":
        searchCount += 1;
        break;
      case "edit_file":
        editCount += 1;
        break;
      case "run_command": {
        commandCount += 1;
        const command = extractCommandText(step);
        if (command !== undefined) {
          const preview: ActivityCommandPreview = {
            seq: step.seq,
            command,
            running: step.ok === undefined,
            failed: step.ok === false,
          };
          if (preview.running) latestRunningCmd = preview;
          latestAnyCmd = preview;
        }
        break;
      }
      case "mcp":
      case "wait":
      case "other":
      case undefined:
        otherToolCount += 1;
        break;
    }

    const target = extractToolTarget(step);
    if (target !== undefined && target.canDiff) {
      const existing = editedByPath.get(target.path);
      if (existing !== undefined) {
        if (target.line !== undefined) existing.line = target.line;
      } else {
        editedOrder.push(target.path);
        editedByPath.set(
          target.path,
          target.line !== undefined ? { path: target.path, line: target.line, canDiff: true } : { path: target.path, canDiff: true },
        );
      }
    }
  }

  const first = run[0];
  const last = run.at(-1);
  const startedAt = first !== undefined ? first.step.time : endTime;
  const durationMs = first !== undefined && last !== undefined ? Math.max(0, endTime - startedAt) : 0;
  const editedFiles: ActivityEditedFile[] = [];
  for (const p of editedOrder) {
    const file = editedByPath.get(p);
    if (file !== undefined) editedFiles.push(file);
  }
  const latestCommand = latestRunningCmd ?? latestAnyCmd;
  const base: ActivitySummary = {
    totalSteps: run.length,
    thinkingCount,
    readCount,
    searchCount,
    editCount,
    commandCount,
    otherToolCount,
    totalTools: readCount + searchCount + editCount + commandCount + otherToolCount,
    runningCount,
    failedCount,
    startedAt,
    durationMs,
    editedFiles,
  };
  return latestCommand !== undefined ? { ...base, latestCommand } : base;
}

function groupChatSteps(steps: readonly SessionEvent[]): ChatFeedItem[] {
  const items: ChatFeedItem[] = [];
  let buffer: ActivityStep[] = [];
  let bufferEndIdx: number | undefined;

  const flush = (): void => {
    if (bufferEndIdx === undefined || buffer.length === 0) {
      buffer = [];
      bufferEndIdx = undefined;
      return;
    }
    const idx = bufferEndIdx;
    const first = buffer[0];
    const last = buffer[buffer.length - 1];
    const trailing = idx + 1 === steps.length;
    if (buffer.length === 1) {
      items.push(
        first.durationMs !== undefined
          ? { kind: "step", key: `s:${first.step.seq}`, step: first.step, durationMs: first.durationMs, trailing }
          : { kind: "step", key: `s:${first.step.seq}`, step: first.step, trailing },
      );
    } else {
      const endTime = steps[idx + 1]?.time ?? last.step.time;
      const summary = summarizeActivity(buffer, endTime);
      items.push({ kind: "activity", key: `g:${first.step.seq}`, steps: buffer, summary, trailing });
    }
    buffer = [];
    bufferEndIdx = undefined;
  };

  for (let i = 0; i < steps.length; i++) {
    const step = steps[i];
    const next = steps[i + 1];
    const durationMs = next !== undefined ? Math.max(0, next.time - step.time) : undefined;
    if (isIntermediateStep(step)) {
      buffer.push(durationMs !== undefined ? { step, durationMs } : { step });
      bufferEndIdx = i;
    } else {
      flush();
      items.push(
        durationMs !== undefined
          ? { kind: "step", key: `s:${step.seq}`, step, durationMs, trailing: i + 1 === steps.length }
          : { kind: "step", key: `s:${step.seq}`, step, trailing: i + 1 === steps.length },
      );
    }
  }
  flush();
  return items;
}

/** Projects the full workspace chat state (`visibleSteps`, `feedItems`, `latestTodos`, `telemetry`, `toolEntries`) when no server projection is present. */
export function projectChatSession(steps: readonly SessionEvent[], latestTokens?: EventTokens, defaultWindow = 200_000): ChatSessionProjection | undefined {
  const visibleSteps = visibleChatSteps(steps);
  const feedItems = groupChatSteps(visibleSteps);
  let latestTodos: TodoChecklist | undefined;
  for (let i = visibleSteps.length - 1; i >= 0; i--) {
    const parsed = parseTodoChecklist(visibleSteps[i]);
    if (parsed !== undefined) {
      latestTodos = parsed;
      break;
    }
  }
  const telemetry = computeTelemetry(steps, latestTokens, defaultWindow);
  const toolEntries: ChatToolStepProjection[] = [];
  for (const s of visibleSteps) {
    if (s.type !== "tool/call") continue;
    const target = extractToolTarget(s);
    const details = formatToolDetails(s);
    const todo = parseTodoChecklist(s);
    const entry: ChatToolStepProjection = { seq: s.seq, details };
    if (target !== undefined) entry.target = target;
    if (todo !== undefined) entry.todo = todo;
    toolEntries.push(entry);
  }
  return latestTodos !== undefined ? { visibleSteps, feedItems, latestTodos, telemetry, toolEntries } : { visibleSteps, feedItems, telemetry, toolEntries };
}

/** Compact wall-clock duration label (`320ms`, `4.2s`, `1m 12s`). */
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
export function formatToolDetails(step: SessionEvent): ToolDetails {
  const raw = step.input?.trim() ?? "";
  const obj = parseJsonObject(raw);
  const target = extractToolTarget(step);
  const output = step.output ?? "";
  const outputLines = output.length === 0 ? 0 : output.split("\n").length;

  let formattedInput = obj !== undefined ? JSON.stringify(obj, null, 2) : raw;
  let headline = target?.path ?? (step.text.length > 0 ? step.text : (step.tool ?? ""));

  const todo = parseTodoChecklist(step);
  if (todo !== undefined) {
    headline = todo.activeStep !== undefined ? `${todo.doneCount}/${todo.totalCount} · ${todo.activeStep.title}` : `${todo.doneCount}/${todo.totalCount}`;
  } else if (step.action === "run_command" && obj !== undefined) {
    const cmd = firstStringField(obj, ["command", "CommandLine", "cmd"]);
    if (cmd !== undefined) {
      headline = `$ ${cmd}`;
      const cwd = firstStringField(obj, ["cwd", "Cwd", "workdir", "WorkDir"]);
      formattedInput = cwd !== undefined ? `$ ${cmd}\ncwd: ${cwd}` : `$ ${cmd}`;
    }
  } else if (step.action === "search" && obj !== undefined) {
    const query = firstStringField(obj, ["query", "Query", "pattern", "Pattern"]);
    if (query !== undefined) {
      const inPath = firstStringField(obj, ["path", "SearchPath", "directory", "dir", "Directory"]);
      headline = inPath !== undefined ? `${query} in ${inPath}` : query;
    }
  } else if ((step.action === "read_file" || step.action === "edit_file") && target !== undefined) {
    const startLine = target.line ?? (obj !== undefined ? firstPositiveInt(obj, ["StartLine", "start_line", "line"]) : undefined);
    const endLine = obj !== undefined ? firstPositiveInt(obj, ["EndLine", "end_line"]) : undefined;
    if (startLine !== undefined && endLine !== undefined && endLine > startLine) {
      headline = `${target.path}:${startLine}-${endLine}`;
    } else if (startLine !== undefined) {
      headline = `${target.path}:${startLine}`;
    } else {
      headline = target.path;
    }
  } else if (step.action === "web" && obj !== undefined) {
    const webTarget = firstStringField(obj, ["url", "Url", "query", "Query"]);
    if (webTarget !== undefined) headline = webTarget;
  }

  return { headline, formattedInput, outputLines };
}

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
