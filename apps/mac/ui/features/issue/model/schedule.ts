import { DAY_MS, type BoardSchedule, type Issue, type IssueScheduleSpan } from "@vibevalley/protocol";

import { omitUndefined } from "../../../infra/base/omit";
import { requireCore } from "../../../infra/rich";
import type { BoardCard } from "./cards";
import { formatIsoDate } from "./meta";

export type TimelineScale = "week" | "month" | "quarter";
export const timelineScales = ["week", "month", "quarter"] as const satisfies readonly TimelineScale[];

export interface TimelineScaleSpec {
  readonly dayWidth: number;
  readonly minDays: number;
  readonly padBeforeDays: number;
  readonly padAfterDays: number;
}

export const timelineScaleSpec: Record<TimelineScale, TimelineScaleSpec> = {
  week: { dayWidth: 48, minDays: 28, padBeforeDays: 7, padAfterDays: 21 },
  month: { dayWidth: 28, minDays: 45, padBeforeDays: 10, padAfterDays: 30 },
  quarter: { dayWidth: 14, minDays: 98, padBeforeDays: 14, padAfterDays: 60 },
};

/** Returns `{ year, month }` (1-based month 1..12) for a timestamp in UTC. */
export function monthDateParts(ms: number): { year: number; month: number } {
  const d = new Date(ms);
  return { year: d.getUTCFullYear(), month: d.getUTCMonth() + 1 };
}

/** Normalizes and shifts a `(year, month)` pair (1-based month) by `deltaMonths`. */
export function shiftMonth(year: number, month: number, deltaMonths: number): { year: number; month: number } {
  const d = new Date(Date.UTC(year, month - 1 + deltaMonths, 1));
  return { year: d.getUTCFullYear(), month: d.getUTCMonth() + 1 };
}

export type ScheduledSpan = IssueScheduleSpan;

export interface ScheduledCardRow {
  readonly card: BoardCard;
  readonly issue: Issue;
  readonly span: ScheduledSpan;
  readonly depth: number;
  readonly isParent: boolean;
  readonly childCount: number;
}

export interface TimelineTick {
  readonly dayMs: number;
  readonly dateKey: string;
  readonly dayOfMonth: number;
  readonly weekdayIndex: number;
  readonly isMonday: boolean;
  readonly isWeekend: boolean;
  readonly isToday: boolean;
  readonly isFirstOfMonth: boolean;
}

export interface TimelineMonthBand {
  readonly key: string;
  readonly year: number;
  readonly month: number;
  readonly startIndex: number;
  readonly spanDays: number;
}

export interface TimelineGrid {
  readonly rows: ScheduledCardRow[];
  readonly unscheduled: BoardCard[];
  readonly rangeStartMs: number;
  readonly rangeEndMs: number;
  readonly totalDays: number;
  readonly todayDayMs: number;
  readonly ticks: TimelineTick[];
  readonly months: TimelineMonthBand[];
}

export interface MonthCell {
  readonly dayMs: number;
  readonly dateKey: string;
  readonly year: number;
  readonly month: number;
  readonly day: number;
  readonly weekdayIndex: number;
  readonly inMonth: boolean;
  readonly isToday: boolean;
  readonly isWeekend: boolean;
}

export interface MonthGrid {
  readonly year: number;
  readonly month: number;
  readonly startMs: number;
  readonly endMs: number;
  readonly todayDayMs: number;
  readonly cells: MonthCell[];
  readonly weeks: MonthCell[][];
}

/**
 * Lays the server's `BoardSchedule` (spans, hierarchy order and today, all on UTC day starts) over the shown cards and
 * adds the axis for `scale`. Cards the schedule does not place are unscheduled. Without a board yet there is no axis.
 */
