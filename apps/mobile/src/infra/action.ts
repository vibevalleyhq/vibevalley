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

const nshReactive = { signal, computed, untracked, cleanup };

function withMobileActionHost(options: SharedActionOptions | undefined) {
  const checkOffline = options?.isOffline;
  return {
    reactive: nshReactive,
    isOffline: checkOffline ? () => untracked(checkOffline) : undefined,
    offlineMessage: t("web.base.intent.offline"),
    formatError: options?.formatError,
    concurrency: options?.concurrency,
    onError: options?.onError,
  };
}

/** Mobile reactive async action primitive with re-entrancy guard, `AbortSignal`, and error tracking. */
export function createAction(options?: SharedActionOptions): RunnerAction;
export function createAction<R>(fn: (signal: AbortSignal) => Promise<R>, options?: SharedActionOptions): BoundAction<R>;
export function createAction<R>(
  first?: ((signal: AbortSignal) => Promise<R>) | SharedActionOptions,
  second?: SharedActionOptions,
): RunnerAction | BoundAction<R> {
  if (typeof first === "function") {
    return createReactiveAction(first, withMobileActionHost(second));
  }
  return createReactiveAction(withMobileActionHost(first));
}

/** Mobile Inertia-inspired reactive form primitive combining draft fields, `dirty()`, `pending()`, `error()`, `run()`, and `reset()`. */
export function createForm<T extends object, R = void>(options: SharedFormOptions<T, R>): FormController<T, R> {
  return createReactiveForm({
    ...options,
    ...withMobileActionHost(options),
  });
}
