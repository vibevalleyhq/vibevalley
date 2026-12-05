import {
  type ActivitySummary,
  type Agent as ProtocolAgent,
  type BoardTextToken,
  type ChatFeedItem,
  type RuntimeInfo as ProtocolRuntimeInfo,
  type SessionChildStep,
  type SessionEvent,
  type SessionOpenWorkspaceInput,
  type SessionSetConfigInput,
  type SessionInteractionRequest,
  type SessionPermissionDecision,
  type SessionPermissionMode,
  type SessionPermissionRequest,
  type SessionSlashCommand,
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
  DEFAULT_EFFORT_LEVELS,
  type EffortLevel,
  EffortLevelValues,
} from "@vibevalley/protocol";

import { api, reasonOf } from "../infra/api";
import { attachmentData } from "../infra/attachment";
import { formatTokens } from "../infra/base/format";
import { coreBridge } from "../infra/rich";
import { transport } from "../infra/transport";
import { reportIgnored } from "../infra/uiLogger";

export {
  formatTokens,
  type ActivitySummary,
  type BoardTextToken,
  type ChatFeedItem,
  type SessionChildStep,
  type SessionEvent,
  type SessionInteractionRequest,
  type SessionPermissionDecision,
  type SessionPermissionMode,
  type SessionPermissionRequest,
  type SessionSlashCommand,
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
};

export interface ComposerFile {
  readonly path: string;
  readonly name: string;
  readonly mime: string;
  /** A pasted image already kept as an attachment: sent as an image, not read from `path`. */
  readonly attachmentId?: string | undefined;
}

/** A cost the server reports in millionths of a US dollar, as dollars: cents for amounts from a dollar up, else four places. */
export function formatUsd(micros: number): string {
  const usd = micros / 1_000_000;
  return usd >= 1 ? `$${usd.toFixed(2)}` : `$${usd.toFixed(4)}`;
}

/** Keeps a pasted image as an attachment the next message sends. */
export async function keepPastedImage(file: File): Promise<Outcome<{ file: ComposerFile }>> {
  return outcome(
    attachmentData(file)
      .then((data) => api.attachment.create({ name: file.name || "paste.png", type: file.type || "image/png", data }))
      // `path` only names the tile (removing it, its key); the image is sent by its attachment id.
      .then((made) => ({ file: { path: `attachment:${made.id}`, name: made.name, mime: made.type, attachmentId: made.id } })),
  );
}

export type ThoughtLevel = EffortLevel;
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

export interface WorkspaceAgentOption {
  /** Profile id when backed by an `Agent` profile, or `runtime:<id>` when synthesized from a bare runtime. */
  readonly id: string;
  readonly profileId?: string | undefined;
  readonly name: string;
  readonly runtime: string;
  readonly runtimeName: string;
  readonly model?: string | undefined;
  readonly effort?: ThoughtLevel | undefined;
  readonly isDefaultRuntime: boolean;
  readonly available: boolean;
}

export interface OrchestratorModelItem {
  readonly model: RuntimeModelOption;
  /** Short variant label (e.g. `Neon`, `Carbon`, `Argon`) extracted from `Orchestrator (Neon)`. */
  readonly variantLabel: string;
}

export interface GroupedRuntimeModels {
  readonly direct: readonly RuntimeModelOption[];
  readonly orchestrators: readonly OrchestratorModelItem[];
}

const ORCHESTRATOR_LABEL_RE = /^orchestrator\s*\(([^)]+)\)\s*$/iu;

export function groupRuntimeModels(models: readonly RuntimeModelOption[]): GroupedRuntimeModels {
  const direct: RuntimeModelOption[] = [];
  const orchestrators: OrchestratorModelItem[] = [];
  for (const m of models) {
    const match = ORCHESTRATOR_LABEL_RE.exec(m.label.trim());
    if (match?.[1]) {
      orchestrators.push({ model: m, variantLabel: match[1].trim() });
    } else if (m.id.toLowerCase().includes("orchestrator")) {
      orchestrators.push({ model: m, variantLabel: m.label });
    } else {
      direct.push(m);
    }
  }
  return { direct, orchestrators };
}

