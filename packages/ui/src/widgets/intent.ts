import { isApiErrorRetryable, type Missing, newSendKey, reasonOfError, type SliceKind, type SliceMap, VibeValleyApiError } from "@vibevalley/protocol";
import type { ApiErrorKind, BizErrorCode, Next, VoiceFix } from "@vibevalley/protocol/api";

const DEFAULT_INTENT_TIMEOUT_MS = 20_000;

export interface IntentFault {
  readonly bizCode?: BizErrorCode;
  readonly tag: ApiErrorKind | "Network" | "Client";
  readonly reason: string;
  readonly traceId?: string;
  readonly next?: readonly Next[];
  readonly settings?: VoiceFix;
  readonly fix?: Missing;
  readonly retryable: boolean;
}

/** Extracts a structured `IntentFault` from an API refusal or unexpected client error. */
export function intentFaultOf(error: unknown): IntentFault {
  if (error instanceof VibeValleyApiError) {
    const retryable = isApiErrorRetryable(error);
    return {
      ...(error.bizCode !== undefined ? { bizCode: error.bizCode } : {}),
      tag: error.tag ?? "Client",
      reason: error.reason,
      ...(error.traceId ? { traceId: error.traceId } : {}),
      ...(error.error?.next ? { next: error.error.next } : {}),
      ...(error.error?.settings ? { settings: error.error.settings } : {}),
      ...(error.error?.fix ? { fix: error.error.fix } : {}),
      retryable,
    };
  }
  return { tag: "Client", reason: reasonOfError(error), retryable: false };
}

/** An intent as the page reads it: its phase says where it is, and only a failed one has a fault. */
export type Intent<I, R> = {
  /** The request key: every send of this intent carries it, so the server acts on it once. */
  readonly key: string;
  readonly input: I;
  /** The server's answer, boxed so that an answer of nothing still counts: the change is in, and waits to be shown. */
  readonly replied?: { readonly reply: R };
} & IntentAt<R>;

/** Where an intent is, and what comes with being there. */
export type IntentAt<R> =
  | { /** Held back while the link was lost; sent once it is back. */ readonly phase: "queued" }
  | { readonly phase: "sending" }
  | { /** Answered; waits until the slice or watch shows it. */ readonly phase: "confirming"; readonly replied: { readonly reply: R } }
  | { /** Why, in the user's words (fault.reason) and as the page acts on it. */ readonly phase: "failed"; readonly fault: IntentFault };

type IntentState<R> =
  | { readonly _tag: "queued" }
  | { readonly _tag: "sending"; readonly attempt: number; readonly replied?: { readonly reply: R } }
  | { readonly _tag: "confirming"; readonly replied: { readonly reply: R } }
  | { readonly _tag: "failed"; readonly fault: IntentFault; readonly replied?: { readonly reply: R } };

function projectIntent<I, R>(key: string, input: I, state: IntentState<R>): Intent<I, R> {
  switch (state._tag) {
    case "queued":
      return { key, input, phase: "queued" };
    case "sending":
      return { key, input, phase: "sending", ...(state.replied === undefined ? {} : { replied: state.replied }) };
    case "confirming":
      return { key, input, phase: "confirming", replied: state.replied };
    case "failed":
      return { key, input, phase: "failed", fault: state.fault, ...(state.replied === undefined ? {} : { replied: state.replied }) };
  }
}

export interface SliceIntentKind<I, R, K extends SliceKind, Context> {
  readonly slice: K;
  /** Sends it with its key; a repeat with the same key is the same request. */
  readonly send: (input: I, key: string) => Promise<R>;
  /** Asked on every slice update, whenever `watch` says, and when the server answers. */
  readonly confirmed: (slice: SliceMap[K] | undefined, intent: Intent<I, R>, context: Context) => boolean;
  /** A source the check reads besides the slice (a channel's messages): watched while the intent is kept. */
  readonly watch?: (input: I, changed: () => void) => () => void;
  /** While the link is lost a keyed kind queues and sends once it is back; one that is not safe to repeat refuses. Defaults to `"queue"`. */
  readonly whileLost?: "queue" | "refuse";
  /** No sign of it this long after it was sent: failed, kept for a retry. Defaults to `DEFAULT_INTENT_TIMEOUT_MS`. */
  readonly timeoutMs?: number;
}

export interface WatchIntentKind<I, R, Context> {
  readonly slice?: undefined;
  readonly send: (input: I, key: string) => Promise<R>;
  readonly confirmed: (intent: Intent<I, R>, context: Context) => boolean;
  readonly watch?: (input: I, changed: () => void) => () => void;
  readonly whileLost?: "queue" | "refuse";
  readonly timeoutMs?: number;
}

