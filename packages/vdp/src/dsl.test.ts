import { describe, expect, it } from "vite-plus/test";

import type { VdpDriver, VdpPerfReport } from "./client.ts";
import {
  formatPerfSummary,
  LeakRouteRecordSchema,
  ScenarioManifestSchema,
  summarizeLeakRun,
  summarizePerf,
  VdpScenarioContext,
  type VdpRpcTransport,
} from "./dsl.ts";
import { renderScenarioGalleryHtml } from "./gallery.ts";

const leak = { name: "canvas", route: "/notes/n1", visits: 10, startHeapMB: 300, endHeapMB: 317, mbPerVisit: 1.7, thresholdMB: 2, passed: true };

function manifest(scenarioExtra: Record<string, unknown>, rootExtra: Record<string, unknown> = {}): unknown {
  return {
    generatedAt: "2026-11-29T00:00:00.000Z",
    outDir: "/tmp/out",
    mode: "sandbox",
    viewport: { width: 1440, height: 900 },
    themes: ["light"],
    durationMs: 10,
    scenarios: [{ id: "leaks", description: "d", passed: true, durationMs: 5, error: null, shots: [], checks: [], ...scenarioExtra }],
    summary: { totalScenarios: 1, passedScenarios: 1, totalShots: 0, totalChecks: 0, failedChecks: 0, totalErrors: 0, totalBytes: 0, allPassed: true },
    ...rootExtra,
  };
}

describe("ScenarioManifestSchema memory fields", () => {
  it("accepts a manifest written before the memory fields existed", () => {
    const parsed = ScenarioManifestSchema.parse(manifest({}));
    expect(parsed.memory).toBeUndefined();
    expect(parsed.scenarios[0]?.memoryEndMB).toBeUndefined();
    expect(parsed.scenarios[0]?.leaks).toBeUndefined();
    expect(parsed.scenarios[0]?.memoryTrace).toBeUndefined();
  });

  it("keeps per-scenario start/end/delta footprint, heap & GPU, leak records, leakSummary, and trace points", () => {
    const trace = [
      { step: "nav:/issues", footprintMB: 310, heapMB: 200, gpuMB: 95 },
      { step: "shot:issues", footprintMB: 350, heapMB: 225, gpuMB: 130 },
    ];
    const enrichedLeak = { ...leak, startFootprintMB: 420, endFootprintMB: 445, footprintMbPerVisit: 2.5 };
    const leakSummary = summarizeLeakRun([enrichedLeak]);
    expect(leakSummary).toEqual({
      totalRoutes: 1,
      passedRoutes: 1,
      leakingRoutes: 0,
      worstRoute: "canvas",
      worstMbPerVisit: 1.7,
      thresholdMB: 2,
    });
    expect(summarizeLeakRun([])).toBeUndefined();

    const parsed = ScenarioManifestSchema.parse(
      manifest(
        {
          memoryStartMB: 400,
          memoryEndMB: 512,
          memoryDeltaMB: 112,
          heapStartMB: 210,
          heapEndMB: 280,
          heapDeltaMB: 70,
          gpuStartMB: 90,
          gpuEndMB: 130,
          gpuDeltaMB: 40,
          leaks: [enrichedLeak],
          leakSummary,
          memoryTrace: trace,
        },
        { memory: { startMB: 228, endMB: 512, peakMB: 540, budgetMB: 900, overBudget: false } },
      ),
    );
    expect(parsed.scenarios[0]?.memoryStartMB).toBe(400);
    expect(parsed.scenarios[0]?.memoryEndMB).toBe(512);
    expect(parsed.scenarios[0]?.memoryDeltaMB).toBe(112);
    expect(parsed.scenarios[0]?.heapStartMB).toBe(210);
    expect(parsed.scenarios[0]?.heapEndMB).toBe(280);
    expect(parsed.scenarios[0]?.heapDeltaMB).toBe(70);
    expect(parsed.scenarios[0]?.gpuStartMB).toBe(90);
    expect(parsed.scenarios[0]?.gpuEndMB).toBe(130);
    expect(parsed.scenarios[0]?.gpuDeltaMB).toBe(40);
    expect(parsed.scenarios[0]?.leaks).toEqual([enrichedLeak]);
    expect(parsed.scenarios[0]?.leakSummary).toEqual(leakSummary);
    expect(parsed.scenarios[0]?.memoryTrace).toEqual(trace);
    expect(parsed.memory?.endMB).toBe(512);

    const html = renderScenarioGalleryHtml(parsed);
    expect(html).toContain("400 → 512 MB (+112 MB)");
    expect(html).toContain("90 → 130 MB (+40 MB)");
    expect(html).toContain("+2.50 MB/visit (420 → 445 MB)");
    expect(html).toContain("shot:issues");
    expect(html).toContain("130 MB (+35 MB)");
  });

  it("allows negative growth but rejects a leak record without a verdict or with zero visits", () => {
    expect(LeakRouteRecordSchema.parse({ ...leak, endHeapMB: 290, mbPerVisit: -1 }).mbPerVisit).toBe(-1);
    expect(LeakRouteRecordSchema.safeParse({ ...leak, passed: undefined }).success).toBe(false);
    expect(LeakRouteRecordSchema.safeParse({ ...leak, visits: 0 }).success).toBe(false);
    expect(ScenarioManifestSchema.safeParse(manifest({ memoryEndMB: -1 })).success).toBe(false);
  });
});

