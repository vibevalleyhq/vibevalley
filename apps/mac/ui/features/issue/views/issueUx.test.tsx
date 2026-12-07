import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import {
  DEFAULT_ORCHESTRATOR,
  type Agent,
  type DocView,
  type Issue,
  type IssueId,
  type Note,
  type Session,
  type SessionId,
  type SliceBundle,
} from "@vibevalley/protocol";
import { issueId } from "@vibevalley/protocol/schema";

import { sampleBoardSlice } from "../../../fixtures/board";
import { fakeHost } from "../../../fixtures/fakeHost";
import { movesFrom } from "../../../fixtures/issueMoves";
import { SCENARIO_NOW, scenarios } from "../../../fixtures/scenarios";

const LONG_TITLE = "Polish mobile responsive layout for remote worktree session view";

function makeIssueFixture(overrides: Partial<Omit<Issue, "id">> & { id: string; number: number; title: string }): Issue {
  return {
    bodyNoteId: `note_${overrides.id}` as Issue["bodyNoteId"],
    description: "Ensure long titles stay intact across cards and detail views.",
    mandate: { strength: "explicit", maxBotReviewRounds: 0, autoSubmitPr: false },
    status: "in_review",
    moves: movesFrom("in_review", ["todo", "done", "canceled"], true),
    priority: "medium",
    deliver: "change",
    acceptance: { passed: 0, failed: 0, pending: 2, notApplicable: 0, total: 2 },
    questions: [],
    findings: [],
    assignments: [],
    blockedBy: [],
    createdAt: SCENARIO_NOW - 600_000,
    stage: {
      state: "stuck",
      stuck: "failed",
      acts: [{ act: "resume", does: "move", status: "todo", words: "optional" }],
      lead: "resume",
      prompt: "stuck_failed",
    },
    ...overrides,
    id: overrides.id as IssueId,
  };
}

function makeFailedSession(id: string, summary: string, fix?: "deepseekKey"): Session {
  return {
    id: id as SessionId,
    controller: "issueBoard",
    role: "worker",
    name: "老周",
    profile: "laozhou",
    runtime: "vivian",
    policy: { kind: "sandboxDir" },
    bindings: [],
    phase: { _tag: "resting" },
    hiredAt: SCENARIO_NOW - 300_000,
    brief: LONG_TITLE,
    runs: 1,
    lastRun: { outcome: "failed", summary, at: SCENARIO_NOW - 60_000, ...(fix !== undefined ? { fix } : {}) },
  };
}

test("IssueDetail shows full unclamped title, omits empty repo crumb, renders server-localized API-key error with Settings link, and renders compact empty attach button", async () => {
  setLocale("zh");
  const localized = t("web.issue.error.missingApiKey");
  const session = makeFailedSession("s-apikey", localized, "deepseekKey");
  const issue = makeIssueFixture({
    id: "i-ux-1",
    number: 4,
    title: LONG_TITLE,
    assignments: [
      {
        id: "assign-1",
        issue: "i-ux-1" as IssueId,
        agent: "laozhou",
        assignedAt: SCENARIO_NOW - 300_000,
        executions: [{ kind: "worker", session: session.id, startedAt: SCENARIO_NOW - 300_000 }],
      },
    ],
    assignedAgent: "laozhou",
    sessions: [session.id],
  });

  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: sampleBoardSlice([issue], 10),
    sessions: { ...scenarios.empty.state.sessions, sessions: [] },
  };

  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${issue.id}`, locale: "zh" });
  fake.respond("issue.history.list", [{ issue, sessions: [session], missingSessions: [] }]);
  fake.respond("issue.timeline.get", {
    milestones: [
      { at: SCENARIO_NOW - 600_000, kind: "opened", text: "开了这个工单" },
      { at: SCENARIO_NOW - 60_000, kind: "failed", who: "老周", text: "没做成", said: localized, fix: "deepseekKey" },
    ],
  });

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-title") === 1);

  const texts = app.texts();
  // Full title (> 40 chars) is preserved intact without truncation.
  expect(texts).toContain(LONG_TITLE);
  // Top bar cleanly shows #4 via issue-copy-id and omits duplicate body trail and empty repo crumb.
  expect(app.count("id:issue-copy-id")).toBe(1);
  expect(app.count("id:issue-copy-id >> text:#4")).toBe(1);
  expect(app.count("id:issue-trail")).toBe(0);
  expect(app.count(`id:issue-topbar >> text:${t("web.issue.detail.noRepo")}`)).toBe(0);
  // The acceptance tally shows what still waits.
  expect(texts).toContain(`${t("web.issue.acceptance.passed", { passed: 0, total: 2 })} · ${t("web.issue.acceptance.pending", { n: 2 })}`);
  // Empty attachments section collapses into compact attach button without orphaned count.
  expect(app.count("id:issue-attachments")).toBe(1);
  expect(app.count("id:issue-attach-file")).toBe(1);
  expect(app.count("id:issue-attachments-count")).toBe(0);
  // Raw English API key error is localized everywhere and offers a Settings link.
  expect(texts.join("\n")).not.toContain("no API key is set");
  expect(texts).toContain(t("web.issue.error.missingApiKey"));
  expect(app.count("id:issue-error-settings")).toBe(1);
  // Active ask action card is elevated above the issue description, and the acceptance tally renders a progress bar.
  const askBox = app.layout("id:issue-ask");
  const reqBox = app.layout("id:issue-requirement");
  expect(askBox).toBeDefined();
  expect(reqBox).toBeDefined();
  expect(askBox!.y + askBox!.height).toBeLessThanOrEqual(reqBox!.y);
  expect(app.count("id:acceptance-progress-bar")).toBe(1);
  // Comment composer is always available on issue detail even before a thread channel is materialized.
  expect(app.count("id:issue-comment-composer")).toBe(1);

  await app.press("id:issue-error-settings");
  await fake.pumpUntil(app, () => app.count("id:settings-providers") === 1);
});

test("IssueDetail renders inline comment composer backed by standalone issue comments", async () => {
  setLocale("zh");
  const session = makeFailedSession("s-thread", "waiting for review");
  const issue = makeIssueFixture({
    id: "i-thread-1",
    number: 18,
    title: "Add inline comment box to issue discussion",
    assignments: [
      {
        id: "assign-thread",
        issue: "i-thread-1" as IssueId,
        agent: "laozhou",
        assignedAt: SCENARIO_NOW - 300_000,
        executions: [{ kind: "worker", session: session.id, startedAt: SCENARIO_NOW - 300_000 }],
      },
    ],
    assignedAgent: "laozhou",
    sessions: [session.id],
  });
  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: sampleBoardSlice([issue], 12),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${issue.id}`, locale: "zh" });
  fake.respond("issue.history.list", [{ issue, sessions: [session], missingSessions: [] }]);
  fake.respond("issue.comment.list", []);

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-comment-composer") === 1);
  expect(app.count("id:issue-comment-composer >> id:issue-comment-input")).toBe(1);
  expect(fake.calls.some((c) => c.op === "issue.conversation.get")).toBe(false);
});

test("Board integrates filter bar, preserves long card titles, and suppresses unassigned badge on backlog drafts", async () => {
  setLocale("zh");
  const draftIssue = makeIssueFixture({
    id: "i-draft-ux",
    number: 11,
    title: LONG_TITLE,
    status: "backlog",
    stage: { state: "draft", acts: [] },
  });
  const readyTodo = makeIssueFixture({
    id: "i-todo-ux",
    number: 12,
    title: "Confirmed todo needing a helper",
    status: "todo",
    stage: { state: "draft", acts: [] },
  });

  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: sampleBoardSlice([draftIssue, readyTodo], 11),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: "/issues", locale: "zh" });
  fake.respond("issue.history.list", [
    { issue: draftIssue, sessions: [], missingSessions: [] },
    { issue: readyTodo, sessions: [], missingSessions: [] },
  ]);

  const app = await open("../../../app/main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-card") === 2);

  // Secondary filter dropdowns are collapsed into one clean filter popover trigger.
  expect(app.count("id:issue-filter-bar")).toBe(0);
  expect(app.count("id:issue-filter-popover")).toBe(1);
  // Full title is passed to board card (clamped visually via line-clamp-2, not truncated at 40 chars).
  expect(app.texts()).toContain(LONG_TITLE);
  // Only the confirmed todo shows card-unassigned; backlog draft avoids double badge noise.
  expect(app.count("id:card-unassigned")).toBe(1);

  // Switch to List view: empty status groups omit the body container and stay compact without hollow bars.
  await app.press("id:issue-view-list");
  await fake.pumpUntil(app, () => app.count("id:issue-list") === 1);

  // Backlog and Todo each have 1 issue; in_progress/in_review/done/canceled are empty (0 rows) and render no group body.
  expect(app.count("id:issue-group")).toBe(6);
  expect(app.count("id:issue-group-body")).toBe(2);
  expect(app.count("id:issue-group-backlog")).toBe(1);
  expect(app.count("id:issue-group-todo")).toBe(1);
  expect(app.count("id:issue-group-in_progress")).toBe(1);
  expect(app.count("id:issue-group-in_review")).toBe(1);
});

