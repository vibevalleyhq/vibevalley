import {
  type Agent,
  DEFAULT_ORCHESTRATOR,
  type Issue,
  type RuntimeCapability,
  type RuntimeInfo,
  type Session,
  type SessionTelemetry,
  type SessionView,
  type Spent,
} from "@vibevalley/protocol";

import { type RunStatusBadge, sessionActivityAt, sessionStatusBadge } from "../../../infra/state/sessionStatus";

export type RunsScope = "all" | "active" | "orchestrator" | "worker";

export const runsScopes: readonly RunsScope[] = ["all", "active", "orchestrator", "worker"];

export type RunsSort = "recent" | "cost" | "errors" | "context";

export const runsSorts: readonly RunsSort[] = ["recent", "cost", "errors", "context"];

export type RunEntry =
  | {
      readonly kind: "orchestrator";
      readonly id: string;
      readonly agent: Agent;
      readonly live?: SessionView | undefined;
      readonly active: boolean;
      readonly ready?: boolean | undefined;
    }
  | {
      readonly kind: "worker";
      readonly id: string;
      readonly session: Session;
      readonly live?: SessionView | undefined;
      readonly issue?: Issue | undefined;
      /** The repository it works in, as the session's policy names it. */
      readonly repo?: string | undefined;
      readonly active: boolean;
    };

export interface BuildRunsInput {
  readonly orchestrators: readonly Agent[];
  readonly sessions: readonly Session[];
  readonly liveSessions: readonly SessionView[];
  readonly issues: readonly Issue[];
  readonly orchestratorReady?: boolean | undefined;
}

export interface RunsFilter {
  readonly scope: RunsScope;
  readonly agentId?: string | undefined;
  readonly issueId?: string | undefined;
  readonly runtimeId?: string | undefined;
  readonly query?: string | undefined;
  readonly sort?: RunsSort | undefined;
}

export interface RunsQueryParams {
  readonly session?: string | undefined;
  readonly agent?: string | undefined;
  readonly issue?: string | undefined;
  readonly runtime?: string | undefined;
  readonly scope?: RunsScope | undefined;
  readonly sort?: RunsSort | undefined;
  readonly q?: string | undefined;
}

function parseRunsScope(value: string | null): RunsScope {
  switch (value) {
    case "all":
    case "active":
    case "orchestrator":
    case "worker":
      return value;
    default:
      return "all";
  }
}

function parseRunsSort(value: string | null): RunsSort {
  switch (value) {
    case "recent":
    case "cost":
    case "errors":
    case "context":
      return value;
    default:
      return "recent";
  }
}

export function runsHref(params: RunsQueryParams = {}, basePath = "/runs"): string {
  const sp = new URLSearchParams();
  if (params.session) sp.set("session", params.session);
  if (params.scope && params.scope !== "all") sp.set("scope", params.scope);
  if (params.agent) sp.set("agent", params.agent);
  if (params.issue) sp.set("issue", params.issue);
  if (params.runtime) sp.set("runtime", params.runtime);
  if (params.sort && params.sort !== "recent") sp.set("sort", params.sort);
  if (params.q && params.q.trim()) sp.set("q", params.q.trim());
  const qs = sp.toString();
  return qs ? `${basePath}?${qs}` : basePath;
}

export function parseRunsSearch(search: string | URLSearchParams): RunsQueryParams {
  const sp = typeof search === "string" ? new URLSearchParams(search) : search;
  const scope = parseRunsScope(sp.get("scope"));
  const sort = parseRunsSort(sp.get("sort"));
  const session = sp.get("session")?.trim() || undefined;
  const agent = sp.get("agent")?.trim() || undefined;
  const issue = sp.get("issue")?.trim() || undefined;
  const runtime = sp.get("runtime")?.trim() || undefined;
  const q = sp.get("q")?.trim() || undefined;
  return {
    ...(session !== undefined ? { session } : {}),
    ...(scope !== "all" ? { scope } : {}),
    ...(agent !== undefined ? { agent } : {}),
    ...(issue !== undefined ? { issue } : {}),
    ...(runtime !== undefined ? { runtime } : {}),
    ...(sort !== "recent" ? { sort } : {}),
    ...(q !== undefined ? { q } : {}),
  };
}

export function runActivityAt(entry: RunEntry): number {
  switch (entry.kind) {
    case "orchestrator": {
      const live = entry.live;
      if (!live) return 0;
      return sessionActivityAt(live.phase, live.lastRun?.at, live.hiredAt);
    }
    case "worker": {
      const phase = entry.live?.phase ?? entry.session.phase;
      return sessionActivityAt(phase, entry.live?.lastRun?.at ?? entry.session.lastRun?.at, entry.session.hiredAt);
    }
  }
}

