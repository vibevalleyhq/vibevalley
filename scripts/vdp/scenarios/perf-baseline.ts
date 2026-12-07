import { mkdirSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";

import { z } from "zod";

import { defineScenario, formatPerfSummary, summarizePerf, type VdpScenario } from "@vibevalley/vdp";

const TimedSampleSchema = z.object({
  seq: z.number(),
  ms: z.number(),
  label: z.string().optional(),
});

const RouteSwitchSampleSchema = z.object({
  seq: z.number(),
  route: z.string(),
  surface: z.string(),
  clickToRouteMs: z.number().optional(),
  handlerMs: z.number(),
  navToCommitMs: z.number().optional(),
  liveHostedViews: z.number(),
});

const HitchRecordSchema = z.object({
  seq: z.number(),
  atMs: z.number(),
  category: z.string(),
  name: z.string(),
  durationMs: z.number(),
  thresholdMs: z.number(),
  context: z.unknown().optional(),
});

const BootMilestonesSchema = z.object({
  buildProfile: z.string(),
  bundleSource: z.string().nullable().optional(),
  bundleMode: z.string().nullable().optional(),
  bundleBytes: z.number().nullable().optional(),
  bundleLoadMs: z.number().nullable().optional(),
  windowOpenMs: z.number().nullable().optional(),
  firstShellRenderMs: z.number().nullable().optional(),
  firstFramePaintedMs: z.number().nullable().optional(),
  openingArtReadyMs: z.number().nullable().optional(),
  settingsLoadedMs: z.number().nullable().optional(),
  settingsThemeFlipped: z.boolean().optional(),
  settingsRouteRedirected: z.boolean().optional(),
  settingsSavedRoute: z.string().nullable().optional(),
  serverReadyMs: z.number().nullable().optional(),
  workbenchReadyMs: z.number().nullable().optional(),
  workbenchFirstCommitMs: z.number().nullable().optional(),
  workbenchHasContentMs: z.number().nullable().optional(),
  openingDismissedMs: z.number().nullable().optional(),
  hadContentAtDismiss: z.boolean().nullable().optional(),
  bootBlankGapMs: z.number().nullable().optional(),
  stageDurationsMs: z.record(z.string(), z.number()).optional(),
  stageMarksMs: z.record(z.string(), z.number()).optional(),
});

const StatSummarySchema = z.object({
  count: z.number(),
  meanMs: z.number(),
  p50Ms: z.number(),
  p95Ms: z.number(),
  p99Ms: z.number(),
  maxMs: z.number(),
  onePctLowFps: z.number().nullable().optional(),
  hitchPct: z.number().nullable().optional(),
});

const HitchOffenderSchema = z.object({
  seq: z.number(),
  kind: z.string(),
  label: z.string(),
  ms: z.number(),
  route: z.string(),
  atMs: z.number(),
  severe: z.boolean(),
});

const ResponsivenessSchema = z.object({
  status: z.string(),
  activeRoute: z.string(),
  hitchCount50ms: z.number(),
  severeFreezeCount200ms: z.number(),
  inputToPaint: StatSummarySchema,
  heartbeatStalls: StatSummarySchema,
  slowHostOps: StatSummarySchema,
  recentOffenders: z.array(HitchOffenderSchema),
});

const ShellPerfSnapshotSchema = z.object({
  seq: z.number(),
  liveHostedViews: z.number(),
  boot: BootMilestonesSchema,
  resizeCount: z.number(),
  activeFps: z.number().nullable().optional(),
  resizeFps: z.number().nullable().optional(),
  responsiveness: ResponsivenessSchema.optional(),
  nshFps: z.array(z.string()).optional(),
  hitches: z.array(HitchRecordSchema).optional(),
  timelineEvents: z.number().optional(),
  recent: z.object({
    renderFrames: z.array(TimedSampleSchema),
    resizeFrameGaps: z.array(TimedSampleSchema),
    resizeToCommit: z.array(TimedSampleSchema),
    resizeToViewportSync: z.array(TimedSampleSchema),
    routeSwitches: z.array(RouteSwitchSampleSchema),
  }),
});

const ShellStatePerfEnvelopeSchema = z.object({
  perf: ShellPerfSnapshotSchema,
});

type ShellPerfSnapshot = z.infer<typeof ShellPerfSnapshotSchema>;

interface NumericStats {
  readonly count: number;
  readonly meanMs: number;
  readonly p50Ms: number;
  readonly p95Ms: number;
  readonly p99Ms: number;
  readonly maxMs: number;
  readonly onePctLowFps: number | null;
  readonly hitchPct: number | null;
}

function round2(v: number): number {
  return Math.round(v * 100) / 100;
}

function statsOf(values: readonly number[], hitchBudgetMs?: number): NumericStats {
  if (values.length === 0) {
    return { count: 0, meanMs: 0, p50Ms: 0, p95Ms: 0, p99Ms: 0, maxMs: 0, onePctLowFps: null, hitchPct: null };
  }
  const sorted = values.toSorted((a, b) => a - b);
  const sum = sorted.reduce((acc, v) => acc + v, 0);
  const n = sorted.length;
  const p50 = sorted[Math.floor(n * 0.5)] ?? 0;
  const p95 = sorted[Math.min(n - 1, Math.floor(n * 0.95))] ?? 0;
  const p99 = sorted[Math.min(n - 1, Math.floor(n * 0.99))] ?? 0;
  const max = sorted[n - 1] ?? 0;
  const onePctLowFps = hitchBudgetMs !== undefined && p99 > 0 ? round2(1_000 / p99) : null;
  const hitchPct = hitchBudgetMs !== undefined ? round2((sorted.filter((v) => v > hitchBudgetMs).length / n) * 100) : null;
  return {
    count: n,
    meanMs: round2(sum / n),
    p50Ms: round2(p50),
    p95Ms: round2(p95),
    p99Ms: round2(p99),
    maxMs: round2(max),
    onePctLowFps,
    hitchPct,
  };
}

function fmtStat(label: string, s: NumericStats): string {
  if (s.count === 0) return `${label}=n/a`;
  const tail = s.hitchPct !== null ? ` hitch=${s.hitchPct}% 1%low=${s.onePctLowFps ?? "n/a"}fps` : "";
  return `${label}=p50:${s.p50Ms}/p95:${s.p95Ms}/max:${s.maxMs}ms(n=${s.count}${tail})`;
}

async function readShellPerf(getState: () => Promise<unknown>): Promise<ShellPerfSnapshot> {
  const raw = await getState();
  return ShellStatePerfEnvelopeSchema.parse(raw).perf;
}

const TSX_ROUTES: readonly { readonly route: string; readonly placeTestId: string }[] = [
  { route: "/dashboard", placeTestId: "place-dashboard" },
  { route: "/issues", placeTestId: "place-issues" },
  { route: "/chat", placeTestId: "place-chat" },
  { route: "/video", placeTestId: "place-video" },
  { route: "/library", placeTestId: "place-content" },
  { route: "/settings", placeTestId: "place-settings" },
];

const CROSS_NATIVE_ROUTES: readonly { readonly route: string; readonly placeTestId: string }[] = [
  { route: "/issues", placeTestId: "place-issues" },
  { route: "/code", placeTestId: "place-code" },
  { route: "/workspace", placeTestId: "place-workspace" },
  { route: "/farm", placeTestId: "place-farm" },
  { route: "/issues", placeTestId: "place-issues" },
];

const RESIZE_SWEEP: readonly (readonly [number, number])[] = [
  [1420, 895],
  [1380, 890],
  [1340, 882],
  [1300, 875],
  [1260, 868],
  [1220, 860],
  [1180, 852],
  [1140, 844],
  [1100, 836],
  [1060, 828],
  [1020, 818],
  [980, 808],
  [940, 798],
  [1000, 812],
  [1080, 830],
  [1160, 848],
  [1240, 864],
  [1320, 880],
  [1400, 892],
  [1440, 900],
];

export const perfBaselineScenario: VdpScenario = defineScenario({
  id: "perf-baseline",
  description: "End-to-end UX Vitals baseline: cold boot stage breakdown, real rail clicks, cross-native switches, and rapid resize sweeps",
  async run(v) {
    // 1. Capture cold-boot milestones & granular startup stage breakdown immediately.
    const initialPerf = await readShellPerf(() => v.state());
    const boot = initialPerf.boot;
    const stagesSummary = Object.entries(boot.stageDurationsMs ?? {})
      .toSorted((a, b) => b[1] - a[1])
      .slice(0, 6)
      .map(([k, ms]) => `${k}:${ms}ms`)
      .join(",");
    const bootDetail = [
      `profile=${boot.buildProfile}`,
      `bundle=${boot.bundleSource ?? "?"}/${boot.bundleMode ?? "?"}(${boot.bundleLoadMs ?? "?"}ms)`,
      `win=${boot.windowOpenMs ?? "?"}ms`,
      `render=${boot.firstShellRenderMs ?? "?"}ms`,
      `paint=${boot.firstFramePaintedMs ?? "?"}ms`,
      `server=${boot.serverReadyMs ?? "?"}ms`,
      `wbReady=${boot.workbenchReadyMs ?? "?"}ms`,
      `wbFirstCommit=${boot.workbenchFirstCommitMs ?? "?"}ms`,
      `wbContent=${boot.workbenchHasContentMs ?? "?"}ms`,
      stagesSummary ? `topStages=[${stagesSummary}]` : "",
    ]
      .filter(Boolean)
      .join(" ");
    v.check("baseline-cold-boot", boot.workbenchReadyMs !== null && boot.workbenchReadyMs !== undefined, bootDetail);

    await v.resize(v.viewport.width, v.viewport.height);
    await v.theme(v.defaultThemes[0] ?? "light");

    // Warm up TSX routes so lazy caches don't skew steady-state switching.
    for (const item of TSX_ROUTES) {
      await v.nav(item.route);
      await v.settle(140);
    }

    // 2. Pure TSX route switching: programmatic nav + real GPUI mouse clicks on the left Rail.
    const tsxPerfBefore = await v.perf();
    const tsxAfterUiSeq = tsxPerfBefore?.seq ?? 0;
    const tsxHostBefore = await readShellPerf(() => v.state());
    const tsxAfterHostSeq = tsxHostBefore.seq;

    for (const item of TSX_ROUTES) {
      await v.nav(item.route);
      await v.settle(140);
    }
    for (let round = 0; round < 2; round++) {
      for (const item of TSX_ROUTES) {
        try {
          await v.clickTestId(item.placeTestId);
        } catch {
          await v.nav(item.route);
        }
        await v.settle(160);
      }
    }

    const tsxUiReport = await v.perfSince(tsxAfterUiSeq);
    const tsxUiSummary = tsxUiReport ? summarizePerf(tsxUiReport) : null;
    const tsxHostAfter = await readShellPerf(() => v.state());
    const tsxSwitches = tsxHostAfter.recent.routeSwitches.filter((s) => s.seq > tsxAfterHostSeq);
    const tsxHandlerStats = statsOf(tsxSwitches.map((s) => s.handlerMs));
    const tsxNavCommitStats = statsOf(tsxSwitches.flatMap((s) => (s.navToCommitMs !== undefined ? [s.navToCommitMs] : [])));
    const tsxClickStats = statsOf(tsxSwitches.flatMap((s) => (s.clickToRouteMs !== undefined ? [s.clickToRouteMs] : [])));
    v.check(
      "baseline-route-tsx",
      tsxSwitches.length > 0,
      [
        tsxUiSummary ? formatPerfSummary(tsxUiSummary) : "ui-perf=n/a",
        fmtStat("railClick->route", tsxClickStats),
        fmtStat("hostNavCommit", tsxNavCommitStats),
        fmtStat("onGlobalRoute", tsxHandlerStats),
        `liveVMs=${tsxHostAfter.liveHostedViews}`,
      ].join(" | "),
    );
    if (tsxUiSummary !== null) {
      v.recordPerfSummary(tsxUiSummary);
    }

    // 3. Cross-native route switching (TSX <-> Code / Workspace / Farm) via real rail clicks.
    const nativePerfBefore = await v.perf();
    const nativeAfterUiSeq = nativePerfBefore?.seq ?? 0;
    const nativeHostBefore = await readShellPerf(() => v.state());
    const nativeAfterHostSeq = nativeHostBefore.seq;

    for (let round = 0; round < 2; round++) {
      for (const item of CROSS_NATIVE_ROUTES) {
        try {
          await v.clickTestId(item.placeTestId);
        } catch {
          await v.nav(item.route);
        }
        await v.settle(240);
      }
    }

    const nativeUiReport = await v.perfSince(nativeAfterUiSeq);
    const nativeUiSummary = nativeUiReport ? summarizePerf(nativeUiReport) : null;
    const nativeHostAfter = await readShellPerf(() => v.state());
    const nativeSwitches = nativeHostAfter.recent.routeSwitches.filter((s) => s.seq > nativeAfterHostSeq);
    const nativeHandlerStats = statsOf(nativeSwitches.map((s) => s.handlerMs));
    const nativeClickStats = statsOf(nativeSwitches.flatMap((s) => (s.clickToRouteMs !== undefined ? [s.clickToRouteMs] : [])));
    const nativeCommitStats = statsOf(nativeSwitches.flatMap((s) => (s.navToCommitMs !== undefined ? [s.navToCommitMs] : [])));
    const peakVms = Math.max(nativeHostAfter.liveHostedViews, ...nativeSwitches.map((s) => s.liveHostedViews));
    v.check(
      "baseline-route-cross-native",
      nativeSwitches.length > 0,
      [
        nativeUiSummary ? formatPerfSummary(nativeUiSummary) : "ui-perf=n/a",
        fmtStat("railClick->route", nativeClickStats),
        fmtStat("hostNavCommit", nativeCommitStats),
        fmtStat("onGlobalRoute", nativeHandlerStats),
        `peakVMs=${peakVms}`,
      ].join(" | "),
    );

    // 4. 60Hz-paced drag-resize sweeps (~16ms per step) across 3 surfaces so GPUI paints real frames per step.
    const resizeResults: Record<string, unknown> = {};
    for (const target of [
      { id: "tsx-issues", route: "/issues" },
      { id: "tsx-video", route: "/video" },
      { id: "hybrid-code", route: "/code" },
      { id: "native-workspace", route: "/workspace" },
    ] as const) {
      await v.nav(target.route);
      await v.settle(280);

      const before = await readShellPerf(() => v.state());
      const afterSeq = before.seq;
      const sweepStarted = performance.now();
      for (const [w, h] of RESIZE_SWEEP) {
        await v.resize(w, h);
        await v.settle(16);
      }
      await v.settle(160);
      const sweepWallMs = round2(performance.now() - sweepStarted);
      const after = await readShellPerf(() => v.state());

      const renderMs = statsOf(after.recent.renderFrames.filter((s) => s.seq > afterSeq).map((s) => s.ms));
      const frameGapMs = statsOf(
        after.recent.resizeFrameGaps.filter((s) => s.seq > afterSeq).map((s) => s.ms),
        25.0,
      );
      const resizeToCommitMs = statsOf(after.recent.resizeToCommit.filter((s) => s.seq > afterSeq).map((s) => s.ms));
      const resizeToViewportSyncMs = statsOf(after.recent.resizeToViewportSync.filter((s) => s.seq > afterSeq).map((s) => s.ms));
      const estFps = frameGapMs.meanMs > 0 ? round2(1_000 / frameGapMs.meanMs) : null;

      resizeResults[target.id] = {
        route: target.route,
        steps: RESIZE_SWEEP.length,
        sweepWallMs,
        liveHostedViews: after.liveHostedViews,
        estFps,
        shellRender: renderMs,
        resizeFrameGap: frameGapMs,
        resizeToCommit: resizeToCommitMs,
        resizeToViewportSync: resizeToViewportSyncMs,
      };

      v.check(
        `baseline-resize-${target.id}`,
        renderMs.count > 0,
        [
          `fps~=${estFps ?? "n/a"}`,
          fmtStat("shellRender", renderMs),
          fmtStat("frameGap", frameGapMs),
          fmtStat("resize->wbCommit", resizeToCommitMs),
          fmtStat("resize->vpSync", resizeToViewportSyncMs),
          `liveVMs=${after.liveHostedViews}`,
        ].join(" | "),
      );
    }

    // 5. Verify idle workspace QuickJS VMs (sidebar + inspector) reclaim cleanly after leaving `/workspace`.
    await v.nav("/issues");
    await v.settle(5_600);
    const finalPerf = await readShellPerf(() => v.state());
    v.check("baseline-vm-reclaim", finalPerf.liveHostedViews <= 1, `finalLiveVMs=${finalPerf.liveHostedViews} (peak=${peakVms})`);
    const hitches = finalPerf.hitches ?? [];
    const nshFps = finalPerf.nshFps ?? [];
    const resp = finalPerf.responsiveness;
    const topOffenders = (resp?.recentOffenders ?? [])
      .toSorted((a, b) => b.ms - a.ms)
      .slice(0, 5)
      .map((o) => `${o.kind}:${o.label}@${o.route}=${o.ms}ms`)
      .join(", ");
    v.check(
      "baseline-responsiveness",
      true,
      resp
        ? `status=${resp.status} hitches50=${resp.hitchCount50ms} freezes200=${resp.severeFreezeCount200ms} inputP95=${resp.inputToPaint.p95Ms}ms/max=${resp.inputToPaint.maxMs}ms(n=${resp.inputToPaint.count}) heartbeatMax=${resp.heartbeatStalls.maxMs}ms(n=${resp.heartbeatStalls.count}) slowOps=${resp.slowHostOps.count}${topOffenders ? ` top=[${topOffenders}]` : ""}`
        : "responsiveness=n/a",
    );
    v.check(
      "baseline-hitches-and-nsh",
      true,
      `hitches=${hitches.length} nshFpsSamples=${nshFps.length} timelineEvents=${finalPerf.timelineEvents ?? 0}${nshFps.length > 0 ? ` lastNsh="${nshFps.at(-1)}"` : ""}`,
    );

    const report = {
      capturedAt: new Date().toISOString(),
      boot,
      responsiveness: resp ?? null,
      tsxRoutes: {
        uiPerf: tsxUiSummary,
        onGlobalRoute: tsxHandlerStats,
        hostNavCommit: tsxNavCommitStats,
        railClickToRoute: tsxClickStats,
        samples: tsxSwitches,
      },
      crossNativeRoutes: {
        uiPerf: nativeUiSummary,
        onGlobalRoute: nativeHandlerStats,
        hostNavCommit: nativeCommitStats,
        railClickToRoute: nativeClickStats,
        peakLiveHostedViews: peakVms,
        samples: nativeSwitches,
      },
      resizeSweeps: resizeResults,
      nshFps,
      hitches,
      timelineEvents: finalPerf.timelineEvents ?? 0,
      finalLiveHostedViews: finalPerf.liveHostedViews,
    };

    mkdirSync(v.outDir, { recursive: true });
    writeFileSync(resolve(v.outDir, "perf-baseline.json"), `${JSON.stringify(report, null, 2)}\n`, "utf8");

    await v.assertClean("perf-baseline-clean");
  },
});
