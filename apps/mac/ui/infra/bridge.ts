// Rust side: crates/server/src/gateway/bridge, apps/mac/src/hosted; action and event names must match there.
import { cleanup, host, signal, type Signal } from "nsh";

import {
  createLogger,
  type Envelope,
  type HostAction,
  type HostEventTypes,
  type HostFrameTypes,
  type SliceKind,
  type SliceMap,
  trustedHostEvent,
  trustedHostFrame,
  trustedSlice,
} from "@vibevalley/protocol";
import { BizCode } from "@vibevalley/protocol/api";

import { readHostViewName } from "./hostParams";

export type { Envelope };

let counter = 0;
const nextId = () => `${Date.now().toString(36)}.${(++counter).toString(36)}`;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function decodeFrameEnvelope(payload: unknown): FrameEnvelope<unknown> | null {
  if (!isRecord(payload)) return null;
  const rev = payload.rev;
  if (typeof rev !== "number" || !Number.isFinite(rev)) return null;
  return { rev, data: payload.data };
}

/** The shell answers in the contract's envelope; this only tells an envelope from a stray payload. */
function isEnvelope(value: unknown): value is Envelope {
  return isRecord(value) && typeof value.bizCode === "number" && typeof value.message === "string";
}

/**
 * Registers a `host.on` listener outside any active nsh reactive owner.
 *
 * nsh attaches `host.on` cleanup to the current component or `effect` owner
 * (`undo_with_owner`), which would silently drop RPC replies, frame streams,
 * or live subscriptions whenever that transient owner re-runs or disposes.
 * Deferring to a microtask runs unowned; nsh's HostInbox buffers any event
 * sent before the listener attaches and delivers it once registered.
 */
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

/**
 * One op by name, answered by the server or the shell. Never rejects for a refusal: that is an envelope with a non-zero
 * bizCode; `signal` aborting rejects with its reason.
 */
export function call(op: string, payload: unknown = null, options?: { readonly signal?: AbortSignal | undefined }): Promise<Envelope> {
  return new Promise((resolve, reject) => {
    if (!host.available()) {
      resolve({ bizCode: BizCode.ServiceUnavailable, message: "no host to answer this call" });
      return;
    }
    const signal = options?.signal;
    if (signal?.aborted === true) {
      reject(signal.reason);
      return;
    }
    const id = nextId();
    const onAbort = () => {
      stop();
      reject(signal?.reason);
    };
    const stop = listenDetached(`reply:${id}`, (envelope) => {
      stop();
      signal?.removeEventListener("abort", onAbort);
      resolve(isEnvelope(envelope) ? envelope : { bizCode: BizCode.ServiceUnavailable, message: `${op}: the bridge answered with no envelope` });
    });
    signal?.addEventListener("abort", onAbort, { once: true });
    host.post("action", { type: "call", id, op, payload });
  });
}

/** A signal that aborts after `ms`: for an op that must answer in time (the shell's update check, a capture). */
export function deadline(ms: number): AbortSignal {
  const controller = new AbortController();
  setTimeout(() => controller.abort(new Error(`no answer in ${ms} ms`)), ms);
  return controller.signal;
}

export type FrameEnvelope<T> = { rev: number; data: T };

interface TopicEntry {
  readonly store: Signal<FrameEnvelope<unknown> | null>;
  readonly listeners: Set<(data: unknown) => void>;
  latest: FrameEnvelope<unknown> | null;
  watchers: number;
  detach?: () => void;
}

const SLICE_PREFIX = "slice:";
const isSliceTopic = (name: string): boolean => name.startsWith(SLICE_PREFIX);

const topics = new Map<string, TopicEntry>();
/** Permanent server topics; the view asks for them once, on first use. */
const serverTopics = new Set(["live"]);

function ensureEntry(name: string): TopicEntry {
  let entry = topics.get(name);
  if (entry) return entry;
  entry = {
    store: signal<FrameEnvelope<unknown> | null>(null),
    listeners: new Set(),
    latest: null,
    watchers: 0,
  };
  topics.set(name, entry);
  return entry;
}

const bridgeLog = createLogger("bridge");

function attachTopicListener(name: string, entry: TopicEntry): () => void {
  return listenDetached(`frame:${name}`, (payload) => {
    const env = decodeFrameEnvelope(payload);
    if (env === null) {
      bridgeLog.error(`dropped malformed frame envelope (${name})`, { payload });
      return;
    }
    entry.latest = env;
    entry.store.set(env);
    // A slice receipt releases the next snapshot. Other non-live receipts feed the debug dump.
    if (name !== "live") host.post("action", { type: "applied", topic: name, rev: env.rev });
    for (const listener of [...entry.listeners]) listener(env.data);
  });
}

