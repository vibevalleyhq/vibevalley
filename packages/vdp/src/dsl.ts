import { existsSync, mkdirSync, writeFileSync } from "node:fs";
import { basename, dirname, resolve } from "node:path";

import { z } from "zod";

import { type Op, type OpInput, type OpResult } from "@vibevalley/protocol";
import { endpoints } from "@vibevalley/protocol/api";

const endpointResultCodecs = new Map<string, (typeof endpoints)[number]["result"]>(endpoints.flatMap((ep) => (ep.result ? [[ep.op, ep.result] as const] : [])));

import {
  countUiTreeNodes,
  extractShellErrors,
  REVIEW_THEMES,
  ShellStateSchema,
  type ReviewTheme,
  type VdpDriver,
  type VdpLayoutDump,
  type VdpLongTaskSample,
  type VdpPageMetrics,
  type VdpPerfReport,
  type VdpUiBounds,
  type VdpUiNode,
  type VdpUiQueryResult,
  type VdpUiTreeResult,
  type VdpViewCommitSample,
  type VdpWhiteboardState,
} from "./client.ts";
import { renderScenarioGalleryHtml } from "./gallery.ts";
import {
  assertImagesLoaded,
  assertInlineLayoutStable,
  assertNoBlankFixtureCells,
  assertNoClippingOverflow,
  assertNoDuplicateGlyphPrefix,
  assertSurfaceContrast,
  assertTableFillsContainer,
  findBrokenImages,
  type InlineStabilityOptions,
  type LayoutDiffResult,
  type SurfaceContrastOptions,
  type TableFillOptions,
} from "./layout.ts";
import { type RecordingDriver, type ScenarioRecordingRecord, ScenarioRecordingRecordSchema, VdpRecorder } from "./recorder.ts";

export interface VdpRpcTransport {
  call(method: string, params?: Record<string, unknown>, options?: { readonly sessionId?: string; readonly timeoutMs?: number }): Promise<unknown>;
  callDecoded<T>(
    method: string,
    params: Record<string, unknown>,
    schema: z.ZodType<T>,
    options?: { readonly sessionId?: string; readonly timeoutMs?: number },
  ): Promise<T>;
}

const ServerEnvelopeSchema = z.object({
  bizCode: z.number().int(),
  message: z.string(),
  data: z.unknown().optional(),
});

export const ScenarioCheckRecordSchema = z.object({
  name: z.string(),
  passed: z.boolean(),
  detail: z.string(),
});

export type ScenarioCheckRecord = z.infer<typeof ScenarioCheckRecordSchema>;

export const ScenarioShotRecordSchema = z.object({
  id: z.string(),
  label: z.string(),
  scenario: z.string(),
  theme: z.enum(REVIEW_THEMES),
  route: z.string(),
  path: z.string(),
  relPath: z.string(),
  width: z.number().int().nonnegative(),
  height: z.number().int().nonnegative(),
  bytes: z.number().int().nonnegative(),
  durationMs: z.number().int().nonnegative(),
  uiNodeCount: z.number().int().nonnegative(),
  lastFrameMs: z.number().nullable(),
  shellRoute: z.string().nullable(),
  shellErrors: z.array(z.string()),
});

export type ScenarioShotRecord = z.infer<typeof ScenarioShotRecordSchema>;

/** Heap (and optional physical footprint) growth of one route over repeated visits, measured by the `leaks` scenario. */
export const LeakRouteRecordSchema = z.object({
  name: z.string(),
  route: z.string(),
  visits: z.number().int().positive(),
  startHeapMB: z.number().nonnegative(),
  endHeapMB: z.number().nonnegative(),
  mbPerVisit: z.number(),
  startFootprintMB: z.number().nonnegative().optional(),
  endFootprintMB: z.number().nonnegative().optional(),
  footprintMbPerVisit: z.number().optional(),
  thresholdMB: z.number().positive(),
  passed: z.boolean(),
});

export type LeakRouteRecord = z.infer<typeof LeakRouteRecordSchema>;

/** Aggregated per-route leak verdict for a scenario that recorded `leaks`. */
export const LeakSummarySchema = z.object({
  totalRoutes: z.number().int().nonnegative(),
  passedRoutes: z.number().int().nonnegative(),
  leakingRoutes: z.number().int().nonnegative(),
  worstRoute: z.string().nullable(),
  worstMbPerVisit: z.number().nullable(),
  thresholdMB: z.number().positive(),
});

export type LeakSummary = z.infer<typeof LeakSummarySchema>;

/** Summarizes per-route leak records into a compact manifest rollup; returns undefined when empty. */
export function summarizeLeakRun(leaks: readonly LeakRouteRecord[]): LeakSummary | undefined {
  if (leaks.length === 0) return undefined;
  let passedRoutes = 0;
  let worst = leaks[0]!;
  for (const record of leaks) {
    if (record.passed) passedRoutes += 1;
    if (record.mbPerVisit > worst.mbPerVisit) worst = record;
  }
  return {
    totalRoutes: leaks.length,
    passedRoutes,
    leakingRoutes: leaks.length - passedRoutes,
    worstRoute: worst.name,
    worstMbPerVisit: worst.mbPerVisit,
    thresholdMB: worst.thresholdMB,
  };
}

/** One `--memory-trace` sample, taken right after the named DSL step. */
export const MemoryTracePointSchema = z.object({
  step: z.string(),
  footprintMB: z.number().nonnegative(),
  heapMB: z.number().nonnegative(),
  gpuMB: z.number().nonnegative().optional(),
});

export type MemoryTracePoint = z.infer<typeof MemoryTracePointSchema>;

/** Aggregated view-commit latency and main-thread long-task summary recorded for a scenario. */
export const ScenarioPerfSummarySchema = z.object({
  commitCount: z.number().int().nonnegative(),
  p50ViewCommitMs: z.number().nonnegative().nullable(),
  p95ViewCommitMs: z.number().nonnegative().nullable(),
  maxViewCommitMs: z.number().nonnegative().nullable(),
  longTaskCount: z.number().int().nonnegative(),
  maxLongTaskMs: z.number().nonnegative().nullable(),
  totalLongTaskMs: z.number().nonnegative(),
});

