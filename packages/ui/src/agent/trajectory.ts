import { t } from "@vibevalley/i18n";
import { PHASE_TONES, type PhaseTone, type PhaseView, type SessionEvent, type TrajectoryWaterfallLane } from "@vibevalley/protocol";

import type { IconName } from "../components/icons";
import type { TagTone } from "../components/tokens";

/** Strongly-typed filter pills for agent trajectory timelines. */
export type StepFilter = "all" | "tools" | "errors";

export const stepFilters: readonly StepFilter[] = ["all", "tools", "errors"];

/** Strongly-typed semantic kind rendered by trajectory row/waterfall components. */
export type TrajectoryStepKind = "message" | "thought" | "tool" | "error" | "turn" | "status";

/** Strongly-typed color tone for a trajectory step across desktop native & mobile views. */
export type TrajectoryStepTone = "leaf" | "wheat" | "berry" | "water" | "bad" | "muted";

export interface StepKindBadge {
  readonly label: string;
  readonly icon: IconName;
}

const PHASE_TAG_TONE: Readonly<Record<PhaseTone, TagTone>> = {
  water: "info",
  leaf: "ok",
  berry: "bad",
  wheat: "wait",
  muted: "neutral",
};

/** Maps a live agent session phase to a strongly-typed semantic status tag tone. */
export function phaseTagTone(phase: PhaseView): TagTone {
  return PHASE_TAG_TONE[PHASE_TONES[phase._tag]];
}

export const trajectoryLaneNames: Readonly<Record<TrajectoryWaterfallLane, string>> = {
  asked: t("web.session.trajectory.lane.asked"),
  model: t("web.session.trajectory.lane.model"),
  tool: t("web.session.trajectory.lane.tool"),
};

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

/** Compact human-readable token count (`950`, `1.2k`, `3.4m`). */
function formatCompactTokens(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}m`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return String(Math.round(n));
}

export function isErrorStep(step: SessionEvent): boolean {
  return step.type === "run/error" || (step.type === "tool/call" && step.ok === false);
}

export function isToolStep(step: SessionEvent): boolean {
  return step.type === "tool/call";
}

export function isMarkdownEvent(type: SessionEvent["type"]): boolean {
  return type === "assistant/message" || type === "assistant/thinking" || type === "user/message";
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

/** Exhaustive strongly-typed semantic classification of one session trajectory event. */
export function stepKindOf(step: SessionEvent): TrajectoryStepKind {
  switch (step.type) {
    case "user/message":
    case "assistant/message":
      return "message";
    case "assistant/thinking":
      return "thought";
    case "tool/call":
    case "tool/result":
      return "tool";
    case "run/error":
      return "error";
    case "run/start":
    case "run/end":
      return "turn";
    case "memory/recalled":
    case "llm/retry":
    case "llm/usage":
    case "permission/request":
    case "permission/resolved":
    case "interaction/request":
    case "interaction/resolved":
    case "context/compacted":
    case "hook/notice":
      return "status";
  }
}

/** Exhaustive strongly-typed icon for any session trajectory event (shared by desktop & mobile). */
export function stepEventIcon(step: SessionEvent): IconName {
  if (isErrorStep(step)) return "cross";
  switch (step.type) {
    case "user/message":
    case "assistant/message":
      return "chat";
    case "assistant/thinking":
      return "idea";
    case "tool/call":
    case "tool/result": {
      const action = step.type === "tool/call" ? step.action : undefined;
      switch (action) {
        case "read_file":
        case "edit_file":
          return "file";
        case "search":
          return "search";
        case "web":
          return "web";
        case "mcp":
          return "plug";
        case "wait":
          return "wait";
        default:
          return "terminal";
      }
    }
    case "permission/request":
    case "permission/resolved":
      return "lock";
    case "interaction/request":
    case "interaction/resolved":
      return "reply";
    case "llm/retry":
      return "retry";
    case "run/error":
      return "cross";
    case "run/start":
    case "run/end":
      return "log";
    case "hook/notice":
      return "warn";
    case "memory/recalled":
    case "llm/usage":
    case "context/compacted":
      return "bolt";
  }
}

/** Localized semantic badge label + strongly-typed `IconName` for one trajectory step. */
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
    case "tool/result":
      return { label: t("web.session.trajectory.kind.tool"), icon: stepEventIcon(step) };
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

/** Strongly-typed semantic color tone for one trajectory step. */
export function stepToneOf(step: SessionEvent): TrajectoryStepTone {
  if (isErrorStep(step)) return "bad";
  switch (step.type) {
    case "tool/call":
      switch (step.action ?? "other") {
        case "edit_file":
          return "leaf";
        case "run_command":
          return "wheat";
        case "wait":
          return "muted";
        default:
          return "water";
      }
    case "user/message":
    case "memory/recalled":
    case "assistant/thinking":
    case "tool/result":
      return "water";
    case "assistant/message":
      return "leaf";
    case "llm/retry":
    case "permission/request":
    case "interaction/request":
    case "hook/notice":
      return "wheat";
    case "run/error":
      return "berry";
    case "run/start":
    case "run/end":
    case "llm/usage":
    case "permission/resolved":
    case "interaction/resolved":
    case "context/compacted":
      return "muted";
  }
}

/** Primary display text for one trajectory step, including formatted token usage summaries. */
export function stepTextOf(step: SessionEvent): string {
  if (step.text) return step.text;
  if (step.type === "llm/usage" && step.tokens) {
    return t("web.session.trajectory.tokens", {
      input: formatCompactTokens(Math.round(step.tokens.input + step.tokens.cacheRead)),
      output: formatCompactTokens(Math.round(step.tokens.output)),
    });
  }
  return "";
}

/** Compact `in/out` token count badge when a step carries non-zero token usage. */
export function compactTokenBadge(step: SessionEvent): string | undefined {
  if (!("tokens" in step) || step.tokens === undefined) return undefined;
  const totalIn = Math.round(step.tokens.input + step.tokens.cacheRead);
  const totalOut = Math.round(step.tokens.output);
  if (totalIn + totalOut <= 0) return undefined;
  return `${formatCompactTokens(totalIn)}/${formatCompactTokens(totalOut)}`;
}

/** Searchable lowercase haystack combining step label, body text, tool name, input, and output. */
export function trajectoryStepHaystack(step: SessionEvent, tag: string): string {
  const tool = "tool" in step ? (step.tool ?? "") : "";
  const input = "input" in step ? (step.input ?? "") : "";
  const output = "output" in step ? (step.output ?? "") : "";
  return [tag, stepTextOf(step), tool, input, output].join("\n").toLowerCase();
}
