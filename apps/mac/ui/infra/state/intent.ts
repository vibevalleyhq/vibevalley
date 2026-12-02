import { t } from "@vibevalley/i18n";
import type { SliceKind } from "@vibevalley/protocol";
import {
  bySeq,
  createIntentRunner,
  type Intent,
  type Intents,
  normalizeIntentKind,
  type NormalizedIntentKind,
  sendReplacing,
  type Sent,
  type SliceIntentKind,
  type WatchIntentKind,
} from "@vibevalley/protocol/ui";

import { faultOf } from "../api";
import { type Accessor } from "../solid";
import { atom, type Atom, linkIn, type Registry, sliceIn, subscribeLink, subscribeSlice, useAtom, useRegistry } from "./atom";

export { bySeq, type Intent, type Intents, sendReplacing, type Sent };

export interface IntentType<I, R> {
  readonly kind: NormalizedIntentKind<I, R, Registry>;
  /** The kept intents by key, in the order they were first sent; a settled one leaves nothing behind. */
  readonly kept: Atom<ReadonlyMap<string, Intent<I, R>>>;
  readonly all: Atom<readonly Intent<I, R>[]>;
  readonly runners: WeakMap<Registry, Intents<I, R>>;
}

export function defineIntent<I, R, K extends SliceKind>(kind: SliceIntentKind<I, R, K, Registry>): IntentType<I, R>;
export function defineIntent<I, R>(kind: WatchIntentKind<I, R, Registry>): IntentType<I, R>;
export function defineIntent<I, R, K extends SliceKind>(kind: SliceIntentKind<I, R, K, Registry> | WatchIntentKind<I, R, Registry>): IntentType<I, R> {
  return {
    kind: normalizeIntentKind<I, R, K, Registry>(kind, sliceIn),
    kept: atom<ReadonlyMap<string, Intent<I, R>>>(new Map()),
    all: atom<readonly Intent<I, R>[]>([]),
    runners: new WeakMap(),
  };
}

/** A type's intents in one registry; the same object for every caller, so its timers and watches are kept once. */
function intentsIn<I, R>(registry: Registry, type: IntentType<I, R>): Intents<I, R> {
  const made = type.runners.get(registry);
  if (made) return made;
  const runner = createIntentRunner(type.kind, {
    context: registry,
    link: () => (linkIn(registry) === "open" ? "open" : "lost"),
    subscribeLink: (listener) => subscribeLink(registry, (now) => listener(now === "open" ? "open" : "lost")),
    subscribeSlice: (slice, listener) => subscribeSlice(registry, slice, listener),
    getKept: () => registry.get(type.kept),
    setKept: (kept) => {
      registry.set(type.kept, kept);
      registry.set(type.all, [...kept.values()]);
    },
    faultOf,
    timedOutMessage: t("web.base.intent.timedOut"),
    offlineMessage: t("web.base.intent.offline"),
  });
  type.runners.set(registry, runner);
  return runner;
}

/** A type's intents in the page's registry, for a caller that only starts them (no list to watch). */
export function useIntentRunner<I, R>(type: IntentType<I, R>): Intents<I, R> {
  return intentsIn(useRegistry(), type);
}

/** A type's intents in the page's registry, with the list as an accessor. */
export function useIntents<I, R>(type: IntentType<I, R>): Intents<I, R> & { readonly list: Accessor<readonly Intent<I, R>[]> } {
  const registry = useRegistry();
  return { ...intentsIn(registry, type), list: useAtom(type.all, registry) };
}
