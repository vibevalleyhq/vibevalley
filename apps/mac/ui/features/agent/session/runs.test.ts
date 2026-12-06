import "../../../infra/polyfill";
import { expect, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { SessionEvent } from "@vibevalley/protocol";

import { setCoreBridgeForTest } from "../../../infra/rich";
import { splitArgs } from "../runtime/RuntimeInventoryCard";
import { collapsedStepSummary, collapsedSummaryText } from "./runs";
import { filterRunEntries, parseRunsSearch, type RunEntry, runsHref } from "./runsView";

test("splitArgs preserves quoted paths with spaces and escapes", () => {
  expect(splitArgs(`-y "/Users/me/My Drive/mcp.js" --flag 'a b' foo\\ bar`)).toEqual(["-y", "/Users/me/My Drive/mcp.js", "--flag", "a b", "foo bar"]);
  expect(splitArgs("   ")).toEqual([]);
});

test("parseRunsSearch and runsHref roundtrip runtime, sort and structured query", () => {
  const href = runsHref({ scope: "active", runtime: "claude", sort: "cost", q: "status:failed repo:app" }, "/dashboard/runs");
  expect(href).toBe("/dashboard/runs?scope=active&runtime=claude&sort=cost&q=status%3Afailed+repo%3Aapp");
  const parsed = parseRunsSearch(href.split("?")[1] ?? "");
  expect(parsed).toEqual({
    scope: "active",
    runtime: "claude",
    sort: "cost",
    q: "status:failed repo:app",
  });
});

test("filterRunEntries supports structured status/repo/runtime tokens and cost/error/context sort", () => {
  const mkWorker = (
    id: string,
    opts: { runtime: string; repo?: string; outcome?: "failed" | "completed"; cny?: number; errors?: number; ctxPct?: number },
  ): RunEntry => ({
    kind: "worker",
    id,
    repo: opts.repo,
    active: false,
    session: {
      id,
      name: `Session ${id}`,
      runtime: opts.runtime,
      role: "worker",
      controller: "daemon",
      brief: "test",
      hiredAt: 1_000,
      policy: { kind: "directCwd", cwd: "/tmp", ...(opts.repo ? { repo: opts.repo } : {}) },
      phase: opts.outcome === "failed" ? { _tag: "failed", message: "boom" } : { _tag: "resting", since: 2_000 },
      lastRun: { at: 2_000, outcome: opts.outcome ?? "completed", ...(opts.cny !== undefined ? { spent: { tokens: 1000, cny: opts.cny } } : {}) },
      telemetry: {
        inputTokens: 100,
        cacheReadTokens: 0,
        cacheWriteTokens: 0,
        outputTokens: 50,
        reasoningTokens: 0,
        contextUsed: opts.ctxPct ?? 10,
        contextWindow: 100,
        llmRetries: 0,
        runErrors: opts.errors ?? 0,
      },
    } as unknown as Extract<RunEntry, { kind: "worker" }>["session"],
  });

  const list: RunEntry[] = [
    mkWorker("a", { runtime: "claude", repo: "web", outcome: "failed", cny: 0.2, errors: 3, ctxPct: 40 }),
    mkWorker("b", { runtime: "codex", repo: "api", outcome: "completed", cny: 1.5, errors: 0, ctxPct: 90 }),
  ];

  expect(filterRunEntries(list, { scope: "all", query: "status:failed repo:web" }).map((e) => e.id)).toEqual(["a"]);
  expect(filterRunEntries(list, { scope: "all", runtimeId: "codex" }).map((e) => e.id)).toEqual(["b"]);
  expect(filterRunEntries(list, { scope: "all", sort: "cost" }).map((e) => e.id)).toEqual(["b", "a"]);
  expect(filterRunEntries(list, { scope: "all", sort: "errors" }).map((e) => e.id)).toEqual(["a", "b"]);
  expect(filterRunEntries(list, { scope: "all", sort: "context" }).map((e) => e.id)).toEqual(["b", "a"]);
});

test("collapsedSummaryText and collapsedStepSummary preserve server text and apply context-update fallback", () => {
  setLocale("zh");
  expect(collapsedSummaryText("")).toBe(t("web.session.trajectory.contextUpdate"));
  expect(collapsedSummaryText(`#general:1 · w1 Ada #4: ${t("web.issue.error.missingApiKey")}`)).toBe(
    `#general:1 · w1 Ada #4: ${t("web.issue.error.missingApiKey")}`,
  );

  const userStep: SessionEvent = { seq: 1, type: "user/message", text: "Fix\n  timeout", time: 1_000, revision: 1 };
  expect(collapsedStepSummary(userStep, userStep.text)).toBe("Fix timeout");

  const restore = setCoreBridgeForTest({
    collapsedStepSummary: () => "帮我把登录超时修一下",
  });
  try {
    expect(collapsedStepSummary(userStep, "raw scaffolding")).toBe("帮我把登录超时修一下");
  } finally {
    restore();
  }
});
