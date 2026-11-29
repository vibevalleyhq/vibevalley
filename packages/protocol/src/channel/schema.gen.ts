// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const MessageKind = z.enum(T.MessageKindValues) satisfies Codec<T.MessageKind>;
export const Notify = z.enum(T.NotifyValues) satisfies Codec<T.Notify>;
export const ChannelType = z.enum(T.ChannelTypeValues) satisfies Codec<T.ChannelType>;
export const SubjectKind = z.enum(T.SubjectKindValues) satisfies Codec<T.SubjectKind>;