test("Board uses professional PM lane labels without concurrency badge, renders card thumbnails, and opens Quick-Peek modal", async () => {
  setLocale("zh");
  const compareDesc = [
    "Visual audit for Kanban cards:",
    "```compare",
    JSON.stringify({
      title: "Board Card Polish",
      before: { attachment: "att-before", label: "Before" },
      after: { attachment: "att-after", label: "After" },
    }),
    "```",
  ].join("\n");
  const compareIssue = makeIssueFixture({
    id: "i-compare-card",
    number: 21,
    title: "Compare card with Before/After thumbnail",
    description: compareDesc,
    status: "backlog",
    repo: "vibevalley",
    stage: { state: "draft", acts: [] },
  });
  const imageIssue = makeIssueFixture({
    id: "i-image-card",
    number: 22,
    title: "Card with plain image attachment",
    description: "Verify image thumbnail rendering on board card.",
    status: "backlog",
    repo: "vibevalley",
    attachments: [{ id: "att-shot", name: "preview.png", type: "image/png", size: 4096 }],
    stage: { state: "draft", acts: [] },
  });

  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: {
      seq: 15,
      issues: [compareIssue, imageIssue],
      boardSummary: {
        laneCounts: { backlog: 2, todo: 0, inProgress: 0, inReview: 0, done: 0, canceled: 0 },
        runningSlots: 0,
        maxRunning: 3,
        tags: [],
        byIssue: {
          [compareIssue.id]: {
            lane: "backlog",
            cardKind: "todo",
            familyDone: 0,
            familyTotal: 0,
            preview: { attachmentId: "att-after", isCompare: true },
          },
          [imageIssue.id]: {
            lane: "backlog",
            cardKind: "todo",
            familyDone: 0,
            familyTotal: 0,
            preview: { attachmentId: "att-shot", isCompare: false },
          },
        },
        schedule: { todayDayMs: 0, scheduled: [], unscheduledIds: [compareIssue.id, imageIssue.id] },
      },
    },
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: "/issues", locale: "zh" });
  const compareBodyNote: Note = {
    id: compareIssue.bodyNoteId,
    title: compareIssue.title,
    noteType: "doc",
    sortOrder: 0,
    by: "user",
    byName: "User",
    version: 1,
    seq: 1,
    versions: [],
    at: SCENARIO_NOW - 10_000,
    updated: SCENARIO_NOW - 1_000,
  };
  const compareDocView: DocView = {
    noteId: compareIssue.bodyNoteId,
    title: compareIssue.title,
    blocks: [
      { id: "p1", type: "prose", text: "Visual audit for Kanban cards:" },
      {
        id: "cmp1",
        type: "compare",
        title: "Board Card Polish",
        beforeLabel: "Before",
        beforeAsset: "att-before",
        afterLabel: "After",
        afterAsset: "att-after",
      },
    ],
    wordCount: 5,
    slideCount: 0,
    extractedLinks: [],
  };
  fake.respond("note.get", () => compareBodyNote);
  fake.respond("note.doc.view", () => compareDocView);
  fake.respond("note.link.list", () => ({ outgoing: [], backlinks: [] }));
  fake.respond("entity.link.list", () => ({ outgoing: [], backlinks: [] }));
  fake.respond("note.suggestion.list", () => []);
  fake.respond("issue.history.list", [
    { issue: compareIssue, sessions: [], missingSessions: [] },
    { issue: imageIssue, sessions: [], missingSessions: [] },
  ]);
  fake.respond("attachment.file", (payload: unknown) => {
    const id = (payload as { id?: string } | undefined)?.id ?? "";
    return { path: `/tmp/${id}.png`, type: "image/png", name: `${id}.png` };
  });

  const app = await open("../../../app/main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:card-preview") === 2);

  // Professional PM lane labels and no 0/6 concurrency counter badge.
  const texts = app.texts();
  expect(texts).toContain("待办");
  expect(texts).toContain("进行中");
  expect(texts).toContain("待验收");
  expect(texts).toContain("已完成");
  expect(app.count("id:lane-working-slots")).toBe(0);

  // Compare card carries the subtle Compare badge; plain image attachment does not.
  expect(app.count("id:card-preview-compare")).toBe(1);

  // Clicking a card opens Quick-Peek modal with responsive viewport scaling and collaborative Compare content, dismissible via Close, or expandable to full screen.
  await app.press("id:issue-card >> nth=0");
  await fake.pumpUntil(app, () => app.count("id:issue-peek-modal") === 1 && app.count("id:doc-compare-cmp1") === 1);
  const peekBox = app.layout("id:issue-peek-surface");
  expect(peekBox).toBeDefined();
  expect(peekBox!.width).toBe(1124);
  expect(peekBox!.height).toBe(720);
  expect(app.count("id:issue")).toBe(0);
  expect(app.count("id:issue-more-menu")).toBe(1);
  expect(app.count("id:issue-peek-inspector-toggle")).toBe(0);

  await app.press("id:issue-peek-close");
  await fake.pumpUntil(app, () => app.count("id:issue-peek-modal") === 0);

  // Reopen via list view and click Expand in the overflow menu to transition into full-screen IssueView.
  await app.press("id:issue-view-list");
  await fake.pumpUntil(app, () => app.count("id:issue-list") === 1);
  await app.press("id:issue-card >> nth=0");
  await fake.pumpUntil(app, () => app.count("id:issue-peek-modal") === 1);
  await app.press("id:issue-more-menu");
  await fake.pumpUntil(app, () => app.count("id:issue-peek-expand") === 1);
  await app.press("id:issue-peek-expand");
  await fake.pumpUntil(app, () => app.count("id:issue") === 1);
  expect(app.count("id:issue-peek-modal")).toBe(0);
});

test("Board renders tags, parent badges, scope toggle, and TodoDetail supports triage, tags, parent, sub-issues, and dates", async () => {
  setLocale("zh");
  const parentIssue = makeIssueFixture({
    id: "i-parent-10",
    number: 10,
    title: "Parent epic issue",
    status: "backlog",
    tags: ["架构", "MCP"],
    startAt: Date.UTC(2026, 10, 26),
    dueAt: Date.UTC(2026, 11, 5),
    stage: { state: "draft", acts: [] },
  });
  const childIssue = makeIssueFixture({
    id: "i-child-11",
    number: 11,
    title: "Child backlog issue",
    status: "backlog",
    parent: parentIssue.id,
    tags: ["UX"],
    stage: { state: "draft", acts: [] },
  });
  const canceledIssue = makeIssueFixture({
    id: "i-canceled-12",
    number: 12,
    title: "Discarded idea",
    status: "canceled",
    stage: { state: "canceled", acts: [] },
  });

  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: sampleBoardSlice([parentIssue, childIssue, canceledIssue], 20),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: "/issues", locale: "zh" });
  fake.respond("issue.history.list", [
    { issue: parentIssue, sessions: [], missingSessions: [] },
    { issue: childIssue, sessions: [], missingSessions: [] },
    { issue: canceledIssue, sessions: [], missingSessions: [] },
  ]);
  fake.respond("issue.update", (payload: unknown) => {
    const p = payload as { id: string; startAt?: number; dueAt?: number };
    return { ...childIssue, id: p.id as IssueId, startAt: p.startAt, dueAt: p.dueAt, seq: 21 };
  });
  fake.respond("issue.status.update", (payload: unknown) => {
    const p = payload as { id: string; status: Issue["status"] };
    return { ...childIssue, id: p.id as IssueId, status: p.status, seq: 22 };
  });

  const app = await open("../../../app/main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-card") === 3);

  // Tags, parent badge, refresh button, and scope/filter popover controls exist.
  expect(app.count("id:issue-scope")).toBe(0);
  expect(app.count("id:issue-filter-popover")).toBe(1);
  await app.press("id:issue-filter-popover");
  await fake.pumpUntil(app, () => app.count("id:issue-filter-popover-menu") === 1);
  expect(app.count("id:issue-scope")).toBe(1);
  expect(app.count("id:filter-tag")).toBe(1);
  await app.keyboard.press("escape");
  await fake.pumpUntil(app, () => app.count("id:issue-filter-popover-menu") === 0);
  expect(app.count("id:issue-refresh")).toBe(1);
  expect(app.count("id:card-parent-badge")).toBe(1);
  expect(app.count("id:issue-tag-pill")).toBeGreaterThanOrEqual(3);

  // Clicking manual refresh triggers syncing feedback and invalidates issue queries.
  const historyCallsBefore = fake.calls.filter((c) => c.op === "issue.history.list").length;
  await app.press("id:issue-refresh");
  expect(app.count("id:issue-syncing")).toBe(1);
  await fake.pumpUntil(app, () => fake.calls.filter((c) => c.op === "issue.history.list").length > historyCallsBefore);

  // Scope toggle inside filter popover filters to Backlog (2), Active (2: every open status, backlog included) and Closed (1: the canceled one).
  await app.press("id:issue-filter-popover");
  await fake.pumpUntil(app, () => app.count("id:issue-filter-popover-menu") === 1);
  await app.press("id:issue-scope-backlog");
  await fake.pumpUntil(app, () => app.count("id:issue-card") === 2);
  await app.press("id:issue-scope-active");
  await fake.pumpUntil(app, () => app.count("id:issue-card") === 2);
  await app.press("id:issue-scope-closed");
  await fake.pumpUntil(app, () => app.count("id:issue-card") === 1);
  await app.press("id:issue-scope-all");
  await fake.pumpUntil(app, () => app.count("id:issue-card") === 3);
  await app.keyboard.press("escape");
  await fake.pumpUntil(app, () => app.count("id:issue-filter-popover-menu") === 0);

  // Open child draft directly to verify TodoDetail inspector controls, EpochDatePicker, status picker, and trimmed triage actions.
  await app.host.send("route", `/issues/${childIssue.id}`);
  await fake.pumpUntil(app, () => app.count("id:todo-triage-actions") === 1);
  expect(app.count("id:todo-status")).toBe(1);
  expect(app.count("id:issue-parent-picker")).toBe(1);
  expect(app.count("id:issue-tag-editor")).toBe(1);
  expect(app.count("id:issue-start-at")).toBe(1);
  expect(app.count("id:issue-due-at")).toBe(1);
  expect(app.count("id:todo-mark-ready")).toBe(1);
  expect(app.count("id:issue-remove")).toBe(0);
  await app.press("id:issue-more-menu");
  await fake.pumpUntil(app, () => app.count("id:issue-remove") === 1);
  await app.press("id:issue-more-menu");
  await fake.pumpUntil(app, () => app.count("id:issue-remove") === 0);
  expect(app.count("id:todo-mark-done")).toBe(0);
  expect(app.count("id:todo-mark-canceled")).toBe(0);
  expect(app.count("id:todo-stage-pill")).toBe(0);
  expect(app.count("id:todo-review-banner")).toBe(0);

  // EpochDatePicker in inspector omits duplicate leading calendar icon (Property row already renders one).
  expect(app.count("id:issue-start-at-icon")).toBe(0);
  expect(app.count("id:issue-due-at-icon")).toBe(0);

  // Parent trail pill is constrained to max-w-64 and never overlaps #N pill.
  const parentTrailBox = app.layout("id:parent-issue");
  const copyIdBox = app.layout("id:issue-copy-id");
  expect(parentTrailBox).toBeDefined();
  expect(copyIdBox).toBeDefined();
  expect(parentTrailBox!.width).toBeLessThanOrEqual(256);
  if (Math.abs(parentTrailBox!.y - copyIdBox!.y) < Math.min(parentTrailBox!.height, copyIdBox!.height)) {
    expect(parentTrailBox!.x + parentTrailBox!.width).toBeLessThanOrEqual(copyIdBox!.x);
  }

  // EpochDatePicker in inspector picks a date preset (+3d) and commits via Save.
  await app.press("id:issue-start-at-trigger");
  await fake.pumpUntil(app, () => app.count("text:+3d") === 1);
  await app.press("text:+3d");
  await fake.pumpUntil(app, () => app.count("id:issue-save") === 1);
  await app.press("id:issue-save");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "issue.update"));
  const dateUpdate = fake.calls.findLast((c) => c.op === "issue.update");
  expect((dateUpdate?.payload as { startAt?: number } | undefined)?.startAt).toBeGreaterThan(0);

  // Completing via status picker updates status to done (closed) immediately.
  await app.press("id:todo-status-trigger");
  await fake.pumpUntil(app, () => app.count(`text:${t("shared.status.done")}`) >= 1);
  await app.press(`text:${t("shared.status.done")}`);
  await fake.pumpUntil(app, () => app.count("id:todo-closed-note") === 1);
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "issue.status.update"));
  const statusCall = fake.calls.find((c) => c.op === "issue.status.update");
  expect((statusCall?.payload as { status?: string } | undefined)?.status).toBe("done");

  // Open parent issue: sub-issues section with progress bar renders cleanly.
  await app.host.send("route", `/issues/${parentIssue.id}`);
  await fake.pumpUntil(app, () => app.count("id:issue-sub-issues") === 1);
  expect(app.count("id:issue-sub-progress-bar")).toBe(1);
  expect(app.count("id:sub-issue-row")).toBe(1);
});

