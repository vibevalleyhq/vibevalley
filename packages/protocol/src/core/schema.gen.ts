// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const SliceKind = z.enum(T.SliceKindValues) satisfies Codec<T.SliceKind>;
export const NoticeLevel = z.enum(T.NoticeLevelValues) satisfies Codec<T.NoticeLevel>;
export const RetroWindow = z.enum(T.RetroWindowValues) satisfies Codec<T.RetroWindow>;

export const Health = z.object({
  ok: z.boolean(),
  version: z.string(),
}) satisfies Codec<T.Health>;

export const ChannelFollowPayload = z.object({
  id: z.string(),
  after: z.number(),
}) satisfies Codec<T.ChannelFollowPayload>;

export const ChannelReportsPayload = z.object({
  after: z.exactOptional(z.string()),
}) satisfies Codec<T.ChannelReportsPayload>;

export const IssueRetroGetInput = z.object({
  window: z.exactOptional(RetroWindow),
}) satisfies Codec<T.IssueRetroGetInput>;

export const RetroDurationStats = z.object({
  sampleCount: z.number(),
  medianMs: z.exactOptional(z.number()),
  p90Ms: z.exactOptional(z.number()),
}) satisfies Codec<T.RetroDurationStats>;

export const RetroBreakdownBucket = z.object({
  key: z.string(),
  totalCount: z.number(),
  completedCount: z.number(),
  canceledCount: z.number(),
  overdueCount: z.number(),
  reworkCount: z.number(),
  medianCycleMs: z.exactOptional(z.number()),
}) satisfies Codec<T.RetroBreakdownBucket>;
