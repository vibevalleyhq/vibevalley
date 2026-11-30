import "../../../infra/polyfill";
import { expect, test } from "nsh/test";

import { DAY_MS, type BoardSummary, type Issue, type IssueScheduleSpan } from "@vibevalley/protocol";
import { issueId } from "@vibevalley/protocol/schema";

import { sampleHistory } from "../../../fixtures/board";
import { movesFrom } from "../../../fixtures/issueMoves";
import { Registry } from "../../../infra/state/atom";
import { buildWeekScheduleLanes } from "../views/calendarLayout";
import { buildCards } from "./cards";
import { boardLook, defaultFields, defaultLook, formatCompactDateLabel, isLookCustomized, resetBoardLook, toggleBoardField } from "./display";
import { buildMonthGrid, buildScheduleForCards, groupScheduledByDay, shiftIssueDates, shiftMonth } from "./schedule";

function issueStub(overrides: Partial<Omit<Issue, "id">> & { id: string; number: number }): Issue {
  return {
    bodyNoteId: `note_${overrides.id}` as Issue["bodyNoteId"],
    title: `Issue ${overrides.number}`,
    description: "",
    mandate: { strength: "explicit", maxBotReviewRounds: 0, autoSubmitPr: false },
    status: "todo",
    moves: movesFrom("todo", ["in_progress", "done", "canceled"]),
    priority: "medium",
    deliver: "change",
    criteria: [],
    checks: [],
    questions: [],
    findings: [],
    assignments: [],
    blockedBy: [],
    createdAt: Date.UTC(2026, 10, 1),
    stage: { state: "draft", acts: [] },
    ...overrides,
    id: issueId(overrides.id),
  };
}

function summaryForSpan(issue: Issue, startMs: number, endMs: number, todayDayMs: number): BoardSummary {
  const durationDays = Math.round((endMs - startMs) / 86_400_000) + 1;
  const span = {
    startMs,
    endMs,
    durationDays,
    hasExplicitStart: true,
    hasExplicitDue: true,
    rolledUp: false,
    overdue: false,
  };
  return {
    laneCounts: { backlog: 0, todo: 1, inProgress: 0, inReview: 0, done: 0, canceled: 0 },
    runningSlots: 0,
    maxRunning: 3,
    tags: [],
    byIssue: {
      [issue.id]: {
        lane: "todo",
        cardKind: "todo",
        familyDone: 0,
        familyTotal: 0,
        schedule: span,
      },
    },
    schedule: {
      todayDayMs,
      scheduled: [{ issueId: issue.id, span, depth: 0, isParent: false, childCount: 0 }],
      unscheduledIds: [],
    },
  };
}

test("buildScheduleForCards generates scale ticks and month bands across week, month, and quarter scales", () => {
  const now = Date.UTC(2026, 10, 20);
  const start = Date.UTC(2026, 10, 20);
  const end = Date.UTC(2026, 11, 10);
  const issue = issueStub({
    id: "i-1",
    number: 1,
    startAt: start,
    dueAt: end,
  });
  const summary = summaryForSpan(issue, start, end, now);
  const cards = buildCards(sampleHistory([issue], [], summary.byIssue), undefined);

  const weekGrid = buildScheduleForCards(cards, "week", summary.schedule);
  expect(weekGrid.totalDays).toBeGreaterThanOrEqual(28);
  expect(weekGrid.ticks.some((t) => t.isToday)).toBe(true);
  expect(weekGrid.months.length).toBeGreaterThanOrEqual(2);

  const quarterGrid = buildScheduleForCards(cards, "quarter", summary.schedule);
  expect(quarterGrid.totalDays).toBeGreaterThanOrEqual(98);
  expect(quarterGrid.ticks[0]?.isMonday).toBe(true);
});

test("buildScheduleForCards places only what the server schedules, and draws no axis before the board arrives", () => {
  const now = Date.UTC(2026, 10, 20);
  const start = Date.UTC(2026, 10, 10);
  const dated = issueStub({ id: "i-dated", number: 2, startAt: start, dueAt: Date.UTC(2026, 10, 12) });
  const undated = issueStub({ id: "i-undated", number: 3 });
  const summary = summaryForSpan(dated, start, Date.UTC(2026, 10, 12), now);
  const cards = buildCards(sampleHistory([dated, undated], [], summary.byIssue), undefined);
  const grid = buildScheduleForCards(cards, "month", summary.schedule);
  expect(grid.rows.map((r) => r.issue.id)).toEqual([dated.id]);
  expect(grid.rows[0]?.span).toBe(summary.byIssue[dated.id]?.schedule);
  expect(grid.unscheduled.map((c) => c.issue.id)).toEqual([undated.id]);

  const loading = buildScheduleForCards(cards, "month", undefined);
  expect(loading.rows).toEqual([]);
  expect(loading.ticks).toEqual([]);
  expect(loading.unscheduled.length).toBe(2);
});

