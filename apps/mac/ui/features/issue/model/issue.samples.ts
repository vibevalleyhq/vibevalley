import type { Changes, Issue, IssueStage, IssueStatus, Priority, SessionId, PhaseView, SessionView } from "@vibevalley/protocol";
import { issueId, noteId, sessionId } from "@vibevalley/protocol/schema";
export const now = Date.now();
export const min = 60_000;

const issueStageOf: Record<IssueStatus, IssueStage["state"]> = {
  backlog: "draft",
  todo: "queued",
  in_progress: "working",
  in_review: "reviewing",
  done: "done",
  canceled: "canceled",
};

type SampleIssue = Omit<Partial<Issue>, "assignments"> & { readonly agent?: string | null; readonly sessionIds?: SessionId[] };

export const sampleIssue = (number: number, title: string, status: IssueStatus, priority: Priority, more: SampleIssue = {}): Issue => {
  const id = issueId(`i${number}`);
  const { agent, sessionIds = [], mandate = { strength: "explicit", maxBotReviewRounds: 3, autoSubmitPr: false }, ...fields } = more;
  const assignments =
    agent || sessionIds.length > 0
      ? [
          {
            id: `a${number}`,
            issue: id,
            agent: agent ?? "sample",
            assignedAt: now - number * 37 * min,
            executions: sessionIds.map((session) => ({ kind: "worker" as const, session, startedAt: now - 20 * min })),
          },
        ]
      : [];
  return {
    id,
    number,
    bodyNoteId: noteId(`note_i${number}`),
    title,
    priority,
    status,
    createdAt: now - number * 37 * min,
    assignments,
    ...(assignments.length > 0 ? { assignedAgent: agent ?? "sample" } : {}),
    ...(sessionIds.length > 0 ? { sessions: sessionIds } : {}),
    mandate,
    moves: [],
    deliver: "change",
    findings: [],
    questions: [],
    description: "",
    blockedBy: [],
    criteria: [],
    checks: [],
    stage: { state: issueStageOf[status], acts: [] },
    ...fields,
  };
};

export const sampleSession = (id: string, agent: string, phase: PhaseView, more: Partial<SessionView> = {}): SessionView => ({
  id: sessionId(id),
  controller: "issueBoard",
  role: "worker",
  name: agent,
  profile: agent,
  runtime: "claude",
  brief: "",
  policy: { kind: "sandboxDir" },
  bindings: [],
  hiredAt: now - 42 * min,
  runs: 2,
  phase,
  phaseText: "",
  ...more,
});

export const working = (since: number, quietSince?: number): PhaseView => ({
  _tag: "working",
  since,
  doing: { action: "edit_file", label: "改 session.ts", actionText: "改文件" },
  ...(quietSince === undefined ? {} : { quietSince }),
});

export const sampleChanges: Changes = {
  repo: "vibevalley",
  base: "main",
  branch: "issue-18-login",
  behind: 0,
  conflicts: [],
  uncommitted: [],
  commits: [
    { hash: "a1b2c3d", subject: "Send an expired session back to the sign-in page", at: now - 9 * min },
    { hash: "e4f5a6b", subject: "Test the expiry on both sides of the boundary", at: now - 4 * min },
  ],
  files: [
    {
      path: "apps/web/src/base/session.ts",
      status: "M",
      added: 6,
      removed: 2,
      patch: [
        "@@ -10,7 +10,11 @@ export function session() {",
        "-  if (!s) return undefined;",
        "-  return s;",
        "+  if (!s) return undefined;",
        "+  // Expired: back to sign-in rather than a page that fails on every read.",
        "+  if (expired(s, Date.now())) {",
        "+    location.replace('/signin');",
        "+    return undefined;",
        "+  }",
        "+  return s;",
      ].join("\n"),
    },
    { path: "apps/web/src/base/session.test.ts", status: "A", added: 24, removed: 0 },
    { path: "apps/web/src/base/old-session.ts", status: "D", added: 0, removed: 31 },
  ],
};
