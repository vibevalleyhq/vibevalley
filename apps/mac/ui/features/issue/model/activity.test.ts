import "../../../infra/polyfill";
import { expect, test } from "nsh/test";

import type { ActivityFoldEntry, ActivityFoldRow, IssueComment, Milestone, Run, SessionId } from "@vibevalley/protocol";
import { issueId } from "@vibevalley/protocol/schema";

import { setCoreBridgeForTest } from "../../../infra/rich";
import { arrangeActivity, mergeIssueActivity, remainingMessageAttachments } from "./activity";

function makeComment(overrides: Partial<Omit<IssueComment, "id">> & { id: string; createdAt: number; body: string }): IssueComment {
  return {
    issueId: issueId("i1"),
    author: { kind: "user", id: "user" },
    attachments: [],
    mentions: [],
    ...overrides,
  };
}

function makeRun(id: string, startedAt: number, endedAt?: number): Run {
  return {
    needsReconciliation: false,
    id,
    session: "s1" as SessionId,
    triggeredBy: { kind: "issue" },
    heard: [],
    startedAt,
    ...(endedAt !== undefined ? { endedAt, outcome: "completed" as const } : {}),
    summary: "",
  };
}

test("mergeIssueActivity orders milestones and standalone comments oldest-first and attaches run steps once per run", () => {
  const milestones: Milestone[] = [
    { at: 100, kind: "opened", text: "Opened" },
    { at: 200, kind: "started", who: "helper", text: "Started", run: "r1" },
    { at: 400, kind: "reported", who: "helper", text: "Handed back", said: "Implemented fix", run: "r1" },
    { at: 500, kind: "started", who: "helper", text: "You told it something; another round", run: "r2" },
  ];
  const comments: IssueComment[] = [
    makeComment({ id: "c1", createdAt: 150, body: "Initial context" }),
    makeComment({ id: "c2", createdAt: 300, body: "Please add tests too" }),
    makeComment({ id: "c3", createdAt: 500, body: "Follow-up instruction" }),
  ];
  const runs: Run[] = [makeRun("r1", 200, 400), makeRun("r2", 500)];

  const merged = mergeIssueActivity(milestones, comments, runs);
  expect(merged.map((x) => (x.kind === "milestone" ? `ms:${x.milestone.kind}:${x.milestone.run ?? ""}` : `cmt:${x.comment.id}`))).toEqual([
    "ms:opened:",
    "cmt:c1",
    "ms:started:r1",
    "cmt:c2",
    "ms:reported:r1",
    "cmt:c3",
    "ms:started:r2",
  ]);

  // Run r1 attaches expandable steps only on its terminal reported milestone, not started.
  const r1Start = merged.find((x) => x.kind === "milestone" && x.milestone.kind === "started" && x.milestone.run === "r1");
  const r1Report = merged.find((x) => x.kind === "milestone" && x.milestone.kind === "reported");
  expect(r1Start?.kind === "milestone" && r1Start.attachRunSteps).toBe(false);
  expect(r1Report?.kind === "milestone" && r1Report.attachRunSteps).toBe(true);
  expect(r1Report?.kind === "milestone" && r1Report.run?.id).toBe("r1");

  // Active run r2 has only a started milestone, so steps attach there.
  const r2Start = merged.find((x) => x.kind === "milestone" && x.milestone.run === "r2");
  expect(r2Start?.kind === "milestone" && r2Start.attachRunSteps).toBe(true);
  expect(r2Start?.kind === "milestone" && r2Start.run?.id).toBe("r2");
});

test("mergeIssueActivity places opened before same-timestamp comments and assigns unique stable keys", () => {
  const milestones: Milestone[] = [
    { at: 100, kind: "opened", text: "Opened" },
    { at: 200, kind: "started", who: "helper", text: "Started", run: "r1" },
    { at: 200, kind: "reported", who: "helper", text: "Handed back", run: "r1" },
    { at: 300, kind: "rejected", text: "Sent back: fix A" },
    { at: 300, kind: "rejected", text: "Sent back: fix B" },
  ];
  const comments: IssueComment[] = [
    makeComment({ id: "c1", createdAt: 100, body: "Same timestamp as opened" }),
    makeComment({ id: "c2", createdAt: 200, body: "Same timestamp as r1" }),
  ];

  const merged = mergeIssueActivity(milestones, comments, []);
  expect(merged.map((x) => (x.kind === "milestone" ? x.milestone.kind : x.comment.id))).toEqual([
    "opened",
    "c1",
    "c2",
    "started",
    "reported",
    "rejected",
    "rejected",
  ]);
  const keys = merged.map((x) => x.key);
  expect(new Set(keys).size).toBe(keys.length);
});

test("remainingMessageAttachments deduplicates inline markdown attachment images", () => {
  const att1 = { id: "att-1", name: "one.png", type: "image/png", size: 100 };
  const att2 = { id: "att-2", name: "two.pdf", type: "application/pdf", size: 200 };
  expect(remainingMessageAttachments({ text: "![img](/api/v1/attachment/att-1)", attachments: [att1, att2] })).toEqual([att2]);
  expect(remainingMessageAttachments({ text: "![img](/api/v1/attachment/att-1)", attachments: [att1] })).toBeUndefined();
});