export type ScenarioPerfSummary = z.infer<typeof ScenarioPerfSummarySchema>;

function round2(value: number): number {
  return Math.round(value * 100) / 100;
}

function nearestRankPercentile(sorted: readonly number[], percentile: number): number | null {
  if (sorted.length === 0) return null;
  const idx = Math.min(sorted.length - 1, Math.max(0, Math.ceil((percentile / 100) * sorted.length) - 1));
  return round2(sorted[idx]!);
}

/** Summarizes view-commit latencies (p50/p95/max) and long-task count/max/total from a VDP perf report. */
export function summarizePerf(report: Pick<VdpPerfReport, "viewCommits" | "longTasks">): ScenarioPerfSummary {
  const commits = report.viewCommits.map((c) => c.viewCommitMs).toSorted((a, b) => a - b);
  const longDurations = report.longTasks.map((t) => t.durationMs);
  const maxLongTaskMs = longDurations.length > 0 ? round2(Math.max(...longDurations)) : null;
  const totalLongTaskMs = round2(longDurations.reduce((sum, ms) => sum + ms, 0));
  return {
    commitCount: commits.length,
    p50ViewCommitMs: nearestRankPercentile(commits, 50),
    p95ViewCommitMs: nearestRankPercentile(commits, 95),
    maxViewCommitMs: commits.length > 0 ? round2(commits[commits.length - 1]!) : null,
    longTaskCount: longDurations.length,
    maxLongTaskMs,
    totalLongTaskMs,
  };
}

/** Formats a ScenarioPerfSummary as a compact single-line report string. */
export function formatPerfSummary(summary: ScenarioPerfSummary): string {
  const commitPart =
    summary.commitCount > 0
      ? `viewCommit p50=${summary.p50ViewCommitMs}ms p95=${summary.p95ViewCommitMs}ms max=${summary.maxViewCommitMs}ms (n=${summary.commitCount})`
      : "viewCommit n=0";
  const longPart =
    summary.longTaskCount > 0 ? `longTasks=${summary.longTaskCount} (max=${summary.maxLongTaskMs}ms, total=${summary.totalLongTaskMs}ms)` : "longTasks=0";
  return `${commitPart} | ${longPart}`;
}

export const ScenarioResultSchema = z.object({
  id: z.string(),
  description: z.string(),
  passed: z.boolean(),
  durationMs: z.number().int().nonnegative(),
  error: z.string().nullable(),
  shots: z.array(ScenarioShotRecordSchema),
  checks: z.array(ScenarioCheckRecordSchema),
  recordings: z.array(ScenarioRecordingRecordSchema).default([]),
  /** App footprint right before this scenario; absent without a memory probe (attached mode). */
  memoryStartMB: z.number().nonnegative().optional(),
  /** App footprint right after this scenario; absent without a memory probe (attached mode). */
  memoryEndMB: z.number().nonnegative().optional(),
  /** Signed footprint delta (`memoryEndMB - memoryStartMB`) across this scenario. */
  memoryDeltaMB: z.number().optional(),
  /** Dirty malloc heap right before this scenario; absent without a memory probe. */
  heapStartMB: z.number().nonnegative().optional(),
  /** Dirty malloc heap right after this scenario; absent without a memory probe. */
  heapEndMB: z.number().nonnegative().optional(),
  /** Signed heap delta (`heapEndMB - heapStartMB`) across this scenario. */
  heapDeltaMB: z.number().optional(),
  /** Dirty GPU/graphics memory (`IOAccelerator` + `IOSurface`) right before this scenario. */
  gpuStartMB: z.number().nonnegative().optional(),
  /** Dirty GPU/graphics memory (`IOAccelerator` + `IOSurface`) right after this scenario. */
  gpuEndMB: z.number().nonnegative().optional(),
  /** Signed GPU/graphics delta (`gpuEndMB - gpuStartMB`) across this scenario. */
  gpuDeltaMB: z.number().optional(),
  leaks: z.array(LeakRouteRecordSchema).optional(),
  leakSummary: LeakSummarySchema.optional(),
  memoryTrace: z.array(MemoryTracePointSchema).optional(),
  perf: ScenarioPerfSummarySchema.optional(),
});

export type ScenarioResult = z.infer<typeof ScenarioResultSchema>;

/** App memory measured with macOS `footprint`: once after the workbench is ready and once after the last scenario. */
export const RunMemorySchema = z.object({
  startMB: z.number().nonnegative(),
  endMB: z.number().nonnegative(),
  peakMB: z.number().nonnegative(),
  budgetMB: z.number().positive(),
  overBudget: z.boolean(),
});

export type RunMemory = z.infer<typeof RunMemorySchema>;

export const ScenarioManifestSchema = z.object({
  generatedAt: z.string(),
  outDir: z.string(),
  mode: z.enum(["sandbox", "attached"]),
  viewport: z.object({
    width: z.number().int().positive(),
    height: z.number().int().positive(),
  }),
  themes: z.array(z.enum(REVIEW_THEMES)),
  durationMs: z.number().int().nonnegative(),
  scenarios: z.array(ScenarioResultSchema),
  summary: z.object({
    totalScenarios: z.number().int().nonnegative(),
    passedScenarios: z.number().int().nonnegative(),
    totalShots: z.number().int().nonnegative(),
    totalChecks: z.number().int().nonnegative(),
    failedChecks: z.number().int().nonnegative(),
    totalRecordings: z.number().int().nonnegative().default(0),
    totalErrors: z.number().int().nonnegative(),
    totalBytes: z.number().int().nonnegative(),
    allPassed: z.boolean(),
  }),
  memory: RunMemorySchema.optional(),
});

export type ScenarioManifest = z.infer<typeof ScenarioManifestSchema>;