export function buildScheduleForCards(cards: readonly BoardCard[], scale: TimelineScale, boardSchedule: BoardSchedule | undefined): TimelineGrid {
  if (boardSchedule === undefined) {
    return { rows: [], unscheduled: [...cards], rangeStartMs: 0, rangeEndMs: 0, totalDays: 0, todayDayMs: 0, ticks: [], months: [] };
  }
  const { todayDayMs, scheduled } = boardSchedule;

  const cardById = new Map(cards.map((c) => [c.issue.id, c]));
  const rows: ScheduledCardRow[] = [];
  const seen = new Set<string>();
  for (const entry of scheduled) {
    const card = cardById.get(entry.issueId);
    if (!card) continue;
    seen.add(card.issue.id);
    rows.push({ card, issue: card.issue, span: entry.span, depth: entry.depth, isParent: entry.isParent, childCount: entry.childCount });
  }
  const unscheduled = cards.filter((c) => !seen.has(c.issue.id));

  let minDay = todayDayMs;
  let maxDay = todayDayMs;
  for (const row of rows) {
    if (row.span.startMs < minDay) minDay = row.span.startMs;
    if (row.span.endMs > maxDay) maxDay = row.span.endMs;
  }

  const axis = requireCore("issueBuildTimelineAxis")(scale, minDay, maxDay, todayDayMs);
  return {
    rows,
    unscheduled,
    rangeStartMs: axis.rangeStartMs,
    rangeEndMs: axis.rangeEndMs,
    totalDays: axis.totalDays,
    todayDayMs,
    ticks: axis.ticks,
    months: axis.months,
  };
}

/** Whole days from one UTC day start to another; the schedule's values all fall on day starts. */
export const daysFrom = (startDayMs: number, endDayMs: number): number => Math.round((endDayMs - startDayMs) / DAY_MS);

/**
 * Builds a Mon–Sun calendar month grid (`weeks` of 7 `MonthCell`s) for a 1-based `month` (`1..12`); `todayDayMs` is
 * the board schedule's today.
 */
export function buildMonthGrid(year: number, month: number, todayDayMs: number): MonthGrid {
  const grid = requireCore("issueBuildMonthGrid")(year, month, todayDayMs);
  const weeks: MonthCell[][] = [];
  for (let i = 0; i < grid.cells.length; i += 7) {
    weeks.push(grid.cells.slice(i, i + 7));
  }
  return { ...grid, weeks };
}

/** Maps each `dateKey` (`YYYY-MM-DD`) in `grid` to the scheduled rows active on that day. */
export function groupScheduledByDay(grid: MonthGrid, rows: readonly ScheduledCardRow[]): Map<string, ScheduledCardRow[]> {
  const byDay = new Map<string, ScheduledCardRow[]>();
  for (const cell of grid.cells) byDay.set(cell.dateKey, []);

  for (const row of rows) {
    if (row.span.endMs < grid.startMs || row.span.startMs > grid.endMs) continue;
    const clampedStart = Math.max(row.span.startMs, grid.startMs);
    const clampedEnd = Math.min(row.span.endMs, grid.endMs);
    for (let dayMs = clampedStart; dayMs <= clampedEnd; dayMs += DAY_MS) {
      const key = formatIsoDate(dayMs);
      const list = byDay.get(key);
      if (list) list.push(row);
    }
  }

  return byDay;
}

/** The `startAt` / `dueAt` patch that moves a span `deltaDays` days: the dates it has, or both when it only rolls up its children's. */
export function shiftIssueDates(span: ScheduledSpan, deltaDays: number): { startAt?: number; dueAt?: number } {
  const shift = deltaDays * DAY_MS;
  const both = !span.hasExplicitStart && !span.hasExplicitDue;
  return omitUndefined({
    startAt: both || span.hasExplicitStart ? span.startMs + shift : undefined,
    dueAt: both || span.hasExplicitDue ? span.endMs + shift : undefined,
  });
}

export type TimelineDragMode = "move" | "resize-start" | "resize-end";

export interface TimelineDragResult {
  readonly startMs: number;
  readonly endMs: number;
  readonly durationDays: number;
  readonly dates: { startAt?: number; dueAt?: number };
  /** The span as it stands once `dates` land, shown until the server's next schedule replaces it. */
  readonly span: ScheduledSpan;
}

/** Computes snapped `[startMs, endMs]` and API date patch for bar drag (`move`) or edge resize (`resize-start` / `resize-end`), clamping `startAt <= dueAt`. */
export function computeTimelineDrag(span: ScheduledSpan, mode: TimelineDragMode, deltaDays: number): TimelineDragResult {
  const res = requireCore("issueComputeTimelineDrag")(span, mode, Math.trunc(deltaDays));
  return {
    startMs: res.startMs,
    endMs: res.endMs,
    durationDays: res.durationDays,
    dates: omitUndefined({
      startAt: res.startAt ?? undefined,
      dueAt: res.dueAt ?? undefined,
    }),
    span: res.span,
  };
}
