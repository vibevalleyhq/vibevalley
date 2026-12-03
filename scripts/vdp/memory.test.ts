import { describe, expect, it } from "vite-plus/test";

import {
  formatLeak,
  formatTraceCategorySummary,
  growthPerVisit,
  largestTraceSteps,
  parseFootprint,
  summarizeLeak,
  summarizeTraceCategories,
} from "./memory.ts";

const FOOTPRINT_TEXT = [
  "vibevalley-mac [24222]: 64-bit    Footprint: 1508 MB (16384 bytes per page)",
  "  Dirty      Clean  Reclaimable    Regions    Category",
  " 410 MB        0 B          0 B        212    MALLOC_LARGE",
  " 1.2 GB        0 B        16 KB         61    MALLOC_SMALL",
  " 343 MB        0 B        56 MB         13    IOAccelerator",
  "  29 MB        0 B      2480 KB         54    IOAccelerator (graphics)",
  "  96 MB        0 B          0 B          8    MALLOC metadata",
  " 512 KB        0 B          0 B          1    MALLOC_TINY",
  "  64 MB        0 B          0 B          9    IOSurface",
  "5120 KB        0 B          0 B         40    Owned physical footprint (unmapped)",
  "8192 KB        0 B          0 B         21    Owned physical footprint (unmapped) (graphics)",
  "    phys_footprint: 1508 MB",
  "    phys_footprint_peak: 1.6 GB",
].join("\n");

describe("parseFootprint", () => {
  it("reads current and peak physical footprint in MB from footprint's summary", () => {
    const parsed = parseFootprint(FOOTPRINT_TEXT);
    expect(parsed?.currentMB).toBe(1508);
    expect(parsed?.peakMB).toBe(1.6 * 1024);
  });

  it("sums the dirty small and large malloc zones as heap, ignoring other categories", () => {
    expect(parseFootprint(FOOTPRINT_TEXT)?.heapMB).toBeCloseTo(410 + 1.2 * 1024, 6);
    expect(parseFootprint("    phys_footprint: 2336 KB\n    phys_footprint_peak: 2416 KB")?.heapMB).toBe(0);
  });

  it("sums dirty IOAccelerator, IOSurface, and unmapped graphics zones as gpuMB", () => {
    expect(parseFootprint(FOOTPRINT_TEXT)?.gpuMB).toBeCloseTo(343 + 29 + 64 + 8, 6);
    expect(parseFootprint("    phys_footprint: 2336 KB\n    phys_footprint_peak: 2416 KB")?.gpuMB).toBe(0);
  });

  it("reads byte-unit footprint summaries too", () => {
    const parsed = parseFootprint("    phys_footprint: 1048576 B\n    phys_footprint_peak: 2097152 B");
    expect(parsed?.currentMB).toBe(1);
    expect(parsed?.peakMB).toBe(2);
    expect(parsed?.heapMB).toBe(0);
  });

  it("returns undefined when footprint printed no summary", () => {
    expect(parseFootprint("footprint: no process")).toBeUndefined();
  });
});

describe("growthPerVisit", () => {
  it("divides the heap delta by the visit count", () => {
    expect(growthPerVisit(300, 317, 10)).toBeCloseTo(1.7, 6);
    expect(growthPerVisit(300, 290, 10)).toBe(-1);
  });

  it("rejects a visit count that is not a positive integer", () => {
    expect(() => growthPerVisit(1, 2, 0)).toThrow(/positive integer/u);
    expect(() => growthPerVisit(1, 2, 2.5)).toThrow(/positive integer/u);
  });
});

