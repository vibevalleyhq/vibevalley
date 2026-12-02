import { cleanup, computed, signal, untracked } from "nsh";

import { t } from "@vibevalley/i18n";
import {
  type BoundAction,
  createReactiveAction,
  createReactiveForm,
  type FormController,
  type RunnerAction,
  type SharedActionOptions,
  type SharedFormOptions,
} from "@vibevalley/protocol/ui";

import { reportActRefusal } from "./act";
import { linkIn, useRegistry } from "./state/atom";

export type { RunnerAction };

interface ActionOptions extends SharedActionOptions {
  readonly toastError?: boolean | undefined;
}

interface InertiaFormOptions<T extends object, R = void> extends SharedFormOptions<T, R>, ActionOptions {}

const nshReactive = { signal, computed, untracked, cleanup };

function withDesktopActionHost(options: ActionOptions | undefined) {
  const registry = useRegistry();
  return {
    reactive: nshReactive,
    isOffline: options?.isOffline ?? (() => linkIn(registry) === "lost"),
    offlineMessage: t("web.base.intent.offline"),
    formatError: options?.formatError,
    concurrency: options?.concurrency,
    onError: (reason: string, err: unknown) => {
      if (options?.toastError === true) reportActRefusal(reason);
      options?.onError?.(reason, err);
    },
  };
}

/** Reactive async action primitive managing `pending()`, `error()`, re-entrancy, and `AbortSignal` cleanup. */
export function createAction(options?: ActionOptions): RunnerAction;
export function createAction<R>(fn: (signal: AbortSignal) => Promise<R>, options?: ActionOptions): BoundAction<R>;
export function createAction<R>(first?: ((signal: AbortSignal) => Promise<R>) | ActionOptions, second?: ActionOptions): RunnerAction | BoundAction<R> {
  if (typeof first === "function") {
    return createReactiveAction(first, withDesktopActionHost(second));
  }
  return createReactiveAction(withDesktopActionHost(first));
}

/** Inertia-inspired reactive form primitive combining `data()`, `dirty()`, `setField()`, `pending()`, `error()`, `run()`, and `reset()`. */
export function createForm<T extends object, R = void>(options: InertiaFormOptions<T, R>): FormController<T, R> {
  return createReactiveForm({
    ...options,
    ...withDesktopActionHost(options),
  });
}