function toWorkspaceAgents(agents: readonly ProtocolAgent[], runtimes: readonly WorkspaceRuntimeOption[]): readonly WorkspaceAgentOption[] {
  const rtById = new Map(runtimes.map((r) => [r.id, r]));
  const items: WorkspaceAgentOption[] = [];
  for (const a of agents) {
    if (!a.enabled || a.mode === "external" || a.role === "orchestrator") continue;
    const bareRt = a.runtime.startsWith("acp:") ? a.runtime.slice(4) : a.runtime;
    const rt = rtById.get(bareRt) ?? rtById.get(a.runtime);
    items.push({
      id: a.id,
      profileId: a.id,
      name: a.name || rt?.name || bareRt,
      runtime: rt?.id ?? bareRt,
      runtimeName: rt?.name ?? bareRt,
      model: a.model.trim() || undefined,
      effort: asThoughtLevel(a.effort),
      isDefaultRuntime: a.defaultRuntime !== undefined && a.defaultRuntime !== "",
      available: rt?.available ?? false,
    });
  }
  if (items.length === 0) {
    for (const rt of runtimes) {
      items.push({
        id: `runtime-${rt.id}`,
        profileId: undefined,
        name: rt.name,
        runtime: rt.id,
        runtimeName: rt.name,
        model: rt.defaultModel,
        effort: undefined,
        isDefaultRuntime: true,
        available: rt.available,
      });
    }
  }
  return items.toSorted((a, b) => {
    if (a.available !== b.available) return a.available ? -1 : 1;
    if (a.isDefaultRuntime !== b.isDefaultRuntime) return a.isDefaultRuntime ? -1 : 1;
    return a.name.localeCompare(b.name);
  });
}

export async function fetchWorkspaceAgents(runtimes: readonly WorkspaceRuntimeOption[]): Promise<readonly WorkspaceAgentOption[]> {
  try {
    const list = await api.agent.list();
    return toWorkspaceAgents(list, runtimes);
  } catch (err) {
    reportIgnored("chatSession.fetchWorkspaceAgents", err);
    return toWorkspaceAgents([], runtimes);
  }
}

export function asThoughtLevel(value: string | undefined): ThoughtLevel | undefined {
  return EffortLevelValues.find((level) => level === value);
}

