// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const CallState = z.enum(T.CallStateValues) satisfies Codec<T.CallState>;

export const VoiceCall = z.object({
  agentId: z.string(),
}) satisfies Codec<T.VoiceCall>;

export const VoiceGrant = z.object({
  channel: z.string(),
  uid: z.string(),
}) satisfies Codec<T.VoiceGrant>;

export const VoiceSettings = z.object({
  persona: z.string(),
  greeting: z.string(),
}) satisfies Codec<T.VoiceSettings>;

export const SettingsUpdateVoice = z.object({
  persona: z.exactOptional(z.string()),
  greeting: z.exactOptional(z.string()),
}) satisfies Codec<T.SettingsUpdateVoice>;
