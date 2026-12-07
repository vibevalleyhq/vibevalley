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
  test("toVvTrajectorySteps emits group header once, exposes expandable on collapsed rows, and structures input/output", () => {
    const groups: readonly RunGroup[] = [
      {
        key: "run-1",
        label: "Run 1",
        summary: "Fix bug",
        when: "2m",
        took: "2.5s",
        stepsCount: 3,
        toolsCount: 1,
        tokens: "1.2k",
        live: true,
        hasError: true,
        rows: [
          makeRow({ seq: 1, revision: 1, time: 1_000, type: "user/message", text: "Fix bug" }, { tag: "Prompt", durationMs: 200, markable: true }),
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
              output: "const x = 1;",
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
    // Group header fields appear ONLY on the first step in the group.
    expect(payload.steps[0]).toMatchObject({
      seq: 1,
      groupId: "run-1",
      groupTitle: "Run 1",
      groupSummary: "Fix bug",
      groupCollapsed: false,
      groupError: true,
      groupRunning: true,
      kind: "message",
      kindIcon: "chat",
      title: "Fix bug",
      subtitle: null,
      depth: 0,
      startMs: 0,
      durationMs: 200,
      expandable: true,
      expanded: null,
      selected: null,
      error: null,
      running: null,
      markable: true,
    });
    expect(payload.steps[1]).toMatchObject({
      seq: 2,
      groupId: "run-1",
      groupTitle: null,
      kind: "tool",
      kindIcon: "cross",
      toolName: "read_file",
      title: "read_file",
      subtitle: "a.ts",
      resultSummary: "const x = 1;",
      tone: "bad",
      depth: 1,
      startMs: 400,
      durationMs: 600,
      detail: null,
      detailInput: "a.ts",
      detailOutput: "const x = 1;",
      expandable: true,
      expanded: true,
      selected: true,
      error: true,
      running: null,
    });
    expect(payload.steps[2]).toMatchObject({
      seq: 3,
      groupTitle: null,
      kind: "thought",
      kindIcon: "idea",
      title: "Checking stack",
      subtitle: null,
      startMs: 1_000,
      durationMs: 500,
      expandable: true,
      running: true,
    });
  });

  test("toVvTrajectorySteps strips opaque brace noise and falls back to 1-line tool output", () => {
    const groups: readonly RunGroup[] = [
      {
        key: "run-noise",
        label: "Run 1",
        summary: "Inspect",
        when: "1m",
        took: "20ms",
        stepsCount: 1,
        toolsCount: 1,
        tokens: undefined,
        live: false,
        hasError: false,
        rows: [
          makeRow(
            {
              seq: 20,
              revision: 1,
              time: 1_000,
              type: "tool/call",
              text: "",
              tool: "read_file",
              action: "read_file",
              input: "{}",
              output: "\n  fn main() {}\n  // rest",
              ok: true,
            },
            { tag: "File src/main.rs", durationMs: 21, readableInput: "{..." },
          ),
        ],
      },
    ];
    const payload = toVvTrajectorySteps(groups, { openSeqs: new Set(), collapsedGroups: new Set() });
    expect(payload.steps[0]).toMatchObject({
      toolName: "read_file",
      title: "File src/main.rs",
      subtitle: null,
      resultSummary: "fn main() {}",
      durationLabel: "21ms",
    });
  });

  test("toVvTrajectorySteps forwards Rust-projected toolName, argSummary, and resultSummary without duplicate subtitle", () => {
    const groups: readonly RunGroup[] = [
      {
        key: "run-rust-meta",
        label: "Run 1",
        summary: "Edit file",
        when: "1m",
        took: "14ms",
        stepsCount: 1,
        toolsCount: 1,
        tokens: undefined,
        live: false,
        hasError: false,
        rows: [
          makeRow(
            {
              seq: 30,
              revision: 1,
              time: 1_000,
              type: "tool/call",
              text: "",
              tool: "Edit",
              action: "edit_file",
              input: '{"file_path":"ChatComposer.tsx"}',
              output: "updated",
              ok: true,
            },
            {
              tag: "File ChatComposer.tsx",
              durationMs: 14,
              readableInput: '{\n  "file_path": "ChatComposer.tsx"\n}',
              toolName: "edit",
              argSummary: "ChatComposer.tsx",
              resultSummary: "+58 -6",
            },
          ),
        ],
      },
    ];
    const payload = toVvTrajectorySteps(groups, { openSeqs: new Set(), collapsedGroups: new Set() });
    expect(payload.steps[0]).toMatchObject({
      toolName: "edit",
      title: "ChatComposer.tsx",
      subtitle: null,
      resultSummary: "+58 -6",
      durationLabel: "14ms",
    });
  });

  test("toVvTrajectorySteps collapses non-filtered groups into a summary turn header row", () => {
    const groups: readonly RunGroup[] = [
      {
        key: "run-1",
        label: "Run 1",
        summary: "Hi",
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
    });
    expect(collapsed.steps).toHaveLength(1);
    expect(collapsed.steps[0]).toMatchObject({
      seq: 10,
      groupId: "run-1",
      groupTitle: "Run 1",
      groupSummary: "Hi",
      groupCollapsed: true,
      kind: "turn",
      title: "Run 1",
      durationLabel: "1.0s",
      tokensLabel: "500",
    });

    const filtered = toVvTrajectorySteps(groups, {
      openSeqs: new Set(),
      collapsedGroups: new Set(["run-1"]),
      hasActiveFilter: true,
    });
    expect(filtered.steps).toHaveLength(2);
  });

  test("regression: tool calls preserve semantic tones instead of collapsing to muted", () => {
    const groups: readonly RunGroup[] = [
      {
        key: "run-tones",
        label: "Run Tones",
        summary: undefined,
        when: "",
        took: "1.0s",
        stepsCount: 4,
        toolsCount: 4,
        tokens: undefined,
        live: false,
        hasError: false,
        rows: [
          makeRow({ seq: 1, revision: 1, time: 1_000, type: "tool/call", text: "", tool: "run_command", action: "run_command", ok: true }),
          makeRow({ seq: 2, revision: 1, time: 1_100, type: "tool/call", text: "", tool: "edit_file", action: "edit_file", ok: true }),
          makeRow({ seq: 3, revision: 1, time: 1_200, type: "tool/call", text: "", tool: "mcp_call", action: "mcp", ok: true }),
          makeRow({ seq: 4, revision: 1, time: 1_300, type: "tool/call", text: "", tool: "run_command", action: "run_command", ok: false }),
        ],
      },
    ];
    const payload = toVvTrajectorySteps(groups, { openSeqs: new Set(), collapsedGroups: new Set() });
    expect(payload.steps.map((s) => s.tone)).toEqual(["wheat", "leaf", "water", "bad"]);
  });
});