export function runStatusOf(entry: RunEntry): RunStatusBadge {
  switch (entry.kind) {
    case "orchestrator": {
      if (entry.ready === false) return "unavailable";
      const phase = entry.live?.phase;
      if (!phase) return "listening";
      return phase._tag === "working" ? "working" : "listening";
    }
    case "worker": {
      const phase = entry.live?.phase ?? entry.session.phase;
      const lastOutcome = entry.live?.lastRun?.outcome ?? entry.session.lastRun?.outcome;
      return sessionStatusBadge(phase, lastOutcome);
    }
  }
}

function isClosedWorker(entry: RunEntry): boolean {
  switch (entry.kind) {
    case "orchestrator":
      return false;
    case "worker":
      return (entry.live?.phase ?? entry.session.phase)._tag === "closed";
  }
}

function compareRunEntries(a: RunEntry, b: RunEntry): number {
  if (a.active !== b.active) return a.active ? -1 : 1;

  if (a.active && b.active) {
    const timeDiff = runActivityAt(b) - runActivityAt(a);
    if (timeDiff !== 0) return timeDiff;
    if (a.kind !== b.kind) return a.kind === "orchestrator" ? -1 : 1;
    return a.id.localeCompare(b.id);
  }

  // Inactive entries: keep standing orchestrators visible right below active runs, default first.
  if (a.kind !== b.kind) return a.kind === "orchestrator" ? -1 : 1;
  if (a.kind === "orchestrator" && b.kind === "orchestrator") {
    if (a.id === DEFAULT_ORCHESTRATOR) return -1;
    if (b.id === DEFAULT_ORCHESTRATOR) return 1;
    const timeDiff = runActivityAt(b) - runActivityAt(a);
    if (timeDiff !== 0) return timeDiff;
    const nameDiff = a.agent.name.localeCompare(b.agent.name);
    return nameDiff !== 0 ? nameDiff : a.id.localeCompare(b.id);
  }

  const closedDiff = Number(isClosedWorker(a)) - Number(isClosedWorker(b));
  if (closedDiff !== 0) return closedDiff;
  const timeDiff = runActivityAt(b) - runActivityAt(a);
  if (timeDiff !== 0) return timeDiff;
  return a.id.localeCompare(b.id);
}

export function buildRunEntries(input: BuildRunsInput): RunEntry[] {
  const liveById = new Map<string, SessionView>();
  const liveOrchByAgent = new Map<string, SessionView>();
  for (const s of input.liveSessions) {
    liveById.set(s.id, s);
    if (s.orchestrator === true) liveOrchByAgent.set(s.profile ?? "", s);
  }
  const issueBySession = new Map<string, Issue>(input.issues.flatMap((i) => (i.sessions ?? []).map((id) => [id, i] as const)));

  const entries: RunEntry[] = [];

  for (const agent of input.orchestrators) {
    const live = liveOrchByAgent.get(agent.id);
    entries.push({
      kind: "orchestrator",
      id: agent.id,
      agent,
      ...(live !== undefined ? { live } : {}),
      active: live?.phase._tag === "working" && input.orchestratorReady !== false,
      ...(input.orchestratorReady !== undefined ? { ready: input.orchestratorReady } : {}),
    });
  }

  const workerMap = new Map<string, Session>();
  for (const s of input.sessions) {
    if (s.controller === "daemon" && s.role === "orchestrator") continue;
    workerMap.set(s.id, s);
  }
  for (const s of input.liveSessions) {
    if (s.orchestrator === true) continue;
    if (!workerMap.has(s.id)) workerMap.set(s.id, s);
  }

  for (const session of workerMap.values()) {
    const live = liveById.get(session.id);
    const issue = issueBySession.get(session.id);
    const repo = (session.policy.kind === "directCwd" ? session.policy.repo : undefined) ?? live?.repo ?? issue?.repo;
    const phase = live?.phase ?? session.phase;
    entries.push({
      kind: "worker",
      id: session.id,
      session,
      ...(live !== undefined ? { live } : {}),
      ...(issue !== undefined ? { issue } : {}),
      ...(repo !== undefined ? { repo } : {}),
      active: phase._tag === "working",
    });
  }

  return entries.toSorted(compareRunEntries);
}