test("arrangeActivity delegates milestone folding to Rust VvCore bridge and falls back cleanly when headless", () => {
  const day1 = new Date(2026, 10, 26, 9, 0).getTime();
  const day2 = new Date(2026, 10, 27, 9, 0).getTime();
  const ms = (at: number, kind: Milestone["kind"], text: string = kind): Milestone => ({ at, kind, text });
  const items = mergeIssueActivity(
    [ms(day1, "opened"), ms(day1 + 60_000, "started"), ms(day1 + 120_000, "accepted"), ms(day1 + 180_000, "asked", "Which repo?"), ms(day2, "closed")],
    [makeComment({ id: "c1", createdAt: day2 + 60_000, body: "ship it" })],
  );

  // Native Rust `VvCore.foldActivity` groups by day, folds consecutive quiet milestones, and filters to comments.
  const nativeRows = arrangeActivity(items, { filter: "all", expanded: new Set() });
  expect(nativeRows.map((r) => r.kind)).toEqual(["day", "fold", "item", "day", "item", "item"]);
  expect(arrangeActivity(items, { filter: "comments", expanded: new Set() }).map((r) => r.kind)).toEqual(["day", "item"]);

  // With VvCore.foldActivity installed, arrangeActivity forwards lightweight descriptors and rebuilds ActivityRow[].
  const calls: { entries: ActivityFoldEntry[]; commentsOnly: boolean; expanded: string[] }[] = [];
  const restore = setCoreBridgeForTest({
    foldActivity: (entries, commentsOnly, expanded): ActivityFoldRow[] => {
      calls.push({ entries, commentsOnly, expanded });
      if (commentsOnly) {
        return [
          { kind: "day", key: "day:2026-11-27", at: day2 + 60_000 },
          { kind: "item", key: items[5].key, index: 5, quiet: false },
        ];
      }
      const foldKey = `fold:${entries[0].key}`;
      const day1Rows: ActivityFoldRow[] = expanded.includes(foldKey)
        ? [0, 1, 2].map((index) => ({ kind: "item", key: entries[index].key, index, quiet: true }))
        : [{ kind: "fold", key: foldKey, indices: [0, 1, 2] }];
      return [
        { kind: "day", key: "day:2026-11-26", at: day1 },
        ...day1Rows,
        { kind: "item", key: entries[3].key, index: 3, quiet: false },
        { kind: "day", key: "day:2026-11-27", at: day2 },
        { kind: "item", key: entries[4].key, index: 4, quiet: true },
        { kind: "item", key: entries[5].key, index: 5, quiet: false },
      ];
    },
  });
  try {
    const rows = arrangeActivity(items, { filter: "all", expanded: new Set() });
    expect(rows.map((r) => r.kind)).toEqual(["day", "fold", "item", "day", "item", "item"]);
    expect(calls[0]?.commentsOnly).toBe(false);
    expect(calls[0]?.entries.map((e) => [e.isMessage, e.milestoneKind, e.dayKey])).toEqual([
      [false, "opened", "2026-11-26"],
      [false, "started", "2026-11-26"],
      [false, "accepted", "2026-11-26"],
      [false, "asked", "2026-11-26"],
      [false, "closed", "2026-11-27"],
      [true, undefined, "2026-11-27"],
    ]);
    const fold = rows[1];
    expect(fold?.kind === "fold" ? fold.items.length : -1).toBe(3);
    const asked = rows[2];
    expect(asked?.kind === "item" ? asked.quiet : true).toBe(false);
    const closed = rows[4];
    expect(closed?.kind === "item" ? closed.quiet : false).toBe(true);

    const expanded = arrangeActivity(items, { filter: "all", expanded: new Set([fold?.key ?? ""]) });
    expect(expanded.filter((r) => r.kind === "item" && r.quiet).length).toBe(4);
    expect(calls[1]?.expanded).toEqual([fold?.key ?? ""]);

    const comments = arrangeActivity(items, { filter: "comments", expanded: new Set() });
    expect(comments.map((r) => r.kind)).toEqual(["day", "item"]);
    expect(calls[2]?.commentsOnly).toBe(true);
  } finally {
    restore();
  }
});

test("mergeIssueActivity merges user and agent standalone comments and filters comments-only", () => {
  const standalone: IssueComment[] = [
    makeComment({ id: "c1", createdAt: 2_000, body: "Ship it", sendKey: "sk-1" }),
    makeComment({ id: "c2", createdAt: 3_000, body: "On it", author: { kind: "agent", id: "coder" } }),
  ];

  const items = mergeIssueActivity([{ kind: "opened", at: 1_000, text: "Opened" }], standalone, []);
  expect(items.map((item) => item.key)).toEqual(["ms:1000:opened::0", "cmt:c1", "cmt:c2"]);

  const commentsOnly = arrangeActivity(items, { filter: "comments", expanded: new Set() });
  const renderedKeys = commentsOnly.flatMap((row) => (row.kind === "item" ? [row.key] : []));
  expect(renderedKeys).toEqual(["cmt:c1", "cmt:c2"]);
});
