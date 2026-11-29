import { expect, test } from "nsh/test";

import type { SessionEvent } from "@vibevalley/protocol";

import { mergeSessionEventsFast } from "./session";

const ev = (seq: number, revision = 1, text = `e${seq}-r${revision}`): SessionEvent => ({
  seq,
  revision,
  time: 1_700_000_000_000 + seq * 100,
  type: "assistant/message",
  text,
});

test("mergeSessionEventsFast fast-paths append-only, tail updates, ascending batches, and out-of-order merges", () => {
  const initial = mergeSessionEventsFast([], [ev(1, 1), ev(2, 1)]);
  expect(initial.map((e) => e.seq)).toEqual([1, 2]);

  // Append-only delta.
  const appended = mergeSessionEventsFast(initial, [ev(3, 1)]);
  expect(appended.map((e) => e.seq)).toEqual([1, 2, 3]);

  // Tail update with higher revision.
  const updated = mergeSessionEventsFast(appended, [ev(3, 2, "delta-v2")]);
  expect(updated.at(-1)?.text).toBe("delta-v2");
  expect(updated.at(-1)?.revision).toBe(2);

  // Stale tail revision returns the exact previous reference.
  const stale = mergeSessionEventsFast(updated, [ev(3, 1, "stale")]);
  expect(stale).toBe(updated);

  // Ascending batch append.
  const batch = mergeSessionEventsFast(updated, [ev(4, 1), ev(5, 1)]);
  expect(batch.map((e) => e.seq)).toEqual([1, 2, 3, 4, 5]);

  // Out-of-order insert preserves ascending seq order and revision precedence.
  const merged = mergeSessionEventsFast(batch, [ev(0, 1), ev(2, 3, "mid-v3")]);
  expect(merged.map((e) => e.seq)).toEqual([0, 1, 2, 3, 4, 5]);
  expect(merged[2]?.text).toBe("mid-v3");
});
