import "../../infra/polyfill";
import { mount, signal, Text, View } from "nsh";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { ActivitySummary, ChatFeedItem, ChatToolStepProjection, SessionEvent, SessionPermissionRequest, ToolPreview } from "@vibevalley/protocol";

import { setCoreBridgeForTest } from "../../infra/rich";
import { ChatFeed } from "./ChatFeed";

setLocale("en");

// Shapes as `vibevalley_core::tool_preview` and `trajectory::group_chat_steps` project real Claude Code calls.
const at = (seq: number) => 1_700_000_000_000 + seq * 1_000;

function call(seq: number, tool: string, input: unknown, extra: Partial<SessionEvent> = {}): SessionEvent {
  return { seq, revision: 1, time: at(seq), type: "tool/call", tool, actionText: tool, text: tool, input: JSON.stringify(input), ...extra };
}

const editCall = call(
  1,
  "Edit",
  { file_path: "/w/src/lib.rs", old_string: "fn a() {\n    1\n}", new_string: "fn a() {\n    2\n}" },
  { action: "edit_file", ok: true },
);
const bashCall = call(2, "Bash", { command: "cargo test -p demo", description: "Run tests" }, { action: "run_command", ok: false, output: "Exit code 101" });
const taskCall = call(
  3,
  "Task",
  { description: "Find callers", prompt: "List every caller of foo()", subagent_type: "Explore" },
  {
    ok: true,
    output: "Found **3** callers.",
  },
);
const childRead = call(4, "Read", { file_path: "src/a.rs" }, { action: "read_file", ok: true, under: 3 });
const childGrep = call(5, "Grep", { pattern: "foo\\(" }, { action: "search", ok: true, under: 3 });

const edited: ToolPreview = {
  kind: "edit",
  path: "/w/src/lib.rs",
  patch: "--- a//w/src/lib.rs\n+++ b//w/src/lib.rs\n@@ -1,3 +1,3 @@\n fn a() {\n-    1\n+    2\n }\n",
  added: 1,
  removed: 1,
  rows: 4,
  created: false,
};
const ran: ToolPreview = {
  kind: "command",
  command: "cargo test -p demo",
  description: "Run tests",
  background: false,
  exitCode: 101,
  output: [
    {
      spans: [
        { text: "   Compiling", color: "green", bold: true, dim: false },
        { text: " demo v0.1.0", bold: false, dim: false },
      ],
    },
    {
      spans: [
        { text: "error", color: "red", bold: false, dim: false },
        { text: ": test failed", bold: false, dim: false },
      ],
    },
  ],
  hiddenLines: 0,
};

function summary(over: Partial<ActivitySummary>): ActivitySummary {
  return {
    totalSteps: 0,
    thinkingCount: 0,
    readCount: 0,
    searchCount: 0,
    editCount: 0,
    commandCount: 0,
    otherToolCount: 0,
    totalTools: 0,
    runningCount: 0,
    failedCount: 0,
    startedAt: at(4),
    durationMs: 2_000,
    editedFiles: [],
    ...over,
  };
}

const userMsg: SessionEvent = { seq: 6, revision: 1, time: at(6), type: "user/message", text: "Please run tests" };
const assistantMsg: SessionEvent = { seq: 7, revision: 1, time: at(7), type: "assistant/message", text: "All done." };
const retryStep: SessionEvent = { seq: 8, revision: 1, time: Date.now(), type: "llm/retry", text: "Rate limited, retry in 25s" };
const errorStep: SessionEvent = { seq: 9, revision: 1, time: at(9), type: "run/error", text: "HTTP 429: Too Many Requests" };
const permResolvedStep: SessionEvent = {
  seq: 10,
  revision: 1,
  time: at(10),
  type: "permission/resolved",
  permission: { requestId: "req-10", tool: "Bash", summary: "rm -rf /tmp/x" },
  text: "unsafe",
  ok: false,
};
const deniedBashCall = call(11, "Bash", { command: "rm -rf /tmp/x" }, { action: "run_command", ok: false, output: "permission denied" });

