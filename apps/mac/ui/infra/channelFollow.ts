import type { ChannelEvent, ChatMessage } from "@vibevalley/protocol";
import { mergeChannelMessages } from "@vibevalley/protocol/store";

import { api, reasonOf } from "./api";
import { omitUndefined } from "./base/omit";
import { followChannel } from "./gateway";
import { type Accessor, createEffect, createSignal } from "./solid";

const chatPage = 50;

export interface Followed {
  /** By number, oldest first. */
  readonly messages: readonly ChatMessage[];
  /** The first message is among them. */
  readonly complete: boolean;
  /** The newest page has been read. */
  readonly ready: boolean;
  /** Why the newest page could not be read; it is asked again a moment later, and this goes once it is in. */
  readonly error?: string;
  /** An older page is on its way: a second ask waits for it. */
  readonly loadingOlder?: true;
}

const empty: Followed = { messages: [], complete: false, ready: false };

/** Where a channel's follower goes on from: the newest change it has. */
const revisionOf = (messages: readonly ChatMessage[]) => messages.reduce((n, m) => Math.max(n, m.revision), 0);

/** Following again after the line broke or the farm ended it: from a second, doubling to half a minute. */
const againMs = 1000;
const againMaxMs = 30_000;

interface Entry {
  followed: Followed;
  readonly listeners: Set<() => void>;
  /** Told of changes without keeping the channel followed (a quoted message). */
  readonly watchers: Set<() => void>;
  stop: (() => void) | undefined;
  retry?: ReturnType<typeof setTimeout>;
  /** Moves on each start and stop: a late answer to an earlier one is dropped. */
  epoch: number;
  /** Tries since the line last held: the wait before the next doubles with each. */
  misses?: number;
  /** A reset is being read: the newest page replaces what is shown instead of joining it. */
  replacing?: boolean;
}

const entries = new Map<string, Entry>();

const singles = new Map<string, ChatMessage | undefined>();
const unreadSingles = new Set<string>();
const waiters = new Map<string, Set<() => void>>();
const singleKey = (channel: string, number: number) => `${channel}:${number}`;
/** The newest few roots read on their own; one read before those is read again when shown. */
const singlesKept = 200;

function keepSingle(key: string, message: ChatMessage | undefined) {
  singles.set(key, message);
  for (const old of singles.keys()) {
    if (singles.size <= singlesKept) break;
    singles.delete(old);
  }
}

// Channels nobody shows now, the longest unshown first. A few stay read, so going back to one just left picks up where it was without a page read again.
const idle: string[] = [];
const idleKept = 8;

const entryOf = (id: string) => {
  let e = entries.get(id);
  if (!e) entries.set(id, (e = { followed: empty, listeners: new Set(), watchers: new Set(), epoch: 0, stop: undefined }));
  return e;
};

/** A channel left keeps only its newest pages read; scrolling back reads the rest again. */
const idleMessagesKept = 2 * chatPage;

const leave = (id: string) => {
  const e = entries.get(id);
  if (e && e.followed.messages.length > idleMessagesKept) {
    e.followed = { ...e.followed, messages: e.followed.messages.slice(-idleMessagesKept), complete: false };
  }
  idle.push(id);
  while (idle.length > idleKept) {
    const gone = idle.shift();
    if (gone !== undefined) entries.delete(gone);
  }
};

const set = (e: Entry, followed: Followed) => {
  e.followed = followed;
  for (const l of e.listeners) l();
  for (const w of e.watchers) w();
};

const halt = (e: Entry) => {
  e.epoch++;
  clearTimeout(e.retry);
  e.stop?.();
  e.stop = undefined;
};

function again(id: string, e: Entry) {
  e.stop = undefined;
  if (e.listeners.size === 0) return;
  clearTimeout(e.retry);
  e.misses = (e.misses ?? 0) + 1;
  e.retry = setTimeout(() => void (e.listeners.size > 0 && start(id, e)), Math.min(againMs * 2 ** (e.misses - 1), againMaxMs));
}

function onEvent(id: string, e: Entry, ev: ChannelEvent) {
  e.misses = 0;
  switch (ev._tag) {
    case "Message": {
      const single = singleKey(id, ev.message.number);
      // A thread's root read once on its own: an edit or a delete heard here is its copy now.
      if (singles.has(single)) singles.set(single, ev.message);
      // A change to a message older than the pages read is read with them when they are.
      const first = e.followed.messages[0]?.number;
      if (!e.followed.complete && first !== undefined && ev.message.number < first) return;
      return set(e, { ...e.followed, messages: mergeChannelMessages(e.followed.messages, [ev.message]) });
    }
    case "Delta": {
      const idx = e.followed.messages.findIndex((m) => m.id === ev.messageId);
      if (idx < 0) return;
      const cur = e.followed.messages[idx];
      if (cur === undefined) return;
      const next = [...e.followed.messages];
      next[idx] = { ...cur, text: cur.text + ev.chunk };
      return set(e, { ...e.followed, messages: next });
    }
    case "Reset":
      // Too far behind to catch up: the newest page again, and on from there; what is shown stays until it is in.
      halt(e);
      e.replacing = true;
      set(e, { ...e.followed, ready: false });
      return void start(id, e);
  }
}

