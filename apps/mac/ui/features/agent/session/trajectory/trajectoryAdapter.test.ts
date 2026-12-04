import "../../../../infra/polyfill";
import { describe, expect, test } from "nsh/test";

import "@vibevalley/i18n/catalogs";
import type { SessionEvent } from "@vibevalley/protocol";

import type { RowSpec, RunGroup } from "./model";
import { toVvTrajectorySteps } from "./trajectoryAdapter";

function makeRow(step: SessionEvent, overrides?: Partial<RowSpec>): RowSpec {
  return {
    step,
    tag: step.type,
    when: "1m",
    durationMs: undefined,
    readableInput: undefined,
    collapsedSummary: undefined,
    markable: false,
    ...overrides,
  };
}

describe("trajectoryAdapter", () => {
  test("toVvTrajectorySteps maps turns, tool calls, subagent depth, timing waterfall, and expanded detail", () => {
    const groups: readonly RunGroup[] = [
      {
        key: "run-1",
        label: "Run 1",
        when: "2m",
        took: "2.5s",
        stepsCount: 3,
        toolsCount: 1,
        tokens: "1.2k",
        live: true,
        hasError: true,
        rows: [
          makeRow({ seq: 1, revision: 1, time: 1_000, type: "user/message", text: "Fix bug" }, { tag: "Prompt", durationMs: 200 }),
          makeRow(
            {
              seq: 2,
              revision: 1,
              time: 1_400,
              type: "tool/call",
              text: "",
              tool: "read_file",
              action: "read_file",
              input: '{"path":"a.ts"}',
              ok: false,
              under: 1,
            },
            { tag: "read_file", durationMs: 600, readableInput: "a.ts" },
          ),
          makeRow({ seq: 3, revision: 1, time: 2_000, type: "assistant/thinking", text: "Checking stack" }, { tag: "Thinking", durationMs: 500 }),
        ],
      },
    ];

    const payload = toVvTrajectorySteps(groups, {
      openSeqs: new Set([2]),
      collapsedGroups: new Set(),
      selectedSeq: 2,
    });

    expect(payload.totalDurationMs).toBe(1_500);
    expect(payload.steps).toHaveLength(3);
    expect(payload.steps[0]).toMatchObject({
      seq: 1,
      groupId: "run-1",
      kind: "message",
      title: "Prompt",
      depth: 0,
      startMs: 0,
      durationMs: 200,
      expanded: null,
      selected: null,
      error: null,
      running: null,
    });
    expect(payload.steps[1]).toMatchObject({
      seq: 2,
      groupId: "run-1",
      kind: "tool",
      title: "read_file",
      tone: "bad",
      depth: 1,
      startMs: 400,
      durationMs: 600,
      detail: "a.ts",
      expanded: true,
      selected: true,
      error: true,
      running: null,
    });
    expect(payload.steps[2]).toMatchObject({
      seq: 3,
      kind: "thought",
      startMs: 1_000,
      durationMs: 500,
      running: true,
    });
  });

  test("toVvTrajectorySteps collapses non-filtered multi-step groups into a summary turn row", () => {
    const groups: readonly RunGroup[] = [
      {
        key: "run-1",
        label: "Run 1",
        when: "5m",
        took: "1.0s",
        stepsCount: 2,
        toolsCount: 1,
        tokens: "500",
        live: false,
        hasError: false,
        rows: [
          makeRow({ seq: 10, revision: 1, time: 5_000, type: "user/message", text: "Hi" }),
          makeRow({ seq: 11, revision: 1, time: 5_500, type: "assistant/message", text: "Hello" }),
        ],
      },
    ];

    const collapsed = toVvTrajectorySteps(groups, {
      openSeqs: new Set(),
      collapsedGroups: new Set(["run-1"]),
      hasActiveFilter: false,
    });
    expect(collapsed.steps).toHaveLength(1);
    expect(collapsed.steps[0]).toMatchObject({
      seq: 10,
      groupId: "run-1",
      kind: "turn",
      title: "Run 1",
      tokensLabel: "500",
    });

    const filtered = toVvTrajectorySteps(groups, {
      openSeqs: new Set(),
      collapsedGroups: new Set(["run-1"]),
      hasActiveFilter: true,
    });
    expect(filtered.steps).toHaveLength(2);
  });
});
