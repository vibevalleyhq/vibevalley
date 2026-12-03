import { defineScenario, type VdpScenario, type VdpScenarioContext } from "@vibevalley/vdp";

import { seedNoteShowcase } from "../fixtures/note.ts";
import { DEFAULT_LEAK_THRESHOLD_MB, formatLeak, summarizeLeak } from "../memory.ts";

/** A page that mounts nothing from the measured routes, visited between every two visits so each visit is a full mount + unmount. */
const NEUTRAL_ROUTE = "/agents";
/** Visits before the first sample: lazy caches (fonts, icons, syntax grammars, images) fill on the first mounts and are not leaks. */
const WARMUP_VISITS = 2;
const MEASURED_VISITS = 10;
const DWELL_MS = 1000;
const NEUTRAL_DWELL_MS = 500;
/** Dropped views are freed within about a second of leaving the page; the canvas note gives its memory back later still, during the next routes. */
const QUIESCE_MS = 1500;

export interface LeaksScenarioOptions {
  readonly thresholdMB?: number;
  readonly routes?: readonly (readonly [name: string, route: string])[];
  readonly warmupVisits?: number;
  readonly measuredVisits?: number;
  readonly dwellMs?: number;
  readonly neutralDwellMs?: number;
  readonly quiesceMs?: number;
}

async function visit(
  v: VdpScenarioContext,
  route: string,
  times: number,
  timing: { readonly dwellMs: number; readonly neutralDwellMs: number; readonly quiesceMs: number },
): Promise<void> {
  for (let i = 0; i < times; i++) {
    await v.nav(route);
    await v.settle(timing.dwellMs);
    await v.nav(NEUTRAL_ROUTE);
    await v.settle(timing.neutralDwellMs);
  }
  await v.settle(timing.quiesceMs);
}

export function createLeaksScenario(thresholdOrOpts: number | LeaksScenarioOptions = DEFAULT_LEAK_THRESHOLD_MB): VdpScenario {
  const opts: LeaksScenarioOptions = typeof thresholdOrOpts === "number" ? { thresholdMB: thresholdOrOpts } : thresholdOrOpts;
  const thresholdMB = opts.thresholdMB ?? DEFAULT_LEAK_THRESHOLD_MB;
  const warmupVisits = opts.warmupVisits ?? WARMUP_VISITS;
  const measuredVisits = opts.measuredVisits ?? MEASURED_VISITS;
  const timing = {
    dwellMs: opts.dwellMs ?? DWELL_MS,
    neutralDwellMs: opts.neutralDwellMs ?? NEUTRAL_DWELL_MS,
    quiesceMs: opts.quiesceMs ?? QUIESCE_MS,
  };

  return defineScenario({
    id: "leaks",
    description: `Heap growth per visit for 13 pages (${warmupVisits} warm-up + ${measuredVisits} measured visits each); needs a sandbox run`,
    async run(v) {
      const probe = v.memory;
      if (probe === undefined) {
        v.check("leaks-skipped", true, "skipped: no memory probe (attached mode has no app pid, or footprint is unavailable)");
        return;
      }

      const routes: readonly (readonly [name: string, route: string])[] =
        opts.routes ??
        (await (async () => {
          const ids = await seedNoteShowcase(v);
          const issueId = ids.issueIds[1] ?? ids.issueIds[0];
          if (issueId === undefined) throw new Error("leaks: the showcase seed returned no issue");
          return [
            ["dashboard", "/dashboard"],
            ["chat", "/chat"],
            ["issues-board", "/issues"],
            ["issue-detail", `/issues/${issueId}`],
            ["library", "/library"],
            ["doc-plain", `/notes/${ids.childPageId}`],
            ["doc-showcase", `/notes/${ids.showcaseDocId}`],
            ["base", `/notes/${ids.baseId}`],
            ["canvas", `/notes/${ids.canvasId}`],
            ["runtimes", "/runtimes"],
            ["workspace", "/workspace"],
            ["settings", "/settings/providers"],
            ["farm", "/farm"],
          ] as const;
        })());

      await v.resize(v.viewport.width, v.viewport.height);
      await v.theme(v.defaultThemes[0] ?? "light");

      for (const [name, route] of routes) {
        await visit(v, route, warmupVisits, timing);
        const start = probe();
        await visit(v, route, measuredVisits, timing);
        const end = probe();
        if (start === undefined || end === undefined) {
          v.check(`leak-${name}`, false, "memory probe returned no sample");
          continue;
        }
        const record = summarizeLeak({
          name,
          route,
          visits: measuredVisits,
          startHeapMB: start.heapMB,
          endHeapMB: end.heapMB,
          startFootprintMB: start.footprintMB,
          endFootprintMB: end.footprintMB,
          thresholdMB,
        });
        v.recordLeak(record);
        v.check(`leak-${name}`, record.passed, formatLeak(record));
      }
      await v.assertClean("leaks-shell-clean");
    },
  });
}

export const leaksScenario = createLeaksScenario();