export interface NormalizedIntentKind<I, R, Context> {
  readonly slice?: SliceKind;
  readonly send: (input: I, key: string) => Promise<R>;
  readonly confirmed: (context: Context, intent: Intent<I, R>) => boolean;
  readonly watch?: (input: I, changed: () => void) => () => void;
  readonly whileLost: "queue" | "refuse";
  readonly timeoutMs: number;
}

/** A reply that carries the seq of the fold with its change (an issue moved): shown once the slice has caught up. */
export const bySeq = <I>(slice: { readonly seq: number } | undefined, intent: Intent<I, { readonly seq: number }>) =>
  intent.replied !== undefined && slice !== undefined && slice.seq >= intent.replied.reply.seq;

/** An intent on its way: `done` is the intent once the server answered (`replied`) or it failed (`status`), undefined when it was let go first. */
export interface Sent<I, R> {
  readonly key: string;
  readonly done: Promise<Intent<I, R> | undefined>;
}

export interface Intents<I, R> {
  readonly send: (input: I) => Sent<I, R>;
  /** A failed one again, with its key. */
  readonly retry: (key: string) => Promise<Intent<I, R> | undefined>;
  /** Lets one go, failed or not; returns it, for its words to go back in the box. */
  readonly drop: (key: string) => Intent<I, R> | undefined;
  readonly get: (key: string) => Intent<I, R> | undefined;
  readonly all: () => readonly Intent<I, R>[];
}

/** A setting the user changes again before the first change showed (a reaction off and on, a level picked twice). */
export function sendReplacing<I, R>(intents: Intents<I, R>, input: I, sameTarget: (a: I, b: I) => boolean): Sent<I, R> {
  for (const kept of intents.all()) if (sameTarget(kept.input, input)) intents.drop(kept.key);
  return intents.send(input);
}

export type IntentLink = "open" | "lost";

export interface IntentHost<I, R, Context> {
  readonly context: Context;
  readonly link: () => IntentLink;
  readonly subscribeLink: (listener: (now: IntentLink) => void) => () => void;
  readonly subscribeSlice: (slice: SliceKind, listener: () => void) => () => void;
  readonly getKept: () => ReadonlyMap<string, Intent<I, R>>;
  readonly setKept: (kept: ReadonlyMap<string, Intent<I, R>>) => void;
  readonly faultOf: (error: unknown) => IntentFault;
  readonly timedOutMessage: string;
  readonly offlineMessage: string;
}

export function normalizeIntentKind<I, R, K extends SliceKind, Context>(
  kind: SliceIntentKind<I, R, K, Context> | WatchIntentKind<I, R, Context>,
  readSlice: (context: Context, slice: K) => SliceMap[K] | undefined,
): NormalizedIntentKind<I, R, Context> {
  const whileLost = kind.whileLost ?? "queue";
  const timeoutMs = kind.timeoutMs ?? DEFAULT_INTENT_TIMEOUT_MS;
  const isSliceKind = (k: typeof kind): k is SliceIntentKind<I, R, K, Context> => k.slice !== undefined;
  if (isSliceKind(kind)) {
    const { slice, confirmed } = kind;
    return {
      slice,
      send: kind.send,
      confirmed: (context, intent) => confirmed(readSlice(context, slice), intent, context),
      ...(kind.watch === undefined ? {} : { watch: kind.watch }),
      whileLost,
      timeoutMs,
    };
  }
  const { confirmed } = kind;
  return {
    send: kind.send,
    confirmed: (context, intent) => confirmed(intent, context),
    ...(kind.watch === undefined ? {} : { watch: kind.watch }),
    whileLost,
    timeoutMs,
  };
}

