import { t } from "@vibevalley/i18n";
import type { SessionEvent } from "@vibevalley/protocol";

import type { VvTrajectoryStep } from "../../../../infra/rich";
import { collapsedStepSummary, collapsedSummaryText, secondsText, spanTone } from "../runs";
import { compactTokenBadge, isErrorStep, type RowSpec, type RunGroup, stepKindBadge, stepTextOf } from "./model";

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
  if (step.type === "tool/call") {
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
  }
  const raw = spanTone(step);
  if (raw === "leaf" || raw === "wheat" || raw === "berry" || raw === "water") return raw;
  if (raw.startsWith("leaf")) return "leaf";
  if (raw.startsWith("water")) return "water";
  if (raw.startsWith("wheat")) return "wheat";
  if (raw.startsWith("berry")) return "berry";
  return "muted";
}

interface StructuredStepDetail {
  readonly primary: string | null;
  readonly input: string | null;
  readonly output: string | null;
}

function structuredDetailOf(row: RowSpec): StructuredStepDetail {
  const { step } = row;
  const text = stepTextOf(step).trim();
  const input = row.readableInput?.trim() || ("input" in step && typeof step.input === "string" ? step.input.trim() : "");
  const output = "output" in step && typeof step.output === "string" ? step.output.trim() : "";
  return {
    primary: text.length > 0 ? text : null,
    input: input.length > 0 ? input : null,
    output: output.length > 0 ? output : null,
  };
}

function stepHasExpandableDetail(row: RowSpec): boolean {
  const d = structuredDetailOf(row);
  return d.primary !== null || d.input !== null || d.output !== null;
}

/** Formats one step's complete text/input/output for clipboard copy. */
export function copyTextOfStep(row: RowSpec): string {
  const d = structuredDetailOf(row);
  const parts: string[] = [];
  if (d.primary) parts.push(d.primary);
  if (d.input) parts.push(`${t("web.session.trajectory.input")}:\n${d.input}`);
  if (d.output) parts.push(`${t("web.session.trajectory.output")}:\n${d.output}`);
  return parts.join("\n\n") || row.tag;
}

function stepSubtitleOf(row: RowSpec): string | null {
  if (row.step.type === "tool/call" && row.readableInput && row.readableInput.trim().length > 0) {
    return row.readableInput.trim();
  }
  const preview = row.collapsedSummary !== undefined ? collapsedSummaryText(row.collapsedSummary) : collapsedStepSummary(row.step, stepTextOf(row.step));
  const trimmed = preview.trim();
  return trimmed.length > 0 ? trimmed : null;
}

function groupMetaOf(group: RunGroup): string | null {
  const parts: string[] = [];
  if (group.toolsCount > 0) parts.push(t("web.session.trajectory.toolsCount", { n: group.toolsCount }));
  if (group.took) parts.push(group.took);
  if (group.tokens) parts.push(group.tokens);
  if (group.when) parts.push(group.when);
  return parts.length > 0 ? parts.join(" · ") : null;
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

  const inputLabel = t("web.session.trajectory.input");
  const outputLabel = t("web.session.trajectory.output");
  const copyLabel = t("web.session.trajectory.copy");
  const markLabel = t("web.session.trajectory.markWrong");

  const steps: VvTrajectoryStep[] = [];
  for (const group of groups) {
    const isCollapsed = options.hasActiveFilter !== true && options.collapsedGroups.has(group.key);
    const groupMeta = groupMetaOf(group);
    const groupSummary = group.summary ?? null;

    if (isCollapsed) {
      const head = group.rows[0];
      if (head !== undefined) {
        steps.push({
          seq: head.step.seq,
          groupId: group.key,
          groupTitle: group.label,
          groupSummary,
          groupMeta,
          groupCollapsed: true,
          groupError: group.hasError ? true : null,
          groupRunning: group.live ? true : null,
          kind: "turn",
          kindLabel: t("web.session.trajectory.kind.turn"),
          kindIcon: "log",
          title: group.label,
          subtitle: groupSummary,
          detail: null,
          detailInput: null,
          detailOutput: null,
          tone: group.hasError ? "bad" : group.live ? "water" : "muted",
          depth: 0,
          startMs: hasTiming ? Math.max(0, Math.round(head.step.time - originMs)) : null,
          durationMs: null,
          durationLabel: group.took || null,
          tokensLabel: group.tokens ?? null,
          expandable: null,
          expanded: null,
          selected: null,
          error: group.hasError ? true : null,
          running: group.live ? true : null,
          markable: null,
          markLabel: null,
        });
      }
      continue;
    }

    group.rows.forEach((row, idx) => {
      const expanded = options.openSeqs.has(row.step.seq);
      const expandable = stepHasExpandableDetail(row);
      const structured = expanded ? structuredDetailOf(row) : { primary: null, input: null, output: null };
      const isLastInLiveGroup = group.live && idx === group.rows.length - 1;
      const isRunning = isLastInLiveGroup || (row.step.type === "tool/call" && row.step.ok === undefined);
      const tokens = compactTokenBadge(row.step);
      const badge = stepKindBadge(row.step);
      const isFirstInGroup = idx === 0;
      steps.push({
        seq: row.step.seq,
        groupId: group.key,
        groupTitle: isFirstInGroup ? group.label : null,
        groupSummary: isFirstInGroup ? groupSummary : null,
        groupMeta: isFirstInGroup ? groupMeta : null,
        groupCollapsed: isFirstInGroup ? false : null,
        groupError: isFirstInGroup && group.hasError ? true : null,
        groupRunning: isFirstInGroup && group.live ? true : null,
        kind: stepKindOf(row.step),
        kindLabel: badge.label,
        kindIcon: badge.icon,
        title: row.tag,
        subtitle: stepSubtitleOf(row),
        detail: structured.primary,
        detailInput: structured.input,
        detailOutput: structured.output,
        detailInputLabel: expanded && structured.input ? inputLabel : null,
        detailOutputLabel: expanded && structured.output ? outputLabel : null,
        detailCopyLabel: expanded ? copyLabel : null,
        tone: stepToneOf(row.step),
        depth: row.step.under !== undefined ? 1 : 0,
        startMs: hasTiming ? Math.max(0, Math.round(row.step.time - originMs)) : null,
        durationMs: row.durationMs !== undefined ? Math.max(0, Math.round(row.durationMs)) : null,
        durationLabel: row.durationMs !== undefined ? secondsText(row.durationMs) : null,
        tokensLabel: tokens ?? null,
        expandable: expandable ? true : null,
        expanded: expanded ? true : null,
        selected: options.selectedSeq === row.step.seq ? true : null,
        error: isErrorStep(row.step) ? true : null,
        running: isRunning ? true : null,
        markable: row.markable ? true : null,
        markLabel: row.markable ? markLabel : null,
      });
    });
  }

  return { steps, totalDurationMs };
}
