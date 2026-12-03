import { spawnSync } from "node:child_process";

import type { LeakRouteRecord, MemoryTracePoint, VdpMemoryProbe } from "@vibevalley/vdp";

export interface ProcessFootprint {
  readonly currentMB: number;
  readonly peakMB: number;
  /** Dirty MALLOC_SMALL + MALLOC_LARGE: the zones a retained page tree grows; 0 when footprint lists neither. */
  readonly heapMB: number;
  /** Dirty GPU/graphics zones (`IOAccelerator`, `IOAccelerator (graphics)`, `IOSurface`, unmapped graphics); 0 when absent. */
  readonly gpuMB: number;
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
  let gpuMB = 0;
  for (const m of text.matchAll(
    /^\s*([\d.]+) (B|KB|MB|GB)\s.*\s(?:IOAccelerator(?:\s+\(graphics\))?|IOSurface|Owned physical footprint \(unmapped\) \(graphics\))\s*$/gmu,
  )) {
    gpuMB += toMB(Number(m[1]), m[2] ?? "MB");
  }
  return { currentMB, peakMB, heapMB, gpuMB };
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
    return fp === undefined ? undefined : { footprintMB: fp.currentMB, heapMB: fp.heapMB, gpuMB: fp.gpuMB };
  };
}

/** Per-visit heap growth above which a page is reported as leaking (post-#238/#249/#250 debug build: all 13 pages measure 0.00–0.10 MB/visit). */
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

export interface TraceBaseline {
  readonly footprintMB: number;
  readonly heapMB: number;
  readonly gpuMB?: number | undefined;
}

export interface TraceStepGrowth extends MemoryTracePoint {
  /** Footprint growth since the previous sample. */
  readonly deltaMB: number;
  /** Signed malloc heap delta since the previous sample. */
  readonly heapDeltaMB: number;
  /** Signed GPU/graphics delta since the previous sample when both samples report `gpuMB`. */
  readonly gpuDeltaMB?: number | undefined;
}

export function largestTraceSteps(trace: readonly MemoryTracePoint[], limit: number, baseline?: TraceBaseline): TraceStepGrowth[] {
  const grown: TraceStepGrowth[] = [];
  let prev: TraceBaseline | undefined = baseline;
  for (const point of trace) {
    if (prev !== undefined) {
      const deltaMB = point.footprintMB - prev.footprintMB;
      const heapDeltaMB = point.heapMB - prev.heapMB;
      const gpuDeltaMB = point.gpuMB !== undefined && prev.gpuMB !== undefined ? point.gpuMB - prev.gpuMB : undefined;
      if (deltaMB > 0) {
        grown.push({
          ...point,
          deltaMB,
          heapDeltaMB,
          ...(gpuDeltaMB !== undefined ? { gpuDeltaMB } : {}),
        });
      }
    }
    prev = point;
  }
  return grown.toSorted((a, b) => b.deltaMB - a.deltaMB).slice(0, limit);
}

export interface TraceCategorySummary {
  readonly category: string;
  readonly count: number;
  readonly netFootprintMB: number;
  readonly grossFootprintMB: number;
  readonly netHeapMB: number;
  readonly netGpuMB?: number | undefined;
}

/** Aggregates step-by-step trace deltas by DSL action prefix (`frame`, `shot`, `rpc`, `nav`, `wait`, etc.) for memory attribution. */
export function summarizeTraceCategories(trace: readonly MemoryTracePoint[], baseline?: TraceBaseline): TraceCategorySummary[] {
  const byCat = new Map<
    string,
    {
      count: number;
      netFootprintMB: number;
      grossFootprintMB: number;
      netHeapMB: number;
      netGpuMB: number;
      hasGpu: boolean;
    }
  >();
  let prev: TraceBaseline | undefined = baseline;
  for (const point of trace) {
    if (prev !== undefined) {
      const colonIdx = point.step.indexOf(":");
      const category = colonIdx >= 0 ? point.step.slice(0, colonIdx) : point.step;
      const df = point.footprintMB - prev.footprintMB;
      const dh = point.heapMB - prev.heapMB;
      const dg = point.gpuMB !== undefined && prev.gpuMB !== undefined ? point.gpuMB - prev.gpuMB : undefined;
      let acc = byCat.get(category);
      if (acc === undefined) {
        acc = { count: 0, netFootprintMB: 0, grossFootprintMB: 0, netHeapMB: 0, netGpuMB: 0, hasGpu: false };
        byCat.set(category, acc);
      }
      acc.count += 1;
      acc.netFootprintMB += df;
      if (df > 0) acc.grossFootprintMB += df;
      acc.netHeapMB += dh;
      if (dg !== undefined) {
        acc.netGpuMB += dg;
        acc.hasGpu = true;
      }
    }
    prev = point;
  }
  return Array.from(byCat.entries())
    .map(([category, acc]) => ({
      category,
      count: acc.count,
      netFootprintMB: acc.netFootprintMB,
      grossFootprintMB: acc.grossFootprintMB,
      netHeapMB: acc.netHeapMB,
      ...(acc.hasGpu ? { netGpuMB: acc.netGpuMB } : {}),
    }))
    .toSorted((a, b) => {
      const netDiff = b.netFootprintMB - a.netFootprintMB;
      return netDiff !== 0 ? netDiff : b.grossFootprintMB - a.grossFootprintMB;
    });
}

export function formatTraceCategorySummary(categories: readonly TraceCategorySummary[], limit = 6): string {
  const fmt = (n: number) => `${n >= 0 ? "+" : ""}${n} MB`;
  return categories
    .slice(0, limit)
    .map((c) => {
      const gpuPart = c.netGpuMB !== undefined ? `, gpu ${fmt(c.netGpuMB)}` : "";
      return `${c.category}=${fmt(c.netFootprintMB)} (heap ${fmt(c.netHeapMB)}${gpuPart}, n=${c.count})`;
    })
    .join(" | ");
}
