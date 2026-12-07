import { reasonOfError } from "@vibevalley/protocol";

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

export interface ActionSignal<T> {
  (): T;
  set(value: T): void;
}

export interface ReactivePrimitives {
  readonly signal: <T>(initial: T) => ActionSignal<T>;
  readonly computed: <T>(fn: () => T) => () => T;
  readonly untracked: <T>(fn: () => T) => T;
  readonly cleanup: (fn: () => void) => void;
}

export interface ActionState {
  readonly pending: () => boolean;
  readonly error: () => string | undefined;
  readonly clearError: () => void;
  readonly abort: () => void;
  readonly reset: () => void;
}

export interface RunnerAction extends ActionState {
  readonly run: <R>(fn: (signal: AbortSignal) => Promise<R>, signal?: AbortSignal) => Promise<R | undefined>;
}

export interface BoundAction<R> extends ActionState {
  readonly run: (signal?: AbortSignal) => Promise<R | undefined>;
}

export interface ReactiveActionConfig extends SharedActionOptions {
  readonly reactive: ReactivePrimitives;
  readonly offlineMessage: string;
}

export interface SharedFormOptions<T extends object, R = void> extends SharedActionOptions {
  readonly initialValues: T;
  readonly submit: (values: T, signal: AbortSignal) => Promise<R>;
  readonly validate?: ((values: T) => string | undefined) | undefined;
  readonly onSuccess?: ((result: R, values: T) => void) | undefined;
}

export interface ReactiveFormConfig<T extends object, R = void> extends SharedFormOptions<T, R> {
  readonly reactive: ReactivePrimitives;
  readonly offlineMessage: string;
}

export interface FormController<T extends object, R = void> extends ActionState {
  readonly data: () => T;
  readonly defaults: () => T;
  readonly dirty: () => boolean;
  readonly setField: <K extends keyof T>(key: K, value: T[K]) => void;
  readonly setData: (next: T | ((prev: T) => T)) => void;
  readonly accept: (nextDefaults: T) => void;
  readonly reset: (nextDefaults?: T) => void;
  readonly run: (signal?: AbortSignal) => Promise<R | undefined>;
}

/** Reactive async action primitive shared by desktop and mobile (`nsh` signals injected via `reactive`). */
export function createReactiveAction(config: ReactiveActionConfig): RunnerAction;
export function createReactiveAction<R>(fn: (signal: AbortSignal) => Promise<R>, config: ReactiveActionConfig): BoundAction<R>;
export function createReactiveAction<R>(
  first: ((signal: AbortSignal) => Promise<R>) | ReactiveActionConfig,
  second?: ReactiveActionConfig,
): RunnerAction | BoundAction<R> {
  const fn = typeof first === "function" ? first : undefined;
  const config = typeof first === "function" ? second : first;
  if (config === undefined) throw new Error("createReactiveAction requires a ReactiveActionConfig");
  const { signal, cleanup } = config.reactive;
  const pendingSig = signal(false);
  const errorSig = signal<string | undefined>(undefined);
  const core = createActionCore({
    pending: () => pendingSig(),
    setPending: (next) => pendingSig.set(next),
    error: () => errorSig(),
    setError: (next) => errorSig.set(next),
    isOffline: config.isOffline,
    offlineMessage: config.offlineMessage,
    formatError: config.formatError,
    concurrency: config.concurrency,
    onError: config.onError,
  });
  cleanup(() => core.dispose());

  const base: ActionState = {
    pending: core.pending,
    error: core.error,
    clearError: core.clearError,
    abort: core.abort,
    reset: core.reset,
  };
  if (fn !== undefined) {
    return { ...base, run: (externalSignal?: AbortSignal) => core.execute(fn, externalSignal) };
  }
  return {
    ...base,
    run: <T>(task: (abortSignal: AbortSignal) => Promise<T>, externalSignal?: AbortSignal) => core.execute(task, externalSignal),
  };
}

/** Reactive form primitive combining `data()`, `dirty()`, `setField()`, `pending()`, `error()`, `run()`, and `reset()`. */
export function createReactiveForm<T extends object, R = void>(config: ReactiveFormConfig<T, R>): FormController<T, R> {
  const { signal, computed, untracked, cleanup } = config.reactive;
  const defaultsSig = signal<T>(config.initialValues);
  const dataSig = signal<T>(config.initialValues);
  const errorSig = signal<string | undefined>(undefined);
  const pendingSig = signal(false);

  const core = createActionCore({
    pending: () => pendingSig(),
    setPending: (next) => pendingSig.set(next),
    error: () => errorSig(),
    setError: (next) => errorSig.set(next),
    isOffline: config.isOffline,
    offlineMessage: config.offlineMessage,
    formatError: config.formatError,
    concurrency: config.concurrency,
    onError: config.onError,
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
    const validationProblem = config.validate?.(snapshot);
    if (validationProblem !== undefined && validationProblem !== "") {
      errorSig.set(validationProblem);
      config.onError?.(validationProblem, new Error(validationProblem));
      return undefined;
    }
    return core.execute(async (abortSignal) => {
      const result = await config.submit(snapshot, abortSignal);
      config.onSuccess?.(result, snapshot);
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