/** Shared state-machine runner for queued/confirming/failed write intents across desktop and mobile. */
export function createIntentRunner<I, R, Context>(kind: NormalizedIntentKind<I, R, Context>, host: IntentHost<I, R, Context>): Intents<I, R> {
  const timers = new Map<string, ReturnType<typeof setTimeout>>();
  const watches = new Map<string, () => void>();
  // A retry starts a new attempt: what an earlier one comes back with no longer decides the intent.
  const attempts = new Map<string, number>();
  const waiting = new Map<string, ((answered: Intent<I, R> | undefined) => void)[]>();
  let unfollow: (() => void) | undefined;
  let link: IntentLink | undefined;

  const get = (key: string) => host.getKept().get(key);
  const put = (key: string, input: I, state: IntentState<R>): Intent<I, R> => {
    const intent = projectIntent(key, input, state);
    host.setKept(new Map(host.getKept()).set(key, intent));
    return intent;
  };
  const answer = (key: string, answered: Intent<I, R> | undefined) => {
    for (const resolve of waiting.get(key) ?? []) resolve(answered);
    waiting.delete(key);
  };
  const waitFor = (key: string) => new Promise<Intent<I, R> | undefined>((resolve) => waiting.set(key, [...(waiting.get(key) ?? []), resolve]));

  const remove = (key: string) => {
    clearTimeout(timers.get(key));
    timers.delete(key);
    watches.get(key)?.();
    watches.delete(key);
    attempts.delete(key);
    answer(key, undefined);
    const kept = new Map(host.getKept());
    kept.delete(key);
    host.setKept(kept);
    if (kept.size === 0) {
      unfollow?.();
      unfollow = undefined;
    }
  };

  const check = (key: string) => {
    const intent = get(key);
    // Failed ones too: replied and then timed out waiting, or a reply lost after the change went in.
    if (intent && intent.phase !== "queued" && kind.confirmed(host.context, intent)) remove(key);
  };

  const failed = (key: string, fault: IntentFault) => {
    const intent = get(key);
    if (!intent) return;
    clearTimeout(timers.get(key));
    timers.delete(key);
    const now = put(key, intent.input, {
      _tag: "failed",
      fault,
      ...(intent.replied === undefined ? {} : { replied: intent.replied }),
    });
    answer(key, now);
  };

  const arm = (key: string) => {
    clearTimeout(timers.get(key));
    timers.set(
      key,
      setTimeout(() => failed(key, { tag: "Network", reason: host.timedOutMessage, retryable: true }), kind.timeoutMs),
    );
  };

  // While any intent is kept the owning slice and link are followed, so confirmation stays live even when the page that made it is gone.
  const follow = () => {
    if (unfollow) return;
    link = host.link();
    const offs: (() => void)[] = [
      host.subscribeLink((now) => {
        const back = now === "open" && link !== "open";
        link = now;
        for (const key of [...host.getKept().keys()]) {
          if (back && get(key)?.phase === "queued") dispatch(key);
          else check(key);
        }
      }),
    ];
    if (kind.slice !== undefined) {
      offs.push(
        host.subscribeSlice(kind.slice, () => {
          for (const key of [...host.getKept().keys()]) check(key);
        }),
      );
    }
    unfollow = () => {
      for (const off of offs) off();
    };
  };

  const dispatch = (key: string) => {
    const intent = get(key);
    if (!intent) return;
    const attempt = (attempts.get(key) ?? 0) + 1;
    attempts.set(key, attempt);
    put(key, intent.input, {
      _tag: "sending",
      attempt,
      ...(intent.replied === undefined ? {} : { replied: intent.replied }),
    });
    arm(key);
    void kind.send(intent.input, key).then(
      (reply) => {
        const now = get(key);
        if (!now) return;
        // A late reply after a timeout still counts: the change went in.
        const replied = put(key, now.input, { _tag: "confirming", replied: { reply } });
        if (now.phase === "failed") arm(key);
        answer(key, replied);
        check(key);
      },
      (e: unknown) => {
        if (attempts.get(key) !== attempt) return;
        failed(key, host.faultOf(e));
        check(key);
      },
    );
  };

  const start = (key: string, input: I) => {
    follow();
    if (kind.watch && !watches.has(key))
      watches.set(
        key,
        kind.watch(input, () => check(key)),
      );
    const lost = host.link() === "lost";
    if (lost && kind.whileLost === "refuse") {
      const refused = put(key, input, {
        _tag: "failed",
        fault: { tag: "Network", reason: host.offlineMessage, retryable: true },
      });
      return Promise.resolve(refused);
    }
    const done = waitFor(key);
    if (lost) put(key, input, { _tag: "queued" });
    else {
      put(key, input, { _tag: "sending", attempt: 0 });
      dispatch(key);
    }
    return done;
  };

  return {
    send: (input) => {
      const key = newSendKey();
      return { key, done: start(key, input) };
    },
    retry: (key) => {
      const intent = get(key);
      if (intent?.phase !== "failed") return Promise.resolve(undefined);
      return start(key, intent.input);
    },
    drop: (key) => {
      const intent = get(key);
      if (intent) remove(key);
      return intent;
    },
    get,
    all: () => [...host.getKept().values()],
  };
}
