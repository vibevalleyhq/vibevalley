// How a call to the server is made over a Transport; every op's method is generated from Rust into client.gen.ts,
// which this extends.

import { type ApiErrorDetail, type ApiErrorKind, BIZ_CODE_META, type BizErrorCode } from "./api";
import { VibeValleyApiMethods } from "./client.gen";
import type { Op, OpInput, OpResult, Reply, Transport } from "./transport";

/** A refusal from the server: its business code, semantic kind (Refused, VoiceUnavailable…), reason, and optional remediation detail. */
export class VibeValleyApiError extends Error {
  readonly status: number;
  readonly bizCode: BizErrorCode | undefined;
  readonly tag: ApiErrorKind | undefined;
  readonly reason: string;
  /** Structured remediation detail inside the envelope's error field (next steps, settings section). */
  readonly error: ApiErrorDetail | undefined;
  /** The response exactly as received, including plain text that was not JSON. */
  readonly body: string | undefined;

  constructor(status: number, tag: ApiErrorKind | undefined, reason: string, error?: ApiErrorDetail, body?: string, bizCode?: BizErrorCode) {
    super(reason);
    this.status = status;
    this.bizCode = bizCode;
    this.tag = tag;
    this.reason = reason;
    this.error = error;
    this.body = body;
  }
}

const abortError = (signal: AbortSignal): Error =>
  signal.reason instanceof Error ? signal.reason : new DOMException("The operation was aborted.", "AbortError");

/** The server's API over a transport, one object per module and noun, a method per op: `api.issue.status.update({ id, status })`. */
export class VibeValleyApi extends VibeValleyApiMethods {
  private readonly caller: Transport["call"];

  private constructor(caller: Transport["call"]) {
    super();
    this.caller = caller;
  }

  /** The API over a transport's call: trusted for the in-process bridge, `validated` for a remote link. */
  static over(caller: Transport["call"]): VibeValleyApi {
    return new VibeValleyApi(caller);
  }

  /** The op's data, typed by the transport; a refusal is thrown as a VibeValleyApiError. */
  protected async call<O extends Op>(op: O, input: OpInput<O>, options?: { signal?: AbortSignal }): Promise<OpResult<O>> {
    const signal = options?.signal;
    if (signal?.aborted === true) throw abortError(signal);
    const pending = this.caller(op, input, options);
    const reply =
      signal === undefined
        ? await pending
        : await new Promise<Reply<OpResult<O>>>((resolve, reject) => {
            const onAbort = () => reject(abortError(signal));
            signal.addEventListener("abort", onAbort, { once: true });
            pending.then(
              (v) => {
                signal.removeEventListener("abort", onAbort);
                resolve(v);
              },
              (e: unknown) => {
                signal.removeEventListener("abort", onAbort);
                reject(e);
              },
            );
          });
    if (reply.bizCode === 0) return reply.data;
    const meta = BIZ_CODE_META[reply.bizCode];
    throw new VibeValleyApiError(meta.status, meta.kind, reply.message, reply.error, undefined, reply.bizCode);
  }
}
