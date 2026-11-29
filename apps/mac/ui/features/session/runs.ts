// Thin UI bindings over Rust session trajectory projections (`SessionEventPage.trajectory`), plus local live-delta projection, i18n copy/tones, and `SessionLogs`.

import { t } from "@vibevalley/i18n";
import {
  type LiveEvent,
  type SessionEvent,
  type SessionEventPage,
  type SessionTelemetry,
  type SessionTrajectoryProjection,
  type TrajectoryRunView,
  type TrajectoryStepMeta,
  type TrajectorySummary,
  type TrajectoryWaterfall,
  type TrajectoryWaterfallLane,
  TrajectoryWaterfallLaneValues,
} from "@vibevalley/protocol";
import { oneLine } from "@vibevalley/protocol/rules";

type TrajectoryLaneSpan = TrajectoryWaterfall["spans"][number];
type TrajectoryStepDuration = SessionTrajectoryProjection["stepDurations"][number];

import { big, tookText } from "../../infra/base/format";
import { coreBridge } from "../../infra/rich";
import { localizeRuntimeError } from "../../infra/runtimeError";
import { mergeSteps, parseJsonObject, shownEvents, stepLimit } from "../../infra/sessionRuns";

export { shownEvents };
export type { TrajectorySummary };
export type RunView = TrajectoryRunView;
export type Lane = TrajectoryWaterfallLane;
export const lanes: readonly Lane[] = TrajectoryWaterfallLaneValues;

export interface SessionProjectionState {
  readonly steps: SessionEvent[];
  readonly trajectory?: SessionTrajectoryProjection;
}

const emptySteps: SessionEvent[] = [];
const emptyProjectionState: SessionProjectionState = { steps: emptySteps };
const WATERFALL_RATIO_THRESHOLD = 8;
const WATERFALL_MIN_RUN_PX = 44;

function groupByRun(steps: readonly SessionEvent[]): Map<string, SessionEvent[]> {
  const byRun = new Map<string, SessionEvent[]>();
  for (const s of steps) {
    if (s.run === undefined) continue;
    let bucket = byRun.get(s.run);
    if (!bucket) {
      bucket = [];
      byRun.set(s.run, bucket);
    }
    bucket.push(s);
  }
  return byRun;
}

function stepsEqual(a: readonly SessionEvent[], b: readonly SessionEvent[]): boolean {
  if (a === b) return true;
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) {
    const x = a[i];
    const y = b[i];
    if (x === undefined || y === undefined || x.seq !== y.seq || x.revision !== y.revision) return false;
  }
  return true;
}

function runsOf(steps: readonly SessionEvent[]): TrajectoryRunView[] {
  const views: TrajectoryRunView[] = [];
  for (const s of steps) {
    const last = views.at(-1);
    if (last === undefined || last.run !== s.run) {
      views.push(s.run !== undefined ? { run: s.run, steps: [] } : { steps: [] });
    }
    const view = views[views.length - 1];
    if (view.asked === undefined && view.steps.length === 0 && s.type === "user/message" && s.under === undefined) {
      view.asked = s;
    } else {
      view.steps.push(s);
    }
  }
  return views;
}

