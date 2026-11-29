import "./polyfill";
import { host, type ViewRef } from "nsh";
import { afterEach, describe, expect, open, test } from "nsh/test";

import { appHistory } from "./router";
import { createVdpPerfTracker, installVdpProbe, isVdpEnabled, registerVdpNode, type VdpPerfClock, type VdpPerfReport } from "./vdpProbe";

const origParams = Object.getOwnPropertyDescriptor(host, "params");
const origAvailable = Object.getOwnPropertyDescriptor(host, "available");
const origOn = Object.getOwnPropertyDescriptor(host, "on");
const origPost = Object.getOwnPropertyDescriptor(host, "post");

const NOW = 1_764_000_000_000;

interface VdpUiResMsg {
  readonly type: "vdp_ui_res";
  readonly reqId: string;
  readonly result?: unknown;
  readonly error?: { readonly code: number; readonly message: string };
}

interface VdpUiLogMsg {
  readonly type: "vdp_ui_log";
  readonly view: string;
  readonly level: string;
  readonly message: string;
  readonly time: number;
}

function createFakeHost(params: Record<string, unknown>) {
  const listeners = new Map<string, Set<(payload: unknown) => void>>();
  const posts: { name: string; data: unknown }[] = [];

  Object.defineProperty(host, "params", { configurable: true, enumerable: true, writable: true, value: params });
  Object.defineProperty(host, "available", { configurable: true, enumerable: true, writable: true, value: () => true });
  Object.defineProperty(host, "on", {
    configurable: true,
    enumerable: true,
    writable: true,
    value: (event: string, listener: (payload: unknown) => void) => {
      let set = listeners.get(event);
      if (!set) {
        set = new Set();
        listeners.set(event, set);
      }
      set.add(listener);
      return () => {
        set?.delete(listener);
      };
    },
  });
  Object.defineProperty(host, "post", {
    configurable: true,
    enumerable: true,
    writable: true,
    value: (name: string, data: unknown) => {
      posts.push({ name, data });
    },
  });

  const drainMicrotasks = async (rounds = 8) => {
    for (let i = 0; i < rounds; i++) {
      await Promise.resolve();
    }
  };

  const emit = async (event: string, payload: unknown) => {
    await drainMicrotasks(2);
    const set = listeners.get(event);
    if (!set) return;
    for (const fn of [...set]) fn(payload);
    await drainMicrotasks(10);
  };

  const responses = (): VdpUiResMsg[] =>
    posts
      .filter((p) => p.name === "action" && typeof p.data === "object" && p.data !== null && (p.data as { type?: unknown }).type === "vdp_ui_res")
      .map((p) => p.data as VdpUiResMsg);

  const logs = (): VdpUiLogMsg[] =>
    posts
      .filter((p) => p.name === "action" && typeof p.data === "object" && p.data !== null && (p.data as { type?: unknown }).type === "vdp_ui_log")
      .map((p) => p.data as VdpUiLogMsg);

  return { listeners, posts, emit, drainMicrotasks, responses, logs };
}

let activeDispose: (() => void) | undefined;

/** A hand-driven clock: `block` stalls the thread, `advance` runs timers as they come due, `frame` delivers one display frame. */
function createManualPerfClock() {
  let now = 0;
  let nextId = 1;
  const timers = new Map<number, { at: number; fn: () => void }>();
  const frames = new Map<number, () => void>();
  const microtasks: (() => void)[] = [];

  const flushMicrotasks = () => {
    while (microtasks.length > 0) microtasks.shift()?.();
  };
  const runDue = () => {
    flushMicrotasks();
    for (;;) {
      let dueId: number | undefined;
      let dueAt = Number.POSITIVE_INFINITY;
      for (const [id, timer] of timers) {
        if (timer.at <= now && timer.at < dueAt) {
          dueId = id;
          dueAt = timer.at;
        }
      }
      if (dueId === undefined) return;
      const timer = timers.get(dueId);
      timers.delete(dueId);
      timer?.fn();
      flushMicrotasks();
    }
  };

  const clock: VdpPerfClock = {
    now: () => now,
    wallNow: () => NOW + now,
    setTimeout: (fn, ms) => {
      const id = nextId++;
      timers.set(id, { at: now + ms, fn });
      return id;
    },
    clearTimeout: (id) => void timers.delete(id),
    queueMicrotask: (fn) => void microtasks.push(fn),
    requestFrame: (fn) => {
      const id = nextId++;
      frames.set(id, fn);
      return id;
    },
    cancelFrame: (id) => void frames.delete(id),
  };

  return {
    clock,
    /** Moves time forward one millisecond at a time, running timers when they come due. */
    advance(ms: number) {
      for (let i = 0; i < ms; i++) {
        now += 1;
        runDue();
      }
    },
    /** Holds the thread: time moves, nothing runs until the next `advance`. */
    block(ms: number) {
      now += ms;
    },
    runDue,
    frame() {
      const pending = [...frames.values()];
      frames.clear();
      for (const fn of pending) fn();
      flushMicrotasks();
    },
    pendingTimers: () => timers.size,
  };
}

