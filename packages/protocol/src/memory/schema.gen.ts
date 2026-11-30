// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import { ActorKind, SessionId } from "../common/schema.gen";
import * as T from "./shapes.gen";

export const MemoryKind = z.enum(T.MemoryKindValues) satisfies Codec<T.MemoryKind>;

export const RecallPreview = z.object({
  lines: z.array(z.string()),
  chars: z.number(),
  limit: z.number(),
}) satisfies Codec<T.RecallPreview>;

export const Memory = z.object({
  id: z.string(),
  agent: z.string(),
  kind: MemoryKind,
  text: z.string(),
  author: ActorKind,
  repo: z.exactOptional(z.string()),
  session: z.exactOptional(SessionId),
  at: z.number(),
  recalled: z.number(),
  recalledAt: z.exactOptional(z.number()),
  fading: z.boolean(),
  source: z.exactOptional(z.string()),
  scope: z.exactOptional(z.string()),
  title: z.exactOptional(z.string()),
  importance: z.exactOptional(z.number()),
  replacedBy: z.exactOptional(z.string()),
}) satisfies Codec<T.Memory>;

export const MemoryRequest = z.object({
  text: z.string(),
  repo: z.exactOptional(z.string()),
  requestKey: z.exactOptional(z.string()),
  kind: z.exactOptional(MemoryKind),
  scope: z.exactOptional(z.string()),
  title: z.exactOptional(z.string()),
  importance: z.exactOptional(z.number()),
}) satisfies Codec<T.MemoryRequest>;

export const MemoryListInput = z.object({
  agent: z.string(),
}) satisfies Codec<T.MemoryListInput>;

export const MemoryRecallInput = z.object({
  agent: z.string(),
  repo: z.exactOptional(z.string()),
  text: z.exactOptional(z.string()),
}) satisfies Codec<T.MemoryRecallInput>;

export const MemoryCreateInput = z.object({
  agent: z.string(),
  text: z.string(),
  repo: z.exactOptional(z.string()),
  requestKey: z.exactOptional(z.string()),
  kind: z.exactOptional(MemoryKind),
  scope: z.exactOptional(z.string()),
  title: z.exactOptional(z.string()),
  importance: z.exactOptional(z.number()),
}) satisfies Codec<T.MemoryCreateInput>;

export const MemorySearchInput = z.object({
  agent: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  text: z.exactOptional(z.string()),
}) satisfies Codec<T.MemorySearchInput>;

export const MemoryDeleteInput = z.object({
  agent: z.string(),
  memory: z.string(),
}) satisfies Codec<T.MemoryDeleteInput>;
