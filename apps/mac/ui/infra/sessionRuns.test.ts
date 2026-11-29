import "./polyfill";
import { describe, expect, test } from "nsh/test";

import type { SessionEvent } from "@vibevalley/protocol";

import { computeTelemetry, extractToolTarget, mergeSteps, shownEvents, stepLimit } from "./sessionRuns";

const step = (seq: number, revision = 1, text = `s${seq}-r${revision}`): SessionEvent => ({
  seq,
  revision,
  time: 1_700_000_000_000 + seq * 100,
  type: "assistant/message",
  text,
});

describe("infra/sessionRuns mergeSteps", () => {
  test("matches Rust merge_steps semantics in JS without invoking VvCore FFI", () => {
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
  });

  test("shownEvents, extractToolTarget, and computeTelemetry run directly without VvCore FFI", () => {
    const events: SessionEvent[] = [
      { seq: 1, revision: 1, time: 1_000, type: "run/start", text: "" },
      { seq: 2, revision: 1, time: 1_100, type: "user/message", text: "Fix it" },
      {
        seq: 3,
        revision: 1,
        time: 1_200,
        type: "tool/call",
        action: "edit_file",
        tool: "edit_file",
        input: JSON.stringify({ path: "src/lib.rs", line: 42 }),
        text: "edit src/lib.rs",
      },
      { seq: 4, revision: 1, time: 1_300, type: "tool/result", call: 3, ok: true, output: "ok", text: "" },
      {
        seq: 5,
        revision: 1,
        time: 1_400,
        type: "llm/usage",
        text: "",
        tokens: { input: 76_000, cacheRead: 62_400, output: 6_800, reasoning: 2_100, contextWindow: 200_000 },
      },
      { seq: 6, revision: 1, time: 1_500, type: "run/end", text: "" },
    ];

    const shown = shownEvents(events);
    expect(shown.map((s) => s.seq)).toEqual([2, 3, 5]);
    expect(shown[1]?.ok).toBe(true);
    expect(shown[1]?.output).toBe("ok");

    expect(extractToolTarget(events[2])).toEqual({ path: "src/lib.rs", line: 42, canDiff: true });

    const telemetry = computeTelemetry(events);
    expect(telemetry.turns).toBe(1);
    expect(telemetry.toolCount).toBe(1);
    expect(telemetry.contextPct).toBe(38);
    expect(telemetry.cacheHitPct).toBe(82);
    expect(telemetry.hasData).toBe(true);
  });
});