function stepDurationsOf(
  log: readonly SessionEvent[],
  shown: readonly SessionEvent[],
  views: readonly TrajectoryRunView[],
  endMs: number,
): TrajectoryStepDuration[] {
  const durations = new Map<number, number>();
  for (let idx = 0; idx < views.length; idx++) {
    const all = allOf(views[idx]);
    const lastTime = all.at(-1)?.time ?? endMs;
    const runEnd = idx + 1 === views.length ? Math.max(endMs, lastTime) : lastTime;
    for (let i = 0; i < all.length; i++) {
      const step = all[i];
      if (step.type === "llm/usage" || step.type === "run/error" || step.type === "tool/call") continue;
      const until = all[i + 1]?.time ?? runEnd;
      durations.set(step.seq, Math.max(0, until - step.time));
    }
  }

  const openCalls = new Map<number, { time: number; run: string | undefined }>();
  const runEnds = new Map<string | undefined, number>();
  for (const e of log) {
    if (e.type === "run/start" || e.type === "run/end") continue;
    const prevEnd = runEnds.get(e.run) ?? 0;
    if (e.time > prevEnd) runEnds.set(e.run, e.time);
    if (e.type === "tool/call") {
      openCalls.set(e.seq, { time: e.time, run: e.run });
    } else if (e.type === "tool/result" && e.call !== undefined) {
      const opened = openCalls.get(e.call);
      if (opened !== undefined) {
        openCalls.delete(e.call);
        durations.set(e.call, Math.max(0, e.time - opened.time));
      }
    }
  }

  const lastRun = views.at(-1)?.run;
  for (const [seq, { time: callTime, run: callRun }] of openCalls) {
    const observedEnd = runEnds.get(callRun) ?? callTime;
    const fallbackEnd = callRun === lastRun ? Math.max(endMs, observedEnd) : observedEnd;
    durations.set(seq, Math.max(0, fallbackEnd - callTime));
  }

  return [...durations.entries()].toSorted((a, b) => a[0] - b[0]).map(([seq, durationMs]) => ({ seq, durationMs }));
}

function waterfallOf(log: readonly SessionEvent[], endMs: number): TrajectoryWaterfall {
  const top = log.filter((e) => e.under === undefined && e.type !== "run/start" && e.type !== "run/end");
  const views = runsOf(top);
  const runs: [number, number][] = [];
  const spans: TrajectoryLaneSpan[] = [];

  for (let g = 0; g < views.length; g++) {
    const steps = allOf(views[g]);
    const first = steps[0];
    const last = steps.at(-1);
    if (first === undefined || last === undefined) continue;
    const from = first.time;
    const to = g + 1 === views.length && endMs > last.time ? endMs : last.time;
    runs.push([from, to]);

    const calls = new Map<number, number>();
    let waiting = from;
    let open: { start: number; seq: number } | undefined;
    let prev = from;

    const closeOpen = (at: number): void => {
      if (open === undefined) return;
      spans.push({ lane: "model", start: open.start, end: at < open.start ? open.start : at, seq: open.seq });
      open = undefined;
    };

    for (let i = 0; i < steps.length; i++) {
      const e = steps[i];
      switch (e.type) {
        case "user/message":
          spans.push({ lane: "asked", start: e.time, end: steps[i + 1]?.time ?? to, seq: e.seq });
          waiting = e.time;
          break;
        case "assistant/thinking":
        case "assistant/message":
        case "tool/call":
          open ??= { start: waiting, seq: e.seq };
          if (e.type === "tool/call") calls.set(e.seq, e.time);
          break;
        case "llm/usage":
        case "run/error":
          closeOpen(e.time);
          waiting = e.time;
          break;
        case "tool/result": {
          closeOpen(prev);
          if (e.call !== undefined) {
            const start = calls.get(e.call);
            if (start !== undefined) {
              calls.delete(e.call);
              spans.push({ lane: "tool", start, end: e.time, seq: e.call });
            }
          }
          waiting = e.time;
          break;
        }
        case "memory/recalled":
          if (open === undefined) waiting = e.time;
          break;
        case "llm/retry":
        case "permission/request":
        case "permission/resolved":
        case "interaction/request":
        case "interaction/resolved":
        case "run/start":
        case "run/end":
          break;
      }
      prev = e.time;
    }
    closeOpen(to);
    for (const [seq, start] of [...calls.entries()].toSorted((a, b) => a[0] - b[0])) {
      spans.push({ lane: "tool", start, end: to, seq });
    }
  }

  return { runs, spans };
}

