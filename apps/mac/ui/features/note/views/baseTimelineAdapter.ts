import { BASE_DATE_RANGE_SEPARATORS, type BaseCellValue, type BaseColumn, type BaseRow } from "@vibevalley/protocol";

import type { DotTone } from "../../../design/Tag";
import type { VvTimelineItem, VvTimelineTick } from "../../../infra/rich";
import type { TimelineView } from "./baseModel";

const DAY_MS = 86_400_000;
const MAX_TIMELINE_TICKS = 730;

export interface NativeTimelinePayload {
  readonly items: VvTimelineItem[];
  readonly ticks: VvTimelineTick[];
  readonly dayWidth: number;
  readonly todayDay: number | null;
}

function formatUtcIsoDay(ms: number): string {
  const d = new Date(ms);
  const y = d.getUTCFullYear();
  const m = String(d.getUTCMonth() + 1).padStart(2, "0");
  const day = String(d.getUTCDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

function mapDotToneToTimelineTone(dotTone: DotTone): string {
  switch (dotTone) {
    case "leaf":
    case "wheat":
    case "berry":
    case "water":
      return dotTone;
    case "idle":
    case "muted":
    case "faint":
      return "muted";
  }
}

/** Converts a server `TimelineView` into typed `VvTimeline` props without JSON serialization. */
export function toVvTimelineProps(
  data: TimelineView,
  options: {
    readonly scale: "week" | "month";
    readonly barTone: (row: BaseRow) => DotTone;
    readonly isSelected: (rowId: string) => boolean;
    readonly nowMs?: number;
  },
): NativeTimelinePayload {
  const dayWidth = options.scale === "week" ? 36 : 18;
  if (data.bars.length === 0 || data.maxMs <= data.minMs) {
    return { items: [], ticks: [], dayWidth, todayDay: null };
  }

  const totalDays = Math.max(1, Math.min(MAX_TIMELINE_TICKS, Math.ceil((data.maxMs - data.minMs) / DAY_MS)));
  const nowMs = options.nowMs ?? Date.now();
  const todayUtcDay = formatUtcIsoDay(nowMs);
  const rawTodayOffset = (nowMs - data.minMs) / DAY_MS;
  const todayDay = rawTodayOffset >= 0 && rawTodayOffset <= totalDays ? rawTodayOffset : null;

  const ticks: VvTimelineTick[] = [];
  for (let i = 0; i < totalDays; i += 1) {
    const ms = data.minMs + i * DAY_MS;
    const d = new Date(ms);
    const dayOfWeek = d.getUTCDay();
    const dayOfMonth = d.getUTCDate();
    const isWeekend = dayOfWeek === 0 || dayOfWeek === 6;
    const isToday = formatUtcIsoDay(ms) === todayUtcDay;
    const showMonth = i === 0 || dayOfMonth === 1;
    ticks.push({
      dayIndex: i,
      label: String(dayOfMonth),
      monthLabel: showMonth ? `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, "0")}` : null,
      weekend: isWeekend ? true : null,
      today: isToday ? true : null,
    });
  }

  const items: VvTimelineItem[] = data.bars.map((bar) => {
    const startDay = Math.max(0, (bar.startMs - data.minMs) / DAY_MS);
    const durationDays = Math.max(1, (bar.endMs - bar.startMs) / DAY_MS);
    return {
      id: bar.row.id,
      title: bar.title,
      subtitle: bar.dateLabel,
      startDay,
      durationDays,
      tone: mapDotToneToTimelineTone(options.barTone(bar.row)),
      selected: options.isSelected(bar.row.id) ? true : null,
    };
  });

  return { items, ticks, dayWidth, todayDay };
}

/** Computes the shifted Base cell value when `VvTimeline.onShiftItem` moves a bar by `deltaDays`. */
export function buildShiftedTimelineCell(
  bar: TimelineView["bars"][number],
  deltaDays: number,
  dateColumnId: string,
  column: BaseColumn | undefined,
): BaseCellValue | undefined {
  if (!Number.isFinite(deltaDays) || deltaDays === 0) return undefined;
  const rounded = Math.round(deltaDays);
  if (rounded === 0) return undefined;
  const nextStart = bar.startMs + rounded * DAY_MS;
  const nextEnd = Math.max(nextStart, bar.endMs - DAY_MS + rounded * DAY_MS);
  const start = formatUtcIsoDay(nextStart);
  const end = formatUtcIsoDay(nextEnd);
  if (column?.constraints?.isRange === true || bar.row.cells[dateColumnId]?._tag === "dateRange") {
    return { _tag: "dateRange", start, end };
  }
  return { _tag: "text", value: start === end ? start : `${start} ${BASE_DATE_RANGE_SEPARATORS[0]} ${end}` };
}
