import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type {
  DebugBundleResult,
  DebugGraph,
  DebugOverrideConfig,
  DebugSnapshot,
  DebugTimelineEvent,
  DebugTimelinePage,
  DebugTimelineQuery,
  DebugTrajectoryDetail,
  DebugTrajectorySummary,
} from "@vibevalley/protocol";
import { BizCode } from "@vibevalley/protocol/api";

import themeJson from "../../design/theme.json";

type App = Awaited<ReturnType<typeof open>>;

function normHex(raw: string): string {
  const hex = raw.trim().toLowerCase().replace(/^#/u, "");
  return hex.length === 6 ? `#${hex}ff` : `#${hex}`;
}

const NOW = 1_764_000_000_000;

const sampleGraph: DebugGraph = {
  clients: [
    {
      id: "client-1",
      kind: "workbench",
      label: "Workbench",
      watches: ["slice:board", "slice:sessions"],
      subscriptions: ["channel.follow"],
    },
  ],
  sessions: [
    {
      sessionId: "sess-1",
      issueId: 42,
      title: "Fix sidebar layout",
      runtime: "codex",
      status: "working",
      cwd: "/work/wt-42",
      kind: "issue_session",
    },
  ],
};

const sampleTimelineEvents: DebugTimelineEvent[] = [
  {
    id: 1,
    time: NOW - 3000,
    lane: "core_apply",
    kind: "issueChanged",
    traceId: "01ARZ3NDEKTSV4RRFFQ69G5FA1",
    durationUs: 450,
    summary: "Updated issue #42",
    detail: { seq: 18, issueId: 42, token: "[REDACTED]" },
    slow: false,
  },
  {
    id: 2,
    time: NOW - 2000,
    lane: "bridge_rpc",
    kind: "issue.status.update",
    traceId: "01ARZ3NDEKTSV4RRFFQ69G5FA2",
    durationUs: 62_000,
    summary: "Slow bridge RPC call",
    detail: { op: "issue.status.update", redacted: true },
    slow: true,
  },
  {
    id: 3,
    time: NOW - 1000,
    lane: "gpui_frame",
    kind: "Shell::render",
    durationUs: 19_500,
    summary: "GPUI render frame",
    slow: true,
  },
];

const sampleSnapshot: DebugSnapshot = {
  overview: {
    channel: "dev",
    version: "0.9.0-dev",
    loopbackUrl: "http://127.0.0.1:8790",
    homePath: "/Users/test/.vibevalley-dev",
    workRoot: "/Users/test/work",
    dbPath: "/Users/test/.vibevalley-dev/vibevalley.db",
    bundleMode: "nshc",
    bootMs: 145,
    activeSessions: 1,
    activeClients: 2,
    activeSubscriptions: 3,
    latestSeq: 18,
    lastFrameMs: 4.2,
    runtimes: [
      { id: "codex", name: "Codex", installed: true, ready: true, version: "0.52.0" },
      { id: "claude", name: "Claude Code", installed: false, ready: false },
    ],
  },
  routes: {
    current: "/issues",
    nativeWorkspace: true,
    panel: "files",
    inspectorOpen: false,
    projects: [
      {
        id: 1,
        name: "vibevalley",
        path: "/work/vibevalley",
        active: true,
        branch: "feat/devtools-v1",
        tabs: [
          { id: 10, title: "DevToolsApp.tsx", kind: "file", active: true },
          { id: 11, title: "zsh", kind: "terminal", active: false, running: true, runningState: "working" },
        ],
      },
    ],
  },
  overrides: {
    rpcDelayMs: 0,
    sliceDelayMs: 0,
  },
  graph: sampleGraph,
  stateCache: {
    seq: 18,
    sliceSeqs: { board: 18, sessions: 17, collab: 12, inbox: 9, ops: 5, farm: 18 },
    sliceWatchers: { board: 2, sessions: 2, collab: 1, inbox: 1, ops: 0, farm: 1 },
    counts: {
      issues: 14,
      sessions: 3,
      channels: 2,
      agents: 4,
      repos: 2,
      notes: 5,
      inbox: 1,
      mediaJobs: 0,
    },
    caches: [{ name: "panes", entries: 3, detail: "2 file, 1 terminal" }],
    collab: [],
  },
  recentTimeline: sampleTimelineEvents,
};

const sampleIssueTrajectory: DebugTrajectorySummary = {
  id: "sess-1",
  kind: "issue_session",
  title: "Fix sidebar layout",
  runtime: "codex",
  status: "working",
  updatedAt: NOW - 500,
  eventCount: 2,
  hasVoyageRecord: true,
  hasSilentError: true,
  tokens: { input: 1200, cacheRead: 800, cacheWrite: 150, reasoning: 300, output: 450, contextUsed: 2900, contextWindow: 10000 },
};

const sampleTrajectories: DebugTrajectorySummary[] = [
  sampleIssueTrajectory,
  {
    id: "chat-2",
    kind: "workspace_chat",
    title: "Quick grep",
    runtime: "claude",
    status: "resting",
    updatedAt: NOW - 5000,
    eventCount: 1,
    hasVoyageRecord: false,
    hasSilentError: false,
  },
  {
    id: "orch-main",
    kind: "orchestrator",
    title: "Main Assistant",
    runtime: "deepseek",
    status: "done",
    updatedAt: NOW - 9000,
    eventCount: 1,
    hasVoyageRecord: false,
    hasSilentError: false,
  },
];

const sampleTrajectoryDetail: DebugTrajectoryDetail = {
  summary: sampleIssueTrajectory,
  systemPrompt: "You are a helpful coding assistant. [REDACTED]",
  subagentPaths: ["root/worker-a", "root/worker-b", "root/worker-a/sub-leaf"],
  subagentNodes: [
    {
      id: "root",
      path: "root",
      label: "root",
      status: "completed",
      turnCount: 1,
      eventCount: 2,
      rawCount: 1,
      traceIds: ["01ARZ3NDEKTSV4RRFFQ69G5FA7"],
    },
    {
      id: "root/worker-a",
      parentId: "root",
      path: "root/worker-a",
      label: "worker-a",
      agentName: "worker-a",
      status: "running",
      turnCount: 1,
      eventCount: 1,
      rawCount: 1,
      traceIds: ["01ARZ3NDEKTSV4RRFFQ69G5FA7"],
    },
    {
      id: "root/worker-a/sub-leaf",
      parentId: "root/worker-a",
      path: "root/worker-a/sub-leaf",
      label: "sub-leaf",
      status: "completed",
      turnCount: 1,
      eventCount: 0,
      rawCount: 0,
      traceIds: [],
    },
    {
      id: "root/worker-b",
      parentId: "root",
      path: "root/worker-b",
      label: "worker-b",
      status: "completed",
      turnCount: 0,
      eventCount: 0,
      rawCount: 0,
      traceIds: [],
    },
  ],
  voyageRecordCount: 4,
  turns: [
    {
      index: 1,
      prompt: "Inspect the DevTools layout tokens",
      startedAt: NOW - 4000,
      endedAt: NOW - 1500,
      durationMs: 2500,
      tokens: { input: 1200, cacheRead: 800, cacheWrite: 150, reasoning: 300, output: 450, contextUsed: 2900, contextWindow: 10000 },
      silentErrors: ["QUOTA_EXHAUSTED on fallback model"],
      traceIds: ["01ARZ3NDEKTSV4RRFFQ69G5FA7"],
      events: [
        { seq: 1, revision: 1, time: NOW - 3500, type: "tool/call", tool: "read_file", text: "Reading theme.json", ok: true },
        { seq: 2, revision: 1, time: NOW - 2000, type: "assistant/message", text: "Updated styles using tokens" },
      ],
      rawEntries: [
        {
          seq: 10,
          time: NOW - 3400,
          kind: "oar.frame",
          frameType: "tool_use",
          agentPath: ["root", "worker-a"],
          traceId: "01ARZ3NDEKTSV4RRFFQ69G5FA7",
          summary: "raw tool call payload",
          payload: '{"type":"tool_use","name":"read_file","secret":"[REDACTED]"}',
          originalBytes: 8192,
          truncated: true,
        },
      ],
    },
  ],
};

const sampleBundleResult: DebugBundleResult = {
  path: "/Users/test/.vibevalley-dev/debug-bundles/debug-bundle-1764000000.zip",
  sizeBytes: 12_288,
  files: ["overview.json", "routes.json", "timeline.json", "trajectories.json"],
  redactedCount: 7,
};

function createDevToolsHost(params: Record<string, unknown> = {}, initialResponses: Record<string, unknown> = {}, deferOps: readonly string[] = []) {
  const queue: [string, unknown][] = [];
  const heldReplies: [string, unknown][] = [];
  const calls: { op: string; payload: unknown }[] = [];
  const responses: Record<string, unknown> = { ...initialResponses };
  let rev = 0;
  let boundApp: App | null = null;
  let seenPosts = 0;

  const processAction = (data: unknown) => {
    const a = data as { type: string; id?: string; op?: string; payload?: unknown };
    if (a.type === "call") {
      const op = a.op ?? "";
      calls.push({ op, payload: a.payload });
      let reply: [string, unknown];
      if (!(op in responses)) {
        reply = [`reply:${a.id}`, { bizCode: BizCode.RouteNotFound, message: `unmocked ${op}` }];
      } else {
        const answer = responses[op];
        const value = typeof answer === "function" ? (answer as (p: unknown) => unknown)(a.payload) : answer;
        const env = value !== null && typeof value === "object" && "bizCode" in value ? value : { bizCode: 0, message: "ok", data: value };
        reply = [`reply:${a.id}`, env];
      }
      if (deferOps.includes(op)) heldReplies.push(reply);
      else queue.push(reply);
    }
  };

  const sync = (app: App | null = boundApp) => {
    if (!app) return;
    boundApp = app;
    const posts = app.host.posts();
    while (seenPosts < posts.length) {
      const msg = posts[seenPosts++];
      if (msg?.name === "action") processAction(msg.data);
    }
  };

  const pump = async (app: App) => {
    boundApp = app;
    for (let round = 0; round < 50; round++) {
      sync(app);
      if (queue.length === 0) break;
      for (const [name, data] of queue.splice(0)) await app.host.send(name, data);
    }
    sync(app);
  };

  const releaseDeferred = async (app: App) => {
    sync(app);
    queue.push(...heldReplies.splice(0));
    await pump(app);
  };

  const pumpUntil = async (app: App, done: () => boolean, timeoutMs = 5_000) => {
    const deadline = Date.now() + timeoutMs;
    await pump(app);
    while (!done()) {
      sync(app);
      if (queue.length > 0) {
        await pump(app);
        continue;
      }
      const left = deadline - Date.now();
      if (left <= 0) break;
      await app.waitUntil(
        () => {
          sync(app);
          return queue.length > 0 || done();
        },
        { timeout: left },
      );
    }
    await pump(app);
  };

  const pushFrame = async (app: App, topic: string, data: unknown) => {
    sync(app);
    await app.host.send(`frame:${topic}`, { rev: ++rev, data });
    await pump(app);
  };

  return {
    options: { params: { view: "devtools", locale: "en", detached: false, ...params }, handlers: { action: null, ready: null } },
    get calls() {
      sync();
      return calls;
    },
    clearCalls: () => {
      sync();
      calls.length = 0;
    },
    pump,
    pumpUntil,
    releaseDeferred,
    pushFrame,
  };
}

test("DevTools renders all 6 tabs, filters timeline, inspects trajectory, applies overrides, and exports bundle", async () => {
  setLocale("en");
  let timelineEvents = [...sampleTimelineEvents];
  let overrides: DebugOverrideConfig = { rpcDelayMs: 0, sliceDelayMs: 0 };

  const host = createDevToolsHost(
    { detached: false },
    {
      "debug.snapshot": () => ({ ...sampleSnapshot, overrides, recentTimeline: timelineEvents }),
      "debug.timeline.list": (payload: unknown): DebugTimelinePage => {
        const q = (payload ?? {}) as DebugTimelineQuery;
        const filtered = timelineEvents.filter((ev) => {
          if (q.lane !== undefined && ev.lane !== q.lane) return false;
          if (q.search && !`${ev.kind} ${ev.summary}`.toLowerCase().includes(q.search.toLowerCase())) return false;
          return true;
        });
        return { events: filtered, latestId: 3, dropped: 5 };
      },
      "debug.timeline.clear": () => {
        timelineEvents = [];
        return { bizCode: 0, message: "ok" };
      },
      "debug.trajectory.list": () => sampleTrajectories,
      "debug.trajectory.get": () => sampleTrajectoryDetail,
      "debug.override.set": (payload: unknown) => {
        overrides = payload as DebugOverrideConfig;
        return overrides;
      },
      "debug.bundle.export": () => sampleBundleResult,
    },
  );

  const app = await open("../../ShellApp.story.tsx", {
    width: 1100,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    clock: { time: NOW },
    host: host.options,
  });
  await host.pumpUntil(app, () => app.count("id:devtools-overview") === 1);

  expect(app.viewStyle("id:devtools-root")?.backgroundColor).toBe(normHex(themeJson.cssVars.light.page));
  expect(app.viewStyle("id:devtools-topbar")?.backgroundColor).toBe(normHex(themeJson.cssVars.light.side));
  expect(app.viewStyle("id:devtools-rail")?.backgroundColor).toBe(normHex(themeJson.cssVars.light.rail));
  await app.setColorScheme("dark");
  expect(app.viewStyle("id:devtools-root")?.backgroundColor).toBe(normHex(themeJson.cssVars.dark.page));
  expect(app.viewStyle("id:devtools-topbar")?.backgroundColor).toBe(normHex(themeJson.cssVars.dark.side));
  expect(app.viewStyle("id:devtools-rail")?.backgroundColor).toBe(normHex(themeJson.cssVars.dark.rail));
  await app.setColorScheme("light");

  expect(app.texts()).toContain(t("web.devtools.title"));
  expect(app.texts()).toContain("0.9.0-dev");
  expect(app.texts()).toContain("http://127.0.0.1:8790");
  expect(app.texts()).toContain("Codex");
  expect(app.texts()).toContain("Workbench");
  expect(app.texts()).toContain("Fix sidebar layout");

  const acts = (app: App) =>
    app.host
      .posts()
      .filter((p) => p.name === "action")
      .map((p) => p.data);

  await app.press("id:devtools-detach");
  expect(acts(app)).toContainEqual({ type: "detach_devtools" });
  await app.press("id:devtools-close");
  expect(acts(app)).toContainEqual({ type: "close_devtools" });

  await app.press("id:devtools-tab-routes");
  expect(app.count("id:devtools-routes")).toBe(1);
  expect(app.texts()).toContain("/issues");
  expect(app.texts()).toContain("DevToolsApp.tsx");
  await app.type("id:routes-search", "settings");
  expect(app.count("id:route-jump-settings")).toBe(1);
  expect(app.count("id:route-jump-issues")).toBe(0);
  await app.press("id:route-jump-settings");
  expect(acts(app)).toContainEqual({ type: "open_route", path: "/settings" });

  await app.press("id:devtools-tab-timeline");
  await host.pumpUntil(app, () => app.texts().includes(t("web.devtools.timeline.dropped", { count: 5 })));
  expect(app.count("id:timeline-row-2")).toBe(1);

  await app.press("id:timeline-slow-only");
  expect(app.count("id:timeline-row-1")).toBe(0);
  expect(app.count("id:timeline-row-2")).toBe(1);
  expect(app.count("id:timeline-row-3")).toBe(1);
  await app.press("id:timeline-slow-only");
  expect(app.count("id:timeline-row-1")).toBe(1);

  await app.press("id:timeline-lane-bridge_rpc");
  await host.pumpUntil(
    app,
    () =>
      app.count("id:timeline-row-1") === 0 &&
      host.calls.some((c) => c.op === "debug.timeline.list" && (c.payload as DebugTimelineQuery | undefined)?.lane === "bridge_rpc"),
  );
  expect(app.count("id:timeline-row-2")).toBe(1);

  await app.press("id:timeline-row-2");
  expect(app.count("id:timeline-detail-2")).toBe(1);
  expect(app.texts().some((s) => s.includes('"issue.status.update"'))).toBe(true);

  await app.press("id:timeline-clear");
  await host.pumpUntil(app, () => app.count("id:timeline-empty") === 1);
  expect(host.calls.some((c) => c.op === "debug.timeline.clear")).toBe(true);

  await app.press("id:devtools-tab-trajectory");
  await host.pumpUntil(app, () => app.count("id:trajectory-item-sess-1") === 1);
  expect(app.texts()).toContain("Quick grep");
  expect(app.texts()).toContain("Main Assistant");

  await app.press("id:trajectory-item-sess-1");
  await host.pumpUntil(app, () => app.count("id:trajectory-turn-1") === 1);
  expect(host.calls.some((c) => c.op === "debug.trajectory.get")).toBe(true);
  expect(app.texts()).toContain("QUOTA_EXHAUSTED on fallback model");
  expect(app.texts()).toContain("in:1200");
  expect(app.texts()).toContain("cacheR:800");
  expect(app.texts()).toContain("cacheW:150");
  expect(app.texts()).toContain("reason:300");
  expect(app.texts()).toContain("out:450");
  expect(app.texts()).toContain("ctx:29%");
  expect(app.texts()).toContain("root/worker-a");
  expect(app.texts()).toContain(t("web.devtools.trajectory.truncated", { bytes: 8192 }));

  await app.press("id:trajectory-system-prompt-toggle");
  expect(app.count("id:trajectory-system-prompt-body")).toBe(1);

  await app.press("id:trajectory-raw-1-10");
  expect(app.count("id:trajectory-raw-payload-1-10")).toBe(1);
  await app.press("id:trajectory-raw-copy-1-10");
  expect(app.clipboard()).toContain('"tool_use"');

  await app.press("id:devtools-tab-state");
  expect(app.count("id:devtools-state")).toBe(1);
  expect(app.count("id:state-slice-board")).toBe(1);
  expect(app.count("id:state-slice-sessions")).toBe(1);
  expect(app.count("id:state-slice-collab")).toBe(1);
  expect(app.count("id:state-slice-inbox")).toBe(1);
  expect(app.count("id:state-slice-ops")).toBe(1);
  expect(app.count("id:state-slice-farm")).toBe(1);
  await app.press("id:state-slice-farm");
  expect(app.texts().some((s) => s.includes('"slice": "farm"'))).toBe(true);

  await app.press("id:devtools-tab-lab");
  expect(app.count("id:devtools-lab")).toBe(1);
  expect(app.texts()).toContain(t("web.devtools.lab.warning"));

  host.clearCalls();
  await app.press("id:lab-rpc-delay-300");
  await host.pumpUntil(app, () => app.count("id:lab-feedback") === 1);
  const overrideCall = host.calls.find((c) => c.op === "debug.override.set");
  expect(overrideCall?.payload).toEqual({ rpcDelayMs: 300, sliceDelayMs: 0 });
  expect(app.texts()).toContain(t("web.devtools.lab.applied"));

  await app.press("id:lab-export-bundle");
  await host.pumpUntil(app, () => app.count("id:lab-bundle-result") === 1);
  expect(host.calls.some((c) => c.op === "debug.bundle.export")).toBe(true);
  expect(app.texts()).toContain(t("web.devtools.overview.bundleExported", { path: sampleBundleResult.path, redacted: sampleBundleResult.redactedCount }));
  await app.press("id:lab-bundle-copy");
  expect(app.clipboard()).toBe(sampleBundleResult.path);

  host.clearCalls();
  await app.press("id:lab-reset");
  await host.pumpUntil(app, () => app.texts().includes(t("web.devtools.lab.resetDone")));
  expect(host.calls.find((c) => c.op === "debug.override.set")?.payload).toEqual({ rpcDelayMs: 0, sliceDelayMs: 0 });
});

test("DevTools auto-refresh polls on interval and pauses cleanly", async () => {
  setLocale("en");
  const host = createDevToolsHost(
    { detached: false },
    {
      "debug.snapshot": () => sampleSnapshot,
    },
  );

  const app = await open("../../ShellApp.story.tsx", {
    width: 960,
    height: 640,
    colorScheme: "light",
    platform: "macos",
    clock: { time: NOW },
    host: host.options,
  });
  const clock = app.clock;
  if (!clock) throw new Error("virtual clock required");

  await host.pumpUntil(app, () => app.count("id:devtools-overview") === 1);
  const initialCalls = host.calls.filter((c) => c.op === "debug.snapshot").length;
  expect(initialCalls).toBe(1);

  await clock.fastForward(2_100);
  await host.pumpUntil(app, () => host.calls.filter((c) => c.op === "debug.snapshot").length === 2);
  expect(host.calls.filter((c) => c.op === "debug.snapshot").length).toBe(2);

  await app.press("id:devtools-auto-refresh");
  expect(app.count(`label:${t("web.devtools.actions.autoRefresh")}: ${t("web.devtools.actions.resume")}`)).toBe(1);
  await clock.fastForward(4_500);
  await host.pump(app);
  expect(host.calls.filter((c) => c.op === "debug.snapshot").length).toBe(2);
});

test("DevTools hides detach button when detached and shows disabled refusal state", async () => {
  setLocale("en");
  const host = createDevToolsHost(
    { detached: true },
    {
      "debug.snapshot": { bizCode: BizCode.Forbidden, message: "DevTools are disabled on the server." },
    },
  );

  const app = await open("../../ShellApp.story.tsx", {
    width: 960,
    height: 640,
    colorScheme: "dark",
    platform: "macos",
    clock: { time: NOW },
    host: host.options,
  });
  await host.pumpUntil(app, () => app.count("id:devtools-disabled") === 1);

  expect(app.count("id:devtools-detach")).toBe(0);
  expect(app.count("id:devtools-disabled")).toBe(1);
  expect(app.texts()).toContain(t("web.devtools.status.disabled"));
});

test("regression: auto-refresh preserves tab state without remounting, timeline searches locally with limit 60, and devtools_visible pauses/resumes polling", async () => {
  setLocale("en");
  let seq = 18;
  const host = createDevToolsHost(
    { detached: false },
    {
      "debug.snapshot": (): DebugSnapshot => ({
        ...sampleSnapshot,
        overview: { ...sampleSnapshot.overview, latestSeq: seq },
        stateCache: { ...sampleSnapshot.stateCache, seq },
      }),
      "debug.timeline.list": (payload: unknown): DebugTimelinePage => {
        const q = (payload ?? {}) as DebugTimelineQuery;
        const filtered = sampleTimelineEvents.filter((ev) => q.lane === undefined || ev.lane === q.lane);
        return { events: filtered, latestId: 3, dropped: 0 };
      },
    },
  );

  const app = await open("../../ShellApp.story.tsx", {
    width: 1100,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    clock: { time: NOW },
    host: host.options,
  });
  const clock = app.clock;
  if (!clock) throw new Error("virtual clock required");

  const snapshotCalls = () => host.calls.filter((c) => c.op === "debug.snapshot").length;
  const timelineCalls = () => host.calls.filter((c) => c.op === "debug.timeline.list");

  await host.pumpUntil(app, () => app.count("id:devtools-overview") === 1);
  expect(snapshotCalls()).toBe(1);
  expect(app.texts()).toContain("seq 18");

  await app.press("id:devtools-tab-timeline");
  await host.pumpUntil(app, () => timelineCalls().length === 1 && app.count("id:timeline-row-2") === 1);
  expect((timelineCalls()[0]?.payload as DebugTimelineQuery | undefined)?.limit).toBe(60);

  await app.press("id:timeline-row-2");
  expect(app.count("id:timeline-detail-2")).toBe(1);

  const timelineCallsBeforeSearch = timelineCalls().length;
  await app.type("id:timeline-search", "bridge");
  expect(app.count("id:timeline-row-2")).toBe(1);
  expect(app.count("id:timeline-row-1")).toBe(0);
  expect(timelineCalls().length).toBe(timelineCallsBeforeSearch);

  seq = 19;
  await clock.fastForward(2_100);
  await host.pumpUntil(app, () => snapshotCalls() === 2 && app.texts().includes("seq 19"));
  expect(app.count("id:timeline-detail-2")).toBe(1);
  expect(app.count("id:timeline-row-1")).toBe(0);

  await app.press("id:devtools-tab-state");
  expect(app.count("id:devtools-state")).toBe(1);
  await app.press("id:state-slice-farm");
  expect(app.texts().some((s) => s.includes('"slice": "farm"') && s.includes('"globalSeq": 19'))).toBe(true);

  seq = 20;
  await clock.fastForward(2_100);
  await host.pumpUntil(app, () => snapshotCalls() === 3 && app.texts().includes("seq 20"));
  expect(app.texts().some((s) => s.includes('"slice": "farm"') && s.includes('"globalSeq": 20'))).toBe(true);

  const callsBeforeHide = snapshotCalls();
  await host.pushFrame(app, "devtools_visible", { visible: false });
  await clock.fastForward(6_500);
  await host.pump(app);
  expect(snapshotCalls()).toBe(callsBeforeHide);

  seq = 21;
  await host.pushFrame(app, "devtools_visible", { visible: true });
  await host.pumpUntil(app, () => snapshotCalls() === callsBeforeHide + 1 && app.texts().includes("seq 21"));
  expect(app.texts().some((s) => s.includes('"slice": "farm"') && s.includes('"globalSeq": 21'))).toBe(true);

  seq = 22;
  await clock.fastForward(2_100);
  await host.pumpUntil(app, () => snapshotCalls() === callsBeforeHide + 2 && app.texts().includes("seq 22"));
});

test("regression: timeline and trajectory tabs do not overlap duplicate in-flight fetches on refresh", async () => {
  setLocale("en");
  const host = createDevToolsHost(
    { detached: false },
    {
      "debug.snapshot": () => sampleSnapshot,
      "debug.timeline.list": (): DebugTimelinePage => ({ events: sampleTimelineEvents, latestId: 3, dropped: 0 }),
      "debug.trajectory.list": () => sampleTrajectories,
    },
    ["debug.timeline.list", "debug.trajectory.list"],
  );

  const app = await open("../../ShellApp.story.tsx", {
    width: 1100,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    clock: { time: NOW },
    host: host.options,
  });
  const clock = app.clock;
  if (!clock) throw new Error("virtual clock required");

  const countOp = (op: string) => host.calls.filter((c) => c.op === op).length;

  await host.pumpUntil(app, () => app.count("id:devtools-overview") === 1);

  await app.press("id:devtools-tab-timeline");
  await host.pumpUntil(app, () => countOp("debug.timeline.list") === 1);

  await clock.fastForward(2_100);
  await host.pumpUntil(app, () => countOp("debug.snapshot") === 2);
  expect(countOp("debug.timeline.list")).toBe(1);

  await host.releaseDeferred(app);
  await clock.fastForward(2_100);
  await host.pumpUntil(app, () => countOp("debug.snapshot") === 3 && countOp("debug.timeline.list") === 2);
  await host.releaseDeferred(app);

  await app.press("id:devtools-tab-trajectory");
  await host.pumpUntil(app, () => countOp("debug.trajectory.list") === 1);

  await clock.fastForward(2_100);
  await host.pumpUntil(app, () => countOp("debug.snapshot") === 4);
  expect(countOp("debug.trajectory.list")).toBe(1);

  await host.releaseDeferred(app);
  await host.pumpUntil(app, () => app.count("id:trajectory-item-sess-1") === 1);
});

test("DevTools Remote VDP discovers instances, attaches, drives remote shell/screenshot/UI probe/RPC/logs, and disconnects cleanly", async () => {
  setLocale("en");
  let remoteRoute = "/issues";
  let remoteDark = false;
  let remoteWidth = 1280;
  let remoteHeight = 800;
  let logPollCount = 0;

  const samplePngBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=";
  const discoveredInstances = [
    {
      protocolVersion: "1",
      pid: 4242,
      channel: "dev",
      appVersion: "0.9.0-dev",
      home: "/Users/test/.vibevalley-sandbox",
      port: 9222,
      httpUrl: "http://127.0.0.1:9222",
      wsUrl: "ws://127.0.0.1:9222/devtools",
      token: "secret-vdp-token",
      startedAt: NOW - 10_000,
    },
  ];

  const host = createDevToolsHost(
    { detached: false },
    {
      "debug.snapshot": () => sampleSnapshot,
      "host.vdpDiscover": () => discoveredInstances,
      "host.vdpCall": (payload: unknown) => {
        const req = payload as { wsUrl?: string; port?: number; token?: string; method: string; params?: Record<string, unknown> };
        switch (req.method) {
          case "Target.list":
            return {
              targets: [
                { id: "shell", kind: "shell", title: "Main Window", attached: true },
                { id: "view:vibevalley", kind: "view", title: "vibevalley", attached: false },
                { id: "webview:0", kind: "webview", title: "Prototype Preview", attached: false },
              ],
            };
          case "Shell.getState":
            return { route: remoteRoute, theme_dark: remoteDark, window: { width: remoteWidth, height: remoteHeight } };
          case "Page.getMetrics":
            return { width: remoteWidth, height: remoteHeight, scaleFactor: 2, themeDark: remoteDark, lastFrameMs: 3.4 };
          case "Shell.navigate":
            remoteRoute = typeof req.params?.route === "string" ? req.params.route : remoteRoute;
            return { ok: true, route: remoteRoute };
          case "Shell.setTheme":
            remoteDark = typeof req.params?.dark === "boolean" ? req.params.dark : !remoteDark;
            return { ok: true, dark: remoteDark };
          case "Shell.resize":
            remoteWidth = Number(req.params?.width ?? remoteWidth);
            remoteHeight = Number(req.params?.height ?? remoteHeight);
            return { ok: true, width: remoteWidth, height: remoteHeight };
          case "Page.captureScreenshot":
            return { mime: "image/png", data: samplePngBase64, width: 640, height: 400 };
          case "UI.query":
            return {
              view: "vibevalley",
              nodes: [
                {
                  testId: "place-library",
                  role: "link",
                  text: "Library",
                  bounds: { x: 8, y: 120, width: 64, height: 48 },
                  pressable: true,
                },
              ],
            };
          case "UI.getTree":
            return {
              view: "vibevalley",
              route: remoteRoute,
              nodes: [{ testId: "view:vibevalley", role: "root", children: [{ testId: "place-library", role: "link", text: "Library", pressable: true }] }],
            };
          case "UI.press":
            return { view: "vibevalley", testId: typeof req.params?.testId === "string" ? req.params.testId : "", pressed: true };
          case "Server.slice":
            return { slice: req.params?.name ?? "board", seq: 99 };
          case "Log.enable":
            return { ok: true };
          case "Log.disable":
            return { ok: true };
          case "Log.getEntries": {
            logPollCount += 1;
            const sinceId = Number(req.params?.sinceId ?? 0);
            if (sinceId === 0) {
              return {
                entries: [
                  {
                    id: 1,
                    event: {
                      method: "UI.console",
                      params: { view: "vibevalley", level: "warn", message: "Remote console notice", timestamp: NOW - 500 },
                    },
                  },
                ],
                latestId: 1,
              };
            }
            return {
              entries: [
                {
                  id: 2,
                  event: {
                    method: "Log.entry",
                    params: { level: "info", source: "shell", message: "Route switched cleanly", timestamp: NOW },
                  },
                },
              ],
              latestId: 2,
            };
          }
          default:
            return { bizCode: BizCode.RouteNotFound, message: `unknown VDP method ${req.method}` };
        }
      },
    },
  );

  const app = await open("../../ShellApp.story.tsx", {
    width: 1100,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    clock: { time: NOW },
    host: host.options,
  });
  const clock = app.clock;
  if (!clock) throw new Error("virtual clock required");

  await host.pumpUntil(app, () => app.count("id:devtools-overview") === 1);
  await app.press("id:devtools-tab-remote");
  await host.pumpUntil(app, () => app.count("id:vdp-instance-9222") === 1);

  expect(app.texts()).toContain(":9222");
  expect(app.texts()).toContain("pid 4242");
  expect(app.texts()).toContain("/Users/test/.vibevalley-sandbox");

  await app.press("id:vdp-attach-9222");
  await host.pumpUntil(app, () => app.count("id:vdp-attached-view") === 1);

  expect(app.count("id:devtools-vdp-badge")).toBe(1);
  expect(app.count("id:vdp-target-shell")).toBe(1);
  expect(app.count("id:vdp-target-view:vibevalley")).toBe(1);
  expect(app.texts()).toContain("/issues");
  expect(app.texts()).toContain("1280×800");

  await app.press("id:vdp-quick-route-library");
  await host.pumpUntil(app, () => app.texts().includes("/library"));
  expect(
    host.calls.some(
      (c) =>
        c.op === "host.vdpCall" &&
        (c.payload as { method?: string; params?: { route?: string }; token?: string }).method === "Shell.navigate" &&
        (c.payload as { params?: { route?: string } }).params?.route === "/library" &&
        (c.payload as { token?: string }).token === "secret-vdp-token",
    ),
  ).toBe(true);

  await app.press("id:vdp-toggle-theme");
  await host.pumpUntil(app, () => app.texts().includes(t("web.devtools.remote.themeDark")));

  await app.press("id:vdp-capture-shell");
  await host.pumpUntil(app, () => app.count("id:vdp-screenshot-img") === 1);
  expect(app.texts()).toContain("640×400");

  await app.type("id:vdp-ui-testid", "place-library");
  await app.press("id:vdp-ui-query-btn");
  await host.pumpUntil(app, () => app.count("id:vdp-ui-node-place-library") === 1);
  expect(app.texts()).toContain("8,120 64×48");

  await app.press("id:vdp-ui-press-place-library");
  await host.pumpUntil(app, () => app.count("id:vdp-feedback") === 1);
  expect(app.texts()).toContain(t("web.devtools.remote.pressedFeedback", { testId: "place-library" }));

  await app.press("id:vdp-ui-tree-btn");
  await host.pumpUntil(app, () => app.count("id:vdp-ui-tree-json") === 1);

  await app.type("id:vdp-rpc-method", "Server.slice");
  await app.type("id:vdp-rpc-params", '{"name":"board"}');
  await app.press("id:vdp-rpc-send");
  await host.pumpUntil(app, () => app.count("id:vdp-rpc-response") === 1);
  expect(app.texts().some((s) => s.includes('"seq": 99'))).toBe(true);

  await app.press("id:vdp-log-toggle");
  await host.pumpUntil(app, () => app.texts().includes("Remote console notice"));
  await clock.fastForward(2_100);
  await host.pumpUntil(app, () => logPollCount >= 2 && app.texts().includes("Route switched cleanly"));

  await app.press("id:vdp-disconnect");
  await host.pumpUntil(app, () => app.count("id:vdp-manual-form") === 1);
  expect(app.count("id:devtools-vdp-badge")).toBe(0);
});

test("DevTools Remote VDP stays accessible when local debug.snapshot is disabled and supports manual port/token connect", async () => {
  setLocale("en");
  const host = createDevToolsHost(
    { detached: false },
    {
      "debug.snapshot": { bizCode: BizCode.Forbidden, message: "DevTools are disabled on the server." },
      "host.vdpDiscover": () => [],
      "host.vdpCall": (payload: unknown) => {
        const req = payload as { port?: number; token?: string; method: string };
        if (req.token !== "manual-tok") {
          return { bizCode: BizCode.Forbidden, message: "Unauthorized" };
        }
        if (req.method === "Target.list") return { targets: [{ id: "shell", kind: "shell", title: "Remote Shell", attached: true }] };
        if (req.method === "Shell.getState") return { route: "/farm", theme_dark: true };
        if (req.method === "Page.getMetrics") return { width: 1024, height: 768, scaleFactor: 2, themeDark: true };
        return { ok: true };
      },
    },
  );

  const app = await open("../../ShellApp.story.tsx", {
    width: 1000,
    height: 700,
    colorScheme: "dark",
    platform: "macos",
    clock: { time: NOW },
    host: host.options,
  });
  await host.pumpUntil(app, () => app.count("id:devtools-disabled") === 1);

  await app.press("id:devtools-tab-remote");
  await host.pumpUntil(app, () => app.count("id:vdp-discover-empty") === 1);

  await app.type("id:vdp-manual-port", "9333");
  await app.type("id:vdp-manual-token", "manual-tok");
  await app.press("id:vdp-manual-connect");
  await host.pumpUntil(app, () => app.count("id:vdp-attached-view") === 1);

  expect(app.texts()).toContain("127.0.0.1:9333");
  expect(app.texts()).toContain("/farm");
  expect(app.count("id:vdp-target-shell")).toBe(1);
});

test("DevTools Canvas Inspector toggles mode, displays bounds/source, jumps to source, and clears highlight", async () => {
  setLocale("en");
  const host = createDevToolsHost(
    { detached: false },
    {
      "debug.snapshot": () => sampleSnapshot,
    },
  );

  const app = await open("../../ShellApp.story.tsx", {
    width: 1100,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    clock: { time: NOW },
    host: host.options,
  });
  await host.pumpUntil(app, () => app.count("id:devtools-overview") === 1);

  const acts = () =>
    app.host
      .posts()
      .filter((p) => p.name === "action")
      .map((p) => p.data);

  await app.press("id:devtools-inspect-toggle");
  expect(acts()).toContainEqual({ type: "devtools_inspector_mode", enabled: true });

  await host.pushFrame(app, "inspector", {
    inspecting: true,
    selection: {
      hit: true,
      surface: "workbench",
      testId: "place-issues",
      role: "button",
      source: "apps/mac/ui/app/Shell.tsx:88",
      bounds: { x: 12.4, y: 84.2, width: 140.1, height: 32.8 },
    },
  });
  await host.pump(app);

  expect(app.count("id:devtools-inspector-bar")).toBe(1);
  expect(app.texts()).toContain("place-issues");
  expect(app.texts()).toContain("12,84 140×33");
  expect(app.texts()).toContain("apps/mac/ui/app/Shell.tsx:88");

  await app.press("id:devtools-jump-source");
  expect(acts()).toContainEqual({
    type: "devtools_jump_source",
    path: "apps/mac/ui/app/Shell.tsx",
    line: 88,
  });

  await app.press("id:devtools-clear-highlight");
  expect(acts()).toContainEqual({ type: "devtools_highlight" });
});

test("DevTools supports Timeline <-> Trajectory bidirectional jump, nested subagent tree filtering, and one-click eval export", async () => {
  setLocale("en");
  const host = createDevToolsHost(
    { detached: false },
    {
      "debug.snapshot": () => ({
        ...sampleSnapshot,
        recentTimeline: [
          ...sampleTimelineEvents,
          {
            id: 4,
            time: NOW - 3400,
            lane: "bridge_rpc",
            kind: "tool.call",
            traceId: "01ARZ3NDEKTSV4RRFFQ69G5FA7",
            durationUs: 1200,
            summary: "Trace 777 correlated RPC",
            slow: false,
          },
        ],
      }),
      "debug.timeline.list": (): DebugTimelinePage => ({
        events: [
          ...sampleTimelineEvents,
          {
            id: 4,
            time: NOW - 3400,
            lane: "bridge_rpc",
            kind: "tool.call",
            traceId: "01ARZ3NDEKTSV4RRFFQ69G5FA7",
            durationUs: 1200,
            summary: "Trace 777 correlated RPC",
            slow: false,
          },
        ],
        latestId: 4,
        dropped: 0,
      }),
      "debug.trajectory.list": () => sampleTrajectories,
      "debug.trajectory.get": () => sampleTrajectoryDetail,
      "debug.trajectory.export": (payload: unknown) => {
        const req = payload as { id: string };
        return {
          dir: `/tmp/exports/${req.id}`,
          replaySpecPath: `/tmp/exports/${req.id}/replay.json`,
          conversationId: req.id,
          sourceKind: "durable_store",
          entriesExported: 6,
          tasksExported: 1,
          conversationsExported: 1,
          inspectCmd: `vibevalley-eval inspect --store /tmp/exports/${req.id}`,
          replayCmd: `vibevalley-eval replay --spec /tmp/exports/${req.id}/replay.json`,
        };
      },
    },
  );

  const app = await open("../../ShellApp.story.tsx", {
    width: 1180,
    height: 780,
    colorScheme: "light",
    platform: "macos",
    clock: { time: NOW },
    host: host.options,
  });
  await host.pumpUntil(app, () => app.count("id:devtools-overview") === 1);

  // 1. Timeline -> Trajectory jump via traceId 777.
  await app.press("id:devtools-tab-timeline");
  await host.pumpUntil(app, () => app.count("id:timeline-row-4") === 1);
  await app.press("id:timeline-row-4");
  expect(app.count("id:timeline-jump-trajectory-4")).toBe(1);

  await app.press("id:timeline-jump-trajectory-4");
  await host.pumpUntil(app, () => app.count("id:trajectory-raw-payload-1-10") === 1);
  expect(app.count("id:devtools-trajectory")).toBe(1);

  // 2. Nested subagent tree & filtering + clear.
  expect(app.count("id:trajectory-subagent-tree")).toBe(1);
  expect(app.count("id:trajectory-subagent-node-root")).toBe(1);
  expect(app.count("id:trajectory-subagent-node-root/worker-a")).toBe(1);
  expect(app.count("id:trajectory-subagent-node-root/worker-a/sub-leaf")).toBe(1);
  await app.press("id:trajectory-subagent-node-root/worker-a");
  expect(app.count("id:trajectory-subagent-clear")).toBe(1);
  await app.press("id:trajectory-subagent-clear");
  expect(app.count("id:trajectory-subagent-clear")).toBe(0);

  // 3. One-click trajectory eval bundle export.
  await app.press("id:trajectory-export");
  await host.pumpUntil(app, () => app.count("id:trajectory-export-result") === 1);
  expect(host.calls.some((c) => c.op === "debug.trajectory.export")).toBe(true);
  expect(app.texts().some((s) => s.includes("vibevalley-eval inspect --store /tmp/exports/sess-1"))).toBe(true);
  await app.press("id:trajectory-export-copy-replay");
  expect(app.clipboard()).toBe("vibevalley-eval replay --spec /tmp/exports/sess-1/replay.json");

  // 4. Trajectory -> Timeline jump back via traceId 777.
  await app.press("id:trajectory-raw-jump-1-10");
  await host.pumpUntil(app, () => app.count("id:timeline-detail-4") === 1);
  expect(app.count("id:devtools-timeline")).toBe(1);
});

test("DevTools StateCacheTab renders live Loro frontiers, version vectors, and EphemeralStore presence", async () => {
  setLocale("en");
  const host = createDevToolsHost(
    { detached: false },
    {
      "debug.snapshot": (): DebugSnapshot => ({
        ...sampleSnapshot,
        stateCache: {
          ...sampleSnapshot.stateCache,
          collab: [
            {
              noteId: "note-doc-1",
              title: "Architecture Spec",
              noteType: "doc",
              seq: 42,
              snapshotBytes: 1024,
              frontiers: "1@1234",
              frontierIds: [{ peerId: "1234", counter: 1 }],
              versionVector: "1234:2",
              vvEntries: [{ peerId: "1234", counter: 2 }],
              ephemeralTtlMs: 30_000,
              presenceCount: 1,
              presence: [
                {
                  id: "peer-alice",
                  name: "Alice",
                  kind: "human",
                  nodeId: "block-3",
                  path: "sections/0",
                  offset: 4,
                  endOffset: 12,
                  updatedAt: NOW - 200,
                },
              ],
              updatedAt: NOW - 100,
            },
          ],
        },
      }),
    },
  );

  const app = await open("../../ShellApp.story.tsx", {
    width: 1100,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    clock: { time: NOW },
    host: host.options,
  });
  await host.pumpUntil(app, () => app.count("id:devtools-overview") === 1);

  await app.press("id:devtools-tab-state");
  expect(app.count("id:state-collab-section")).toBe(1);
  expect(app.count("id:state-collab-note-doc-1")).toBe(1);
  expect(app.texts()).toContain("Architecture Spec");
  expect(app.texts().some((s) => s.includes("1234:1"))).toBe(true);
  expect(app.texts().some((s) => s.includes("1234=2"))).toBe(true);
  expect(app.count("id:state-collab-peer-peer-alice")).toBe(1);
  expect(app.texts()).toContain("Alice");
  await app.press("id:state-collab-copy-frontiers");
  expect(app.clipboard()).toBe("1@1234");
});

test("DevTools displays UI responsiveness / hitch monitor in topbar and OverviewTab", async () => {
  setLocale("en");
  const host = createDevToolsHost(
    { detached: false },
    {
      "debug.snapshot": (): DebugSnapshot => ({
        ...sampleSnapshot,
        responsiveness: {
          status: "stalled",
          activeRoute: "/video",
          hitchCount50ms: 4,
          severeFreezeCount200ms: 3,
          inputToPaint: { count: 8, meanMs: 14.5, p50Ms: 9.2, p95Ms: 64.1, p99Ms: 64.1, maxMs: 64.1 },
          heartbeatStalls: { count: 3, meanMs: 245.0, p50Ms: 220.0, p95Ms: 310.0, p99Ms: 310.0, maxMs: 310.0 },
          slowHostOps: { count: 1, meanMs: 24.0, p50Ms: 24.0, p95Ms: 24.0, p99Ms: 24.0, maxMs: 24.0 },
          recentOffenders: [
            { seq: 1, kind: "sync_host_op", label: "host.videoScan", ms: 24.0, route: "/video", atMs: 1200, severe: false },
            { seq: 2, kind: "main_thread_heartbeat", label: "heartbeat_stall", ms: 310.0, route: "/video", atMs: 1850, severe: true },
          ],
        },
      }),
    },
  );

  const app = await open("../../ShellApp.story.tsx", {
    width: 1100,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    clock: { time: NOW },
    host: host.options,
  });
  await host.pumpUntil(app, () => app.count("id:devtools-overview") === 1);

  expect(app.count("id:devtools-perf-badge")).toBe(1);
  expect(app.count("id:devtools-perf-section")).toBe(1);
  expect(app.texts()).toContain("Stalls 3");
  expect(app.texts().some((s) => s.includes("host.videoScan"))).toBe(true);
  expect(app.texts().some((s) => s.includes("310ms"))).toBe(true);

  // Switch away to routes tab, then click the topbar responsiveness badge to jump back to Overview.
  await app.press("id:devtools-tab-routes");
  await host.pumpUntil(app, () => app.count("id:devtools-routes") === 1);
  await app.press("id:devtools-perf-badge");
  await host.pumpUntil(app, () => app.count("id:devtools-overview") === 1);
});
