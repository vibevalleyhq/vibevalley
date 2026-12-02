import type { ActivityFoldEntry, Attachment, ChatMessage, IssueComment, Milestone, Run } from "@vibevalley/protocol";

import { extractInlineAttachmentIds } from "../../../design/Markdown";
import { dayKeyOf } from "../../../infra/base/format";
import { coreBridge } from "../../../infra/rich";

export type ActivityItem =
  | {
      readonly kind: "milestone";
      readonly key: string;
      readonly at: number;
      readonly milestone: Milestone;
      /** Matched Run record when `milestone.run` resolves to a known run. */
      readonly run?: Run;
      /** True on the single milestone responsible for rendering expandable per-run steps. */
      readonly attachRunSteps: boolean;
    }
  | {
      readonly kind: "message";
      readonly key: string;
      readonly at: number;
      readonly message: ChatMessage;
    }
  | {
      readonly kind: "comment";
      readonly key: string;
      readonly at: number;
      readonly comment: IssueComment;
    };

interface RankedEntry {
  readonly item: ActivityItem;
  readonly rank: number;
  readonly index: number;
}

/** Filters attachments already rendered inline inside Markdown image syntax. */
export function remainingMessageAttachments(message: { text: string; attachments: readonly Attachment[] }): readonly Attachment[] | undefined {
  if (message.attachments.length === 0) return undefined;
  const inlineIds = extractInlineAttachmentIds(message.text);
  if (inlineIds.size === 0) return message.attachments;
  const rest = message.attachments.filter((file) => !inlineIds.has(file.id));
  return rest.length > 0 ? rest : undefined;
}

function compareKeys(keys: readonly (readonly [number, number])[]): number {
  for (const [a, b] of keys) {
    if (a !== b) return a < b ? -1 : 1;
  }
  return 0;
}

function isDuplicateOfStandaloneComment(message: ChatMessage, comments: readonly IssueComment[]): boolean {
  const msgText = message.text.trim();
  const msgKind = message.actor?.kind === "agent" ? "agent" : "user";
  for (const comment of comments) {
    if (comment.sendKey !== undefined && message.sendKey !== undefined && comment.sendKey === message.sendKey) {
      return true;
    }
    if (comment.body.trim() === msgText && comment.author.kind === msgKind && Math.abs(comment.createdAt - message.at) <= 5_000) {
      return true;
    }
  }
  return false;
}

/**
 * Merges issue milestones, standalone issue comments (`issue.comment.list`), legacy discussion
 * messages (deduplicated against standalone comments), and run metadata into a single chronological
 * oldest-first activity stream. For each run, expandable per-run steps attach once to its latest
 * milestone (the outcome milestone when finished, or the started milestone while in progress).
 */