function acquireSlice(name: string): { readonly entry: TopicEntry; readonly release: () => void } {
  const entry = ensureEntry(name);
  entry.watchers += 1;
  if (entry.watchers === 1) {
    entry.detach = attachTopicListener(name, entry);
    if (host.available()) host.post("action", { type: "watch", topic: name });
  }
  let released = false;
  return {
    entry,
    release: () => {
      if (released) return;
      released = true;
      entry.watchers -= 1;
      if (entry.watchers > 0) return;
      entry.detach?.();
      entry.detach = undefined;
      entry.latest = null;
      entry.store.set(null);
      if (host.available()) host.post("action", { type: "unwatch", topic: name });
    },
  };
}

function topic(name: string): TopicEntry {
  const existing = topics.get(name);
  if (existing && existing.detach !== undefined) return existing;
  const entry = ensureEntry(name);
  entry.detach = attachTopicListener(name, entry);
  if (serverTopics.has(name) && host.available()) host.post("action", { type: "watch", topic: name });
  return entry;
}

/** A listener joining an active topic gets the newest cached frame at once. */
export function watchSlice(kind: SliceKind, listener: (data: unknown) => void): () => void {
  const name = `${SLICE_PREFIX}${kind}`;
  const { entry, release } = acquireSlice(name);
  entry.listeners.add(listener);
  if (entry.latest !== null) listener(entry.latest.data);
  let active = true;
  return () => {
    if (!active) return;
    active = false;
    entry.listeners.delete(listener);
    release();
  };
}

/** The shell's frame `name` (reactive), typed by the generated `HostFrameTypes`; `null` until the first one comes. */
export function frame<N extends keyof HostFrameTypes>(name: N): () => HostFrameTypes[N] | null {
  const { store } = topic(name);
  return () => {
    const raw = store()?.data;
    return raw === undefined || raw === null ? null : trustedHostFrame(name, raw);
  };
}

/** Each event `name` the shell sends this view, typed by the generated `HostEventTypes`. Returns how to stop. */
export function onHostEvent<N extends keyof HostEventTypes>(name: N, listener: (data: HostEventTypes[N]) => void): () => void {
  return host.on(name, (raw) => listener(trustedHostEvent(name, raw)));
}

/** Subscribes to a native GPUI surface push event (e.g. Dolly playback or sheet frame events). */
export function onNativeEvent(event: string, listener: (data: unknown) => void): () => void {
  return host.on(event, listener);
}

/** Invokes a native GPUI surface RPC handler registered on `HostChannel` (e.g. Dolly playback). */
export function callNative<T>(name: string, data: unknown = {}, options?: { readonly timeout?: number }): Promise<T> {
  return host.call<T>(name, data, options);
}

/** Reactive slice reader: the bridge is trusted, so a frame is typed as it comes. */
export function sliceFrame<K extends SliceKind>(kind: K): () => SliceMap[K] | null {
  const { entry, release } = acquireSlice(`${SLICE_PREFIX}${kind}`);
  cleanup(release);
  return () => {
    const raw = entry.store()?.data;
    return raw === undefined || raw === null ? null : trustedSlice(kind, raw);
  };
}

/** The frame's revision (reactive): goes up by one per frame this view received. */
export function frameRev(name: string): () => number {
  if (isSliceTopic(name)) {
    const { entry, release } = acquireSlice(name);
    cleanup(release);
    return () => entry.store()?.rev ?? 0;
  }
  const { store } = topic(name);
  return () => store()?.rev ?? 0;
}

/** Subscribes to each incoming frame payload on `name` (validating the FrameEnvelope wrapper). */
function onFrame(name: string, listener: (data: unknown) => void): () => void {
  const { listeners } = topic(name);
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** Every LiveEvent from now on. Returns how to stop listening. */
export function onLive(listener: (event: unknown) => void): () => void {
  return onFrame("live", listener);
}

/** One of api.ts's subscriptions (`channel.follow`, ...). `ended` gets `null` when the server ended it,
 * or the refusal's envelope. Returns how to stop it. */
export function subscribe(name: string, payload: unknown, on: (event: unknown) => void, ended: (why: Envelope | null) => void): () => void {
  const id = nextId();
  let open = true;
  const off = listenDetached(`sub:${id}`, (message) => {
    if (!open || typeof message !== "object" || message === null) return;
    if ("end" in message) {
      open = false;
      off();
      if (message.end === null || message.end === undefined) {
        ended(null);
      } else {
        ended(isEnvelope(message.end) ? message.end : null);
      }
    } else if ("event" in message) {
      on(message.event);
    } else {
      on(undefined);
    }
  });
  host.post("action", { type: "subscribe", id, name, payload });
  return () => {
    if (!open) return;
    open = false;
    off();
    host.post("action", { type: "unsubscribe", id });
  };
}

/** Intent for the shell (VibeValley's own panels): open a file, stage, switch project... */
export function act(action: HostAction): void {
  if (!host.available()) return;
  host.post("action", action);
}

/** Which surface this view shows (set by Rust before the bundle loads). */
export function viewName(): string {
  return readHostViewName();
}
