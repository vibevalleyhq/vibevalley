import { describe, expect, it } from "vite-plus/test";

import { LeakRouteRecordSchema, ScenarioManifestSchema } from "./dsl.ts";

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

  it("keeps per-scenario end footprint, leak records and trace points", () => {
    const trace = [{ step: "nav:/issues", footprintMB: 310, heapMB: 200 }];
    const parsed = ScenarioManifestSchema.parse(
      manifest(
        { memoryEndMB: 512, leaks: [leak], memoryTrace: trace },
        { memory: { startMB: 228, endMB: 512, peakMB: 540, budgetMB: 900, overBudget: false } },
      ),
    );
    expect(parsed.scenarios[0]?.memoryEndMB).toBe(512);
    expect(parsed.scenarios[0]?.leaks).toEqual([leak]);
    expect(parsed.scenarios[0]?.memoryTrace).toEqual(trace);
    expect(parsed.memory?.endMB).toBe(512);
  });

  it("allows negative growth but rejects a leak record without a verdict or with zero visits", () => {
    expect(LeakRouteRecordSchema.parse({ ...leak, endHeapMB: 290, mbPerVisit: -1 }).mbPerVisit).toBe(-1);
    expect(LeakRouteRecordSchema.safeParse({ ...leak, passed: undefined }).success).toBe(false);
    expect(LeakRouteRecordSchema.safeParse({ ...leak, visits: 0 }).success).toBe(false);
    expect(ScenarioManifestSchema.safeParse(manifest({ memoryEndMB: -1 })).success).toBe(false);
  });
});
