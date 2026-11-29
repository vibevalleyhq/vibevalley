// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const ModelCapability = z.enum(T.ModelCapabilityValues) satisfies Codec<T.ModelCapability>;
export const ProviderConnectionAdapter = z.enum(T.ProviderConnectionAdapterValues) satisfies Codec<T.ProviderConnectionAdapter>;
export const WebSearchEngine = z.enum(T.WebSearchEngineValues) satisfies Codec<T.WebSearchEngine>;
export const ProviderVerificationStatus = z.enum(T.ProviderVerificationStatusValues) satisfies Codec<T.ProviderVerificationStatus>;
export const ProviderScene = z.enum(T.ProviderSceneValues) satisfies Codec<T.ProviderScene>;
