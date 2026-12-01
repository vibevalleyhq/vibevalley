// How a client reaches the server. Every way of reaching it (the desktop's in-process bridge, a phone's link to the
// Mac) is first a Link: what is on the wire, untyped. It becomes a Transport, typed by the generated contract, in one of
// two ways chosen where it is built: `trusted` for the bridge (the server serialized every value from the same
// generated contract), `validated` for anything from outside the process (each value decoded by its generated codec).
// Code above the transport never sees `unknown`.
import type { z } from "zod";

import type { Envelope } from "./endpoint";
import {
  endpoints,
  type HostEventTypes,
  type HostFrameTypes,
  type OpTypes,
  type SubscriptionName,
  subscriptions,
  type SubscriptionTypes,
} from "./endpoints.gen";
import { LiveEvent, SliceBundle } from "./schema.gen";
import { type ApiErrorDetail, BIZ_CODE_META, BizCode, type BizErrorCode, type LiveEvent as LiveEventShape, type SliceKind, type SliceMap } from "./shapes";

/** What is on the wire, before it is typed: answers and frames as parsed JSON. */
export interface Link {
  readonly call: (op: string, payload: unknown, options?: { readonly signal?: AbortSignal }) => Promise<Envelope>;
  readonly slice: (kind: SliceKind, on: (raw: unknown) => void) => () => void;
  readonly live: (on: (raw: unknown) => void) => () => void;
  readonly subscribe: (name: string, payload: unknown, on: (raw: unknown) => void, ended: (why: Envelope | null) => void) => () => void;
}

export type Op = keyof OpTypes;
export type OpInput<O extends Op> = OpTypes[O]["input"];
export type OpResult<O extends Op> = OpTypes[O]["result"];

/** A refusal: a registered business code, what it says, and what to do about it. */
export interface Refusal {
  readonly bizCode: BizErrorCode;
  readonly message: string;
  readonly error?: ApiErrorDetail;
  readonly traceId?: string;
}

/** An op's answer: its data on success, else the refusal. `bizCode === 0` tells them apart. */
export type Reply<T> = { readonly bizCode: 0; readonly message: string; readonly data: T; readonly traceId?: string } | Refusal;

export interface Transport {
  readonly call: <O extends Op>(op: O, payload: OpInput<O>, options?: { readonly signal?: AbortSignal }) => Promise<Reply<OpResult<O>>>;
  /** Each frame of slice `kind` as it comes; returns how to stop. */
  readonly slice: <K extends SliceKind>(kind: K, on: (data: SliceMap[K]) => void) => () => void;
  readonly live: (on: (event: LiveEventShape) => void) => () => void;
  /** One of the generated subscriptions (`channel.follow`, …): each event as it comes, `ended` once when the server
   * ends or refuses it (null: ended, else the refusal's envelope). Returns how to stop it. */
  readonly subscribe: <N extends SubscriptionName>(
    name: N,
    payload: SubscriptionTypes[N]["payload"],
    on: (event: SubscriptionTypes[N]["event"]) => void,
    ended: (why: Envelope | null) => void,
  ) => () => void;
}

const isRegistered = (code: number): code is BizErrorCode => Object.hasOwn(BIZ_CODE_META, code);

/** A non-zero envelope as a refusal; an unregistered code reads as an internal error that keeps the message. */
const refusalOf = (env: Envelope): Refusal =>
  isRegistered(env.bizCode)
    ? {
        bizCode: env.bizCode,
        message: env.message,
        ...(env.error ? { error: env.error } : {}),
        ...(env.traceId ? { traceId: env.traceId } : {}),
      }
    : {
        bizCode: BizCode.InternalError,
        message: env.message,
        ...(env.traceId ? { traceId: env.traceId } : {}),
      };

/** A bridge slice frame typed by its kind without a check; see `trusted`. For readers that hold the bridge's frames
 * themselves (the desktop's reactive slice stores). */
// oxlint-disable-next-line typescript/no-unsafe-type-assertion -- the server built it from the same generated contract
export const trustedSlice = <K extends SliceKind>(_kind: K, raw: unknown): SliceMap[K] => raw as SliceMap[K];

/** A native shell frame (`frame:<name>`) typed by its name without a check: the shell built it from the same contract. */
// oxlint-disable-next-line typescript/no-unsafe-type-assertion -- the shell built it from the same generated contract
export const trustedHostFrame = <N extends keyof HostFrameTypes>(_name: N, raw: unknown): HostFrameTypes[N] => raw as HostFrameTypes[N];

