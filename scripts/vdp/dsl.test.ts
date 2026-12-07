import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { describe, expect, it } from "vite-plus/test";
import { type z } from "zod";

import { NoteId } from "@vibevalley/protocol/schema";
import {
  type VdpDriver,
  defineScenario,
  renderScenarioGalleryHtml,
  runScenarios,
  type VdpRpcTransport,
  type VdpScenarioContext,
  writeScenarioArtifacts,
} from "@vibevalley/vdp";

import { parseVdpRunArgs, resolveRequestedScenarios, summarizeRunMemory } from "./run.ts";
import { listScenarios, SCENARIOS } from "./scenarios/index.ts";
import { createLeaksScenario } from "./scenarios/leaks.ts";
import { createRouteSwitchScenario } from "./scenarios/route-switch.ts";

interface RecordedRpcCall {
  readonly method: string;
  readonly params: Record<string, unknown>;
}

function createFakeHarness(
  outDir: string,
  options?: { readonly shellErrors?: readonly string[] },
): {
  readonly transport: VdpRpcTransport;
  readonly driver: VdpDriver;
  readonly rpcCalls: RecordedRpcCall[];
} {
  const rpcCalls: RecordedRpcCall[] = [];
  let route = "/";
  let dark = false;

  const transport: VdpRpcTransport = {
    async call(method, params = {}) {
      rpcCalls.push({ method, params });
      if (method === "Server.invoke") {
        const rpcMethod = typeof params.method === "string" ? params.method : "";
        if (rpcMethod === "note.create") {
          return {
            bizCode: 0,
            message: "ok",
            data: {
              id: "n_created",
              title: "Demo",
              noteType: "doc",
              sortOrder: 0,
              inTree: false,
              by: "user:self",
              byName: "User",
              version: 1,
              seq: 0,
              versions: [],
              at: 0,
              updated: 0,
            },
          };
        }
        if (rpcMethod === "note.get") {
          return { bizCode: 4001, message: "invalid payload" };
        }
        return { bizCode: 0, message: "ok", data: {} };
      }
      return { ok: true };
    },
    async callDecoded<T>(method: string, params: Record<string, unknown>, schema: z.ZodType<T>): Promise<T> {
      const val = await transport.call(method, params);
      return schema.parse(val);
    },
  };

  const driver: VdpDriver = {
    async navigate(next) {
      route = next;
    },
    async resize() {},
    async setTheme(theme) {
      dark = theme === "dark";
    },
    async getState() {
      return {
        loaded: true,
        load_error: null,
        route,
        theme_dark: dark,
        workbench: { ready: true, errors: [...(options?.shellErrors ?? [])] },
      };
    },
    async getMetrics() {
      return { width: 1440, height: 900, scaleFactor: 2, themeDark: dark, lastFrameMs: 4.2 };
    },
    async uiQuery(query) {
      if (query.testId === "box-with-bounds") {
        return {
          view: "workbench",
          route,
          count: 1,
          nodes: [{ testId: "box-with-bounds", role: "button", bounds: { x: 100, y: 200, width: 80, height: 40 } }],
        };
      }
      if (query.testId === "box-no-bounds") {
        return {
          view: "workbench",
          route,
          count: 1,
          nodes: [{ testId: "box-no-bounds", role: "button" }],
        };
      }
      if (query.testId === "route:current") {
        return {
          view: "workbench",
          route,
          count: 1,
          nodes: [{ testId: "route:current", role: "route", text: route, route }],
        };
      }
      return { view: "workbench", route, count: 0, nodes: [] };
    },
    async uiPress() {
      return { pressed: true };
    },
    async uiWaitFor(wait) {
      return { found: true, node: { testId: wait.testId ?? "ok", role: "region" } };
    },
    async uiGetTree() {
      return { view: "workbench", route, nodes: [{ testId: "root", children: [{ testId: "leaf" }] }] };
    },
    async captureScreenshot(outPath) {
      writeFileSync(outPath, new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10]));
      return { path: outPath, mime: "image/png", width: 1440, height: 900, bytes: 8 };
    },
    async settle() {},
  };

  expect(outDir.length).toBeGreaterThan(0);
  return { transport, driver, rpcCalls };
}

