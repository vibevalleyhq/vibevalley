// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const RuntimeCapability = z.enum(T.RuntimeCapabilityValues) satisfies Codec<T.RuntimeCapability>;
export const Via = z.enum(T.ViaValues) satisfies Codec<T.Via>;
export const McpHostId = z.enum(T.McpHostIdValues) satisfies Codec<T.McpHostId>;
export const McpTransportKind = z.enum(T.McpTransportKindValues) satisfies Codec<T.McpTransportKind>;
export const McpServerTransportKind = z.enum(T.McpServerTransportKindValues) satisfies Codec<T.McpServerTransportKind>;

export const RuntimeQuota = z.object({
  left: z.exactOptional(z.number()),
  text: z.string(),
}) satisfies Codec<T.RuntimeQuota>;

export const ModelEntry = z.object({
  id: z.string(),
  name: z.string(),
  effortLevels: z.array(z.string()),
  defaultEffort: z.exactOptional(z.string()),
  isDefault: z.boolean(),
}) satisfies Codec<T.ModelEntry>;

export const UsageWindow = z.object({
  label: z.string(),
  usedPercent: z.number(),
  resetsAt: z.number().nullable(),
}) satisfies Codec<T.UsageWindow>;

export const Balance = z.object({
  currency: z.string(),
  amount: z.number(),
}) satisfies Codec<T.Balance>;

export const InventoryEntry = z.object({
  name: z.string(),
  description: z.string(),
  source: z.string(),
  enabled: z.boolean(),
}) satisfies Codec<T.InventoryEntry>;

export const RuntimeRefreshInput = z.object({
  id: z.string(),
}) satisfies Codec<T.RuntimeRefreshInput>;

export const McpListInput = z.object({
  repoPath: z.exactOptional(z.string()),
}) satisfies Codec<T.McpListInput>;

export const McpInstallInput = z.object({
  host: McpHostId,
  repoPath: z.exactOptional(z.string()),
  gitExclude: z.exactOptional(z.boolean()),
}) satisfies Codec<T.McpInstallInput>;

export const McpUninstallInput = z.object({
  host: McpHostId,
  repoPath: z.exactOptional(z.string()),
  cleanupLegacyGlobal: z.exactOptional(z.boolean()),
}) satisfies Codec<T.McpUninstallInput>;

export const McpServerListInput = z.object({
  host: McpHostId,
}) satisfies Codec<T.McpServerListInput>;

export const McpServerToggleInput = z.object({
  host: McpHostId,
  name: z.string(),
  enabled: z.boolean(),
}) satisfies Codec<T.McpServerToggleInput>;

export const McpServerRemoveInput = z.object({
  host: McpHostId,
  name: z.string(),
}) satisfies Codec<T.McpServerRemoveInput>;