describe("infra/vdpProbe perf tracker", () => {
  test("measures view commit to the macrotask after the flush and the first frame after it", () => {
    const manual = createManualPerfClock();
    const tracker = createVdpPerfTracker({ clock: manual.clock, initialRoute: "/agents" });

    tracker.routeChanged("/issues");
    manual.block(30);
    manual.runDue();
    expect(tracker.report().viewCommits).toHaveLength(0);
    manual.block(8);
    manual.frame();

    const report = tracker.report();
    expect(report.viewCommits).toEqual([{ seq: 1, route: "/issues", fromRoute: "/agents", at: NOW, viewCommitMs: 30, firstFrameMs: 38 }]);
    expect(report.seq).toBe(1);
    tracker.dispose();
  });

  test("coalesces a redirect into one switch and keeps samples without a frame after the guard", () => {
    const manual = createManualPerfClock();
    const tracker = createVdpPerfTracker({ clock: manual.clock, initialRoute: "/" });

    tracker.routeChanged("/settings");
    tracker.routeChanged("/settings/models");
    tracker.routeChanged("/settings/models");
    manual.block(12);
    manual.runDue();
    manual.advance(1_000);

    const commits = tracker.report().viewCommits;
    expect(commits).toHaveLength(1);
    expect(commits[0]).toMatchObject({ route: "/settings/models", fromRoute: "/", viewCommitMs: 12 });
    expect(commits[0]?.firstFrameMs).toBeUndefined();
    tracker.dispose();
  });

  test("records heartbeats late by more than 50ms as long tasks with the route and caps the ring buffers", () => {
    const manual = createManualPerfClock();
    const tracker = createVdpPerfTracker({ clock: manual.clock, initialRoute: "/chat", capacity: 3 });

    manual.advance(100);
    expect(tracker.report().longTasks).toHaveLength(0);

    manual.block(40);
    manual.advance(20);
    expect(tracker.report().longTasks).toHaveLength(0);

    manual.block(120);
    manual.runDue();
    const first = tracker.report().longTasks;
    expect(first).toHaveLength(1);
    expect(first[0]?.route).toBe("/chat");
    expect(first[0]?.durationMs).toBeGreaterThan(50);
    expect(first[0]?.durationMs).toBeLessThanOrEqual(120);

    for (const route of ["/a", "/b", "/c", "/d"]) {
      tracker.routeChanged(route);
      manual.block(80);
      manual.runDue();
      manual.frame();
    }
    const report = tracker.report();
    expect(report.viewCommits.map((c) => c.route)).toEqual(["/b", "/c", "/d"]);
    expect(report.longTasks).toHaveLength(3);
    expect(report.longTasks.map((t) => t.route)).toEqual(["/b", "/c", "/d"]);
    const seqs = [...report.viewCommits, ...report.longTasks].map((s) => s.seq);
    expect(new Set(seqs).size).toBe(seqs.length);
    expect(report.seq).toBe(Math.max(...seqs));
    expect(report.heartbeatMs).toBe(16);
    expect(report.longTaskThresholdMs).toBe(50);

    tracker.dispose();
    expect(manual.pendingTimers()).toBe(0);
  });

  test("UI.getTree on the routed view carries perf after a history change; other views carry none", async () => {
    const manual = createManualPerfClock();
    const fake = createFakeHost({ view: "vibevalley", vdpEnabled: true });
    activeDispose = installVdpProbe({ perfClock: manual.clock });
    await fake.drainMicrotasks();

    const from = appHistory.read().pathname;
    const target = from === "/vdp-perf-a" ? "/vdp-perf-b" : "/vdp-perf-a";
    appHistory.navigate(target);
    manual.block(25);
    manual.runDue();
    manual.frame();

    await fake.emit("vdp_ui_req", { type: "vdp_ui_req", reqId: "perf-1", method: "UI.getTree", params: { maxDepth: 0 } });
    const res = fake.responses().find((r) => r.reqId === "perf-1");
    const data = res?.result as { nodes: { children?: unknown }[]; perf?: VdpPerfReport };
    expect(data.nodes[0]?.children).toBeUndefined();
    expect(data.perf?.viewCommits).toHaveLength(1);
    expect(data.perf?.viewCommits[0]).toMatchObject({ route: target, fromRoute: from, viewCommitMs: 25 });
    expect(data.perf?.longTasks).toEqual([]);

    activeDispose();
    activeDispose = undefined;
    expect(manual.pendingTimers()).toBe(0);

    const devtools = createFakeHost({ view: "devtools", vdpEnabled: true });
    activeDispose = installVdpProbe({ perfClock: manual.clock });
    await devtools.drainMicrotasks();
    expect(manual.pendingTimers()).toBe(0);
    await devtools.emit("vdp_ui_req", { type: "vdp_ui_req", reqId: "perf-2", method: "UI.getTree", params: {} });
    const devtoolsResult = devtools.responses().find((r) => r.reqId === "perf-2")?.result as { perf?: unknown } | undefined;
    expect(devtoolsResult?.perf).toBeUndefined();
  });
});

