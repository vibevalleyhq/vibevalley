import "../../../infra/polyfill";
import { expect, test } from "nsh/test";

import type { HostRailFrame, IssueId, SessionId, SessionView } from "@vibevalley/protocol";

import { extractIssueNumberFromBranch, extractIssueNumberFromText, liveIssueWorkersFor } from "./liveWorkers";

function workingChatSession(overrides: Partial<SessionView> = {}): SessionView {
  return {
    id: "w1" as SessionId,
    controller: "user",
    name: "Claude Code",
    runtime: "claude",
    brief: "",
    policy: { kind: "directCwd", permissionMode: "bypass" },
    bindings: [],
    hiredAt: 1,
    runs: 1,
    phase: {
      _tag: "working",
      since: 1,
      quietSince: 1,
      doing: { action: "thinking", label: "", actionText: "Thinking" },
    },
    phaseText: "Working",
    orchestrator: false,
    freeUser: true,
    ...overrides,
  };
}

test("extracts issue numbers from text and branches", () => {
  expect(extractIssueNumberFromText("帮我修一下 #362")).toBe(362);
  expect(extractIssueNumberFromText("(#42) refactor")).toBe(42);
  expect(extractIssueNumberFromText("#ff00aa foo#12 #0")).toBeUndefined();

  expect(extractIssueNumberFromBranch("issue-362")).toBe(362);
  expect(extractIssueNumberFromBranch("feat/362-live-avatar")).toBe(362);
  expect(extractIssueNumberFromBranch("fix/i19-crash")).toBe(19);
  expect(extractIssueNumberFromBranch("main")).toBeUndefined();
});

test("matches working Workspace Chat sessions and coding-agent terminals", () => {
  const issue = { id: "issue-362" as IssueId, number: 362 };
  const rail: HostRailFrame = {
    panel: "files",
    projects: [
      {
        id: 1,
        name: "vibevalley",
        path: "/repo/wt-362",
        initials: "VV",
        active: true,
        attention: false,
        terminals: 2,
        branch: "feat/362-live-avatar",
        tabs: [
          {
            id: 10,
            title: "claude",
            active: true,
            kind: "terminal",
            running: true,
            runningState: "working",
            runningAgent: "claude",
            runningLabel: "Claude Code",
          },
          {
            id: 11,
            title: "codex · #362",
            active: false,
            kind: "terminal",
            running: false,
            runningState: "ready",
            runningAgent: "codex",
            runningLabel: "Codex",
          },
        ],
      },
    ],
  };

  const sessions: SessionView[] = [
    workingChatSession({ id: "w1" as SessionId, runtime: "antigravity", name: "Antigravity", brief: "fix #362 avatar" }),
    workingChatSession({ id: "w2" as SessionId, runtime: "codex", name: "Codex", cwd: "/repo/wt-362" }),
    workingChatSession({
      id: "w3" as SessionId,
      runtime: "claude",
      brief: "fix #362",
      phase: { _tag: "resting" },
    }),
  ];

  const workers = liveIssueWorkersFor(issue, sessions, rail);
  expect(workers.map((w) => `${w.source}:${w.runtime}`)).toEqual(["chat:antigravity", "chat:codex", "terminal:claude"]);
});