test("Issue DB-backed pickers (NewIssue repo/helper and ParentPicker) filter via search while fixed enums stay clean dropdowns", async () => {
  setLocale("zh");
  const parentOne = makeIssueFixture({
    id: "i-parent-alpha",
    number: 101,
    title: "Alpha Core Architecture",
    status: "todo",
    stage: { state: "draft", acts: [] },
  });
  const parentTwo = makeIssueFixture({
    id: "i-parent-beta",
    number: 102,
    title: "Beta Polish Pipeline",
    status: "todo",
    stage: { state: "draft", acts: [] },
  });
  const targetIssue = makeIssueFixture({
    id: "i-child-target",
    number: 103,
    title: "Child Picker Target",
    status: "backlog",
    stage: { state: "draft", acts: [] },
  });

  const state: SliceBundle = {
    ...scenarios.typical.state,
    board: sampleBoardSlice([parentOne, parentTwo, targetIssue], 30),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: "/issues", locale: "zh" });
  fake.respond("issue.history.list", [
    { issue: parentOne, sessions: [], missingSessions: [] },
    { issue: parentTwo, sessions: [], missingSessions: [] },
    { issue: targetIssue, sessions: [], missingSessions: [] },
  ]);
  fake.respond("issue.create", (payload: unknown) => {
    const p = payload as { title?: string; parent?: IssueId; startAt?: number };
    return makeIssueFixture({
      id: "i-created-child",
      number: 104,
      title: p.title ?? "Created child",
      status: "backlog",
      ...(p.parent ? { parent: p.parent } : {}),
      ...(p.startAt !== undefined ? { startAt: p.startAt } : {}),
      stage: { state: "draft", acts: [] },
    });
  });
  fake.respond("issue.refine", (payload: unknown) => {
    const p = payload as { id: string; text?: string };
    return makeIssueFixture({ id: p.id, number: 104, title: p.text ?? "Created child", status: "backlog", stage: { state: "draft", acts: [] } });
  });
  fake.respond("issue.update", (payload: unknown) => {
    const p = payload as { id: string; priority?: Issue["priority"] };
    return makeIssueFixture({
      id: p.id,
      number: 104,
      title: "Created child",
      status: "backlog",
      priority: p.priority ?? "medium",
      stage: { state: "draft", acts: [] },
    });
  });

  const app = await open("../../../app/main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-new") === 1);

  // NewIssue repo & helper pickers open downward and include searchable filtering.
  await app.press("id:issue-new");
  await fake.pumpUntil(app, () => app.count("id:issue-new-repo") === 1 && app.count("id:issue-new-helper") === 1);

  const repoTrigger = app.layout("id:issue-new-repo-trigger");
  expect(repoTrigger).toBeDefined();
  await app.press("id:issue-new-repo-trigger");
  await fake.pumpUntil(app, () => app.count("id:issue-new-repo-search") === 1);
  const repoSearch = app.layout("id:issue-new-repo-search");
  expect(repoSearch).toBeDefined();
  expect(repoSearch!.y).toBeGreaterThanOrEqual(repoTrigger!.y + repoTrigger!.height);
  await app.keyboard.press("escape");

  await app.press("id:issue-new-helper-trigger");
  await fake.pumpUntil(app, () => app.count("id:issue-new-helper-search") === 1);
  await app.type("id:issue-new-helper-search", "小林");
  await fake.pump(app);
  expect(app.texts()).toContain("小林");
  expect(app.texts()).not.toContain("老周");
  await app.keyboard.press("escape");

  // NewIssue searchable ParentPicker & EpochDatePicker wire parent + startAt into issue.create (standalone pickers retain leading icon).
  await fake.pumpUntil(app, () => app.count("id:issue-new-parent-trigger") === 1 && app.count("id:issue-new-start-at-trigger") === 1);
  expect(app.count("id:issue-new-start-at-icon")).toBe(1);
  expect(app.count("id:issue-new-due-at-icon")).toBe(1);
  await app.press("id:issue-new-parent-trigger");
  await fake.pumpUntil(app, () => app.count("id:issue-new-parent-search") === 1);
  await app.type("id:issue-new-parent-search", "Beta");
  await fake.pump(app);
  expect(app.texts()).toContain("#102 Beta Polish Pipeline");
  expect(app.texts()).not.toContain("#101 Alpha Core Architecture");
  await app.press("text:#102 Beta Polish Pipeline");

  await app.press("id:issue-new-start-at-trigger");
  await fake.pumpUntil(app, () => app.count("text:+3d") === 1);
  await app.press("text:+3d");
  await fake.pumpUntil(app, () => app.count("id:issue-new-dates") === 1);

  // Opened from the todo lane, so the lane's status is preset.
  expect(app.shows(`id:issue-new-status >> text:${t("shared.status.todo")}`)).toBe(true);
  await app.press("id:issue-new-priority-trigger");
  await fake.pumpUntil(app, () => app.count(`text:${t("shared.priority.high")}`) >= 1);
  await app.press(`text:${t("shared.priority.high")}`);
  await fake.pumpUntil(app, () => app.shows(`id:issue-new-priority >> text:${t("shared.priority.high")}`));
  expect(app.shows(`id:issue-new-keep >> text:${t("web.base.verb.create")}`)).toBe(true);
  expect(app.shows(`id:issue-new-dialog-never >> text:${t("web.base.verb.cancel")}`)).toBe(true);

  await app.type("id:issue-new-text", "Child task from NewIssue");
  await app.press("id:issue-new-keep");
  await fake.pumpUntil(app, () => app.count("id:issue-new-dialog") === 0);
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "issue.update"));
  expect(fake.calls.findLast((c) => c.op === "issue.update")?.payload).toMatchObject({ id: "i-created-child", priority: "high" });
  const createdCall = fake.calls.findLast((c) => c.op === "issue.create");
  expect(createdCall?.payload).toMatchObject({
    title: "Child task from NewIssue",
    parent: "i-parent-beta",
  });
  expect((createdCall?.payload as { startAt?: number } | undefined)?.startAt).toBeGreaterThan(0);

  // TodoDetail: ParentPicker and status (typed to filter, keyboard-first) are searchable; priority/deliver stay plain enum dropdowns.
  await app.host.send("route", `/issues/${targetIssue.id}`);
  await fake.pumpUntil(app, () => app.count("id:issue-parent-picker") === 1);

  await app.press("id:todo-status-trigger");
  await fake.pump(app);
  expect(app.count("id:todo-status-search")).toBe(1);
  await app.keyboard.press("escape");

  await app.press("id:issue-priority-trigger");
  await fake.pump(app);
  expect(app.count("id:issue-priority-search")).toBe(0);
  await app.keyboard.press("escape");

  await app.press("id:issue-deliver-trigger");
  await fake.pump(app);
  expect(app.count("id:issue-deliver-search")).toBe(0);
  await app.keyboard.press("escape");

  await app.press("id:issue-parent-picker-trigger");
  await fake.pumpUntil(app, () => app.count("id:issue-parent-picker-search") === 1);
  await app.type("id:issue-parent-picker-search", "Beta");
  await fake.pump(app);
  expect(app.texts()).toContain("#102 Beta Polish Pipeline");
  expect(app.texts()).not.toContain("#101 Alpha Core Architecture");
});

