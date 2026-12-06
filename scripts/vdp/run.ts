import { spawnSync } from "node:child_process";
import { existsSync } from "node:fs";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";

import {
  type RunMemory,
  createWsVdpDriver,
  discoverVdpEndpoint,
  ensureUiBundlesBuilt,
  ensureVdpArtifactsBuilt,
  isReviewTheme,
  parsePositiveInt,
  REVIEW_THEMES,
  resolveVdpWorkspacePaths,
  type ReviewTheme,
  VdpWsClient,
  withVdpWsSandbox,
  formatPerfSummary,
  runScenarios,
  type VdpScenario,
  writeScenarioArtifacts,
} from "@vibevalley/vdp";

import {
  DEFAULT_LEAK_THRESHOLD_MB,
  formatLeak,
  formatTraceCategorySummary,
  largestTraceSteps,
  processMemoryProbe,
  readProcessFootprint,
  summarizeTraceCategories,
  type ProcessFootprint,
} from "./memory.ts";
import { listScenarios, SCENARIOS } from "./scenarios/index.ts";
import { createLeaksScenario } from "./scenarios/leaks.ts";

export type VdpBuildMode = "full" | "ui-only" | "skip-build";

/**
 * Debug build footprint ceiling (`phys_footprint` at run end).
 * Live post-#238/#240/#249/#250 measurements: `agent-play` ends at 581–599 MB (heap 109–110 MB, GPU/IOAccelerator ~439 MB),
 * `leaks` (13 routes × 12 visits) ends at 676 MB (heap 231 MB, 0/13 leaking), and `vdp all` ends at 1022 MB (peak 1124 MB,
 * heap 262 MB, driven by Metal `IOAccelerator` readback buffers across 64 shots). Keep at 800 until GPU/screenshot
 * reclamation lands so `leaks` stays green while `vdp all` remains flagged; see issue #234 for the 600 MB target.
 */
export const DEFAULT_MEMORY_BUDGET_MB = 800;

type FootprintTotals = Pick<ProcessFootprint, "currentMB" | "peakMB">;

export function summarizeRunMemory(start: FootprintTotals | undefined, end: FootprintTotals | undefined, budgetMB: number): RunMemory | undefined {
  if (start === undefined || end === undefined) return undefined;
  const round = (mb: number) => Math.round(mb);
  return {
    startMB: round(start.currentMB),
    endMB: round(end.currentMB),
    peakMB: round(Math.max(start.peakMB, end.peakMB)),
    budgetMB,
    overBudget: end.currentMB > budgetMB,
  };
}

export interface VdpRunOptions {
  readonly scenarioIds: readonly string[];
  readonly outDir: string;
  readonly themes: readonly ReviewTheme[];
  readonly width: number;
  readonly height: number;
  readonly buildMode: VdpBuildMode;
  readonly binPath?: string | undefined;
  readonly attach?: string | undefined;
  readonly keepSandbox: boolean;
  readonly keepGoing: boolean;
  /** Warn when the app's footprint after the run exceeds this many MB. */
  readonly memoryBudgetMB: number;
  /** The `leaks` scenario fails a page whose heap grows more than this many MB per visit. */
  readonly leakThresholdMB: number;
  /** Sample the app's memory after every DSL step into each scenario's `memoryTrace`. */
  readonly memoryTrace: boolean;
  readonly open: boolean;
  readonly list: boolean;
  readonly help: boolean;
}

function parseThemes(raw: string): ReviewTheme[] {
  const parts = raw
    .split(",")
    .map((s) => s.trim().toLowerCase())
    .filter(Boolean);
  if (parts.length === 0) {
    throw new Error(`--themes requires at least one theme (${REVIEW_THEMES.join(", ")})`);
  }
  const out: ReviewTheme[] = [];
  for (const part of parts) {
    if (!isReviewTheme(part)) {
      throw new Error(`unsupported theme "${part}" (supported: ${REVIEW_THEMES.join(", ")})`);
    }
    if (!out.includes(part)) out.push(part);
  }
  return out;
}