function foldSessionTelemetry(events: readonly SessionEvent[]): SessionTelemetry {
  const dst: SessionTelemetry = { inputTokens: 0, cacheReadTokens: 0, outputTokens: 0, llmRetries: 0, runErrors: 0 };
  for (const event of events) {
    if (event.type === "llm/retry") dst.llmRetries += 1;
    else if (event.type === "run/error") dst.runErrors += 1;
    const tok = event.tokens;
    if (tok === undefined) continue;
    const input = Math.max(0, tok.input);
    const cacheRead = Math.max(0, tok.cacheRead);
    const output = Math.max(0, tok.output);
    dst.inputTokens += input;
    dst.cacheReadTokens += cacheRead;
    dst.outputTokens += output;
    if (tok.cacheWrite !== undefined && tok.cacheWrite > 0) {
      dst.cacheWriteTokens = (dst.cacheWriteTokens ?? 0) + tok.cacheWrite;
    }
    if (tok.reasoning !== undefined && tok.reasoning > 0) {
      dst.reasoningTokens = (dst.reasoningTokens ?? 0) + tok.reasoning;
    }
    if (tok.contextUsed !== undefined && tok.contextUsed > 0) {
      dst.contextUsed = tok.contextUsed;
    } else {
      const fallback = Math.max(input, cacheRead);
      if (fallback > 0) dst.contextUsed = fallback;
    }
    if (tok.contextWindow !== undefined && tok.contextWindow > 0) {
      dst.contextWindow = tok.contextWindow;
    }
  }
  return dst;
}

/** Projects a full `SessionTrajectoryProjection` from raw events (used for live/unprojected updates, matching `vibevalley_core::trajectory::project_trajectory`). */
export function projectTrajectory(steps: readonly SessionEvent[], end: number): SessionTrajectoryProjection {
  const shown = shownEvents(steps);
  const runs = runsOf(shown);
  const waterfall = waterfallOf(steps, end);
  let modelMs = 0;
  let toolMs = 0;
  for (const s of waterfall.spans) {
    if (s.lane === "model") modelMs += s.end - s.start;
    else if (s.lane === "tool") toolMs += s.end - s.start;
  }
  let input = 0;
  let cacheRead = 0;
  let output = 0;
  for (const e of steps) {
    if (e.tokens !== undefined) {
      input += e.tokens.input;
      cacheRead += e.tokens.cacheRead;
      output += e.tokens.output;
    }
  }
  const summary: TrajectorySummary = {
    runs: runs.length,
    steps: shown.filter((e) => e.type !== "llm/usage").length,
    modelMs,
    toolMs,
    input,
    cacheRead,
    output,
  };
  const stepDurations = stepDurationsOf(steps, shown, runs, end);
  const durationMap = new Map(stepDurations.map((d) => [d.seq, d.durationMs]));
  const nativeCollapsed = coreBridge()?.collapsedStepSummary;
  const stepMeta: TrajectoryStepMeta[] = shown.map((s) => {
    const readable = readableInput(s);
    const meta: TrajectoryStepMeta = { seq: s.seq, durationMs: durationMap.get(s.seq) ?? 0 };
    if (readable.length > 0) meta.readableInput = readable;
    if (s.type === "user/message") {
      meta.collapsedSummary = nativeCollapsed !== undefined ? nativeCollapsed(s.type, s.text) : oneLine(s.text).trim();
    }
    return meta;
  });
  return {
    shown,
    runs,
    waterfall,
    summary,
    stepDurations,
    stepMeta,
    telemetry: foldSessionTelemetry(steps),
  };
}

/** The last top-level thing it said, if any. */
export function answerOf(r: RunView) {
  for (let i = r.steps.length - 1; i >= 0; i--) {
    const s = r.steps.at(i);
    if (s && s.type === "assistant/message" && s.under === undefined) return s;
  }
  return undefined;
}

const allOf = (r: RunView) => (r.asked ? [r.asked, ...r.steps] : r.steps);

interface Span {
  step: SessionEvent;
  ms: number;
}

/** Each step lasts until the next one starts; the last until `end`. */
export function spansOf(r: RunView, end: number): Span[] {
  const all = allOf(r);
  return all.map((s, i) => ({ step: s, ms: Math.max(0, (all[i + 1]?.time ?? end) - s.time) }));
}

