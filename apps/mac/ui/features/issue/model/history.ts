import { t } from "@vibevalley/i18n";
import { type Issue, type IssueHistory, DEFAULT_ORCHESTRATOR, type Session } from "@vibevalley/protocol";

import { api } from "../../../infra/api";
import { useBoardSlice, useSessionsSlice } from "../../../infra/frame";
import { defineEndpointQuery, defineQuery, ready, resourceTag, retryRead, useAgents, useQuery, useQueryClient } from "../../../infra/query";
import { createEffect, createMemo, deep } from "../../../infra/solid";
import { boardRows, historyKey } from "./cards";

/** Every issue with its real sessions: the frame's issues as the frame has them, the history (issue.history.list) for the sessions that left and, with `older`, the issues the frame no longer keeps (rows.ts). */
const historyQuery = defineEndpointQuery("issue.history.list", retryRead);
const timelineQuery = defineQuery({
  key: (a: { id: string; state: string; rounds: number; findings: number; propsKey: string }) => [
    "issue.timeline.get",
    a.id,
    a.state,
    a.rounds,
    a.findings,
    a.propsKey,
  ],
  tags: (a) => [resourceTag.issues(), resourceTag.issueTimeline(a.id)],
  fetch: (a, context) => api.issue.timeline.get({ id: a.id }, context),
  ...retryRead,
});
const runsQuery = defineQuery({
  key: (a: { id: string; version: string }) => ["issue.run.list", a.id, a.version],
  tags: (a) => [resourceTag.issues(), resourceTag.issueRuns(a.id)],
  fetch: (a, context) => api.issue.run.list({ id: a.id }, context),
  ...retryRead,
});

export function useIssueHistory(older: () => boolean) {
  const queries = useQueryClient();
  const board = useBoardSlice();
  const sessionsSlice = useSessionsSlice();
  // Read again only when what it adds can have changed: a move or an edit is the board slice's alone.
  createEffect(
    () => historyKey(board(), sessionsSlice()?.sessions),
    () => void queries.invalidateTags([resourceTag.issueHistory()]),
    { defer: true },
  );
  // An issue's changes follow its helper's work, which the board slice's issues show.
  createEffect(
    () => {
      const issues = board()?.issues;
      return issues ? deep(issues) : undefined;
    },
    () => void queries.invalidateTags([resourceTag.issueDiffs()]),
    { defer: true },
  );
  const history = useQuery(historyQuery);
  // A session that left the farm, as last seen, until the history read again has it.
  const seen = new Map<string, Session>();
  const rows = createMemo<IssueHistory[] | undefined>(() => {
    const b = board();
    const s = sessionsSlice()?.sessions;
    for (const session of s ?? []) seen.set(session.id, session);
    return boardRows(b, s, ready(history, undefined), older(), seen);
  });
  return { rows, loading: () => history.status() === "pending" || board() === undefined, error: history.error };
}

// An issue's reads, keyed under "issues".

function issueActivityFingerprint(issue: Issue): string {
  return [
    issue.status,
    issue.priority,
    issue.startAt ?? "",
    issue.dueAt ?? "",
    issue.assignedAgent ?? "",
    issue.owner ? `${issue.owner.kind}:${issue.owner.id}` : "",
    issue.tags?.join(",") ?? "",
    issue.parent ?? "",
    issue.blockedBy.join(","),
    issue.relations?.map((r) => `${r.kind}:${r.issue}`).join(",") ?? "",
    issue.title,
    issue.repo ?? "",
  ].join("|");
}

/** The issue's timeline, read again as it moves on or its tracked properties change. */
export const useIssueTimeline = (issue: () => Issue, rounds: () => number, enabled: () => boolean = () => true) =>
  useQuery(
    () =>
      timelineQuery({
        id: issue().id,
        state: issue().stage.state,
        rounds: rounds(),
        findings: issue().findings.length,
        propsKey: issueActivityFingerprint(issue()),
      }),
    {
      keepPrevious: true,
      enabled,
    },
  );

/** The issue's runs, read again whenever version changes. */
export const useIssueRuns = (id: () => string, version: () => string) => useQuery(() => runsQuery({ id: id(), version: version() }), { keepPrevious: true });

const noIssues: Issue[] = [];

export function useIssues(): () => Issue[] {
  const board = useBoardSlice();
  return () => board()?.issues ?? noIssues;
}

export function useNameOf(): () => (id: string) => string {
  const agents = useAgents();
  return createMemo(() => {
    const all = ready(agents, []);
    return (id: string) => all.find((a) => a.id === id)?.name || (id === DEFAULT_ORCHESTRATOR ? t("web.issue.orchestrator") : id);
  });
}
