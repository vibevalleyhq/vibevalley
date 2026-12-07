import "../../infra/polyfill";
import { describe, expect, test } from "nsh/test";

import {
  applyHashReference,
  applyMention,
  buildHashRefItems,
  classifyChatError,
  classifyPermissionRisk,
  clearChatDraft,
  computeDeniedToolSeqs,
  computeTurnDurations,
  draftStorageKey,
  extractDraftParts,
  filterHashRefs,
  filterMentionFiles,
  flattenTreeFiles,
  formatPermissionScope,
  hashQuery,
  loadChatDraft,
  mentionQuery,
  parseFileLineUrl,
  parseRetryAfterSeconds,
  partitionBatchPermissions,
  prioritizeMentionFiles,
  removeDraftPart,
  saveChatDraft,
  shouldRenderPreviewFailureOutput,
} from "./chatHelpers";
import { terminalOutputText } from "./ToolPreviews";

describe("classifyChatError & parseRetryAfterSeconds", () => {
  test("classifies rate limit, quota, network, model, and other errors", () => {
    expect(classifyChatError("HTTP 429: Too Many Requests, retry in 15s")).toBe("rate_limit");
    expect(classifyChatError("Insufficient quota / billing limit exceeded")).toBe("quota");
    expect(classifyChatError("ECONNRESET: network socket timeout")).toBe("network");
    expect(classifyChatError("Model overloaded (503) or context length exceeded")).toBe("model");
    expect(classifyChatError("Something unexpected happened")).toBe("other");
  });

  test("extracts retry-after seconds from retry messages", () => {
    expect(parseRetryAfterSeconds("Rate limited, retry in 12s")).toBe(12);
    expect(parseRetryAfterSeconds("Please wait 30 seconds before retrying")).toBe(30);
    expect(parseRetryAfterSeconds("Transient failure")).toBeUndefined();
  });
});

describe("@ file mention helpers", () => {
  test("detects trailing @query and applies selected path", () => {
    expect(mentionQuery("check @ChatP")).toBe("ChatP");
    expect(mentionQuery("@")).toBe("");
    expect(mentionQuery("email@example.com")).toBeUndefined();
    expect(mentionQuery("done @file ")).toBeUndefined();

    expect(applyMention("check @ChatP", "apps/mac/ui/workspace/ChatPane.tsx")).toBe("check @apps/mac/ui/workspace/ChatPane.tsx ");
    expect(applyMention("@", "src/main.rs")).toBe("@src/main.rs ");
  });

  test("flattens and filters tree files", () => {
    const files = flattenTreeFiles([
      {
        id: "src",
        label: "src",
        tone: "default",
        children: [
          { id: "src/main.rs", label: "main.rs", tone: "default" },
          { id: "src/lib.rs", label: "lib.rs", tone: "default" },
        ],
      },
      { id: "README.md", label: "README.md", tone: "default" },
    ]);
    expect(files.map((f) => f.path)).toEqual(["src/main.rs", "src/lib.rs", "README.md"]);
    expect(filterMentionFiles(files, "main").map((f) => f.path)).toEqual(["src/main.rs"]);
  });
});

describe("draft persistence helpers", () => {
  test("saves, loads, and clears drafts by session or tab key", () => {
    const key = draftStorageKey("sess-123", 1);
    clearChatDraft(key);
    expect(loadChatDraft(key)).toBe("");
    saveChatDraft(key, "hello draft");
    expect(loadChatDraft(key)).toBe("hello draft");
    clearChatDraft(key);
    expect(loadChatDraft(key)).toBe("");
  });

  test("regression: unbound tab draft keys are scoped by project cwd so colliding tab ids never overwrite each other", () => {
    expect(draftStorageKey("", 1, "/work/alpha")).not.toBe(draftStorageKey("", 1, "/work/beta"));
    expect(draftStorageKey("", 1, "/work/alpha/")).toBe(draftStorageKey("", 1, "/work/alpha"));
    expect(draftStorageKey("sess-1", 1, "/work/alpha")).toBe(draftStorageKey("sess-1", 2, "/work/beta"));
  });
});

