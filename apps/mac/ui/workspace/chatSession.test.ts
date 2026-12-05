import "../infra/polyfill";
import { expect, test } from "nsh/test";

import type { RuntimeInfo, SessionEvent, SessionWatchEvent } from "@vibevalley/protocol";
import { sessionId } from "@vibevalley/protocol/schema";
import { EMPTY_CHAT } from "@vibevalley/protocol/store";

import { setCoreBridgeForTest } from "../infra/rich";
import { link, setLink } from "../infra/transport";
import {
  clampThoughtLevel,
  defaultThoughtLevelFor,
  fetchWorkspaceRuntimes,
  formatDurationMs,
  formatHumanDuration,
  formatTokens,
  parseBoardTokens,
  preferredModelFor,
  setWorkspaceConfig,
  thinkingPreview,
  toWorkspaceRuntime,
  watchWorkspaceSession,
} from "./chatSession";

const step = (seq: number, type: SessionEvent["type"], more: Partial<SessionEvent> = {}): SessionEvent => ({
  seq,
  revision: 1,
  time: 1_700_000_000_000 + seq * 1_000,
  type,
  text: "",
  ...more,
});

test("thin chatSession bindings forward to Rust VvCore bridge cleanly", () => {
  expect(formatTokens(62_400)).toBe("62.4k");
  expect(formatTokens(1_000_000)).toBe("1M");
  expect(formatDurationMs(420)).toBe("420ms");
  expect(formatDurationMs(4_240)).toBe("4.2s");
  expect(formatDurationMs(72_000)).toBe("1m 12s");
  expect(formatDurationMs(undefined)).toBeUndefined();
  expect(formatHumanDuration(420)).toBeUndefined();
  expect(formatHumanDuration(999)).toBeUndefined();
  expect(formatHumanDuration(4_240)).toBe("4s");
  expect(formatHumanDuration(60_000)).toBe("1m");
  expect(formatHumanDuration(72_000)).toBe("1m 12s");
  expect(formatHumanDuration(undefined)).toBeUndefined();
  expect(thinkingPreview("  Line one\n\n  Line two  ")).toBe("Line one Line two");
  expect(thinkingPreview("a".repeat(20), 10)).toBe("aaaaaaaaa…");

  const restore = setCoreBridgeForTest({
    parseBoardTokens: () => [{ kind: "mention", value: "@verifier" }],
  });
  try {
    expect(parseBoardTokens("@verifier")).toEqual([{ kind: "mention", value: "@verifier" }]);
  } finally {
    restore();
  }
});

const makeRuntimeInfo = (overrides: Partial<RuntimeInfo> = {}): RuntimeInfo => ({
  id: "antigravity",
  preset: {
    id: "antigravity",
    label: "Antigravity",
    blurb: "ACP",
    look: { species: null, outfit: null, orchestrator: null, build: "biped", head: "rounded", body: "blue", trim: "navy", hat: "slate", eye: "ink" },
  },
  support: { steer: true, refused: {}, capabilities: ["listModels"], inProcess: false, inSessionConfig: true },
  installation: { status: "available", via: "executable", command: "agy", version: "1.5.14" },
  models: [],
  usage: null,
  skills: null,
  mcpServers: null,
  tools: null,
  settings: { enabled: true, binPath: "", defaultModel: "", defaultEffort: "", env: {} },
  stop: "ok",
  checkedAt: 1_700_000_000_000,
  ...overrides,
});

test("toWorkspaceRuntime preserves empty effortLevels for models on runtimes that report per-model efforts", () => {
  const mixed = toWorkspaceRuntime(
    makeRuntimeInfo({
      models: [
        { id: "gemini-4-neon", name: "Gemini 4 Neon", effortLevels: ["low", "medium", "high", "xhigh"], defaultEffort: "high", isDefault: true },
        { id: "gemini-pro-orchestrator-neon", name: "Orchestrator (Neon)", effortLevels: [], defaultEffort: "medium", isDefault: false },
      ],
      settings: { enabled: true, binPath: "", defaultModel: " gemini-pro-orchestrator-neon ", defaultEffort: "high", env: {} },
    }),
  );

  expect(mixed.defaultModel).toBe("gemini-pro-orchestrator-neon");
  expect(mixed.models[0]).toEqual({
    id: "gemini-4-neon",
    label: "Gemini 4 Neon",
    effortLevels: ["low", "medium", "high", "xhigh"],
    defaultEffort: "high",
    isDefault: true,
  });
  expect(mixed.models[1]).toEqual({
    id: "gemini-pro-orchestrator-neon",
    label: "Orchestrator (Neon)",
    effortLevels: [],
    defaultEffort: undefined,
    isDefault: false,
  });

  const legacy = toWorkspaceRuntime(
    makeRuntimeInfo({
      id: "claude",
      models: [{ id: "sonnet", name: "Sonnet", effortLevels: [], isDefault: true }],
    }),
  );
  expect(legacy.models[0]?.effortLevels).toEqual(["low", "medium", "high"]);

  const refused = toWorkspaceRuntime(
    makeRuntimeInfo({
      support: { steer: true, refused: { effort: "not supported" }, capabilities: ["listModels"], inProcess: false, inSessionConfig: true },
      models: [
        { id: "m1", name: "Model 1", effortLevels: ["low", "high"], defaultEffort: "high", isDefault: true },
        { id: "m2", name: "Model 2", effortLevels: [], isDefault: false },
      ],
    }),
  );
  expect(refused.models.map((m) => m.effortLevels)).toEqual([[], []]);
  expect(refused.models.map((m) => m.defaultEffort)).toEqual([undefined, undefined]);

  const withQuota = toWorkspaceRuntime(
    makeRuntimeInfo({
      quota: { left: 74, text: "5h window" },
    }),
  );
  expect(withQuota.quotaPct).toBe(74);
  expect(withQuota.quotaText).toBe("5h window");

  // What is left comes from the server's `quota`; usage windows alone are not read again on the page.
  const windowsOnly = toWorkspaceRuntime(
    makeRuntimeInfo({
      usage: { status: "ok", subscription: null, windows: [{ label: "Gemini · 5h", usedPercent: 28, resetsAt: null }] },
    }),
  );
  expect(windowsOnly.quotaPct).toBeUndefined();
});

