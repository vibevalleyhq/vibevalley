import { type Channel, type Chat, type ChatMessage, type CollabSlice, LOCAL_USER_PARTICIPANT, type Notify } from "@vibevalley/protocol";

import { api } from "../../../infra/api";
import { useActive } from "../../../infra/base/activity";
import { type Followed, followed, useFollowed } from "../../../infra/channelFollow";
import { useCollabSlice } from "../../../infra/frame";
import { type Accessor, createEffect, createMemo } from "../../../infra/solid";
import { defineAtom } from "../../../infra/state/atom";
import { defineIntent, type Intent, type Intents, sendReplacing, useIntents } from "../../../infra/state/intent";
import { newestUnread } from "./places";

export interface ReactionMark {
  readonly channel: string;
  readonly id: ChatMessage["id"];
  readonly emoji: string;
  readonly on: boolean;
}

export interface PinMark {
  readonly channel: string;
  readonly id: ChatMessage["id"];
  readonly on: boolean;
  readonly at: number;
}

const copyOf = (channel: string, id: string) => followed.get(channel).messages.find((m) => m.id === id);

const reacted = (m: Pick<ChatMessage, "reactions">, emoji: string) => m.reactions.some((r) => r.emoji === emoji && r.by.includes(LOCAL_USER_PARTICIPANT));

export const reactionSet = defineIntent<ReactionMark, ChatMessage>({
  send: (r) => api.channel.reaction.set({ id: r.id, emoji: r.emoji, on: r.on }),
  confirmed: (i) => {
    const m = copyOf(i.input.channel, i.input.id);
    return m !== undefined && reacted(m, i.input.emoji) === i.input.on;
  },
  watch: (r, changed) => followed.subscribe(r.channel, changed),
});

export const pinSet = defineIntent<PinMark, ChatMessage>({
  send: (p) => api.channel.pin.set({ id: p.id, on: p.on }),
  confirmed: (i) => {
    const m = copyOf(i.input.channel, i.input.id);
    return m !== undefined && (m.pinned !== undefined) === i.input.on;
  },
  watch: (p, changed) => followed.subscribe(p.channel, changed),
});

export interface ArchiveMark {
  readonly id: string;
  readonly on: boolean;
  readonly at: number;
}

export interface NotifyMark {
  readonly id: string;
  readonly notify: Notify;
}

const channelIn = (collab: CollabSlice | undefined, id: string) => collab?.chat?.channels.find((c) => c.id === id);

export interface ReadMark {
  readonly channel: string;
  readonly number: number;
}

/** Server sets read to number - 1 (clamped at 0). */
const unreadUpTo = (number: number) => Math.max(0, number - 1);

const readMark = defineIntent<ReadMark, void, "collab">({
  slice: "collab",
  send: (r) => api.channel.markRead({ id: r.channel, number: r.number }),
  confirmed: (collab, i) => (channelIn(collab, i.input.channel)?.read ?? 0) >= i.input.number,
});

export const unreadMark = defineIntent<ReadMark, void, "collab">({
  slice: "collab",
  send: (r) => api.channel.markUnread({ id: r.channel, number: r.number }),
  confirmed: (collab, i) => (channelIn(collab, i.input.channel)?.read ?? 0) <= unreadUpTo(i.input.number),
});

const sameChannel = (a: ReadMark, b: ReadMark) => a.channel === b.channel;

// Channels marked unread while open stay unread until the user navigates away.
const held = defineAtom<ReadonlySet<string>>(new Set());
const release = (channel: string) => held.update((h) => new Set([...h].filter((c) => c !== channel)));

export function markUnread(intents: Intents<ReadMark, void>, mark: ReadMark, say: (reason: string) => void) {
  held.update((h) => new Set([...h, mark.channel]));
  setMark(intents, mark, sameChannel, (reason) => {
    release(mark.channel);
    say(reason);
  });
}

function markedRead(c: Channel, unreads: readonly Intent<ReadMark, void>[]): Channel {
  const mark = unreads.findLast((u) => u.input.channel === c.id);
  if (mark === undefined) return c;
  const read = unreadUpTo(mark.input.number);
  return (c.read ?? 0) <= read ? c : { ...c, read };
}

export function useMarkRead(channel: Accessor<Channel | undefined>, say: (reason: string) => void, canMark?: Accessor<boolean>) {
  const reads = useIntents(readMark);
  const routeActive = useActive();
  createEffect(
    () => channel()?.id,
    (id) => () => {
      if (id) release(id);
    },
  );
  // Release `held` when the keep-alive route goes inactive so returning later clears unread normally.
  createEffect(
    () => routeActive(),
    (active) => {
      if (!active) {
        const id = channel()?.id;
        if (id) release(id);
      }
    },
    { defer: true },
  );
  createEffect(
    () => {
      if (!routeActive() || (canMark !== undefined && !canMark())) return undefined;
      const c = channel();
      const number = c && !held.get().has(c.id) ? newestUnread(c) : undefined;
      // Return a primitive key so Solid skips re-running when channel and number are unchanged.
      return c && number !== undefined ? `${c.id}\n${number}` : undefined;
    },
    (read) => {
      if (!read) return;
      const [id = "", n = ""] = read.split("\n");
      setMark(reads, { channel: id, number: Number(n) }, sameChannel, say);
    },
  );
}

