import { reasonOfError } from "../client";

export type ActionConcurrency = "drop" | "restart";

export interface SharedActionOptions {
  readonly concurrency?: ActionConcurrency | undefined;
  readonly formatError?: ((error: unknown) => string) | undefined;
  readonly onError?: ((reason: string, error: unknown) => void) | undefined;
  readonly isOffline?: (() => boolean) | undefined;
}

export interface ActionCoreHost extends SharedActionOptions {
  readonly pending: () => boolean;
  readonly setPending: (next: boolean) => void;
  readonly error: () => string | undefined;
  readonly setError: (next: string | undefined) => void;
  readonly offlineMessage: string;
}

export interface ActionRunner {
  readonly pending: () => boolean;
  readonly error: () => string | undefined;
  readonly clearError: () => void;
  readonly abort: () => void;
  readonly reset: () => void;
  readonly dispose: () => void;
  readonly execute: <R>(fn: (signal: AbortSignal) => Promise<R>, externalSignal?: AbortSignal) => Promise<R | undefined>;
}

function isAbortError(error: unknown): boolean {
  return error instanceof Error && error.name === "AbortError";
}

function isPlainRecord(value: unknown): value is Record<string, unknown> {
  if (typeof value !== "object" || value === null) return false;
  const proto: unknown = Object.getPrototypeOf(value);
  return proto === Object.prototype || proto === null;
}

/** Structural equality for form drafts so unchanged edits skip reactive writes and `dirty()` stays exact. */
export function sameFormValue(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true;
  if (Array.isArray(a) && Array.isArray(b)) {
    return a.length === b.length && a.every((item: unknown, idx: number) => sameFormValue(item, b[idx]));
  }
  if (a instanceof Set && b instanceof Set) {
    if (a.size !== b.size) return false;
    for (const item of a) {
      if (!b.has(item)) return false;
    }
    return true;
  }
  if (isPlainRecord(a) && isPlainRecord(b)) {
    const keysA = Object.keys(a);
    const keysB = Object.keys(b);
    return keysA.length === keysB.length && keysA.every((key) => Object.hasOwn(b, key) && sameFormValue(a[key], b[key]));
  }
  return false;
}

/** Shared async action state machine with re-entrancy guard, `AbortSignal` propagation, and `VibeValleyApiError` formatting. */
export function createActionCore(host: ActionCoreHost): ActionRunner {
  const mode: ActionConcurrency = host.concurrency ?? "drop";
  let inFlight: AbortController | undefined;
  let seq = 0;
  let disposed = false;

  const abort = () => {
    seq += 1;
    const active = inFlight;
    inFlight = undefined;
    active?.abort();
    if (!disposed) host.setPending(false);
  };

  const clearError = () => {
    if (!disposed) host.setError(undefined);
  };

  const reset = () => {
    abort();
    clearError();
  };

  const dispose = () => {
    disposed = true;
    seq += 1;
    const active = inFlight;
    inFlight = undefined;
    active?.abort();
  };

  const execute = async <R>(fn: (signal: AbortSignal) => Promise<R>, externalSignal?: AbortSignal): Promise<R | undefined> => {
    if (disposed || externalSignal?.aborted === true) return undefined;
    if (inFlight !== undefined) {
      if (mode === "drop") return undefined;
      inFlight.abort();
      inFlight = undefined;
    }
    if (host.isOffline?.() === true) {
      host.setError(host.offlineMessage);
      host.onError?.(host.offlineMessage, new Error(host.offlineMessage));
      return undefined;
    }

    const runId = ++seq;
    const controller = new AbortController();
    inFlight = controller;
    const onExternalAbort = () => controller.abort(externalSignal?.reason);
    externalSignal?.addEventListener("abort", onExternalAbort, { once: true });

    host.setError(undefined);
    host.setPending(true);
    try {
      const value = await fn(controller.signal);
      if (disposed || runId !== seq || controller.signal.aborted) return undefined;
      return value;
    } catch (err: unknown) {
      if (disposed || runId !== seq || controller.signal.aborted || isAbortError(err)) return undefined;
      const reason = (host.formatError ?? reasonOfError)(err);
      host.setError(reason);
      host.onError?.(reason, err);
      return undefined;
    } finally {
      externalSignal?.removeEventListener("abort", onExternalAbort);
      if (!disposed && runId === seq) {
        inFlight = undefined;
        host.setPending(false);
      }
    }
  };

  return {
    pending: host.pending,
    error: host.error,
    clearError,
    abort,
    reset,
    dispose,
    execute,
  };
}