export function runMs(r: RunView, end: number) {
  const first = allOf(r).at(0);
  return first ? Math.max(0, end - first.time) : 0;
}

export const lastTime = (r: RunView) => allOf(r).at(-1)?.time;

export function farmToolText(text: string) {
  const m = /^vibevalley__(channel_message_send|channel_message_list|channel_unread_list|session_list)/u.exec(text.trim())?.[1];
  switch (m) {
    case undefined:
      return undefined;
    case "channel_message_send":
      return t("web.session.runs.farm.channel_message_send");
    case "channel_message_list":
      return t("web.session.runs.farm.channel_message_list");
    case "channel_unread_list":
      return t("web.session.runs.farm.channel_unread_list");
    case "session_list":
      return t("web.session.runs.farm.session_list");
    default:
      return t("web.session.runs.farm.other", { tool: m });
  }
}

export function spanLabel(step: SessionEvent) {
  switch (step.type) {
    case "user/message":
      return t("web.session.runs.span.heard");
    case "memory/recalled":
      return t("web.session.runs.span.recalled");
    case "assistant/thinking":
      return t("web.session.runs.span.thinking");
    case "assistant/message":
      return t("web.session.runs.span.said");
    case "llm/retry":
      return t("web.session.runs.span.retry");
    case "llm/usage":
      return t("web.session.runs.span.cache");
    case "run/error":
      return t("web.session.runs.span.error");
    case "permission/request":
      return t("web.shell.chat.permissionBadge");
    case "permission/resolved":
      return t("web.shell.chat.toolOk");
    case "interaction/request":
      return t("web.shell.chat.statusWaiting");
    case "interaction/resolved":
      return t("web.shell.chat.interactionAnswered");
    case "run/start":
    case "run/end":
    case "tool/result":
      return "";
    case "tool/call":
      return farmToolText(step.text) ? t("web.session.runs.span.farm") : (step.actionText ?? t("web.session.runs.span.tool"));
  }
}

/** Theme token name for a step's timeline/waterfall colour. */
export function spanTone(step: SessionEvent): string {
  switch (step.type) {
    case "user/message":
      return "wheat";
    case "memory/recalled":
      return "leaf-300";
    case "assistant/thinking":
      return "cream-300";
    case "assistant/message":
      return "leaf-500";
    case "llm/retry":
    case "llm/usage":
    case "permission/request":
    case "interaction/request":
      return "wheat-hover";
    case "permission/resolved":
    case "interaction/resolved":
      return "leaf-300";
    case "run/error":
      return "berry";
    case "run/start":
    case "run/end":
    case "tool/result":
      return "cream-200";
    case "tool/call":
      if (step.ok === false) return "berry";
      switch (step.action ?? "other") {
        case "read_file":
        case "search":
        case "web":
          return "water-500";
        case "edit_file":
          return "leaf-700";
        case "run_command":
          return "bark-600";
        case "wait":
          return "cream-200";
        case "mcp":
        case "other":
          return "bark-400";
      }
  }
}

/** A call's input formatted as `$ <command>`, pretty-printed JSON, or trimmed text (matching `vibevalley_core::trajectory::readable_input`). */
export function readableInput(step: SessionEvent): string {
  const raw = step.input?.trim() ?? "";
  if (raw === "") return "";
  const obj = parseJsonObject(raw);
  if (obj !== undefined) {
    if (typeof obj.command === "string") return `$ ${obj.command}`;
    return JSON.stringify(obj, null, 2);
  }
  return raw;
}

/** Localizes a Rust-collapsed step summary, falling back to `contextUpdate` when scaffolding-only. */
export function localizeCollapsedSummary(rawSummary: string): string {
  const resolved = rawSummary === "" ? t("web.session.trajectory.contextUpdate") : rawSummary;
  return localizeRuntimeError(resolved).text;
}

