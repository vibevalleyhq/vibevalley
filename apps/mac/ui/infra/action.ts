import { cleanup, computed, signal, untracked } from "nsh";

import { t } from "@vibevalley/i18n";
import { createActionCore, sameFormValue, type SharedActionOptions } from "@vibevalley/protocol/ui";

import { reportActRefusal } from "./act";
import { linkIn, useRegistry } from "./state/atom";

interface ActionOptions extends SharedActionOptions {
  readonly toastError?: boolean | undefined;
}

interface ActionState {
  readonly pending: () => boolean;
  readonly error: () => string | undefined;
  readonly clearError: () => void;
  readonly abort: () => void;
  readonly reset: () => void;
}

export interface RunnerAction extends ActionState {
  readonly run: <R>(fn: (signal: AbortSignal) => Promise<R>, signal?: AbortSignal) => Promise<R | undefined>;
}

interface BoundAction<R> extends ActionState {
  readonly run: (signal?: AbortSignal) => Promise<R | undefined>;
}

/** Reactive async action primitive managing `pending()`, `error()`, re-entrancy, and `AbortSignal` cleanup. */
export function createAction(options?: ActionOptions): RunnerAction;
export function createAction<R>(fn: (signal: AbortSignal) => Promise<R>, options?: ActionOptions): BoundAction<R>;
export function createAction<R>(first?: ((signal: AbortSignal) => Promise<R>) | ActionOptions, second?: ActionOptions): RunnerAction | BoundAction<R> {
  const fn = typeof first === "function" ? first : undefined;
  const options = typeof first === "function" ? second : first;
  const registry = useRegistry();
  const pendingSig = signal(false);
  const errorSig = signal<string | undefined>(undefined);
  const core = createActionCore({
    pending: () => pendingSig(),
    setPending: (next) => pendingSig.set(next),
    error: () => errorSig(),
    setError: (next) => errorSig.set(next),
    isOffline: options?.isOffline ?? (() => linkIn(registry) === "lost"),
    offlineMessage: t("web.base.intent.offline"),
    formatError: options?.formatError,
    concurrency: options?.concurrency,
    onError: (reason, err) => {
      if (options?.toastError === true) reportActRefusal(reason);
      options?.onError?.(reason, err);
    },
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

interface InertiaFormOptions<T extends object, R = void> extends ActionOptions {
  readonly initialValues: T;
  readonly submit: (values: T, signal: AbortSignal) => Promise<R>;
  readonly validate?: ((values: T) => string | undefined) | undefined;
  readonly onSuccess?: ((result: R, values: T) => void) | undefined;
}

interface FormController<T extends object, R = void> extends ActionState {
  readonly data: () => T;
  readonly defaults: () => T;
  readonly dirty: () => boolean;
  readonly setField: <K extends keyof T>(key: K, value: T[K]) => void;
  readonly setData: (next: T | ((prev: T) => T)) => void;
  readonly accept: (nextDefaults: T) => void;
  readonly reset: (nextDefaults?: T) => void;
  readonly run: (signal?: AbortSignal) => Promise<R | undefined>;
}

/** Inertia-inspired reactive form primitive combining `data()`, `dirty()`, `setField()`, `pending()`, `error()`, `run()`, and `reset()`. */
export function createForm<T extends object, R = void>(options: InertiaFormOptions<T, R>): FormController<T, R> {
  const initial = options.initialValues;
  const defaultsSig = signal<T>(initial);
  const dataSig = signal<T>(initial);
  const errorSig = signal<string | undefined>(undefined);
  const pendingSig = signal(false);
  const registry = useRegistry();

  const notifyValidationFailure = (problem: string) => {
    if (options.toastError === true) reportActRefusal(problem);
    options.onError?.(problem, new Error(problem));
  };

  const core = createActionCore({
    pending: () => pendingSig(),
    setPending: (next) => pendingSig.set(next),
    error: () => errorSig(),
    setError: (next) => errorSig.set(next),
    isOffline: options.isOffline ?? (() => linkIn(registry) === "lost"),
    offlineMessage: t("web.base.intent.offline"),
    formatError: options.formatError,
    concurrency: options.concurrency,
    onError: (reason, err) => {
      if (options.toastError === true) reportActRefusal(reason);
      options.onError?.(reason, err);
    },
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

  const accept = (nextDefaults: T) => {
    defaultsSig.set(nextDefaults);
    dataSig.set(nextDefaults);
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
      notifyValidationFailure(validationProblem);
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
    accept,
    clearError: core.clearError,
    abort: core.abort,
    reset,
    run,
  };
}
