// Thin UI bindings over Rust session trajectory projections (`SessionEventPage.trajectory`), plus local live-delta projection, i18n copy/tones, and `SessionLogs`.

import { t } from "@vibevalley/i18n";
import {
  type LiveEvent,
  type SessionEvent,
  type SessionEventPage,
  type SessionTrajectoryProjection,
  type TrajectoryRunView,
  type TrajectorySummary,
  type TrajectoryWaterfallLane,
  TrajectoryWaterfallLaneValues,
} from "@vibevalley/protocol";
import type { ThemeTone } from "@vibevalley/ui/components";

import { formatTokens, tookText, singleLine } from "../../../infra/base/format";
import { coreBridge } from "../../../infra/rich";

export type { TrajectorySummary };
export type RunView = TrajectoryRunView;
export type Lane = TrajectoryWaterfallLane;
export const lanes: readonly Lane[] = TrajectoryWaterfallLaneValues;

export const DEFAULT_RECENT_RUNS = 5;

export interface SessionProjectionState {
  readonly steps: SessionEvent[];
  readonly trajectory?: SessionTrajectoryProjection;
  readonly hasMore: boolean;
  readonly loadingMore: boolean;
}

const emptySteps: SessionEvent[] = [];
const emptyProjectionState: SessionProjectionState = { steps: emptySteps, hasMore: false, loadingMore: false };

/** What a trajectory view draws before the server's first projection arrives. */
export const EMPTY_TRAJECTORY: SessionTrajectoryProjection = {
  shown: [],
  runs: [],
  waterfall: { runs: [], spans: [] },
  summary: { runs: 0, steps: 0, modelMs: 0, toolMs: 0, input: 0, cacheRead: 0, output: 0 },
  stepDurations: [],
  stepMeta: [],
  telemetry: { inputTokens: 0, cacheReadTokens: 0, outputTokens: 0, llmRetries: 0, runErrors: 0 },
};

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
    case "context/compacted":
      return t("web.shell.chat.compacted");
    case "hook/notice":
      return t("web.shell.chat.hookNotice");
    case "run/start":
    case "run/end":
    case "tool/result":
      return "";
    case "tool/call":
      return farmToolText(step.text) ? t("web.session.runs.span.farm") : (step.actionText ?? t("web.session.runs.span.tool"));
  }
}