function createPerfContext(perfReport: VdpPerfReport | null): VdpScenarioContext {
  const transport: VdpRpcTransport = {
    async call() {
      return {};
    },
    async callDecoded<T>(_method: string, _params: Record<string, unknown>, schema: { parse(v: unknown): T }) {
      return schema.parse({});
    },
  };
  const driver: VdpDriver = {
    async navigate() {},
    async resize() {},
    async setTheme() {},
    async getState() {
      return { loaded: true, load_error: null };
    },
    async uiQuery() {
      return { view: "workbench", count: 0, nodes: [] };
    },
    async uiPress() {
      return { pressed: true };
    },
    async uiWaitFor() {
      return { found: false };
    },
    async uiGetTree() {
      return { view: "workbench", nodes: [], ...(perfReport !== null ? { perf: perfReport } : {}) };
    },
    async uiPerf() {
      return perfReport;
    },
    async captureScreenshot(outPath) {
      return { path: outPath, mime: "image/png", width: 100, height: 100, bytes: 1 };
    },
    async settle() {},
  };
  return new VdpScenarioContext({
    scenarioId: "perf-test",
    transport,
    driver,
    outDir: "/tmp/vdp-perf-test",
    themes: ["light"],
    viewport: { width: 1440, height: 900 },
  });
}

describe("VDP perf observability DSL", () => {
  const sampleReport: VdpPerfReport = {
    seq: 6,
    heartbeatMs: 16,
    longTaskThresholdMs: 50,
    viewCommits: [
      { seq: 1, route: "/dashboard", fromRoute: "/", at: 1000, viewCommitMs: 10, firstFrameMs: 14 },
      { seq: 2, route: "/issues", fromRoute: "/dashboard", at: 1100, viewCommitMs: 25, firstFrameMs: 31 },
      { seq: 4, route: "/chat", fromRoute: "/issues", at: 1200, viewCommitMs: 40, firstFrameMs: 48 },
      { seq: 5, route: "/library", fromRoute: "/chat", at: 1300, viewCommitMs: 90 },
    ],
    longTasks: [
      { seq: 3, route: "/issues", at: 1120, durationMs: 65.5 },
      { seq: 6, route: "/library", at: 1350, durationMs: 112.25 },
    ],
  };

  it("summarizes view-commit percentiles and long-task metrics and validates manifest perf field", () => {
    const summary = summarizePerf(sampleReport);
    expect(summary).toEqual({
      commitCount: 4,
      p50ViewCommitMs: 25,
      p95ViewCommitMs: 90,
      maxViewCommitMs: 90,
      longTaskCount: 2,
      maxLongTaskMs: 112.25,
      totalLongTaskMs: 177.75,
    });
    expect(formatPerfSummary(summary)).toBe("viewCommit p50=25ms p95=90ms max=90ms (n=4) | longTasks=2 (max=112.25ms, total=177.75ms)");

    const parsed = ScenarioManifestSchema.parse(manifest({ perf: summary }));
    expect(parsed.scenarios[0]?.perf).toEqual(summary);
  });

  it("filters samples with perfSince and enforces expectViewCommitUnder / expectLongTasksUnder", async () => {
    const ctx = createPerfContext(sampleReport);

    const delta = await ctx.perfSince(3);
    expect(delta?.viewCommits.map((c) => c.seq)).toEqual([4, 5]);
    expect(delta?.longTasks.map((t) => t.seq)).toEqual([6]);

    const okCommits = await ctx.expectViewCommitUnder(50, { route: "/chat" });
    expect(okCommits).toHaveLength(1);
    await expect(ctx.expectViewCommitUnder(50)).rejects.toThrow(/max=90ms on \/library/u);

    const okTasks = await ctx.expectLongTasksUnder({ maxCount: 2, maxDurationMs: 120 });
    expect(okTasks).toHaveLength(2);
    await expect(ctx.expectLongTasksUnder({ maxCount: 1 })).rejects.toThrow(/count=2/u);
    await expect(ctx.expectLongTasksUnder({ maxDurationMs: 80 })).rejects.toThrow(/max=112\.25ms/u);

    const missingCtx = createPerfContext(null);
    await expect(missingCtx.expectViewCommitUnder(50)).rejects.toThrow(/no perf report/u);
  });
});
