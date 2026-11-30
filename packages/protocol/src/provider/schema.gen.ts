// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import { KeyStatus } from "../common/schema.gen";
import * as T from "./shapes.gen";

export const ModelCapability = z.enum(T.ModelCapabilityValues) satisfies Codec<T.ModelCapability>;
export const ProviderConnectionAdapter = z.enum(T.ProviderConnectionAdapterValues) satisfies Codec<T.ProviderConnectionAdapter>;
export const WebSearchEngine = z.enum(T.WebSearchEngineValues) satisfies Codec<T.WebSearchEngine>;
export const ProviderVerificationStatus = z.enum(T.ProviderVerificationStatusValues) satisfies Codec<T.ProviderVerificationStatus>;
export const ProviderScene = z.enum(T.ProviderSceneValues) satisfies Codec<T.ProviderScene>;

export const ProviderModel = z.object({
  id: z.string(),
  owner: z.string(),
  capabilities: z.array(ModelCapability),
  contextWindow: z.exactOptional(z.number()),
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

export const ProviderVerification = z.object({
  status: ProviderVerificationStatus,
  checkedAt: z.exactOptional(z.number()),
  error: z.exactOptional(z.string()),
}) satisfies Codec<T.ProviderVerification>;

export const ProviderConnection = z.object({
  id: z.string(),
  name: z.string(),
  adapter: ProviderConnectionAdapter,
  enabled: z.boolean(),
  key: KeyStatus,
  baseUrl: z.exactOptional(z.string()),
  models: z.array(ProviderModel),
  verification: z.exactOptional(ProviderVerification),
}) satisfies Codec<T.ProviderConnection>;

export const ProviderBinding = z.object({
  connection: z.string(),
  model: z.string(),
}) satisfies Codec<T.ProviderBinding>;

export const ProviderScenePolicy = z.object({
  scene: ProviderScene,
  fallbacks: z.array(ProviderBinding),
  webSearch: z.exactOptional(z.boolean()),
}) satisfies Codec<T.ProviderScenePolicy>;

export const ProviderStatus = z.object({
  revision: z.number(),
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

export const ProviderConnectionUpdate = z.object({
  id: z.string(),
  name: z.string(),
  adapter: ProviderConnectionAdapter,
  enabled: z.boolean(),
  key: z.exactOptional(z.string().nullable()),
  baseUrl: z.exactOptional(z.string().nullable()),
}) satisfies Codec<T.ProviderConnectionUpdate>;

export const ProviderUpdate = z.object({
  revision: z.number(),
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

export const ProviderVerifyRequest = z.object({
  connection: z.string(),
  revision: z.number(),
}) satisfies Codec<T.ProviderVerifyRequest>;

export const ProviderVoiceRequest = z.object({
  connection: z.string(),
  revision: z.number(),
  limit: z.exactOptional(z.number()),
  offset: z.exactOptional(z.number()),
  after: z.exactOptional(z.string()),
  status: z.exactOptional(z.string()),
}) satisfies Codec<T.ProviderVoiceRequest>;

export const ProviderVoiceListingVoices = z.object({
  id: z.string(),
  name: z.string(),
  createdAtSeconds: z.number(),
}) satisfies Codec<T.ProviderVoiceListingVoices>;

export const ProviderVoiceListing = z.object({
  connection: z.string(),
  revision: z.number(),
  voices: z.array(ProviderVoiceListingVoices),
  hasMore: z.boolean(),
  nextCursor: z.string().nullable(),
}) satisfies Codec<T.ProviderVoiceListing>;
