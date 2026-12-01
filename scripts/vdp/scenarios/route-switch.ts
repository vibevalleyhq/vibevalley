import { defineScenario, formatPerfSummary, summarizePerf, type VdpScenario } from "@vibevalley/vdp";

const ROUTE_SWITCH_ROUTES: readonly string[] = ["/dashboard", "/issues", "/chat", "/library", "/runtimes", "/settings/providers"];
const SETTLE_MS = 180;
const DEFAULT_ROUNDS = 2;

export interface RouteSwitchScenarioOptions {
  readonly routes?: readonly string[];
  readonly rounds?: number;
  readonly settleMs?: number;
  readonly maxViewCommitMs?: number;
  readonly maxLongTasks?: number;
  readonly maxLongTaskMs?: number;
}

export function createRouteSwitchScenario(opts?: RouteSwitchScenarioOptions): VdpScenario {
  const routes = opts?.routes ?? ROUTE_SWITCH_ROUTES;
  const rounds = opts?.rounds ?? DEFAULT_ROUNDS;
  const settleMs = opts?.settleMs ?? SETTLE_MS;

  return defineScenario({
    id: "route-switch",
    description: `Measures view-commit latency (p50/p95/max) and main-thread long tasks (>50ms) across ${routes.length} routes x ${rounds} rounds`,
    async run(v) {
      await v.resize(v.viewport.width, v.viewport.height);
      await v.theme(v.defaultThemes[0] ?? "light");

      // Warm-up pass so lazy caches do not skew measured switches.
      for (const route of routes) {
        await v.nav(route);
        await v.settle(settleMs);
      }

      const baseline = await v.perf();
      const afterSeq = baseline?.seq ?? 0;

      for (let round = 0; round < rounds; round++) {
        for (const route of routes) {
          await v.nav(route);
          await v.settle(settleMs);
        }
      }

      const report = await v.perfSince(afterSeq);
      if (report === null) {
        v.check("route-switch-perf", false, "UI probe returned no perf report");
        return;
      }

      const summary = summarizePerf(report);
      v.recordPerfSummary(summary);
      v.check("route-switch-perf", summary.commitCount > 0, formatPerfSummary(summary));

      if (opts?.maxViewCommitMs !== undefined) {
        await v.expectViewCommitUnder(opts.maxViewCommitMs, { afterSeq, label: "route-switch-view-commit" });
      }
      if (opts?.maxLongTasks !== undefined || opts?.maxLongTaskMs !== undefined) {
        await v.expectLongTasksUnder({
          afterSeq,
          ...(opts.maxLongTasks !== undefined ? { maxCount: opts.maxLongTasks } : {}),
          ...(opts.maxLongTaskMs !== undefined ? { maxDurationMs: opts.maxLongTaskMs } : {}),
          label: "route-switch-long-tasks",
        });
      }

      await v.assertClean("route-switch-shell-clean");
    },
  });
}

export const routeSwitchScenario = createRouteSwitchScenario();