/** Strips internal orchestrator prompt-injection scaffolding via Rust `VvCore` and localizes runtime errors. */
export function collapsedStepSummary(step: SessionEvent, body: string): string {
  const native = coreBridge()?.collapsedStepSummary;
  if (native !== undefined) {
    return localizeCollapsedSummary(native(step.type, body));
  }
  return localizeRuntimeError(oneLine(body).trim()).text;
}

/** What started a run, as its fold says it: the first word is the issue, later ones are words carried to it. */
export function runTitle(r: RunView, firstAsked: number | undefined, asked?: string) {
  const a = r.asked;
  if (!a) return r.run === undefined ? t("web.session.runs.earlier") : t("web.session.runs.unasked");
  return asked ?? (a.seq === firstAsked ? t("web.session.runs.issue") : t("web.session.runs.told"));
}

/** Folded to `lines` when longer. */
export const isLongText = (text: string, lines: number) => text.length > lines * 60 || text.split("\n").length > lines;

/** The line under a message for the run behind it, or undefined with none to show: an orchestrator's run only when it used tools. */
export function runLabel(steps: SessionEvent[], orchestrator: boolean) {
  const tools = steps.filter((s) => s.type === "tool/call").length;
  if (steps.length === 0 || (orchestrator && tools === 0)) return undefined;
  const first = steps.at(0);
  const last = steps.at(-1);
  const took = orchestrator && first && last && steps.length > 1 ? last.time - first.time : undefined;
  if (took !== undefined && took >= 1000) return t("web.session.runs.thoughtFor", { took: tookText(took), n: tools });
  return tools > 0 ? t("web.session.runs.usedTools", { n: tools }) : t("web.session.runs.process");
}

/** Allocates damped horizontal pixel widths for waterfall runs (matching `vibevalley_core::trajectory::waterfall_widths`). */
export function waterfallWidths(durations: readonly number[], room: number): number[] {
  if (room <= 0 || !Number.isFinite(room) || durations.length === 0) return [];
  const safe = durations.map((d) => (Number.isFinite(d) && d > 0 ? d : 0));
  let total = 0;
  let positiveCount = 0;
  let minPos = Number.POSITIVE_INFINITY;
  let maxPos = 0;
  for (const d of safe) {
    total += d;
    if (d > 0) {
      positiveCount += 1;
      if (d < minPos) minPos = d;
      if (d > maxPos) maxPos = d;
    }
  }
  if (total <= 0) return safe.map(() => room / safe.length);
  if (maxPos / minPos <= WATERFALL_RATIO_THRESHOLD) {
    return safe.map((d) => (room * d) / total);
  }
  const minRunPx = Math.min(WATERFALL_MIN_RUN_PX, room / safe.length);
  const extraRoom = room - positiveCount * minRunPx;
  const weights = safe.map((d) => (d > 0 ? Math.sqrt(d) : 0));
  let weightTotal = 0;
  for (const w of weights) weightTotal += w;
  return safe.map((d, i) => (d > 0 ? minRunPx + (extraRoom * weights[i]) / weightTotal : 0));
}

/** null with no usage recorded. */
export const cacheHit = (s: TrajectorySummary) => (s.input + s.cacheRead > 0 ? s.cacheRead / (s.input + s.cacheRead) : undefined);

/** Under ten seconds to a tenth. */
export const secondsText = (ms: number) => (ms < 10000 ? t("web.base.time.tenths", { s: (ms / 1000).toFixed(1) }) : tookText(ms));

export const tokensText = (n: number) => (n < 10000 ? `${n}` : big(n, 1));

/** The part after an MCP server's prefix: `mcp__vibevalley__channel_message_send` is channel_message_send. */
function toolName(tool: string) {
  const at = tool.lastIndexOf("__");
  return at >= 0 && at + 2 < tool.length ? tool.slice(at + 2) : tool;
}

