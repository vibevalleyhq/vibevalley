import { isApiErrorRetryable, reasonOfError, VibeValleyApiError } from "@vibevalley/protocol";

export type Submission<T> =
  | { readonly kind: "accepted"; readonly receipt: T }
  | { readonly kind: "rejected"; readonly message: string }
  | { readonly kind: "unknown"; readonly message: string };

export interface Act<TBusy = () => boolean> {
  readonly busy: TBusy;
  /** The result, or undefined once it was refused and said so. */
  readonly run: <T>(f: () => Promise<T>) => Promise<T | undefined>;
  readonly attempt: <T>(f: () => Promise<T>) => Promise<Submission<T>>;
}

export interface ActHost {
  readonly trackRunning: (delta: number) => void;
  readonly busy: () => boolean;
  readonly isOffline?: () => boolean;
  readonly say?: (reason: string) => void;
  readonly offlineMessage: string;
  readonly unknownMessage: string;
}

/** Shared busy-counter and refusal/delivery-unknown runner for desktop and mobile. */
export function createActCore(host: ActHost): Act {
  const attempt = async <T>(f: () => Promise<T>): Promise<Submission<T>> => {
    if (host.isOffline?.() === true) {
      host.say?.(host.offlineMessage);
      return { kind: "rejected", message: host.offlineMessage };
    }
    host.trackRunning(1);
    try {
      return { kind: "accepted", receipt: await f() };
    } catch (error) {
      const message = reasonOfError(error);
      host.say?.(message);
      return error instanceof VibeValleyApiError && !isApiErrorRetryable(error)
        ? { kind: "rejected", message }
        : { kind: "unknown", message: host.unknownMessage };
    } finally {
      host.trackRunning(-1);
    }
  };
  return {
    busy: host.busy,
    attempt,
    run: async (f) => {
      const result = await attempt(f);
      return result.kind === "accepted" ? result.receipt : undefined;
    },
  };
}