function parsePositiveMB(flag: string, raw: string): number {
  const value = Number(raw);
  if (raw.trim() === "" || !Number.isFinite(value) || value <= 0) {
    throw new Error(`${flag} requires a positive number of MB, got "${raw}"`);
  }
  return value;
}

export function parseVdpRunArgs(argv: readonly string[], cwd = process.cwd()): VdpRunOptions {
  const scenarioIds: string[] = [];
  let outDir = "/tmp/vv-vdp-out";
  let themes: ReviewTheme[] = [...REVIEW_THEMES];
  let width = 1440;
  let height = 900;
  let buildMode: VdpBuildMode = "full";
  let binPath: string | undefined = process.env.VIBEVALLEY_VDP_BIN?.trim() || undefined;
  let attach: string | undefined;
  let keepSandbox = false;
  let keepGoing = false;
  let memoryBudgetMB = DEFAULT_MEMORY_BUDGET_MB;
  let leakThresholdMB = DEFAULT_LEAK_THRESHOLD_MB;
  let memoryTrace = false;
  let open = false;
  let list = false;
  let help = false;

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i] ?? "";
    if (arg === "--") continue;
    if (arg === "--help" || arg === "-h") {
      help = true;
    } else if (arg === "--list") {
      list = true;
    } else if (arg === "--skip-build") {
      buildMode = "skip-build";
    } else if (arg === "--ui-only") {
      buildMode = "ui-only";
    } else if (arg === "--bin") {
      const next = argv[++i];
      if (!next) throw new Error("--bin requires a path to vibevalley-mac");
      binPath = resolve(cwd, next);
      buildMode = "skip-build";
    } else if (arg.startsWith("--bin=")) {
      const val = arg.slice("--bin=".length);
      if (!val) throw new Error("--bin requires a path to vibevalley-mac");
      binPath = resolve(cwd, val);
      buildMode = "skip-build";
    } else if (arg === "--keep-sandbox") {
      keepSandbox = true;
    } else if (arg === "--keep-going") {
      keepGoing = true;
    } else if (arg === "--memory-budget") {
      memoryBudgetMB = parsePositiveInt("--memory-budget", argv[++i] ?? "");
    } else if (arg.startsWith("--memory-budget=")) {
      memoryBudgetMB = parsePositiveInt("--memory-budget", arg.slice("--memory-budget=".length));
    } else if (arg === "--leak-threshold") {
      leakThresholdMB = parsePositiveMB("--leak-threshold", argv[++i] ?? "");
    } else if (arg.startsWith("--leak-threshold=")) {
      leakThresholdMB = parsePositiveMB("--leak-threshold", arg.slice("--leak-threshold=".length));
    } else if (arg === "--memory-trace") {
      memoryTrace = true;
    } else if (arg === "--open") {
      open = true;
    } else if (arg === "--out") {
      const next = argv[++i];
      if (!next) throw new Error("--out requires a directory path");
      outDir = resolve(cwd, next);
    } else if (arg.startsWith("--out=")) {
      const val = arg.slice("--out=".length);
      if (!val) throw new Error("--out requires a directory path");
      outDir = resolve(cwd, val);
    } else if (arg === "--themes") {
      const next = argv[++i];
      if (!next) throw new Error("--themes requires a comma-separated list");
      themes = parseThemes(next);
    } else if (arg.startsWith("--themes=")) {
      themes = parseThemes(arg.slice("--themes=".length));
    } else if (arg === "--width") {
      const next = argv[++i];
      if (!next) throw new Error("--width requires a pixel value");
      width = parsePositiveInt("--width", next);
    } else if (arg.startsWith("--width=")) {
      width = parsePositiveInt("--width", arg.slice("--width=".length));
    } else if (arg === "--height") {
      const next = argv[++i];
      if (!next) throw new Error("--height requires a pixel value");
      height = parsePositiveInt("--height", next);
    } else if (arg.startsWith("--height=")) {
      height = parsePositiveInt("--height", arg.slice("--height=".length));
    } else if (arg === "--attach") {
      const next = argv[++i];
      if (!next) throw new Error("--attach requires a sandbox home path or ws:// URL");
      attach = next;
    } else if (arg.startsWith("--attach=")) {
      const val = arg.slice("--attach=".length);
      if (!val) throw new Error("--attach requires a sandbox home path or ws:// URL");
      attach = val;
    } else if (arg.startsWith("-")) {
      throw new Error(`unknown option "${arg}" (run with --help for usage)`);
    } else {
      scenarioIds.push(arg);
    }
  }

  return {
    scenarioIds: scenarioIds.length > 0 ? scenarioIds : ["note"],
    outDir,
    themes,
    width,
    height,
    buildMode,
    ...(binPath !== undefined ? { binPath } : {}),
    ...(attach !== undefined ? { attach } : {}),
    keepSandbox,
    keepGoing,
    memoryBudgetMB,
    leakThresholdMB,
    memoryTrace,
    open,
    list,
    help,
  };
}

