import { t } from "@vibevalley/i18n";
import { type Issue, type IssueHistory, DEFAULT_ORCHESTRATOR, type Session } from "@vibevalley/protocol";

import { useBoardSlice, useSessionsSlice } from "../../../infra/frame";
import { defineEndpointQuery, keyedQuery, ready, resourceTag, retryRead, useAgents, useQuery, useQueryClient } from "../../../infra/query";
import { createEffect, createMemo } from "../../../infra/solid";
import { boardRows, historyKey } from "./cards";

/** Every issue with its real sessions: the frame's issues as the frame has them, the history (issue.history.list) for the sessions that left and, with `older`, the issues the frame no longer keeps (rows.ts). */
const historyQuery = defineEndpointQuery("issue.history.list", retryRead);
const timelineQuery = defineEndpointQuery("issue.timeline.get", retryRead);
const runsQuery = defineEndpointQuery("issue.run.list", retryRead);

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
  // An issue's changes follow its helper's work, keyed by issue status/stage/sessions so unrelated board frames stay quiet.
  createEffect(
    () => issueDiffKey(board()?.issues),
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

const issueDiffKey = (issues: readonly Issue[] | undefined): string =>
  issues ? issues.map((i) => `${i.id}:${i.status}:${i.stage.state}:${(i.sessions ?? []).join(",")}`).join(";") : "";

const issueActivityKey = (i: Issue) =>
  `${i.status}|${i.priority}|${i.startAt ?? ""}|${i.dueAt ?? ""}|${i.assignedAgent ?? ""}|${i.owner ? `${i.owner.kind}:${i.owner.id}` : ""}|${i.tags?.join(",") ?? ""}|${i.parent ?? ""}|${i.blockedBy.join(",")}|${i.relations?.map((r) => `${r.kind}:${r.issue}`).join(",") ?? ""}|${i.title}|${i.repo ?? ""}`;

/** The issue's timeline, read again as it moves on or its tracked properties change. */
export const useIssueTimeline = (issue: () => Issue, rounds: () => number, enabled: () => boolean = () => true) =>
  useQuery(() => keyedQuery(timelineQuery({ id: issue().id }), issue().stage.state, rounds(), issue().findings.length, issueActivityKey(issue())), {
    keepPrevious: true,
    enabled,
  });

/** The issue's runs, read again whenever version changes. */
export const useIssueRuns = (id: () => string, version: () => string) => useQuery(() => keyedQuery(runsQuery({ id: id() }), version()), { keepPrevious: true });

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
