// Board slices for hand-written test issues. The real BoardSummary comes from crates/core (status.rs `board_summary`);
// tests that care about a card's kind, preview or schedule say so in `card`, the rest get the plain reading below.
import {
  DEFAULT_ORCHESTRATOR,
  ISSUE_STATUS_SPECS,
  type BoardIssueSummary,
  type BoardSlice,
  type BoardSummary,
  type Issue,
  type IssueHistory,
  type Session,
} from "@vibevalley/protocol";

export type SampleCards = Readonly<Record<string, Partial<BoardIssueSummary>>>;

/** A summary for `issue` among `issues`: its status lane, a family when it has children, the orchestrator's when assigned to it, a todo until it ran once. */
function sampleIssueSummary(issue: Issue, issues: readonly Issue[], card: Partial<BoardIssueSummary> = {}): BoardIssueSummary {
  const children = issues.filter((i) => i.parent === issue.id);
  const ran = issue.assignments.some((a) => a.executions.length > 0);
  const orchestrated = issue.assignments.findLast((a) => a.endedAt === undefined)?.agent === DEFAULT_ORCHESTRATOR;
  return {
    lane: issue.status,
    cardKind: children.length > 0 ? "family" : orchestrated ? "orchestrator" : ran ? "issue" : "todo",
    familyDone: children.filter((c) => ISSUE_STATUS_SPECS[c.status].closed).length,
    familyTotal: children.length,
    ...card,
  };
}

function sampleBoardSummary(issues: readonly Issue[], cards: SampleCards = {}, todayDayMs = 0): BoardSummary {
  const laneCounts = { backlog: 0, todo: 0, inProgress: 0, inReview: 0, done: 0, canceled: 0 };
  const byIssue: Record<string, BoardIssueSummary> = {};
  for (const issue of issues) {
    const summary = sampleIssueSummary(issue, issues, cards[issue.id]);
    byIssue[issue.id] = summary;
    if (summary.lane === "in_progress") laneCounts.inProgress++;
    else if (summary.lane === "in_review") laneCounts.inReview++;
    else laneCounts[summary.lane]++;
  }
  // The tags in the order they first appear: enough for pickers in tests (the server ranks them by use).
  const tags = [...new Set(issues.flatMap((i) => i.tags ?? []).map((tag) => tag.trim()))].filter((tag) => tag !== "");
  return { laneCounts, runningSlots: 0, maxRunning: 6, byIssue, schedule: { todayDayMs, scheduled: [], unscheduledIds: issues.map((i) => i.id) }, tags };
}

export const sampleBoardSlice = (issues: Issue[], seq = 1, cards: SampleCards = {}): BoardSlice => ({
  seq,
  issues,
  boardSummary: sampleBoardSummary(issues, cards),
});

/** `board` holding `issues` instead: the summaries it has stay, issues new to it get the plain reading. */
export const withBoardIssues = (board: BoardSlice, issues: Issue[]): BoardSlice => ({
  ...board,
  issues,
  boardSummary: sampleBoardSummary(issues, board.boardSummary.byIssue, board.boardSummary.schedule.todayDayMs),
});

/** History rows for `issues`, their sessions picked out of `sessions`. */
export const sampleHistory = (issues: readonly Issue[], sessions: readonly Session[] = [], cards: SampleCards = {}): IssueHistory[] =>
  issues.map((issue) => ({
    issue,
    summary: sampleIssueSummary(issue, issues, cards[issue.id]),
    sessions: sessions.filter((s) => issue.assignments.some((a) => a.executions.some((e) => e.session === s.id))),
    missingSessions: [],
  }));