export function toWorkspaceRuntime(rt: ProtocolRuntimeInfo): WorkspaceRuntimeOption {
  const refusedEffort = rt.support.refused.effort !== undefined;
  const rawModels = rt.models ?? [];
  const hasPerModelEfforts = rawModels.some((m) => m.effortLevels.some((l) => asThoughtLevel(l) !== undefined));
  const models: RuntimeModelOption[] = rawModels.map((m) => {
    const levels = refusedEffort ? [] : m.effortLevels.map(asThoughtLevel).filter((v): v is ThoughtLevel => v !== undefined);
    const effortLevels: readonly ThoughtLevel[] = levels.length > 0 ? levels : !hasPerModelEfforts && !refusedEffort ? DEFAULT_EFFORT_LEVELS : [];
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
  // The server works out what is left (`quota_of`); the page only rounds it for the chip.
  const quotaPct = rt.quota?.left !== undefined ? Math.max(0, Math.min(100, Math.round(rt.quota.left))) : undefined;
  return {
    id: rt.id,
    name: rt.preset.label || rt.id,
    available: rt.installation.status === "available",
    models,
    defaultModel: rt.settings.defaultModel.trim() || undefined,
    quotaPct,
    quotaText: rt.quota?.text || undefined,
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

/** The engines the pane can open, or why they could not be read (the pane says so and asks again). */
export async function fetchWorkspaceRuntimes(): Promise<Outcome<{ runtimes: readonly WorkspaceRuntimeOption[] }>> {
  return outcome(api.runtime.list().then((list) => ({ runtimes: list.map(toWorkspaceRuntime) })));
}

/** Explicitly probes a single runtime (e.g. ACP runtimes whose models are skipped on background boot). */
export async function refreshWorkspaceRuntime(id: string): Promise<Outcome<{ runtime: WorkspaceRuntimeOption }>> {
  return outcome(api.runtime.refresh({ id }).then((rt) => ({ runtime: toWorkspaceRuntime(rt) })));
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

export { formatDurationMs, formatHumanDuration } from "../infra/base/format";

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
  readonly profile?: string | undefined;
  readonly model?: string | undefined;
  readonly effort?: ThoughtLevel | undefined;
  readonly permissionMode?: SessionPermissionMode | undefined;
  readonly title?: string | undefined;
}

export async function openWorkspaceSession(params: OpenWorkspaceParams): Promise<Outcome<{ workspace: SessionWorkspace }>> {
  const input: SessionOpenWorkspaceInput = {
    runtime: params.runtime,
    ...(params.profile ? { profile: params.profile } : {}),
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
  const file = await api.host.pickFile().catch((err) => {
    reportIgnored("chatSession.pickFile", err);
    return null;
  });
  return file ? { path: file.path, name: file.name, mime: file.type } : undefined;
}

/** `sendKey` comes back on the recorded `user/message`, so the pane knows its own echo. */
export async function sendWorkspaceMessage(
  id: string,
  text: string,
  sendKey: string,
  contextFiles?: readonly { readonly path: string }[],
  attachments?: readonly string[],
): Promise<Outcome> {
  const files = contextFiles?.map((f) => ({ path: f.path })) ?? [];
  const kept = attachments ?? [];
  return done(
    api.session.send({ id, text, sendKey, ...(files.length > 0 ? { contextFiles: files } : {}), ...(kept.length > 0 ? { attachments: [...kept] } : {}) }),
  );
}

export async function fetchChildTranscript(id: string, conversationId: string, limit = 25): Promise<Outcome<{ steps: SessionChildStep[] }>> {
  return outcome(api.session.childTranscript({ id, conversationId, limit }).then((t) => ({ steps: t.steps })));
}

/** Splits swarm board message tokens (`@mention`, `#seq`, `[done]`/`[stall]`) via Rust `VvCore`. */
export function parseBoardTokens(text: string): BoardTextToken[] {
  const tokens = coreBridge()?.parseBoardTokens?.(text);
  return tokens !== undefined && tokens.length > 0 ? tokens : [{ kind: "text", value: text }];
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

/** How the user answered a question card. */
export type InteractionAnswer =
  | { kind: "select"; optionId: string }
  | { kind: "selectMany"; optionIds: readonly string[] }
  | { kind: "custom"; text: string }
  | { kind: "cancel" };

function interactionInput(decision: InteractionAnswer) {
  switch (decision.kind) {
    case "select":
      return { optionId: decision.optionId };
    case "selectMany":
      return { optionIds: [...decision.optionIds] };
    case "custom":
      return { text: decision.text };
    case "cancel":
      return { cancelled: true };
  }
}

export async function respondWorkspaceInteraction(id: string, requestId: string, decision: InteractionAnswer): Promise<Outcome> {
  return done(api.session.respondInteraction({ id, requestId, ...interactionInput(decision) }));
}

/** `message` goes back to the agent with a denial (a plan's "keep planning" words). */
export async function respondWorkspacePermission(id: string, requestId: string, decision: SessionPermissionDecision, message?: string): Promise<Outcome> {
  return done(api.session.respondPermission({ id, requestId, decision, ...(message !== undefined && message.length > 0 ? { message } : {}) }));
}

/** Ends a session's agent; its conversation stays readable (`/clear` leaves it for a new one). */
export async function closeWorkspaceSession(id: string): Promise<Outcome> {
  return done(api.session.closeWorkspace({ id }));
}

/** Summarizes the conversation to free context (`/compact`). */
export async function compactWorkspaceSession(id: string): Promise<Outcome> {
  return done(api.session.compact({ id }));
}

export function watchWorkspaceSession(id: string, onEvent: (event: SessionWatchEvent) => void, onEnd?: () => void, afterSeq?: number): () => void {
  return transport().subscribe("session.watch", afterSeq !== undefined ? { id, afterSeq } : { id }, onEvent, () => onEnd?.());
}