export interface VdpMemorySample {
  /** Physical footprint of the app process. */
  readonly footprintMB: number;
  /** Dirty malloc heap (small + large zones): what a leaked page tree grows. */
  readonly heapMB: number;
  /** Dirty GPU/graphics memory (`IOAccelerator`, `IOSurface`, unmapped graphics). */
  readonly gpuMB?: number | undefined;
}

/** Reads the app's memory; returns undefined when the sample failed. Supplied by the runner, which owns process spawning. */
export type VdpMemoryProbe = () => VdpMemorySample | undefined;

export type VdpUiTarget =
  | string
  | {
      readonly testId?: string | undefined;
      readonly text?: string | undefined;
      readonly role?: string | undefined;
      readonly view?: string | undefined;
      readonly timeoutMs?: number | undefined;
    };

export interface VdpScenarioContextOptions {
  readonly scenarioId: string;
  readonly transport: VdpRpcTransport;
  readonly driver: VdpDriver;
  readonly outDir: string;
  readonly themes: readonly ReviewTheme[];
  readonly viewport: { readonly width: number; readonly height: number };
  readonly initialTheme?: ReviewTheme;
  readonly initialRoute?: string;
  readonly memory?: VdpMemoryProbe | undefined;
  /** Sample `memory` after every DSL step and keep the samples for the manifest. */
  readonly memoryTrace?: boolean | undefined;
}

const DEFAULT_SHOT_SETTLE_MS = 140;

function normalizeUiTarget(target: VdpUiTarget): Exclude<VdpUiTarget, string> {
  return typeof target === "string" ? { testId: target } : target;
}

function formatUiTarget(target: VdpUiTarget): string {
  if (typeof target === "string") return `testId=${target}`;
  const parts: string[] = [];
  if (target.testId !== undefined) parts.push(`testId=${target.testId}`);
  if (target.text !== undefined) parts.push(`text=${JSON.stringify(target.text)}`);
  if (target.role !== undefined) parts.push(`role=${target.role}`);
  if (target.view !== undefined) parts.push(`view=${target.view}`);
  return parts.join(", ") || "<empty-target>";
}

function sanitizeShotFilename(rawName: string): string {
  const stem = rawName.trim().replace(/\.png$/iu, "");
  const clean = stem.replace(/[^a-zA-Z0-9._-]+/gu, "-").replace(/^-+|-+$/gu, "");
  return `${clean || "shot"}.png`;
}

export class VdpScenarioContext {
  readonly scenarioId: string;
  readonly transport: VdpRpcTransport;
  readonly driver: VdpDriver;
  readonly outDir: string;
  readonly defaultThemes: readonly ReviewTheme[];
  readonly viewport: { readonly width: number; readonly height: number };
  /** Undefined when the runner cannot see the app process (attached mode). */
  readonly memory: VdpMemoryProbe | undefined;

  private readonly traceEnabled: boolean;
  private readonly tracePoints: MemoryTracePoint[] = [];
  private readonly leakRecords: LeakRouteRecord[] = [];
  private recordedPerfSummary: ScenarioPerfSummary | undefined;
  private activeTheme: ReviewTheme;
  private activeRoute: string;
  private readonly capturedShots: ScenarioShotRecord[] = [];
  private readonly recordedChecks: ScenarioCheckRecord[] = [];
  private readonly recordedVideos: ScenarioRecordingRecord[] = [];

  constructor(opts: VdpScenarioContextOptions) {
    this.scenarioId = opts.scenarioId;
    this.transport = opts.transport;
    this.driver = opts.driver;
    this.outDir = opts.outDir;
    this.defaultThemes = opts.themes;
    this.viewport = { ...opts.viewport };
    this.memory = opts.memory;
    this.traceEnabled = opts.memoryTrace === true && opts.memory !== undefined;
    this.activeTheme = opts.initialTheme ?? opts.themes[0] ?? "light";
    this.activeRoute = opts.initialRoute ?? "/";
  }

  get currentTheme(): ReviewTheme {
    return this.activeTheme;
  }

  get currentRoute(): string {
    return this.activeRoute;
  }

  get shots(): readonly ScenarioShotRecord[] {
    return this.capturedShots;
  }

  get checks(): readonly ScenarioCheckRecord[] {
    return this.recordedChecks;
  }

  get recordings(): readonly ScenarioRecordingRecord[] {
    return this.recordedVideos;
  }

  get leaks(): readonly LeakRouteRecord[] {
    return this.leakRecords;
  }

  get memoryTrace(): readonly MemoryTracePoint[] {
    return this.tracePoints;
  }

  get perfSummary(): ScenarioPerfSummary | undefined {
    return this.recordedPerfSummary;
  }

  /** Records a check without throwing, so a scenario can report every measurement before it fails. */
  check(name: string, passed: boolean, detail: string): void {
    this.recordedChecks.push({ name, passed, detail });
  }

  recordLeak(record: LeakRouteRecord): void {
    this.leakRecords.push(record);
  }

  recordPerfSummary(summary: ScenarioPerfSummary): void {
    this.recordedPerfSummary = summary;
  }

  private trace(step: string): void {
    if (!this.traceEnabled) return;
    const sample = this.memory?.();
    if (sample === undefined) return;
    this.tracePoints.push({
      step,
      footprintMB: Math.round(sample.footprintMB),
      heapMB: Math.round(sample.heapMB),
      ...(sample.gpuMB !== undefined ? { gpuMB: Math.round(sample.gpuMB) } : {}),
    });
  }

  async rpc<K extends Op>(method: K, ...args: OpInput<K> extends undefined ? [params?: OpInput<K>] : [params: OpInput<K>]): Promise<OpResult<K>> {
    const params = args[0];
    const raw = await this.transport.call("Server.invoke", {
      method,
      ...(params !== undefined ? { params } : {}),
    });
    const parsed = ServerEnvelopeSchema.safeParse(raw);
    if (!parsed.success) {
      throw new Error(`Server.invoke(${method}) returned invalid envelope: ${parsed.error.issues.map((i) => i.message).join("; ")}`);
    }
    if (parsed.data.bizCode !== 0) {
      throw new Error(`Server RPC ${method} failed (bizCode=${parsed.data.bizCode}): ${parsed.data.message}`);
    }
    this.trace(`rpc:${method}`);
    const schema = endpointResultCodecs.get(method);
    if (schema !== undefined) {
      const decoded = schema.safeParse(parsed.data.data);
      if (!decoded.success) {
        const detail = decoded.error.issues.map((i) => `${i.path.join(".") || "<root>"}: ${i.message}`).join("; ");
        throw new Error(`Server RPC ${method} returned unexpected data shape (${detail})`);
      }
      return decoded.data;
    }
    return parsed.data.data;
  }

