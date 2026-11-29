import { describe, expect, it } from "vite-plus/test";

import { parseFootprint } from "./memory.ts";

describe("parseFootprint", () => {
  it("reads current and peak physical footprint in MB from footprint's summary", () => {
    const text = ["vibevalley-mac [24222]: 64-bit    Footprint: 1508 MB", "    phys_footprint: 1508 MB", "    phys_footprint_peak: 1.6 GB"].join("\n");
    expect(parseFootprint(text)).toEqual({ currentMB: 1508, peakMB: 1.6 * 1024 });
  });

  it("returns undefined when footprint printed no summary", () => {
    expect(parseFootprint("footprint: no process")).toBeUndefined();
  });
});