/** The trajectory's tag for a step; `asked` names what began a run. */
export function tagOf(step: SessionEvent, asked?: string, issue = false): string {
  const sub = step.under !== undefined;
  switch (step.type) {
    case "user/message":
      return sub ? t("web.session.runs.subagentGot") : (asked ?? (issue ? t("web.session.runs.issue") : t("web.session.runs.told")));
    case "memory/recalled":
      return t("web.session.runs.span.recalled");
    case "assistant/thinking":
      return sub ? t("web.session.runs.tag.subagentThought") : t("web.session.runs.tag.thought");
    case "assistant/message":
      return sub ? t("web.session.runs.tag.subagentSaid") : t("web.session.runs.tag.said");
    case "llm/retry":
      return t("web.session.runs.span.retry");
    case "llm/usage":
      return t("web.session.runs.tag.usage");
    case "run/error":
      return t("web.session.runs.span.error");
    case "permission/request":
      return t("web.shell.chat.permissionBadge");
    case "permission/resolved":
      return t("web.shell.chat.toolOk");
    case "interaction/request":
      return t("web.shell.chat.statusWaiting");
    case "interaction/resolved":
      return t("web.shell.chat.interactionAnswered");
    case "tool/call":
      if (farmToolText(step.text) !== undefined) return t("web.session.runs.span.farm");
      return step.tool ? toolName(step.tool) : spanLabel(step);
    case "run/start":
    case "run/end":
    case "tool/result":
      return "";
  }
}

interface Log {
  readonly id: string;
  steps: SessionEvent[];
  trajectory: SessionTrajectoryProjection | undefined;
  byRun: Map<string, SessionEvent[]>;
  readonly listeners: Set<(state: SessionProjectionState) => void>;
  readonly runListeners: Map<string, Set<(steps: SessionEvent[]) => void>>;
  reading: { during: SessionEvent[]; again: boolean } | undefined;
}

/** One current log per observed session. Server-projected trajectories are retained until invalidated by live deltas. */
export class SessionLogs {
  private readonly logs = new Map<string, Log>();
  private stop: (() => void) | undefined;

  private readonly read: (id: string) => Promise<SessionEvent[] | SessionEventPage>;
  private readonly follow: (event: (e: LiveEvent) => void, connected: () => void) => () => void;
  constructor(read: (id: string) => Promise<SessionEvent[] | SessionEventPage>, follow: (event: (e: LiveEvent) => void, connected: () => void) => () => void) {
    this.read = read;
    this.follow = follow;
  }

  private ensureLog(id: string): { readonly log: Log; readonly isFirst: boolean } {
    let log = this.logs.get(id);
    const hadSubscribers = log ? log.listeners.size > 0 || log.runListeners.size > 0 : false;
    if (!log) {
      log = { id, steps: [], trajectory: undefined, byRun: new Map(), listeners: new Set(), runListeners: new Map(), reading: undefined };
      this.logs.set(id, log);
    }
    return { log, isFirst: !hadSubscribers };
  }

  private ensureFollow() {
    this.stop ??= this.follow(
      (event) => {
        if (event.type !== "event") return;
        const current = this.logs.get(event.id);
        if (!current) return;
        if (current.reading) current.reading.during = mergeSteps(current.reading.during, [event.activity]);
        this.applyActivity(current, event.activity);
      },
      () => {
        for (const current of this.logs.values()) void this.refresh(current);
      },
    );
  }

  private dropIfIdle(id: string, log: Log) {
    if (log.listeners.size > 0 || log.runListeners.size > 0) return;
    this.logs.delete(id);
    if (this.logs.size === 0) {
      this.stop?.();
      this.stop = undefined;
    }
  }

  subscribe(id: string, listener: (steps: SessionEvent[]) => void): () => void {
    return this.subscribeProjection(id, (state) => listener(state.steps));
  }

  subscribeProjection(id: string, listener: (state: SessionProjectionState) => void): () => void {
    const { log, isFirst } = this.ensureLog(id);
    log.listeners.add(listener);
    listener(log.trajectory ? { steps: log.steps, trajectory: log.trajectory } : { steps: log.steps });
    this.ensureFollow();
    if (isFirst) void this.refresh(log);
    return () => {
      log.listeners.delete(listener);
      this.dropIfIdle(id, log);
    };
  }

