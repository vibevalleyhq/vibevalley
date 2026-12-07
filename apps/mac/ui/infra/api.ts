import { t } from "@vibevalley/i18n";
import {
  BIZ_CODE_META,
  createLogger,
  newSendKey,
  type Op,
  type OpInput,
  type OpResult,
  reasonOfError,
  type Reply,
  type Transport,
  VibeValleyApi,
  VibeValleyApiError,
} from "@vibevalley/protocol";
import { type IntentFault, intentFaultOf } from "@vibevalley/ui";

import { transport } from "./transport";

/** The server could not be reached at all. */
class ApiConnectionError extends Error {
  override readonly name = "ApiConnectionError";
  constructor(cause: unknown) {
    super(t("web.base.unreachable"), { cause });
  }
}

export type UiFault = IntentFault;

const callTransport: Transport["call"] = async (op, input, options) => {
  try {
    return await transport().call(op, input, options);
  } catch (error) {
    if (error instanceof TypeError) throw new ApiConnectionError(error);
    throw error;
  }
};

const abortError = (signal: AbortSignal): Error =>
  signal.reason instanceof Error ? signal.reason : new DOMException("The operation was aborted.", "AbortError");

/** Calls the in-process Rust server directly through the current bridge transport. */
export const api = VibeValleyApi.over(callTransport);

/** Invokes a typed protocol endpoint op over the current transport, throwing `VibeValleyApiError` on refusal. */
export async function callEndpoint<O extends Op>(op: O, input: OpInput<O>, options?: { readonly signal?: AbortSignal }): Promise<OpResult<O>> {
  const signal = options?.signal;
  if (signal?.aborted === true) throw abortError(signal);
  const pending = callTransport(op, input, options);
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

/** What a refusal says, for a toast or an inline line. */
export const reasonOf = reasonOfError;

/** The fault a refusal or connection failure carries. */
export function faultOf(e: unknown): UiFault {
  if (e instanceof ApiConnectionError) {
    return { tag: "Network", reason: e.message, retryable: true };
  }
  return intentFaultOf(e);
}

export { newSendKey };

/** Lowercase hex SHA-256 digest of UTF-8 `text`, computed in Rust with WebCrypto fallback for headless tests. */
export async function sha256Hex(text: string): Promise<string> {
  try {
    const envelope = await transport().call("host.sha256", { text });
    const data = envelope.bizCode === 0 && typeof envelope.data === "object" && envelope.data !== null ? envelope.data : undefined;
    const hex = data && "hex" in data ? data.hex : undefined;
    if (typeof hex === "string" && hex.length === 64) return hex;
  } catch {
    // Offline/fixture transport without host.sha256 falls through to WebCrypto below.
  }
  const subtle = typeof crypto === "object" && "subtle" in crypto ? crypto.subtle : undefined;
  if (subtle !== undefined && typeof subtle.digest === "function") {
    const hash = await subtle.digest("SHA-256", new TextEncoder().encode(text));
    return Array.from(new Uint8Array(hash), (byte) => byte.toString(16).padStart(2, "0")).join("");
  }
  throw new Error("SHA-256 unavailable: host.sha256 failed and WebCrypto is absent");
}

/** The request key of one thing the user may send again (a form's create, a button's). a new one after. */
export function createRequestKey() {
  let key = newSendKey();
  return {
    now: () => key,
    /** It went through: the next send is another thing. */
    used: () => void (key = newSendKey()),
  };
}

const apiLog = createLogger("api");

/** Runs a call nobody waits on (open a URL, reveal a path): a refusal is logged, not thrown into the void. */
export function background(pending: Promise<unknown>): void {
  pending.catch((e: unknown) => apiLog.warn(reasonOf(e)));
}
