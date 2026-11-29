import { readFileSync } from "node:fs";

import { describe, expect, test } from "vite-plus/test";

import { buildBaseGroups, computeBaseSummaries, projectBaseTimeline, type BaseTimelineSpan } from "../note/base";
import type { BaseColumn, BaseGroupSnapshot, BaseRow, BaseSummaryConfig, BaseSummaryResult } from "../note/shapes.gen";

interface BaseGoldenFixture {
  readonly columns: BaseColumn[];
  readonly rows: BaseRow[];
  readonly groupsKeepEmpty: BaseGroupSnapshot[];
  readonly groupsHideEmpty: BaseGroupSnapshot[];
  readonly summaryConfigs: BaseSummaryConfig[];
  readonly summaries: BaseSummaryResult[];
  readonly timelineWeek: BaseTimelineSpan;
  readonly timelineMonth: BaseTimelineSpan;
}

const fixture = JSON.parse(readFileSync(new URL("./base.golden.json", import.meta.url), "utf8")) as BaseGoldenFixture;

describe("Base multi-view SSOT rules (shared Rust/TS golden)", () => {
  test("buildBaseGroups matches Rust canonical grouping with and without empty options", () => {
    expect(buildBaseGroups(fixture.columns, fixture.rows, "status", false)).toEqual(fixture.groupsKeepEmpty);
    expect(buildBaseGroups(fixture.columns, fixture.rows, "status", true)).toEqual(fixture.groupsHideEmpty);
    expect(buildBaseGroups(fixture.columns, fixture.rows, undefined, false)).toEqual([]);
  });

  test("computeBaseSummaries matches Rust canonical summary aggregations", () => {
    expect(computeBaseSummaries(fixture.rows, fixture.summaryConfigs)).toEqual(fixture.summaries);
  });

  test("projectBaseTimeline matches Rust canonical week and month spans", () => {
    const week = projectBaseTimeline(fixture.rows, fixture.columns, "week");
    expect(week.dateColumnId).toBe(fixture.timelineWeek.dateColumnId);
    expect(week.minMs).toBe(fixture.timelineWeek.minMs);
    expect(week.maxMs).toBe(fixture.timelineWeek.maxMs);
    expect(week.ticks.map((t) => ({ key: t.key, label: t.label }))).toEqual(fixture.timelineWeek.ticks.map((t) => ({ key: t.key, label: t.label })));
    week.ticks.forEach((tick, i) => expect(tick.leftPct).toBeCloseTo(fixture.timelineWeek.ticks[i]!.leftPct, 6));
    expect(week.bars).toHaveLength(fixture.timelineWeek.bars.length);
    week.bars.forEach((bar, i) => {
      const want = fixture.timelineWeek.bars[i]!;
      expect({ rowId: bar.rowId, startMs: bar.startMs, endMs: bar.endMs }).toEqual({
        rowId: want.rowId,
        startMs: want.startMs,
        endMs: want.endMs,
      });
      expect(bar.leftPct).toBeCloseTo(want.leftPct, 6);
      expect(bar.widthPct).toBeCloseTo(want.widthPct, 6);
    });

    const month = projectBaseTimeline(fixture.rows, fixture.columns, "month");
    expect(month.minMs).toBe(fixture.timelineMonth.minMs);
    expect(month.maxMs).toBe(fixture.timelineMonth.maxMs);
    expect(month.ticks.map((t) => ({ key: t.key, label: t.label }))).toEqual(fixture.timelineMonth.ticks.map((t) => ({ key: t.key, label: t.label })));
    month.bars.forEach((bar, i) => {
      const want = fixture.timelineMonth.bars[i]!;
      expect(bar.leftPct).toBeCloseTo(want.leftPct, 6);
      expect(bar.widthPct).toBeCloseTo(want.widthPct, 6);
    });

    expect(projectBaseTimeline([], fixture.columns, "week")).toEqual({
      dateColumnId: "window",
      minMs: 0,
      maxMs: 86_400_000 * 7,
      ticks: [],
      bars: [],
    });
  });
});