describe("vdp TS embedded DSL", () => {
  it("unwraps Server.invoke envelopes, resolves clickTestId centers, and records shots", async () => {
    const outDir = mkdtempSync(join(tmpdir(), "vv-vdp-dsl-test-"));
    try {
      const { transport, driver, rpcCalls } = createFakeHarness(outDir);
      const scenario = defineScenario({
        id: "demo",
        description: "Demo scenario",
        async run(v: VdpScenarioContext) {
          const created = await v.rpc("note.create", { title: "Demo", noteType: "doc" });
          expect(created.id).toBe("n_created");

          const clicked = await v.clickTestId("box-with-bounds", { offsetX: 5, offsetY: -4 });
          expect(clicked).toEqual({
            x: 145,
            y: 216,
            bounds: { x: 100, y: 200, width: 80, height: 40 },
          });

          await expect(v.clickTestId("box-no-bounds")).rejects.toThrow(/none with bounds/u);
          await expect(v.rpc("note.get", { id: NoteId.parse("missing") })).rejects.toThrow(/bizCode=4001/u);

          await v.forThemes(["light", "dark"], async (theme) => {
            await v.nav(`/notes/${created.id}`);
            expect(await v.waitRoute(`/notes/${created.id}`)).toBe(`/notes/${created.id}`);
            await v.wait("note-block-doc-view");
            await v.assertPresent("box-with-bounds", 1);
            await v.assertClean(`clean-${theme}`);
            await v.shot(`doc_${theme}`, { label: `Doc (${theme})`, settleMs: 0 });
          });
        },
      });

      const manifest = await runScenarios([scenario], {
        transport,
        driver,
        outDir,
        mode: "sandbox",
        themes: ["light", "dark"],
        viewport: { width: 1440, height: 900 },
      });

      expect(manifest.summary.allPassed).toBe(true);
      expect(manifest.summary.totalShots).toBe(2);
      expect(manifest.summary.totalChecks).toBe(4);
      expect(rpcCalls.some((c) => c.method === "Input.dispatchMouse" && c.params.x === 145 && c.params.y === 216)).toBe(true);

      const { manifestPath, htmlPath } = writeScenarioArtifacts(outDir, manifest);
      const html = renderScenarioGalleryHtml(manifest);
      expect(html).toContain("doc_light.png");
      expect(html).toContain("doc_dark.png");
      expect(readFileSync(manifestPath, "utf8")).toContain('"allPassed": true');
      expect(readFileSync(htmlPath, "utf8")).toContain("VibeValley VDP Scenario Report");
    } finally {
      rmSync(outDir, { recursive: true, force: true });
    }
  });

  it("marks scenarios failed when shell errors are present", async () => {
    const outDir = mkdtempSync(join(tmpdir(), "vv-vdp-dsl-err-"));
    try {
      const { transport, driver } = createFakeHarness(outDir, { shellErrors: ["workbench: uncaught error"] });
      const scenario = defineScenario({
        id: "broken",
        description: "Detects shell error",
        async run(v) {
          await v.assertClean("broken-check");
        },
      });
      const manifest = await runScenarios([scenario], {
        transport,
        driver,
        outDir,
        mode: "attached",
        themes: ["light"],
        viewport: { width: 1280, height: 800 },
      });
      expect(manifest.summary.allPassed).toBe(false);
      expect(manifest.scenarios[0]?.passed).toBe(false);
      expect(manifest.scenarios[0]?.error).toContain("uncaught error");
    } finally {
      rmSync(outDir, { recursive: true, force: true });
    }
  });

  it("parses run CLI flags including --ui-only, --skip-build, --themes, and --attach", () => {
    const uiOnly = parseVdpRunArgs(["note", "--ui-only", "--themes", "dark", "--width=1280", "--height=720", "--out", "/tmp/x"], "/repo");
    expect(uiOnly.scenarioIds).toEqual(["note"]);
    expect(uiOnly.buildMode).toBe("ui-only");
    expect(uiOnly.themes).toEqual(["dark"]);
    expect(uiOnly.width).toBe(1280);
    expect(uiOnly.height).toBe(720);
    expect(uiOnly.outDir).toBe("/tmp/x");

    const attached = parseVdpRunArgs(["all", "--attach", "/tmp/sandbox", "--skip-build", "--list"], "/repo");
    expect(attached.scenarioIds).toEqual(["all"]);
    expect(attached.buildMode).toBe("skip-build");
    expect(attached.attach).toBe("/tmp/sandbox");
    expect(attached.list).toBe(true);

    const withBin = parseVdpRunArgs(["perf-baseline", "--bin", "./target/alpha/vibevalley-mac"], "/repo");
    expect(withBin.binPath).toBe("/repo/target/alpha/vibevalley-mac");
    expect(withBin.buildMode).toBe("skip-build");

    const ids = listScenarios().map((s) => s.id);
    expect(ids).toEqual([
      "note",
      "doc-editor",
      "doc-interaction",
      "doc-tree",
      "base-interaction",
      "dismiss-layers",
      "issues",
      "issue-activity",
      "acceptance",
      "chat",
      "chat-session",
      "code",
      "library",
      "dashboard",
      "settings",
      "video",
      "agent-play",
      "leaks",
      "perf-baseline",
      "route-switch",
      "whiteboard-collab",
      "whiteboard-interaction",
      "whiteboard-meeting",
    ]);
    for (const id of ids) {
      expect(SCENARIOS[id]?.id).toBe(id);
    }
  });

  it("parses the memory flags and rejects a non-positive leak threshold", () => {
    const defaults = parseVdpRunArgs(["leaks"], "/repo");
    expect(defaults.leakThresholdMB).toBe(2);
    expect(defaults.memoryTrace).toBe(false);

    const tuned = parseVdpRunArgs(["leaks", "--leak-threshold", "0.5", "--memory-trace", "--memory-budget=700"], "/repo");
    expect(tuned.leakThresholdMB).toBe(0.5);
    expect(tuned.memoryTrace).toBe(true);
    expect(tuned.memoryBudgetMB).toBe(700);
    expect(parseVdpRunArgs(["leaks", "--leak-threshold=3"], "/repo").leakThresholdMB).toBe(3);

    expect(() => parseVdpRunArgs(["leaks", "--leak-threshold", "0"], "/repo")).toThrow(/positive number of MB/u);
    expect(() => parseVdpRunArgs(["leaks", "--leak-threshold"], "/repo")).toThrow(/positive number of MB/u);
  });

  it("keeps measurement-only scenarios (leaks, perf-baseline, route-switch) out of `all` and runs them when named", () => {
    expect(resolveRequestedScenarios(["all"]).map((s) => s.id)).toEqual(
      listScenarios()
        .map((s) => s.id)
        .filter((id) => id !== "leaks" && id !== "perf-baseline" && id !== "route-switch"),
    );
    expect(resolveRequestedScenarios(["chat", "leaks", "perf-baseline", "route-switch"]).map((s) => s.id)).toEqual([
      "chat",
      "leaks",
      "perf-baseline",
      "route-switch",
    ]);
    expect(() => resolveRequestedScenarios(["nope"])).toThrow(/unknown VDP scenario "nope"/u);
  });
});

