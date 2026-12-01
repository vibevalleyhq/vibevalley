import { z } from "zod";

import type { Handlers } from "./api";
import { ApiErrorDetail as ApiErrorDetailSchema, BizErrorCode as BizErrorCodeSchema } from "./schema.gen";
import type { ApiErrorDetail, BizErrorCode, Caller } from "./shapes";

// The business codes, their meta, Caller, Next, ApiErrorDetail and VoiceFix are generated from Rust (envelope module);
// what is here is the envelope a transport reads and the Endpoint row.
export { BIZ_CODE_META, BizCode, pathOf } from "./shapes";
export type { ApiErrorDetail, ApiErrorKind, BizErrorCode, Caller, Next, VoiceFix } from "./shapes";

export interface ApiErrorEnvelopeShape {
  readonly bizCode: BizErrorCode;
  readonly message: string;
  readonly error?: ApiErrorDetail;
  readonly traceId?: string;
}

/** Wire envelope for failed JSON HTTP responses: `{ bizCode, message, error?, traceId? }`. */
export const ApiErrorEnvelope: z.ZodType<ApiErrorEnvelopeShape> = z.object({
  bizCode: BizErrorCodeSchema,
  message: z.string(),
  error: z.exactOptional(ApiErrorDetailSchema),
  traceId: z.exactOptional(z.string()),
});

/** VibeValley's response envelope: `{ bizCode, message, data?, error?, traceId? }`. `bizCode` 0 is success. */
export interface Envelope<T = unknown> {
  readonly bizCode: number;
  readonly message: string;
  readonly data?: T;
  readonly error?: ApiErrorDetail;
  readonly traceId?: string;
}

/** Shared wire envelope schema used by HTTP remote and desktop bridge transports. */
export const EnvelopeSchema: z.ZodType<Envelope> = z.object({
  bizCode: z.number(),
  message: z.string(),
  data: z.exactOptional(z.unknown()),
  error: z.exactOptional(ApiErrorDetailSchema),
  traceId: z.exactOptional(z.string()),
});

/** Wire envelope for successful JSON HTTP responses carrying `data`: `{ bizCode: 0, message: "ok", data, traceId? }`. */
export const apiSuccessEnvelope = <A, I>(data: z.ZodType<A, I>) =>
  z.object({
    bizCode: z.literal(0),
    message: z.string(),
    data,
    traceId: z.exactOptional(z.string()),
  });

export interface Endpoint {
  readonly op: keyof Handlers;
  /** The input's fields that say what it is about (the issue's id…): the command line takes them as its arguments. */
  readonly about: readonly string[];
  /** The one argument, ids and all, sent as the POST's JSON body; none when it takes nothing. */
  readonly input: z.ZodObject | undefined;
  readonly result: z.ZodType | undefined;
  readonly can: readonly Caller[];
  /** It changes what cannot be taken back (deletes, merges, closes, sends helpers home). */
  readonly dryRun?: keyof Handlers;
}

/** The fields an endpoint's input takes, what it is about among them; none when it takes nothing. */
export const fieldsOf = (e: Endpoint): readonly string[] => (e.input === undefined ? [] : Object.keys(e.input.shape));