function matchesScope(entry: RunEntry, scope: RunsScope): boolean {
  switch (scope) {
    case "all":
      return true;
    case "active":
      return entry.active;
    case "orchestrator":
      return entry.kind === "orchestrator";
    case "worker":
      return entry.kind === "worker";
  }
}

function matchesAgent(entry: RunEntry, agentId: string): boolean {
  switch (entry.kind) {
    case "orchestrator":
      return entry.agent.id === agentId;
    case "worker":
      return (entry.session.profile ?? "") === agentId;
  }
}

function matchesIssue(entry: RunEntry, issueId: string): boolean {
  switch (entry.kind) {
    case "orchestrator":
      return false;
    case "worker":
      return entry.issue?.id === issueId;
  }
}

function matchesRuntime(entry: RunEntry, runtimeId: string): boolean {
  const target = runtimeId.toLowerCase();
  switch (entry.kind) {
    case "orchestrator":
      return (entry.live?.runtime ?? entry.agent.runtime).toLowerCase() === target;
    case "worker":
      return entry.session.runtime.toLowerCase() === target;
  }
}

function matchesQuery(entry: RunEntry, rawQuery: string): boolean {
  const tokens = rawQuery.trim().toLowerCase().split(/\s+/u).filter(Boolean);
  if (tokens.length === 0) return true;
  const status = runStatusOf(entry);
  const repo = entry.kind === "worker" ? (entry.repo ?? entry.issue?.repo ?? "").toLowerCase() : "";
  const runtime = (entry.kind === "worker" ? entry.session.runtime : (entry.live?.runtime ?? entry.agent.runtime)).toLowerCase();
  const hay =
    entry.kind === "orchestrator"
      ? [entry.id, entry.agent.name, entry.agent.duty, runtime, status, ...entry.agent.tags].join(" ").toLowerCase()
      : [
          entry.id,
          entry.session.name,
          entry.session.profile ?? "",
          runtime,
          status,
          entry.session.brief,
          repo,
          ...(entry.issue ? [`#${entry.issue.number}`, entry.issue.title] : []),
        ]
          .join(" ")
          .toLowerCase();

  for (const tok of tokens) {
    if (tok.startsWith("status:")) {
      const want = tok.slice(7);
      if (want && status !== want) return false;
      continue;
    }
    if (tok.startsWith("repo:")) {
      const want = tok.slice(5);
      if (want && !repo.includes(want)) return false;
      continue;
    }
    if (tok.startsWith("runtime:")) {
      const want = tok.slice(8);
      if (want && !runtime.includes(want)) return false;
      continue;
    }
    if (!hay.includes(tok)) return false;
  }
  return true;
}

export function filterRunEntries(entries: readonly RunEntry[], filter: RunsFilter): RunEntry[] {
  const needle = filter.query?.trim() ?? "";
  const filtered = entries.filter((entry) => {
    if (!matchesScope(entry, filter.scope)) return false;
    if (filter.agentId && !matchesAgent(entry, filter.agentId)) return false;
    if (filter.issueId && !matchesIssue(entry, filter.issueId)) return false;
    if (filter.runtimeId && !matchesRuntime(entry, filter.runtimeId)) return false;
    if (needle && !matchesQuery(entry, needle)) return false;
    return true;
  });
  const sort = filter.sort ?? "recent";
  if (sort === "recent") return filtered;
  return filtered.toSorted((a, b) => {
    const ta = runTelemetryOf(a);
    const tb = runTelemetryOf(b);
    let diff = 0;
    if (sort === "cost") {
      const cnyDiff = (tb.spent?.cny ?? 0) - (ta.spent?.cny ?? 0);
      diff = cnyDiff !== 0 ? cnyDiff : tb.totalTokens - ta.totalTokens;
    } else if (sort === "errors") {
      const errDiff = tb.runErrors - ta.runErrors;
      diff = errDiff !== 0 ? errDiff : tb.llmRetries - ta.llmRetries;
    } else if (sort === "context") {
      diff = tb.contextPct - ta.contextPct;
    }
    return diff !== 0 ? diff : compareRunEntries(a, b);
  });
}

export function resolveSelectedRun(entries: readonly RunEntry[], sessionId: string | undefined): RunEntry | undefined {
  if (sessionId) {
    const exact = entries.find((entry) => entry.id === sessionId || (entry.kind === "orchestrator" && entry.live?.id === sessionId));
    if (exact) return exact;
  }
  return entries[0];
}

