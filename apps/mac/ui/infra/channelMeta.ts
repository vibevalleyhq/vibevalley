import type { Channel, Chat } from "@vibevalley/protocol";

/** The channel words go to when none is named. */
export const defaultOf = (chat: Chat | undefined): Channel | undefined => chat?.channels.find((c) => c.default);

/** A channel by its id; none when no id is given. */
export const channelOf = (chat: Chat | undefined, id: string | undefined): Channel | undefined => (id ? chat?.channels.find((c) => c.id === id) : undefined);

/** Display name of a channel (title for direct messages, name or title otherwise). */
export const channelName = (c: Channel | undefined): string => (c?.type === "direct" ? c.title : (c?.name ?? c?.title ?? ""));

/** Prefixed channel label (`#name` for channels/threads, title for direct messages). */
export const channelLabel = (c: Channel | undefined): string => (c?.type === "direct" ? channelName(c) : `#${channelName(c)}`);

/** The open named channels, in the sidebar order the collab slice sends them in. */
export const topsOf = (chat: Chat | undefined): Channel[] => chat?.channels.filter((c) => c.type === "channel" && c.archived === undefined) ?? [];