/** Theme token name for a step's timeline/waterfall colour. */
export function spanTone(step: SessionEvent): ThemeTone {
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
    case "context/compacted":
      return "cream-200";
    case "hook/notice":
      return "wheat-hover";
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

/** Formats a Rust-collapsed step summary, falling back to `contextUpdate` when scaffolding-only. */
export function collapsedSummaryText(summary: string): string {
  return summary === "" ? t("web.session.trajectory.contextUpdate") : summary;
}

/** Strips internal orchestrator prompt-injection scaffolding via Rust `VvCore`. */
export function collapsedStepSummary(step: SessionEvent, body: string): string {
  const native = coreBridge()?.collapsedStepSummary;
  if (native !== undefined) {
    return collapsedSummaryText(native(step.type, body));
  }
  return collapsedSummaryText(singleLine(body).trim());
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

/** null with no usage recorded. */
export const cacheHit = (s: TrajectorySummary) => (s.input + s.cacheRead > 0 ? s.cacheRead / (s.input + s.cacheRead) : undefined);

/** Sub-second durations in ms (`21ms`), under ten seconds to a tenth, longer as human spans. */
export const secondsText = (ms: number) =>
  ms < 1000 ? `${Math.max(0, Math.round(ms))}ms` : ms < 10000 ? t("web.base.time.tenths", { s: (ms / 1000).toFixed(1) }) : tookText(ms);

export const tokensText = (n: number) => formatTokens(n);

/** The part after an MCP server's prefix: `mcp__vibevalley__channel_message_send` is channel_message_send. */
function toolName(tool: string) {
  const at = tool.lastIndexOf("__");
  return at >= 0 && at + 2 < tool.length ? tool.slice(at + 2) : tool;
}

export interface RunToolSummary {
  readonly name: string;
  readonly failed: boolean;
}

/** Unique tool names used in a run (in first-seen order), flagging any tool with a failed call or result. */
export function runToolsSummary(steps: readonly SessionEvent[]): readonly RunToolSummary[] {
  const failedCalls = new Set<number>();
  for (const s of steps) {
    if (s.type === "tool/result" && s.ok === false && s.call !== undefined) {
      failedCalls.add(s.call);
    }
  }
  const byName = new Map<string, boolean>();
  for (const s of steps) {
    if (s.type !== "tool/call" || !s.tool) continue;
    const name = toolName(s.tool);
    if (!name) continue;
    const failed = s.ok === false || failedCalls.has(s.seq);
    byName.set(name, (byName.get(name) ?? false) || failed);
  }
  return Array.from(byName, ([name, failed]) => ({ name, failed }));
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
    case "context/compacted":
      return t("web.shell.chat.compacted");
    case "hook/notice":
      return t("web.shell.chat.hookNotice");
    case "tool/call":
      if (farmToolText(step.text) !== undefined) return t("web.session.runs.span.farm");
      return step.tool ? toolName(step.tool) : spanLabel(step);
    case "run/start":
    case "run/end":
    case "tool/result":
      return "";
  }
}

export interface SessionLogReadRequest {
  readonly id: string;
  readonly recentRuns?: number;
}

interface Log {
  readonly id: string;
  steps: SessionEvent[];
  trajectory: SessionTrajectoryProjection | undefined;
  hasMore: boolean;
  loadingMore: boolean;
  windowRuns: number;
  newestSeq: number | undefined;
  byRun: Map<string, SessionEvent[]>;
  readonly listeners: Set<(state: SessionProjectionState) => void>;
  readonly runListeners: Map<string, Set<(steps: SessionEvent[]) => void>>;
  reading: { again: boolean } | undefined;
  /** A re-read asked for by live events and not yet started: a burst of events costs one read. */
  pending: boolean;
}

/** Live events gather this long before the log is read again; the server projects the trajectory, never this page. */
const gatherLiveEvents = (reread: () => void) => void setTimeout(reread, 150);

/**
 * One current log per observed session, as the server projects it (`SessionEventPage.trajectory`).
 * Initial reads fetch only the latest `DEFAULT_RECENT_RUNS` complete turns; callers can expand the window
 * via `loadOlder(id)` without mid-turn truncation.
 */
export class SessionLogs {
  private readonly logs = new Map<string, Log>();
  private stop: (() => void) | undefined;

  private readonly read: (req: SessionLogReadRequest) => Promise<SessionEventPage>;
  private readonly follow: (event: (e: LiveEvent) => void, connected: () => void) => () => void;
  private readonly gather: (reread: () => void) => void;
  /** `gather` delays a re-read so a burst of live events costs one (tests pass `queueMicrotask`). */
  constructor(
    read: (req: SessionLogReadRequest) => Promise<SessionEventPage>,
    follow: (event: (e: LiveEvent) => void, connected: () => void) => () => void,
    gather: (reread: () => void) => void = gatherLiveEvents,
  ) {
    this.read = read;
    this.follow = follow;
    this.gather = gather;
  }

  private ensureLog(id: string): { readonly log: Log; readonly isFirst: boolean } {
    let log = this.logs.get(id);
    const hadSubscribers = log ? log.listeners.size > 0 || log.runListeners.size > 0 : false;
    if (!log) {
      log = {
        id,
        steps: [],
        trajectory: undefined,
        hasMore: false,
        loadingMore: false,
        windowRuns: DEFAULT_RECENT_RUNS,
        newestSeq: undefined,
        byRun: new Map(),
        listeners: new Set(),
        runListeners: new Map(),
        reading: undefined,
        pending: false,
      };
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
        const incoming = event.activity;
        const alreadyKnown =
          current.newestSeq !== undefined &&
          incoming.seq <= current.newestSeq &&
          current.steps.some((s) => s.seq === incoming.seq && s.revision === incoming.revision);
        if (!alreadyKnown) this.rereadSoon(current);
      },
      () => {
        for (const current of this.logs.values()) void this.refresh(current);
      },
    );
  }

  private rereadSoon(log: Log) {
    if (log.pending) return;
    log.pending = true;
    this.gather(() => {
      log.pending = false;
      if (this.logs.get(log.id) === log) void this.refresh(log);
    });
  }

  private dropIfIdle(id: string, log: Log) {
    if (log.listeners.size > 0 || log.runListeners.size > 0) return;
    this.logs.delete(id);
    if (this.logs.size === 0) {
      this.stop?.();
      this.stop = undefined;
    }
  }

  private snapshotOf(log: Log): SessionProjectionState {
    return {
      steps: log.steps,
      ...(log.trajectory !== undefined ? { trajectory: log.trajectory } : {}),
      hasMore: log.hasMore && log.windowRuns < 50,
      loadingMore: log.loadingMore,
    };
  }

  subscribe(id: string, listener: (steps: SessionEvent[]) => void): () => void {
    return this.subscribeProjection(id, (state) => listener(state.steps));
  }

  subscribeProjection(id: string, listener: (state: SessionProjectionState) => void): () => void {
    const { log, isFirst } = this.ensureLog(id);
    log.listeners.add(listener);
    listener(this.snapshotOf(log));
    this.ensureFollow();
    if (isFirst) void this.refresh(log);
    return () => {
      log.listeners.delete(listener);
      this.dropIfIdle(id, log);
    };
  }

  loadOlder(id: string, extraRuns = DEFAULT_RECENT_RUNS): void {
    const log = this.logs.get(id);
    if (!log || !log.hasMore || log.loadingMore) return;
    log.windowRuns = Math.min(50, log.windowRuns + Math.max(1, extraRuns));
    log.loadingMore = true;
    this.notifyListeners(log);
    void this.refresh(log);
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
    const state = this.snapshotOf(log);
    for (const listener of log.listeners) listener(state);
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

  private publish(log: Log, page: SessionEventPage) {
    const prevTraj = log.trajectory;
    const nextTraj = page.trajectory;
    const trajectoryUnchanged =
      prevTraj !== undefined &&
      nextTraj !== undefined &&
      prevTraj.summary.steps === nextTraj.summary.steps &&
      prevTraj.summary.modelMs === nextTraj.summary.modelMs &&
      prevTraj.summary.toolMs === nextTraj.summary.toolMs &&
      prevTraj.runs.length === nextTraj.runs.length &&
      prevTraj.waterfall.spans.length === nextTraj.waterfall.spans.length &&
      prevTraj.stepMeta.length === nextTraj.stepMeta.length;
    const unchanged = stepsEqual(log.steps, page.events) && trajectoryUnchanged && log.hasMore === page.hasMore && !log.loadingMore;
    log.loadingMore = false;
    log.newestSeq = page.newestSeq ?? page.events.at(-1)?.seq;
    if (unchanged) return;
    log.steps = page.events;
    log.trajectory = page.trajectory;
    log.hasMore = page.hasMore;
    this.notifyListeners(log);
    this.reconcileByRun(log, page.events);
  }

  private async refresh(log: Log): Promise<void> {
    if (log.reading) {
      log.reading.again = true;
      return;
    }
    const reading: NonNullable<Log["reading"]> = { again: false };
    log.reading = reading;
    try {
      const page = await this.read({ id: log.id, recentRuns: log.windowRuns });
      if (this.logs.get(log.id) !== log) return;
      this.publish(log, page);
    } catch (e) {
      if (log.loadingMore) {
        log.loadingMore = false;
        this.notifyListeners(log);
      }
      // The query retries a failed read. Keep the received steps.
      if (!(e instanceof Error)) throw e;
    } finally {
      log.reading = undefined;
      if (reading.again && this.logs.get(log.id) === log) void this.refresh(log);
    }
  }
}

export { emptyProjectionState };
