import {
  type ChatProjectionDelta,
  type ChatSessionProjection,
  type ChatMessage,
  type ChatTelemetry,
  type Session,
  type SessionInteractionRequest,
  type SessionPermissionRequest,
  type SessionWatchEvent,
  type SliceKind,
  SliceKindValues,
  type SliceMap,
} from "../index";

export type LinkState = "connecting" | "open" | "lost";

export type { SliceMap };
export {
  canonicalizeInput,
  endpointQueryKey,
  endpointReadTags,
  endpointWriteTags,
  resourceTag,
  resourceTagKey,
  tagsOverlap,
  type EndpointQueryKey,
  type ResourceTag,
} from "./resources";

export interface SliceSubscriptionTransport {
  readonly slice: <K extends SliceKind>(kind: K, on: (data: SliceMap[K]) => void) => () => void;
}

export interface SliceStore {
  readonly get: <K extends SliceKind>(kind: K) => SliceMap[K] | undefined;
  readonly subscribe: (kind: SliceKind, listener: () => void) => () => void;
  readonly refresh: (kind: SliceKind) => void;
  readonly link: () => LinkState;
  readonly subscribeLink: (listener: () => void) => () => void;
  readonly reconnectAll: () => void;
}

interface SliceChannel<T> {
  value: T | undefined;
  readonly listeners: Set<() => void>;
  stop: (() => void) | undefined;
  readonly connect: () => void;
  readonly disconnect: () => boolean;
}

/** Platform-agnostic refcounted 6-slice subscription store shared by desktop and mobile clients. */
export function createSliceStore(getTransport: () => SliceSubscriptionTransport): SliceStore {
  let currentLink: LinkState = "connecting";
  const linkListeners = new Set<() => void>();

  const setLink = (next: LinkState): void => {
    if (currentLink === next) return;
    currentLink = next;
    for (const listener of [...linkListeners]) listener();
  };

  const makeChannel = <K extends SliceKind>(kind: K): SliceChannel<SliceMap[K]> => {
    const channel: SliceChannel<SliceMap[K]> = {
      value: undefined,
      listeners: new Set(),
      stop: undefined,
      connect: () => {
        channel.stop?.();
        channel.stop = getTransport().slice(kind, (data) => {
          channel.value = data;
          setLink("open");
          for (const listener of [...channel.listeners]) listener();
        });
      },
      disconnect: () => {
        if (!channel.stop) return false;
        channel.stop();
        channel.stop = undefined;
        channel.value = undefined;
        for (const listener of [...channel.listeners]) listener();
        return true;
      },
    };
    return channel;
  };

  const channels: { readonly [K in SliceKind]: SliceChannel<SliceMap[K]> } = {
    board: makeChannel("board"),
    sessions: makeChannel("sessions"),
    collab: makeChannel("collab"),
    inbox: makeChannel("inbox"),
    ops: makeChannel("ops"),
    farm: makeChannel("farm"),
  };

  return {
    get: <K extends SliceKind>(kind: K): SliceMap[K] | undefined => channels[kind].value,
    subscribe: (kind: SliceKind, listener: () => void): (() => void) => {
      const channel = channels[kind];
      channel.listeners.add(listener);
      if (!channel.stop) channel.connect();
      return () => {
        channel.listeners.delete(listener);
        if (channel.listeners.size > 0) return;
        channel.stop?.();
        channel.stop = undefined;
        channel.value = undefined;
      };
    },
    refresh: (kind: SliceKind): void => {
      const channel = channels[kind];
      if (channel.listeners.size === 0) return;
      channel.connect();
    },
    link: (): LinkState => currentLink,
    subscribeLink: (listener: () => void): (() => void) => {
      linkListeners.add(listener);
      return () => {
        linkListeners.delete(listener);
      };
    },
    reconnectAll: (): void => {
      const active: SliceKind[] = [];
      for (const kind of SliceKindValues) {
        if (channels[kind].disconnect()) active.push(kind);
      }
      setLink("connecting");
      for (const kind of active) channels[kind].connect();
    },
  };
}

/** One watched session as the server folds it: its state, what waits on the user, and its chat. */
export interface SessionWatchState {
  readonly session?: Session;
  readonly chat: ChatSessionProjection;
  readonly pendingPermissions: readonly SessionPermissionRequest[];
  readonly pendingInteractions: readonly SessionInteractionRequest[];
  readonly missing: boolean;
}

const EMPTY_TELEMETRY: ChatTelemetry = {
  cachedRead: 0,
  uncachedInput: 0,
  totalInput: 0,
  output: 0,
  reasoning: 0,
  contextUsed: 0,
  contextWindow: 200_000,
  contextPct: 0,
  cacheHitPct: 0,
  turns: 0,
  toolCount: 0,
  hasData: false,
};

export const EMPTY_CHAT: ChatSessionProjection = { visibleSteps: [], feedItems: [], telemetry: EMPTY_TELEMETRY, toolEntries: [] };

export const EMPTY_SESSION_WATCH_STATE: SessionWatchState = {
  chat: EMPTY_CHAT,
  pendingPermissions: [],
  pendingInteractions: [],
  missing: false,
};

const splice = <T>(list: readonly T[], from: number, rest: readonly T[]): T[] => [...list.slice(0, from), ...rest];

/**
 * The chat after one `session.watch` delta: each list keeps its items before the splice's `from` and takes the rest.
 * The server folds the events (`crates/core/src/chat_watch.rs`); this only places what it sent.
 */
export function applyChatDelta(chat: ChatSessionProjection, delta: ChatProjectionDelta): ChatSessionProjection {
  return {
    visibleSteps: splice(chat.visibleSteps, delta.visible.from, delta.visible.steps),
    feedItems: splice(chat.feedItems, delta.feed.from, delta.feed.items),
    toolEntries: splice(chat.toolEntries, delta.tools.from, delta.tools.entries),
    telemetry: delta.telemetry,
    ...(delta.latestTodos !== undefined ? { latestTodos: delta.latestTodos } : {}),
  };
}

/**
 * What a follower of one channel holds after `more` arrives (a `channel.message.list` page or a `channel.follow` event):
 * one copy per message number, ascending. An arriving copy replaces the held one unless its `revision` is older, since a
 * page read and an event can cross in flight. Held to `merge_channel_messages` in `crates/core/src/channel.rs` by
 * `crates/protocol/golden/channel_messages.json`.
 */
export function mergeChannelMessages(held: readonly ChatMessage[], more: readonly ChatMessage[]): ChatMessage[] {
  const byNumber = new Map(held.map((m) => [m.number, m]));
  for (const m of more) {
    const had = byNumber.get(m.number);
    if (had === undefined || m.revision >= had.revision) byNumber.set(m.number, m);
  }
  return [...byNumber.values()].toSorted((a, b) => a.number - b.number);
}

/** A `SessionWatchEvent` placed into the watched session: the server's state, its chat snapshot, or a chat delta. */
export function applySessionWatchEvent(prev: SessionWatchState, event: SessionWatchEvent): SessionWatchState {
  switch (event.kind) {
    case "state":
      return {
        ...prev,
        session: event.session,
        pendingPermissions: event.pendingPermissions,
        pendingInteractions: event.pendingInteractions,
        missing: false,
      };
    case "history":
      return { ...prev, chat: event.projection };
    case "event":
      return { ...prev, chat: applyChatDelta(prev.chat, event.delta) };
    case "missing":
      return { ...prev, missing: true };
  }
}