/** Measurement-only scenarios are excluded from `all`; name them explicitly to run them. */
const MEASUREMENT_ONLY_SCENARIOS = new Set(["leaks", "route-switch", "perf-baseline"]);

export function resolveRequestedScenarios(ids: readonly string[], leakThresholdMB: number = DEFAULT_LEAK_THRESHOLD_MB): VdpScenario[] {
  if (ids.length === 1 && ids[0] === "all") {
    return listScenarios().filter((s) => !MEASUREMENT_ONLY_SCENARIOS.has(s.id));
  }
  const resolved: VdpScenario[] = [];
  for (const id of ids) {
    const found = id === "leaks" ? createLeaksScenario(leakThresholdMB) : SCENARIOS[id];
    if (found === undefined) {
      const available = listScenarios()
        .map((s) => s.id)
        .join(", ");
      throw new Error(`unknown VDP scenario "${id}" (available: ${available}, all)`);
    }
    resolved.push(found);
  }
  return resolved;
}

function printHelp(): void {
  const available = listScenarios()
    .map((s) => `  ${s.id.padEnd(14)} ${s.description}`)
    .join("\n");
  console.log(`Usage: vp run vdp [scenario...] [options]

Scenarios (default: note):
${available}
  all            Run every scenario except leaks and route-switch sequentially on one connection

Options:
  --out <dir>          Output directory for PNGs, manifest.json, and index.html (default: /tmp/vv-vdp-out)
  --themes <list>      Comma-separated themes: light,dark (default: light,dark)
  --width <px>         Viewport width (default: 1440)
  --height <px>        Viewport height (default: 900)
  --ui-only            Rebuild only apps/mac/ui via nsh (~3s) and reuse compiled vibevalley-mac binary
  --skip-build         Skip both Cargo and nsh builds
  --bin <path>         Run VDP against a specific vibevalley-mac binary (implies --skip-build)
  --attach <target>    Attach to an existing sandbox home dir or ws:// URL instead of booting a new app
  --keep-sandbox       Preserve temporary sandbox directory after completion
  --keep-going         Continue remaining scenarios if one fails
  --memory-budget <MB> Warn when the app footprint after the run exceeds this (default: ${DEFAULT_MEMORY_BUDGET_MB})
  --leak-threshold <MB> Fail a leaks page whose heap grows more than this per visit (default: ${DEFAULT_LEAK_THRESHOLD_MB})
  --memory-trace       Sample footprint and heap after every DSL step into manifest scenarios[].memoryTrace
  --open               Open index.html in the default viewer/Finder after capture
  --list               Print registered scenarios and exit
  -h, --help           Show this help message`);
}

function resolveAttachedEndpoint(attach: string) {
  if (attach.startsWith("ws://") || attach.startsWith("wss://") || attach.startsWith("http://") || attach.startsWith("https://")) {
    return discoverVdpEndpoint({ url: attach });
  }
  return discoverVdpEndpoint({ home: attach });
}