afterEach(() => {
  activeDispose?.();
  activeDispose = undefined;
  if (origParams) Object.defineProperty(host, "params", origParams);
  if (origAvailable) Object.defineProperty(host, "available", origAvailable);
  if (origOn) Object.defineProperty(host, "on", origOn);
  if (origPost) Object.defineProperty(host, "post", origPost);
});

describe("infra/vdpProbe", () => {
  test("stays completely inert with zero listeners when vdpEnabled is not set", async () => {
    const fake = createFakeHost({ view: "vibevalley" });
    activeDispose = installVdpProbe();
    await fake.drainMicrotasks();

    expect(isVdpEnabled()).toBe(false);
    expect(fake.listeners.size).toBe(0);

    const unregister = registerVdpNode({ testId: "ignored-node", role: "button", onPress: () => {} });
    unregister();

    await fake.emit("vdp_ui_req", { type: "vdp_ui_req", reqId: "r-0", method: "UI.query", params: {} });
    expect(fake.responses()).toHaveLength(0);
  });

  test("answers UI.getTree, UI.query (with bounds), and UI.press cleanly when enabled", async () => {
    const fake = createFakeHost({ view: "vibevalley", vdpEnabled: true });
    activeDispose = installVdpProbe();
    await fake.drainMicrotasks();

    expect(isVdpEnabled()).toBe(true);
    let pressedCount = 0;

    const fakeRef = {
      measure: async () => ({ bounds: { origin: { x: 0, y: 0 }, size: { width: 64, height: 48 } }, pagePosition: { x: 8, y: 120 } }),
    } as unknown as ViewRef;

    const offPage = registerVdpNode({
      testId: "workbench-page",
      role: "main",
      route: "/issues",
      source: "apps/mac/ui/app/Workbench.tsx",
    });
    const offPlace = registerVdpNode({
      testId: "place-library",
      role: "link",
      text: "Library",
      route: "/library",
      source: "apps/mac/ui/app/Shell.tsx",
      parentId: "workbench-page",
      getRef: () => fakeRef,
      onPress: () => {
        pressedCount += 1;
      },
    });

    await fake.emit("vdp_ui_req", { type: "vdp_ui_req", reqId: "tree-1", method: "UI.getTree", params: { maxDepth: 4 } });
    const treeRes = fake.responses().find((r) => r.reqId === "tree-1");
    expect(treeRes?.error).toBeUndefined();
    const treeData = treeRes?.result as {
      view: string;
      nodes: { testId: string; source?: string; children?: { testId: string; source?: string; children?: { testId: string; source?: string }[] }[] }[];
    };
    expect(treeData.view).toBe("vibevalley");
    expect(treeData.nodes[0]?.testId).toBe("view:vibevalley");
    const pageNode = treeData.nodes[0]?.children?.find((c) => c.testId === "workbench-page");
    expect(pageNode?.source).toBe("apps/mac/ui/app/Workbench.tsx");
    expect(pageNode?.children?.map((c) => c.testId)).toContain("place-library");
    expect(pageNode?.children?.find((c) => c.testId === "place-library")?.source).toBe("apps/mac/ui/app/Shell.tsx");

    await fake.emit("vdp_ui_req", { type: "vdp_ui_req", reqId: "q-1", method: "UI.query", params: { text: "lib" } });
    const queryRes = fake.responses().find((r) => r.reqId === "q-1");
    const queryData = queryRes?.result as {
      count: number;
      nodes: { testId: string; source?: string; bounds?: { x: number; y: number; width: number; height: number } }[];
    };
    expect(queryData.count).toBe(1);
    expect(queryData.nodes[0]?.testId).toBe("place-library");
    expect(queryData.nodes[0]?.source).toBe("apps/mac/ui/app/Shell.tsx");
    expect(queryData.nodes[0]?.bounds).toEqual({ x: 8, y: 120, width: 64, height: 48 });

    await fake.emit("vdp_ui_req", { type: "vdp_ui_req", reqId: "p-1", method: "UI.press", params: { testId: "place-library" } });
    const pressRes = fake.responses().find((r) => r.reqId === "p-1");
    expect(pressRes?.error).toBeUndefined();
    expect(pressRes?.result).toMatchObject({ pressed: true, testId: "place-library", bounds: { x: 8, y: 120, width: 64, height: 48 } });
    expect(pressedCount).toBe(1);

    await fake.emit("vdp_ui_req", { type: "vdp_ui_req", reqId: "p-missing", method: "UI.press", params: { testId: "does-not-exist" } });
    const missingRes = fake.responses().find((r) => r.reqId === "p-missing");
    expect(missingRes?.error?.code).toBe(-32000);

    await fake.emit("vdp_ui_req", { type: "vdp_ui_req", reqId: "p-nonpress", method: "UI.press", params: { testId: "workbench-page" } });
    const nonPressRes = fake.responses().find((r) => r.reqId === "p-nonpress");
    expect(nonPressRes?.error?.code).toBe(-32000);

    offPlace();
    offPage();
  });

  test("UI.waitFor resolves immediately when present and times out cleanly under virtual clock", async () => {
    const app = await open("../ShellApp.story.tsx", {
      width: 960,
      height: 640,
      colorScheme: "light",
      platform: "macos",
      clock: { time: NOW },
      host: { params: { view: "devtools", locale: "en", vdpEnabled: true }, handlers: { action: null, ready: null } },
    });
    const clock = app.clock;
    if (!clock) throw new Error("virtual clock required");

    const responses = () =>
      app.host
        .posts()
        .filter((p) => p.name === "action" && typeof p.data === "object" && p.data !== null && (p.data as { type?: unknown }).type === "vdp_ui_res")
        .map((p) => p.data as VdpUiResMsg);

    await app.host.send("vdp_ui_req", { type: "vdp_ui_req", reqId: "w-root", method: "UI.waitFor", params: { testId: "view:devtools", timeoutMs: 1_000 } });
    await app.waitUntil(() => responses().some((r) => r.reqId === "w-root"));
    const rootRes = responses().find((r) => r.reqId === "w-root");
    expect(rootRes?.error).toBeUndefined();
    expect(rootRes?.result).toMatchObject({ matched: true, view: "devtools" });

    await app.host.send("vdp_ui_req", { type: "vdp_ui_req", reqId: "w-timeout", method: "UI.waitFor", params: { testId: "never-arrives", timeoutMs: 120 } });
    await clock.fastForward(200);
    await app.waitUntil(() => responses().some((r) => r.reqId === "w-timeout"));
    const timeoutRes = responses().find((r) => r.reqId === "w-timeout");
    expect(timeoutRes?.error?.code).toBe(-32001);
  });

  test("vdp_ui_config toggles opt-in console forwarding and restores console when disabled", async () => {
    const fake = createFakeHost({ view: "devtools", vdpEnabled: true });
    const origWarn = console.warn;
    activeDispose = installVdpProbe();
    await fake.drainMicrotasks();

    expect(console.warn === origWarn).toBe(true);

    await fake.emit("vdp_ui_config", { type: "vdp_ui_config", logEnabled: true });
    expect(console.warn === origWarn).toBe(false);
    console.warn("vdp probe warning", { code: 7 });
    expect(fake.logs().some((entry) => entry.level === "warn" && entry.view === "devtools" && entry.message.includes("vdp probe warning"))).toBe(true);

    await fake.emit("vdp_ui_config", { type: "vdp_ui_config", logEnabled: false });
    expect(console.warn === origWarn).toBe(true);
  });
});
