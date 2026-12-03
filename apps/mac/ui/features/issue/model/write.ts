import { type Applied, type AppliedIssue, type Issue, type IssueUpdate, type Missing } from "@vibevalley/protocol";
import { issueId } from "@vibevalley/protocol/schema";

import { api } from "../../../infra/api";
import { omitUndefined } from "../../../infra/base/omit";
import { bySeq, defineIntent, type Intent, type Intents, sendReplacing } from "../../../infra/state/intent";

export function updateIssueAttachments(id: string, attachments: readonly string[]): Promise<AppliedIssue> {
  return api.issue.update({ id, attachments: [...attachments] });
}

export type IssueLabels = Pick<IssueUpdate, "title" | "priority" | "deliver" | "parent" | "blockedBy" | "relations" | "tags" | "startAt" | "dueAt" | "owner">;
export type IssueLabel = keyof IssueLabels;
export type IssueSet = { readonly id: string } & IssueLabels;

export const issueSet = defineIntent<IssueSet, AppliedIssue, "board">({
  slice: "board",
  send: (p) => api.issue.update(p),
  confirmed: bySeq,
});

type LabelSets = readonly Intent<IssueSet, AppliedIssue>[];

const allLabelKeys = ["title", "priority", "deliver", "parent", "blockedBy", "relations", "tags", "startAt", "dueAt", "owner"] as const;
const labelsOf = (p: IssueSet) => allLabelKeys.filter((k) => p[k] !== undefined);
const newestSet = (sets: LabelSets, id: string, label: IssueLabel) => sets.findLast((p) => p.input.id === id && p.input[label] !== undefined);

/** A newer set of the same label of the same issue replaces the one still on its way. */
export const sendLabel = (sets: Intents<IssueSet, AppliedIssue>, set: IssueSet) =>
  sendReplacing(sets, set, (a, b) => a.id === b.id && labelsOf(a).every((k) => labelsOf(set).includes(k)));

const labeled = (issue: Issue, sets: LabelSets) => {
  const kept = (label: IssueLabel) => {
    const p = newestSet(sets, issue.id, label);
    return p?.phase === "failed" ? undefined : p?.input;
  };
  const state = (label: IssueLabel) => {
    const p = newestSet(sets, issue.id, label);
    return p === undefined ? undefined : p.phase === "failed" ? ("failed" as const) : ("pending" as const);
  };
  const next: Issue = {
    ...issue,
    ...omitUndefined({
      title: kept("title")?.title,
      priority: kept("priority")?.priority,
      deliver: kept("deliver")?.deliver,
      tags: kept("tags")?.tags,
    }),
  };
  const nextParent = kept("parent")?.parent;
  if (nextParent === "") delete next.parent;
  else if (nextParent !== undefined) next.parent = issueId(nextParent);
  const nextBlockedBy = kept("blockedBy")?.blockedBy;
  if (nextBlockedBy !== undefined) next.blockedBy = nextBlockedBy.map(issueId);
  const nextRelations = kept("relations")?.relations;
  if (nextRelations !== undefined) next.relations = nextRelations;
  const nextStart = kept("startAt")?.startAt;
  if (nextStart !== undefined && nextStart <= 0) delete next.startAt;
  else if (nextStart !== undefined) next.startAt = nextStart;
  const nextDue = kept("dueAt")?.dueAt;
  if (nextDue !== undefined && nextDue <= 0) delete next.dueAt;
  else if (nextDue !== undefined) next.dueAt = nextDue;
  const nextOwner = kept("owner")?.owner;
  if (nextOwner !== undefined && nextOwner.id.trim() === "") delete next.owner;
  else if (nextOwner !== undefined) next.owner = nextOwner;
  return { issue: next, state };
};

export function labeledIssue(sets: LabelSets): (issue: Issue) => ReturnType<typeof labeled>;
export function labeledIssue(issue: Issue, sets: LabelSets): ReturnType<typeof labeled>;
export function labeledIssue(...args: [LabelSets] | [Issue, LabelSets]) {
  return args.length === 1 ? (issue: Issue) => labeled(issue, args[0]) : labeled(...args);
}

export interface IssueSaid {
  readonly id: string;
  readonly text: string;
}

export const issueSay = defineIntent<IssueSaid, Applied, "board">({
  slice: "board",
  send: (s, key) => api.issue.comment.create({ id: s.id, text: s.text, sendKey: key }),
  confirmed: bySeq,
});

export interface PendingWords {
  readonly key: string;
  readonly text: string;
  readonly state: "sending" | "failed";
  readonly reason?: string;
  readonly fix?: Missing;
}

export function pendingWords(says: readonly Intent<IssueSaid, Applied>[], issue: string): PendingWords[] {
  return says
    .filter((s) => s.input.id === issue)
    .map((s) =>
      s.phase === "failed"
        ? { key: s.key, text: s.input.text, state: "failed", reason: s.fault.reason, ...(s.fault.fix !== undefined ? { fix: s.fault.fix } : {}) }
        : { key: s.key, text: s.input.text, state: "sending" },
    );
}
