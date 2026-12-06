import "../../infra/polyfill";
import { describe, expect, test } from "nsh/test";

import {
  type ChatFeedItem,
  type ChatToolStepProjection,
  type Issue,
  type IssueId,
  type SessionEvent,
  type SessionId,
  type TodoChecklist,
} from "@vibevalley/protocol";

import { extractHudEditedFiles, extractHudSubagents, extractMentionedIssueNumbers, resolveHudIssues, summarizeTaskHud } from "./taskHudModel";

function makeIssue(over: Partial<Issue> & Pick<Issue, "id" | "number" | "title">): Issue {
  return {
    description: "",
    mandate: { strength: "explicit", source: "user", autoSubmitPr: false, maxBotReviewRounds: 2 },
    assignments: [],
    priority: "medium",
    createdAt: 1,
    blockedBy: [],
    status: "in_progress",
    moves: [],
    deliver: "code",
    findings: [],
    questions: [],
    ...over,
  } as Issue;
}

describe("taskHudModel", () => {
  test("extracts mentioned #issue numbers newest-first and ignores hex colors", () => {
    const steps: SessionEvent[] = [
      { seq: 1, revision: 1, time: 1, type: "user/message", text: "Fix #12 and check color #fcfcfb or #1234567" },
      { seq: 2, revision: 1, time: 2, type: "assistant/message", text: "Linked「#415」and #423/#12." },
      { seq: 3, revision: 1, time: 3, type: "tool/call", tool: "issue_get", text: "issue_get", input: '{"id":"#424"}', ok: true },
    ];
    expect(extractMentionedIssueNumbers(steps, "draft #99")).toEqual([99, 424, 415, 423]);
  });

  test("projects subagents and stops marking them running once session is idle", () => {
    const taskRunning: SessionEvent = { seq: 10, revision: 1, time: 1000, type: "tool/call", tool: "Task", actionText: "Audit UI", text: "Audit UI" };
    const taskFailed: SessionEvent = { seq: 5, revision: 1, time: 500, type: "tool/call", tool: "Task", actionText: "Lint", text: "Lint", ok: false };
    const feed: ChatFeedItem[] = [
      {
        kind: "subagent",
        key: "t:5",
        task: taskFailed,
        steps: [],
        summary: {
          totalSteps: 0,
          thinkingCount: 0,
          readCount: 0,
          searchCount: 0,
          editCount: 0,
          commandCount: 0,
          otherToolCount: 0,
          totalTools: 0,
          runningCount: 0,
          failedCount: 1,
          startedAt: 500,
          durationMs: 1200,
          editedFiles: [],
        },
        durationMs: 1200,
        trailing: false,
      },
      {
        kind: "subagent",
        key: "t:10",
        task: taskRunning,
        steps: [{ step: { seq: 11, revision: 1, time: 1100, type: "tool/call", tool: "Read", text: "Read", ok: true } }],
        summary: {
          totalSteps: 1,
          thinkingCount: 0,
          readCount: 1,
          searchCount: 0,
          editCount: 0,
          commandCount: 0,
          otherToolCount: 0,
          totalTools: 1,
          runningCount: 1,
          failedCount: 0,
          startedAt: 1000,
          durationMs: 0,
          editedFiles: [],
        },
        trailing: true,
      },
    ];
    const entries = new Map<number, ChatToolStepProjection>([
      [
        10,
        {
          seq: 10,
          details: { headline: "Audit UI", formattedInput: "{}", outputLines: 0 },
          preview: { kind: "subagent", description: "Chat UI Auditor", prompt: "audit", agent: "research" },
        },
      ],
    ]);

    const active = extractHudSubagents(feed, entries, true);
    expect(active.map((s) => [s.seq, s.title, s.agent, s.status, s.stepCount])).toEqual([
      [10, "Chat UI Auditor", "research", "running", 1],
      [5, "Lint", undefined, "failed", 0],
    ]);

    // When session is no longer working, unfinished subagents must not spin forever.
    const idle = extractHudSubagents(feed, entries, false);
    expect(idle[0]?.status).toBe("done");
  });

  test("deduplicates and accumulates edited files across activity and standalone edit steps", () => {
    const edit1: SessionEvent = { seq: 1, revision: 1, time: 1, type: "tool/call", tool: "Edit", text: "Edit", ok: true };
    const edit2: SessionEvent = { seq: 2, revision: 1, time: 2, type: "tool/call", tool: "Edit", text: "Edit", ok: true };
    const feed: ChatFeedItem[] = [
      {
        kind: "activity",
        key: "g:1",
        steps: [{ step: edit1 }],
        summary: {
          totalSteps: 1,
          thinkingCount: 0,
          readCount: 0,
          searchCount: 0,
          editCount: 1,
          commandCount: 0,
          otherToolCount: 0,
          totalTools: 1,
          runningCount: 0,
          failedCount: 0,
          startedAt: 1,
          durationMs: 100,
          editedFiles: [{ path: "src/a.ts", line: 10, canDiff: true }],
        },
        trailing: false,
      },
      { kind: "step", key: "s:2", step: edit2, trailing: true },
    ];
    const entries = new Map<number, ChatToolStepProjection>([
      [
        1,
        {
          seq: 1,
          target: { path: "src/a.ts", line: 10, canDiff: true },
          details: { headline: "src/a.ts", formattedInput: "{}", outputLines: 0 },
          preview: { kind: "edit", path: "src/a.ts", patch: "", added: 5, removed: 2, rows: 7, created: false },
        },
      ],
      [
        2,
        {
          seq: 2,
          target: { path: "src/a.ts", line: 20, canDiff: true },
          details: { headline: "src/a.ts", formattedInput: "{}", outputLines: 0 },
          preview: { kind: "edit", path: "src/a.ts", patch: "", added: 3, removed: 1, rows: 4, created: false },
        },
      ],
    ]);
    expect(extractHudEditedFiles(feed, entries)).toEqual([{ path: "src/a.ts", line: 20, canDiff: true, added: 8, removed: 3 }]);
  });

  test("orders bound session issue before mentioned issues and computes HUD summary", () => {
    const i1 = makeIssue({
      id: "iss-1" as IssueId,
      number: 423,
      title: "Chat UI Upgrade",
      sessions: ["sess-1" as SessionId],
      questions: [{ question: "Confirm?", options: ["Yes", "No"] }],
    });
    const i2 = makeIssue({ id: "iss-2" as IssueId, number: 424, title: "MCP Redesign", status: "backlog" });
    const resolved = resolveHudIssues([i2, i1], "sess-1", [424, 423]);
    expect(resolved.map((i) => [i.number, i.isBound, i.openQuestions])).toEqual([
      [423, true, 1],
      [424, false, 0],
    ]);

    const empty = summarizeTaskHud({
      todos: undefined,
      subagents: [],
      swarm: undefined,
      issues: [],
      editedFiles: [],
      pendingCount: 0,
      working: false,
    });
    expect(empty.hasContent).toBe(false);
    expect(empty.hasActiveWork).toBe(false);

    const todos: TodoChecklist = {
      seq: 1,
      steps: [
        { title: "Step 1", status: "done" },
        { title: "Step 2", status: "in_progress" },
      ],
      doneCount: 1,
      inProgressCount: 1,
      failedCount: 0,
      totalCount: 2,
      activeStep: { title: "Step 2", status: "in_progress" },
    };
    const active = summarizeTaskHud({
      todos,
      subagents: [],
      swarm: undefined,
      issues: resolved,
      editedFiles: [],
      pendingCount: 1,
      working: true,
    });
    expect(active.hasContent).toBe(true);
    expect(active.hasActiveWork).toBe(true);
    expect(active.todoPct).toBe(50);
    expect(active.pendingCount).toBe(1);
  });
});
