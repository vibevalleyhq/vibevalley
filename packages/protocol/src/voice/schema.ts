import { z } from "zod";

import type { Codec } from "../codec";
export { CallState } from "./schema.gen";
import type * as T from "./shapes";

export const VoiceSettings = z.object({
  persona: z.string(),
  greeting: z.string(),
}) satisfies Codec<T.VoiceSettings>;

export const SettingsUpdateVoice = z.object({
  persona: z.exactOptional(z.string()),
  greeting: z.exactOptional(z.string()),
}) satisfies Codec<T.SettingsUpdateVoice>;
