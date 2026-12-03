import "../../../infra/polyfill";
import { describe, expect, test } from "nsh/test";

import type { BaseColumn, BaseRow } from "@vibevalley/protocol";
import { noteId } from "@vibevalley/protocol/schema";

import type { TimelineView } from "./baseModel";
import { buildShiftedTimelineCell, toVvTimelineProps } from "./baseTimelineAdapter";

const DAY_MS = 86_400_000;

function makeRow(id: string, start: string, end: string): BaseRow {
  return {
    id,
    noteId: noteId(`n-${id}`),
    createdAt: 0,
    updatedAt: 0,
    cells: {
      dates: { _tag: "dateRange", start, end },
    },
  };
}

describe("baseTimelineAdapter", () => {
  test("toVvTimelineProps converts TimelineView bars, daily ticks, weekend/month flags, and todayDay", () => {
    const minMs = Date.UTC(2026, 4, 30); // Sat May 30
    const maxMs = Date.UTC(2026, 5, 3); // Wed Jun 3 (4 days)
    const r1 = makeRow("r1", "2026-05-30", "2026-06-01");
    const r2 = makeRow("r2", "2026-06-01", "2026-06-02");
    const view: TimelineView = {
      dateColumnId: "dates",
      minMs,
      maxMs,
      ticks: [],
      bars: [
        { row: r1, title: "Alpha", startMs: Date.UTC(2026, 4, 30), endMs: Date.UTC(2026, 5, 2), dateLabel: "5/30–6/1", leftPct: 0, widthPct: 75 },
        { row: r2, title: "Beta", startMs: Date.UTC(2026, 5, 1), endMs: Date.UTC(2026, 5, 3), dateLabel: "6/1–6/2", leftPct: 50, widthPct: 50 },
      ],
    };

    const payload = toVvTimelineProps(view, {
      scale: "week",
      barTone: (row) => (row.id === "r1" ? "leaf" : "idle"),
      isSelected: (id) => id === "r2",
      nowMs: Date.UTC(2026, 5, 1, 12, 0, 0),
    });

    expect(payload.dayWidth).toBe(36);
    expect(payload.todayDay).toBe(2.5);
    expect(payload.ticks).toHaveLength(4);
    expect(payload.ticks[0]).toEqual({ dayIndex: 0, label: "30", monthLabel: "2026-05", weekend: true, today: null });
    expect(payload.ticks[1]).toEqual({ dayIndex: 1, label: "31", monthLabel: null, weekend: true, today: null });
    expect(payload.ticks[2]).toEqual({ dayIndex: 2, label: "1", monthLabel: "2026-06", weekend: null, today: true });
    expect(payload.ticks[3]).toEqual({ dayIndex: 3, label: "2", monthLabel: null, weekend: null, today: null });

    expect(payload.items).toEqual([
      { id: "r1", title: "Alpha", subtitle: "5/30–6/1", startDay: 0, durationDays: 3, tone: "leaf", selected: null },
      { id: "r2", title: "Beta", subtitle: "6/1–6/2", startDay: 2, durationDays: 2, tone: "muted", selected: true },
    ]);
  });

  test("toVvTimelineProps handles month scale and empty bars cleanly", () => {
    const empty = toVvTimelineProps(
      { dateColumnId: undefined, minMs: 0, maxMs: 0, ticks: [], bars: [] },
      { scale: "month", barTone: () => "idle", isSelected: () => false },
    );
    expect(empty).toEqual({ items: [], ticks: [], dayWidth: 18, todayDay: null });
  });

  test("buildShiftedTimelineCell shifts dateRange and text date cells by deltaDays", () => {
    const startMs = Date.UTC(2026, 5, 1);
    const endMs = Date.UTC(2026, 5, 4); // inclusive 2026-06-01..2026-06-03
    const row = makeRow("r1", "2026-06-01", "2026-06-03");
    const bar = { row, title: "Alpha", startMs, endMs, dateLabel: "6/1–6/3", leftPct: 0, widthPct: 50 };
    const rangeCol: BaseColumn = { id: "dates", name: "Dates", kind: "date", constraints: { isRange: true } };

    expect(buildShiftedTimelineCell(bar, 0, "dates", rangeCol)).toBeUndefined();
    expect(buildShiftedTimelineCell(bar, 2, "dates", rangeCol)).toEqual({
      _tag: "dateRange",
      start: "2026-06-03",
      end: "2026-06-05",
    });

    const singleDayBar = {
      row: { ...row, cells: { due: { _tag: "text" as const, value: "2026-06-01" } } },
      title: "Due",
      startMs,
      endMs: startMs + DAY_MS,
      dateLabel: "6/1",
      leftPct: 0,
      widthPct: 25,
    };
    const textCol: BaseColumn = { id: "due", name: "Due", kind: "date" };
    expect(buildShiftedTimelineCell(singleDayBar, -1, "due", textCol)).toEqual({
      _tag: "text",
      value: "2026-05-31",
    });
  });
});