/** A native shell event typed by its name without a check: the shell built it from the same contract. */
// oxlint-disable-next-line typescript/no-unsafe-type-assertion -- the shell built it from the same generated contract
export const trustedHostEvent = <N extends keyof HostEventTypes>(_name: N, raw: unknown): HostEventTypes[N] => raw as HostEventTypes[N];

/**
 * The bridge's link, typed as the generated contract says without a check: the in-process server serialized every value
 * from that same contract. The only place a value is typed without decoding it.
 */
export function trusted(link: Link): Transport {
  return {
    call: async (op, payload, options) => {
      const env = await link.call(op, payload, options);
      // The server built it from the same generated contract.
      return env.bizCode === 0
        ? { bizCode: 0, message: env.message, data: env.data as OpResult<typeof op>, ...(env.traceId ? { traceId: env.traceId } : {}) }
        : refusalOf(env);
    },
    slice: (kind, on) => link.slice(kind, (raw) => on(trustedSlice(kind, raw))),
    // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- the server built it from the same generated contract
    live: (on) => link.live((raw) => on(raw as LiveEventShape)),
    // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- the server built it from the same generated contract
    subscribe: (name, payload, on, ended) => link.subscribe(name, payload, (raw) => on(raw as SubscriptionTypes[typeof name]["event"]), ended),
  };
}

/** What `validated` dropped: the stream or op it came on and why it did not decode. */
export interface Rejection {
  readonly stream: "call" | "slice" | "live" | "subscribe";
  readonly topic: string;
  readonly reason: string;
}

const reasonOf = (error: z.ZodError) => error.issues.map((i) => `${i.path.join(".") || "<root>"}: ${i.message}`).join("; ");

// The codecs are generated together with OpTypes, SubscriptionTypes and SliceBundle, so each lookup is the codec of
// exactly the type named beside it.
let resultCodecs: ReadonlyMap<string, z.ZodType> | undefined;
const resultCodecOf = <O extends Op>(op: O): z.ZodType<OpResult<O>> | undefined => {
  resultCodecs ??= new Map(endpoints.flatMap((e) => (e.result ? [[e.op, e.result] as const] : [])));
  return resultCodecs.get(op);
};
const eventCodecOf = <N extends SubscriptionName>(name: N): z.ZodType<SubscriptionTypes[N]["event"]> =>
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- subscriptions and SubscriptionTypes are generated from the same table
  subscriptions[name].event as z.ZodType<SubscriptionTypes[N]["event"]>;
const sliceCodecs: { readonly [K in SliceKind]: z.ZodType<SliceMap[K]> } = SliceBundle.shape;

/**
 * A link from outside the process, every value decoded by its generated codec before anyone reads it: a call's data by
 * its op's result, a slice by its kind, live events and each subscription's events by theirs. What does not decode is
 * dropped (a call answers with an internal-error refusal instead) and told to `onReject`.
 */
export function validated(link: Link, onReject: (rejection: Rejection) => void = () => {}): Transport {
  const check = <T>(codec: z.ZodType<T>, raw: unknown, stream: Rejection["stream"], topic: string): { readonly value: T } | { readonly reason: string } => {
    const decoded = codec.safeParse(raw);
    if (decoded.success) return { value: decoded.data };
    const rejection = { stream, topic, reason: reasonOf(decoded.error) };
    onReject(rejection);
    return rejection;
  };
  return {
    call: async (op, payload, options) => {
      const env = await link.call(op, payload, options);
      if (env.bizCode !== 0) return refusalOf(env);
      const codec = resultCodecOf(op);
      if (codec === undefined) {
        return {
          bizCode: 0,
          message: env.message,
          data: undefined as OpResult<typeof op>,
          ...(env.traceId ? { traceId: env.traceId } : {}),
        };
      }
      const decoded = check(codec, env.data, "call", op);
      return "value" in decoded
        ? { bizCode: 0, message: env.message, data: decoded.value, ...(env.traceId ? { traceId: env.traceId } : {}) }
        : {
            bizCode: BizCode.InternalError,
            message: `${op}: an answer not in its shape (${decoded.reason})`,
            ...(env.traceId ? { traceId: env.traceId } : {}),
          };
    },
    slice: (kind, on) =>
      link.slice(kind, (raw) => {
        const data = check(sliceCodecs[kind], raw, "slice", kind);
        if ("value" in data) on(data.value);
      }),
    live: (on) =>
      link.live((raw) => {
        const event = check(LiveEvent, raw, "live", "live");
        if ("value" in event) on(event.value);
      }),
    subscribe: (name, payload, on, ended) => {
      const codec = eventCodecOf(name);
      return link.subscribe(
        name,
        payload,
        (raw) => {
          const event = check(codec, raw, "subscribe", name);
          if ("value" in event) on(event.value);
        },
        ended,
      );
    },
  };
}