test("Searchable OwnerPicker sets owner on NewIssue, TodoDetail, and IssueDetail without touching assignments", async () => {
  setLocale("zh");
  const targetIssue = makeIssueFixture({
    id: "i-owner-todo",
    number: 201,
    title: "Editable draft task for owner test",
    status: "todo",
    owner: { kind: "user", id: "self" },
    stage: { state: "draft", acts: [] },
  });
  const runningSession = makeFailedSession("s-owner-run", "Working on issue");
  const runningIssue = makeIssueFixture({
    id: "i-owner-running",
    number: 202,
    title: "Running task for owner delegation",
    status: "in_progress",
    owner: { kind: "user", id: "alice" },
    assignments: [
      {
        id: "a-run",
        issue: "i-owner-running" as IssueId,
        agent: "laozhou",
        assignedAt: SCENARIO_NOW - 1000,
        executions: [{ kind: "worker", session: runningSession.id, startedAt: SCENARIO_NOW - 1000 }],
      },
    ],
    assignedAgent: "laozhou",
    sessions: [runningSession.id],
    stage: { state: "stuck", stuck: "failed", acts: [] },
  });
  const base = scenarios.typical;
  const state: SliceBundle = {
    ...base.state,
    board: sampleBoardSlice([targetIssue, runningIssue], 15),
  };
  const fake = fakeHost({ state, responses: base.responses }, { route: "/issues", locale: "zh" });
  fake.respond("issue.create", (payload: unknown) => {
    const p = payload as { title?: string; owner?: Issue["owner"] };
    return makeIssueFixture({
      id: "i-owner-created",
      number: 203,
      title: p.title ?? "Owner test task",
      status: "backlog",
      ...(p.owner ? { owner: p.owner } : {}),
      stage: { state: "draft", acts: [] },
    });
  });
  fake.respond("issue.refine", (payload: unknown) => {
    const p = payload as { id: string; text?: string };
    return makeIssueFixture({
      id: p.id,
      number: 203,
      title: p.text ?? "Owner test task",
      status: "backlog",
      stage: { state: "draft", acts: [] },
    });
  });
  fake.respond("issue.update", (payload: unknown) => {
    const p = payload as { id: string; owner?: Issue["owner"] };
    const existing = p.id === runningIssue.id ? runningIssue : targetIssue;
    return {
      ...existing,
      ...(p.owner ? { owner: p.owner } : {}),
      seq: 21,
    };
  });
  fake.respond("issue.history.list", [
    { issue: targetIssue, sessions: [], missingSessions: [] },
    { issue: runningIssue, sessions: [runningSession], missingSessions: [] },
  ]);

  const app = await open("../../../app/main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-card") === 2);

  // 1. NewIssue: searchable OwnerPicker lists self, collaborators (alice/bob), and Expert agents (laozhou/xiaolin).
  await app.press("id:issue-toolbar-new");
  await fake.pumpUntil(app, () => app.count("id:issue-new-owner-trigger") === 1);
  await app.press("id:issue-new-owner-trigger");
  await fake.pumpUntil(app, () => app.count("id:issue-new-owner-search") === 1);
  await app.type("id:issue-new-owner-search", "老周");
  await fake.pumpUntil(app, () => app.count("id:issue-new-owner-option-agent:laozhou") === 1);
  expect(app.texts()).not.toContain("alice");
  await app.press("id:issue-new-owner-option-agent:laozhou");
  await fake.pumpUntil(app, () => app.count("id:issue-new-owner-search") === 0);

  await app.type("id:issue-new-text", "Owner test task");
  await app.press("id:issue-new-keep");
  await fake.pumpUntil(app, () => app.count("id:issue-new-dialog") === 0);
  const created = fake.calls.findLast((c) => c.op === "issue.create");
  expect(created?.payload).toMatchObject({
    title: "Owner test task",
    owner: { kind: "agent", id: "laozhou" },
  });

  // 2. TodoDetail: OwnerPicker updates owner to collaborator alice cleanly.
  await app.host.send("route", `/issues/${targetIssue.id}`);
  await fake.pumpUntil(app, () => app.count("id:issue-owner-trigger") === 1);
  await app.press("id:issue-owner-trigger");
  await fake.pumpUntil(app, () => app.count("id:issue-owner-search") === 1);
  await app.type("id:issue-owner-search", "alice");
  await fake.pumpUntil(app, () => app.count("text:alice") >= 1);
  await app.press("text:alice");
  await fake.pumpUntil(app, () => app.count("id:issue-save") === 1);
  await app.press("id:issue-save");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "issue.update"));
  const todoOwnerUpd = fake.calls.findLast((c) => c.op === "issue.update");
  expect(todoOwnerUpd?.payload).toMatchObject({
    id: targetIssue.id,
    owner: { kind: "user", id: "alice" },
  });

  // 3. IssueDetail: OwnerPicker delegates running issue owner to Expert agent without changing execution assignments.
  await app.host.send("route", `/issues/${runningIssue.id}`);
  await fake.pumpUntil(app, () => app.count("id:issue-owner-trigger") === 1);
  await app.press("id:issue-owner-trigger");
  await fake.pumpUntil(app, () => app.count("id:issue-owner-search") === 1);
  await app.type("id:issue-owner-search", "小林");
  await fake.pumpUntil(app, () => app.count("text:小林") >= 1);
  await app.press("text:小林");
  await fake.pumpUntil(app, () => fake.calls.filter((c) => c.op === "issue.update").length >= 2);
  const detailOwnerUpd = fake.calls.findLast((c) => c.op === "issue.update");
  expect(detailOwnerUpd?.payload).toMatchObject({
    id: runningIssue.id,
    owner: { kind: "agent", id: "xiaolin" },
  });

  await fake.pumpUntil(app, () => app.count("id:toast-undo") >= 1);
  const updatesBeforeUndo = fake.calls.filter((c) => c.op === "issue.update").length;
  await app.press(`id:toast-undo >> nth=${app.count("id:toast-undo") - 1}`);
  await fake.pumpUntil(app, () => fake.calls.filter((c) => c.op === "issue.update").length > updatesBeforeUndo);
  expect((fake.calls.findLast((c) => c.op === "issue.update")?.payload as { owner?: unknown } | undefined)?.owner).not.toEqual({
    kind: "agent",
    id: "xiaolin",
  });
});

test("Group By renders collapsible groups across Kanban & List, and hierarchy modes fold children into clickable parent card rows", async () => {
  setLocale("zh");
  const parentOne = makeIssueFixture({
    id: "i-hier-parent-1",
    number: 301,
    title: "Parent epic A",
    status: "todo",
    priority: "urgent",
    owner: { kind: "user", id: "self" },
    stage: { state: "draft", acts: [] },
  });
  const childOne = makeIssueFixture({
    id: "i-hier-child-1",
    number: 302,
    title: "Child task A1",
    parent: "i-hier-parent-1" as IssueId,
    status: "in_progress",
    priority: "high",
    owner: { kind: "agent", id: "laozhou" },
    stage: { state: "draft", acts: [] },
  });
  const childTwo = makeIssueFixture({
    id: "i-hier-child-2",
    number: 303,
    title: "Child task A2",
    parent: "i-hier-parent-1" as IssueId,
    status: "done",
    priority: "medium",
    owner: { kind: "user", id: "alice" },
    stage: { state: "done", acts: [] },
  });
  const standalone = makeIssueFixture({
    id: "i-hier-solo",
    number: 304,
    title: "Standalone top-level task",
    status: "backlog",
    priority: "low",
    owner: { kind: "user", id: "self" },
    stage: { state: "draft", acts: [] },
  });

  const allIssues = [parentOne, childOne, childTwo, standalone];
  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: sampleBoardSlice(allIssues, 20),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: "/issues", locale: "zh" });
  fake.respond(
    "issue.history.list",
    allIssues.map((issue) => ({ issue, sessions: [], missingSessions: [] })),
  );

  const app = await open("../../../app/main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-card") === 4);

  // Toolbar folds Group By and Hierarchy cleanly into DisplayMenu without inline layout clutter.
  expect(app.count("id:issue-layout-bar")).toBe(0);

  // Switch Group By -> Owner via DisplayMenu in Kanban board: creates collapsible owner swimlane groups with counts.
  const pickGroupBy = async (value: string) => {
    await app.press("id:group-by-trigger");
    await fake.pumpUntil(app, () => app.count(`id:group-by-option-${value}`) === 1);
    await app.press(`id:group-by-option-${value}`);
  };

  await app.press("id:display");
  await fake.pumpUntil(app, () => app.count("id:display-menu") === 1);
  expect(app.shows(`id:display-keys >> text:${t("web.issue.display.keyMove")}`)).toBe(true);
  await pickGroupBy("owner");
  await fake.pumpUntil(app, () => app.count("id:issue-group-user:self") === 1);
  expect(app.count("id:issue-group-user:alice")).toBe(1);
  expect(app.count("id:issue-group-agent:laozhou")).toBe(1);
  expect(app.count("id:issue-group-body")).toBe(3);

  // Close DisplayMenu before interacting with board swimlane groups.
  await app.press("id:display");
  await fake.pumpUntil(app, () => app.count("id:display-menu") === 0);

  // Collapse the self owner group in Kanban.
  await app.press("id:issue-group-user:self");
  await fake.pumpUntil(app, () => app.count("id:issue-group-body") === 2);

  // Switch to List view & Group By -> Priority via DisplayMenu; verify 4 priority groups and collapsible toggle.
  await app.press("id:issue-view-list");
  await fake.pumpUntil(app, () => app.count("id:issue-list") === 1);
  await app.press("id:display");
  await fake.pumpUntil(app, () => app.count("id:display-menu") === 1);
  await pickGroupBy("priority");
  await fake.pumpUntil(app, () => app.count("id:issue-group-urgent") === 1);
  expect(app.count("id:issue-group-high")).toBe(1);
  expect(app.count("id:issue-group-medium")).toBe(1);
  expect(app.count("id:issue-group-low")).toBe(1);

  // Reset Group By -> None and switch back to Kanban for hierarchy verification.
  await pickGroupBy("none");
  await app.press("id:display");
  await fake.pumpUntil(app, () => app.count("id:display-menu") === 0);
  await app.press("id:issue-view-board");
  await fake.pumpUntil(app, () => app.count("id:issue-board") === 1);

  // Switch Hierarchy -> top_level via DisplayMenu: child cards disappear from outer board, leaving parentOne + standalone (2 outer cards).
  await app.press("id:display");
  await fake.pumpUntil(app, () => app.count("id:display-menu") === 1);
  await app.press("id:hierarchy-mode-top_level");
  await fake.pumpUntil(app, () => app.count("id:issue-card") === 2);
  expect(app.count("id:card-children")).toBe(1);
  expect(app.count("id:card-child-i-hier-child-1")).toBe(1);
  expect(app.count("id:card-child-i-hier-child-2")).toBe(1);
  expect(app.texts()).toContain("1/2");

  // Switch Hierarchy -> parents_only via DisplayMenu: only parentOne remains as outer card (1 outer card), with children still inside.
  await app.press("id:hierarchy-mode-parents_only");
  await fake.pumpUntil(app, () => app.count("id:issue-card") === 1);
  expect(app.count("id:card-child-i-hier-child-1")).toBe(1);
  await app.press("id:display");
  await fake.pumpUntil(app, () => app.count("id:display-menu") === 0);

  // Clicking a compact child row directly opens that child's Quick-Peek modal (not the parent).
  await app.press("id:card-child-i-hier-child-1");
  await fake.pumpUntil(app, () => app.count("id:issue-peek-modal") === 1);
  expect(app.texts()).toContain("#301 Parent epic A");
  expect(app.texts()).toContain("Child task A1");
});