export function mergeIssueActivity(
  milestones: readonly Milestone[],
  messages: readonly ChatMessage[],
  runs: readonly Run[] = [],
  comments: readonly IssueComment[] = [],
): readonly ActivityItem[] {
  const runById = new Map(runs.map((r) => [r.id, r]));

  const sortedMilestones = milestones
    .map((milestone, index) => ({ milestone, index }))
    .toSorted((a, b) =>
      compareKeys([
        [a.milestone.at, b.milestone.at],
        [a.index, b.index],
      ]),
    );

  const lastIndexByRun = new Map<string, number>();
  sortedMilestones.forEach(({ milestone }, idx) => {
    if (milestone.run !== undefined) lastIndexByRun.set(milestone.run, idx);
  });

  const milestoneOcc = new Map<string, number>();
  const ranked: RankedEntry[] = [];

  sortedMilestones.forEach(({ milestone }, idx) => {
    const baseKey = `${milestone.at}:${milestone.kind}:${milestone.run ?? ""}`;
    const occ = milestoneOcc.get(baseKey) ?? 0;
    milestoneOcc.set(baseKey, occ + 1);
    const run = milestone.run !== undefined ? runById.get(milestone.run) : undefined;
    const attachRunSteps = milestone.run !== undefined && lastIndexByRun.get(milestone.run) === idx;
    const item: ActivityItem =
      run !== undefined
        ? {
            kind: "milestone",
            key: `ms:${baseKey}:${occ}`,
            at: milestone.at,
            milestone,
            run,
            attachRunSteps,
          }
        : {
            kind: "milestone",
            key: `ms:${baseKey}:${occ}`,
            at: milestone.at,
            milestone,
            attachRunSteps,
          };
    ranked.push({
      item,
      rank: milestone.kind === "opened" ? 0 : 2,
      index: idx,
    });
  });

  const sortedComments = comments
    .map((comment, index) => ({ comment, index }))
    .toSorted((a, b) =>
      compareKeys([
        [a.comment.createdAt, b.comment.createdAt],
        [a.index, b.index],
      ]),
    );

  sortedComments.forEach(({ comment }, idx) => {
    ranked.push({
      item: {
        kind: "comment",
        key: `cmt:${comment.id}`,
        at: comment.createdAt,
        comment,
      },
      rank: 1,
      index: idx,
    });
  });

  const visibleMessages = messages
    .filter((m) => m.deleted === undefined && !isDuplicateOfStandaloneComment(m, comments))
    .map((message, index) => ({ message, index }))
    .toSorted((a, b) =>
      compareKeys([
        [a.message.at, b.message.at],
        [a.message.number, b.message.number],
        [a.index, b.index],
      ]),
    );

  visibleMessages.forEach(({ message }, idx) => {
    ranked.push({
      item: {
        kind: "message",
        key: `msg:${message.id}`,
        at: message.at,
        message,
      },
      rank: 1,
      index: sortedComments.length + idx,
    });
  });

  return ranked
    .toSorted((a, b) =>
      compareKeys([
        [a.item.at, b.item.at],
        [a.rank, b.rank],
        [a.index, b.index],
      ]),
    )
    .map((entry) => entry.item);
}

export type ActivityRow =
  | { readonly kind: "day"; readonly key: string; readonly at: number }
  | { readonly kind: "item"; readonly key: string; readonly item: ActivityItem; readonly quiet: boolean }
  | { readonly kind: "fold"; readonly key: string; readonly items: readonly ActivityItem[] };

function toFoldEntry(item: ActivityItem): ActivityFoldEntry {
  if (item.kind === "message" || item.kind === "comment") {
    return {
      key: item.key,
      at: item.at,
      dayKey: dayKeyOf(item.at),
      isMessage: true,
      hasSaid: false,
      attachRunSteps: false,
    };
  }
  return {
    key: item.key,
    at: item.at,
    dayKey: dayKeyOf(item.at),
    isMessage: false,
    milestoneKind: item.milestone.kind,
    hasSaid: Boolean(item.milestone.said),
    attachRunSteps: item.attachRunSteps,
  };
}

/**
 * Groups activity entries by local day and folds consecutive quiet milestones via Rust (`VvCore.foldActivity`).
 * Without `VvCore` (headless `nsh test`), displays day-grouped entries unfolded.
 */
export function arrangeActivity(
  items: readonly ActivityItem[],
  opts: { readonly filter: "all" | "comments"; readonly expanded: ReadonlySet<string> },
): readonly ActivityRow[] {
  const commentsOnly = opts.filter === "comments";
  const nativeFold = coreBridge()?.foldActivity;
  if (nativeFold) {
    const folded = nativeFold(items.map(toFoldEntry), commentsOnly, [...opts.expanded]);
    const rows: ActivityRow[] = [];
    for (const row of folded) {
      switch (row.kind) {
        case "day":
          rows.push({ kind: "day", key: row.key, at: row.at });
          break;
        case "item": {
          const item = items[row.index];
          if (item !== undefined) rows.push({ kind: "item", key: row.key, item, quiet: row.quiet });
          break;
        }
        case "fold": {
          const group = row.indices.flatMap((idx) => {
            const item = items[idx];
            return item !== undefined ? [item] : [];
          });
          if (group.length > 0) rows.push({ kind: "fold", key: row.key, items: group });
          break;
        }
      }
    }
    return rows;
  }

  const shown = commentsOnly ? items.filter((i) => i.kind === "message" || i.kind === "comment") : items;
  const rows: ActivityRow[] = [];
  let day = "";
  for (const it of shown) {
    const k = dayKeyOf(it.at);
    if (k !== day) {
      day = k;
      rows.push({ kind: "day", key: `day:${k}`, at: it.at });
    }
    rows.push({ kind: "item", key: it.key, item: it, quiet: false });
  }
  return rows;
}
