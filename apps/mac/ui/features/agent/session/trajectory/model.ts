import { t } from "@vibevalley/i18n";
import type { SessionEval, SessionEvent } from "@vibevalley/protocol";

import { cacheHit, type Lane, secondsText, tokensText, type TrajectorySummary } from "../runs";

/** Saves the model turn its user/message `step` began as a case of the orchestrator's evals; `want` is what it should have done. */
export type MarkWrong = (step: number, want: string) => Promise<SessionEval>;

export const laneNames: Record<Lane, string> = {
  asked: t("web.session.trajectory.lane.asked"),
  model: t("web.session.trajectory.lane.model"),
  tool: t("web.session.trajectory.lane.tool"),
};

export type StepFilter = "all" | "tools" | "errors";

export const stepFilters: readonly StepFilter[] = ["all", "tools", "errors"];

export function stepFilterLabel(kind: StepFilter): string {
  switch (kind) {
    case "all":
      return t("web.session.hub.scope.all");
    case "tools":
      return t("web.session.runs.span.tool");
    case "errors":
      return t("web.session.runs.span.error");
  }
}

export function isErrorStep(step: SessionEvent): boolean {
  return step.type === "run/error" || (step.type === "tool/call" && step.ok === false);
}

export function isToolStep(step: SessionEvent): boolean {
  return step.type === "tool/call";
}

export function matchesStepFilter(step: SessionEvent, filter: StepFilter): boolean {
  switch (filter) {
    case "all":
      return true;
    case "tools":
      return isToolStep(step);
    case "errors":
      return isErrorStep(step);
  }
}

export interface StepKindBadge {
  readonly label: string;
  readonly icon: string;
}

/** Localized semantic badge label + native `vv_icon` name for one trajectory step. */
export function stepKindBadge(step: SessionEvent): StepKindBadge {
  if (isErrorStep(step)) {
    return { label: t("web.session.trajectory.kind.error"), icon: "cross" };
  }
  switch (step.type) {
    case "user/message":
      return { label: t("web.session.trajectory.kind.asked"), icon: "chat" };
    case "assistant/message":
      return { label: t("web.session.trajectory.kind.reply"), icon: "chat" };
    case "assistant/thinking":
      return { label: t("web.session.trajectory.kind.thought"), icon: "idea" };
    case "tool/call":
    case "tool/result": {
      const action = step.type === "tool/call" ? step.action : undefined;
      switch (action) {
        case "read_file":
        case "edit_file":
          return { label: t("web.session.trajectory.kind.tool"), icon: "file" };
        case "search":
          return { label: t("web.session.trajectory.kind.tool"), icon: "search" };
        case "web":
          return { label: t("web.session.trajectory.kind.tool"), icon: "web" };
        case "mcp":
          return { label: t("web.session.trajectory.kind.tool"), icon: "plug" };
        case "wait":
          return { label: t("web.session.trajectory.kind.tool"), icon: "wait" };
        default:
          return { label: t("web.session.trajectory.kind.tool"), icon: "terminal" };
      }
    }
    case "llm/retry":
      return { label: t("web.session.trajectory.kind.status"), icon: "retry" };
    case "run/error":
      return { label: t("web.session.trajectory.kind.error"), icon: "cross" };
    case "run/start":
    case "run/end":
      return { label: t("web.session.trajectory.kind.turn"), icon: "log" };
    default:
      return { label: t("web.session.trajectory.kind.status"), icon: "info" };
  }
}

export function stepTextOf(step: SessionEvent): string {
  if (step.text) return step.text;
  if (step.type === "llm/usage" && step.tokens) {
    return t("web.session.trajectory.tokens", {
      input: tokensText(Math.round(step.tokens.input + step.tokens.cacheRead)),
      output: tokensText(Math.round(step.tokens.output)),
    });
  }
  return "";
}

export function compactTokenBadge(step: SessionEvent): string | undefined {
  if (!("tokens" in step) || !step.tokens) return undefined;
  const totalIn = Math.round(step.tokens.input + step.tokens.cacheRead);
  const totalOut = Math.round(step.tokens.output);
  if (totalIn + totalOut <= 0) return undefined;
  return `${tokensText(totalIn)}/${tokensText(totalOut)}`;
}

export const haystack = (step: SessionEvent, tag: string) => {
  const tool = "tool" in step ? (step.tool ?? "") : "";
  const input = "input" in step ? (step.input ?? "") : "";
  const output = "output" in step ? (step.output ?? "") : "";
  return [tag, stepTextOf(step), tool, input, output].join("\n").toLowerCase();
};

export function summaryText(s: TrajectorySummary) {
  const hit = cacheHit(s);
  return [
    t("web.session.trajectory.runs", { n: s.runs }),
    t("web.session.trajectory.steps", { n: s.steps }),
    t("web.session.trajectory.modelTime", { took: secondsText(s.modelMs) }),
    t("web.session.trajectory.toolTime", { took: secondsText(s.toolMs) }),
    ...(hit !== undefined
      ? [
          t("web.session.trajectory.cacheHit", { pct: Math.round(hit * 100) }),
          t("web.session.trajectory.tokens", { input: tokensText(s.input + s.cacheRead), output: tokensText(s.output) }),
        ]
      : []),
  ].join(" · ");
}

export interface RowSpec {
  readonly step: SessionEvent;
  readonly tag: string;
  readonly when: string;
  readonly durationMs: number | undefined;
  readonly readableInput: string | undefined;
  readonly collapsedSummary: string | undefined;
  readonly markable: boolean;
}

export interface RunGroup {
  readonly key: string;
  readonly label: string;
  readonly summary: string | undefined;
  readonly when: string;
  readonly took: string;
  readonly stepsCount: number;
  readonly toolsCount: number;
  readonly tokens: string | undefined;
  readonly live: boolean;
  readonly hasError: boolean;
  readonly rows: readonly RowSpec[];
}