test("BlockedByPicker edits blockedBy with cycle-safe options and clickable Blocked-by chips navigate across Board, List, and Timeline", async () => {
  setLocale("en");
  const dayStart = Date.UTC(2026, 10, 20);
  const blockerA = makeIssueFixture({
    id: "i-dep-a",
    number: 401,
    title: "Core API contract",
    status: "todo",
    startAt: dayStart,
    dueAt: dayStart + 86_400_000,
    stage: { state: "draft", acts: [] },
  });
  const blockedB = makeIssueFixture({
    id: "i-dep-b",
    number: 402,
    title: "UI integration task",
    status: "backlog",
    blockedBy: ["i-dep-a" as IssueId],
    startAt: dayStart + 86_400_000,
    dueAt: dayStart + 2 * 86_400_000,
    stage: { state: "draft", acts: [] },
  });
  const candidateC = makeIssueFixture({
    id: "i-dep-c",
    number: 403,
    title: "Telemetry verifier",
    status: "in_progress",
    assignments: [
      {
        id: "assign-dep-c",
        issue: "i-dep-c" as IssueId,
        agent: "laozhou",
        assignedAt: SCENARIO_NOW - 10_000,
        executions: [{ kind: "worker", session: "s-dep-c" as SessionId, startedAt: SCENARIO_NOW - 10_000 }],
      },
    ],
    assignedAgent: "laozhou",
    sessions: ["s-dep-c" as SessionId],
    stage: { state: "working", acts: [] },
  });
  const depSession = makeFailedSession("s-dep-c", "Running telemetry");

  const spanA = {
    startMs: dayStart,
    endMs: dayStart + 86_400_000,
    durationDays: 2,
    hasExplicitStart: true,
    hasExplicitDue: true,
    rolledUp: false,
    overdue: false,
  };
  const spanB = {
    startMs: dayStart + 86_400_000,
    endMs: dayStart + 2 * 86_400_000,
    durationDays: 2,
    hasExplicitStart: true,
    hasExplicitDue: true,
    rolledUp: false,
    overdue: false,
  };
  let issuesState = [blockerA, blockedB, candidateC];
  let seq = 30;
  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: {
      seq,
      issues: issuesState,
      boardSummary: {
        laneCounts: { backlog: 1, todo: 1, inProgress: 1, inReview: 0, done: 0, canceled: 0 },
        runningSlots: 0,
        maxRunning: 3,
        tags: [],
        byIssue: {
          [blockerA.id]: { lane: "todo", cardKind: "todo", familyDone: 0, familyTotal: 0, schedule: spanA },
          [blockedB.id]: { lane: "backlog", cardKind: "todo", familyDone: 0, familyTotal: 0, schedule: spanB },
          [candidateC.id]: { lane: "in_progress", cardKind: "issue", familyDone: 0, familyTotal: 0 },
        },
        schedule: {
          todayDayMs: dayStart,
          scheduled: [
            { issueId: blockerA.id, span: spanA, depth: 0, isParent: false, childCount: 0 },
            { issueId: blockedB.id, span: spanB, depth: 0, isParent: false, childCount: 0 },
          ],
          unscheduledIds: [candidateC.id],
        },
      },
    },
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: "/issues", locale: "en" });
  fake.respond("issue.history.list", () =>
    issuesState.map((issue) => ({
      issue,
      sessions: issue.id === candidateC.id ? [depSession] : [],
      missingSessions: [],
    })),
  );
  fake.respond("issue.update", (payload: unknown) => {
    const p = payload as { id: string; blockedBy?: string[] };
    issuesState = issuesState.map((item) =>
      item.id === p.id
        ? {
            ...item,
            ...(p.blockedBy !== undefined ? { blockedBy: p.blockedBy.map((id) => id as IssueId) } : {}),
          }
        : item,
    );
    const updated = issuesState.find((i) => i.id === p.id)!;
    return { ...updated, seq: ++seq };
  });

  const app = await open("../../../app/main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    locale: "en-US",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:card-blocked-by-i-dep-a") === 1);

  // 1. Kanban Board renders clickable "Blocked by #401" chip; clicking it peeks #401 (not #402).
  expect(app.shows("id:card-blocked-by-i-dep-a >> text:#401")).toBe(true);
  await app.press("id:card-blocked-by-i-dep-a");
  await fake.pumpUntil(app, () => app.count("id:issue-peek-modal") === 1);
  expect(app.texts()).toContain("Core API contract");
  await app.press("id:issue-peek-close");
  await fake.pumpUntil(app, () => app.count("id:issue-peek-modal") === 0);

  // 2. List view renders clickable "Blocked by #401" chip; clicking it peeks #401.
  await app.press("id:issue-view-list");
  await fake.pumpUntil(app, () => app.count("id:row-blocked-by-i-dep-a") === 1);
  await app.press("id:row-blocked-by-i-dep-a");
  await fake.pumpUntil(app, () => app.count("id:issue-peek-modal") === 1);
  expect(app.texts()).toContain("Core API contract");
  await app.press("id:issue-peek-close");
  await fake.pumpUntil(app, () => app.count("id:issue-peek-modal") === 0);

  // 3. Timeline view renders clickable "Blocked by #401" chip; clicking it peeks #401.
  await app.press("id:issue-view-timeline");
  await fake.pumpUntil(app, () => app.count("id:timeline-blocked-by-i-dep-a") === 1);
  await app.press("id:timeline-blocked-by-i-dep-a");
  await fake.pumpUntil(app, () => app.count("id:issue-peek-modal") === 1);
  expect(app.texts()).toContain("Core API contract");
  await app.press("id:issue-peek-close");
  await fake.pumpUntil(app, () => app.count("id:issue-peek-modal") === 0);

  // 4. TodoDetail: BlockedByPicker excludes self and cycle-forming B (#402) on A (#401), and adds #403 to B (#402).
  await app.host.send("route", `/issues/${blockerA.id}`);
  await fake.pumpUntil(app, () => app.count("id:issue-blocked-by-picker-trigger") === 1);
  await app.press("id:issue-blocked-by-picker-trigger");
  await fake.pumpUntil(app, () => app.count("text:#403 Telemetry verifier") === 1);
  expect(app.count("text:#402 UI integration task")).toBe(0);
  await app.keyboard.press("escape");

  await app.host.send("route", `/issues/${blockedB.id}`);
  await fake.pumpUntil(app, () => app.count("id:issue-blocked-by-picker-trigger") === 1);
  await app.type("id:issue-blocked-by-picker-input", "Telemetry");
  await fake.pumpUntil(app, () => app.count("text:#403 Telemetry verifier") === 1);
  await app.press("text:#403 Telemetry verifier");
  await fake.pumpUntil(app, () => app.count("id:issue-save") === 1);
  await app.press("id:issue-save");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "issue.update"));
  const todoUpd = fake.calls.findLast((c) => c.op === "issue.update");
  expect(todoUpd?.payload).toMatchObject({
    id: blockedB.id,
    blockedBy: [blockerA.id, candidateC.id],
  });

  // 5. IssueDetail (running issue): BlockedByPicker updates blockedBy immediately via intent.
  await app.host.send("route", `/issues/${candidateC.id}`);
  await fake.pumpUntil(app, () => app.count("id:issue-blocked-by-picker-trigger") === 1);
  await app.press("id:issue-blocked-by-picker-trigger");
  await fake.pumpUntil(app, () => app.count("text:#401 Core API contract") === 1);
  await app.press("text:#401 Core API contract");
  await fake.pumpUntil(app, () => fake.calls.filter((c) => c.op === "issue.update").length >= 2);
  const detailUpd = fake.calls.findLast((c) => c.op === "issue.update");
  expect(detailUpd?.payload).toMatchObject({
    id: candidateC.id,
    blockedBy: [blockerA.id],
  });
});

