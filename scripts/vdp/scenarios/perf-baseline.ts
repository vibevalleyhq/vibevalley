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

const BootMilestonesSchema = z.object({
  buildProfile: z.string(),
  bundleSource: z.string().nullable().optional(),
  bundleMode: z.string().nullable().optional(),
  bundleBytes: z.number().nullable().optional(),
  bundleLoadMs: z.number().nullable().optional(),
  windowOpenMs: z.number().nullable().optional(),
  firstShellRenderMs: z.number().nullable().optional(),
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
});

const ShellPerfSnapshotSchema = z.object({
  seq: z.number(),
  liveHostedViews: z.number(),
  boot: BootMilestonesSchema,
  resizeCount: z.number(),
  activeFps: z.number().nullable().optional(),
  resizeFps: z.number().nullable().optional(),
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
  readonly maxMs: number;
}

function round2(v: number): number {
  return Math.round(v * 100) / 100;
}

function statsOf(values: readonly number[]): NumericStats {
  if (values.length === 0) {
    return { count: 0, meanMs: 0, p50Ms: 0, p95Ms: 0, maxMs: 0 };
  }
  const sorted = values.toSorted((a, b) => a - b);
  const sum = sorted.reduce((acc, v) => acc + v, 0);
  const n = sorted.length;
  return {
    count: n,
    meanMs: round2(sum / n),
    p50Ms: round2(sorted[Math.floor(n / 2)] ?? 0),
    p95Ms: round2(sorted[Math.min(n - 1, Math.floor(n * 0.95))] ?? 0),
    maxMs: round2(sorted[n - 1] ?? 0),
  };
}

function fmtStat(label: string, s: NumericStats): string {
  if (s.count === 0) return `${label}=n/a`;
  return `${label}=p50:${s.p50Ms}/p95:${s.p95Ms}/max:${s.maxMs}ms(n=${s.count})`;
}

async function readShellPerf(getState: () => Promise<unknown>): Promise<ShellPerfSnapshot> {
  const raw = await getState();
  return ShellStatePerfEnvelopeSchema.parse(raw).perf;
}

const TSX_ROUTES: readonly { readonly route: string; readonly placeTestId: string }[] = [
  { route: "/dashboard", placeTestId: "place-dashboard" },
  { route: "/issues", placeTestId: "place-issues" },
  { route: "/chat", placeTestId: "place-chat" },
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
  [1400, 890],
  [1320, 875],
  [1240, 860],
  [1160, 845],
  [1080, 830],
  [1000, 810],
  [920, 790],
  [1000, 810],
  [1100, 835],
  [1220, 860],
  [1340, 880],
  [1440, 900],
];

export const perfBaselineScenario: VdpScenario = defineScenario({
  id: "perf-baseline",
  description: "End-to-end desktop latency & refresh-rate baseline: cold boot, TSX vs cross-native route switches, and continuous resize sweeps",
  async run(v) {
    // 1. Capture cold-boot milestones right after initial launch.
    const initialPerf = await readShellPerf(() => v.state());
    const boot = initialPerf.boot;
    const bootDetail = [
      `profile=${boot.buildProfile}`,
      `bundle=${boot.bundleSource ?? "?"}/${boot.bundleMode ?? "?"}(${boot.bundleBytes !== null && boot.bundleBytes !== undefined ? `${(boot.bundleBytes / (1024 * 1024)).toFixed(1)}MB` : "?"} in ${boot.bundleLoadMs ?? "?"}ms)`,
      `win=${boot.windowOpenMs ?? "?"}ms`,
      `render=${boot.firstShellRenderMs ?? "?"}ms`,
      `settings=${boot.settingsLoadedMs ?? "?"}ms`,
      `server=${boot.serverReadyMs ?? "?"}ms`,
      `wbReady=${boot.workbenchReadyMs ?? "?"}ms`,
      `wbFirstCommit=${boot.workbenchFirstCommitMs ?? "?"}ms`,
      `wbContent=${boot.workbenchHasContentMs ?? "?"}ms`,
      `blankGap=${boot.bootBlankGapMs ?? 0}ms`,
    ].join(" ");
    v.check("baseline-cold-boot", boot.workbenchReadyMs !== null && boot.workbenchReadyMs !== undefined, bootDetail);

    await v.resize(v.viewport.width, v.viewport.height);
    await v.theme(v.defaultThemes[0] ?? "light");

    // Warm up TSX routes so lazy caches don't skew steady-state switching.
    for (const item of TSX_ROUTES) {
      await v.nav(item.route);
      await v.settle(160);
    }

    // 2. Pure TSX route switching (programmatic nav + real rail clicks).
    const tsxPerfBefore = await v.perf();
    const tsxAfterUiSeq = tsxPerfBefore?.seq ?? 0;
    const tsxHostBefore = await readShellPerf(() => v.state());
    const tsxAfterHostSeq = tsxHostBefore.seq;

    for (let round = 0; round < 2; round++) {
      for (const item of TSX_ROUTES) {
        await v.nav(item.route);
        await v.settle(160);
      }
    }
    // Also exercise real rail clicks across TSX tabs.
    for (const item of TSX_ROUTES) {
      try {
        await v.press(item.placeTestId);
      } catch {
        await v.nav(item.route);
      }
      await v.settle(180);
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
        fmtStat("hostNavCommit", tsxNavCommitStats),
        fmtStat("onGlobalRoute", tsxHandlerStats),
        fmtStat("railClickToRoute", tsxClickStats),
        `liveVMs=${tsxHostAfter.liveHostedViews}`,
      ].join(" | "),
    );
    if (tsxUiSummary !== null) {
      v.recordPerfSummary(tsxUiSummary);
    }

    // 3. Cross-native route switching (TSX <-> Code / Workspace / Farm).
    const nativePerfBefore = await v.perf();
    const nativeAfterUiSeq = nativePerfBefore?.seq ?? 0;
    const nativeHostBefore = await readShellPerf(() => v.state());
    const nativeAfterHostSeq = nativeHostBefore.seq;

    for (let round = 0; round < 2; round++) {
      for (const item of CROSS_NATIVE_ROUTES) {
        await v.nav(item.route);
        await v.settle(260);
      }
    }

    const nativeUiReport = await v.perfSince(nativeAfterUiSeq);
    const nativeUiSummary = nativeUiReport ? summarizePerf(nativeUiReport) : null;
    const nativeHostAfter = await readShellPerf(() => v.state());
    const nativeSwitches = nativeHostAfter.recent.routeSwitches.filter((s) => s.seq > nativeAfterHostSeq);
    const nativeHandlerStats = statsOf(nativeSwitches.map((s) => s.handlerMs));
    const nativeCommitStats = statsOf(nativeSwitches.flatMap((s) => (s.navToCommitMs !== undefined ? [s.navToCommitMs] : [])));
    const peakVms = Math.max(nativeHostAfter.liveHostedViews, ...nativeSwitches.map((s) => s.liveHostedViews));
    v.check(
      "baseline-route-cross-native",
      nativeSwitches.length > 0,
      [
        nativeUiSummary ? formatPerfSummary(nativeUiSummary) : "ui-perf=n/a",
        fmtStat("hostNavCommit", nativeCommitStats),
        fmtStat("onGlobalRoute", nativeHandlerStats),
        `peakVMs=${peakVms}`,
      ].join(" | "),
    );

    // 4. Continuous resize sweeps across 3 representative surfaces.
    const resizeResults: Record<string, unknown> = {};
    for (const target of [
      { id: "tsx-issues", route: "/issues" },
      { id: "hybrid-code", route: "/code" },
      { id: "native-workspace", route: "/workspace" },
    ] as const) {
      await v.nav(target.route);
      await v.settle(320);

      const before = await readShellPerf(() => v.state());
      const afterSeq = before.seq;
      const sweepStarted = performance.now();
      for (const [w, h] of RESIZE_SWEEP) {
        await v.resize(w, h);
        await v.settle(35);
      }
      await v.settle(160);
      const sweepWallMs = round2(performance.now() - sweepStarted);
      const after = await readShellPerf(() => v.state());

      const renderMs = statsOf(after.recent.renderFrames.filter((s) => s.seq > afterSeq).map((s) => s.ms));
      const frameGapMs = statsOf(after.recent.resizeFrameGaps.filter((s) => s.seq > afterSeq).map((s) => s.ms));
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

    const finalPerf = await readShellPerf(() => v.state());
    const report = {
      capturedAt: new Date().toISOString(),
      boot,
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
        peakLiveHostedViews: peakVms,
        samples: nativeSwitches,
      },
      resizeSweeps: resizeResults,
      finalLiveHostedViews: finalPerf.liveHostedViews,
    };

    mkdirSync(v.outDir, { recursive: true });
    writeFileSync(resolve(v.outDir, "perf-baseline.json"), `${JSON.stringify(report, null, 2)}\n`, "utf8");

    await v.assertClean("perf-baseline-clean");
  },
});