export interface RunTelemetryRollup {
  readonly inputTokens: number;
  readonly cacheReadTokens: number;
  readonly outputTokens: number;
  readonly totalTokens: number;
  readonly spent?: Spent | undefined;
  readonly contextUsed: number;
  readonly contextWindow: number;
  readonly contextPct: number;
  readonly hasContext: boolean;
  readonly llmRetries: number;
  readonly runErrors: number;
}

/**
 * Token usage, Spent cost, context saturation and retry/error counts from the one telemetry the server settles for a
 * session (`vibevalley_core::settled_session_telemetry`): the session's own, or the run page's whole-log fold
 * (`SessionEventPage.trajectory.telemetry`) when no session view carries one, as for an idle orchestrator.
 */
export function runTelemetryOf(entry: RunEntry, pageTelemetry?: SessionTelemetry): RunTelemetryRollup {
  const session = entry.kind === "worker" ? (entry.live ?? entry.session) : entry.live;
  const tel = session?.telemetry ?? pageTelemetry;
  const spent =
    entry.kind === "worker"
      ? (entry.live?.spent ?? entry.session.spent ?? entry.live?.lastRun?.spent ?? entry.session.lastRun?.spent)
      : (entry.live?.spent ?? entry.live?.lastRun?.spent);

  const inputTokens = tel?.inputTokens ?? 0;
  const cacheReadTokens = tel?.cacheReadTokens ?? 0;
  const cacheWriteTokens = tel?.cacheWriteTokens ?? 0;
  const outputTokens = tel?.outputTokens ?? 0;
  const reasoningTokens = tel?.reasoningTokens ?? 0;
  const telemetryTokens = inputTokens + cacheReadTokens + cacheWriteTokens + outputTokens + reasoningTokens;
  const totalTokens = Math.max(spent?.tokens ?? 0, telemetryTokens);

  const effectiveSpent: Spent | undefined =
    spent !== undefined
      ? { tokens: Math.max(spent.tokens, totalTokens), ...(spent.cny !== undefined ? { cny: spent.cny } : {}) }
      : totalTokens > 0
        ? { tokens: totalTokens }
        : undefined;

  const contextUsed = tel?.contextUsed ?? 0;
  const contextWindow = tel?.contextWindow ?? 0;
  const hasContext = contextUsed > 0 && contextWindow > 0;
  const contextPct = hasContext ? Math.min(100, Math.round((contextUsed / contextWindow) * 100)) : 0;
  const llmRetries = tel?.llmRetries ?? 0;
  const runErrors = tel?.runErrors ?? 0;

  return {
    inputTokens,
    cacheReadTokens,
    outputTokens,
    totalTokens,
    ...(effectiveSpent !== undefined ? { spent: effectiveSpent } : {}),
    contextUsed,
    contextWindow,
    contextPct,
    hasContext,
    llmRetries,
    runErrors,
  };
}

/** Whether a run entry is in a recoverable stopped state (`failed`, `interrupted`, or `resting`). */
export function isRecoverableRun(entry: RunEntry): boolean {
  if (entry.kind !== "worker") return false;
  const status = runStatusOf(entry);
  return status === "failed" || status === "interrupted" || status === "resting";
}

/** A `runtime.list` entry, as far as the run actions read it. */
export type RuntimeSupportOf = Pick<RuntimeInfo, "id" | "support">;

/** What the runtime a worker entry runs on can do, as `runtime.list` reports it; none for one it does not list. */
const runtimeCapabilitiesOf = (entry: Extract<RunEntry, { kind: "worker" }>, runtimes: readonly RuntimeSupportOf[]): readonly RuntimeCapability[] => {
  const runtime = (entry.live ?? entry.session).runtime;
  return runtimes.find((r) => r.id === runtime)?.support.capabilities ?? [];
};

/** Whether manual context compaction (`session.compact`) is supported in the current state. */
export function supportsManualCompaction(entry: RunEntry, runtimes: readonly RuntimeSupportOf[]): boolean {
  if (entry.kind === "orchestrator") return !entry.active;
  const status = runStatusOf(entry);
  if (status === "closed" || status === "working") return false;
  return runtimeCapabilitiesOf(entry, runtimes).includes("compact");
}

/** Whether durable CodeMode script execution (`session.runCode`) is supported for this entry. */
export function supportsCodeMode(entry: RunEntry, runtimes: readonly RuntimeSupportOf[]): boolean {
  if (entry.kind === "orchestrator") return true;
  if (runStatusOf(entry) === "closed") return false;
  return runtimeCapabilitiesOf(entry, runtimes).includes("codeMode");
}