describe("computeDeniedToolSeqs & computeTurnDurations", () => {
  test("marks tool calls denied by permission/resolved", () => {
    const denied = computeDeniedToolSeqs([
      {
        seq: 1,
        revision: 1,
        time: 1_000,
        type: "permission/resolved",
        permission: { requestId: "req-1", tool: "Bash", summary: "run bash" },
        text: "nope",
        ok: false,
      },
      { seq: 2, revision: 1, time: 2_000, type: "tool/call", tool: "Bash", text: "Bash", ok: false },
      { seq: 3, revision: 1, time: 3_000, type: "tool/call", tool: "Read", text: "Read", ok: false },
    ]);
    expect(denied.has(2)).toBe(true);
    expect(denied.has(3)).toBe(false);
  });

  test("computes turn durations from user/message to llm/usage", () => {
    const durations = computeTurnDurations([
      { seq: 1, revision: 1, time: 1_000, type: "user/message", text: "hi" },
      { seq: 2, revision: 1, time: 4_500, type: "llm/usage", text: "" },
    ]);
    expect(durations.get(2)).toBe(3_500);
  });
});

describe("prioritizeMentionFiles & draft inline parts", () => {
  test("pins active tab files first, then open tabs, then git-modified files", () => {
    const tree = [
      { path: "src/a.ts", name: "a.ts" },
      { path: "src/b.ts", name: "b.ts" },
      { path: "src/c.ts", name: "c.ts" },
      { path: "src/d.ts", name: "d.ts" },
    ];
    const ranked = prioritizeMentionFiles(tree, {
      openTabs: [
        { title: "d.ts", active: true, kind: "file" },
        { title: "c.ts", active: false, kind: "file" },
        { title: "zsh", active: true, kind: "terminal" },
      ],
      gitFiles: ["src/b.ts", "src/extra.ts"],
    });
    expect(ranked.map((f) => `${f.path}:${f.badge ?? "none"}`)).toEqual([
      "src/d.ts:active",
      "src/c.ts:open",
      "src/b.ts:modified",
      "src/extra.ts:modified",
      "src/a.ts:none",
    ]);
  });

  test("extracts and removes /skill, @file, #issue, and [[note]] inline parts", () => {
    const draft = "/vv-pr review @apps/mac/src/main.rs @shot.png #411 and [[Audit]] please";
    const parts = extractDraftParts(draft);
    expect(parts.map((p) => `${p.kind}:${p.label}${p.kind === "file" && p.isImage ? ":img" : ""}`)).toEqual([
      "skill:/vv-pr",
      "file:main.rs",
      "file:shot.png:img",
      "issue:#411",
      "note:Audit",
    ]);
    expect(removeDraftPart(draft, "/vv-pr")).toBe("review @apps/mac/src/main.rs @shot.png #411 and [[Audit]] please");
    expect(removeDraftPart(draft, "@apps/mac/src/main.rs")).toBe("/vv-pr review @shot.png #411 and [[Audit]] please");
    expect(removeDraftPart(draft, "#411")).toBe("/vv-pr review @apps/mac/src/main.rs @shot.png and [[Audit]] please");
    expect(removeDraftPart(draft, "[[Audit]]")).toBe("/vv-pr review @apps/mac/src/main.rs @shot.png #411 and please");
  });

  test("parses, filters, and applies # issue and note references", () => {
    expect(hashQuery("fix #41")).toBe("41");
    expect(hashQuery("#")).toBe("");
    expect(hashQuery("no hash here")).toBeUndefined();
    expect(applyHashReference("check #41", "#411")).toBe("check #411 ");
    const items = [
      { key: "issue:1", kind: "issue" as const, token: "#411", title: "Rich multi-part composer", subtitle: "backlog" },
      { key: "note:1", kind: "note" as const, token: "[[Audit]]", title: "Audit", subtitle: "doc" },
    ];
    expect(filterHashRefs(items, "composer").map((i) => i.token)).toEqual(["#411"]);
    expect(filterHashRefs(items, "audit").map((i) => i.token)).toEqual(["[[Audit]]"]);
  });

  test("regression: buildHashRefItems uses canonical [[note:id|title]] and extractDraftParts displays title", () => {
    const refs = buildHashRefItems(
      [],
      [
        {
          id: "note_123",
          title: "Design Spec",
          noteType: "doc",
          version: 1,
          createdAt: 1,
          updatedAt: 1,
        } as never,
      ],
    );
    expect(refs[0]?.token).toBe("[[note:note_123|Design Spec]]");
    const parts = extractDraftParts("review [[note:note_123|Design Spec]] please");
    expect(parts).toEqual([{ key: "note:note_123", kind: "note", token: "[[note:note_123|Design Spec]]", label: "Design Spec" }]);
  });

  test("regression: parseFileLineUrl strips :line and #L line suffixes from file:// URLs", () => {
    expect(parseFileLineUrl("file:///Users/a/src/lib.rs:42")).toEqual({ path: "/Users/a/src/lib.rs", line: 42 });
    expect(parseFileLineUrl("file:///Users/a/src/lib.rs:42:7")).toEqual({ path: "/Users/a/src/lib.rs", line: 42 });
    expect(parseFileLineUrl("file:///Users/a/my%20file.ts#L18-L24")).toEqual({ path: "/Users/a/my file.ts", line: 18 });
    expect(parseFileLineUrl("file:///Users/a/README.md")).toEqual({ path: "/Users/a/README.md" });
  });

  test("classifies destructive permissions as high risk and formats human-readable scope hints", () => {
    expect(classifyPermissionRisk("Bash", "rm -rf /tmp/demo")).toBe("high");
    expect(classifyPermissionRisk("Bash", "git push --force origin main")).toBe("high");
    expect(classifyPermissionRisk("Bash", "sudo launchctl stop")).toBe("high");
    expect(classifyPermissionRisk("Bash", "git status")).toBe("normal");
    expect(formatPermissionScope("Bash", "git status")).toBe("Bash (git status)");
    expect(formatPermissionScope("Edit", undefined, JSON.stringify({ file_path: "apps/mac/ui/ChatPane.tsx" }))).toBe("Edit (apps/mac/ui/ChatPane.tsx)");
  });

  test("partitionBatchPermissions excludes destructive commands and plan approvals from safe batch allow", () => {
    const { safe, risky } = partitionBatchPermissions([
      { tool: "Read", summary: "src/lib.rs" },
      { tool: "Bash", summary: "rm -rf /tmp/build" },
      { tool: "ExitPlanMode", plan: "# Plan" },
      { tool: "Bash", input: JSON.stringify({ command: "cargo test" }) },
    ]);
    expect(safe.map((p) => p.tool)).toEqual(["Read", "Bash"]);
    expect(risky.map((p) => p.tool)).toEqual(["Bash", "ExitPlanMode"]);
  });

  test("terminalOutputText flattens multi-span ANSI lines into plain copyable text", () => {
    const out = terminalOutputText([
      {
        spans: [
          { text: "ok ", color: "green", bold: false, dim: false },
          { text: "3 passed", bold: true, dim: false },
        ],
      },
      { spans: [{ text: "done", dim: true, bold: false }] },
    ]);
    expect(out).toBe("ok 3 passed\ndone");
  });

  test("regression: failed Edit/Web/Todo tool cards surface raw error output instead of swallowing it", () => {
    expect(shouldRenderPreviewFailureOutput(true, true, "old_string not found in file")).toBe(true);
    expect(shouldRenderPreviewFailureOutput(false, true, "ok")).toBe(false);
    expect(shouldRenderPreviewFailureOutput(true, false, "fallback already renders output")).toBe(false);
    expect(shouldRenderPreviewFailureOutput(true, true, "   ")).toBe(false);
    expect(shouldRenderPreviewFailureOutput(true, true, undefined)).toBe(false);
  });
});
