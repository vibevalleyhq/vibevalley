// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import type { KeyStatus } from "../common/shapes.gen";
import type { Readiness } from "../setting/shapes.gen";

export const ModelCapabilityValues = ["chat", "asr", "tts", "realtime", "vision", "image"] as const;
export type ModelCapability = (typeof ModelCapabilityValues)[number];

export type ProviderModel = { id: string, owner: string, capabilities: Array<ModelCapability>, contextWindow?: number, inputPriceUsd?: number, outputPriceUsd?: number, };

export const ProviderConnectionAdapterValues = ["deepseek", "minimax", "moss", "kimi", "openrouter", "qwen", "zhipu", "siliconflow", "doubao", "openai", "anthropic", "gemini", "grok", "custom"] as const;
export type ProviderConnectionAdapter = (typeof ProviderConnectionAdapterValues)[number];

export const PROVIDER_DEFAULT_BASE_URLS: Readonly<Record<ProviderConnectionAdapter, string>> = {
  "deepseek": "https://api.deepseek.com",
  "minimax": "https://api.minimaxi.com/v1",
  "moss": "https://api.mosi.cn/v1",
  "kimi": "https://api.moonshot.cn/v1",
  "openrouter": "https://openrouter.ai/api/v1",
  "qwen": "https://dashscope.aliyuncs.com/compatible-mode/v1",
  "zhipu": "https://open.bigmodel.cn/api/paas/v4",
  "siliconflow": "https://api.siliconflow.cn/v1",
  "doubao": "https://ark.cn-beijing.volces.com/api/v3",
  "openai": "https://api.openai.com/v1",
  "anthropic": "https://api.anthropic.com/v1",
  "gemini": "https://generativelanguage.googleapis.com/v1beta",
  "grok": "https://api.x.ai/v1",
  "custom": "https://api.openai.com/v1",
};

export const WebSearchEngineValues = ["auto", "tavily", "exa", "brave", "bocha", "searxng"] as const;
export type WebSearchEngine = (typeof WebSearchEngineValues)[number];

export type WebSearchConfig = { engine: WebSearchEngine, key: KeyStatus, baseUrl?: string, };

export type WebSearchUpdate = { engine: WebSearchEngine, key?: string | null, baseUrl?: string | null, };

export const ProviderVerificationStatusValues = ["unverified", "verified", "failed"] as const;
export type ProviderVerificationStatus = (typeof ProviderVerificationStatusValues)[number];

export type ProviderVerification = { status: ProviderVerificationStatus, checkedAt?: number, error?: string, };

export type ProviderConnection = { id: string, name: string, adapter: ProviderConnectionAdapter, enabled: boolean, key: KeyStatus, baseUrl?: string, models: Array<ProviderModel>, verification?: ProviderVerification, };

export type ProviderBinding = { connection: string, model: string, };

export const ProviderSceneValues = ["orchestrator", "polish", "transcription", "speech", "speakers", "voiceDesign", "live", "vision", "image", "understanding"] as const;
export type ProviderScene = (typeof ProviderSceneValues)[number];

export type ProviderScenePolicy = { scene: ProviderScene, fallbacks: Array<ProviderBinding>, webSearch?: boolean, };

export type ProviderStatus = { revision: number, connections: Array<ProviderConnection>, orchestrator: ProviderBinding | null, polish: ProviderBinding | null, image: ProviderBinding | null, live: ProviderBinding | null, speakers: ProviderBinding | null, voiceDesign: ProviderBinding | null, transcription: ProviderBinding | null, vision: ProviderBinding | null, understanding: ProviderBinding | null, speech: ProviderBinding | null, scenePolicies: Array<ProviderScenePolicy>, webSearch?: WebSearchConfig,
/**
 * Whether the orchestrator can chat: the same verdict as `SettingsStatus.readiness.orchestrator` and `vibevalley doctor`.
 */
chat: Readiness, };

export type ProviderConnectionUpdate = { id: string, name: string, adapter: ProviderConnectionAdapter, enabled: boolean,
/**
 * Omitted keeps the credential; null clears it; a nonempty string replaces it.
 */
key?: string | null,
/**
 * Omitted keeps the base URL; null clears it; a nonempty string replaces it.
 */
baseUrl?: string | null, };

export type ProviderUpdate = { revision: number, connections: Array<ProviderConnectionUpdate>, orchestrator: ProviderBinding | null, polish: ProviderBinding | null, speech: ProviderBinding | null, understanding: ProviderBinding | null, image: ProviderBinding | null, live: ProviderBinding | null, speakers: ProviderBinding | null, voiceDesign: ProviderBinding | null, transcription: ProviderBinding | null, vision: ProviderBinding | null, scenePolicies: Array<ProviderScenePolicy>, webSearch?: WebSearchUpdate, };

export type ProviderVerifyRequest = { connection: string, revision: number, };

export type ProviderVoiceRequest = { connection: string, revision: number, limit?: number, offset?: number, after?: string, status?: string, };

export type ProviderVoiceListingVoices = { id: string, name: string, createdAtSeconds: number, };

export type ProviderVoiceListing = { connection: string, revision: number, voices: Array<ProviderVoiceListingVoices>, hasMore: boolean, nextCursor: string | null, };