async function start(id: string, e: Entry) {
  const epoch = ++e.epoch;
  if (!e.followed.ready) {
    const page = await api.channel.message.list({ id, limit: chatPage }).then(
      (got) => ({ got }),
      (error: unknown) => ({ error: reasonOf(error) }),
    );
    if (epoch !== e.epoch) return;
    if ("error" in page) {
      set(e, { ...e.followed, error: page.error });
      return again(id, e);
    }
    const kept = e.replacing === true ? [] : e.followed.messages;
    e.replacing = false;
    set(e, { messages: mergeChannelMessages(kept, page.got), complete: page.got.length < chatPage, ready: true });
  }
  e.stop = followChannel(
    id,
    revisionOf(e.followed.messages),
    (ev) => onEvent(id, e, ev),
    () => again(id, e),
  );
}

/** Shared live message store for followed channels and single thread roots. */
export const followed = {
  get: (id: string): Followed => entries.get(id)?.followed ?? empty,
  /** Followed while anyone listens. */
  subscribe(id: string, listener: () => void): () => void {
    const e = entryOf(id);
    const at = idle.indexOf(id);
    if (at >= 0) idle.splice(at, 1);
    e.listeners.add(listener);
    if (e.listeners.size === 1) void start(id, e);
    return () => {
      e.listeners.delete(listener);
      if (e.listeners.size > 0) return;
      halt(e);
      leave(id);
    };
  },
  /** Told when a channel someone follows changes, without following it: showing one quoted message reads only it. */
  watch(id: string, listener: () => void): () => void {
    const e = entryOf(id);
    e.watchers.add(listener);
    return () => {
      e.watchers.delete(listener);
      // An entry made only to watch goes with its last watcher; one followed or kept read stays.
      if (e.listeners.size === 0 && e.watchers.size === 0 && !e.followed.ready && !idle.includes(id)) entries.delete(id);
    };
  },
  async loadOlder(id: string) {
    const e = entryOf(id);
    if (e.followed.complete || e.followed.loadingOlder) return;
    set(e, { ...e.followed, loadingOlder: true });
    const page = await api.channel.message.list(omitUndefined({ id, before: e.followed.messages[0]?.number, limit: chatPage })).then(
      (got) => ({ got }),
      (error: unknown) => ({ error: reasonOf(error) }),
    );
    const { loadingOlder: _loading, ...settled } = e.followed;
    if ("error" in page) return set(e, { ...settled, error: page.error });
    const { error: _, ...was } = settled;
    set(e, { ...was, messages: mergeChannelMessages(settled.messages, page.got), complete: page.got.length < chatPage });
  },
  /** A message by its place, from a channel followed or read once for it: a thread's root. */
  message(channel: string, number: number, listener: () => void): ChatMessage | undefined {
    const shown = entries.get(channel)?.followed.messages.find((m) => m.number === number);
    if (shown) return shown;
    const key = singleKey(channel, number);
    // Everyone who asks while it is read is told once it is in, not only the first.
    const waiting = waiters.get(key);
    if (waiting) waiting.add(listener);
    else if (!singles.has(key) && !unreadSingles.has(key)) {
      waiters.set(key, new Set([listener]));
      void api.channel.message
        .list({ id: channel, before: number + 1, limit: 1 })
        .then(
          (page) =>
            keepSingle(
              key,
              page.find((m) => m.number === number),
            ),
          // Not kept as missing: asked again a moment later, not at once (the listeners told below would ask again).
          () => {
            unreadSingles.add(key);
            setTimeout(() => unreadSingles.delete(key), againMs);
          },
        )
        .finally(() => {
          const told = waiters.get(key) ?? new Set();
          waiters.delete(key);
          for (const l of told) l();
        });
    }
    return singles.get(key);
  },
};

/** A channel's messages while it is shown; empty with none. */
export function useFollowed(id: Accessor<string | undefined>): Accessor<Followed> {
  const [said, setFollowed] = createSignal<Followed>(empty);
  createEffect(id, (at) => {
    if (!at) return void setFollowed(empty);
    setFollowed(followed.get(at));
    return followed.subscribe(at, () => setFollowed(followed.get(at)));
  });
  return said;
}

/** A message by its place (a thread's parent) while it is shown. */
export function useMessage(at: Accessor<{ channel: string; number: number } | undefined>): Accessor<ChatMessage | undefined> {
  const [message, setMessage] = createSignal<ChatMessage | undefined>(undefined);
  createEffect(at, (p) => {
    if (!p) return setMessage(undefined);
    const read = () => setMessage(followed.message(p.channel, p.number, read));
    read();
    // A channel followed for its own page may come to have it; showing it alone does not follow the channel.
    return followed.watch(p.channel, read);
  });
  return message;
}
