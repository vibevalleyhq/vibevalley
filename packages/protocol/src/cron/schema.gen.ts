// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import type * as T from "./shapes.gen";

export const CronUpdate = z.object({
  enabled: z.exactOptional(z.boolean()),
}) satisfies Codec<T.CronUpdate>;

export const CronUpdateInput = z.object({
  id: z.string(),
  enabled: z.exactOptional(z.boolean()),
}) satisfies Codec<T.CronUpdateInput>;

export const CronDeleteInput = z.object({
  id: z.string(),
}) satisfies Codec<T.CronDeleteInput>;