  async resize(width: number, height: number): Promise<void> {
    await this.driver.resize(width, height);
    this.trace(`resize:${width}x${height}`);
  }

  async theme(next: ReviewTheme): Promise<void> {
    await this.driver.setTheme(next);
    this.activeTheme = next;
    this.trace(`theme:${next}`);
  }

  async nav(route: string): Promise<void> {
    await this.driver.navigate(route);
    this.activeRoute = route;
    this.trace(`nav:${route}`);
  }

  async settle(ms: number): Promise<void> {
    await this.driver.settle(ms);
  }

  async state(): Promise<unknown> {
    return this.driver.getState();
  }

  async metrics(): Promise<VdpPageMetrics | null> {
    if (this.driver.getMetrics === undefined) return null;
    return this.driver.getMetrics();
  }

  async query(params: { readonly testId?: string; readonly text?: string; readonly role?: string; readonly view?: string }): Promise<VdpUiQueryResult> {
    return this.driver.uiQuery(params);
  }

  async tree(view = "workbench", maxDepth = 10): Promise<VdpUiTreeResult> {
    return this.driver.uiGetTree(view, maxDepth);
  }

  /** Reads the UI probe's view-commit and long-task ring buffers from `UI.getTree(maxDepth: 0)`. */
  async perf(view = "workbench"): Promise<VdpPerfReport | null> {
    if (this.driver.uiPerf !== undefined) {
      return this.driver.uiPerf(view);
    }
    const tree = await this.driver.uiGetTree(view, 0);
    return tree.perf ?? null;
  }

  /** Reads only view-commit and long-task samples recorded strictly after `afterSeq`. */
  async perfSince(afterSeq: number, view = "workbench"): Promise<VdpPerfReport | null> {
    const report = await this.perf(view);
    if (report === null) return null;
    return {
      ...report,
      viewCommits: report.viewCommits.filter((sample) => sample.seq > afterSeq),
      longTasks: report.longTasks.filter((sample) => sample.seq > afterSeq),
    };
  }

  /** Asserts that view-commit latency for matched route switches stays at or below `maxMs`. */
  async expectViewCommitUnder(
    maxMs: number,
    opts?: { readonly afterSeq?: number; readonly route?: string; readonly view?: string; readonly label?: string },
  ): Promise<readonly VdpViewCommitSample[]> {
    const label = opts?.label ?? `view-commit<=${maxMs}ms`;
    const report = opts?.afterSeq !== undefined ? await this.perfSince(opts.afterSeq, opts.view) : await this.perf(opts?.view);
    if (report === null) {
      const detail = "UI probe returned no perf report";
      this.recordedChecks.push({ name: label, passed: false, detail });
      throw new Error(`expectViewCommitUnder(${maxMs}ms) failed: ${detail}`);
    }
    const commits = opts?.route !== undefined ? report.viewCommits.filter((c) => c.route === opts.route) : report.viewCommits;
    if (commits.length === 0) {
      const detail = opts?.route !== undefined ? `no view-commit samples recorded for route "${opts.route}"` : "no view-commit samples recorded";
      this.recordedChecks.push({ name: label, passed: false, detail });
      throw new Error(`expectViewCommitUnder(${maxMs}ms) failed: ${detail}`);
    }
    const worst = commits.reduce((prev, cur) => (cur.viewCommitMs > prev.viewCommitMs ? cur : prev), commits[0]!);
    const passed = worst.viewCommitMs <= maxMs;
    const detail = `max=${worst.viewCommitMs}ms on ${worst.route} (limit=${maxMs}ms, n=${commits.length})`;
    this.recordedChecks.push({ name: label, passed, detail });
    if (!passed) {
      throw new Error(`expectViewCommitUnder(${maxMs}ms) failed: ${detail}`);
    }
    return commits;
  }

  /** Asserts that main-thread long tasks (>50ms) stay within the requested count and/or max duration budget. */
  async expectLongTasksUnder(opts: {
    readonly maxCount?: number;
    readonly maxDurationMs?: number;
    readonly afterSeq?: number;
    readonly view?: string;
    readonly label?: string;
  }): Promise<readonly VdpLongTaskSample[]> {
    const label = opts.label ?? "long-tasks-budget";
    const report = opts.afterSeq !== undefined ? await this.perfSince(opts.afterSeq, opts.view) : await this.perf(opts.view);
    if (report === null) {
      const detail = "UI probe returned no perf report";
      this.recordedChecks.push({ name: label, passed: false, detail });
      throw new Error(`expectLongTasksUnder failed: ${detail}`);
    }
    const tasks = report.longTasks;
    const maxObserved = tasks.length > 0 ? Math.max(...tasks.map((t) => t.durationMs)) : 0;
    const countOk = opts.maxCount === undefined || tasks.length <= opts.maxCount;
    const durationOk = opts.maxDurationMs === undefined || maxObserved <= opts.maxDurationMs;
    const passed = countOk && durationOk;
    const limits: string[] = [];
    if (opts.maxCount !== undefined) limits.push(`maxCount=${opts.maxCount}`);
    if (opts.maxDurationMs !== undefined) limits.push(`maxDurationMs=${opts.maxDurationMs}`);
    const detail = `count=${tasks.length} max=${round2(maxObserved)}ms (${limits.join(", ") || "no-limit"})`;
    this.recordedChecks.push({ name: label, passed, detail });
    if (!passed) {
      throw new Error(`expectLongTasksUnder failed: ${detail}`);
    }
    return tasks;
  }