test("preferredModelFor, defaultThoughtLevelFor, and clampThoughtLevel select and clamp model effort cleanly", () => {
  const neon = {
    id: "gemini-4-neon",
    label: "Gemini 4 Neon",
    effortLevels: ["low", "medium", "high", "xhigh"] as const,
    defaultEffort: "high" as const,
    isDefault: true,
  };
  const orchestrator = {
    id: "gemini-pro-orchestrator-neon",
    label: "Orchestrator (Neon)",
    effortLevels: [] as const,
    defaultEffort: undefined,
    isDefault: false,
  };
  const fallbackFirst = { id: "plain", label: "Plain", effortLevels: ["low", "xhigh"] as const, defaultEffort: undefined, isDefault: false };

  expect(preferredModelFor(undefined)).toBeUndefined();
  expect(
    preferredModelFor({
      id: "antigravity",
      name: "Antigravity",
      available: true,
      models: [orchestrator, neon],
      defaultModel: "gemini-pro-orchestrator-neon",
      supportsSteer: true,
      supportsConfig: true,
    })?.id,
  ).toBe("gemini-pro-orchestrator-neon");
  expect(
    preferredModelFor({
      id: "antigravity",
      name: "Antigravity",
      available: true,
      models: [orchestrator, neon],
      supportsSteer: true,
      supportsConfig: true,
    })?.id,
  ).toBe("gemini-4-neon");
  expect(
    preferredModelFor({
      id: "antigravity",
      name: "Antigravity",
      available: true,
      models: [orchestrator, fallbackFirst],
      supportsSteer: true,
      supportsConfig: true,
    })?.id,
  ).toBe("gemini-pro-orchestrator-neon");

  expect(defaultThoughtLevelFor(undefined)).toBeUndefined();
  expect(defaultThoughtLevelFor(orchestrator)).toBeUndefined();
  expect(defaultThoughtLevelFor(neon)).toBe("high");
  expect(defaultThoughtLevelFor(fallbackFirst)).toBe("low");

  expect(clampThoughtLevel(undefined, "high")).toBeUndefined();
  expect(clampThoughtLevel(orchestrator, "high")).toBeUndefined();
  expect(clampThoughtLevel(neon, "xhigh")).toBe("xhigh");
  expect(clampThoughtLevel(neon, "max")).toBe("high");
  expect(clampThoughtLevel(neon, undefined)).toBe("high");
});

test("fetchWorkspaceRuntimes returns server preset labels, and a refusal as a reason instead of an empty list", async () => {
  const prev = link();
  try {
    setLink({
      ...prev,
      call: async () => ({ bizCode: 100009, message: "unavailable" }),
    });
    expect(await fetchWorkspaceRuntimes()).toMatchObject({ ok: false });

    setLink({
      ...prev,
      call: async () => ({ bizCode: 0, message: "ok", data: [] }),
    });
    expect(await fetchWorkspaceRuntimes()).toEqual({ ok: true, runtimes: [] });

    setLink({
      ...prev,
      call: async () => ({
        bizCode: 0,
        message: "ok",
        data: [
          makeRuntimeInfo({
            id: "custom-engine",
            preset: {
              ...makeRuntimeInfo().preset,
              id: "custom-engine",
              label: "Custom Engine",
            },
          }),
        ],
      }),
    });
    const got = await fetchWorkspaceRuntimes();
    const list = got.ok ? got.runtimes : [];
    expect(list).toHaveLength(1);
    expect(list[0]).toMatchObject({ id: "custom-engine", name: "Custom Engine", available: true });
  } finally {
    setLink(prev);
  }
});

test("regression: setWorkspaceConfig reports a refusal's reason, and watchWorkspaceSession hands trusted bridge frames on as they come", async () => {
  const prev = link();
  try {
    let pushWatchFrame: ((event: SessionWatchEvent) => void) | undefined;
    setLink({
      ...prev,
      call: async () => ({ bizCode: 100005, message: "no such session" }),
      subscribe: (name, _payload, onData) => {
        if (name === "session.watch") pushWatchFrame = onData;
        return () => {};
      },
    });

    expect(await setWorkspaceConfig("sess-bad", { model: "deepseek-chat" })).toEqual({ ok: false, reason: "no such session" });

    const received: unknown[] = [];
    const stop = watchWorkspaceSession("sess-bad", (ev) => received.push(ev));
    const hello = step(1, "assistant/message", { text: "hello" });
    const event: SessionWatchEvent = {
      kind: "event",
      session: sessionId("sess-bad"),
      event: hello,
      delta: { visible: { from: 0, steps: [hello] }, feed: { from: 0, items: [] }, tools: { from: 0, entries: [] }, telemetry: EMPTY_CHAT.telemetry },
    };
    pushWatchFrame?.(event);
    stop();
    // The bridge is trusted: the frame arrives as the same object, not re-decoded or copied.
    expect(received).toEqual([event]);
    expect(received[0]).toBe(event);
  } finally {
    setLink(prev);
  }
});