test("Keyboard j/k/Enter/e navigation composes with Hierarchy while cards and rows omit multi-select checkboxes and Shift+click opens normally", async () => {
  setLocale("en");
  const t1 = makeIssueFixture({
    id: "i-kbd-1",
    number: 501,
    title: "First backlog item",
    status: "backlog",
    moves: movesFrom("backlog", ["todo", "in_progress", "in_review", "done", "canceled"]),
    priority: "medium",
    stage: { state: "draft", acts: [] },
  });
  const t2 = makeIssueFixture({
    id: "i-kbd-2",
    number: 502,
    title: "Second todo item",
    status: "todo",
    moves: movesFrom("todo", ["backlog", "in_progress", "in_review", "done", "canceled"]),
    priority: "high",
    stage: { state: "draft", acts: [] },
  });
  const t3 = makeIssueFixture({
    id: "i-kbd-3",
    number: 503,
    title: "Third review item",
    status: "in_review",
    moves: movesFrom("in_review", ["backlog", "todo", "in_progress", "done", "canceled"], true),
    priority: "low",
    stage: { state: "reviewing", acts: [] },
  });
  const childHidden = makeIssueFixture({
    id: "i-kbd-child",
    number: 504,
    title: "Hidden child in top_level mode",
    parent: t2.id,
    status: "todo",
    moves: movesFrom("todo", ["backlog", "in_progress", "done", "canceled"]),
    priority: "urgent",
    stage: { state: "draft", acts: [] },
  });

  const all = [t1, t2, t3, childHidden];
  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: sampleBoardSlice(all, 40),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: "/issues", locale: "en" });
  fake.respond(
    "issue.history.list",
    all.map((issue) => ({ issue, sessions: [], missingSessions: [] })),
  );

  const app = await open("../../../app/main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    locale: "en-US",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-card") === 4);

  // Kanban cards render zero multi-select checkboxes (#138).
  expect(app.count("id:issue-select-i-kbd-1")).toBe(0);
  expect(app.count("id:batch-triage-bar")).toBe(0);

  // Compose with Hierarchy -> top_level via DisplayMenu (hides i-kbd-child, leaving 3 top-level cards: 501, 502, 503).
  await app.press("id:display");
  await fake.pumpUntil(app, () => app.count("id:display-menu") === 1);
  await app.press("id:hierarchy-mode-top_level");
  await fake.pumpUntil(app, () => app.count("id:issue-card") === 3);
  await app.keyboard.press("escape");
  await fake.pumpUntil(app, () => app.count("id:display-menu") === 0);

  // j moves focus to first item (#501), j again to #502, Enter opens Quick-Peek for #502.
  await app.keyboard.press("j");
  await app.keyboard.press("j");
  await app.keyboard.press("enter");
  await fake.pumpUntil(app, () => app.count("id:issue-peek-modal") === 1);
  expect(app.texts()).toContain("Second todo item");
  await app.back();
  await fake.pumpUntil(app, () => app.count("id:issue-peek-modal") === 0);

  // k moves focus back to #501; e opens full Issue detail page for #501, Escape returns to board.
  await app.keyboard.press("k");
  await app.keyboard.press("e");
  await fake.pumpUntil(app, () => app.count("id:issue") === 1);
  expect(app.texts()).toContain("First backlog item");
  await app.keyboard.press("escape");
  await fake.pumpUntil(app, () => app.count("id:issue-board") === 1);

  // Pressing x does not open BatchTriageBar; Shift+click opens the card normally without multi-select.
  await app.keyboard.press("x");
  await fake.pump(app);
  expect(app.count("id:batch-triage-bar")).toBe(0);

  await app.keyboard.down("shift");
  await app.press("text:Third review item");
  await app.keyboard.up("shift");
  await fake.pumpUntil(app, () => app.count("id:issue-peek-modal") === 1);
  expect(app.count("id:batch-triage-bar")).toBe(0);
  await app.press("id:issue-peek-close");
  await fake.pumpUntil(app, () => app.count("id:issue-peek-modal") === 0);

  // List rows also omit multi-select checkboxes.
  await app.press("id:issue-view-list");
  await fake.pumpUntil(app, () => app.count("id:issue-list") === 1);
  expect(app.count("id:issue-select-i-kbd-1")).toBe(0);
});