async function main(argv: readonly string[]): Promise<void> {
  const opts = parseVdpRunArgs(argv);
  if (opts.help) {
    printHelp();
    return;
  }
  if (opts.list) {
    for (const s of listScenarios()) {
      console.log(`${s.id}\t${s.description}`);
    }
    return;
  }

  const scenarios = resolveRequestedScenarios(opts.scenarioIds, opts.leakThresholdMB);
  const root = resolve(import.meta.dirname, "../..");
  const resolvedPaths = resolveVdpWorkspacePaths(root);
  const paths = opts.binPath !== undefined ? { ...resolvedPaths, macBin: opts.binPath } : resolvedPaths;
  const viewport = { width: opts.width, height: opts.height };

  if (opts.attach === undefined) {
    if (opts.buildMode === "ui-only") {
      if (!existsSync(paths.macBin)) {
        throw new Error(`--ui-only requires an already-built binary at ${paths.macBin}`);
      }
      console.log("vdp: rebuilding hosted UI bundles via nsh (--ui-only)...");
      ensureUiBundlesBuilt(paths);
    } else if (opts.buildMode === "full") {
      console.log("vdp: building UI bundles and vibevalley-mac --features shot...");
      ensureVdpArtifactsBuilt(paths, { skipBuild: false });
    } else if (!existsSync(paths.macBin)) {
      throw new Error(`--skip-build requires an already-built binary at ${paths.macBin}`);
    }
  }

  const manifest =
    opts.attach !== undefined
      ? await (async () => {
          const endpoint = resolveAttachedEndpoint(opts.attach ?? "");
          const client = await VdpWsClient.connect(endpoint, 10_000);
          try {
            const driver = createWsVdpDriver(client);
            return await runScenarios(scenarios, {
              transport: client,
              driver,
              outDir: opts.outDir,
              mode: "attached",
              themes: opts.themes,
              viewport,
              keepGoing: opts.keepGoing,
            });
          } finally {
            client.close();
          }
        })()
      : await withVdpWsSandbox(
          {
            prefix: "vv-vdp-dsl-",
            logTag: "vdp",
            paths,
            outDir: opts.outDir,
            keepSandbox: opts.keepSandbox,
            requireWorkbenchReady: true,
            ...(scenarios.some((s) => s.testRuntimes === true || s.id === "perf-baseline")
              ? {
                  extraEnv: {
                    ...(scenarios.some((s) => s.testRuntimes === true) ? { VIBEVALLEY_TEST_RUNTIMES: "1" } : {}),
                    ...(scenarios.some((s) => s.id === "perf-baseline")
                      ? { VIBEVALLEY_PERF_TRACE: "1", VIBEVALLEY_PERF_OUT: resolve(opts.outDir, "perf-trace.json") }
                      : {}),
                  },
                }
              : {}),
          },
          async ({ client, driver, pid }) => {
            const start = pid === undefined ? undefined : readProcessFootprint(pid);
            const result = await runScenarios(scenarios, {
              memory: start === undefined || pid === undefined ? undefined : processMemoryProbe(pid),
              memoryTrace: opts.memoryTrace,
              transport: client,
              driver,
              outDir: opts.outDir,
              mode: "sandbox",
              themes: opts.themes,
              viewport,
              keepGoing: opts.keepGoing,
            });
            const end = pid === undefined ? undefined : readProcessFootprint(pid);
            const memory = summarizeRunMemory(start, end, opts.memoryBudgetMB);
            return memory === undefined ? result : { ...result, memory };
          },
        );

  const { manifestPath, htmlPath } = writeScenarioArtifacts(opts.outDir, manifest);
  const sec = (manifest.durationMs / 1000).toFixed(2);
  console.log(
    `vdp: ${manifest.summary.passedScenarios}/${manifest.summary.totalScenarios} scenario(s) passed, ` +
      `${manifest.summary.totalShots} shots, ${manifest.summary.totalErrors} shell errors in ${sec}s`,
  );
  if (manifest.memory !== undefined) {
    const m = manifest.memory;
    const line = `vdp: memory ${m.startMB} MB at start -> ${m.endMB} MB at end (peak ${m.peakMB} MB, budget ${m.budgetMB} MB)`;
    if (m.overBudget) console.warn(`${line} — OVER BUDGET`);
    else console.log(line);
  }
  for (const s of manifest.scenarios) {
    if (s.memoryEndMB !== undefined) {
      const deltaPart = s.memoryDeltaMB !== undefined ? ` (${s.memoryDeltaMB >= 0 ? "+" : ""}${s.memoryDeltaMB} MB)` : "";
      const heapPart = s.heapEndMB !== undefined ? `, heap ${s.heapEndMB} MB` : "";
      const gpuPart = s.gpuEndMB !== undefined ? `, gpu ${s.gpuEndMB} MB` : "";
      console.log(`vdp: memory after ${s.id.padEnd(12)} ${s.memoryEndMB} MB${deltaPart}${heapPart}${gpuPart}`);
    }
    if (s.perf !== undefined) console.log(`vdp: perf ${s.id.padEnd(13)} ${formatPerfSummary(s.perf)}`);
    if (s.id === "perf-baseline") {
      for (const chk of s.checks) {
        if (chk.name.startsWith("baseline-")) console.log(`vdp: ${chk.name.padEnd(28)} ${chk.detail}`);
      }
    }
    if (s.leakSummary !== undefined) {
      const ls = s.leakSummary;
      const worstPart =
        ls.worstRoute !== null && ls.worstMbPerVisit !== null
          ? `, worst ${ls.worstRoute} ${ls.worstMbPerVisit >= 0 ? "+" : ""}${ls.worstMbPerVisit.toFixed(2)} MB/visit`
          : "";
      const summaryLine = `vdp: leaks summary ${ls.passedRoutes}/${ls.totalRoutes} routes within ${ls.thresholdMB} MB/visit (${ls.leakingRoutes} leaking${worstPart})`;
      if (ls.leakingRoutes > 0) console.warn(summaryLine);
      else console.log(summaryLine);
    }
    for (const leak of s.leaks ?? []) {
      const line = `vdp: leak ${leak.name.padEnd(13)} ${formatLeak(leak)}`;
      if (leak.passed) console.log(line);
      else console.warn(`${line} — LEAKING`);
    }
    if (s.id === "leaks" && s.leaks === undefined) console.warn("vdp: leaks SKIPPED — no memory probe (attached mode or footprint unavailable)");
    const trace = s.memoryTrace ?? [];
    if (trace.length > 0) {
      const baseline =
        s.memoryStartMB !== undefined && s.heapStartMB !== undefined ? { footprintMB: s.memoryStartMB, heapMB: s.heapStartMB, gpuMB: s.gpuStartMB } : undefined;
      const categories = summarizeTraceCategories(trace, baseline);
      if (categories.length > 0) {
        console.log(`vdp: trace-summary ${s.id} ${formatTraceCategorySummary(categories)}`);
      }
      for (const step of largestTraceSteps(trace, 12, baseline)) {
        const heapDelta = `${step.heapDeltaMB >= 0 ? "+" : ""}${step.heapDeltaMB} MB`;
        const gpuPart =
          step.gpuMB !== undefined
            ? `, gpu ${step.gpuMB} MB${step.gpuDeltaMB !== undefined ? ` (${step.gpuDeltaMB >= 0 ? "+" : ""}${step.gpuDeltaMB} MB)` : ""}`
            : "";
        console.log(`vdp: trace ${s.id} +${step.deltaMB} MB -> ${step.footprintMB} MB (heap ${step.heapMB} MB (${heapDelta})${gpuPart}) after ${step.step}`);
      }
    }
  }
  console.log(`vdp: manifest -> ${manifestPath}`);
  console.log(`vdp: gallery  -> ${htmlPath}`);

  if (opts.open) {
    spawnSync("open", [htmlPath], { stdio: "ignore" });
  }

  if (!manifest.summary.allPassed) {
    for (const s of manifest.scenarios) {
      if (!s.passed) {
        console.error(`vdp: FAILED ${s.id}: ${s.error ?? "shell/check errors recorded"}`);
      }
    }
    process.exit(1);
  }
}

const isEntrypoint = process.argv[1] !== undefined && resolve(process.argv[1]) === fileURLToPath(import.meta.url);
if (isEntrypoint) {
  main(process.argv.slice(2)).catch((err) => {
    console.error(err instanceof Error ? err.message : String(err));
    process.exit(1);
  });
}
