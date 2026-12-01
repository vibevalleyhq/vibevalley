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

async function visit(v: VdpScenarioContext, route: string, times: number): Promise<void> {
  for (let i = 0; i < times; i++) {
    await v.nav(route);
    await v.settle(DWELL_MS);
    await v.nav(NEUTRAL_ROUTE);
    await v.settle(NEUTRAL_DWELL_MS);
  }
  await v.settle(QUIESCE_MS);
}

export function createLeaksScenario(thresholdMB: number = DEFAULT_LEAK_THRESHOLD_MB): VdpScenario {
  return defineScenario({
    id: "leaks",
    description: `Heap growth per visit for 13 pages (${WARMUP_VISITS} warm-up + ${MEASURED_VISITS} measured visits each); needs a sandbox run`,
    async run(v) {
      const probe = v.memory;
      if (probe === undefined) {
        v.check("leaks-skipped", true, "skipped: no memory probe (attached mode has no app pid, or footprint is unavailable)");
        return;
      }
      const ids = await seedNoteShowcase(v);
      const issueId = ids.issueIds[1] ?? ids.issueIds[0];
      if (issueId === undefined) throw new Error("leaks: the showcase seed returned no issue");

      const routes: readonly (readonly [name: string, route: string])[] = [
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
      ];

      await v.resize(v.viewport.width, v.viewport.height);
      await v.theme(v.defaultThemes[0] ?? "light");

      for (const [name, route] of routes) {
        await visit(v, route, WARMUP_VISITS);
        const start = probe();
        await visit(v, route, MEASURED_VISITS);
        const end = probe();
        if (start === undefined || end === undefined) {
          v.check(`leak-${name}`, false, "memory probe returned no sample");
          continue;
        }
        const record = summarizeLeak({ name, route, visits: MEASURED_VISITS, startHeapMB: start.heapMB, endHeapMB: end.heapMB, thresholdMB });
        v.recordLeak(record);
        v.check(`leak-${name}`, record.passed, formatLeak(record));
      }
      await v.assertClean("leaks-shell-clean");
    },
  });
}

export const leaksScenario = createLeaksScenario();
