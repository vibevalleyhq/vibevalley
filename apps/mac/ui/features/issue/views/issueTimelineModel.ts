import { cleanup } from "nsh";

import { t } from "@vibevalley/i18n";
import { ISSUE_STATUS_SPECS } from "@vibevalley/protocol";

import { mix, tone } from "../../../design/tone";
import type { Tone } from "../model/cards";
import { formatIsoDate } from "../model/meta";
import { type ScheduledCardRow, type TimelineDragMode, type TimelineScale, timelineScales } from "../model/schedule";

export const HEADER_HEIGHT = 42;
export const MONTH_LABEL_RESERVE = 104;
export const DRAG_ACTIVATION_PX = 4;
/** Keeps the horizontal scrollbar off the last lane. */
export const GRID_BOTTOM_GUTTER = 14;
/** A bar at least this wide keeps a truncated title inside instead of moving it to the right. */
export const BAR_TITLE_INSIDE_MIN = 160;
export const BAR_INNER_PADDING = 16;
export const BAR_INNER_GAP = 6;
export const TODAY_CHIP_HALF = 20;
export const TICK_WINDOW_OVERSCAN = 6;
export const ROW_WINDOW_OVERSCAN = 6;
const SCROLL_THROTTLE_MS = 32;

export interface ViewportWindow {
  readonly start: number;
  readonly end: number;
}

/** Half-open `[start, end)` slice covering `[offset, offset + viewportSize]` plus `overscan` items on each side. */
export function computeViewportWindow(offset: number, viewportSize: number, itemSize: number, totalCount: number, overscan: number): ViewportWindow {
  if (totalCount <= 0) return { start: 0, end: 0 };
  if (viewportSize <= 0 || itemSize <= 0) return { start: 0, end: totalCount };
  const clampedOffset = Math.max(0, offset);
  const start = Math.max(0, Math.floor(clampedOffset / itemSize) - overscan);
  const end = Math.min(totalCount, Math.ceil((clampedOffset + viewportSize) / itemSize) + overscan);
  return { start, end };
}

/** Day-tick label step per scale, so labels stay evenly spaced; month starts and today get their own markers. */
export const tickLabelStep: Record<TimelineScale, number> = { week: 1, month: 2, quarter: 7 };
export const tickLabelHalfWidth: Record<TimelineScale, number> = { week: 22, month: 8, quarter: 8 };

/** Rows arrive in depth-first order with `depth` set. */
export function visibleTreeRows<R extends { readonly issue: { readonly id: string }; readonly depth: number; readonly isParent: boolean }>(
  rows: readonly R[],
  collapsed: ReadonlySet<string>,
): R[] {
  const out: R[] = [];
  let hideBelow: number | undefined;
  for (const row of rows) {
    if (hideBelow !== undefined) {
      if (row.depth > hideBelow) continue;
      hideBelow = undefined;
    }
    out.push(row);
    if (row.isParent && collapsed.has(row.issue.id)) hideBelow = row.depth;
  }
  return out;
}

export const weekdayKeys = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"] as const;

export const scaleOptions = (): { value: TimelineScale; label: string }[] =>
  timelineScales.map((s) => ({
    value: s,
    label: t(`web.issue.timeline.scale.${s}`),
  }));

export function barToneOf(row: ScheduledCardRow): Tone {
  const spec = ISSUE_STATUS_SPECS[row.issue.status];
  if (spec.closed) return spec.tone;
  if (row.span.overdue) return "berry";
  // Work under way keeps its status tone; queued and draft bars take their priority's.
  if (spec.tone === "wheat" || spec.tone === "water") return spec.tone;
  if (row.issue.priority === "urgent") return "berry";
  if (row.issue.priority === "high") return "wheat";
  return "muted";
}

export function barFillColor(tName: Tone): string {
  switch (tName) {
    case "leaf":
      return mix("leaf", 0.22);
    case "wheat":
      return mix("wheat", 0.22);
    case "berry":
      return mix("berry", 0.2);
    case "water":
      return mix("water", 0.2);
    case "muted":
    case "faint":
      return mix("idle", 0.18);
  }
}

export function barBorderColor(tName: Tone, selected: boolean): string {
  if (selected) return tone("accent");
  switch (tName) {
    case "leaf":
      return mix("leaf", 0.65);
    case "wheat":
      return mix("wheat", 0.65);
    case "berry":
      return mix("berry", 0.65);
    case "water":
      return mix("water", 0.6);
    case "muted":
    case "faint":
      return tone("line-strong");
  }
}

export function formatDateSpan(startMs: number, endMs: number): string {
  const start = formatIsoDate(startMs);
  const end = formatIsoDate(endMs);
  return start === end ? start : `${start} -> ${end}`;
}

export function barTooltipText(row: ScheduledCardRow): string {
  const parts = [`#${row.issue.number} ${row.issue.title}`, `${t(`shared.status.${row.issue.status}`)} · ${formatDateSpan(row.span.startMs, row.span.endMs)}`];
  if (row.span.overdue) parts.push(t("web.issue.timeline.overdue"));
  if (row.span.rolledUp) parts.push(t("web.issue.timeline.rolledUp"));
  return parts.join("\n");
}

/** Tracks pending `requestAnimationFrame` callbacks under the active reactive owner and cancels them on cleanup. */
export function createFrameQueue() {
  let disposed = false;
  const pending = new Set<number>();
  const schedule = (fn: () => void) => {
    if (disposed) return;
    const id = requestAnimationFrame(() => {
      pending.delete(id);
      if (!disposed) fn();
    });
    pending.add(id);
  };
  const cancelAll = () => {
    disposed = true;
    for (const id of pending) cancelAnimationFrame(id);
    pending.clear();
  };
  cleanup(cancelAll);
  return { schedule, cancelAll };
}

/** Leading + trailing scroll throttle backed by `createFrameQueue` and `setTimeout`; cancels both on cleanup. */
export function createScrollThrottle(
  frames: ReturnType<typeof createFrameQueue>,
  onFlush: (value: number) => void,
  intervalMs = SCROLL_THROTTLE_MS,
  now: () => number = () => Date.now(),
) {
  let disposed = false;
  let pending: number | undefined;
  let frameQueued = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let lastFlushAt: number | undefined;

  const clearTimer = () => {
    if (timer !== undefined) {
      clearTimeout(timer);
      timer = undefined;
    }
  };

  const queueFrame = () => {
    if (disposed || frameQueued) return;
    frameQueued = true;
    frames.schedule(() => {
      frameQueued = false;
      if (disposed) return;
      const target = pending;
      pending = undefined;
      if (target !== undefined) {
        lastFlushAt = now();
        onFlush(target);
      }
    });
  };

  const push = (next: number) => {
    if (disposed) return;
    pending = Math.max(0, next);
    if (frameQueued || timer !== undefined) return;
    const elapsed = lastFlushAt === undefined ? intervalMs : now() - lastFlushAt;
    if (elapsed >= intervalMs) {
      queueFrame();
    } else {
      timer = setTimeout(() => {
        timer = undefined;
        if (!disposed && pending !== undefined) queueFrame();
      }, intervalMs - elapsed);
    }
  };

  const reset = () => {
    pending = undefined;
    clearTimer();
  };

  const cancel = () => {
    disposed = true;
    pending = undefined;
    frameQueued = false;
    clearTimer();
  };

  cleanup(cancel);
  return { push, reset, cancel };
}

export interface ActiveDragState {
  readonly issueId: string;
  readonly mode: TimelineDragMode;
  readonly deltaDays: number;
}
