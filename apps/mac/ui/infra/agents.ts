import { type Agent, type AgentProblem, DEFAULT_ORCHESTRATOR, type RuntimeInfo } from "@vibevalley/protocol";

import { api } from "./api";
import { createSettled } from "./base/dom";
import { defineQuery, ready, retryRead, useAgents, useQuery, useRuntimes } from "./query";
import { fixOf } from "./readiness";
import { createMemo } from "./solid";

export interface LocalizedAgentProblem {
  readonly text: string;
  readonly fixHref?: string | undefined;
}

/** Projects a typed server `AgentProblem` into display copy and its settings route when actionable. */
export function agentProblemView(problem: AgentProblem): LocalizedAgentProblem {
  if (problem.fix !== undefined) {
    const fix = fixOf(problem.fix);
    return { text: problem.text || fix.words, fixHref: fix.href };
  }
  return { text: problem.text };
}

export type AgentReadinessStatus = "ready" | "warn" | "error" | "checking";

export interface AgentReadinessSummary {
  readonly status: AgentReadinessStatus;
  readonly runtimeLabel: string;
  readonly problems: readonly LocalizedAgentProblem[];
  readonly errors: readonly LocalizedAgentProblem[];
  readonly warnings: readonly LocalizedAgentProblem[];
}

/** All worker teammates on the roster (both locally dispatched and externally registered). */
export function useWorkAgents(enabled = false) {
  const all = useAgents();
  return createMemo((): Agent[] =>
    ready(all, [])
      .filter((a) => a.role === "worker" && (!enabled || a.enabled))
      .toSorted((a, b) => Number(b.enabled) - Number(a.enabled)),
  );
}

/** Only locally dispatched (`managed`) worker teammates eligible for VibeValley OAR execution sessions. */
export function useManagedWorkAgents(enabled = false) {
  const all = useAgents();
  return createMemo((): Agent[] =>
    ready(all, [])
      .filter((a) => a.role === "worker" && (a.mode ?? "managed") === "managed" && (!enabled || a.enabled))
      .toSorted((a, b) => Number(b.enabled) - Number(a.enabled)),
  );
}

const runtimeOrder = (r: RuntimeInfo) => (r.installation.status === "available" ? (r.settings.enabled ? 0 : 1) : 2);

// toSorted is stable: the preset order stands within each group.
export const sortRuntimes = (runtimes: readonly RuntimeInfo[]): RuntimeInfo[] => runtimes.toSorted((a, b) => runtimeOrder(a) - runtimeOrder(b));

/** The orchestrators' profiles, the default one first. */
export function useOrchestrators() {
  const all = useAgents();
  return createMemo((): Agent[] =>
    ready(all, [])
      .filter((a) => a.role === "orchestrator")
      .toSorted((a, b) => (a.id === DEFAULT_ORCHESTRATOR ? -1 : b.id === DEFAULT_ORCHESTRATOR ? 1 : 0)),
  );
}

/** A profile by its id, once the profiles are read; undefined for none or one gone. */
export function useAgent(id: () => string | undefined) {
  const all = useAgents();
  return createMemo((): Agent | undefined => {
    const want = id();
    return want ? ready(all, []).find((a) => a.id === want) : undefined;
  });
}

/** Deterministic cache key over all agent & runtime fields that affect `agent.validate`. */
export function agentValidationSignature(agents: readonly Agent[], runtimes: readonly RuntimeInfo[] = []): string {
  const a = agents
    .map(
      (item) =>
        `${item.id}:${item.mode ?? "managed"}:${item.runtime}:${item.model ?? ""}:${item.effort ?? ""}:${item.personaMode ?? ""}:${item.persona ?? ""}:${String(item.enabled)}`,
    )
    .join("|");
  const r = runtimes.map((rt) => `${rt.id}:${rt.installation.status}:${String(rt.settings.enabled)}`).join("|");
  return `${a}::${r}`;
}

/** What the server says is wrong with each of these drafts (agent.validate), by id; empty until it answers. */
const problemsQuery = defineQuery({
  key: (input: { agents: readonly Agent[]; sig: string }) => ["agent-check", input.sig],
  fetch: (input, context) => (input.agents.length === 0 ? Promise.resolve([]) : api.agent.validate({ agents: [...input.agents] }, context)),
  staleTime: 30_000,
  ...retryRead,
});

export function useAgentProblems(agents: () => readonly Agent[]) {
  const settled = createSettled(agents);
  const effective = createMemo(() => {
    const current = settled();
    return current.length > 0 ? current : agents();
  });
  const runtimes = useRuntimes();
  const sig = createMemo(() => agentValidationSignature(effective(), ready(runtimes, [])));
  const got = useQuery(() => problemsQuery({ agents: effective(), sig: sig() }));
  return createMemo((): Record<string, AgentProblem[]> => Object.fromEntries(ready(got, []).map((c) => [c.id, c.problems])));
}

const workValidateQuery = defineQuery({
  key: (input: { agents: readonly Agent[]; sig: string }) => ["agent-work-validate", input.sig],
  fetch: (input, context) => (input.agents.length === 0 ? Promise.resolve([]) : api.agent.validate({ agents: [...input.agents] }, context)),
  staleTime: 30_000,
  ...retryRead,
});

/** Validated runtime & config readiness (from `agent.validate` + `runtime.list`) keyed by agent id for managed OAR workers. */
export function useWorkAgentReadiness(enabled = true) {
  const agents = useManagedWorkAgents(enabled);
  const runtimes = useRuntimes();
  const sig = createMemo(() => agentValidationSignature(agents(), ready(runtimes, [])));
  const got = useQuery(() => workValidateQuery({ agents: agents(), sig: sig() }));

  return createMemo((): Record<string, AgentReadinessSummary> => {
    const list = agents();
    const runtimeList = ready(runtimes, []);
    const validated = ready(got, undefined);
    const pending = got.status() === "pending" && validated === undefined && list.length > 0;
    const byId = new Map((validated ?? []).map((v) => [v.id, v.problems]));
    const out: Record<string, AgentReadinessSummary> = {};

    for (const agent of list) {
      const rt = runtimeList.find((r) => r.id === agent.runtime);
      const runtimeLabel = rt?.preset.label ?? agent.runtime;
      const rawProblems = byId.get(agent.id) ?? [];
      const errors = rawProblems.filter((p) => p.level === "error").map(agentProblemView);
      const warnings = rawProblems.filter((p) => p.level === "warn").map(agentProblemView);
      const problems = [...errors, ...warnings];
      const status: AgentReadinessStatus = pending
        ? "checking"
        : errors.length > 0
          ? "error"
          : warnings.length > 0
            ? "warn"
            : got.status() === "error" && rt && (rt.installation.status !== "available" || !rt.settings.enabled)
              ? "error"
              : "ready";
      out[agent.id] = { status, runtimeLabel, problems, errors, warnings };
    }
    return out;
  });
}
