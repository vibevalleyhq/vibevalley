import "../../infra/polyfill";
import { describe, expect, test } from "nsh/test";

import {
  applyMention,
  classifyChatError,
  clearChatDraft,
  computeDeniedToolSeqs,
  computeTurnDurations,
  draftStorageKey,
  filterMentionFiles,
  flattenTreeFiles,
  loadChatDraft,
  mentionQuery,
  parseRetryAfterSeconds,
  saveChatDraft,
} from "./chatHelpers";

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
