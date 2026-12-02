import { describe, expect, it } from "vite-plus/test";

import { formatLeak, growthPerVisit, largestTraceSteps, parseFootprint, summarizeLeak } from "./memory.ts";

const FOOTPRINT_TEXT = [
  "vibevalley-mac [24222]: 64-bit    Footprint: 1508 MB (16384 bytes per page)",
  "  Dirty      Clean  Reclaimable    Regions    Category",
  " 410 MB        0 B          0 B        212    MALLOC_LARGE",
  " 1.2 GB        0 B        16 KB         61    MALLOC_SMALL",
  "  96 MB        0 B          0 B          8    MALLOC metadata",
  " 512 KB        0 B          0 B          1    MALLOC_TINY",
  "  64 MB        0 B          0 B          9    IOSurface",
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
  it("ranks steps by footprint growth since the previous sample and drops steps that did not grow", () => {
    const trace = [
      { step: "nav:/a", footprintMB: 300, heapMB: 200 },
      { step: "shot:a", footprintMB: 320, heapMB: 200 },
      { step: "nav:/b", footprintMB: 300, heapMB: 200 },
      { step: "wait:canvas", footprintMB: 495, heapMB: 360 },
      { step: "shot:b", footprintMB: 495, heapMB: 360 },
    ];
    expect(largestTraceSteps(trace, 5)).toEqual([
      { step: "wait:canvas", footprintMB: 495, heapMB: 360, deltaMB: 195 },
      { step: "shot:a", footprintMB: 320, heapMB: 200, deltaMB: 20 },
    ]);
    expect(largestTraceSteps(trace, 1).map((s) => s.step)).toEqual(["wait:canvas"]);
    expect(largestTraceSteps([], 3)).toEqual([]);
  });
});