  async dumpLayout(view?: string, maxDepth = 16): Promise<VdpLayoutDump> {
    if (this.driver.uiDumpLayout === undefined) {
      throw new Error("active VdpDriver does not implement uiDumpLayout");
    }
    const dump = await this.driver.uiDumpLayout(view, maxDepth);
    this.trace("dump-layout");
    return dump;
  }

  async expectInlineStable(checkName: string, opts: InlineStabilityOptions, action: () => Promise<void>): Promise<LayoutDiffResult> {
    const before = await this.dumpLayout();
    await action();
    await this.settle(60);
    const after = await this.dumpLayout();
    try {
      const diff = assertInlineLayoutStable(before, after, opts);
      this.recordedChecks.push({
        name: checkName,
        passed: true,
        detail: `target=${opts.targetId} maxDelta=${diff.maxDeltaPx}px`,
      });
      return diff;
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      this.recordedChecks.push({ name: checkName, passed: false, detail: msg });
      throw err;
    }
  }

  private async dumpLayoutWaitingImages(view?: string): Promise<VdpLayoutDump> {
    const deadline = Date.now() + 800;
    let dump = await this.dumpLayout(view);
    while (Date.now() < deadline) {
      const broken = findBrokenImages(dump);
      if (broken.length === 0 || broken.some((b) => b.reason !== "naturalWidth=undefined on mounted image bounds")) {
        break;
      }
      await this.settle(50);
      dump = await this.dumpLayout(view);
    }
    return dump;
  }

  private recordAssertion(label: string, fn: () => void, successDetail?: string): void {
    try {
      fn();
      this.recordedChecks.push({ name: label, passed: true, detail: successDetail ?? `route=${this.activeRoute}` });
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      this.recordedChecks.push({ name: label, passed: false, detail: msg });
      throw err;
    }
  }

  async assertImagesLoaded(label = "images-loaded", view?: string): Promise<void> {
    const dump = await this.dumpLayoutWaitingImages(view);
    this.recordAssertion(label, () => assertImagesLoaded(dump));
  }

  async assertNoClippingOverflow(
    label = "no-clipping-overflow",
    opts?: { readonly view?: string; readonly tolerancePx?: number; readonly ignoreIdPrefixes?: readonly string[] },
  ): Promise<void> {
    const dump = await this.dumpLayout(opts?.view);
    this.recordAssertion(label, () => assertNoClippingOverflow(dump, opts));
  }

  async assertNoDuplicateGlyphPrefix(
    label = "no-duplicate-glyph-prefix",
    opts?: { readonly view?: string; readonly ignoreIdPrefixes?: readonly string[] },
  ): Promise<void> {
    const dump = await this.dumpLayout(opts?.view);
    this.recordAssertion(label, () => assertNoDuplicateGlyphPrefix(dump, opts));
  }

  async assertTableFillsContainer(label = "table-fills-container", opts?: TableFillOptions & { readonly view?: string }): Promise<void> {
    const dump = await this.dumpLayout(opts?.view);
    this.recordAssertion(label, () => assertTableFillsContainer(dump, opts));
  }

  async assertNoBlankFixtureCells(label = "no-blank-fixture-cells", opts?: { readonly view?: string; readonly testIdPrefix?: string }): Promise<void> {
    const dump = await this.dumpLayout(opts?.view);
    this.recordAssertion(label, () => assertNoBlankFixtureCells(dump, opts?.testIdPrefix));
  }

  async assertSurfaceContrast(label = "surface-contrast", opts?: SurfaceContrastOptions & { readonly view?: string }): Promise<void> {
    const dump = await this.dumpLayout(opts?.view);
    this.recordAssertion(label, () => assertSurfaceContrast(dump, opts));
  }

  async assertLayoutChecks(
    label: string,
    opts?: {
      readonly view?: string;
      readonly tolerancePx?: number;
      readonly ignoreIdPrefixes?: readonly string[];
      readonly tableFillsContainer?: boolean | TableFillOptions;
      readonly noBlankFixtureCells?: boolean | string;
      readonly surfaceContrast?: boolean | SurfaceContrastOptions;
    },
  ): Promise<void> {
    const dump = await this.dumpLayoutWaitingImages(opts?.view);
    this.recordAssertion(`${label}-images`, () => assertImagesLoaded(dump));
    this.recordAssertion(`${label}-clipping`, () => assertNoClippingOverflow(dump, opts));
    this.recordAssertion(`${label}-glyphs`, () => assertNoDuplicateGlyphPrefix(dump, opts));
    if (opts?.surfaceContrast !== false) {
      const contrastOpts = typeof opts?.surfaceContrast === "object" ? opts.surfaceContrast : undefined;
      this.recordAssertion(`${label}-contrast`, () => assertSurfaceContrast(dump, contrastOpts));
    }
    if (opts?.tableFillsContainer !== undefined && opts.tableFillsContainer !== false) {
      const tableOpts = typeof opts.tableFillsContainer === "object" ? opts.tableFillsContainer : undefined;
      this.recordAssertion(`${label}-table-width`, () => assertTableFillsContainer(dump, tableOpts));
    }
    if (opts?.noBlankFixtureCells !== undefined && opts.noBlankFixtureCells !== false) {
      const cellPrefix = typeof opts.noBlankFixtureCells === "string" ? opts.noBlankFixtureCells : undefined;
      this.recordAssertion(`${label}-table-cells`, () => assertNoBlankFixtureCells(dump, cellPrefix));
    }
  }

  async record(
    id: string,
    opts: { readonly label: string; readonly fps?: number | undefined },
    fn: (rec: VdpRecorder) => Promise<void>,
  ): Promise<ScenarioRecordingRecord> {
    const recorder = new VdpRecorder({
      id,
      label: opts.label,
      scenario: this.scenarioId,
      outDir: this.outDir,
      driver: this.traceEnabled ? this.tracedRecordingDriver(id) : this.driver,
      fps: opts.fps,
    });
    await fn(recorder);
    const rec = recorder.finalize();
    this.recordedVideos.push(rec);
    this.trace(`record-end:${id}`);
    return rec;
  }

