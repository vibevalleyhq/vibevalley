// Opt-in UI inspection probe for VDP (VibeValley DevTools Protocol).
// Completely inert (zero listeners, zero console hooks, zero timers) unless
// the host explicitly enables VDP via `host.params.vdpEnabled === true`.
import { cleanup, host, untracked, windowSize, type ViewRef } from "nsh";
import { z } from "zod";

import { readHostViewName } from "./hostParams";
import { appHistory } from "./router";

export interface VdpUiBounds {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

export interface VdpUiNode {
  readonly testId: string;
  readonly role: string;
  readonly text?: string | undefined;
  readonly route?: string | undefined;
  readonly source?: string | undefined;
  readonly bounds?: VdpUiBounds | undefined;
  readonly pressable: boolean;
  readonly children?: readonly VdpUiNode[] | undefined;
}

export interface VdpLayoutNode {
  readonly id: string;
  readonly role: string;
  readonly text?: string | undefined;
  readonly bounds?: VdpUiBounds | undefined;
  readonly lineCount?: number | undefined;
  readonly focused?: boolean | undefined;
  readonly naturalWidth?: number | undefined;
  readonly naturalHeight?: number | undefined;
  readonly imageError?: boolean | undefined;
  readonly clipsChildren?: boolean | undefined;
  readonly pressable: boolean;
  readonly children?: readonly VdpLayoutNode[] | undefined;
}

export interface VdpNodeRegistration {
  readonly testId: string;
  readonly role?: string | undefined;
  readonly text?: string | (() => string | undefined) | undefined;
  readonly route?: string | (() => string | undefined) | undefined;
  readonly source?: string | undefined;
  readonly parentId?: string | undefined;
  readonly clipsChildren?: boolean | undefined;
  readonly getRef?: (() => ViewRef | undefined) | undefined;
  readonly getLineCount?: ((bounds: VdpUiBounds | undefined) => number | undefined) | undefined;
  readonly getFocused?: (() => boolean | undefined) | undefined;
  readonly getNaturalWidth?: (() => number | undefined) | undefined;
  readonly getNaturalHeight?: (() => number | undefined) | undefined;
  readonly getImageError?: (() => boolean | undefined) | undefined;
  readonly onPress?: (() => void | Promise<void>) | undefined;
}

interface VdpUiError {
  readonly code: number;
  readonly message: string;
}

const VDP_ERR_INVALID_PARAMS = -32602;
const VDP_ERR_UNAVAILABLE = -32000;
const VDP_ERR_TIMEOUT = -32001;

const VdpUiReqSchema = z.object({
  type: z.exactOptional(z.literal("vdp_ui_req")),
  reqId: z.string().min(1),
  method: z.enum(["UI.getTree", "UI.dumpLayout", "UI.query", "UI.press", "UI.waitFor"]),
  params: z.exactOptional(z.record(z.string(), z.unknown())),
});

const VdpUiConfigSchema = z.object({
  type: z.exactOptional(z.literal("vdp_ui_config")),
  logEnabled: z.boolean(),
});

const GetTreeParamsSchema = z.object({
  view: z.exactOptional(z.string()),
  maxDepth: z.exactOptional(z.number().int().min(0).max(32)),
});

const QueryParamsSchema = z.object({
  testId: z.exactOptional(z.string()),
  text: z.exactOptional(z.string()),
  role: z.exactOptional(z.string()),
  view: z.exactOptional(z.string()),
});

const PressParamsSchema = z.object({
  testId: z.string().min(1),
  view: z.exactOptional(z.string()),
});

const WaitForParamsSchema = z.object({
  testId: z.exactOptional(z.string()),
  text: z.exactOptional(z.string()),
  role: z.exactOptional(z.string()),
  view: z.exactOptional(z.string()),
  timeoutMs: z.exactOptional(z.number().int().min(50).max(30_000)),
});

type ConsoleLevel = "log" | "info" | "warn" | "error" | "debug";
const CONSOLE_LEVELS: readonly ConsoleLevel[] = ["log", "info", "warn", "error", "debug"];
const MAX_LOG_CHARS = 4_096;

/** One route switch: from the history change until the next macrotask after the reactive flush, plus the first display frame after it. */
export interface VdpViewCommitSample {
  readonly seq: number;
  readonly route: string;
  readonly fromRoute: string;
  /** Wall-clock time (epoch ms) of the history change. */
  readonly at: number;
  readonly viewCommitMs: number;
  /** Absent when no display frame came within the frame guard. */
  readonly firstFrameMs?: number | undefined;
}

/** A heartbeat that fired more than the threshold late: `durationMs` is how late, a lower bound of the task that blocked the thread. */
export interface VdpLongTaskSample {
  readonly seq: number;
  readonly route: string;
  readonly at: number;
  readonly durationMs: number;
}

/** What `UI.getTree` carries as `perf`; `seq` is the newest sample's, so a client keeps it as a cursor and reads only later samples. */
export interface VdpPerfReport {
  readonly seq: number;
  readonly heartbeatMs: number;
  readonly longTaskThresholdMs: number;
  readonly viewCommits: readonly VdpViewCommitSample[];
  readonly longTasks: readonly VdpLongTaskSample[];
}

export interface VdpPerfClock {
  /** Monotonic milliseconds. */
  readonly now: () => number;
  /** Epoch milliseconds, for `at`. */
  readonly wallNow: () => number;
  readonly setTimeout: (fn: () => void, ms: number) => number;
  readonly clearTimeout: (id: number) => void;
  readonly queueMicrotask: (fn: () => void) => void;
  readonly requestFrame?: ((fn: () => void) => number) | undefined;
  readonly cancelFrame?: ((id: number) => void) | undefined;
}

export interface VdpPerfTracker {
  routeChanged(route: string): void;
  report(): VdpPerfReport;
  dispose(): void;
}

export const VDP_PERF_HEARTBEAT_MS = 16;
export const VDP_LONG_TASK_THRESHOLD_MS = 50;
export const VDP_PERF_CAPACITY = 128;
/** A route switch whose first frame does not come within this is kept without `firstFrameMs` (window hidden, display asleep). */
const FIRST_FRAME_GUARD_MS = 1_000;

interface PendingViewCommit {
  readonly startedAt: number;
  readonly at: number;
  readonly fromRoute: string;
  route: string;
  viewCommitMs?: number;
  timer?: number;
  frame?: number;
}

/** Records route-switch view-commit latency and main-thread long tasks into bounded ring buffers; `createVdpPerfTracker` starts its heartbeat at once. */
export function createVdpPerfTracker(options: {
  readonly clock: VdpPerfClock;
  readonly initialRoute: string;
  readonly heartbeatMs?: number | undefined;
  readonly longTaskThresholdMs?: number | undefined;
  readonly capacity?: number | undefined;
}): VdpPerfTracker {
  const clock = options.clock;
  const heartbeatMs = options.heartbeatMs ?? VDP_PERF_HEARTBEAT_MS;
  const thresholdMs = options.longTaskThresholdMs ?? VDP_LONG_TASK_THRESHOLD_MS;
  const capacity = Math.max(1, options.capacity ?? VDP_PERF_CAPACITY);
  const viewCommits: VdpViewCommitSample[] = [];
  const longTasks: VdpLongTaskSample[] = [];
  let seq = 0;
  let route = options.initialRoute;
  let pending: PendingViewCommit | undefined;
  let disposed = false;

  const push = <T>(ring: T[], sample: T) => {
    ring.push(sample);
    if (ring.length > capacity) ring.splice(0, ring.length - capacity);
  };

  const finish = (entry: PendingViewCommit, firstFrameMs: number | undefined) => {
    if (entry.timer !== undefined) clock.clearTimeout(entry.timer);
    if (entry.frame !== undefined) clock.cancelFrame?.(entry.frame);
    if (pending === entry) pending = undefined;
    if (entry.viewCommitMs === undefined) return;
    seq += 1;
    push(viewCommits, {
      seq,
      route: entry.route,
      fromRoute: entry.fromRoute,
      at: entry.at,
      viewCommitMs: entry.viewCommitMs,
      ...(firstFrameMs !== undefined ? { firstFrameMs } : {}),
    });
  };

  const committed = (entry: PendingViewCommit) => {
    if (disposed || pending !== entry) return;
    entry.viewCommitMs = round2(clock.now() - entry.startedAt);
    if (clock.requestFrame === undefined) {
      finish(entry, undefined);
      return;
    }
    entry.frame = clock.requestFrame(() => {
      entry.frame = undefined;
      if (!disposed && pending === entry) finish(entry, round2(clock.now() - entry.startedAt));
    });
    entry.timer = clock.setTimeout(() => {
      entry.timer = undefined;
      if (!disposed && pending === entry) finish(entry, undefined);
    }, FIRST_FRAME_GUARD_MS);
  };

  const routeChanged = (next: string) => {
    if (disposed || next === route) return;
    const previous = route;
    route = next;
    if (pending !== undefined && pending.viewCommitMs === undefined) {
      // A redirect inside the same switch: keep the first start, measure to the final route.
      pending.route = next;
      return;
    }
    if (pending !== undefined) finish(pending, undefined);
    const entry: PendingViewCommit = { startedAt: clock.now(), at: clock.wallNow(), fromRoute: previous, route: next };
    pending = entry;
    clock.queueMicrotask(() => {
      if (disposed || pending !== entry) return;
      entry.timer = clock.setTimeout(() => {
        entry.timer = undefined;
        committed(entry);
      }, 0);
    });
  };

  let lastBeat = clock.now();
  let beatTimer: number | undefined;
  const beat = () => {
    if (disposed) return;
    const now = clock.now();
    const lateMs = now - lastBeat - heartbeatMs;
    if (lateMs > thresholdMs) {
      seq += 1;
      push(longTasks, { seq, route, at: clock.wallNow(), durationMs: round2(lateMs) });
    }
    lastBeat = now;
    beatTimer = clock.setTimeout(beat, heartbeatMs);
  };
  beatTimer = clock.setTimeout(beat, heartbeatMs);

  return {
    routeChanged,
    report: () => ({
      seq,
      heartbeatMs,
      longTaskThresholdMs: thresholdMs,
      viewCommits: [...viewCommits],
      longTasks: [...longTasks],
    }),
    dispose: () => {
      if (disposed) return;
      disposed = true;
      if (beatTimer !== undefined) clock.clearTimeout(beatTimer);
      if (pending?.timer !== undefined) clock.clearTimeout(pending.timer);
      if (pending?.frame !== undefined) clock.cancelFrame?.(pending.frame);
      pending = undefined;
    },
  };
}

const systemPerfClock: VdpPerfClock = {
  now: () => performance.now(),
  wallNow: () => Date.now(),
  setTimeout: (fn, ms) => setTimeout(fn, ms),
  clearTimeout: (id) => clearTimeout(id),
  queueMicrotask: (fn) => queueMicrotask(fn),
  requestFrame: (fn) => requestAnimationFrame(() => fn()),
  cancelFrame: (id) => cancelAnimationFrame(id),
};

const nodes = new Map<string, VdpNodeRegistration>();
let probeInstalled = false;
let probeEnabled = false;
let disposeActiveProbe: (() => void) | undefined;

function noop(): void {}

/** Returns whether VDP probing is active in the current hosted view. */
export function isVdpEnabled(): boolean {
  if (probeInstalled) return probeEnabled;
  return host.available() && host.params.vdpEnabled === true;
}

/** Registers an inspectable/pressable UI node when VDP is enabled; instant no-op when off. */
export function registerVdpNode(registration: VdpNodeRegistration): () => void {
  if (!isVdpEnabled()) return noop;
  nodes.set(registration.testId, registration);
  return () => {
    if (nodes.get(registration.testId) === registration) {
      nodes.delete(registration.testId);
    }
  };
}

/** Registers an inspectable UI node tied to the current nsh reactive owner lifetime. */
export function useVdpNode(registration: VdpNodeRegistration): void {
  if (!isVdpEnabled()) return;
  cleanup(registerVdpNode(registration));
}

/** Non-visual reactive anchor that registers a VDP node while mounted inside JSX branches. */
export function VdpAnchor(props: {
  readonly testId: string;
  readonly role?: string | undefined;
  readonly text?: (() => string | undefined) | undefined;
  readonly getRef?: (() => ViewRef | undefined) | undefined;
  readonly onPress?: (() => void | Promise<void>) | undefined;
}) {
  if (!isVdpEnabled()) return null;
  const role = props.role;
  const getRef = props.getRef;
  useVdpNode({
    testId: untracked(() => props.testId),
    ...(role !== undefined ? { role } : {}),
    ...(props.text !== undefined ? { text: props.text } : {}),
    ...(getRef !== undefined ? { getRef } : {}),
    ...(props.onPress !== undefined ? { onPress: () => props.onPress?.() } : {}),
  });
  return null;
}

function listenDetached(event: string, listener: (payload: unknown) => void): () => void {
  let active = true;
  let off: (() => void) | undefined;
  queueMicrotask(() => {
    if (!active) return;
    off = host.on(event, (payload) => {
      if (active) listener(payload);
    });
  });
  return () => {
    if (!active) return;
    active = false;
    off?.();
    off = undefined;
  };
}

function resolveText(value: string | (() => string | undefined) | undefined): string | undefined {
  if (value === undefined) return undefined;
  if (typeof value === "string") return value;
  try {
    return untracked(value);
  } catch {
    return undefined;
  }
}

function round2(value: number): number {
  return Math.round(value * 100) / 100;
}

async function measureRef(getRef: (() => ViewRef | undefined) | undefined): Promise<VdpUiBounds | undefined> {
  if (!getRef) return undefined;
  let ref: ViewRef | undefined;
  try {
    ref = getRef();
  } catch {
    return undefined;
  }
  if (!ref || typeof ref.measure !== "function") return undefined;
  try {
    const measured = await ref.measure();
    if (!measured) return undefined;
    return {
      x: round2(measured.pagePosition.x),
      y: round2(measured.pagePosition.y),
      width: round2(measured.bounds.size.width),
      height: round2(measured.bounds.size.height),
    };
  } catch {
    return undefined;
  }
}

function currentRouteFor(view: string): string | undefined {
  if (view !== "vibevalley" && view !== "vv") return undefined;
  try {
    const loc = appHistory.read();
    return `${loc.pathname}${loc.search}`;
  } catch {
    return undefined;
  }
}

function currentWindowBounds(): VdpUiBounds {
  try {
    const size = untracked(windowSize);
    return { x: 0, y: 0, width: Math.round(size.width), height: Math.round(size.height) };
  } catch {
    return { x: 0, y: 0, width: 0, height: 0 };
  }
}

async function snapshotNode(reg: VdpNodeRegistration): Promise<VdpUiNode> {
  const text = resolveText(reg.text);
  const route = resolveText(reg.route);
  const bounds = await measureRef(reg.getRef);
  return {
    testId: reg.testId,
    role: reg.role ?? "view",
    ...(text !== undefined ? { text } : {}),
    ...(route !== undefined ? { route } : {}),
    ...(reg.source !== undefined ? { source: reg.source } : {}),
    ...(bounds !== undefined ? { bounds } : {}),
    pressable: typeof reg.onPress === "function",
  };
}

async function collectAllNodes(view: string): Promise<{ route?: string | undefined; bounds: VdpUiBounds; list: VdpUiNode[] }> {
  const route = currentRouteFor(view);
  const bounds = currentWindowBounds();
  const rootNode: VdpUiNode = {
    testId: `view:${view}`,
    role: "root",
    ...(route !== undefined ? { route, text: route } : { text: view }),
    bounds,
    pressable: false,
  };
  const registered = await Promise.all([...nodes.values()].map(snapshotNode));
  const list: VdpUiNode[] = [rootNode];
  if (route !== undefined) {
    list.push({
      testId: "route:current",
      role: "route",
      text: route,
      route,
      pressable: false,
    });
  }
  list.push(...registered);
  return { route, bounds, list };
}

async function buildTree(view: string, maxDepth: number): Promise<VdpUiNode> {
  const route = currentRouteFor(view);
  const bounds = currentWindowBounds();
  const rootId = `view:${view}`;
  // maxDepth 0 is the cheap perf poll: the root alone, without measuring every node.
  const entries = maxDepth === 0 ? [] : [...nodes.values()];
  const snapshots = new Map<string, VdpUiNode>();
  await Promise.all(
    entries.map(async (reg) => {
      snapshots.set(reg.testId, await snapshotNode(reg));
    }),
  );

  const byParent = new Map<string, VdpUiNode[]>();
  const addChild = (parentId: string, child: VdpUiNode) => {
    const existing = byParent.get(parentId);
    if (existing) existing.push(child);
    else byParent.set(parentId, [child]);
  };

  if (route !== undefined) {
    addChild(rootId, {
      testId: "route:current",
      role: "route",
      text: route,
      route,
      pressable: false,
    });
  }

  for (const reg of entries) {
    const snap = snapshots.get(reg.testId);
    if (!snap) continue;
    const parent = reg.parentId !== undefined && snapshots.has(reg.parentId) ? reg.parentId : rootId;
    addChild(parent, snap);
  }

  const attachChildren = (node: VdpUiNode, depth: number): VdpUiNode => {
    if (depth >= maxDepth) return node;
    const kids = byParent.get(node.testId);
    if (!kids || kids.length === 0) return node;
    return {
      ...node,
      children: kids.map((child) => attachChildren(child, depth + 1)),
    };
  };

  return attachChildren(
    {
      testId: rootId,
      role: "root",
      ...(route !== undefined ? { route, text: route } : { text: view }),
      bounds,
      pressable: false,
    },
    0,
  );
}

async function snapshotLayoutNode(reg: VdpNodeRegistration): Promise<VdpLayoutNode> {
  const text = resolveText(reg.text);
  const bounds = await measureRef(reg.getRef);
  let lineCount: number | undefined;
  if (reg.getLineCount !== undefined) {
    try {
      lineCount = untracked(() => reg.getLineCount?.(bounds));
    } catch {
      lineCount = undefined;
    }
  }
  let focused: boolean | undefined;
  if (reg.getFocused !== undefined) {
    try {
      focused = untracked(() => reg.getFocused?.());
    } catch {
      focused = undefined;
    }
  }
  let naturalWidth: number | undefined;
  if (reg.getNaturalWidth !== undefined) {
    try {
      naturalWidth = untracked(() => reg.getNaturalWidth?.());
    } catch {
      naturalWidth = undefined;
    }
  }
  let naturalHeight: number | undefined;
  if (reg.getNaturalHeight !== undefined) {
    try {
      naturalHeight = untracked(() => reg.getNaturalHeight?.());
    } catch {
      naturalHeight = undefined;
    }
  }
  let imageError: boolean | undefined;
  if (reg.getImageError !== undefined) {
    try {
      imageError = untracked(() => reg.getImageError?.());
    } catch {
      imageError = undefined;
    }
  }
  return {
    id: reg.testId,
    role: reg.role ?? "view",
    ...(text !== undefined ? { text } : {}),
    ...(bounds !== undefined ? { bounds } : {}),
    ...(lineCount !== undefined ? { lineCount } : {}),
    ...(focused !== undefined ? { focused } : {}),
    ...(naturalWidth !== undefined ? { naturalWidth } : {}),
    ...(naturalHeight !== undefined ? { naturalHeight } : {}),
    ...(imageError !== undefined ? { imageError } : {}),
    ...(reg.clipsChildren === true ? { clipsChildren: true } : {}),
    pressable: typeof reg.onPress === "function",
  };
}

async function buildLayoutTree(view: string, maxDepth: number): Promise<VdpLayoutNode> {
  const route = currentRouteFor(view);
  const bounds = currentWindowBounds();
  const rootId = `view:${view}`;
  const entries = [...nodes.values()];
  const snapshots = new Map<string, VdpLayoutNode>();
  await Promise.all(
    entries.map(async (reg) => {
      snapshots.set(reg.testId, await snapshotLayoutNode(reg));
    }),
  );

  const byParent = new Map<string, VdpLayoutNode[]>();
  const addChild = (parentId: string, child: VdpLayoutNode) => {
    const existing = byParent.get(parentId);
    if (existing) existing.push(child);
    else byParent.set(parentId, [child]);
  };

  if (route !== undefined) {
    addChild(rootId, {
      id: "route:current",
      role: "route",
      text: route,
      pressable: false,
    });
  }

  for (const reg of entries) {
    const snap = snapshots.get(reg.testId);
    if (!snap) continue;
    const parent = reg.parentId !== undefined && snapshots.has(reg.parentId) ? reg.parentId : rootId;
    addChild(parent, snap);
  }

  const attachChildren = (node: VdpLayoutNode, depth: number): VdpLayoutNode => {
    if (depth >= maxDepth) return node;
    const kids = byParent.get(node.id);
    if (!kids || kids.length === 0) return node;
    return {
      ...node,
      children: kids.map((child) => attachChildren(child, depth + 1)),
    };
  };

  return attachChildren(
    {
      id: rootId,
      role: "surface",
      ...(route !== undefined ? { text: route } : { text: view }),
      bounds,
      pressable: false,
    },
    0,
  );
}

function matchesQuery(node: VdpUiNode, query: { testId?: string | undefined; text?: string | undefined; role?: string | undefined }): boolean {
  if (query.testId !== undefined && node.testId !== query.testId) return false;
  if (query.role !== undefined && node.role.toLowerCase() !== query.role.toLowerCase()) return false;
  if (query.text !== undefined) {
    const needle = query.text.toLowerCase();
    const hay = `${node.text ?? ""} ${node.route ?? ""}`.toLowerCase();
    if (!hay.includes(needle)) return false;
  }
  return true;
}

function formatLogArg(value: unknown): string {
  if (typeof value === "string") return value;
  if (value instanceof Error) return value.stack ?? `${value.name}: ${value.message}`;
  try {
    return JSON.stringify(value);
  } catch {
    return String(value);
  }
}

function formatLogMessage(args: readonly unknown[]): string {
  const joined = args.map(formatLogArg).join(" ");
  if (joined.length <= MAX_LOG_CHARS) return joined;
  return `${joined.slice(0, MAX_LOG_CHARS)}…`;
}

function postResponse(reqId: string, result?: unknown, error?: VdpUiError): void {
  if (!host.available()) return;
  host.post("action", {
    type: "vdp_ui_res",
    reqId,
    ...(error !== undefined ? { error } : { result }),
  });
}

/**
 * Installs the VDP UI probe on the current hosted view.
 * Does nothing (zero listeners, zero console hooks) unless `host.params.vdpEnabled === true`
 * or `options.enabled === true`.
 */
export function installVdpProbe(options?: {
  readonly enabled?: boolean | undefined;
  readonly view?: string | undefined;
  readonly perfClock?: VdpPerfClock | undefined;
}): () => void {
  if (disposeActiveProbe) {
    disposeActiveProbe();
    disposeActiveProbe = undefined;
  }

  const enabled = options?.enabled ?? (host.available() && host.params.vdpEnabled === true);
  probeInstalled = true;
  probeEnabled = enabled;
  if (!enabled || !host.available()) {
    return noop;
  }

  const view = options?.view ?? readHostViewName();
  const activeTimers = new Set<ReturnType<typeof setTimeout>>();
  let disposed = false;

  // Only the routed workbench view switches pages; other hosted views get no heartbeat.
  const routed = view === "vibevalley" || view === "vv";
  const readPathname = () => untracked(() => appHistory.read().pathname);
  const perf = routed ? createVdpPerfTracker({ clock: options?.perfClock ?? systemPerfClock, initialRoute: readPathname() }) : undefined;
  const offHistory = perf !== undefined ? appHistory.subscribe(() => perf.routeChanged(readPathname())) : noop;

  const savedConsole = new Map<ConsoleLevel, (...args: unknown[]) => void>();
  let consoleHooked = false;
  let forwardingLog = false;

  const setLogEnabled = (next: boolean) => {
    if (next === consoleHooked) return;
    if (next) {
      consoleHooked = true;
      for (const level of CONSOLE_LEVELS) {
        const orig = console[level];
        if (typeof orig !== "function") continue;
        savedConsole.set(level, orig);
        console[level] = (...args: unknown[]) => {
          orig.apply(console, args);
          if (forwardingLog || disposed || !host.available()) return;
          forwardingLog = true;
          try {
            host.post("action", {
              type: "vdp_ui_log",
              view,
              level,
              message: formatLogMessage(args),
              time: Date.now(),
            });
          } catch {
            // Never allow debug log forwarding to break app logging.
          } finally {
            forwardingLog = false;
          }
        };
      }
    } else {
      consoleHooked = false;
      for (const [level, orig] of savedConsole) {
        console[level] = orig;
      }
      savedConsole.clear();
    }
  };

  const handleRequest = async (raw: unknown) => {
    const parsed = VdpUiReqSchema.safeParse(raw);
    if (!parsed.success) return;
    const { reqId, method, params = {} } = parsed.data;

    try {
      switch (method) {
        case "UI.getTree": {
          const p = GetTreeParamsSchema.safeParse(params);
          if (!p.success) {
            postResponse(reqId, undefined, { code: VDP_ERR_INVALID_PARAMS, message: p.error.message });
            return;
          }
          const maxDepth = p.data.maxDepth ?? 8;
          const tree = await buildTree(view, maxDepth);
          const route = currentRouteFor(view);
          postResponse(reqId, {
            view,
            ...(route !== undefined ? { route } : {}),
            nodes: [tree],
            ...(perf !== undefined ? { perf: perf.report() } : {}),
          });
          return;
        }
        case "UI.dumpLayout": {
          const p = GetTreeParamsSchema.safeParse(params);
          if (!p.success) {
            postResponse(reqId, undefined, { code: VDP_ERR_INVALID_PARAMS, message: p.error.message });
            return;
          }
          const maxDepth = p.data.maxDepth ?? 16;
          const root = await buildLayoutTree(view, maxDepth);
          const route = currentRouteFor(view);
          postResponse(reqId, {
            view,
            ...(route !== undefined ? { route } : {}),
            root,
          });
          return;
        }
        case "UI.query": {
          const p = QueryParamsSchema.safeParse(params);
          if (!p.success) {
            postResponse(reqId, undefined, { code: VDP_ERR_INVALID_PARAMS, message: p.error.message });
            return;
          }
          const { route, list } = await collectAllNodes(view);
          const matched = list.filter((node) => matchesQuery(node, p.data));
          postResponse(reqId, {
            view,
            ...(route !== undefined ? { route } : {}),
            count: matched.length,
            nodes: matched,
          });
          return;
        }
        case "UI.press": {
          const p = PressParamsSchema.safeParse(params);
          if (!p.success) {
            postResponse(reqId, undefined, { code: VDP_ERR_INVALID_PARAMS, message: p.error.message });
            return;
          }
          const reg = nodes.get(p.data.testId);
          if (!reg) {
            postResponse(reqId, undefined, { code: VDP_ERR_UNAVAILABLE, message: `UI node not found: ${p.data.testId}` });
            return;
          }
          if (typeof reg.onPress !== "function") {
            postResponse(reqId, undefined, { code: VDP_ERR_UNAVAILABLE, message: `UI node is not pressable: ${p.data.testId}` });
            return;
          }
          const bounds = await measureRef(reg.getRef);
          await reg.onPress();
          postResponse(reqId, {
            pressed: true,
            view,
            testId: p.data.testId,
            ...(bounds !== undefined ? { bounds } : {}),
          });
          return;
        }
        case "UI.waitFor": {
          const p = WaitForParamsSchema.safeParse(params);
          if (!p.success) {
            postResponse(reqId, undefined, { code: VDP_ERR_INVALID_PARAMS, message: p.error.message });
            return;
          }
          const timeoutMs = p.data.timeoutMs ?? 5_000;
          const startedAt = Date.now();
          const check = async (): Promise<void> => {
            if (disposed) {
              postResponse(reqId, undefined, { code: VDP_ERR_UNAVAILABLE, message: "UI probe disposed" });
              return;
            }
            const { list } = await collectAllNodes(view);
            const matched = list.filter((node) => matchesQuery(node, p.data));
            const elapsedMs = Date.now() - startedAt;
            if (matched.length > 0) {
              postResponse(reqId, { view, matched: true, node: matched[0], elapsedMs });
              return;
            }
            if (elapsedMs >= timeoutMs) {
              postResponse(reqId, undefined, {
                code: VDP_ERR_TIMEOUT,
                message: `UI.waitFor timed out after ${timeoutMs} ms`,
              });
              return;
            }
            const nextDelay = Math.min(50, Math.max(10, timeoutMs - elapsedMs));
            const timer = setTimeout(() => {
              activeTimers.delete(timer);
              void check();
            }, nextDelay);
            activeTimers.add(timer);
          };
          await check();
          return;
        }
      }
    } catch (err) {
      const message = err instanceof Error ? err.message : String(err);
      postResponse(reqId, undefined, { code: VDP_ERR_UNAVAILABLE, message });
    }
  };

  const offReq = listenDetached("vdp_ui_req", (payload) => {
    void handleRequest(payload);
  });
  const offConfig = listenDetached("vdp_ui_config", (payload) => {
    const parsed = VdpUiConfigSchema.safeParse(payload);
    if (parsed.success) setLogEnabled(parsed.data.logEnabled);
  });

  const dispose = () => {
    if (disposed) return;
    disposed = true;
    offReq();
    offConfig();
    offHistory();
    perf?.dispose();
    setLogEnabled(false);
    for (const timer of activeTimers) clearTimeout(timer);
    activeTimers.clear();
    nodes.clear();
    probeInstalled = false;
    probeEnabled = false;
    if (disposeActiveProbe === dispose) disposeActiveProbe = undefined;
  };
  disposeActiveProbe = dispose;
  return dispose;
}
