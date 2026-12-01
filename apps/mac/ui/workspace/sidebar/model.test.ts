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
  const vvRepos = [{ name: "vibevalley", path: registered }] as unknown as VvRepo[];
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
    phase: { _tag: "working" },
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