  private tracedRecordingDriver(recordingId: string): RecordingDriver {
    let frame = 0;
    return {
      captureScreenshot: async (outPath, target) => {
        const saved = await this.driver.captureScreenshot(outPath, target);
        frame += 1;
        this.trace(`frame:${recordingId}#${frame}`);
        return saved;
      },
      settle: (ms) => this.driver.settle(ms),
    };
  }

  async wait(target: VdpUiTarget): Promise<VdpUiNode> {
    const q = normalizeUiTarget(target);
    const res = await this.driver.uiWaitFor({
      ...(q.testId !== undefined ? { testId: q.testId } : {}),
      ...(q.text !== undefined ? { text: q.text } : {}),
      ...(q.role !== undefined ? { role: q.role } : {}),
      ...(q.view !== undefined ? { view: q.view } : {}),
      ...(q.timeoutMs !== undefined ? { timeoutMs: q.timeoutMs } : {}),
    });
    if (!res.found || res.node === undefined || res.node === null) {
      throw new Error(`UI.waitFor timed out waiting for (${formatUiTarget(target)}) on route "${this.activeRoute}"`);
    }
    this.trace(`wait:${formatUiTarget(target)}`);
    return res.node;
  }

  async waitRoute(prefixOrExact: string, timeoutMs = 5_000): Promise<string> {
    const deadline = Date.now() + timeoutMs;
    let lastRoute = this.activeRoute;
    while (Date.now() < deadline) {
      const res = await this.driver.uiQuery({ testId: "route:current" });
      const routeNode = res.nodes[0];
      const current = routeNode?.route ?? routeNode?.text ?? "";
      if (current !== "") {
        lastRoute = current;
        this.activeRoute = current;
        if (current === prefixOrExact || current.startsWith(`${prefixOrExact}?`) || current.startsWith(`${prefixOrExact}/`)) {
          return current;
        }
      }
      await this.driver.settle(40);
    }
    throw new Error(`waitRoute("${prefixOrExact}") timed out after ${timeoutMs}ms (last route: "${lastRoute}")`);
  }

  async press(testId: string, view?: string): Promise<void> {
    const res = await this.driver.uiPress(testId, view);
    if (!res.pressed) {
      throw new Error(`UI.press("${testId}") returned pressed=false on route "${this.activeRoute}"`);
    }
    this.trace(`press:${testId}`);
  }

  async click(
    x: number,
    y: number,
    opts?: {
      readonly right?: boolean;
      readonly middle?: boolean;
      readonly clicks?: number;
      readonly shift?: boolean;
      readonly alt?: boolean;
      readonly meta?: boolean;
      readonly ctrl?: boolean;
    },
  ): Promise<void> {
    await this.transport.call("Input.dispatchMouse", {
      kind: "click",
      x,
      y,
      button: opts?.right === true ? "right" : opts?.middle === true ? "middle" : "left",
      ...(opts?.clicks !== undefined ? { clickCount: opts.clicks } : {}),
      ...(opts?.shift !== undefined ? { shift: opts.shift } : {}),
      ...(opts?.alt !== undefined ? { alt: opts.alt } : {}),
      ...(opts?.meta !== undefined ? { meta: opts.meta } : {}),
      ...(opts?.ctrl !== undefined ? { ctrl: opts.ctrl } : {}),
    });
  }

  async dblclick(
    x: number,
    y: number,
    opts?: { readonly shift?: boolean; readonly alt?: boolean; readonly meta?: boolean; readonly ctrl?: boolean },
  ): Promise<void> {
    await this.click(x, y, { ...opts, clicks: 2 });
  }

  async hover(x: number, y: number): Promise<void> {
    await this.transport.call("Input.dispatchMouse", {
      kind: "move",
      x,
      y,
    });
  }

  async drag(
    x: number,
    y: number,
    endX: number,
    endY: number,
    opts?: {
      readonly button?: "left" | "right" | "middle";
      readonly steps?: number;
      readonly shift?: boolean;
      readonly alt?: boolean;
      readonly meta?: boolean;
      readonly ctrl?: boolean;
    },
  ): Promise<void> {
    await this.transport.call("Input.dispatchMouse", {
      kind: "drag",
      x,
      y,
      endX,
      endY,
      button: opts?.button ?? "left",
      ...(opts?.steps !== undefined ? { steps: opts.steps } : {}),
      ...(opts?.shift !== undefined ? { shift: opts.shift } : {}),
      ...(opts?.alt !== undefined ? { alt: opts.alt } : {}),
      ...(opts?.meta !== undefined ? { meta: opts.meta } : {}),
      ...(opts?.ctrl !== undefined ? { ctrl: opts.ctrl } : {}),
    });
  }

  async wheel(
    x: number,
    y: number,
    deltaX: number,
    deltaY: number,
    opts?: { readonly shift?: boolean; readonly alt?: boolean; readonly meta?: boolean; readonly ctrl?: boolean },
  ): Promise<void> {
    await this.transport.call("Input.dispatchMouse", {
      kind: "wheel",
      x,
      y,
      deltaX,
      deltaY,
      ...(opts?.shift !== undefined ? { shift: opts.shift } : {}),
      ...(opts?.alt !== undefined ? { alt: opts.alt } : {}),
      ...(opts?.meta !== undefined ? { meta: opts.meta } : {}),
      ...(opts?.ctrl !== undefined ? { ctrl: opts.ctrl } : {}),
    });
  }

  async typeText(text: string): Promise<void> {
    await this.transport.call("Input.typeText", { text });
    this.trace(`typeText:${text.length}`);
  }

  /** Returns the active native whiteboard's read-only VDP debug snapshot (or undefined when unmounted). */
  async whiteboardState(): Promise<VdpWhiteboardState | undefined> {
    const raw = await this.driver.getState();
    const parsed = ShellStateSchema.safeParse(raw);
    if (!parsed.success) return undefined;
    return parsed.data.whiteboard ?? undefined;
  }

