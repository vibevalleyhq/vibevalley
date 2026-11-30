import type { Channel, Chat } from "@vibevalley/protocol";
import { channelLabel, channelName } from "@vibevalley/protocol/rules";

export { channelLabel, channelName };

/** The open named channels, in the sidebar order the collab slice sends them in. */
export const topsOf = (chat: Chat | undefined): Channel[] => chat?.channels.filter((c) => c.type === "channel" && c.archived === undefined) ?? [];
