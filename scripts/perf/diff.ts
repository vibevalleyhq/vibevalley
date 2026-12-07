#!/usr/bin/env -S node --experimental-strip-types
/**
 * Compares two `perf-baseline.json` reports (Before vs After) and prints a Markdown scorecard.
 *
 * Usage:
 *   vpx scripts/perf/diff.ts <before.json> <after.json>
 */

import { readFileSync } from "node:fs";

import { z } from "zod";

const StatSummarySchema = z
  .object({
    count: z.number().optional(),
    meanMs: z.number().optional(),
    p50Ms: z.number().optional(),
    p95Ms: z.number().optional(),
    p99Ms: z.number().optional(),
    maxMs: z.number().optional(),
    onePctLowFps: z.number().nullable().optional(),
    hitchPct: z.number().nullable().optional(),
  })
  .optional();

const ResizeSweepSchema = z.object({
  estFps: z.number().nullable().optional(),
  shellRender: StatSummarySchema,
  resizeFrameGap: StatSummarySchema,
  resizeToCommit: StatSummarySchema,
  resizeToViewportSync: StatSummarySchema,
  liveHostedViews: z.number().optional(),
});

const BaselineReportSchema = z.object({
  boot: z
    .object({
      windowOpenMs: z.number().nullable().optional(),
      firstShellRenderMs: z.number().nullable().optional(),
      firstFramePaintedMs: z.number().nullable().optional(),
      workbenchReadyMs: z.number().nullable().optional(),
      workbenchHasContentMs: z.number().nullable().optional(),
      stageDurationsMs: z.record(z.string(), z.number()).optional(),
    })
    .optional(),
  tsxRoutes: z
    .object({
      railClickToRoute: StatSummarySchema,
      hostNavCommit: StatSummarySchema,
      onGlobalRoute: StatSummarySchema,
    })
    .optional(),
  crossNativeRoutes: z
    .object({
      railClickToRoute: StatSummarySchema,
      onGlobalRoute: StatSummarySchema,
      peakLiveHostedViews: z.number().optional(),
    })
    .optional(),
  resizeSweeps: z.record(z.string(), ResizeSweepSchema).optional(),
  responsiveness: z
    .object({
      status: z.string().optional(),
      hitchCount50ms: z.number().optional(),
      severeFreezeCount200ms: z.number().optional(),
      inputToPaint: StatSummarySchema,
      heartbeatStalls: StatSummarySchema,
      slowHostOps: StatSummarySchema,
    })
    .nullable()
    .optional(),
  nshFps: z.array(z.string()).optional(),
  hitches: z.array(z.unknown()).optional(),
  finalLiveHostedViews: z.number().optional(),
});

type BaselineReport = z.infer<typeof BaselineReportSchema>;

const [, , beforePath, afterPath] = process.argv;
if (!beforePath || !afterPath) {
  console.error("Usage: vpx scripts/perf/diff.ts <before.json> <after.json>");
  process.exit(1);
}

const before = BaselineReportSchema.parse(JSON.parse(readFileSync(beforePath, "utf8")));
const after = BaselineReportSchema.parse(JSON.parse(readFileSync(afterPath, "utf8")));

function fmtMs(v: number | null | undefined): string {
  return typeof v === "number" ? `${v.toFixed(2)}ms` : "n/a";
}

function fmtNum(v: number | null | undefined, suffix = ""): string {
  return typeof v === "number" ? `${v}${suffix}` : "n/a";
}

function delta(b: number | null | undefined, a: number | null | undefined, lowerIsBetter = true): string {
  if (typeof b !== "number" || typeof a !== "number") return "—";
  const diff = a - b;
  const pct = b !== 0 ? (diff / b) * 100 : 0;
  const sign = diff > 0 ? "+" : "";
  const good = lowerIsBetter ? diff <= 0 : diff >= 0;
  return `${sign}${diff.toFixed(2)} (${sign}${pct.toFixed(1)}%) ${good ? "✅" : "⚠️"}`;
}

const winToPaint = (r: BaselineReport): number | null => {
  const w = r.boot?.windowOpenMs;
  const p = r.boot?.firstFramePaintedMs;
  return typeof w === "number" && typeof p === "number" ? Math.round((p - w) * 100) / 100 : null;
};