export const archiveSet = defineIntent<ArchiveMark, void, "collab">({
  slice: "collab",
  send: (a) => api.channel.archive.set({ id: a.id, on: a.on }),
  confirmed: (collab, i) => {
    const c = channelIn(collab, i.input.id);
    return c !== undefined && (c.archived !== undefined) === i.input.on;
  },
});

export const notifySet = defineIntent<NotifyMark, void, "collab">({
  slice: "collab",
  send: (n) => api.channel.notify.set({ id: n.id, notify: n.notify }),
  confirmed: (collab, i) => (channelIn(collab, i.input.id)?.notify ?? "all") === i.input.notify,
});

export function setMark<I, R>(intents: Intents<I, R>, input: I, same: (a: I, b: I) => boolean, say: (reason: string) => void) {
  void sendReplacing(intents, input, same).done.then((end) => {
    if (end?.phase !== "failed") return;
    intents.drop(end.key);
    say(end.fault.reason);
  });
}

export const sameReaction = (a: ReactionMark, b: ReactionMark) => a.id === b.id && a.emoji === b.emoji;
export const sameMessage = (a: { readonly id: string }, b: { readonly id: string }) => a.id === b.id;

function withReaction(m: ChatMessage, emoji: string, on: boolean): ChatMessage {
  if (reacted(m, emoji) === on) return m;
  const had = m.reactions.some((r) => r.emoji === emoji);
  const reactions = on
    ? had
      ? m.reactions.map((r) => (r.emoji === emoji ? { ...r, by: [...r.by, LOCAL_USER_PARTICIPANT] } : r))
      : [...m.reactions, { emoji, by: [LOCAL_USER_PARTICIPANT] }]
    : m.reactions.flatMap((r) => (r.emoji !== emoji ? [r] : r.by.length > 1 ? [{ ...r, by: r.by.filter((b) => b !== LOCAL_USER_PARTICIPANT) }] : []));
  return { ...m, reactions };
}

function markedMessages(
  messages: readonly ChatMessage[],
  reactions: readonly Intent<ReactionMark, ChatMessage>[],
  pins: readonly Intent<PinMark, ChatMessage>[],
): readonly ChatMessage[] {
  if (reactions.length === 0 && pins.length === 0) return messages;
  return messages.map((m) => {
    let shown = m;
    for (const r of reactions) if (r.input.id === m.id) shown = withReaction(shown, r.input.emoji, r.input.on);
    const pin = pins.findLast((p) => p.input.id === m.id);
    if (pin !== undefined && (shown.pinned !== undefined) !== pin.input.on) {
      const { pinned: _, ...rest } = shown;
      shown = pin.input.on ? { ...rest, pinned: pin.input.at } : rest;
    }
    return shown;
  });
}

export function useMarkedFollowed(id: Accessor<string | undefined>): Accessor<Followed> {
  const said = useFollowed(id);
  const reactions = useIntents(reactionSet);
  const pins = useIntents(pinSet);
  return createMemo(() => {
    const f = said();
    const messages = markedMessages(f.messages, reactions.list(), pins.list());
    return messages === f.messages ? f : { ...f, messages };
  });
}

interface ChannelMarks {
  readonly archives: readonly Intent<ArchiveMark, void>[];
  readonly notifies: readonly Intent<NotifyMark, void>[];
  readonly unreads: readonly Intent<ReadMark, void>[];
}

function markedChannel(c: Channel, marks: ChannelMarks): Channel {
  let shown = markedRead(c, marks.unreads);
  const archive = marks.archives.findLast((a) => a.input.id === c.id);
  if (archive && (shown.archived !== undefined) !== archive.input.on) {
    const { archived: _, ...rest } = shown;
    shown = archive.input.on ? { ...rest, archived: archive.input.at } : rest;
  }
  const notify = marks.notifies.findLast((n) => n.input.id === c.id);
  if (notify && (shown.notify ?? "all") !== notify.input.notify) shown = { ...shown, notify: notify.input.notify };
  return shown;
}

function markedChat(chat: Chat | undefined, marks: ChannelMarks): Chat | undefined {
  if (!chat || (marks.archives.length === 0 && marks.notifies.length === 0 && marks.unreads.length === 0)) return chat;
  return { ...chat, channels: chat.channels.map((c) => markedChannel(c, marks)) };
}

export function useMarkedChat() {
  const collab = useCollabSlice();
  const archives = useIntents(archiveSet);
  const notifies = useIntents(notifySet);
  const unreads = useIntents(unreadMark);
  return createMemo(() => markedChat(collab()?.chat, { archives: archives.list(), notifies: notifies.list(), unreads: unreads.list() }));
}

export const markState = <I>(intents: readonly Intent<I, unknown>[], is: (input: I) => boolean): "pending" | undefined =>
  intents.some((i) => is(i.input) && i.phase !== "failed") ? "pending" : undefined;
