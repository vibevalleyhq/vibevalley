// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import { KeyStatus } from "../common/schema.gen";
import * as T from "./shapes.gen";

export const MemorySourceKind = z.enum(T.MemorySourceKindValues) satisfies Codec<T.MemorySourceKind>;
export const Missing = z.enum(T.MissingValues) satisfies Codec<T.Missing>;
export const Feature = z.enum(T.FeatureValues) satisfies Codec<T.Feature>;

export const MemorySourceInfo = z.object({
  name: z.string(),
  label: z.string(),
  on: z.boolean(),
  off: z.string(),
  canList: z.boolean(),
  canForget: z.boolean(),
  transcripts: z.boolean(),
}) satisfies Codec<T.MemorySourceInfo>;

export const MemorySource = z.object({
  kind: MemorySourceKind,
  url: z.string(),
  enabled: z.boolean(),
  read: z.boolean(),
  write: z.boolean(),
  everything: z.boolean(),
  user: z.exactOptional(z.string()),
  key: KeyStatus,
}) satisfies Codec<T.MemorySource>;

export const SpacePaths = z.object({
  repos: z.string(),
}) satisfies Codec<T.SpacePaths>;

export const UserProfile = z.object({
  displayName: z.exactOptional(z.string()),
  avatarAttachmentId: z.exactOptional(z.string()),
  avatarPreset: z.exactOptional(z.string()),
  tagline: z.exactOptional(z.string()),
}) satisfies Codec<T.UserProfile>;

export const MemorySourceUpdate = z.object({
  kind: MemorySourceKind,
  url: z.string(),
  enabled: z.boolean(),
  read: z.boolean(),
  write: z.boolean(),
  everything: z.exactOptional(z.boolean()),
  user: z.exactOptional(z.string()),
  key: z.exactOptional(z.string()),
}) satisfies Codec<T.MemorySourceUpdate>;