const rows: readonly [string, string, string, string][] = [
  [
    "`window_open → first_frame_painted` (White-Screen Gap)",
    fmtMs(winToPaint(before)),
    fmtMs(winToPaint(after)),
    delta(winToPaint(before), winToPaint(after), true),
  ],
  [
    "`open_window_total`",
    fmtMs(before.boot?.stageDurationsMs?.open_window_total),
    fmtMs(after.boot?.stageDurationsMs?.open_window_total),
    delta(before.boot?.stageDurationsMs?.open_window_total, after.boot?.stageDurationsMs?.open_window_total, true),
  ],
  [
    "`shell_new`",
    fmtMs(before.boot?.stageDurationsMs?.shell_new),
    fmtMs(after.boot?.stageDurationsMs?.shell_new),
    delta(before.boot?.stageDurationsMs?.shell_new, after.boot?.stageDurationsMs?.shell_new, true),
  ],
  [
    "`first_frame_painted`",
    fmtMs(before.boot?.firstFramePaintedMs),
    fmtMs(after.boot?.firstFramePaintedMs),
    delta(before.boot?.firstFramePaintedMs, after.boot?.firstFramePaintedMs, true),
  ],
  [
    "`workbench_ready`",
    fmtMs(before.boot?.workbenchReadyMs),
    fmtMs(after.boot?.workbenchReadyMs),
    delta(before.boot?.workbenchReadyMs, after.boot?.workbenchReadyMs, true),
  ],
  [
    "TSX `railClick->route` p50",
    fmtMs(before.tsxRoutes?.railClickToRoute?.p50Ms),
    fmtMs(after.tsxRoutes?.railClickToRoute?.p50Ms),
    delta(before.tsxRoutes?.railClickToRoute?.p50Ms, after.tsxRoutes?.railClickToRoute?.p50Ms, true),
  ],
  [
    "Cross-Native `railClick->route` p50",
    fmtMs(before.crossNativeRoutes?.railClickToRoute?.p50Ms),
    fmtMs(after.crossNativeRoutes?.railClickToRoute?.p50Ms),
    delta(before.crossNativeRoutes?.railClickToRoute?.p50Ms, after.crossNativeRoutes?.railClickToRoute?.p50Ms, true),
  ],
  [
    "`/issues` Resize FPS",
    fmtNum(before.resizeSweeps?.["tsx-issues"]?.estFps, " fps"),
    fmtNum(after.resizeSweeps?.["tsx-issues"]?.estFps, " fps"),
    delta(before.resizeSweeps?.["tsx-issues"]?.estFps, after.resizeSweeps?.["tsx-issues"]?.estFps, false),
  ],
  [
    "`/video` Resize FPS",
    fmtNum(before.resizeSweeps?.["tsx-video"]?.estFps, " fps"),
    fmtNum(after.resizeSweeps?.["tsx-video"]?.estFps, " fps"),
    delta(before.resizeSweeps?.["tsx-video"]?.estFps, after.resizeSweeps?.["tsx-video"]?.estFps, false),
  ],
  [
    "`/code` Resize FPS",
    fmtNum(before.resizeSweeps?.["hybrid-code"]?.estFps, " fps"),
    fmtNum(after.resizeSweeps?.["hybrid-code"]?.estFps, " fps"),
    delta(before.resizeSweeps?.["hybrid-code"]?.estFps, after.resizeSweeps?.["hybrid-code"]?.estFps, false),
  ],
  [
    "`/workspace` Resize FPS",
    fmtNum(before.resizeSweeps?.["native-workspace"]?.estFps, " fps"),
    fmtNum(after.resizeSweeps?.["native-workspace"]?.estFps, " fps"),
    delta(before.resizeSweeps?.["native-workspace"]?.estFps, after.resizeSweeps?.["native-workspace"]?.estFps, false),
  ],
  [
    "`/workspace` Resize Hitch %",
    fmtNum(before.resizeSweeps?.["native-workspace"]?.resizeFrameGap?.hitchPct, "%"),
    fmtNum(after.resizeSweeps?.["native-workspace"]?.resizeFrameGap?.hitchPct, "%"),
    delta(before.resizeSweeps?.["native-workspace"]?.resizeFrameGap?.hitchPct, after.resizeSweeps?.["native-workspace"]?.resizeFrameGap?.hitchPct, true),
  ],
  [
    "`resizeToViewportSync` count (Sandwich IPC)",
    fmtNum(before.resizeSweeps?.["hybrid-code"]?.resizeToViewportSync?.count),
    fmtNum(after.resizeSweeps?.["hybrid-code"]?.resizeToViewportSync?.count),
    delta(before.resizeSweeps?.["hybrid-code"]?.resizeToViewportSync?.count, after.resizeSweeps?.["hybrid-code"]?.resizeToViewportSync?.count, true),
  ],
  [
    "Idle `finalLiveHostedViews`",
    fmtNum(before.finalLiveHostedViews),
    fmtNum(after.finalLiveHostedViews),
    delta(before.finalLiveHostedViews, after.finalLiveHostedViews, true),
  ],
  ["`hitches` (>50ms/>150ms)", fmtNum(before.hitches?.length), fmtNum(after.hitches?.length), delta(before.hitches?.length, after.hitches?.length, true)],
  [
    "`responsiveness.hitchCount50ms`",
    fmtNum(before.responsiveness?.hitchCount50ms),
    fmtNum(after.responsiveness?.hitchCount50ms),
    delta(before.responsiveness?.hitchCount50ms, after.responsiveness?.hitchCount50ms, true),
  ],
  [
    "`responsiveness.severeFreezeCount200ms`",
    fmtNum(before.responsiveness?.severeFreezeCount200ms),
    fmtNum(after.responsiveness?.severeFreezeCount200ms),
    delta(before.responsiveness?.severeFreezeCount200ms, after.responsiveness?.severeFreezeCount200ms, true),
  ],
  [
    "`inputToPaint` P95",
    fmtMs(before.responsiveness?.inputToPaint?.p95Ms),
    fmtMs(after.responsiveness?.inputToPaint?.p95Ms),
    delta(before.responsiveness?.inputToPaint?.p95Ms, after.responsiveness?.inputToPaint?.p95Ms, true),
  ],
  [
    "`heartbeatStalls` Max",
    fmtMs(before.responsiveness?.heartbeatStalls?.maxMs),
    fmtMs(after.responsiveness?.heartbeatStalls?.maxMs),
    delta(before.responsiveness?.heartbeatStalls?.maxMs, after.responsiveness?.heartbeatStalls?.maxMs, true),
  ],
  ["`nshFps` captured samples", fmtNum(before.nshFps?.length), fmtNum(after.nshFps?.length), delta(before.nshFps?.length, after.nshFps?.length, false)],
];

console.log("| Metric | Before | After | Delta |");
console.log("| --- | ---: | ---: | ---: |");
for (const [label, b, a, d] of rows) {
  console.log(`| ${label} | ${b} | ${a} | ${d} |`);
}
