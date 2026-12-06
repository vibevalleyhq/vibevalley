import { t } from "@vibevalley/i18n";
import { type ActorRef, ISSUE_CLOSED_STATUSES, type Issue, type IssueRelation, type IssueStatus } from "@vibevalley/protocol";
import { IssueStatus as IssueStatusSchema } from "@vibevalley/protocol/schema";

import { requireCore } from "../../../infra/rich";

/** The owner filter value meaning "the person at this Mac", whatever id the server stored them under. */
export const OWNER_ME = "me";

/** The local user: issues made here say `self` (older ones `user`). */
export const isSelfOwner = (owner: ActorRef | undefined): boolean => owner?.kind === "user" && (owner.id === "self" || owner.id === "user");

/** Whether an issue owned by `owner` passes the owner filter `filter` ("" = anyone, `me`, or an encoded actor ref). */
export const ownerMatches = (filter: string, owner: ActorRef | undefined): boolean =>
  filter === "" || (filter === OWNER_ME ? isSelfOwner(owner) : owner !== undefined && `${owner.kind}:${owner.id}` === filter);

type ClosedIssueStatus = (typeof ISSUE_CLOSED_STATUSES)[number];

/** The closed status `status` is, or undefined while the issue is open (by the generated `ISSUE_CLOSED_STATUSES`). */
export const closedStatusOf = (status: IssueStatus): ClosedIssueStatus | undefined => ISSUE_CLOSED_STATUSES.find((closed) => closed === status);

/** What a closed issue's detail says above its read-only fields. */
export const readOnlyNote = (status: ClosedIssueStatus): string => t(`web.issue.todo.readOnly.${status}`);

/** Deduplicated trimmed tag list preserving insertion order. */
export function normalizeTagList(tags: readonly string[]): string[] {
  const out: string[] = [];
  for (const raw of tags) {
    const tag = raw.trim();
    if (tag !== "" && !out.includes(tag)) out.push(tag);
  }
  return out;
}

const EMPTY_ISSUES: readonly Issue[] = [];

/** Container-level O(N) pre-index so cards/rows look up parents, children, and blockers in O(1). */
export interface IssueIndex {
  readonly byId: ReadonlyMap<string, Issue>;
  readonly childrenByParentId: ReadonlyMap<string, readonly Issue[]>;
  readonly blockersByIssueId: ReadonlyMap<string, readonly Issue[]>;
}

/** Builds `byId`, `childrenByParentId` (sorted by number), and `blockersByIssueId` (deduped in order) in one pass. */
export function buildIssueIndex(allIssues: readonly Issue[]): IssueIndex {
  const byId = new Map<string, Issue>();
  const childrenByParentId = new Map<string, Issue[]>();
  for (const item of allIssues) {
    byId.set(item.id, item);
    if (item.parent) {
      let list = childrenByParentId.get(item.parent);
      if (!list) {
        list = [];
        childrenByParentId.set(item.parent, list);
      }
      list.push(item);
    }
  }
  for (const list of childrenByParentId.values()) {
    if (list.length > 1) list.sort((a, b) => a.number - b.number);
  }
  const blockersByIssueId = new Map<string, Issue[]>();
  for (const item of allIssues) {
    if (item.blockedBy.length === 0) continue;
    const out: Issue[] = [];
    const seen = new Set<string>();
    for (const id of item.blockedBy) {
      if (seen.has(id)) continue;
      seen.add(id);
      const found = byId.get(id);
      if (found) out.push(found);
    }
    if (out.length > 0) blockersByIssueId.set(item.id, out);
  }
  return { byId, childrenByParentId, blockersByIssueId };
}

export function indexedChildrenOf(index: IssueIndex, issueId: string): readonly Issue[] {
  return index.childrenByParentId.get(issueId) ?? EMPTY_ISSUES;
}

export function indexedBlockersOf(index: IssueIndex, issueId: string): readonly Issue[] {
  return index.blockersByIssueId.get(issueId) ?? EMPTY_ISSUES;
}

