import { t } from "@vibevalley/i18n";
import type { SessionEval, SessionEvent, ToolTarget } from "@vibevalley/protocol";
import {
  compactTokenBadge,
  isErrorStep,
  isToolStep,
  matchesStepFilter,
  type StepFilter,
  stepFilterLabel,
  stepFilters,
  stepKindBadge,
  stepKindOf,
  stepTextOf,
  stepToneOf,
  trajectoryLaneNames,
  trajectoryStepHaystack,
} from "@vibevalley/ui/agent";

import { cacheHit, secondsText, tokensText, type TrajectorySummary } from "../runs";

export {
  compactTokenBadge,
  isErrorStep,
  isToolStep,
  matchesStepFilter,
  type StepFilter,
  stepFilterLabel,
  stepFilters,
  stepKindBadge,
  stepKindOf,
  stepTextOf,
  stepToneOf,
  trajectoryLaneNames as laneNames,
  trajectoryStepHaystack as haystack,
};

/** Saves the model turn its user/message `step` began as a case of the orchestrator's evals; `want` is what it should have done. */
export type MarkWrong = (step: number, want: string) => Promise<SessionEval>;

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
  readonly toolName?: string | undefined;
  readonly argSummary?: string | undefined;
  readonly resultSummary?: string | undefined;
  readonly target?: ToolTarget | undefined;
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
