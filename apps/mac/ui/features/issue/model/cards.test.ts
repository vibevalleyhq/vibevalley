import "../../../infra/polyfill";
import { expect, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { Issue, IssueId, IssueStageKind, IssueStatus, Session, SessionId, SessionView } from "@vibevalley/protocol";

import { sampleBoardSlice } from "../../../fixtures/board";
import { movesFrom } from "../../../fixtures/issueMoves";
import { fixHrefOf } from "../../../infra/readiness";
import {
  type BoardCard,
  cardLivePulse,
  cardLook,
  cardMatchesPulseFilter,
  cardMove,
  cardUrgencyTone,
  filterShows,
  historyKey,
  noFilter,
  pulseSummary,
} from "./cards";
import { issueState } from "./overview";

function makeIssue(id: string, state: IssueStageKind): Issue {
  return {
    id: id as IssueId,
    number: 1,
    bodyNoteId: `note_${id}` as Issue["bodyNoteId"],
    title: id,
    description: "",
    mandate: { strength: "explicit", maxBotReviewRounds: 0, autoSubmitPr: false },
    status: state === "reviewing" ? "in_review" : state === "done" ? "done" : state === "canceled" ? "canceled" : "in_progress",
    moves: [],
    priority: "medium",
    deliver: "change",
    repo: "vibevalley",
    questions: [],
    findings: [],
    assignments: [],
    blockedBy: [],
    createdAt: 1_000,
    stage: { state, acts: [] },
  };
}

const dummySession: Session = {
  id: "s1" as SessionId,
  controller: "issueBoard",
  role: "worker",
  name: "老周",
  profile: "laozhou",
  runtime: "claude",
  policy: { kind: "sandboxDir" },
  bindings: [],
  phase: { _tag: "resting" },
  hiredAt: 1_000,
  brief: "",
  runs: 1,
};

test("cardUrgencyTone maps user-blocking stages to wheat/berry and non-blocking cards to undefined", () => {
  const issueCard = (state: IssueStageKind): BoardCard => ({
    kind: "issue",
    id: state,
    lane: state === "reviewing" ? "in_review" : "in_progress",
    issue: makeIssue(state, state),
    sessions: [dummySession],
    tag: "working",
  });

  expect(cardUrgencyTone(issueCard("asking"))).toBe("wheat");
  expect(cardUrgencyTone(issueCard("reviewing"))).toBeUndefined();
  expect(cardUrgencyTone({ ...issueCard("reviewing"), lane: "in_progress" })).toBe("wheat");
  expect(cardUrgencyTone(issueCard("stuck"))).toBe("berry");
  expect(cardUrgencyTone(issueCard("working"))).toBeUndefined();
  expect(cardUrgencyTone(issueCard("draft"))).toBeUndefined();
  expect(cardUrgencyTone(issueCard("queued"))).toBeUndefined();
  expect(cardUrgencyTone(issueCard("done"))).toBeUndefined();
  expect(cardUrgencyTone(issueCard("canceled"))).toBeUndefined();

  expect(cardUrgencyTone({ kind: "todo", id: "t1", lane: "todo", issue: makeIssue("t1", "asking") })).toBeUndefined();
  expect(cardUrgencyTone({ kind: "orchestrator", id: "o1", lane: "in_progress", issue: makeIssue("o1", "working") })).toBeUndefined();
  expect(cardUrgencyTone({ kind: "missing", id: "m1", lane: "in_progress", issue: makeIssue("m1", "working"), missing: ["s1"] })).toBe("berry");
  expect(cardUrgencyTone({ kind: "family", id: "f1", lane: "in_review", issue: makeIssue("f1", "reviewing"), children: [] })).toBeUndefined();
  expect(cardUrgencyTone({ kind: "family", id: "f2", lane: "in_review", issue: makeIssue("f2", "stuck"), children: [] })).toBe("berry");
});

test("cardLook and issueState preserve full titles over 40 chars and quiet draft flags", () => {
  setLocale("zh");
  const longTitle = "Polish mobile responsive layout for remote worktree session view";
  const activeIssue: Issue = {
    ...makeIssue("i-long", "working"),
    title: longTitle,
  };
  const card: BoardCard = {
    kind: "issue",
    id: activeIssue.id,
    lane: "in_progress",
    issue: activeIssue,
    sessions: [dummySession],
    tag: "working",
  };
  expect(cardLook(card, (id) => id, [activeIssue], 2_000).title).toBe(longTitle);
  expect(issueState(activeIssue, [dummySession], undefined, [activeIssue]).title).toBe(longTitle);

  const draftIssue: Issue = {
    ...makeIssue("i-draft", "draft"),
    status: "backlog",
  };
  const draftLook = cardLook({ kind: "todo", id: draftIssue.id, lane: "backlog", issue: draftIssue }, (id) => id, [draftIssue], 2_000);
  expect(draftLook.flags).toEqual([]);

  const queuedIssue: Issue = {
    ...makeIssue("i-queued", "queued"),
    status: "todo",
    queuedAt: 1_500,
  };
  const queuedLook = cardLook({ kind: "todo", id: queuedIssue.id, lane: "todo", issue: queuedIssue }, (id) => id, [queuedIssue], 2_000);
  expect(queuedLook.flags).toEqual([{ text: t("web.issue.card.queued"), tone: "water" }]);

  const nonSessionReview: Issue = {
    ...makeIssue("i-review-todo", "draft"),
    status: "in_review",
  };
  const reviewTodoLook = cardLook({ kind: "todo", id: nonSessionReview.id, lane: "in_review", issue: nonSessionReview }, (id) => id, [nonSessionReview], 2_000);
  expect(reviewTodoLook.flags).toEqual([]);
});

test("fixHrefOf maps typed Missing remediation codes to settings routes", () => {
  expect(fixHrefOf("deepseekKey")).toBe("/settings/providers");
  expect(fixHrefOf("binding")).toBe("/settings/models");
  expect(fixHrefOf(undefined)).toBeUndefined();
});

test("historyKey ignores unrelated board seq bumps and tracks issue status or session changes", () => {
  const backlogIssue: Issue = { ...makeIssue("i-draft", "draft"), status: "backlog" };
  const doneIssue: Issue = { ...backlogIssue, status: "done" };
  const k1 = historyKey(sampleBoardSlice([backlogIssue], 1), []);
  const k2 = historyKey(sampleBoardSlice([backlogIssue], 2), []);
  const k3 = historyKey(sampleBoardSlice([doneIssue], 2), []);
  expect(k1).toBe(k2);
  expect(k2).not.toBe(k3);
  expect(historyKey(undefined, [])).toBe("");
});

test("cardMove allows dragging across all 6 status lanes; backlog->todo is a plain move until an agent is assigned", () => {
  const backlogCard: BoardCard = {
    kind: "todo",
    id: "i-todo",
    lane: "backlog",
    issue: { ...makeIssue("i-todo", "draft"), status: "backlog", moves: movesFrom("backlog", ["todo", "in_progress", "in_review", "done", "canceled"]) },
  };
  expect(cardMove(backlogCard, "done")).toBe("complete");
  expect(cardMove(backlogCard, "canceled")).toBe("drop");
  // The golden move table is for an unassigned issue: todo only changes lane (the server says "start" once an agent is assigned).
  expect(cardMove(backlogCard, "todo")).toBe("track");
  expect(cardMove(backlogCard, "in_progress")).toBe("track");
  expect(cardMove(backlogCard, "in_review")).toBe("track");

  const doneCard: BoardCard = {
    kind: "todo",
    id: "i-closed",
    lane: "done",
    issue: { ...makeIssue("i-closed", "done"), status: "done", moves: movesFrom("done", ["backlog", "todo", "in_progress", "in_review", "canceled"]) },
  };
  expect(cardMove(doneCard, "backlog")).toBe("revive");
  expect(cardMove(doneCard, "in_progress")).toBe("track");
  expect(cardMove(doneCard, "in_review")).toBe("track");
});

test("regression: a dropped card does what the server's Issue.moves says, not a client guess", () => {
  // The board once guessed the move itself: a sent in_progress issue dragged to todo became "track" or "reopen"
  // instead of the server's round, and todo -> backlog became "track" instead of unqueue.
  const sentCard = (status: IssueStatus, to: readonly IssueStatus[]): BoardCard => ({
    kind: "issue",
    id: `i-${status}`,
    lane: status,
    issue: { ...makeIssue(`i-${status}`, "working"), status, moves: movesFrom(status, to, true) },
    sessions: [],
    tag: "working",
  });
  expect(cardMove(sentCard("in_progress", ["todo", "done", "canceled"]), "todo")).toBe("round");
  expect(cardMove(sentCard("in_progress", ["todo", "done", "canceled"]), "canceled")).toBe("cancel");
  expect(cardMove(sentCard("done", ["todo", "backlog"]), "todo")).toBe("reopen");
  expect(cardMove(sentCard("todo", ["backlog"]), "backlog")).toBe("unqueue");
  // A status the server does not list is not a drop target, and neither is the card's own lane.
  expect(cardMove(sentCard("in_progress", ["todo"]), "done")).toBeUndefined();
  expect(cardMove(sentCard("in_progress", ["todo"]), "in_progress")).toBeUndefined();
});

test("cardLivePulse surfaces asking, stuck, quiet, merged PR, and working states with priority order", () => {
  setLocale("zh");
  const now = 1_700_000_000_000;
  const baseSession: SessionView = {
    id: "s-1" as SessionId,
    name: "阿狐",
    runtime: "claude",
    brief: "fix",
    hiredAt: now - 600_000,
    runs: 1,
    policy: { kind: "sandboxDir" },
    controller: "issueBoard",
    bindings: [],
    orchestrator: false,
    freeUser: false,
    phase: {
      _tag: "working",
      since: now - 300_000,
      doing: { action: "edit_file", label: "island.rs", actionText: "editing" },
    },
    phaseText: "",
  };

  const askingCard: BoardCard = {
    kind: "issue",
    id: "i-ask",
    lane: "in_review",
    issue: {
      ...makeIssue("i-ask", "asking"),
      number: 42,
      status: "in_review",
      questions: [{ question: "要不要直接拆掉？", options: ["直接拆", "先保留", "再看看"] }],
    },
    sessions: [baseSession],
    session: baseSession,
    tag: "waiting",
  };
  const askPulse = cardLivePulse(askingCard, now);
  expect(askPulse?.kind).toBe("asking");
  expect(askPulse?.tone).toBe("wheat");
  expect(askPulse?.text).toBe("要不要直接拆掉？");
  expect(askPulse?.quickOptions).toEqual(["直接拆", "先保留"]);
  // Asking keeps wheat urgency even in in_review.
  expect(cardUrgencyTone(askingCard)).toBe("wheat");
  // Search matches #42 and 42.
  expect(filterShows({ ...noFilter, query: "#42" }, askingCard)).toBe(true);
  expect(filterShows({ ...noFilter, query: "42" }, askingCard)).toBe(true);

  const quietSession: SessionView = {
    ...baseSession,
    phase: {
      _tag: "working",
      since: now - 600_000,
      quietSince: now - 8 * 60_000,
      doing: { action: "run_command", label: "cargo test", actionText: "running" },
    },
  };
  const quietCard: BoardCard = {
    kind: "issue",
    id: "i-quiet",
    lane: "in_progress",
    issue: { ...makeIssue("i-quiet", "working"), status: "in_progress" },
    sessions: [quietSession],
    session: quietSession,
    tag: "working",
  };
  const quietPulse = cardLivePulse(quietCard, now);
  expect(quietPulse?.kind).toBe("quiet");
  expect(quietPulse?.text).toContain("cargo test");

  const mergedPrCard: BoardCard = {
    kind: "todo",
    id: "i-merged",
    lane: "in_progress",
    issue: {
      ...makeIssue("i-merged", "working"),
      status: "in_progress",
      pullRequest: { number: 99, url: "https://github.com/org/repo/pull/99", state: "merged" },
    },
  };
  const mergedPulse = cardLivePulse(mergedPrCard, now);
  expect(mergedPulse?.kind).toBe("pr_merged");
  expect(mergedPulse?.tone).toBe("leaf");
  expect(mergedPulse?.text).toContain("PR #99");

  const workingCard: BoardCard = {
    kind: "issue",
    id: "i-work",
    lane: "in_progress",
    issue: { ...makeIssue("i-work", "working"), status: "in_progress" },
    sessions: [baseSession],
    session: baseSession,
    tag: "working",
  };
  expect(cardLivePulse(workingCard, now)?.kind).toBe("working");

  const closedCard: BoardCard = {
    kind: "todo",
    id: "i-done",
    lane: "done",
    issue: { ...makeIssue("i-done", "done"), status: "done", pullRequest: { number: 99, url: "https://github.com/org/repo/pull/99", state: "merged" } },
  };
  expect(cardLivePulse(closedCard, now)).toBeUndefined();

  const summary = pulseSummary([askingCard, quietCard, mergedPrCard, workingCard, closedCard], now);
  expect(summary).toEqual({ asking: 1, stuck: 1, prMerged: 1, working: 1 });
  expect(cardMatchesPulseFilter(askingCard, "asking", now)).toBe(true);
  expect(cardMatchesPulseFilter(quietCard, "stuck", now)).toBe(true);
  expect(cardMatchesPulseFilter(mergedPrCard, "pr_merged", now)).toBe(true);
  expect(cardMatchesPulseFilter(workingCard, "working", now)).toBe(true);
});
