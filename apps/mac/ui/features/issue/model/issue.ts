import { t } from "@vibevalley/i18n";
import type { Issue, Run, RunTrigger, Session, SessionView } from "@vibevalley/protocol";

import { coreBridge } from "../../../infra/rich";

export const issueIs = (issue: Issue, id: string) => issue.id === id || (issue.sessions ?? []).some((session) => session === id);

/** undefined while it is still running. */
export const endedAt = (s: Session) => (s.phase._tag === "closed" ? s.phase.at : undefined);

export function issueSession(sessions: readonly SessionView[] | undefined, issue: Issue): SessionView | undefined {
  if (!sessions || issue.closedAt !== undefined) return undefined;
  const last = issue.sessions?.at(-1);
  if (last === undefined) return undefined;
  return sessions.find((s) => s.id === last);
}

export const isRefined = (issue: Issue) => issue.description !== "" || (issue.acceptance?.total ?? 0) > 0;

export type IssueTag = "queued" | "working" | "waiting" | "closed";

export function issueTag(issue: Issue): IssueTag {
  switch (issue.status) {
    case "backlog":
    case "todo":
      return "queued";
    case "in_progress":
      return "working";
    case "in_review":
      return "waiting";
    case "done":
    case "canceled":
      return "closed";
  }
}

export const tagOpen = (tag: IssueTag) => tag !== "closed";

/** What its close says: done with what it delivered, or canceled and why (via Rust `VvCore`). */
export const closedText = (pick: Pick<Issue, "status" | "delivered" | "canceled">): string =>
  coreBridge()?.closedText?.(pick.status, pick.delivered ?? null, pick.canceled ?? null) ??
  (pick.delivered
    ? t("shared.doneWith", { what: t(`shared.delivered.${pick.delivered}`) })
    : pick.canceled
      ? t("shared.canceledFor", { why: t(`shared.canceled.${pick.canceled}`) })
      : t(`shared.status.${pick.status}`));

export const tagText = (issue: Issue) => (tagOpen(issueTag(issue)) ? t(`shared.status.${issue.status}`) : closedText(issue));

export function issueTitle(issue: Issue, issues: readonly Issue[] | ReadonlyMap<string, Issue> = []) {
  const title = issue.title.trim();
  if (!title) return issue.id;
  const parent = issue.parent ? ("get" in issues ? issues.get(issue.parent) : issues.find((item) => item.id === issue.parent)) : undefined;
  if (parent) return `${parent.title} · ${title}`;
  return (title.split("\n")[0] ?? title).trim();
}

function runTriggerText(trigger: RunTrigger) {
  switch (trigger.kind) {
    case "issue":
      return t("web.issue.trigger.issue");
    case "comment":
      return trigger.message ? t("web.issue.trigger.commentNumbered", { id: trigger.message.slice(0, 8) }) : t("web.issue.trigger.comment");
    case "cron":
      return trigger.missed === true ? t("web.issue.trigger.missed") : t("web.issue.trigger.cron");
    case "refine":
      return t("web.issue.trigger.refine");
    case "runtime":
      return t("web.issue.trigger.runtime");
  }
}

export const runText = (r: Run, now: number, took: (ms: number) => string) =>
  [
    runTriggerText(r.triggeredBy),
    r.outcome ? t(`shared.outcome.${r.outcome}`) : t("web.issue.run.working"),
    took((r.endedAt ?? now) - r.startedAt),
    ...(r.spent?.cny !== undefined ? [`¥${r.spent.cny.toFixed(2)}`] : []),
    ...(r.heard.length > 0 ? [t("web.issue.run.heard", { n: r.heard.length })] : []),
  ].join(" · ");
