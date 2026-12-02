// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import type { Attachment } from "../attachment/shapes.gen";
import type { Actor, MessageId, Outcome, ParticipantId, SessionId, Spent } from "../common/shapes.gen";
import type { NoteCard, NoteViewContext } from "../note/shapes.gen";

export const MessageKindValues = ["chat", "dispatch", "report", "notice"] as const;
export type MessageKind = (typeof MessageKindValues)[number];

/**
 * One message as the channel feed folder needs it (`vibevalley_core::channel::fold_feed`): no text or payloads cross the bridge.
 */
export type FeedFoldEntry = {
/**
 * Who said it; empty for a notice, which never joins a run.
 */
sender: string, at: number,
/**
 * Calendar day bucket (local `YYYY-M-D`): a new day starts with a day line.
 */
dayKey: string, isReply: boolean, hasReactions: boolean, startsThread: boolean, };

/**
 * How the feed draws one message, in the order the entries came.
 */
export type FeedFoldRow = {
/**
 * Drawn under the previous message's sender header.
 */
continues: boolean,
/**
 * A day line goes above it.
 */
newDay: boolean, };

/**
 * What a quick-switcher row leads to.
 */
export const SwitchTargetKindValues = ["channel", "direct", "thread", "profile"] as const;
/**
 * What a quick-switcher row leads to.
 */
export type SwitchTargetKind = (typeof SwitchTargetKindValues)[number];

/**
 * One quick-switcher row (`vibevalley_core::channel::rank_switch_targets` orders them).
 */
export type SwitchTarget = { kind: SwitchTargetKind,
/**
 * Channel id, or profile id when no direct channel exists yet.
 */
id: string, label: string, hint: string, unread: number, at: number, };

export type ChannelSummary = { unreadTotal: number, unreadUnder: { [key in string]: number }, };

export const NotifyValues = ["all", "mentions", "none"] as const;
export type Notify = (typeof NotifyValues)[number];

export type Embed = { url: string, title: string, description: string, site: string, image: string, };

export type Reaction = { emoji: string, by: Array<string>, };

export type ChatMessage = { id: MessageId, number: number, channel: string, from: string, actor: Actor, name: string, agent?: string, kind: MessageKind, text: string, mentions: Array<string>, session?: SessionId, run?: string, outcome: Outcome | null, spent?: Spent, spoken: boolean,
/**
 * Client-supplied idempotency key echoed on user messages so pending UI rows reconcile.
 */
sendKey?: string, at: number,
/**
 * Channel revision at last write; higher revision wins when reconciling copies.
 */
revision: number, replyTo?: number, edited?: number,
/**
 * Timestamp of deletion; text and attachments are cleared while `number` is preserved.
 */
deleted?: number, pinned?: number, reactions: Array<Reaction>, attachments: Array<Attachment>, embeds: Array<Embed>, note?: NoteCard, viewContext?: NoteViewContext, };

export const ChannelTypeValues = ["channel", "direct", "thread"] as const;
export type ChannelType = (typeof ChannelTypeValues)[number];

export const SubjectKindValues = ["issue", "talk"] as const;
export type SubjectKind = (typeof SubjectKindValues)[number];

export type ChannelLast = { from: string, name: string, text: string, at: number, };

export type Channel = { id: string, type: ChannelType,
/**
 * Fallback destination when no channel is specified (e.g. connectors, voice calls); true on exactly one channel.
 */
default: boolean, peer?: string,
/**
 * Resolved orchestrator profile id for unaddressed @orchestrator mentions or delegated work in this place.
 */
orchestrator?: string, members?: Array<string>, parent?: string, category: string,
/**
 * Where the user placed it in the sidebar (ascending); unplaced ones follow by latest activity.
 */
position?: number, archived?: number, notify: Notify, root?: MessageId, rootNumber?: number, name?: string, description: string, repo?: string, subjectKind: SubjectKind | null, subjectId?: string, lastNumber?: number, replies: number, read?: number,
/**
 * Count of non-notice messages from others after `read`; omitted when 0.
 */
unread?: number, title: string, last?: ChannelLast, at: number, };

export type UserMention = { message: ChatMessage, channel: string, address: string, };

export type Chat = { channels: Array<Channel>, userMentions: Array<UserMention>, };

/**
 * `Reset` is emitted when the subscriber falls too far behind to catch up incrementally.
 */
export type ChannelEvent = { "_tag": "Message", message: ChatMessage, } | { "_tag": "Delta", messageId: string, chunk: string, } | { "_tag": "Reset", };

/**
 * Structured slash-command invocation sent with a channel message.
 */
export type ChannelCommand = { name: string, args: string, };

export type SayRequest = { id: string, text: string, from?: ParticipantId, fromName?: string, viewContext?: NoteViewContext, replyTo?: number, attachments?: Array<string>, station?: number, agent?: string, repo?: string, sendKey?: string,
/**
 * Orchestrator profile id that alone receives this message (e.g. `/imagegen`).
 */
to?: string,
/**
 * Optional slash skill invocation parsed by the channel composer.
 */
command?: ChannelCommand, };

export type ChannelUpdate = { description?: string, repo?: string, name?: string,
/**
 * "" removes the channel from its category.
 */
category?: string,
/**
 * Sidebar placement before this channel id; "" places it last.
 */
before?: string,
/**
 * Orchestrator profile ids only.
 */
members?: Array<string>, };

export type ChannelRequest = { name: string, description?: string, repo?: string, };

export type ChatReadRequest = { number: number, };

export type MessageEdit = { id: MessageId, text: string, from?: ParticipantId,
/**
 * Omit to keep all existing attachments; pass a subset to remove the rest.
 */
attachments?: Array<string>, };

export type NotifyRequest = { id: string, notify: Notify, };

export type ReactionSet = { id: MessageId, emoji: string, on: boolean, from?: ParticipantId, };

export type OnSet = { id: string, on: boolean, };

export type MessageSearch = { text: string,
/**
 * Searches this channel and its threads; omit to search the entire space.
 */
channel?: string, };

export type ChannelUnread = {
/**
 * Address format: `#channel`, `#channel:n` for threads, `@user` for direct channels.
 */
channel: string, unread: number, mentionsYou: boolean, latest?: string, };

export type MessageHit = { message: ChatMessage, channel: string, address: string, };

export type FactMessageChanged = { "type": "messageChanged", at: number, message: ChatMessage, thread?: string, answers?: SessionId, };

export type FactChannelChanged = { "type": "channelChanged", at: number, channel: Channel, };

export type FactChannelRemoved = { "type": "channelRemoved", at: number, id: string, };

export type FactUserMentionsChanged = { "type": "userMentionsChanged", at: number, mentions: Array<UserMention>, };

export type ChannelUpdateInput = { id: string, description?: string, repo?: string, name?: string, category?: string, before?: string, members?: Array<string>, };

export type ChannelDefaultSetInput = { id: string, };

export type ChannelMessageListInput = { id: string, before?: number, limit?: number, };

export type ChannelMarkReadInput = { id: string, number: number, from?: ParticipantId, };

export type ChannelMessageDeleteInput = { id: MessageId, };

export type ChannelPinSetInput = { id: MessageId, on: boolean, };

export type ChannelPinListInput = { id: string, };

export type ChannelThreadCreateInput = { id: MessageId, requestKey?: string, };

export type ChannelDirectCreateInput = { agent: string, from?: ParticipantId, };

export type ChannelMarkUnreadInput = { id: string, number: number, from?: ParticipantId, };
