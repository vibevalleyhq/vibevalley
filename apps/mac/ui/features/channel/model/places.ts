import { t } from "@vibevalley/i18n";
import {
  agentParticipant,
  DEFAULT_ORCHESTRATOR,
  isHumanParticipant,
  participantRawId,
  type Channel,
  type ChannelSummary,
  type Chat,
  type ChatMessage,
  type Issue,
  type Session,
  type SessionView,
  type SwitchTarget,
} from "@vibevalley/protocol";

import { dayKeyOf, dayLabel } from "../../../infra/base/format";
import { channelLabel, channelName, channelOf, defaultOf, topsOf } from "../../../infra/channelMeta";
import { coreBridge } from "../../../infra/rich";

export { channelLabel, channelName, topsOf };

const isTop = (c: Channel) => c.type !== "thread";

// The collab slice sends channels in sidebar order (default, placed, recent, archived): these only pick from it.

export const archivedOf = (chat: Chat | undefined): Channel[] => chat?.channels.filter((c) => c.type === "channel" && c.archived !== undefined) ?? [];

export type ChatFilter = "all" | "group" | "direct";

export const directPeerOf = (c: Channel | undefined): string | undefined =>
  c?.type === "direct" && c.peer !== undefined ? participantRawId(c.peer) : undefined;

export function sidebarChannelsOf(chat: Chat | undefined, filter: ChatFilter = "all"): Channel[] {
  return (chat?.channels ?? []).filter((c) => {
    if (c.archived !== undefined) return false;
    switch (filter) {
      case "all":
        return c.type === "channel" || c.type === "direct";
      case "group":
        return c.type === "channel";
      case "direct":
        return c.type === "direct";
    }
  });
}

export const threadsIn = (chat: Chat | undefined, channel: Channel, archived = false): Channel[] =>
  chat?.channels.filter((c) => c.type === "thread" && c.parent === channel.id && (c.archived !== undefined) === archived) ?? [];

export function pointedAt(path: string): number | undefined {
  const m = /[?&]m=(\d+)/u.exec(path);
  return m ? Number(m[1]) : undefined;
}

export function topOf(chat: Chat | undefined, c: Channel | undefined) {
  if (!c) return defaultOf(chat);
  if (isTop(c)) return c;
  return channelOf(chat, c.parent) ?? defaultOf(chat);
}

export const chatPath = (c: Channel | undefined) => (!c || c.default ? "/chat" : `/chat/${c.id}`);

export const messagePath = (c: Channel | undefined, number: number) => `${chatPath(c)}?m=${number}`;

export function parentAt(chat: Chat | undefined, thread: Channel) {
  if (thread.type !== "thread" || thread.rootNumber === undefined) return undefined;
  const channel = thread.parent ?? defaultOf(chat)?.id;
  return channel ? { channel, number: thread.rootNumber } : undefined;
}

export interface LinkedMessage {
  readonly channel: string;
  readonly number: number;
}

