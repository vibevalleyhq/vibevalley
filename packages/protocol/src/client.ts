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
  /** Gateway ULID trace identifier echoed by the server envelope for log correlation. */
  readonly traceId: string | undefined;

  constructor(status: number, tag: ApiErrorKind | undefined, reason: string, error?: ApiErrorDetail, body?: string, bizCode?: BizErrorCode, traceId?: string) {
    super(reason);
    this.status = status;
    this.bizCode = bizCode;
    this.tag = tag;
    this.reason = reason;
    this.error = error;
    this.body = body;
    this.traceId = traceId;
  }
}

/** Whether a `VibeValleyApiError` is transient/retryable, derived from generated `BIZ_CODE_META` with HTTP status fallback. */
export function isApiErrorRetryable(error: VibeValleyApiError): boolean {
  if (error.bizCode !== undefined) return BIZ_CODE_META[error.bizCode].retryable;
  if (error.tag === "VoiceCallFailed") return true;
  return error.status >= 500 || error.status === 408 || error.status === 429;
}

/** Canonical frontend retryable-error predicate for API refusals and transient network failures. */
export function isRetryableError(error: unknown): boolean {
  if (error instanceof VibeValleyApiError) return isApiErrorRetryable(error);
  return error instanceof TypeError || (error instanceof Error && error.name === "ApiConnectionError");
}

/** Human-readable refusal or error message, appending the server `traceId` when present for log lookup. */
export function reasonOfError(error: unknown): string {
  if (error instanceof VibeValleyApiError) {
    return error.traceId ? `${error.reason} (trace: ${error.traceId})` : error.reason;
  }
  if (error instanceof Error) return error.message;
  return String(error);
}

/** Extracts the server gateway trace id from an error when available. */
export function traceIdOfError(error: unknown): string | undefined {
  return error instanceof VibeValleyApiError ? error.traceId : undefined;
}

/** Formats a diagnostic block suitable for "Copy Diagnostics" including `traceId` when present. */
export function formatErrorDiagnostics(error: unknown): string {
  if (error instanceof VibeValleyApiError) {
    const lines = [`message: ${error.reason}`];
    if (error.bizCode !== undefined) lines.push(`bizCode: ${error.bizCode}`);
    if (error.tag !== undefined) lines.push(`kind: ${error.tag}`);
    lines.push(`status: ${error.status}`);
    if (error.traceId) lines.push(`traceId: ${error.traceId}`);
    return lines.join("\n");
  }
  if (error instanceof Error) {
    return error.stack ? `${error.message}\n${error.stack}` : error.message;
  }
  return String(error);
}

/** Generates a 128-bit hex idempotency key for write requests (`requestKey` / `sendKey`). */
export const newSendKey = (): string => Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join("");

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
    throw new VibeValleyApiError(meta.status, meta.kind, reply.message, reply.error, undefined, reply.bizCode, reply.traceId);
  }
}