  subscribeRun(id: string, run: string, listener: (steps: SessionEvent[]) => void): () => void {
    const { log, isFirst } = this.ensureLog(id);
    let set = log.runListeners.get(run);
    if (!set) {
      set = new Set();
      log.runListeners.set(run, set);
    }
    set.add(listener);
    listener(log.byRun.get(run) ?? emptySteps);
    this.ensureFollow();
    if (isFirst) void this.refresh(log);
    return () => {
      const listeners = log.runListeners.get(run);
      if (listeners) {
        listeners.delete(listener);
        if (listeners.size === 0) log.runListeners.delete(run);
      }
      this.dropIfIdle(id, log);
    };
  }

  private notifyListeners(log: Log) {
    const state: SessionProjectionState = log.trajectory ? { steps: log.steps, trajectory: log.trajectory } : { steps: log.steps };
    for (const listener of log.listeners) listener(state);
  }

  private applyActivity(log: Log, activity: SessionEvent) {
    const prevHead = log.steps[0];
    const nextSteps = mergeSteps(log.steps, [activity]);
    if (stepsEqual(log.steps, nextSteps)) return;
    const evictedHead = log.steps.length >= stepLimit && prevHead !== undefined && nextSteps[0]?.seq !== prevHead.seq;
    log.steps = nextSteps;
    log.trajectory = projectTrajectory(nextSteps, nextSteps.at(-1)?.time ?? 0);
    this.notifyListeners(log);

    if (log.runListeners.size === 0) {
      log.byRun = groupByRun(nextSteps);
      return;
    }
    if (!evictedHead && activity.run !== undefined) {
      const prevSlice = log.byRun.get(activity.run) ?? emptySteps;
      const nextSlice = mergeSteps(prevSlice, [activity]);
      if (!stepsEqual(prevSlice, nextSlice)) {
        log.byRun.set(activity.run, nextSlice);
        const set = log.runListeners.get(activity.run);
        if (set) for (const listener of set) listener(nextSlice);
      }
      return;
    }
    this.reconcileByRun(log, nextSteps);
  }

  private reconcileByRun(log: Log, nextSteps: SessionEvent[]) {
    const nextByRun = groupByRun(nextSteps);
    for (const [run, set] of log.runListeners) {
      const prevSlice = log.byRun.get(run) ?? emptySteps;
      const nextSlice = nextByRun.get(run) ?? emptySteps;
      if (!stepsEqual(prevSlice, nextSlice)) {
        for (const listener of set) listener(nextSlice);
      }
    }
    log.byRun = nextByRun;
  }

  private publish(log: Log, steps: SessionEvent[], trajectory: SessionTrajectoryProjection | undefined) {
    if (stepsEqual(log.steps, steps) && log.trajectory === trajectory) return;
    log.steps = steps;
    log.trajectory = trajectory;
    this.notifyListeners(log);
    this.reconcileByRun(log, steps);
  }

  private async refresh(log: Log): Promise<void> {
    if (log.reading) {
      log.reading.again = true;
      return;
    }
    const reading: NonNullable<Log["reading"]> = { during: [], again: false };
    log.reading = reading;
    try {
      const page = await this.read(log.id);
      if (this.logs.get(log.id) !== log) return;
      const snapshot = Array.isArray(page) ? page : page.events;
      const merged = mergeSteps(snapshot, reading.during);
      const trajectory = !Array.isArray(page) && reading.during.length === 0 ? page.trajectory : projectTrajectory(merged, merged.at(-1)?.time ?? 0);
      this.publish(log, merged, trajectory);
    } catch (e) {
      // The query retries a failed read. Keep the received steps.
      if (!(e instanceof Error)) throw e;
    } finally {
      log.reading = undefined;
      if (reading.again && this.logs.get(log.id) === log) void this.refresh(log);
    }
  }
}

export { emptyProjectionState };