describe("scenario memory", () => {
  const runOpts = { mode: "sandbox", themes: ["light"], viewport: { width: 1440, height: 900 } } as const;

  it("records each scenario's start/end/delta footprint & heap and, with tracing on, one sample per DSL step", async () => {
    const outDir = mkdtempSync(join(tmpdir(), "vv-vdp-mem-"));
    try {
      const { transport, driver } = createFakeHarness(outDir);
      let footprintMB = 300;
      let heapMB = 100;
      let gpuMB = 90;
      const memory = () => ({ footprintMB: (footprintMB += 10.4), heapMB: (heapMB += 4), gpuMB: (gpuMB += 6) });
      const scenario = (id: string) =>
        defineScenario({
          id,
          description: id,
          async run(v) {
            await v.nav("/issues");
            await v.shot(`${id}-shot`, { settleMs: 0 });
          },
        });

      const plain = await runScenarios([scenario("a"), scenario("b")], { ...runOpts, transport, driver, outDir, memory });
      // Initial baseline sample (310.4), end of "a" (320.8), end of "b" (331.2).
      expect(
        plain.scenarios.map((s) => ({ start: s.memoryStartMB, end: s.memoryEndMB, delta: s.memoryDeltaMB, heapDelta: s.heapDeltaMB, gpuDelta: s.gpuDeltaMB })),
      ).toEqual([
        { start: 310, end: 321, delta: 11, heapDelta: 4, gpuDelta: 6 },
        { start: 321, end: 331, delta: 10, heapDelta: 4, gpuDelta: 6 },
      ]);
      expect(plain.scenarios[0]?.memoryTrace).toBeUndefined();

      footprintMB = 300;
      heapMB = 100;
      gpuMB = 90;
      const traced = await runScenarios([scenario("a")], { ...runOpts, transport, driver, outDir, memory, memoryTrace: true });
      // Initial sample (310.4), nav:/issues (320.8), shot:a-shot (331.2), scenario end (341.6).
      expect(traced.scenarios[0]?.memoryTrace).toEqual([
        { step: "nav:/issues", footprintMB: 321, heapMB: 108, gpuMB: 102 },
        { step: "shot:a-shot", footprintMB: 331, heapMB: 112, gpuMB: 108 },
      ]);
      expect(traced.scenarios[0]?.memoryStartMB).toBe(310);
      expect(traced.scenarios[0]?.memoryEndMB).toBe(342);
      expect(traced.scenarios[0]?.memoryDeltaMB).toBe(32);
      expect(traced.scenarios[0]?.gpuStartMB).toBe(96);
      expect(traced.scenarios[0]?.gpuEndMB).toBe(114);
      expect(traced.scenarios[0]?.gpuDeltaMB).toBe(18);

      const attached = await runScenarios([scenario("a")], { ...runOpts, transport, driver, outDir, memoryTrace: true });
      expect(attached.scenarios[0]?.memoryStartMB).toBeUndefined();
      expect(attached.scenarios[0]?.memoryEndMB).toBeUndefined();
      expect(attached.scenarios[0]?.memoryDeltaMB).toBeUndefined();
      expect(attached.scenarios[0]?.memoryTrace).toBeUndefined();
    } finally {
      rmSync(outDir, { recursive: true, force: true });
    }
  });

  it("reports leaks as skipped, not failed, when no memory probe exists", async () => {
    const outDir = mkdtempSync(join(tmpdir(), "vv-vdp-leak-skip-"));
    try {
      const { transport, driver, rpcCalls } = createFakeHarness(outDir);
      const manifest = await runScenarios([createLeaksScenario()], { ...runOpts, mode: "attached", transport, driver, outDir });
      const result = manifest.scenarios[0];
      expect(result?.passed).toBe(true);
      expect(result?.leaks).toBeUndefined();
      expect(result?.leakSummary).toBeUndefined();
      expect(result?.checks).toEqual([{ name: "leaks-skipped", passed: true, detail: expect.stringContaining("skipped") }]);
      expect(rpcCalls).toEqual([]);
    } finally {
      rmSync(outDir, { recursive: true, force: true });
    }
  });

  it("measures per-route heap and footprint growth, flags leaking routes, and emits leakSummary", async () => {
    const outDir = mkdtempSync(join(tmpdir(), "vv-vdp-leak-run-"));
    try {
      const { transport, driver } = createFakeHarness(outDir);
      let heapMB = 200;
      let footprintMB = 350;
      const leakDriver: VdpDriver = {
        ...driver,
        async navigate(next) {
          await driver.navigate(next);
          if (next === "/notes/canvas-1") {
            heapMB += 3.5;
            footprintMB += 5;
          } else if (next === "/dashboard") {
            heapMB += 0.2;
            footprintMB += 0.3;
          }
        },
      };
      const scenario = createLeaksScenario({
        thresholdMB: 2,
        warmupVisits: 1,
        measuredVisits: 4,
        dwellMs: 0,
        neutralDwellMs: 0,
        quiesceMs: 0,
        routes: [
          ["dashboard", "/dashboard"],
          ["canvas", "/notes/canvas-1"],
        ],
      });

      const manifest = await runScenarios([scenario], {
        ...runOpts,
        transport,
        driver: leakDriver,
        outDir,
        memory: () => ({ footprintMB, heapMB }),
      });

      const result = manifest.scenarios[0];
      expect(manifest.summary.allPassed).toBe(false);
      expect(result?.passed).toBe(false);
      expect(result?.leaks).toHaveLength(2);
      expect(result?.leaks?.[0]).toMatchObject({ name: "dashboard", route: "/dashboard", visits: 4, mbPerVisit: 0.2, footprintMbPerVisit: 0.3, passed: true });
      expect(result?.leaks?.[1]).toMatchObject({ name: "canvas", route: "/notes/canvas-1", visits: 4, mbPerVisit: 3.5, footprintMbPerVisit: 5, passed: false });
      expect(result?.leakSummary).toEqual({
        totalRoutes: 2,
        passedRoutes: 1,
        leakingRoutes: 1,
        worstRoute: "canvas",
        worstMbPerVisit: 3.5,
        thresholdMB: 2,
      });

      const html = renderScenarioGalleryHtml(manifest);
      expect(html).toContain("/notes/canvas-1");
      expect(html).toContain("+3.50 MB/visit");
      expect(html).toContain("+5.00 MB/visit");
    } finally {
      rmSync(outDir, { recursive: true, force: true });
    }
  });
});

