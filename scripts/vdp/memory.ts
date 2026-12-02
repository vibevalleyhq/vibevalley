import { spawnSync } from "node:child_process";

import type { LeakRouteRecord, MemoryTracePoint, VdpMemoryProbe } from "@vibevalley/vdp";

export interface ProcessFootprint {
  readonly currentMB: number;
  readonly peakMB: number;
  /** Dirty MALLOC_SMALL + MALLOC_LARGE: the zones a retained page tree grows; 0 when footprint lists neither. */
  readonly heapMB: number;
}

function toMB(value: number, unit: string): number {
  switch (unit) {
    case "B":
      return value / (1024 * 1024);
    case "KB":
      return value / 1024;
    case "GB":
      return value * 1024;
    default:
      return value;
  }
}

/** Parses `footprint <pid>` text output; returns undefined when the footprint summary is missing. */
export function parseFootprint(text: string): ProcessFootprint | undefined {
  const read = (key: string): number | undefined => {
    const m = new RegExp(`^\\s*${key}:\\s*([\\d.]+)\\s*(B|KB|MB|GB)`, "mu").exec(text);
    return m ? toMB(Number(m[1]), m[2] ?? "MB") : undefined;
  };
  const currentMB = read("phys_footprint");
  const peakMB = read("phys_footprint_peak");
  if (currentMB === undefined || peakMB === undefined) return undefined;
  let heapMB = 0;
  for (const m of text.matchAll(/^\s*([\d.]+) (B|KB|MB|GB)\s.*\s(?:MALLOC_SMALL|MALLOC_LARGE)\s*$/gmu)) {
    heapMB += toMB(Number(m[1]), m[2] ?? "MB");
  }
  return { currentMB, peakMB, heapMB };
}

/** undefined off macOS and when `footprint` fails. */
export function readProcessFootprint(pid: number): ProcessFootprint | undefined {
  if (process.platform !== "darwin") return undefined;
  const out = spawnSync("footprint", [String(pid)], { encoding: "utf8", timeout: 30_000 });
  return out.status === 0 ? parseFootprint(out.stdout) : undefined;
}

export function processMemoryProbe(pid: number): VdpMemoryProbe {
  return () => {
    const fp = readProcessFootprint(pid);
    return fp === undefined ? undefined : { footprintMB: fp.currentMB, heapMB: fp.heapMB };
  };
}

/** Per-visit heap growth above which a page is reported as leaking (debug build: pages measure 0–0.4, the canvas note 1.9–2.7). */
export const DEFAULT_LEAK_THRESHOLD_MB = 2;

export function growthPerVisit(startHeapMB: number, endHeapMB: number, visits: number): number {
  if (!Number.isInteger(visits) || visits <= 0) throw new Error(`visits must be a positive integer, got ${String(visits)}`);
  return (endHeapMB - startHeapMB) / visits;
}

/** One route's leak verdict: fails when heap grows more than `thresholdMB` per visit; shrinking always passes. */
export function summarizeLeak(input: {
  readonly name: string;
  readonly route: string;
  readonly visits: number;
  readonly startHeapMB: number;
  readonly endHeapMB: number;
  readonly startFootprintMB?: number | undefined;
  readonly endFootprintMB?: number | undefined;
  readonly thresholdMB: number;
}): LeakRouteRecord {
  const round = (mb: number) => Math.round(mb * 100) / 100;
  const mbPerVisit = round(growthPerVisit(input.startHeapMB, input.endHeapMB, input.visits));
  const hasFootprint = input.startFootprintMB !== undefined && input.endFootprintMB !== undefined;
  const footprintFields = hasFootprint
    ? {
        startFootprintMB: round(input.startFootprintMB),
        endFootprintMB: round(input.endFootprintMB),
        footprintMbPerVisit: round(growthPerVisit(input.startFootprintMB, input.endFootprintMB, input.visits)),
      }
    : {};
  return {
    name: input.name,
    route: input.route,
    visits: input.visits,
    startHeapMB: round(input.startHeapMB),
    endHeapMB: round(input.endHeapMB),
    mbPerVisit,
    ...footprintFields,
    thresholdMB: input.thresholdMB,
    passed: mbPerVisit <= input.thresholdMB,
  };
}

export function formatLeak(record: LeakRouteRecord): string {
  const sign = record.mbPerVisit >= 0 ? "+" : "";
  const base = `${sign}${record.mbPerVisit.toFixed(2)} MB/visit over ${record.visits} visits (heap ${record.startHeapMB} -> ${record.endHeapMB} MB, limit ${record.thresholdMB})`;
  if (record.footprintMbPerVisit === undefined || record.startFootprintMB === undefined || record.endFootprintMB === undefined) {
    return base;
  }
  const fpSign = record.footprintMbPerVisit >= 0 ? "+" : "";
  return `${base} [footprint ${fpSign}${record.footprintMbPerVisit.toFixed(2)} MB/visit: ${record.startFootprintMB} -> ${record.endFootprintMB} MB]`;
}

export interface TraceStepGrowth extends MemoryTracePoint {
  /** Footprint growth since the previous sample. */
  readonly deltaMB: number;
}

export function largestTraceSteps(trace: readonly MemoryTracePoint[], limit: number): TraceStepGrowth[] {
  const grown: TraceStepGrowth[] = [];
  for (let i = 1; i < trace.length; i++) {
    const point = trace[i]!;
    const deltaMB = point.footprintMB - trace[i - 1]!.footprintMB;
    if (deltaMB > 0) grown.push({ ...point, deltaMB });
  }
  return grown.toSorted((a, b) => b.deltaMB - a.deltaMB).slice(0, limit);
}
