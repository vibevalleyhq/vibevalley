import "./polyfill";
import { describe, expect, test } from "nsh/test";

import type { SessionEvent } from "@vibevalley/protocol";

import { setCoreBridgeForTest } from "./rich";
import { mergeSteps, stepLimit } from "./sessionRuns";

const step = (seq: number, revision = 1, text = `s${seq}-r${revision}`): SessionEvent => ({
  seq,
  revision,
  time: 1_700_000_000_000 + seq * 100,
  type: "assistant/message",
  text,
});

describe("infra/sessionRuns mergeSteps", () => {
  test("matches Rust merge_steps semantics in JS without invoking VvCore FFI", () => {
    const restore = setCoreBridgeForTest({
      mergeSteps: () => {
        throw new Error("mergeSteps must not call VvCore FFI");
      },
    });
    try {
      const initial = mergeSteps([], [step(1, 1), step(2, 1)]);
      expect(initial.map((s) => s.seq)).toEqual([1, 2]);

      const updated = mergeSteps(initial, [step(2, 2, "rev2")]);
      expect(updated.at(-1)?.revision).toBe(2);
      expect(updated.at(-1)?.text).toBe("rev2");

      // Same revision is ignored when replaceSameRevision is false, returning the same array reference.
      const sameIgnored = mergeSteps(updated, [step(2, 2, "same-ignored")]);
      expect(sameIgnored).toBe(updated);

      // Same revision replaces when replaceSameRevision is true.
      const sameReplaced = mergeSteps(updated, [step(2, 2, "same-replaced")], { replaceSameRevision: true });
      expect(sameReplaced.at(-1)?.text).toBe("same-replaced");

      // Stale revision is ignored and returns the exact same array reference.
      const stale = mergeSteps(updated, [step(2, 1, "stale")]);
      expect(stale).toBe(updated);

      // Out-of-order insert preserves ascending seq order.
      const withZero = mergeSteps(updated, [step(0, 1)]);
      expect(withZero.map((s) => s.seq)).toEqual([0, 1, 2]);

      // Ascending appends enforce default stepLimit eviction.
      let log: SessionEvent[] = [];
      for (let i = 1; i <= stepLimit + 20; i++) {
        log = mergeSteps(log, [step(i, 1)]);
      }
      expect(log).toHaveLength(stepLimit);
      expect(log[0]?.seq).toBe(21);
      expect(log.at(-1)?.seq).toBe(stepLimit + 20);

      // Ascending batch append with cap trims only from the front.
      const batch = mergeSteps([step(1, 1), step(2, 1)], [step(3, 1), step(4, 1), step(5, 1)], { limit: 3 });
      expect(batch.map((s) => s.seq)).toEqual([3, 4, 5]);
    } finally {
      restore();
    }
  });
});
