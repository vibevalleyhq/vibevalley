import { expect, test } from "nsh/test";

import { scenarios } from "../../fixtures/scenarios";
import { buildRepoDetailTarget, buildRepoTree, type VvRepo } from "./model";

const anySession = () => {
  const session = Object.values(scenarios).flatMap((s) => s.state.sessions.sessions)[0];
  if (session === undefined) throw new Error("the scenarios hold no session");
  return session;
};
const anyIssue = () => {
  const issue = Object.values(scenarios).flatMap((s) => s.state.board.issues)[0];
  if (issue === undefined) throw new Error("the scenarios hold no issue");
  return issue;
};

test("regression: two folders named alike keep their own sessions and issues, matched by the registered path", () => {
  const registered = "/Users/me/code/vibevalley";
  const copy = "/Users/me/other/vibevalley";
  const vvRepos = [
    { name: "vibevalley", path: registered, git: true, external: false, maxSessions: 4, pullRequest: { available: false, reason: "" } },
  ] as unknown as VvRepo[];
  const projects = [
    { id: 1, name: "vibevalley", path: registered, initials: "V", active: false, attention: false, terminals: 0 },
    { id: 2, name: "vibevalley", path: copy, initials: "V", active: true, attention: false, terminals: 0 },
  ];
  const session = {
    ...anySession(),
    id: "s-registered",
    repo: "vibevalley",
    cwd: registered,
    freeUser: false,
    orchestrator: false,
    phase: { _tag: "working", since: 1_700_000_000_000, doing: { action: "thinking", label: "Working", actionText: "Working" } },
  } as unknown as ReturnType<typeof anySession>;
  const issue = { ...anyIssue(), id: "i-registered", repo: "vibevalley", status: "in_progress" } as unknown as ReturnType<typeof anyIssue>;

  const tree = buildRepoTree({ projects, vvRepos, sessions: [session], issues: [issue], gitWorktrees: undefined, activePath: copy });
  const at = (path: string) => tree.find((r) => r.path === path);
  expect(at(registered)?.groups[0]?.sessionRunning).toBe(true);
  expect(at(copy)?.groups[0]?.sessionRunning).toBe(false);
  expect(at(copy)?.groups.map((g) => g.id)).toEqual([`main:${copy}`]);

  const detail = (path: string) =>
    buildRepoDetailTarget({ path, orderedRepos: tree, vvRepoByPath: new Map(vvRepos.map((r) => [r.path, r])), issues: [issue], sessions: [session] });
  expect(detail(registered)?.openIssues).toBe(1);
  expect(detail(registered)?.activeSessions).toBe(1);
  expect(detail(copy)?.openIssues).toBe(0);
  expect(detail(copy)?.activeSessions).toBe(0);
});

test("regression: workspace session with stale repo basename stays under its cwd root and worktree, never absorbed by same-named repo", () => {
  const registered = "/Users/me/repos/vibevalley";
  const mounted = "/Users/me/projects/vibevalley";
  const mountedWt = "/Users/me/projects/vibevalley-alpha";
  const vvRepos = [
    { name: "vibevalley", path: registered, git: true, external: false, maxSessions: 4, pullRequest: { available: false, reason: "" } },
    { name: "vibevalley-2", path: mounted, git: true, external: false, maxSessions: 4, pullRequest: { available: false, reason: "" } },
  ] as unknown as VvRepo[];
  const projects = [
    {
      id: 1,
      name: "vibevalley",
      path: registered,
      initials: "V",
      active: false,
      attention: false,
      terminals: 0,
      branch: "main",
      worktrees: [{ path: registered, branch: "main", main: true }],
      tabs: [],
    },
    {
      id: 2,
      name: "vibevalley",
      path: mounted,
      initials: "V",
      active: true,
      attention: false,
      terminals: 1,
      branch: "main",
      worktrees: [
        { path: mounted, branch: "main", main: true },
        { path: mountedWt, branch: "alpha", main: false },
      ],
      tabs: [{ id: 10, title: "Claude", active: true, kind: "chat" }],
    },
  ];
  const sessionAtMounted = {
    ...anySession(),
    id: "w4",
    repo: "vibevalley",
    cwd: mounted,
    freeUser: false,
    orchestrator: false,
    phase: { _tag: "working", since: 1_700_000_000_000, doing: { action: "thinking", label: "Working", actionText: "Working" } },
  } as unknown as ReturnType<typeof anySession>;
  const sessionAtWt = {
    ...anySession(),
    id: "w5",
    repo: "vibevalley",
    cwd: mountedWt,
    freeUser: false,
    orchestrator: false,
    phase: { _tag: "resting" },
  } as unknown as ReturnType<typeof anySession>;

  const tree = buildRepoTree({
    projects,
    vvRepos,
    sessions: [sessionAtMounted, sessionAtWt],
    issues: [],
    gitWorktrees: undefined,
    activePath: mounted,
  });

  const regNode = tree.find((r) => r.path === registered);
  const mountedNode = tree.find((r) => r.path === mounted);
  expect(regNode?.groups.map((g) => g.path)).toEqual([registered]);
  expect(regNode?.groups[0]?.sessionRunning).toBe(false);
  expect(regNode?.active).toBe(false);

  expect(mountedNode?.groups.map((g) => g.path)).toEqual([mounted, mountedWt]);
  expect(mountedNode?.groups[0]?.tabs.map((t) => t.id)).toEqual([10]);
  expect(mountedNode?.groups[0]?.sessionRunning).toBe(true);
  expect(mountedNode?.active).toBe(true);
  expect(mountedNode?.sessions.map((s) => ({ id: s.id, branchBadge: s.branchBadge }))).toEqual([
    { id: "w4", branchBadge: undefined },
    { id: "w5", branchBadge: "alpha" },
  ]);
  expect(regNode?.sessions).toEqual([]);
});
