import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { Issue, IssueComment, IssueId, Milestone, Note, NoteId, Run, Session, SessionEvent, SessionId, SliceBundle } from "@vibevalley/protocol";

import { sampleBoardSlice } from "../../../fixtures/board";
import { fakeHost } from "../../../fixtures/fakeHost";
import { movesFrom } from "../../../fixtures/issueMoves";
import { SCENARIO_NOW, scenarios } from "../../../fixtures/scenarios";

function makeIssue(overrides: Partial<Omit<Issue, "id">> & { id: string; number: number; title: string }): Issue {
  return {
    bodyNoteId: `note_${overrides.id}` as Issue["bodyNoteId"],
    description: "Unified issue activity stream test.",
    mandate: { strength: "explicit", maxBotReviewRounds: 0, autoSubmitPr: false },
    status: "in_review",
    moves: movesFrom("in_review", ["todo", "done", "canceled"], true),
    priority: "medium",
    deliver: "change",
    questions: [],
    findings: [],
    assignments: [],
    blockedBy: [],
    createdAt: SCENARIO_NOW - 600_000,
    stage: { state: "reviewing", acts: [{ act: "complete", does: "move", status: "done", words: "none" }], lead: "complete" },
    ...overrides,
    id: overrides.id as IssueId,
  };
}

function makeSession(id: string): Session {
  return {
    id: id as SessionId,
    controller: "issueBoard",
    role: "worker",
    name: "Helper",
    profile: "helper",
    runtime: "vivian",
    policy: { kind: "sandboxDir" },
    bindings: [],
    phase: { _tag: "resting" },
    hiredAt: SCENARIO_NOW - 500_000,
    brief: "Fix login",
    runs: 1,
    lastRun: { outcome: "completed", summary: "Fixed redirect", at: SCENARIO_NOW - 200_000 },
  };
}

function makeComment(overrides: Partial<Omit<IssueComment, "id">> & { id: string; issueId: IssueId; createdAt: number; body: string }): IssueComment {
  return {
    author: { kind: "user", id: "user" },
    attachments: [],
    ...overrides,
  };
}