test("buildMonthGrid creates Mon-Sun calendar grids and groupScheduledByDay maps multi-day spans", () => {
  // November 2026 starts on Sunday (Nov 1, 2026 -> 6 leading days Mon..Sat of Oct).
  const now = Date.UTC(2026, 10, 26);
  const grid = buildMonthGrid(2026, 11, now);
  expect(grid.year).toBe(2026);
  expect(grid.month).toBe(11);
  expect(grid.weeks.length).toBe(6);
  expect(grid.cells[0]?.dateKey).toBe("2026-10-26");
  expect(grid.cells[0]?.inMonth).toBe(false);
  expect(grid.cells[6]?.dateKey).toBe("2026-11-01");
  expect(grid.cells[6]?.inMonth).toBe(true);
  expect(grid.cells.find((c) => c.dateKey === "2026-11-26")?.isToday).toBe(true);

  const next = shiftMonth(2026, 12, 1);
  expect(next).toEqual({ year: 2027, month: 1 });
  const prev = shiftMonth(2026, 1, -1);
  expect(prev).toEqual({ year: 2025, month: 12 });

  const start = Date.UTC(2026, 10, 25);
  const end = Date.UTC(2026, 10, 27);
  const spanIssue = issueStub({
    id: "i-cal",
    number: 25,
    startAt: start,
    dueAt: end,
  });
  const summary = summaryForSpan(spanIssue, start, end, now);
  const cards = buildCards(sampleHistory([spanIssue], [], summary.byIssue), undefined);
  const gridSchedule = buildScheduleForCards(cards, "month", summary.schedule);
  const byDay = groupScheduledByDay(grid, gridSchedule.rows);
  expect(byDay.get("2026-11-24")).toEqual([]);
  expect(byDay.get("2026-11-25")?.length).toBe(1);
  expect(byDay.get("2026-11-26")?.length).toBe(1);
  expect(byDay.get("2026-11-27")?.length).toBe(1);
  expect(byDay.get("2026-11-28")).toEqual([]);
});

test("shiftIssueDates moves the dates a span has, and both ends of a rolled-up span", () => {
  const d1 = Date.UTC(2026, 10, 26);
  const d2 = Date.UTC(2026, 10, 29);
  const span = (more: Partial<IssueScheduleSpan>): IssueScheduleSpan => ({
    startMs: d1,
    endMs: d2,
    durationDays: 4,
    hasExplicitStart: false,
    hasExplicitDue: false,
    rolledUp: false,
    overdue: false,
    ...more,
  });
  expect(shiftIssueDates(span({ hasExplicitStart: true, hasExplicitDue: true }), 1)).toEqual({ startAt: d1 + DAY_MS, dueAt: d2 + DAY_MS });
  expect(shiftIssueDates(span({ startMs: d2, hasExplicitDue: true }), -2)).toEqual({ dueAt: d2 - 2 * DAY_MS });
  expect(shiftIssueDates(span({ rolledUp: true }), 1)).toEqual({ startAt: d1 + DAY_MS, dueAt: d2 + DAY_MS });
});

test("boardLook preserves valid timeline/calendar views and falls back for unknown views", () => {
  const reg1 = new Registry();
  boardLook.inRegistry(reg1).set({ ...defaultLook, view: "timeline", grouping: "status", ordering: "manual" });
  expect(boardLook.inRegistry(reg1).get().view).toBe("timeline");
  boardLook.inRegistry(reg1).set({ ...defaultLook, view: "calendar", grouping: "status", ordering: "manual" });
  expect(boardLook.inRegistry(reg1).get().view).toBe("calendar");

  boardLook.inRegistry(reg1).set({ ...defaultLook, groupBy: "owner", hierarchy: "parents_only" });
  expect(boardLook.inRegistry(reg1).get().groupBy).toBe("owner");
  expect(boardLook.inRegistry(reg1).get().hierarchy).toBe("parents_only");

  localStorage.setItem(
    "vibevalley.board.look",
    JSON.stringify({ view: "unknown_view", grouping: "status", ordering: "manual", groupBy: "bad", hierarchy: "bad" }),
  );
  const reg2 = new Registry();
  expect(boardLook.inRegistry(reg2).get().view).toBe("board");
  expect(boardLook.inRegistry(reg2).get().groupBy).toBe("none");
  expect(boardLook.inRegistry(reg2).get().hierarchy).toBe("all");
  expect(boardLook.inRegistry(reg2).get().density).toBe("comfortable");
  expect(boardLook.inRegistry(reg2).get().fields).toEqual(defaultFields);
});

