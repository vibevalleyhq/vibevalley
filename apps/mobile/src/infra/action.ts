import { cleanup, computed, signal, untracked } from "nsh";

import { t } from "@vibevalley/i18n";
import { createActionCore, sameFormValue, type SharedActionOptions } from "@vibevalley/protocol/ui";

interface MobileActionState {
  readonly pending: () => boolean;
  readonly error: () => string | undefined;
  readonly clearError: () => void;
  readonly abort: () => void;
  readonly reset: () => void;
}

interface MobileRunnerAction extends MobileActionState {
  readonly run: <R>(fn: (signal: AbortSignal) => Promise<R>, signal?: AbortSignal) => Promise<R | undefined>;
}

interface MobileBoundAction<R> extends MobileActionState {
  readonly run: (signal?: AbortSignal) => Promise<R | undefined>;
}

/** Mobile reactive async action primitive with re-entrancy guard, `AbortSignal`, and error tracking. */
export function createAction(options?: SharedActionOptions): MobileRunnerAction;
export function createAction<R>(fn: (signal: AbortSignal) => Promise<R>, options?: SharedActionOptions): MobileBoundAction<R>;
export function createAction<R>(
  first?: ((signal: AbortSignal) => Promise<R>) | SharedActionOptions,
  second?: SharedActionOptions,
): MobileRunnerAction | MobileBoundAction<R> {
  const fn = typeof first === "function" ? first : undefined;
  const options = typeof first === "function" ? second : first;
  const checkOffline = options?.isOffline;
  const pendingSig = signal(false);
  const errorSig = signal<string | undefined>(undefined);
  const core = createActionCore({
    pending: () => pendingSig(),
    setPending: (next) => pendingSig.set(next),
    error: () => errorSig(),
    setError: (next) => errorSig.set(next),
    isOffline: checkOffline ? () => untracked(checkOffline) : undefined,
    offlineMessage: t("web.base.intent.offline"),
    formatError: options?.formatError,
    concurrency: options?.concurrency,
    onError: options?.onError,
  });
  cleanup(() => core.dispose());

  if (fn !== undefined) {
    return {
      pending: core.pending,
      error: core.error,
      clearError: core.clearError,
      abort: core.abort,
      reset: core.reset,
      run: (externalSignal?: AbortSignal) => core.execute(fn, externalSignal),
    };
  }
  return {
    pending: core.pending,
    error: core.error,
    clearError: core.clearError,
    abort: core.abort,
    reset: core.reset,
    run: <T>(task: (abortSignal: AbortSignal) => Promise<T>, externalSignal?: AbortSignal) => core.execute(task, externalSignal),
  };
}

interface MobileFormOptions<T extends object, R = void> extends SharedActionOptions {
  readonly initialValues: T;
  readonly submit: (values: T, signal: AbortSignal) => Promise<R>;
  readonly validate?: ((values: T) => string | undefined) | undefined;
  readonly onSuccess?: ((result: R, values: T) => void) | undefined;
}

interface MobileFormController<T extends object, R = void> extends MobileActionState {
  readonly data: () => T;
  readonly defaults: () => T;
  readonly dirty: () => boolean;
  readonly setField: <K extends keyof T>(key: K, value: T[K]) => void;
  readonly setData: (next: T | ((prev: T) => T)) => void;
  readonly reset: (nextDefaults?: T) => void;
  readonly run: (signal?: AbortSignal) => Promise<R | undefined>;
}

/** Mobile Inertia-inspired reactive form primitive combining draft fields, `dirty()`, `pending()`, `error()`, `run()`, and `reset()`. */
export function createForm<T extends object, R = void>(options: MobileFormOptions<T, R>): MobileFormController<T, R> {
  const defaultsSig = signal<T>(options.initialValues);
  const dataSig = signal<T>(options.initialValues);
  const errorSig = signal<string | undefined>(undefined);
  const pendingSig = signal(false);
  const checkOffline = options.isOffline;

  const core = createActionCore({
    pending: () => pendingSig(),
    setPending: (next) => pendingSig.set(next),
    error: () => errorSig(),
    setError: (next) => errorSig.set(next),
    isOffline: checkOffline ? () => untracked(checkOffline) : undefined,
    offlineMessage: t("web.base.intent.offline"),
    formatError: options.formatError,
    concurrency: options.concurrency,
    onError: options.onError,
  });
  cleanup(() => core.dispose());

  const dirty = computed(() => !sameFormValue(dataSig(), defaultsSig()));

  const setData = (next: T | ((prev: T) => T)) => {
    const prev = untracked(dataSig);
    const resolved = typeof next === "function" ? next(prev) : next;
    if (sameFormValue(prev, resolved)) return;
    dataSig.set(resolved);
    core.clearError();
  };

  const setField = <K extends keyof T>(key: K, value: T[K]) => {
    const prev = untracked(dataSig);
    if (sameFormValue(prev[key], value)) return;
    dataSig.set({ ...prev, [key]: value });
    core.clearError();
  };

  const reset = (nextDefaults?: T) => {
    core.reset();
    if (nextDefaults !== undefined) {
      defaultsSig.set(nextDefaults);
      dataSig.set(nextDefaults);
      return;
    }
    dataSig.set(untracked(defaultsSig));
  };

  const run = async (externalSignal?: AbortSignal): Promise<R | undefined> => {
    if (untracked(pendingSig)) return undefined;
    const snapshot = untracked(dataSig);
    const validationProblem = options.validate?.(snapshot);
    if (validationProblem !== undefined && validationProblem !== "") {
      errorSig.set(validationProblem);
      options.onError?.(validationProblem, new Error(validationProblem));
      return undefined;
    }
    return core.execute(async (abortSignal) => {
      const result = await options.submit(snapshot, abortSignal);
      options.onSuccess?.(result, snapshot);
      return result;
    }, externalSignal);
  };

  return {
    data: () => dataSig(),
    defaults: () => defaultsSig(),
    dirty,
    pending: core.pending,
    error: core.error,
    setField,
    setData,
    clearError: core.clearError,
    abort: core.abort,
    reset,
    run,
  };
}