describe("summarizeRunMemory", () => {
  it("rounds samples, keeps the higher peak and flags an end footprint over budget", () => {
    expect(summarizeRunMemory({ currentMB: 610.4, peakMB: 640 }, { currentMB: 950.6, peakMB: 1012.2 }, 900)).toEqual({
      startMB: 610,
      endMB: 951,
      peakMB: 1012,
      budgetMB: 900,
      overBudget: true,
    });
    expect(summarizeRunMemory({ currentMB: 600, peakMB: 600 }, { currentMB: 700, peakMB: 720 }, 900)?.overBudget).toBe(false);
  });

  it("records nothing when a sample is missing", () => {
    expect(summarizeRunMemory(undefined, { currentMB: 700, peakMB: 720 }, 900)).toBeUndefined();
  });
});

describe("route-switch scenario", () => {
  it("records view-commit p50/p95/max and long-task count in the scenario manifest", async () => {
    const outDir = mkdtempSync(join(tmpdir(), "vv-vdp-route-switch-"));
    try {
      const { transport, driver } = createFakeHarness(outDir);
      let seq = 0;
      let currentRoute = "/";
      const viewCommits: { seq: number; route: string; fromRoute: string; at: number; viewCommitMs: number }[] = [];
      const longTasks: { seq: number; route: string; at: number; durationMs: number }[] = [];
      const perfDriver: VdpDriver = {
        ...driver,
        async navigate(next) {
          await driver.navigate(next);
          seq += 1;
          const commitMs = next === "/issues" ? 42 : 14;
          viewCommits.push({ seq, route: next, fromRoute: currentRoute, at: 1_764_000_000_000 + seq * 100, viewCommitMs: commitMs });
          if (next === "/issues") {
            seq += 1;
            longTasks.push({ seq, route: next, at: 1_764_000_000_000 + seq * 100, durationMs: 68 });
          }
          currentRoute = next;
        },
        async uiPerf() {
          return { seq, heartbeatMs: 16, longTaskThresholdMs: 50, viewCommits: [...viewCommits], longTasks: [...longTasks] };
        },
      };

      const scenario = createRouteSwitchScenario({ routes: ["/dashboard", "/issues"], rounds: 2, settleMs: 0 });
      const manifest = await runScenarios([scenario], {
        transport,
        driver: perfDriver,
        outDir,
        mode: "sandbox",
        themes: ["light"],
        viewport: { width: 1440, height: 900 },
      });

      const result = manifest.scenarios[0];
      expect(result?.passed).toBe(true);
      expect(result?.perf).toEqual({
        commitCount: 4,
        p50ViewCommitMs: 14,
        p95ViewCommitMs: 42,
        maxViewCommitMs: 42,
        longTaskCount: 2,
        maxLongTaskMs: 68,
        totalLongTaskMs: 136,
      });
      expect(result?.checks.find((c) => c.name === "route-switch-perf")?.detail).toContain("viewCommit p50=14ms p95=42ms max=42ms (n=4) | longTasks=2");
    } finally {
      rmSync(outDir, { recursive: true, force: true });
    }
  });
});