/** Direct child issues of `issueId`, sorted by issue number ascending. */
export function childIssuesOf(issueId: string, allIssues: readonly Issue[]): Issue[] {
  return allIssues.filter((item) => item.parent === issueId).toSorted((a, b) => a.number - b.number);
}

function toIssueOptions(ids: readonly string[], allIssues: readonly Issue[]): { value: string; label: string }[] {
  const byId = new Map<string, Issue>(allIssues.map((item) => [item.id, item]));
  const out: { value: string; label: string }[] = [];
  for (const id of ids) {
    const item = byId.get(id);
    if (item) out.push({ value: item.id, label: `#${item.number} ${item.title}` });
  }
  return out;
}

/** Eligible parent options for `issueId`: excludes self and all descendants, sorted by issue number ascending. */
export function eligibleParentOptions(issueId: string, allIssues: readonly Issue[]): { value: string; label: string }[] {
  return toIssueOptions(requireCore("issueEligibleParentIds")(issueId, [...allIssues]), allIssues);
}

/** Resolves `issue.blockedBy` ids into known `Issue` records, preserving order without duplicates. */
export function blockerIssuesOf(issue: { readonly blockedBy: readonly string[] }, allIssues: readonly Issue[]): Issue[] {
  if (issue.blockedBy.length === 0) return [];
  const byId = new Map<string, Issue>(allIssues.map((item) => [item.id, item]));
  const out: Issue[] = [];
  const seen = new Set<string>();
  for (const id of issue.blockedBy) {
    if (seen.has(id)) continue;
    seen.add(id);
    const found = byId.get(id);
    if (found) out.push(found);
  }
  return out;
}

/** Eligible blocker options for `issueId`: excludes self and any issue that would form a dependency cycle. */
export function eligibleBlockerOptions(issueId: string, allIssues: readonly Issue[]): { value: string; label: string }[] {
  return toIssueOptions(requireCore("issueEligibleBlockerIds")(issueId, [...allIssues]), allIssues);
}

/** Resolves `issue.relations` links into known `Issue` records, preserving order without duplicates. */
export function relationIssuesOf(
  issue: { readonly relations?: readonly IssueRelation[] | undefined },
  allIssues: readonly Issue[],
): { relation: IssueRelation; issue: Issue }[] {
  const rels = issue.relations ?? [];
  if (rels.length === 0) return [];
  const byId = new Map<string, Issue>(allIssues.map((item) => [item.id, item]));
  const out: { relation: IssueRelation; issue: Issue }[] = [];
  const seen = new Set<string>();
  for (const relation of rels) {
    const key = `${relation.kind}:${relation.issue}`;
    if (seen.has(key)) continue;
    seen.add(key);
    const found = byId.get(relation.issue);
    if (found) out.push({ relation, issue: found });
  }
  return out;
}

/** Eligible non-blocking relation options for `issueId`: excludes only self (relations never block execution or form cycles). */
export function eligibleRelationOptions(issueId: string, allIssues: readonly Issue[]): { value: string; label: string }[] {
  return toIssueOptions(requireCore("issueEligibleRelationIds")(issueId, [...allIssues]), allIssues);
}

/** Parses comma-separated status filter tokens (`"todo,in_progress"` -> `["todo", "in_progress"]`). */
export function parseStatusFilter(raw: string): IssueStatus[] {
  if (raw.trim() === "") return [];
  const out: IssueStatus[] = [];
  for (const part of raw.split(",")) {
    const token = part.trim();
    const matched = IssueStatusSchema.options.find((s) => s === token);
    if (matched && !out.includes(matched)) {
      out.push(matched);
    }
  }
  return out;
}

/** Matches an issue status against an optional comma-separated status filter string. */
export function statusMatches(statusFilter: string, issue: Pick<Issue, "status">): boolean {
  const allowed = parseStatusFilter(statusFilter);
  return allowed.length === 0 || allowed.includes(issue.status);
}

/** Formats Unix milliseconds as `YYYY-MM-DD` (UTC), or `""` when unset. */
export function formatIsoDate(ms: number | undefined): string {
  if (ms === undefined || !Number.isFinite(ms) || ms <= 0) return "";
  return requireCore("issueFormatIsoDate")(Math.trunc(ms));
}
