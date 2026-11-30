// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import { MessageId } from "../common/schema.gen";
import * as T from "./shapes.gen";

export const MessageKind = z.enum(T.MessageKindValues) satisfies Codec<T.MessageKind>;
export const Notify = z.enum(T.NotifyValues) satisfies Codec<T.Notify>;
export const ChannelType = z.enum(T.ChannelTypeValues) satisfies Codec<T.ChannelType>;
export const SubjectKind = z.enum(T.SubjectKindValues) satisfies Codec<T.SubjectKind>;

export const Embed = z.object({
  url: z.string(),
  title: z.string(),
  description: z.string(),
  site: z.string(),
  image: z.string(),
}) satisfies Codec<T.Embed>;

export const Reaction = z.object({
  emoji: z.string(),
  by: z.array(z.string()),
}) satisfies Codec<T.Reaction>;

export const ChannelLast = z.object({
  from: z.string(),
  name: z.string(),
  text: z.string(),
  at: z.number(),
}) satisfies Codec<T.ChannelLast>;

export const Channel = z.object({
  id: z.string(),
  type: ChannelType,
  default: z.boolean(),
  peer: z.exactOptional(z.string()),
  orchestrator: z.exactOptional(z.string()),
  members: z.exactOptional(z.array(z.string())),
  parent: z.exactOptional(z.string()),
  category: z.string(),
  position: z.exactOptional(z.number()),
  archived: z.exactOptional(z.number()),
  notify: Notify,
  root: z.exactOptional(MessageId),
  rootNumber: z.exactOptional(z.number()),
  name: z.exactOptional(z.string()),
  description: z.string(),
  repo: z.exactOptional(z.string()),
  subjectKind: SubjectKind.nullable(),
  subjectId: z.exactOptional(z.string()),
  lastNumber: z.exactOptional(z.number()),
  replies: z.number(),
  read: z.exactOptional(z.number()),
  unread: z.exactOptional(z.number()),
  title: z.string(),
  last: z.exactOptional(ChannelLast),
  at: z.number(),
}) satisfies Codec<T.Channel>;

export const ChannelCommand = z.object({
  name: z.string(),
  args: z.string(),
}) satisfies Codec<T.ChannelCommand>;

export const ChannelUpdate = z.object({
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  name: z.exactOptional(z.string()),
  category: z.exactOptional(z.string()),
  before: z.exactOptional(z.string()),
  members: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.ChannelUpdate>;

export const ChannelRequest = z.object({
  name: z.string(),
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
}) satisfies Codec<T.ChannelRequest>;

export const ChatReadRequest = z.object({
  number: z.number(),
}) satisfies Codec<T.ChatReadRequest>;

export const NotifyRequest = z.object({
  id: z.string(),
  notify: Notify,
}) satisfies Codec<T.NotifyRequest>;

export const OnSet = z.object({
  id: z.string(),
  on: z.boolean(),
}) satisfies Codec<T.OnSet>;

export const MessageSearch = z.object({
  text: z.string(),
  channel: z.exactOptional(z.string()),
}) satisfies Codec<T.MessageSearch>;

export const ChannelUnread = z.object({
  channel: z.string(),
  unread: z.number(),
  mentionsYou: z.boolean(),
  latest: z.exactOptional(z.string()),
}) satisfies Codec<T.ChannelUnread>;

export const ChannelUpdateInput = z.object({
  id: z.string(),
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  name: z.exactOptional(z.string()),
  category: z.exactOptional(z.string()),
  before: z.exactOptional(z.string()),
  members: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.ChannelUpdateInput>;

export const ChannelDefaultSetInput = z.object({
  id: z.string(),
}) satisfies Codec<T.ChannelDefaultSetInput>;

export const ChannelMessageListInput = z.object({
  id: z.string(),
  before: z.exactOptional(z.number()),
  limit: z.exactOptional(z.number()),
}) satisfies Codec<T.ChannelMessageListInput>;

export const ChannelMessageDeleteInput = z.object({
  id: MessageId,
}) satisfies Codec<T.ChannelMessageDeleteInput>;

export const ChannelPinSetInput = z.object({
  id: MessageId,
  on: z.boolean(),
}) satisfies Codec<T.ChannelPinSetInput>;

export const ChannelPinListInput = z.object({
  id: z.string(),
}) satisfies Codec<T.ChannelPinListInput>;

export const ChannelThreadCreateInput = z.object({
  id: MessageId,
  requestKey: z.exactOptional(z.string()),
}) satisfies Codec<T.ChannelThreadCreateInput>;