describe("summarizeLeak", () => {
  const base = { name: "canvas", route: "/notes/n1", visits: 10, startHeapMB: 300.004, thresholdMB: 2 };

  it("passes at the threshold and when the heap shrinks", () => {
    expect(summarizeLeak({ ...base, endHeapMB: 320.004 })).toEqual({
      name: "canvas",
      route: "/notes/n1",
      visits: 10,
      startHeapMB: 300,
      endHeapMB: 320,
      mbPerVisit: 2,
      thresholdMB: 2,
      passed: true,
    });
    expect(summarizeLeak({ ...base, endHeapMB: 250 }).passed).toBe(true);
  });

  it("fails above the threshold and says so in one line", () => {
    const leak = summarizeLeak({ ...base, endHeapMB: 331 });
    expect(leak.mbPerVisit).toBe(3.1);
    expect(leak.passed).toBe(false);
    expect(formatLeak(leak)).toBe("+3.10 MB/visit over 10 visits (heap 300 -> 331 MB, limit 2)");
    expect(summarizeLeak({ ...base, endHeapMB: 331, thresholdMB: 4 }).passed).toBe(true);
  });

  it("includes optional physical footprint growth when start/end footprint samples are supplied", () => {
    const leak = summarizeLeak({
      ...base,
      endHeapMB: 310,
      startFootprintMB: 500,
      endFootprintMB: 545,
    });
    expect(leak.passed).toBe(true);
    expect(leak.startFootprintMB).toBe(500);
    expect(leak.endFootprintMB).toBe(545);
    expect(leak.footprintMbPerVisit).toBe(4.5);
    expect(formatLeak(leak)).toBe("+1.00 MB/visit over 10 visits (heap 300 -> 310 MB, limit 2) [footprint +4.50 MB/visit: 500 -> 545 MB]");
  });
});

describe("largestTraceSteps", () => {
  it("ranks steps by footprint growth since the previous sample, includes heap/GPU deltas, and supports a baseline", () => {
    const trace = [
      { step: "nav:/a", footprintMB: 300, heapMB: 200, gpuMB: 80 },
      { step: "shot:a", footprintMB: 320, heapMB: 200, gpuMB: 100 },
      { step: "nav:/b", footprintMB: 300, heapMB: 200, gpuMB: 80 },
      { step: "wait:canvas", footprintMB: 495, heapMB: 360, gpuMB: 115 },
      { step: "shot:b", footprintMB: 495, heapMB: 360, gpuMB: 115 },
    ];
    expect(largestTraceSteps(trace, 5)).toEqual([
      { step: "wait:canvas", footprintMB: 495, heapMB: 360, gpuMB: 115, deltaMB: 195, heapDeltaMB: 160, gpuDeltaMB: 35 },
      { step: "shot:a", footprintMB: 320, heapMB: 200, gpuMB: 100, deltaMB: 20, heapDeltaMB: 0, gpuDeltaMB: 20 },
    ]);
    expect(largestTraceSteps(trace, 5, { footprintMB: 250, heapMB: 190, gpuMB: 50 }).map((s) => [s.step, s.deltaMB])).toEqual([
      ["wait:canvas", 195],
      ["nav:/a", 50],
      ["shot:a", 20],
    ]);
    expect(largestTraceSteps(trace, 1).map((s) => s.step)).toEqual(["wait:canvas"]);
    expect(largestTraceSteps([], 3)).toEqual([]);
  });
});

describe("summarizeTraceCategories", () => {
  it("attributes net/gross footprint, heap, and GPU growth by DSL step category", () => {
    const baseline = { footprintMB: 200, heapMB: 90, gpuMB: 100 };
    const trace = [
      { step: "rpc:note.create", footprintMB: 230, heapMB: 100, gpuMB: 115 },
      { step: "frame:play#1", footprintMB: 294, heapMB: 101, gpuMB: 178 },
      { step: "frame:play#2", footprintMB: 340, heapMB: 101, gpuMB: 224 },
      { step: "shot:01-doc", footprintMB: 365, heapMB: 101, gpuMB: 249 },
      { step: "theme:dark", footprintMB: 355, heapMB: 101, gpuMB: 239 },
    ];
    const cats = summarizeTraceCategories(trace, baseline);
    expect(cats).toEqual([
      { category: "frame", count: 2, netFootprintMB: 110, grossFootprintMB: 110, netHeapMB: 1, netGpuMB: 109 },
      { category: "rpc", count: 1, netFootprintMB: 30, grossFootprintMB: 30, netHeapMB: 10, netGpuMB: 15 },
      { category: "shot", count: 1, netFootprintMB: 25, grossFootprintMB: 25, netHeapMB: 0, netGpuMB: 25 },
      { category: "theme", count: 1, netFootprintMB: -10, grossFootprintMB: 0, netHeapMB: 0, netGpuMB: -10 },
    ]);
    expect(formatTraceCategorySummary(cats, 2)).toBe("frame=+110 MB (heap +1 MB, gpu +109 MB, n=2) | rpc=+30 MB (heap +10 MB, gpu +15 MB, n=1)");
  });
});