  async clickTestId(
    testId: string,
    opts?: { readonly view?: string; readonly offsetX?: number; readonly offsetY?: number; readonly right?: boolean },
  ): Promise<{ readonly x: number; readonly y: number; readonly bounds: VdpUiBounds }> {
    const res = await this.driver.uiQuery({
      testId,
      ...(opts?.view !== undefined ? { view: opts.view } : {}),
    });
    const node = res.nodes.find((n) => n.bounds !== undefined && n.bounds !== null);
    if (node === undefined || node.bounds === undefined || node.bounds === null) {
      throw new Error(`clickTestId("${testId}") found ${res.nodes.length} node(s), none with bounds (route "${this.activeRoute}")`);
    }
    const bounds = node.bounds;
    if (bounds.width <= 0 || bounds.height <= 0) {
      throw new Error(`clickTestId("${testId}") resolved zero-sized bounds (${bounds.width}x${bounds.height})`);
    }
    const x = Math.round(bounds.x + bounds.width / 2 + (opts?.offsetX ?? 0));
    const y = Math.round(bounds.y + bounds.height / 2 + (opts?.offsetY ?? 0));
    await this.click(x, y, opts?.right !== undefined ? { right: opts.right } : undefined);
    return { x, y, bounds };
  }

  /** Opens a workspace pane (`terminal`, `chat` with `runtime` and `sessionId`, `hosted` with `module`). */
  async openPane(kind: string, params?: Readonly<Record<string, unknown>>): Promise<void> {
    await this.transport.call("Shell.openPane", { kind, ...(params !== undefined ? { params } : {}) });
    this.trace(`openPane:${kind}`);
  }

  async key(keys: string): Promise<void> {
    await this.transport.call("Input.dispatchKey", { keys });
    this.trace(`key:${keys}`);
  }

  async type(text: string): Promise<void> {
    await this.transport.call("Input.typeText", { text });
    this.trace("type");
  }

  async assertClean(label = "shell-clean"): Promise<void> {
    const raw = await this.driver.getState();
    const health = extractShellErrors(raw);
    const passed = health.loaded && health.errors.length === 0;
    const detail = passed ? `loaded (${health.route ?? this.activeRoute})` : health.errors.join("; ") || "shell not loaded";
    this.recordedChecks.push({ name: label, passed, detail });
    if (!passed) {
      throw new Error(`assertClean(${label}) failed: ${detail}`);
    }
  }

  async assertPresent(target: VdpUiTarget, minCount = 1): Promise<VdpUiQueryResult> {
    const q = normalizeUiTarget(target);
    const res = await this.driver.uiQuery({
      ...(q.testId !== undefined ? { testId: q.testId } : {}),
      ...(q.text !== undefined ? { text: q.text } : {}),
      ...(q.role !== undefined ? { role: q.role } : {}),
      ...(q.view !== undefined ? { view: q.view } : {}),
    });
    const label = `present:${formatUiTarget(target)}`;
    const passed = res.count >= minCount && res.nodes.length >= minCount;
    const detail = `count=${res.count} (expected >= ${minCount})`;
    this.recordedChecks.push({ name: label, passed, detail });
    if (!passed) {
      throw new Error(`assertPresent(${formatUiTarget(target)}) failed: ${detail} on route "${this.activeRoute}"`);
    }
    return res;
  }

  async forThemes(themes: readonly ReviewTheme[] | undefined, fn: (theme: ReviewTheme) => Promise<void>): Promise<void> {
    const list = themes !== undefined && themes.length > 0 ? themes : this.defaultThemes;
    for (const nextTheme of list) {
      await this.theme(nextTheme);
      await fn(nextTheme);
    }
  }

  async shot(
    name: string,
    opts?: { readonly target?: "shell" | "webview"; readonly label?: string; readonly settleMs?: number; readonly view?: string },
  ): Promise<ScenarioShotRecord> {
    const t0 = Date.now();
    await this.driver.settle(opts?.settleMs ?? DEFAULT_SHOT_SETTLE_MS);

    const fileName = sanitizeShotFilename(name);
    const outPath = resolve(this.outDir, fileName);
    mkdirSync(dirname(outPath), { recursive: true });
    const saved = await this.driver.captureScreenshot(outPath, opts?.target ?? "shell");

    const stateInfo = extractShellErrors(await this.driver.getState());
    const shellErrors = [...stateInfo.errors];
    if (saved.bytes <= 0 || !existsSync(outPath)) {
      shellErrors.push(`screenshot missing or empty: ${outPath}`);
    }
    const pageMetrics = this.driver.getMetrics !== undefined ? await this.driver.getMetrics() : null;
    let uiNodeCount = 0;
    try {
      const treeRes = await this.driver.uiGetTree(opts?.view ?? "workbench", 10);
      uiNodeCount = countUiTreeNodes(treeRes.nodes);
    } catch {
      uiNodeCount = 0;
    }

    const record: ScenarioShotRecord = {
      id: basename(fileName, ".png"),
      label: opts?.label ?? basename(fileName, ".png"),
      scenario: this.scenarioId,
      theme: this.activeTheme,
      route: stateInfo.route ?? this.activeRoute,
      path: outPath,
      relPath: fileName,
      width: Math.max(0, Math.round(saved.width)),
      height: Math.max(0, Math.round(saved.height)),
      bytes: saved.bytes,
      durationMs: Math.max(0, Date.now() - t0),
      uiNodeCount,
      lastFrameMs: pageMetrics?.lastFrameMs ?? null,
      shellRoute: stateInfo.route,
      shellErrors,
    };
    this.capturedShots.push(record);
    this.trace(`shot:${record.id}`);
    return record;
  }
}

export interface VdpScenario {
  readonly id: string;
  readonly description: string;
  /** Needs the scripted engine (`pi`): the run starts the app with VIBEVALLEY_TEST_RUNTIMES=1, which serves only it. */
  readonly testRuntimes?: true;
  readonly run: (v: VdpScenarioContext) => Promise<void>;
}

export function defineScenario(def: VdpScenario): VdpScenario {
  return def;
}

