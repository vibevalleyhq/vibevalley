import { z } from "zod";

import type { Codec } from "../codec";
import { codePoints, KeyStatus } from "../common/schema";
import { ModelCapability, ProviderConnectionAdapter, ProviderScene, ProviderVerificationStatus, WebSearchEngine } from "./schema.gen";
import type * as T from "./shapes.gen";

export { ModelCapability, ProviderConnectionAdapter, ProviderScene, ProviderVerificationStatus, WebSearchEngine };

const ProviderModel = z.object({
  id: z.string(),
  owner: z.string(),
  capabilities: z.array(ModelCapability),
  contextWindow: z.exactOptional(z.number().int()),
  inputPriceUsd: z.exactOptional(z.number()),
  outputPriceUsd: z.exactOptional(z.number()),
}) satisfies Codec<T.ProviderModel>;

export const WebSearchConfig = z.object({
  engine: WebSearchEngine,
  key: KeyStatus,
  baseUrl: z.exactOptional(z.string()),
}) satisfies Codec<T.WebSearchConfig>;

export const WebSearchUpdate = z.object({
  engine: WebSearchEngine,
  key: z.exactOptional(z.string().nullable()),
  baseUrl: z.exactOptional(z.string().nullable()),
}) satisfies Codec<T.WebSearchUpdate>;

const ProviderVerification = z.object({
  status: ProviderVerificationStatus,
  checkedAt: z.exactOptional(z.number().int()),
  error: z.exactOptional(z.string()),
}) satisfies Codec<T.ProviderVerification>;

const ProviderConnection = z.object({
  id: z.string(),
  name: z.string(),
  adapter: ProviderConnectionAdapter,
  enabled: z.boolean(),
  key: KeyStatus,
  baseUrl: z.exactOptional(z.string()),
  models: z.array(ProviderModel),
  verification: z.exactOptional(ProviderVerification),
}) satisfies Codec<T.ProviderConnection>;

const ProviderBinding = z.object({ connection: z.string(), model: z.string() }) satisfies Codec<T.ProviderBinding>;
const ProviderScenePolicy = z.object({
  scene: ProviderScene,
  fallbacks: z.array(ProviderBinding),
  webSearch: z.exactOptional(z.boolean()),
}) satisfies Codec<T.ProviderScenePolicy>;

export const ProviderStatus = z.object({
  revision: z.number().int(),
  connections: z.array(ProviderConnection),
  orchestrator: ProviderBinding.nullable(),
  polish: ProviderBinding.nullable(),
  image: ProviderBinding.nullable(),
  live: ProviderBinding.nullable(),
  speakers: ProviderBinding.nullable(),
  voiceDesign: ProviderBinding.nullable(),
  transcription: ProviderBinding.nullable(),
  vision: ProviderBinding.nullable(),
  understanding: ProviderBinding.nullable(),
  speech: ProviderBinding.nullable(),
  scenePolicies: z.array(ProviderScenePolicy),
  webSearch: z.exactOptional(WebSearchConfig),
}) satisfies Codec<T.ProviderStatus>;

const ProviderConnectionUpdate = z.object({
  id: z.string(),
  name: z.string(),
  adapter: ProviderConnectionAdapter,
  enabled: z.boolean(),
  key: z.exactOptional(z.string().nullable()),
  baseUrl: z.exactOptional(z.string().nullable()),
}) satisfies Codec<T.ProviderConnectionUpdate>;

export const ProviderUpdate = z.object({
  revision: z.number().int(),
  connections: z.array(ProviderConnectionUpdate),
  orchestrator: ProviderBinding.nullable(),
  polish: ProviderBinding.nullable(),
  speech: ProviderBinding.nullable(),
  understanding: ProviderBinding.nullable(),
  image: ProviderBinding.nullable(),
  live: ProviderBinding.nullable(),
  speakers: ProviderBinding.nullable(),
  voiceDesign: ProviderBinding.nullable(),
  transcription: ProviderBinding.nullable(),
  vision: ProviderBinding.nullable(),
  scenePolicies: z.array(ProviderScenePolicy),
  webSearch: z.exactOptional(WebSearchUpdate),
}) satisfies Codec<T.ProviderUpdate>;

export const ProviderVerifyRequest = z.object({ connection: z.string(), revision: z.number().int() }) satisfies Codec<T.ProviderVerifyRequest>;
export const ProviderVoiceRequest = z.object({
  connection: z.string(),
  revision: z.number().int(),
  limit: z.exactOptional(z.number().int().min(1).max(150)),
  offset: z.exactOptional(z.number().int().min(0).max(100000)),
  after: z.exactOptional(z.string().check(codePoints(1, 8192))),
  status: z.exactOptional(z.string().check(codePoints(1, 128))),
}) satisfies Codec<T.ProviderVoiceRequest>;
export const ProviderVoiceListing = z.object({
  connection: z.string(),
  revision: z.number().int(),
  voices: z.array(z.object({ id: z.string(), name: z.string(), createdAtSeconds: z.number().int() })),
  hasMore: z.boolean(),
  nextCursor: z.string().nullable(),
}) satisfies Codec<T.ProviderVoiceListing>;