const farmLink = /(?:https?:\/\/([^/\s]+)|(?:^|[\s([「『"'`]))\/chat(?:\/([0-9a-f-]{36}))?\?m=(\d+)/gu;

/** Extracts up to 3 distinct internal chat message links; accepts both absolute URLs and relative `/chat/...?m=N` links produced by "Copy link". */
export function linkedMessages(text: string, chat: Chat | undefined, host: string): LinkedMessage[] {
  const out: LinkedMessage[] = [];
  for (const m of text.matchAll(farmLink)) {
    const linkHost = m[1];
    const channel = m[2] ? channelOf(chat, m[2])?.id : linkHost === undefined || linkHost === host ? defaultOf(chat)?.id : undefined;
    const number = Number(m[3]);
    if (channel && !out.some((l) => l.channel === channel && l.number === number)) out.push({ channel, number });
  }
  return out.slice(0, 3);
}

export const unreadIn = (c: Channel) => c.unread ?? 0;

/** The first message to put the "new" line over: one by someone else, past what was read, that was already there
 * when the list opened (`openedTo`). What arrives while the channel is on screen is read as it lands, so no line. */
export function firstUnreadId(messages: readonly ChatMessage[], readTo: number, openedTo: number): string | undefined {
  return messages.find((m) => m.number > readTo && m.number <= openedTo && !isHumanParticipant(m.from))?.id;
}

export const unreadTotal = (summary: ChannelSummary | undefined) => summary?.unreadTotal ?? 0;

export const newestUnread = (c: Channel) => (unreadIn(c) > 0 ? c.lastNumber : undefined);

/** A channel's unread with its threads', as the collab slice counts it. */
export const unreadUnder = (channel: Channel, summary: ChannelSummary | undefined) => summary?.unreadUnder[channel.id] ?? 0;

const findLast = <T>(xs: readonly T[] | undefined, test: (x: T) => boolean) => xs?.findLast(test);

export const issueThreadOf = (chat: Chat | undefined, issue: string) => findLast(chat?.channels, (c) => c.subjectKind === "issue" && c.subjectId === issue);

export function sessionThreadOf(chat: Chat | undefined, session: SessionView) {
  const issueId = session.issue;
  if (issueId) return issueThreadOf(chat, issueId);
  return findLast(chat?.channels, (c) => c.subjectKind === "talk" && c.subjectId === session.id);
}

export function threadOwnerOf(thread: Channel, sessions: readonly SessionView[]): SessionView | undefined {
  switch (thread.subjectKind) {
    case "issue":
      return findLast(sessions, (h) => h.issue === thread.subjectId);
    case "talk":
      return sessions.find((h) => h.id === thread.subjectId);
    default:
      return undefined;
  }
}

const head = (text: string) => {
  const flat = text.replace(/\s+/gu, " ");
  return flat.length > 24 ? flat.slice(0, 24) : flat;
};

export function threadTitle(thread: Channel, issues: Issue[] = [], sessions: Session[] = []) {
  switch (thread.subjectKind) {
    case "issue": {
      const issue = issues.find((i) => i.id === thread.subjectId);
      return issue ? head(issue.title) : t("web.channel.names.issueThread");
    }
    case "talk":
    default: {
      if (thread.subjectKind === "talk" && thread.subjectId) {
        const session = sessions.find((h) => h.id === thread.subjectId);
        return t("web.channel.names.talkThread", { who: session?.name || thread.title || (thread.subjectId ?? "") });
      }
      return thread.title || t("web.channel.names.thread");
    }
  }
}

interface FeedItem {
  message: ChatMessage;
  thread?: Channel;
  /** Drawn under the previous message's sender header, as Rust's `fold_feed` decides. */
  continues: boolean;
  day?: string;
}

export const HANDED_REACTION_EMOJI = "👀";

/**
 * Maps each message id to the automated non-human participants whose latest `👀` receipt
 * landed on that message, preventing historical rows from repeating receipt badges.
 */
export function latestHandedByMessage(messages: readonly ChatMessage[]): ReadonlyMap<string, readonly string[]> {
  const latestByParticipant = new Map<string, string>();
  for (const m of messages) {
    for (const r of m.reactions) {
      if (r.emoji !== HANDED_REACTION_EMOJI) continue;
      for (const participant of r.by) {
        if (!isHumanParticipant(participant)) {
          latestByParticipant.set(participant, m.id);
        }
      }
    }
  }
  const byMessage = new Map<string, string[]>();
  for (const [participant, messageId] of latestByParticipant) {
    const list = byMessage.get(messageId);
    if (list !== undefined) list.push(participant);
    else byMessage.set(messageId, [participant]);
  }
  return byMessage;
}

/** The channel's messages as the list draws them; without `VvCore` (headless tests) each message stands alone. */
export function feedOf(chat: Chat | undefined, said: readonly ChatMessage[], filter = "", now = new Date()): FeedItem[] {
  const threads = new Map<string, Channel>();
  for (const c of chat?.channels ?? []) if (c.type === "thread" && c.root) threads.set(c.root, c);
  const q = filter.trim().toLowerCase();
  const messages = said.filter((m) => !q || m.text.toLowerCase().includes(q));
  const rows = coreBridge()?.foldChannelFeed?.(
    messages.map((m) => ({
      sender: m.kind === "notice" ? "" : m.from,
      at: Math.round(m.at),
      dayKey: dayKeyOf(m.at),
      isReply: m.replyTo !== undefined,
      hasReactions: m.reactions.length > 0,
      startsThread: threads.has(m.id),
    })),
  );
  return messages.map((m, i) => {
    const thread = threads.get(m.id);
    return {
      message: m,
      ...(thread ? { thread } : {}),
      continues: rows?.[i]?.continues ?? false,
      ...(rows?.[i]?.newDay === true ? { day: dayLabel(m.at, now) } : {}),
    };
  });
}

export function orchestratorTyping(
  sessions: readonly SessionView[] | undefined,
  channel: Channel | undefined,
): { readonly agent: string; readonly mood: "thinking" | "speaking"; readonly since?: number } | undefined {
  if (!channel) return undefined;
  for (const session of sessions ?? []) {
    const phase = session.phase;
    if (session.orchestrator === true && session.channel === channel.id && phase._tag === "working")
      return {
        agent: session.profile ?? DEFAULT_ORCHESTRATOR,
        mood: phase.doing.action === "speaking_text" ? "speaking" : "thinking",
        since: phase.since,
      };
  }
  return undefined;
}

const switchMax = 12;

export function switchTargets(
  chat: Chat | undefined,
  query: string,
  named: {
    readonly issues?: Issue[];
    readonly sessions?: Session[];
    readonly profiles?: readonly { id: string; name: string }[];
    readonly channelSummary?: ChannelSummary | undefined;
  } = {},
): SwitchTarget[] {
  const all = (chat?.channels ?? []).filter((c) => c.archived === undefined);
  const at = (c: Channel) => c.last?.at ?? c.at;
  const peers = new Set(all.filter((c) => c.type === "direct").map((c) => c.peer));
  const targets: SwitchTarget[] = [
    ...all.map((c): SwitchTarget => {
      switch (c.type) {
        case "channel":
          return { kind: "channel", id: c.id, label: `#${channelName(c)}`, hint: c.category, unread: unreadUnder(c, named.channelSummary), at: at(c) };
        case "direct":
          return { kind: "direct", id: c.id, label: `@${channelName(c)}`, hint: t("web.channel.switcher.direct"), unread: unreadIn(c), at: at(c) };
        case "thread":
          return {
            kind: "thread",
            id: c.id,
            label: threadTitle(c, named.issues, named.sessions),
            hint: channelLabel(topOf(chat, c)),
            unread: unreadIn(c),
            at: at(c),
          };
      }
    }),
    ...(named.profiles ?? [])
      .filter((p) => !peers.has(agentParticipant(p.id)))
      .map((p): SwitchTarget => ({ kind: "profile", id: p.id, label: `@${p.name}`, hint: t("web.channel.switcher.newDirect"), unread: 0, at: 0 })),
  ];
  // Rust ranks them, matching pinyin; without `VvCore` (headless tests) they keep the sidebar's order.
  const ranked = coreBridge()?.rankSwitchTargets?.(targets, query, switchMax);
  return ranked === undefined ? targets.slice(0, switchMax) : ranked.flatMap((i) => targets[i] ?? []);
}
