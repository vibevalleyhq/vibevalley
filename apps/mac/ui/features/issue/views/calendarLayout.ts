import { DAY_MS } from "@vibevalley/protocol";

import type { MonthCell, ScheduledCardRow } from "../model/schedule";

export interface CalendarWeekBar {
  readonly row: ScheduledCardRow;
  readonly startCol: number;
  readonly endCol: number;
  readonly spanCols: number;
  readonly continuesLeft: boolean;
  readonly continuesRight: boolean;
}

export type CalendarWeekSlot =
  | { readonly kind: "gap"; readonly key: string; readonly cols: number }
  | { readonly kind: "bar"; readonly key: string; readonly bar: CalendarWeekBar };

export interface CalendarWeekLane {
  readonly key: string;
  readonly slots: readonly CalendarWeekSlot[];
}

/**
 * Packs scheduled issues that intersect `week` into non-overlapping horizontal lanes so each multi-day issue
 * renders once as a single spanning bar across the week rather than repeating in every day cell.
 */
export function buildWeekScheduleLanes(week: readonly MonthCell[], rows: readonly ScheduledCardRow[]): CalendarWeekLane[] {
  const first = week[0];
  const last = week[week.length - 1];
  if (first === undefined || last === undefined) return [];
  const weekStartMs = first.dayMs;
  const weekEndMs = last.dayMs;
  const colCount = week.length;

  const segments: CalendarWeekBar[] = [];
  for (const row of rows) {
    if (row.span.endMs < weekStartMs || row.span.startMs > weekEndMs) continue;
    const startCol = Math.max(0, Math.round((row.span.startMs - weekStartMs) / DAY_MS));
    const endCol = Math.min(colCount - 1, Math.round((row.span.endMs - weekStartMs) / DAY_MS));
    if (endCol < startCol) continue;
    segments.push({
      row,
      startCol,
      endCol,
      spanCols: endCol - startCol + 1,
      continuesLeft: row.span.startMs < weekStartMs,
      continuesRight: row.span.endMs > weekEndMs,
    });
  }

  segments.sort((a, b) => {
    const colDiff = a.startCol - b.startCol;
    return colDiff !== 0 ? colDiff : b.spanCols - a.spanCols;
  });

  const laneEnds: number[] = [];
  const packed: CalendarWeekBar[][] = [];
  for (const seg of segments) {
    const targetLane = laneEnds.findIndex((endCol) => endCol <= seg.startCol);
    if (targetLane === -1) {
      laneEnds.push(seg.endCol + 1);
      packed.push([seg]);
    } else {
      laneEnds[targetLane] = seg.endCol + 1;
      const bucket = packed[targetLane];
      if (bucket !== undefined) bucket.push(seg);
    }
  }

  return packed.map((bars, laneIdx) => {
    const slots: CalendarWeekSlot[] = [];
    let cursor = 0;
    for (const bar of bars) {
      if (bar.startCol > cursor) {
        slots.push({ kind: "gap", key: `gap-${cursor}-${bar.startCol}`, cols: bar.startCol - cursor });
      }
      slots.push({ kind: "bar", key: bar.row.card.id, bar });
      cursor = bar.endCol + 1;
    }
    if (cursor < colCount) {
      slots.push({ kind: "gap", key: `gap-${cursor}-${colCount}`, cols: colCount - cursor });
    }
    return { key: `lane-${laneIdx}`, slots };
  });
}
