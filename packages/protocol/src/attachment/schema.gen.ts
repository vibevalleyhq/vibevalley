// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import type * as T from "./shapes.gen";

export const Attachment = z.object({
  id: z.string(),
  name: z.string(),
  type: z.string(),
  size: z.number(),
}) satisfies Codec<T.Attachment>;

export const AttachmentUpload = z.object({
  name: z.string(),
  type: z.string(),
  data: z.string(),
}) satisfies Codec<T.AttachmentUpload>;

export const AttachmentImportPathInput = z.object({
  path: z.string(),
  name: z.exactOptional(z.string()),
  mime: z.exactOptional(z.string()),
}) satisfies Codec<T.AttachmentImportPathInput>;
