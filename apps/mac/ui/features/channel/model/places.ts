import { t } from "@vibevalley/i18n";
import {
  agentParticipant,
  DEFAULT_ORCHESTRATOR,
  participantRawId,
  type Channel,
  type ChannelSummary,
  type Chat,
  type ChatMessage,
  type Issue,
  type Session,
  type SessionView,
} from "@vibevalley/protocol";
import { channelOf, defaultOf, isOrchestratorSession, sessionChannelId, sessionIssueId, sessionProfile } from "@vibevalley/protocol/rules";

import { compareText, or, spelled } from "../../../infra/base/search";
import { channelLabel, channelName, topsOf } from "../../../infra/channelMeta";

export { channelLabel, channelName, topsOf };

const isTop = (c: Channel) => c.type !== "thread";

export const archivedOf = (chat: Chat | undefined): Channel[] =>
  (chat?.channels.filter((c) => c.type === "channel" && c.archived !== undefined) ?? []).toSorted((a, b) => (b.archived ?? 0) - (a.archived ?? 0));

export type ChatFilter = "all" | "group" | "direct";

export const directPeerOf = (c: Channel | undefined): string | undefined =>
  c?.type === "direct" && c.peer !== undefined ? participantRawId(c.peer) : undefined;

export function sidebarChannelsOf(chat: Chat | undefined, filter: ChatFilter = "all"): Channel[] {
  const list = (chat?.channels ?? []).filter((c) => {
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
  return list.toSorted((a, b) => {
    if (a.default !== b.default) return a.default ? -1 : 1;
    return or((b.last?.at ?? b.at) - (a.last?.at ?? a.at), compareText(a.id, b.id));
  });
}

export const threadsIn = (chat: Chat | undefined, channel: Channel, archived = false): Channel[] =>
  (chat?.channels.filter((c) => c.type === "thread" && c.parent === channel.id && (c.archived !== undefined) === archived) ?? []).toSorted(
    (a, b) => (b.last?.at ?? b.at) - (a.last?.at ?? a.at),
  );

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

const farmLink = /https?:\/\/([^/\s]+)\/chat(?:\/([0-9a-f-]{36}))?\?m=(\d+)/gu;

/** Extracts up to 3 distinct internal chat message links; accepts explicit channel ids from any LAN/local host. */
export function linkedMessages(text: string, chat: Chat | undefined, host: string): LinkedMessage[] {
  const out: LinkedMessage[] = [];
  for (const m of text.matchAll(farmLink)) {
    const channel = m[2] ? channelOf(chat, m[2])?.id : m[1] === host ? defaultOf(chat)?.id : undefined;
    const number = Number(m[3]);
    if (channel && !out.some((l) => l.channel === channel && l.number === number)) out.push({ channel, number });
  }
  return out.slice(0, 3);
}

export const unreadIn = (c: Channel) => c.unread ?? 0;

export const unreadTotal = (chat: Chat | undefined, summary?: ChannelSummary) =>
  summary !== undefined ? summary.unreadTotal : (chat?.channels ?? []).reduce((n, c) => n + unreadIn(c), 0);

export const newestUnread = (c: Channel) => (unreadIn(c) > 0 ? c.lastNumber : undefined);

export const unreadUnder = (chat: Chat | undefined, channel: Channel, summary?: ChannelSummary) => {
  if (summary !== undefined && Object.hasOwn(summary.unreadUnder, channel.id)) {
    return summary.unreadUnder[channel.id] ?? 0;
  }
  return (chat?.channels ?? []).filter((c) => c.id === channel.id || c.parent === channel.id).reduce((n, c) => n + unreadIn(c), 0);
};

const findLast = <T>(xs: readonly T[] | undefined, test: (x: T) => boolean) => xs?.findLast(test);

export const issueThreadOf = (chat: Chat | undefined, issue: string) => findLast(chat?.channels, (c) => c.subjectKind === "issue" && c.subjectId === issue);

export function sessionThreadOf(chat: Chat | undefined, session: Session, issues: readonly Issue[] = []) {
  const issueId = sessionIssueId(session.id, issues);
  if (issueId) return issueThreadOf(chat, issueId);
  return findLast(chat?.channels, (c) => c.subjectKind === "talk" && c.subjectId === session.id);
}

export function threadOwnerOf<S extends Session>(thread: Channel, sessions: readonly S[], issues: readonly Issue[] = []): S | undefined {
  switch (thread.subjectKind) {
    case "issue":
      return findLast(sessions, (h) => sessionIssueId(h.id, issues) === thread.subjectId);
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
  /** True when grouped under the previous message's sender header (same day, within 5 minutes, non-reply). */
  continues: boolean;
  day?: string;
}

const runMs = 5 * 60000;

const senderOf = (m: ChatMessage) => (m.kind === "notice" ? "" : m.from);

export function feedOf(chat: Chat | undefined, said: readonly ChatMessage[], filter = "", now = new Date()): FeedItem[] {
  const threads = new Map<string, Channel>();
  for (const c of chat?.channels ?? []) if (c.type === "thread" && c.root) threads.set(c.root, c);
  const q = filter.trim().toLowerCase();
  const messages = said.filter((m) => !q || m.text.toLowerCase().includes(q));
  let day = "";
  return messages.map((m, i) => {
    const label = dayLabel(m.at, now);
    const before = i > 0 ? messages[i - 1] : undefined;
    const thread = threads.get(m.id);
    const item: FeedItem = {
      message: m,
      ...(thread ? { thread } : {}),
      continues:
        !!before &&
        m.replyTo === undefined &&
        before.reactions.length === 0 &&
        !threads.has(before.id) &&
        senderOf(before) === senderOf(m) &&
        senderOf(m) !== "" &&
        m.at - before.at < runMs &&
        dayLabel(before.at, now) === label,
    };
    if (label !== day) {
      day = label;
      item.day = label;
      item.continues = false;
    }
    return item;
  });
}

export function orchestratorTyping(
  sessions: readonly SessionView[] | undefined,
  channel: Channel | undefined,
): { readonly agent: string; readonly mood: "thinking" | "speaking"; readonly since?: number } | undefined {
  if (!channel) return undefined;
  for (const session of sessions ?? []) {
    const phase = session.phase;
    if (isOrchestratorSession(session) && sessionChannelId(session) === channel.id && phase._tag === "working")
      return {
        agent: sessionProfile(session) ?? DEFAULT_ORCHESTRATOR,
        mood: phase.doing.action === "speaking_text" ? "speaking" : "thinking",
        since: phase.since,
      };
  }
  return undefined;
}

const sameDay = (a: Date, b: Date) => a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();

function dayLabel(at: number, now = new Date()) {
  const d = new Date(Math.round(at));
  if (sameDay(d, now)) return t("web.base.time.today");
  const yesterday = new Date(now);
  yesterday.setDate(now.getDate() - 1);
  if (sameDay(d, yesterday)) return t("web.base.time.yesterday");
  return t("web.base.time.monthDay", { month: d.getMonth() + 1, day: d.getDate() });
}

export function workbenchClock(at: number) {
  const d = new Date(Math.round(at));
  const h12 = d.getHours() % 12 === 0 ? 12 : d.getHours() % 12;
  return t("web.base.time.clock", { am: d.getHours() < 12, hh: String(h12).padStart(2, "0"), mm: String(d.getMinutes()).padStart(2, "0") });
}

export function channelTime(at: number | undefined, now = Date.now()): string {
  if (at === undefined || at <= 0) return "";
  const d = new Date(Math.round(at));
  const ref = new Date(Math.round(now));
  if (sameDay(d, ref)) {
    return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
  }
  const yesterday = new Date(ref);
  yesterday.setDate(ref.getDate() - 1);
  if (sameDay(d, yesterday)) return t("web.base.time.yesterday");
  if (d.getFullYear() === ref.getFullYear()) return `${d.getMonth() + 1}/${d.getDate()}`;
  return `${d.getFullYear()}/${d.getMonth() + 1}/${d.getDate()}`;
}

export interface SwitchTarget {
  readonly kind: "channel" | "direct" | "thread" | "profile";
  /** Channel id, or profile id when no direct channel exists yet. */
  readonly id: string;
  readonly label: string;
  readonly hint: string;
  readonly unread: number;
  readonly at: number;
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
          return { kind: "channel", id: c.id, label: `#${channelName(c)}`, hint: c.category, unread: unreadUnder(chat, c, named.channelSummary), at: at(c) };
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
  // Normalize full-width Chinese IME `#` and `@` prefixes.
  const typed = query.trim().toLowerCase().replace(/^＃/u, "#").replace(/^＠/u, "@");
  const only = typed.startsWith("#") ? "hash" : typed.startsWith("@") ? "at" : undefined;
  const words = only ? typed.slice(1) : typed;
  const kept = targets.filter((target) => {
    if (only === "hash" && target.kind !== "channel" && target.kind !== "thread") return false;
    if (only === "at" && target.kind !== "direct" && target.kind !== "profile") return false;
    return spelled(target.label, words);
  });
  const starts = (target: SwitchTarget) => (words !== "" && target.label.toLowerCase().replace(/^[#@]/u, "").startsWith(words) ? 0 : 1);
  return kept.toSorted((a, b) => or(starts(a) - starts(b), b.unread - a.unread, b.at - a.at, compareText(a.id, b.id))).slice(0, switchMax);
}
