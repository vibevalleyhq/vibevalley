// How a call to the server is made, over the in-process bridge or HTTP; every op's method is generated from Rust into
// client.gen.ts, which this extends.

import type { z } from "zod";

import { t } from "@vibevalley/i18n";

import {
  type ApiErrorDetail,
  ApiErrorEnvelope,
  type ApiErrorKind,
  apiSuccessEnvelope,
  ApiVoidEnvelope,
  BIZ_CODE_META,
  type BizErrorCode,
  endpoints,
  pathOf,
} from "./api";
import { VibeValleyApiMethods } from "./client.gen";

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

const decodeApiError = (u: unknown) => {
  const r = ApiErrorEnvelope.safeParse(u);
  return r.success ? r.data : undefined;
};
let resultDecoders: Map<string, { readonly hasData: boolean; readonly envelope: z.ZodType }> | undefined;
const decoderFor = (path: string) => {
  if (resultDecoders === undefined) {
    resultDecoders = new Map();
    for (const e of endpoints) {
      resultDecoders.set(pathOf(e.op), { hasData: e.result !== undefined, envelope: e.result ? apiSuccessEnvelope(e.result) : ApiVoidEnvelope });
    }
  }
  return resultDecoders.get(path);
};

const isObject = (u: unknown): u is Record<string, unknown> => typeof u === "object" && u !== null;

export type VibeValleyCaller = (op: string, input: unknown, options?: { signal?: AbortSignal }) => Promise<unknown>;

const abortError = (signal: AbortSignal): Error =>
  signal.reason instanceof Error ? signal.reason : new DOMException("The operation was aborted.", "AbortError");

/** The server's HTTP or bridge API, one object per module and noun, a method per op: `api.issue.status.update({ id, status })`. */
export class VibeValleyApi extends VibeValleyApiMethods {
  /** The server's address; empty is the page's own origin, which serves it. */
  readonly base: string;
  private readonly fetcher: (url: string, init: RequestInit) => Promise<Response>;
  private readonly caller: VibeValleyCaller | undefined;
  /** A device key to send as a Bearer token: the command line's, signed in to a server through its gate. */
  private readonly key: string | undefined;

  constructor(
    base = "",
    fetcher: (url: string, init: RequestInit) => Promise<Response> = (url, init) => fetch(url, init),
    key?: string,
    caller?: VibeValleyCaller,
  ) {
    super();
    this.base = base;
    this.fetcher = fetcher;
    this.key = key;
    this.caller = caller;
  }

  /** Calls endpoints directly via an in-process envelope transport without HTTP or JSON round-trips. */
  static over(caller: VibeValleyCaller): VibeValleyApi {
    return new VibeValleyApi("", undefined, undefined, caller);
  }

  private decodeBridgeEnvelope(path: string, raw: unknown): unknown {
    if (isObject(raw) && raw.bizCode === 0) return raw.data;
    const env = decodeApiError(raw);
    if (env) {
      const meta = BIZ_CODE_META[env.bizCode];
      throw new VibeValleyApiError(meta.status, meta.kind, env.message, env.error, undefined, env.bizCode);
    }
    if (isObject(raw) && typeof raw.bizCode === "number" && raw.bizCode !== 0) {
      const reason = typeof raw.message === "string" && raw.message !== "" ? raw.message : t("shared.serverAnswered", { status: 500 });
      throw new VibeValleyApiError(500, undefined, reason);
    }
    throw new Error(`${path}: a response not in its shape`);
  }

  private decodeEnvelope(path: string, raw: unknown, text?: string): unknown {
    const entry = decoderFor(path);
    const checked = entry ? entry.envelope.safeParse(raw) : undefined;
    if (checked && !checked.success) {
      const env = decodeApiError(raw);
      if (env) {
        const meta = BIZ_CODE_META[env.bizCode];
        throw new VibeValleyApiError(meta.status, meta.kind, env.message, env.error, text, env.bizCode);
      }
      if (text === undefined && isObject(raw) && typeof raw.bizCode === "number" && raw.bizCode !== 0) {
        const reason = typeof raw.message === "string" && raw.message !== "" ? raw.message : t("shared.serverAnswered", { status: 500 });
        throw new VibeValleyApiError(500, undefined, reason);
      }
      throw new Error(`${path}: a response not in its shape: ${checked.error.message}`);
    }
    return checked && entry?.hasData === true && isObject(checked.data) ? checked.data.data : undefined;
  }

  /** R is the answer the generated method names for the op. Over the bridge the answer is used as it comes: the
   * server built it from the same contract. Over HTTP it is decoded against the op's generated result codec. */
  protected async call<R>(op: string, path: string, input: unknown, options?: { signal?: AbortSignal }): Promise<R> {
    let value: unknown;
    if (this.caller !== undefined) {
      const signal = options?.signal;
      if (signal?.aborted === true) throw abortError(signal);
      const pending = this.caller(op, input, options);
      const raw =
        signal === undefined
          ? await pending
          : await new Promise<unknown>((resolve, reject) => {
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
      value = this.decodeBridgeEnvelope(path, raw);
    } else {
      const headers: Record<string, string> = this.key === undefined ? {} : { authorization: "Bearer " + this.key };
      const res = await this.fetcher(this.base + path, {
        ...(input === undefined
          ? { method: "POST", headers }
          : { method: "POST", headers: { ...headers, "content-type": "application/json" }, body: JSON.stringify(input) }),
        ...options,
      });
      const text = await res.text();
      if (!res.ok) {
        let parsed: unknown;
        try {
          parsed = text === "" ? undefined : JSON.parse(text);
        } catch {
          parsed = undefined;
        }
        const env = decodeApiError(parsed);
        if (env) {
          const meta = BIZ_CODE_META[env.bizCode];
          throw new VibeValleyApiError(res.status, meta.kind, env.message, env.error, text, env.bizCode);
        }
        const j = isObject(parsed) ? parsed : {};
        const reason = typeof j.message === "string" && j.message !== "" ? j.message : text.trim() || t("shared.serverAnswered", { status: res.status });
        throw new VibeValleyApiError(res.status, undefined, reason, undefined, text);
      }
      const raw: unknown = text === "" ? undefined : JSON.parse(text);
      value = this.decodeEnvelope(path, raw, text);
    }
    // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- HTTP responses are validated with api.ts schemas; in-process bridge responses come from the typed Rust server
    return value as R;
  }
}