test("Issue detail displays and updates non-blocking relations without blocking status", async () => {
  setLocale("en");
  const primary = makeIssueFixture({
    id: "i-rel-1",
    number: 601,
    title: "Primary API endpoint",
    status: "backlog",
    relations: [{ kind: "related", issue: issueId("i-rel-2") }],
    stage: { state: "draft", acts: [] },
  });
  const peer = makeIssueFixture({
    id: "i-rel-2",
    number: 602,
    title: "Related schema update",
    status: "backlog",
    relations: [{ kind: "related", issue: issueId("i-rel-1") }],
    stage: { state: "draft", acts: [] },
  });
  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: sampleBoardSlice([primary, peer], 50),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${primary.id}`, locale: "en" });
  fake.respond("issue.history.list", [
    { issue: primary, sessions: [], missingSessions: [] },
    { issue: peer, sessions: [], missingSessions: [] },
  ]);
  fake.respond("issue.update", (payload: unknown) => ({
    ...primary,
    ...(payload as Record<string, unknown>),
    seq: 51,
  }));

  const app = await open("../../../app/main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    locale: "en-US",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });

  await fake.pumpUntil(app, () => app.count("id:issue-relations-picker") === 1 && app.count("id:detail-relations") === 1);
  expect(app.texts()).toContain("Related #602");
  // Editable inspector omits duplicate RelationChips beneath Combobox (kept only for readonly mode).
  expect(app.count("id:issue-relations-picker-chips")).toBe(0);
  expect(app.count("id:issue-relations-picker-readonly")).toBe(0);

  // Clear relations via picker clear button and Save.
  await app.press("id:issue-relations-picker-clear");
  await fake.pumpUntil(app, () => app.count("id:issue-save") === 1);
  await app.press("id:issue-save");
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "issue.update"));
  expect(fake.calls.find((c) => c.op === "issue.update")?.payload).toMatchObject({
    id: primary.id,
    relations: [],
  });
});

test("Quick-Peek header status badge matches TodoDetail inspector status label on backlog drafts", async () => {
  setLocale("zh");
  const draftIssue = makeIssueFixture({
    id: "i-peek-draft",
    number: 603,
    title: "Backlog draft consistency check",
    status: "backlog",
    repo: "vibevalley",
    stage: { state: "draft", acts: [] },
  });
  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: sampleBoardSlice([draftIssue], 60),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: "/issues", locale: "zh" });
  fake.respond("issue.history.list", [{ issue: draftIssue, sessions: [], missingSessions: [] }]);

  const app = await open("../../../app/main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-card") === 1);

  await app.press("id:issue-card");
  await fake.pumpUntil(app, () => app.count("id:issue-peek-modal") === 1 && app.count("id:todo-status") === 1);
  expect(app.shows(`id:issue-peek-status >> text:${t("shared.status.backlog")}`)).toBe(true);
  expect(app.shows(`id:todo-status >> text:${t("shared.status.backlog")}`)).toBe(true);
});

test("Unified DisplayMenu toggles density, field visibility, persistence, and reset across Board, List, Timeline, and Calendar", async () => {
  setLocale("zh");
  const todayMs = Date.UTC(2026, 10, 20);
  const child = makeIssueFixture({
    id: "i-disp-child",
    number: 702,
    title: "Child item for progress",
    parent: "i-disp-main" as IssueId,
    status: "done",
    stage: { state: "done", acts: [] },
  });
  const cardIssue = makeIssueFixture({
    id: "i-disp-main",
    number: 701,
    title: "Display presentation verification card",
    status: "todo",
    priority: "urgent",
    repo: "vibevalley",
    owner: { kind: "user", id: "self" },
    tags: ["UX", "架构"],
    startAt: todayMs,
    dueAt: todayMs + 86_400_000,
    attachments: [{ id: "att-disp", name: "shot.png", type: "image/png", size: 2048 }],
    assignments: [
      {
        id: "a-disp",
        issue: "i-disp-main" as IssueId,
        agent: "laozhou",
        assignedAt: SCENARIO_NOW - 10_000,
        executions: [],
      },
    ],
    assignedAgent: "laozhou",
    stage: { state: "draft", acts: [] },
  });

  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: {
      seq: 70,
      issues: [cardIssue, child],
      boardSummary: {
        laneCounts: { backlog: 0, todo: 1, inProgress: 0, inReview: 0, done: 1, canceled: 0 },
        runningSlots: 0,
        maxRunning: 3,
        tags: [],
        byIssue: {
          [cardIssue.id]: {
            lane: "todo",
            cardKind: "family",
            familyDone: 1,
            familyTotal: 1,
            preview: { attachmentId: "att-disp", isCompare: false },
            schedule: {
              startMs: todayMs,
              endMs: todayMs + 86_400_000,
              durationDays: 2,
              hasExplicitStart: true,
              hasExplicitDue: true,
              rolledUp: false,
              overdue: false,
            },
          },
          [child.id]: { lane: "done", cardKind: "todo", familyDone: 0, familyTotal: 0 },
        },
        schedule: {
          todayDayMs: todayMs,
          scheduled: [
            {
              issueId: cardIssue.id,
              span: {
                startMs: todayMs,
                endMs: todayMs + 86_400_000,
                durationDays: 2,
                hasExplicitStart: true,
                hasExplicitDue: true,
                rolledUp: false,
                overdue: false,
              },
              depth: 0,
              isParent: true,
              childCount: 1,
            },
          ],
          unscheduledIds: [],
        },
      },
    },
  };

  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: "/issues", locale: "zh" });
  fake.respond("issue.history.list", [
    { issue: cardIssue, sessions: [], missingSessions: [] },
    { issue: child, sessions: [], missingSessions: [] },
  ]);
  fake.respond("attachment.file", (payload: unknown) => {
    const id = (payload as { id?: string } | undefined)?.id ?? "";
    return { path: `/tmp/${id}.png`, type: "image/png", name: `${id}.png` };
  });

  const app = await open("../../../app/main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-card") === 2 && app.count("id:card-preview") === 1);

  // Default state: comfortable density, all fields visible, no active dot or reset button.
  expect(app.count("id:display-active-dot")).toBe(0);
  expect(app.count("id:card-owner")).toBe(1);
  expect(app.count("id:card-tags")).toBe(1);
  expect(app.count("id:card-date")).toBe(1);
  expect(app.count("id:card-preview")).toBe(1);
  expect(app.texts()).toContain("#701");
  expect(app.texts()).toContain("1/1");
  const comfortableCardBox = app.layout("id:lane-todo >> id:issue-card >> nth=0")!;

  // Open DisplayMenu and toggle compact density + hide preview/tags/dates/owner/number/repo.
  await app.press("id:display");
  await fake.pumpUntil(app, () => app.count("id:display-menu") === 1);
  expect(app.count("id:display-reset")).toBe(0);
  for (const field of ["number", "priority", "repo", "owner", "agent", "tags", "dates", "progress", "preview"]) {
    expect(app.count(`id:display-field-${field}`)).toBe(1);
  }

  await app.press("id:density-compact");
  await app.press("id:display-field-preview");
  await app.press("id:display-field-tags");
  await app.press("id:display-field-dates");
  await app.press("id:display-field-owner");
  await app.press("id:display-field-number");
  await app.press("id:display-field-repo");
  await fake.pump(app);

  expect(app.count("id:display-active-dot")).toBe(1);
  expect(app.count("id:display-reset")).toBe(1);
  expect(app.count("id:card-preview")).toBe(0);
  expect(app.count("id:card-tags")).toBe(0);
  expect(app.count("id:card-date")).toBe(0);
  expect(app.count("id:card-owner")).toBe(0);
  expect(app.shows("id:lane-todo >> text:#701")).toBe(false);

  const compactCardBox = app.layout("id:lane-todo >> id:issue-card >> nth=0")!;
  expect(compactCardBox.height).toBeLessThan(comfortableCardBox.height);

  // Stored look persists to app storage.
  const persisted = JSON.parse(app.storage()["vibevalley.board.look"] ?? "{}") as {
    density?: string;
    fields?: Record<string, boolean>;
  };
  expect(persisted.density).toBe("compact");
  expect(persisted.fields?.preview).toBe(false);
  expect(persisted.fields?.tags).toBe(false);

  await app.keyboard.press("escape");
  await fake.pumpUntil(app, () => app.count("id:display-menu") === 0);

  // List view honors compact density and hidden fields.
  await app.press("id:issue-view-list");
  await fake.pumpUntil(app, () => app.count("id:issue-list") === 1);
  expect(app.count("id:row-tags")).toBe(0);
  expect(app.count("id:row-date")).toBe(0);
  expect(app.count("id:row-updated-at")).toBe(0);
  expect(app.count("id:row-owner")).toBe(0);

  // Timeline view honors compact density (30px row height) and hidden #701 number.
  await app.press("id:issue-view-timeline");
  await fake.pumpUntil(app, () => app.count("id:issue-timeline") === 1);
  const compactTimelineRow = app.layout("id:timeline-row >> nth=0")!;
  expect(compactTimelineRow.height).toBe(30);
  expect(app.count("id:timeline-row >> text:#701")).toBe(0);

  // Calendar view honors compact density and hidden #701 number.
  await app.press("id:issue-view-calendar");
  await fake.pumpUntil(app, () => app.count("id:issue-calendar") === 1);
  expect(app.count("id:calendar-pill >> text:#701")).toBe(0);

  // Reset inside DisplayMenu restores defaults while keeping current view ("calendar").
  await app.press("id:display");
  await fake.pumpUntil(app, () => app.count("id:display-reset") === 1);
  await app.press("id:display-reset");
  await fake.pumpUntil(app, () => app.count("id:display-reset") === 0);
  expect(app.count("id:issue-calendar")).toBe(1);
  expect(app.count("id:display-active-dot")).toBe(0);
  expect(app.count("id:calendar-pill >> text:#701")).toBe(1);

  await app.press("id:display");
  await fake.pumpUntil(app, () => app.count("id:display-menu") === 0);
  await app.press("id:issue-view-timeline");
  await fake.pumpUntil(app, () => app.count("id:issue-timeline") === 1);
  expect(app.layout("id:timeline-row >> nth=0")!.height).toBe(38);
  expect(app.count("id:timeline-row >> text:#701")).toBe(1);
});

test("External teammates are searchable and selectable in OwnerPicker, shown with code/name on cards and rows, and excluded from OAR AgentSelect", async () => {
  setLocale("zh");
  const baseAgents = scenarios.typical.responses["agent.list"] as Agent[];
  const externalTeammate: Agent = {
    ...baseAgents[1],
    id: "antigravity-ide",
    code: "W-04",
    name: "Antigravity",
    role: "worker",
    mode: "external",
    runtime: "antigravity",
    enabled: true,
    look: { ...baseAgents[1].look, avatar: "avatar-architect" },
  };
  const externalOwned = makeIssueFixture({
    id: "i-ext-owner",
    number: 801,
    title: "External teammate issue",
    status: "todo",
    owner: { kind: "agent", id: "antigravity-ide" },
    stage: { state: "draft", acts: [] },
  });
  const base = scenarios.typical;
  const state: SliceBundle = {
    ...base.state,
    board: sampleBoardSlice([externalOwned], 15),
  };
  const fake = fakeHost({ state, responses: base.responses }, { route: "/issues", locale: "zh" });
  fake.respond("agent.list", () => [...baseAgents, externalTeammate]);
  fake.respond("issue.create", (payload: unknown) => {
    const p = payload as { title?: string; owner?: Issue["owner"] };
    return makeIssueFixture({
      id: "i-ext-created",
      number: 802,
      title: p.title ?? "Created",
      status: "backlog",
      ...(p.owner ? { owner: p.owner } : {}),
      stage: { state: "draft", acts: [] },
    });
  });

  const app = await open("../../../app/main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-card") === 1);

  expect(app.shows("id:card-owner >> text:W-04")).toBe(false);
  expect(app.shows("id:card-owner >> text:Antigravity")).toBe(false);

  await app.press("id:issue-view-list");
  await fake.pumpUntil(app, () => app.count("id:issue-list") === 1);
  expect(app.shows("id:row-owner >> text:W-04")).toBe(true);
  expect(app.shows("id:row-owner >> text:Antigravity")).toBe(false);
  expect(app.shows("id:row-owner >> text:外部接入")).toBe(false);

  // NewIssue OAR helper selector excludes External teammates, while OwnerPicker searches by code/runtime.
  await app.press("id:issue-toolbar-new");
  await fake.pumpUntil(app, () => app.count("id:issue-new-helper-trigger") === 1);
  await app.press("id:issue-new-helper-trigger");
  await fake.pumpUntil(app, () => app.count("id:issue-new-helper-search") === 1);
  await app.type("id:issue-new-helper-search", "Antigravity");
  await fake.pumpUntil(app, () => app.texts().includes("没有符合条件的角色。"));
  await app.keyboard.press("escape");
  await fake.pumpUntil(app, () => app.count("id:issue-new-helper-search") === 0);

  await app.press("id:issue-new-owner-trigger");
  await fake.pumpUntil(app, () => app.count("id:issue-new-owner-search") === 1);
  await app.type("id:issue-new-owner-search", "W-04");
  await fake.pumpUntil(app, () => app.count("id:issue-new-owner-option-agent:antigravity-ide") === 1);
  expect(app.shows("id:issue-new-owner-option-agent:antigravity-ide >> text:Antigravity")).toBe(true);
  await app.press("id:issue-new-owner-option-agent:antigravity-ide");
  await fake.pumpUntil(app, () => app.count("id:issue-new-owner-search") === 0);

  await app.type("id:issue-new-text", "Assign external owner by code");
  await app.press("id:issue-new-keep");
  await fake.pumpUntil(app, () => app.count("id:issue-new-dialog") === 0);
  const created = fake.calls.findLast((c) => c.op === "issue.create");
  expect(created?.payload).toMatchObject({
    title: "Assign external owner by code",
    owner: { kind: "agent", id: "antigravity-ide" },
  });
});

test("IssueDetail shows the acceptance tally, renders Markdown AnswerView and visual DeliveryReceiptCard", async () => {
  setLocale("zh");
  const session = makeFailedSession("s-criteria", "waiting for review");
  session.lastRun = { outcome: "completed", summary: "Ready for check", at: SCENARIO_NOW - 30_000 };
  const issue = makeIssueFixture({
    id: "i-rich-1",
    number: 91,
    title: "Rich review experience",
    status: "in_review",
    deliver: "answer",
    assignments: [
      {
        id: "assign-rich",
        issue: "i-rich-1" as IssueId,
        agent: "laozhou",
        assignedAt: SCENARIO_NOW - 300_000,
        executions: [{ kind: "worker", session: session.id, startedAt: SCENARIO_NOW - 300_000 }],
      },
    ],
    assignedAgent: "laozhou",
    sessions: [session.id],
    acceptance: { passed: 1, failed: 1, pending: 0, notApplicable: 0, total: 2 },
    attachments: [{ id: "att-shot-1", name: "after.png", type: "image/png", size: 2048 }],
    answer: {
      conclusion: "## Root cause\n\nResolved `MediaBlock` URI decoding.",
      evidence: ["Verified with **unit tests** and #91"],
      unsure: [],
      next: ["Run `make vdp`"],
    },
    deliveryReceipt: {
      kind: "pull_request",
      url: "https://github.com/org/repo/pull/91",
      number: 91,
      branch: "fix/ux-91",
      summary:
        '```compare\n{"title":"Header Fix","before":{"url":"https://example.com/b.png","label":"Before"},"after":{"url":"https://example.com/a.png","label":"After"}}\n```',
    },
    stage: { state: "reviewing", acts: [{ act: "complete", does: "move", status: "done", words: "none" }], lead: "complete" },
  });

  const state: SliceBundle = {
    ...scenarios.empty.state,
    board: sampleBoardSlice([issue], 30),
    sessions: { ...scenarios.empty.state.sessions, sessions: [{ ...session, phase: { _tag: "resting" }, phaseText: "resting" }] },
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${issue.id}`, locale: "zh" });
  fake.respond("issue.history.list", [{ issue, sessions: [session], missingSessions: [] }]);
  fake.respond("issue.timeline.get", { milestones: [] });
  fake.respond("attachment.file", (payload: unknown) => {
    const id = (payload as { id?: string } | undefined)?.id ?? "";
    return { path: `/tmp/${id}.png`, type: "image/png", name: `${id}.png` };
  });

  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:acceptance-progress") === 1 && app.count("id:delivery-receipt") === 1);

  // DeliveryReceiptCard renders visual diff badge and verification gallery thumbnail
  expect(app.count("id:delivery-receipt-visual-diff-badge")).toBe(1);
  expect(app.count("id:delivery-receipt-gallery")).toBe(1);
  expect(app.count("id:delivery-receipt-gallery-item-att-shot-1")).toBe(1);

  // AnswerView renders Markdown, and the progress head reads the acceptance table's tally from the board.
  expect(app.count("id:issue-answer")).toBe(1);
  expect(app.texts()).toContain(`${t("web.issue.acceptance.passed", { passed: 1, total: 2 })} · ${t("web.issue.acceptance.failed", { n: 1 })}`);
});

