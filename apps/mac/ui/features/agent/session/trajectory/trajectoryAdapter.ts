import type { SessionEvent } from "@vibevalley/protocol";

import type { VvTrajectoryStep } from "../../../../infra/rich";
import { collapsedStepSummary, collapsedSummaryText, secondsText, spanTone } from "../runs";
import { compactTokenBadge, isErrorStep, type RowSpec, type RunGroup, stepTextOf } from "./model";

export interface NativeTrajectoryPayload {
  readonly steps: VvTrajectoryStep[];
  readonly totalDurationMs: number | null;
}

function stepKindOf(step: SessionEvent): string {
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

function stepToneOf(step: SessionEvent): string {
  if (isErrorStep(step)) return "bad";
  const raw = spanTone(step);
  if (raw === "leaf" || raw === "wheat" || raw === "berry" || raw === "water") return raw;
  return "muted";
}

function stepDetailOf(row: RowSpec): string | null {
  const { step } = row;
  const parts: string[] = [];
  const text = stepTextOf(step).trim();
  if (text.length > 0) parts.push(text);
  const input = row.readableInput?.trim() || ("input" in step && typeof step.input === "string" ? step.input.trim() : "");
  if (input.length > 0) parts.push(input);
  const output = "output" in step && typeof step.output === "string" ? step.output.trim() : "";
  if (output.length > 0) parts.push(output);
  return parts.length > 0 ? parts.join("\n\n") : null;
}

function stepSubtitleOf(row: RowSpec): string | null {
  const preview = row.collapsedSummary !== undefined ? collapsedSummaryText(row.collapsedSummary) : collapsedStepSummary(row.step, stepTextOf(row.step));
  const trimmed = preview.trim();
  return trimmed.length > 0 ? trimmed : null;
}

/** Converts grouped trajectory runs into flat typed `VvTrajectoryStep[]` props without JSON serialization. */
export function toVvTrajectorySteps(
  groups: readonly RunGroup[],
  options: {
    readonly openSeqs: ReadonlySet<number>;
    readonly collapsedGroups: ReadonlySet<string>;
    readonly selectedSeq?: number | undefined;
    readonly hasActiveFilter?: boolean;
  },
): NativeTrajectoryPayload {
  let minTime = Infinity;
  let maxEnd = 0;

  for (const group of groups) {
    for (const row of group.rows) {
      if (row.step.time < minTime) minTime = row.step.time;
      const end = row.step.time + (row.durationMs ?? 0);
      if (end > maxEnd) maxEnd = end;
    }
  }

  const hasTiming = Number.isFinite(minTime);
  const originMs = hasTiming ? minTime : 0;
  const totalDurationMs = hasTiming && maxEnd > originMs ? Math.round(maxEnd - originMs) : null;

  const steps: VvTrajectoryStep[] = [];
  for (const group of groups) {
    const singleStep = group.rows.length === 1;
    const isCollapsed = !singleStep && options.hasActiveFilter !== true && options.collapsedGroups.has(group.key);
    const groupTitle = [group.label, group.took, ...(group.tokens !== undefined ? [group.tokens] : [])].filter(Boolean).join(" · ");

    if (isCollapsed) {
      const head = group.rows[0];
      if (head !== undefined) {
        steps.push({
          seq: head.step.seq,
          groupId: group.key,
          groupTitle,
          kind: "turn",
          title: group.label,
          subtitle: group.when || null,
          detail: null,
          tone: group.hasError ? "bad" : group.live ? "water" : "muted",
          depth: 0,
          startMs: hasTiming ? Math.max(0, Math.round(head.step.time - originMs)) : null,
          durationMs: null,
          durationLabel: group.took || null,
          tokensLabel: group.tokens ?? null,
          expanded: null,
          selected: null,
          error: group.hasError ? true : null,
          running: group.live ? true : null,
        });
      }
      continue;
    }

    group.rows.forEach((row, idx) => {
      const expanded = options.openSeqs.has(row.step.seq);
      const isLastInLiveGroup = group.live && idx === group.rows.length - 1;
      const isRunning = isLastInLiveGroup || (row.step.type === "tool/call" && row.step.ok === undefined);
      const tokens = compactTokenBadge(row.step);
      steps.push({
        seq: row.step.seq,
        groupId: singleStep ? null : group.key,
        groupTitle: singleStep ? null : groupTitle,
        kind: stepKindOf(row.step),
        title: row.tag,
        subtitle: stepSubtitleOf(row),
        detail: expanded ? stepDetailOf(row) : null,
        tone: stepToneOf(row.step),
        depth: row.step.under !== undefined ? 1 : 0,
        startMs: hasTiming ? Math.max(0, Math.round(row.step.time - originMs)) : null,
        durationMs: row.durationMs !== undefined ? Math.max(0, Math.round(row.durationMs)) : null,
        durationLabel: row.durationMs !== undefined ? secondsText(row.durationMs) : null,
        tokensLabel: tokens ?? null,
        expanded: expanded ? true : null,
        selected: options.selectedSeq === row.step.seq ? true : null,
        error: isErrorStep(row.step) ? true : null,
        running: isRunning ? true : null,
      });
    });
  }

  return { steps, totalDurationMs };
}
