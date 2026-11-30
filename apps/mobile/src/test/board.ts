import type { BoardSummary } from "@vibevalley/protocol";

/** The phone reads no board summary, but a board slice always carries one. */
export const emptyBoardSummary: BoardSummary = {
  laneCounts: { backlog: 0, todo: 0, inProgress: 0, inReview: 0, done: 0, canceled: 0 },
  runningSlots: 0,
  maxRunning: 6,
  tags: [],
  byIssue: {},
  schedule: { todayDayMs: 0, scheduled: [], unscheduledIds: [] },
};
