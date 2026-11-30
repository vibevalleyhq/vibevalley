// A stand-in for the server's trajectory projection over fixture events, so stories and tests have a
// `SessionEventPage.trajectory` without a server. It is test data, not the projection: views take whatever the server
// sends (crates/core/src/trajectory.rs `project_trajectory`).
import type { SessionEvent, SessionTrajectoryProjection, TrajectoryRunView } from "@vibevalley/protocol";

export function scenarioTrajectory(events: SessionEvent[]): SessionTrajectoryProjection {
  const emptyTelemetry = { inputTokens: 0, cacheReadTokens: 0, outputTokens: 0, llmRetries: 0, runErrors: 0 };
  if (events.length === 0) {
    return {
      shown: [],
      runs: [],
      waterfall: { runs: [], spans: [] },
      summary: { runs: 0, steps: 0, modelMs: 0, toolMs: 0, input: 0, cacheRead: 0, output: 0 },
      stepDurations: [],
      stepMeta: [],
      telemetry: emptyTelemetry,
    };
  }
  const results = new Map<number, SessionEvent>();
  for (const e of events) if (e.type === "tool/result" && e.call !== undefined) results.set(e.call, e);
  const shown = events.flatMap((e): SessionEvent[] => {
    if (e.type === "run/start" || e.type === "run/end" || e.type === "tool/result") return [];
    if (e.type === "tool/call") {
      const r = results.get(e.seq);
      if (r) return [{ ...e, ...(r.output !== undefined ? { output: r.output } : {}), ...(r.ok !== undefined ? { ok: r.ok } : {}) }];
    }
    return [e];
  });
  const runs: TrajectoryRunView[] = [];
  for (const s of shown) {
    let cur = runs.at(-1);
    if (!cur || cur.run !== s.run) {
      cur = {
        ...(s.run !== undefined ? { run: s.run } : {}),
        steps: [],
        summary: { runs: 1, steps: 0, modelMs: 0, toolMs: 0, input: 0, cacheRead: 0, output: 0 },
      };
      runs.push(cur);
    }
    if (!cur.asked && cur.steps.length === 0 && s.type === "user/message") cur.asked = s;
    else cur.steps.push(s);
    cur.summary.steps += 1;
  }
  return {
    shown,
    runs,
    waterfall: {
      runs: runs.map((r) => ({ start: r.asked?.time ?? r.steps[0]?.time ?? 0, end: r.steps.at(-1)?.time ?? r.asked?.time ?? 0, share: 1 / runs.length })),
      spans: [],
    },
    summary: { runs: runs.length, steps: shown.length, modelMs: 0, toolMs: 0, input: 0, cacheRead: 0, output: 0 },
    stepDurations: shown.map((s) => ({ seq: s.seq, durationMs: s.seq === 4 ? 1_000 : 0 })),
    stepMeta: shown.map((s) => ({
      seq: s.seq,
      durationMs: s.seq === 4 ? 1_000 : 0,
      ...(s.input !== undefined ? { readableInput: s.input } : {}),
      ...(s.type === "user/message" ? { collapsedSummary: s.text } : {}),
    })),
    telemetry: emptyTelemetry,
  };
}