test("IssueDetail merges milestones, standalone comments, and expandable per-run steps without calling issue.conversation.get", async () => {
  setLocale("en");
  const session = makeSession("s-act-1");
  const issue = makeIssue({
    id: "i-act-1",
    number: 91,
    title: "Unify issue activity stream",
    assignments: [
      {
        id: "assign-1",
        issue: "i-act-1" as IssueId,
        agent: "helper",
        assignedAt: SCENARIO_NOW - 500_000,
        executions: [{ kind: "worker", session: session.id, startedAt: SCENARIO_NOW - 500_000 }],
      },
    ],
    assignedAgent: "helper",
    sessions: [session.id],
  });
  const milestones: Milestone[] = [
    { at: SCENARIO_NOW - 600_000, kind: "opened", text: "Opened" },
    { at: SCENARIO_NOW - 500_000, kind: "started", who: "Helper", text: "Started", run: "r1" },
    { at: SCENARIO_NOW - 200_000, kind: "reported", who: "Helper", text: "Handed back", said: "Implemented unified stream", run: "r1" },
  ];
  const comments: IssueComment[] = [
    makeComment({ id: "c-early", issueId: issue.id, createdAt: SCENARIO_NOW - 400_000, body: "Check edge cases while working" }),
    makeComment({ id: "c-late", issueId: issue.id, createdAt: SCENARIO_NOW - 100_000, body: "Looks great after handback" }),
  ];
  const runs: Run[] = [
    {
      needsReconciliation: false,
      id: "r1",
      session: session.id,
      triggeredBy: { kind: "issue" },
      heard: [],
      startedAt: SCENARIO_NOW - 500_000,
      endedAt: SCENARIO_NOW - 200_000,
      outcome: "completed",
      summary: "Implemented unified stream",
      spent: { tokens: 1200, cny: 0.12 },
    },
  ];
  const readToolCall: Extract<SessionEvent, { type: "tool/call" }> = {
    seq: 2,
    revision: 1,
    time: SCENARIO_NOW - 450_000,
    type: "tool/call",
    run: "r1",
    action: "read_file",
    tool: "read",
    input: "IssueDetail.tsx",
    actionText: "Read IssueDetail.tsx",
    text: "",
  };
  const events: SessionEvent[] = [
    { seq: 1, revision: 1, time: SCENARIO_NOW - 490_000, type: "run/start", run: "r1", text: "" },
    readToolCall,
    { seq: 3, revision: 1, time: SCENARIO_NOW - 440_000, type: "tool/result", run: "r1", call: 2, output: "ok", ok: true, text: "" },
    { seq: 4, revision: 1, time: SCENARIO_NOW - 210_000, type: "assistant/message", run: "r1", text: "Implemented unified stream" },
    { seq: 5, revision: 1, time: SCENARIO_NOW - 200_000, type: "run/end", run: "r1", text: "" },
  ];

  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: sampleBoardSlice([issue], 1),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${issue.id}`, locale: "en" });
  fake.respond("issue.history.list", [{ issue, sessions: [session], missingSessions: [] }]);
  fake.respond("issue.timeline.get", { milestones, spent: { tokens: 1200, cny: 0.12 } });
  fake.respond("issue.run.list", runs);
  fake.respond("issue.comment.list", comments);
  const shownEvents1: SessionEvent[] = [{ ...readToolCall, output: "ok", ok: true }, events[3]];
  fake.respond("session.event.list", {
    events,
    hasMore: false,
    oldestSeq: 1,
    newestSeq: 5,
    trajectory: {
      shown: shownEvents1,
      runs: [{ run: "r1", steps: shownEvents1, summary: { runs: 1, steps: 2, modelMs: 0, toolMs: 10_000, input: 0, cacheRead: 0, output: 0 } }],
      waterfall: { runs: [], spans: [] },
      summary: { runs: 1, steps: 2, modelMs: 0, toolMs: 10_000, input: 0, cacheRead: 0, output: 0 },
      stepDurations: [
        { seq: 2, durationMs: 10_000 },
        { seq: 4, durationMs: 0 },
      ],
      stepMeta: [
        { seq: 2, durationMs: 10_000, readableInput: "IssueDetail.tsx" },
        { seq: 4, durationMs: 0 },
      ],
      telemetry: { inputTokens: 0, cacheReadTokens: 0, outputTokens: 0, llmRetries: 0, runErrors: 0 },
    },
  });

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 1100,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(
    app,
    () =>
      app.count("id:issue-activity") === 1 &&
      app.count("id:milestone") === 3 &&
      app.count("id:issue-comment-c-early") === 1 &&
      app.count("id:issue-comment-c-late") === 1 &&
      app.count("id:run-steps") === 1,
  );

  // Never calls legacy hidden-thread RPCs.
  expect(fake.calls.some((c) => c.op === "issue.conversation.get")).toBe(false);
  expect(fake.calls.some((c) => c.op === "channel.message.list")).toBe(false);

  // Old duplicate sections are retired.
  expect(app.count("id:issue-story")).toBe(0);
  expect(app.count("id:issue-runs-fold")).toBe(0);
  expect(app.count("id:issue-steps-fold")).toBe(0);
  expect(app.count("id:issue-conversation")).toBe(0);

  // Chronological vertical layout: Opened -> Started -> c-early -> Reported -> c-late.
  const openedBox = app.layout("id:milestone >> nth=0")!;
  const startedBox = app.layout("id:milestone >> nth=1")!;
  const earlyMsgBox = app.layout("id:issue-comment-c-early")!;
  const reportedBox = app.layout("id:milestone >> nth=2")!;
  const lateMsgBox = app.layout("id:issue-comment-c-late")!;
  expect(openedBox.y).toBeLessThan(startedBox.y);
  expect(startedBox.y).toBeLessThan(earlyMsgBox.y);
  expect(earlyMsgBox.y).toBeLessThan(reportedBox.y);
  expect(reportedBox.y).toBeLessThan(lateMsgBox.y);

  // Separated `said` summary renders cleanly on the milestone, and expandable per-run steps open WorkLog.
  expect(app.count("id:milestone-said")).toBe(1);
  expect(app.texts()).toContain("Implemented unified stream");
  expect(app.count("id:work-log")).toBe(0);
  await app.press("id:run-steps");
  await fake.pumpUntil(app, () => app.count("id:work-log") === 1);
  expect(app.texts().join("\n")).toContain("Read IssueDetail.tsx");
});

test("TodoDetail renders unified issue-activity stream with milestones, standalone comments, and active run steps", async () => {
  setLocale("en");
  const todo = makeIssue({
    id: "i-todo-act",
    number: 92,
    title: "Draft with unified activity",
    status: "backlog",
    stage: { state: "draft", acts: [] },
  });
  const milestones: Milestone[] = [
    { at: SCENARIO_NOW - 300_000, kind: "opened", text: "Opened" },
    { at: SCENARIO_NOW - 120_000, kind: "started", who: "Helper", text: "Started drafting", run: "r-draft" },
  ];
  const comments: IssueComment[] = [makeComment({ id: "c-todo", issueId: todo.id, createdAt: SCENARIO_NOW - 200_000, body: "Draft note from user" })];
  const runs: Run[] = [
    {
      needsReconciliation: false,
      id: "r-draft",
      session: "s-draft" as SessionId,
      triggeredBy: { kind: "refine" },
      heard: [],
      startedAt: SCENARIO_NOW - 120_000,
      summary: "",
    },
  ];
  const events: SessionEvent[] = [
    { seq: 1, revision: 1, time: SCENARIO_NOW - 115_000, type: "run/start", run: "r-draft", text: "" },
    {
      seq: 2,
      revision: 1,
      time: SCENARIO_NOW - 110_000,
      type: "tool/call",
      run: "r-draft",
      action: "search",
      tool: "grep",
      input: "TodoDetail",
      actionText: "Search TodoDetail",
      text: "",
    },
  ];

  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: sampleBoardSlice([todo], 1),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${todo.id}`, locale: "en" });
  fake.respond("issue.timeline.get", { milestones });
  fake.respond("issue.run.list", runs);
  fake.respond("issue.comment.list", comments);
  fake.respond("session.event.list", {
    events,
    hasMore: false,
    oldestSeq: 1,
    newestSeq: 2,
    trajectory: {
      shown: [events[1]],
      runs: [{ run: "r-draft", steps: [events[1]], summary: { runs: 1, steps: 1, modelMs: 0, toolMs: 0, input: 0, cacheRead: 0, output: 0 } }],
      waterfall: { runs: [], spans: [] },
      summary: { runs: 1, steps: 1, modelMs: 0, toolMs: 0, input: 0, cacheRead: 0, output: 0 },
      stepDurations: [{ seq: 2, durationMs: 0 }],
      stepMeta: [{ seq: 2, durationMs: 0, readableInput: "TodoDetail" }],
      telemetry: { inputTokens: 0, cacheReadTokens: 0, outputTokens: 0, llmRetries: 0, runErrors: 0 },
    },
  });

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 1100,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(
    app,
    () =>
      app.count("id:issue-activity") === 1 &&
      app.count("id:milestone") === 2 &&
      app.count("id:issue-comment-c-todo") === 1 &&
      app.count("id:run-steps") === 1 &&
      app.count("id:issue-comment-composer") === 1,
  );

  expect(app.texts()).toContain(t("web.issue.activity.title"));
  expect(app.texts()).toContain("Draft note from user");
  await app.press("id:run-steps");
  await fake.pumpUntil(app, () => app.count("id:work-log") === 1);
  expect(app.texts().join("\n")).toContain("Search TodoDetail");
});