test("boardLook upgrades legacy/partial JSON cleanly and DisplayMenu helpers toggle and reset fields", () => {
  localStorage.setItem(
    "vibevalley.board.look",
    JSON.stringify({ view: "list", grouping: "repo", ordering: "priority", fields: { repo: false, preview: "bad" } }),
  );
  const reg = new Registry();
  const upgraded = boardLook.inRegistry(reg).get();
  expect(upgraded).toEqual({
    view: "list",
    grouping: "repo",
    ordering: "priority",
    groupBy: "none",
    hierarchy: "all",
    density: "comfortable",
    fields: { ...defaultFields, repo: false, preview: true },
  });

  expect(isLookCustomized(defaultLook)).toBe(false);
  expect(isLookCustomized({ ...defaultLook, view: "timeline" })).toBe(false);
  expect(isLookCustomized({ ...defaultLook, density: "compact" })).toBe(true);

  const toggled = toggleBoardField({ ...defaultLook, view: "timeline", density: "compact" }, "tags");
  expect(toggled.fields.tags).toBe(false);
  expect(isLookCustomized(toggled)).toBe(true);
  expect(resetBoardLook(toggled)).toEqual({ ...defaultLook, view: "timeline" });

  expect(formatCompactDateLabel({ startAt: Date.UTC(2026, 10, 5), dueAt: Date.UTC(2026, 10, 26) })).toBe("11-26");
  expect(formatCompactDateLabel({ startAt: Date.UTC(2026, 10, 5) })).toBe("11-05");
  expect(formatCompactDateLabel({})).toBeUndefined();
});

test("buildWeekScheduleLanes renders each multi-day issue once as a spanning bar and packs non-overlapping bars into the same lane", () => {
  const today = Date.UTC(2026, 10, 18); // Wed Nov 18, 2026 (week: Nov 16 Mon .. Nov 22 Sun)
  const mon = Date.UTC(2026, 10, 16);
  const tue = Date.UTC(2026, 10, 17);
  const thu = Date.UTC(2026, 10, 19);
  const fri = Date.UTC(2026, 10, 20);
  const nextTue = Date.UTC(2026, 10, 24);

  const i1 = issueStub({ id: "i-1", number: 1, title: "Tue-Thu", startAt: tue, dueAt: thu });
  const i2 = issueStub({ id: "i-2", number: 2, title: "Fri-NextTue", startAt: fri, dueAt: nextTue });
  const i3 = issueStub({ id: "i-3", number: 3, title: "Mon-Fri", startAt: mon, dueAt: fri });

  const spanOf = (startMs: number, endMs: number): IssueScheduleSpan => ({
    startMs,
    endMs,
    durationDays: Math.round((endMs - startMs) / DAY_MS) + 1,
    hasExplicitStart: true,
    hasExplicitDue: true,
    rolledUp: false,
    overdue: false,
  });

  const summary: BoardSummary = {
    laneCounts: { backlog: 1, todo: 2, inProgress: 0, inReview: 0, done: 0, canceled: 0 },
    runningSlots: 0,
    maxRunning: 3,
    tags: [],
    byIssue: {
      [i1.id]: { lane: "todo", cardKind: "todo", familyDone: 0, familyTotal: 0, schedule: spanOf(tue, thu) },
      [i2.id]: { lane: "todo", cardKind: "todo", familyDone: 0, familyTotal: 0, schedule: spanOf(fri, nextTue) },
      [i3.id]: { lane: "backlog", cardKind: "todo", familyDone: 0, familyTotal: 0, schedule: spanOf(mon, fri) },
    },
    schedule: {
      todayDayMs: today,
      scheduled: [
        { issueId: i3.id, span: spanOf(mon, fri), depth: 0, isParent: false, childCount: 0 },
        { issueId: i1.id, span: spanOf(tue, thu), depth: 0, isParent: false, childCount: 0 },
        { issueId: i2.id, span: spanOf(fri, nextTue), depth: 0, isParent: false, childCount: 0 },
      ],
      unscheduledIds: [],
    },
  };

  const cards = buildCards(sampleHistory([i1, i2, i3], [], summary.byIssue), undefined);
  const gridSchedule = buildScheduleForCards(cards, "month", summary.schedule);
  const monthGrid = buildMonthGrid(2026, 11, today);
  const targetWeek = monthGrid.weeks.find((w) => w.some((c) => c.dateKey === "2026-11-18"))!;
  const lanes = buildWeekScheduleLanes(targetWeek, gridSchedule.rows);

  // i3 (Mon-Fri, cols 0..4) and i2 (Fri-Sun, cols 4..6) overlap on Fri, so i2 packs into lane 1 with i1?
  // Wait: i3 is cols 0..4, i1 is cols 1..3 (overlaps i3), i2 is cols 4..6 (overlaps i3 on col 4, does NOT overlap i1!).
  // So lane 0 = [i3 (0..4), gap(2)]; lane 1 = [gap(1), i1 (1..3), i2 (4..6)].
  expect(lanes.length).toBe(2);
  const allBars = lanes.flatMap((l) => l.slots.filter((s) => s.kind === "bar").map((s) => s.bar));
  expect(allBars.length).toBe(3);
  const bar3 = allBars.find((b) => b.row.issue.id === i3.id)!;
  expect(bar3.startCol).toBe(0);
  expect(bar3.endCol).toBe(4);
  expect(bar3.spanCols).toBe(5);
  expect(bar3.continuesLeft).toBe(false);
  expect(bar3.continuesRight).toBe(false);

  const bar2 = allBars.find((b) => b.row.issue.id === i2.id)!;
  expect(bar2.startCol).toBe(4);
  expect(bar2.endCol).toBe(6);
  expect(bar2.spanCols).toBe(3);
  expect(bar2.continuesLeft).toBe(false);
  expect(bar2.continuesRight).toBe(true);
});