const items: ChatFeedItem[] = [
  { kind: "step", key: "s:1", step: editCall, durationMs: 1_000, trailing: false },
  { kind: "step", key: "s:2", step: bashCall, durationMs: 4_000, trailing: false },
  {
    kind: "subagent",
    key: "t:3",
    task: taskCall,
    durationMs: 6_000,
    steps: [
      { step: childRead, durationMs: 1_000 },
      { step: childGrep, durationMs: 1_000 },
    ],
    summary: summary({ totalSteps: 2, readCount: 1, searchCount: 1, totalTools: 2 }),
    trailing: false,
  },
  { kind: "step", key: "s:6", step: userMsg, trailing: false },
  { kind: "step", key: "s:7", step: assistantMsg, trailing: false },
  { kind: "step", key: "s:8", step: retryStep, trailing: false },
  { kind: "step", key: "s:9", step: errorStep, trailing: false },
  { kind: "step", key: "s:10", step: permResolvedStep, trailing: false },
  { kind: "step", key: "s:11", step: deniedBashCall, durationMs: 200, trailing: true },
];

const entries: ChatToolStepProjection[] = [
  { seq: 1, target: { path: "/w/src/lib.rs", canDiff: true }, details: { headline: "/w/src/lib.rs", formattedInput: "{}", outputLines: 0 }, preview: edited },
  { seq: 2, details: { headline: "$ cargo test -p demo", formattedInput: "$ cargo test -p demo", outputLines: 1 }, preview: ran },
  {
    seq: 3,
    details: { headline: "Find callers", formattedInput: "{}", outputLines: 1 },
    preview: { kind: "subagent", description: "Find callers", prompt: "List every caller of foo()", agent: "Explore" },
  },
  { seq: 4, details: { headline: "src/a.rs", formattedInput: "{}", outputLines: 0 } },
  { seq: 5, details: { headline: "foo\\(", formattedInput: "{}", outputLines: 0 } },
];

const permissions: SessionPermissionRequest[] = [
  { requestId: "p-bash", tool: "Bash", summary: "Run a command", input: JSON.stringify({ command: "rm -rf build" }) },
  { requestId: "p-fetch", tool: "WebFetch", summary: "Fetch a page", input: JSON.stringify({ url: "https://example.com", prompt: "summarize" }) },
];

// `permission_preview` as the native bridge answers it for these two requests.
setCoreBridgeForTest({
  permissionPreview: (tool) =>
    tool === "Bash"
      ? { kind: "command", command: "rm -rf build", background: false, output: [], hiddenLines: 0 }
      : {
          kind: "fields",
          fields: [
            { key: "prompt", value: "summarize" },
            { key: "url", value: "https://example.com" },
          ],
        },
});

function ChatFeedBench() {
  const answered = signal("");
  const expanded = signal<ReadonlyMap<string, boolean>>(new Map());
  return (
    <View class="h-full w-full">
      <Text testID="answered">{answered()}</Text>
      <ChatFeed
        shownStepsCount={11}
        feedItems={items}
        steeredSeqs={new Set()}
        effectivePhase="ready"
        toolEntriesBySeq={new Map(entries.map((e) => [e.seq, e]))}
        deniedToolSeqs={new Set([11])}
        expandedKeys={expanded()}
        onToggleExpand={(k, v) => {
          const next = new Map(expanded());
          next.set(k, v);
          expanded.set(next);
        }}
        pendingPermissions={permissions}
        pendingInteractions={[]}
        responding={new Set()}
        onRetryMessage={(s) => answered.set(`retry:${s.seq}`)}
        onEditMessage={(s) => answered.set(`edit:${s.seq}`)}
        onRetryError={() => answered.set("retry-error")}
        onDiagramPress={() => {}}
        onGenUiAction={() => {}}
        onRespondPermission={(id, decision, msg) => answered.set(`${id}:${decision}${msg ? `:${msg}` : ""}`)}
        onRespondInteraction={() => {}}
      />
    </View>
  );
}

mount(() => <ChatFeedBench />);