export async function runScenarios(
  scenarios: readonly VdpScenario[],
  opts: {
    readonly transport: VdpRpcTransport;
    readonly driver: VdpDriver;
    readonly outDir: string;
    readonly mode: "sandbox" | "attached";
    readonly themes: readonly ReviewTheme[];
    readonly viewport: { readonly width: number; readonly height: number };
    readonly keepGoing?: boolean;
    readonly memory?: VdpMemoryProbe | undefined;
    readonly memoryTrace?: boolean | undefined;
  },
): Promise<ScenarioManifest> {
  const suiteStart = Date.now();
  mkdirSync(opts.outDir, { recursive: true });

  const results: ScenarioResult[] = [];
  let prevSample = opts.memory?.();
  for (const scenario of scenarios) {
    const start = Date.now();
    const startSample = prevSample;
    const ctx = new VdpScenarioContext({
      scenarioId: scenario.id,
      transport: opts.transport,
      driver: opts.driver,
      outDir: opts.outDir,
      themes: opts.themes,
      viewport: opts.viewport,
      memory: opts.memory,
      memoryTrace: opts.memoryTrace,
    });
    let errorMsg: string | null = null;
    try {
      await scenario.run(ctx);
    } catch (err) {
      errorMsg = err instanceof Error ? err.message : String(err);
    }
    const shotErrorCount = ctx.shots.reduce((sum, s) => sum + s.shellErrors.length, 0);
    const failedCheckCount = ctx.checks.filter((c) => !c.passed).length;
    const passed = errorMsg === null && shotErrorCount === 0 && failedCheckCount === 0;
    const endSample = opts.memory?.();
    prevSample = endSample;
    const memoryStartMB = startSample !== undefined ? Math.round(startSample.footprintMB) : undefined;
    const memoryEndMB = endSample !== undefined ? Math.round(endSample.footprintMB) : undefined;
    const memoryDeltaMB = memoryStartMB !== undefined && memoryEndMB !== undefined ? memoryEndMB - memoryStartMB : undefined;
    const heapStartMB = startSample !== undefined ? Math.round(startSample.heapMB) : undefined;
    const heapEndMB = endSample !== undefined ? Math.round(endSample.heapMB) : undefined;
    const heapDeltaMB = heapStartMB !== undefined && heapEndMB !== undefined ? heapEndMB - heapStartMB : undefined;
    const gpuStartMB = startSample?.gpuMB !== undefined ? Math.round(startSample.gpuMB) : undefined;
    const gpuEndMB = endSample?.gpuMB !== undefined ? Math.round(endSample.gpuMB) : undefined;
    const gpuDeltaMB = gpuStartMB !== undefined && gpuEndMB !== undefined ? gpuEndMB - gpuStartMB : undefined;
    const leakSummary = summarizeLeakRun(ctx.leaks);
    results.push({
      id: scenario.id,
      description: scenario.description,
      passed,
      durationMs: Math.max(0, Date.now() - start),
      error: errorMsg,
      shots: [...ctx.shots],
      checks: [...ctx.checks],
      recordings: [...ctx.recordings],
      ...(memoryStartMB !== undefined ? { memoryStartMB } : {}),
      ...(memoryEndMB !== undefined ? { memoryEndMB } : {}),
      ...(memoryDeltaMB !== undefined ? { memoryDeltaMB } : {}),
      ...(heapStartMB !== undefined ? { heapStartMB } : {}),
      ...(heapEndMB !== undefined ? { heapEndMB } : {}),
      ...(heapDeltaMB !== undefined ? { heapDeltaMB } : {}),
      ...(gpuStartMB !== undefined ? { gpuStartMB } : {}),
      ...(gpuEndMB !== undefined ? { gpuEndMB } : {}),
      ...(gpuDeltaMB !== undefined ? { gpuDeltaMB } : {}),
      ...(ctx.leaks.length > 0 ? { leaks: [...ctx.leaks] } : {}),
      ...(leakSummary !== undefined ? { leakSummary } : {}),
      ...(ctx.memoryTrace.length > 0 ? { memoryTrace: [...ctx.memoryTrace] } : {}),
      ...(ctx.perfSummary !== undefined ? { perf: ctx.perfSummary } : {}),
    });
    if (!passed && opts.keepGoing !== true) {
      break;
    }
  }

  const allShots = results.flatMap((r) => r.shots);
  const allChecks = results.flatMap((r) => r.checks);
  const totalRecordings = results.reduce((sum, r) => sum + r.recordings.length, 0);
  const totalErrors = allShots.reduce((sum, s) => sum + s.shellErrors.length, 0);
  const failedChecks = allChecks.filter((c) => !c.passed).length;
  const passedScenarios = results.filter((r) => r.passed).length;
  const totalBytes = allShots.reduce((sum, s) => sum + s.bytes, 0);

  return ScenarioManifestSchema.parse({
    generatedAt: new Date().toISOString(),
    outDir: opts.outDir,
    mode: opts.mode,
    viewport: opts.viewport,
    themes: [...opts.themes],
    durationMs: Math.max(0, Date.now() - suiteStart),
    scenarios: results,
    summary: {
      totalScenarios: results.length,
      passedScenarios,
      totalShots: allShots.length,
      totalChecks: allChecks.length,
      failedChecks,
      totalRecordings,
      totalErrors,
      totalBytes,
      allPassed: passedScenarios === results.length && totalErrors === 0 && failedChecks === 0,
    },
  });
}

export function writeScenarioArtifacts(
  outDir: string,
  manifest: ScenarioManifest,
): {
  readonly manifestPath: string;
  readonly htmlPath: string;
} {
  mkdirSync(outDir, { recursive: true });
  const manifestPath = resolve(outDir, "manifest.json");
  const htmlPath = resolve(outDir, "index.html");
  writeFileSync(manifestPath, `${JSON.stringify(manifest, null, 2)}\n`, "utf8");
  writeFileSync(htmlPath, `${renderScenarioGalleryHtml(manifest)}\n`, "utf8");
  return { manifestPath, htmlPath };
}