test("IssueActivity creates, renders [[note:...]] links in, and deletes standalone comments without hidden threads", async () => {
  setLocale("en");
  const todo = makeIssue({
    id: "i-fallback-comment",
    number: 93,
    title: "Standalone comment CRUD and note links",
    status: "backlog",
    stage: { state: "draft", acts: [] },
  });
  const linkedNote: Note = {
    id: "note-arch-93" as NoteId,
    title: "Architecture Spec",
    noteType: "doc",
    seq: 1,
    version: 1,
    versions: [],
    by: "user",
    byName: "User",
    at: SCENARIO_NOW - 10_000,
    updated: SCENARIO_NOW - 1_000,
    sortOrder: 0,
  };
  let storedComments: IssueComment[] = [];
  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: sampleBoardSlice([todo], 1),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${todo.id}`, locale: "en" });
  fake.respond("note.list", () => [linkedNote]);
  fake.respond("issue.comment.list", () => storedComments);
  fake.respond("issue.comment.create", (payload: unknown) => {
    const req = payload as { text: string; sendKey?: string };
    storedComments = [
      ...storedComments,
      makeComment({
        id: "c-note-ref",
        issueId: todo.id,
        createdAt: SCENARIO_NOW - 5_000,
        body: req.text,
        ...(req.sendKey !== undefined ? { sendKey: req.sendKey } : {}),
      }),
    ];
    return { seq: 1 };
  });
  fake.respond("issue.comment.delete", (payload: unknown) => {
    const req = payload as { commentId: string };
    storedComments = storedComments.filter((c) => c.id !== req.commentId);
    return null;
  });
  fake.respond("issue.timeline.get", { milestones: [] });
  fake.respond("issue.run.list", []);

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 950,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-comment-composer") === 1);

  await app.type("id:issue-comment-input", "See [[note:note-arch-93]] before implementing");
  await app.press("id:issue-comment-send");
  await fake.pumpUntil(app, () => app.count("id:issue-comment-c-note-ref") === 1 && app.count("id:issue-note-link-note-arch-93") === 1);
  const sent = fake.calls.find((c) => c.op === "issue.comment.create");
  expect(sent?.payload).toMatchObject({ id: todo.id, text: "See [[note:note-arch-93]] before implementing" });

  await app.press("id:issue-comment-delete-c-note-ref");
  await fake.pumpUntil(app, () => app.count("id:issue-comment-c-note-ref") === 0);
  expect(fake.calls.some((c) => c.op === "issue.comment.delete")).toBe(true);
  expect(fake.calls.some((c) => c.op === "issue.conversation.get")).toBe(false);
});

test("IssueActivity renders property/status system events with unified timeline and accurate All/Comments filter counts", async () => {
  setLocale("en");
  const todo = makeIssue({
    id: "i-sys-events",
    number: 94,
    title: "Unified activity with property changes",
    status: "in_progress",
    stage: { state: "working", acts: [] },
  });
  const milestones: Milestone[] = [
    { at: SCENARIO_NOW - 500_000, kind: "opened", text: "Created" },
    { at: SCENARIO_NOW - 400_000, kind: "status_changed", who: "User", text: "changed status from Backlog to To do" },
    { at: SCENARIO_NOW - 350_000, kind: "dates_changed", who: "User", text: "set due date to 2026-12-10" },
    { at: SCENARIO_NOW - 300_000, kind: "priority_changed", who: "User", text: "changed priority from Normal to High" },
    { at: SCENARIO_NOW - 250_000, kind: "tags_changed", who: "User", text: "added tags activity, ui" },
  ];
  const comments: IssueComment[] = [
    makeComment({ id: "c-sys-1", issueId: todo.id, createdAt: SCENARIO_NOW - 200_000, body: "Looks ready for implementation" }),
  ];

  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: sampleBoardSlice([todo], 1),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${todo.id}`, locale: "en" });
  fake.respond("issue.timeline.get", { milestones });
  fake.respond("issue.run.list", []);
  fake.respond("issue.comment.list", comments);

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 1000,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  // Real Rust `VvCore.foldActivity` folds consecutive quiet property/status events until expanded.
  await fake.pumpUntil(
    app,
    () => app.count("id:issue-activity") === 1 && app.count("id:issue-activity-fold") === 1 && app.count("id:issue-comment-c-sys-1") === 1,
  );
  await app.press("id:issue-activity-fold");
  await fake.pumpUntil(app, () => app.count("id:milestone") === 5);

  // Filter counts: All = 6 (5 system/milestone + 1 comment), Comments = 1.
  const allTexts = app.texts();
  expect(allTexts).toContain("changed status from Backlog to To do");
  expect(allTexts).toContain("set due date to 2026-12-10");
  expect(allTexts).toContain("changed priority from Normal to High");
  expect(allTexts).toContain("added tags activity, ui");
  expect(allTexts).toContain("Looks ready for implementation");
  expect(allTexts).toContain("6");
  expect(allTexts).toContain("1");

  // Switching to Comments hides all system events and leaves strictly the comment card.
  await app.press("id:issue-activity-filter-comments");
  await fake.pumpUntil(app, () => app.count("id:milestone") === 0 && app.count("id:issue-comment-c-sys-1") === 1);

  // Switching back to All restores all 5 milestones + 1 comment (fold stays expanded).
  await app.press("id:issue-activity-filter-all");
  await fake.pumpUntil(app, () => app.count("id:milestone") === 5 && app.count("id:issue-comment-c-sys-1") === 1);
});