test("IssueDetail keeps close in the top bar's more menu, shows the parent in the top bar breadcrumb, and marks read-only rows", async () => {
  setLocale("zh");
  const mount = async (route: string) => {
    const fake = fakeHost(scenarios.typical, { route, locale: "zh" });
    const app = await open("../../../app/main.tsx", {
      width: 1440,
      height: 900,
      colorScheme: "light",
      platform: "macos",
      clock: { time: SCENARIO_NOW },
      host: fake.options,
    });
    await fake.pumpUntil(app, () => app.count("id:issue-title") === 1);
    return { app, fake };
  };

  const working = await mount("/issues/i18");
  expect(working.app.count("id:issue-side-actions >> id:act-close")).toBe(0);
  expect(working.app.count("id:issue-inspector >> id:readonly-value")).toBeGreaterThan(0);
  await working.app.press("id:issue-more-menu");
  await working.fake.pumpUntil(working.app, () => working.app.count("id:issue-discard") === 1);
  expect(working.app.shows("id:issue-discard >> text:废弃工单")).toBe(true);
  await working.app.press("id:issue-discard");
  await working.fake.pumpUntil(working.app, () =>
    working.fake.calls.some((c) => c.op === "issue.status.update" && (c.payload as { status?: string }).status === "canceled"),
  );

  const child = await mount("/issues/i42");
  await child.fake.pumpUntil(child.app, () => child.app.count("id:issue-topbar >> id:parent-issue") === 1);
  expect(child.app.shows("id:parent-issue >> text:#40 拆单总览：原生工作台冷启动提速")).toBe(true);
  const crumb = child.app.layout("id:parent-issue")!;
  const number = child.app.layout("id:issue-copy-id")!;
  expect(crumb.x + crumb.width).toBeLessThanOrEqual(number.x);
});

test("orchestrator detail shows its status once and puts discarding in the more menu behind a confirm", async () => {
  setLocale("zh");
  const orch = makeIssueFixture({
    id: "i-orch",
    number: 77,
    title: "Morning digest",
    status: "in_review",
    assignments: [{ id: "assign-orch", issue: "i-orch" as IssueId, agent: DEFAULT_ORCHESTRATOR, assignedAt: SCENARIO_NOW - 60_000, executions: [] }],
    stage: {
      state: "reviewing",
      acts: [
        { act: "complete", does: "move", status: "done", words: "none" },
        { act: "close", does: "move", status: "canceled", words: "none" },
      ],
      lead: "complete",
    },
  });
  const state: SliceBundle = { ...scenarios.typical.state, board: sampleBoardSlice([orch], 9) };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: "/issues/i-orch", locale: "zh" });
  const app = await open("../../../app/main.tsx", {
    width: 1440,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-orchestrator") === 1);
  expect(app.count("id:issue-inspector >> id:readonly-value")).toBeGreaterThan(0);
  expect(app.shows(`id:issue-inspector >> text:${t("shared.act.close")}`)).toBe(false);

  await app.press("id:issue-more-menu");
  await fake.pumpUntil(app, () => app.count("id:issue-discard") === 1);
  await app.press("id:issue-discard");
  await fake.pumpUntil(app, () => app.shows(`text:${t("web.issue.detail.discardQuestion", { n: 77 })}`));
  expect(fake.calls.some((c) => c.op === "issue.status.update")).toBe(false);
});

test("regression: issue inspector aligns fixed-width leading-icon fields, hides inline clear buttons, and omits bottom act bar", async () => {
  setLocale("zh");
  const parent = makeIssueFixture({
    id: "i-insp-parent",
    number: 206,
    title: "UI 走查总单",
    status: "in_progress",
  });
  const related = makeIssueFixture({
    id: "i-insp-rel",
    number: 243,
    title: "性能架构总纲",
    status: "todo",
  });
  const family = makeIssueFixture({
    id: "i-insp-family",
    number: 234,
    title: "内存归因父工单",
    repo: "vibevalley",
    status: "in_review",
    parent: parent.id,
    owner: { kind: "user", id: "self" },
    relations: [{ kind: "related", issue: related.id }],
    stage: {
      state: "reviewing",
      acts: [
        { act: "complete", does: "move", status: "done", words: "none" },
        { act: "tell", does: "say" },
        { act: "close", does: "move", status: "canceled", words: "none" },
      ],
      lead: "complete",
    },
  });
  const child = makeIssueFixture({
    id: "i-insp-child",
    number: 235,
    title: "子工单",
    parent: family.id,
    status: "todo",
  });
  const state: SliceBundle = {
    ...scenarios.typical.state,
    board: sampleBoardSlice([parent, related, family, child], 10),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${family.id}`, locale: "zh" });
  const app = await open("../../../app/main.tsx", {
    width: 1440,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:sub-issue-row") === 1 && app.count("id:issue-inspector >> id:property-field") >= 8);

  const fieldCount = app.count("id:issue-inspector >> id:property-field");
  const firstField = app.layout("id:issue-inspector >> id:property-field >> nth=0")!;
  const firstValue = app.layout("id:issue-inspector >> id:property-value >> nth=0")!;
  expect(firstField.width).toBe(104);
  expect(firstValue.x).toBeGreaterThanOrEqual(firstField.x + firstField.width);
  for (let i = 1; i < fieldCount; i++) {
    const fieldBox = app.layout(`id:issue-inspector >> id:property-field >> nth=${i}`)!;
    const valueBox = app.layout(`id:issue-inspector >> id:property-value >> nth=${i}`)!;
    expect(fieldBox.x).toBe(firstField.x);
    expect(fieldBox.width).toBe(firstField.width);
    expect(valueBox.x).toBe(firstValue.x);
  }

  expect(app.count("id:issue-owner-clear")).toBe(0);
  expect(app.count("id:issue-parent-clear")).toBe(0);
  expect(app.count("id:issue-start-at-clear")).toBe(0);
  expect(app.count("id:issue-due-at-clear")).toBe(0);
  expect(app.count("id:issue-inspector >> id:act-complete")).toBe(0);
  expect(app.count("id:issue-inspector >> id:act-tell")).toBe(0);
});

test("IssueActivity composer opens @mention popup, sends canonical @agent:<id>, and renders structured mention chips (#358)", async () => {
  setLocale("zh");
  const issue = makeIssueFixture({
    id: "i-mentions-358",
    number: 358,
    title: "评论 @mention 与任务分发解耦",
    status: "todo",
  });
  const agents = scenarios.typical.responses["agent.list"] as readonly { id: string; name: string }[];
  const firstAgent = agents[0];
  let sentBody = "";
  const state: SliceBundle = {
    ...scenarios.typical.state,
    board: sampleBoardSlice([issue], 15),
  };
  const fake = fakeHost({ state, responses: scenarios.typical.responses }, { route: `/issues/${issue.id}`, locale: "zh" });
  fake.respond("issue.comment.list", [
    {
      id: "ic-existing-1",
      issueId: issue.id,
      author: { kind: "user", id: "self" },
      body: `请 @agent:${firstAgent.id} 看一下这个改动`,
      mentions: [{ kind: "agent", id: firstAgent.id }],
      attachments: [],
      createdAt: SCENARIO_NOW - 60_000,
    },
  ]);
  fake.respond("issue.comment.create", (payload: { text?: string }) => {
    sentBody = payload.text ?? "";
    return { seq: 16 };
  });

  const app = await open("../../../app/main.tsx", {
    width: 1280,
    height: 860,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:issue-comment-mentions") === 1);
  expect(app.count(`id:issue-comment-mention-chip-${firstAgent.id}`)).toBe(1);
  expect(app.texts().some((txt) => txt.includes(`@${firstAgent.name}`))).toBe(true);

  await app.type("id:issue-comment-input", "@");
  await fake.pumpUntil(app, () => app.count("id:issue-mention-menu") === 1);
  await app.press(`id:issue-mention-opt-${firstAgent.id}`);
  await fake.pumpUntil(app, () => app.count("id:issue-mention-menu") === 0);

  await app.press("id:issue-comment-send");
  await fake.pumpUntil(app, () => sentBody !== "");
  expect(sentBody).toBe(`@agent:${firstAgent.id}`);
});
