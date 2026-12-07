import { resourceTagKey, type ResourceTag } from "@vibevalley/protocol/store";

export type QueryKey = readonly (string | number | boolean | null)[];
export type QueryRecord<T> = { readonly value: T; readonly updatedAt: number };
export type QuerySnapshot<T> = {
  readonly status: "idle" | "pending" | "success" | "error";
  readonly record: QueryRecord<T> | undefined;
  readonly error: Error | undefined;
  readonly fetching: boolean;
  readonly stale: boolean;
};
export type QueryDemand = { readonly enabled: boolean; readonly interval: number | false; readonly paused?: boolean };
type Policy = { readonly staleTime?: number; readonly gcTime?: number; readonly retry?: number; readonly retryWhen?: (error: unknown) => boolean };
type EntryBase = {
  readonly key: QueryKey;
  readonly tags: readonly ResourceTag[];
  readonly definition: object;
  invalidate(): Promise<unknown>;
  hasActiveError(): boolean;
  clear(): void;
  dispose(): void;
};
type Scope = {
  readonly entries: Map<string, EntryBase>;
  readonly activity: Set<() => void>;
  closed: boolean;
  active: number;
};
export type QueryDescriptor<T> = { readonly key: QueryKey; readonly entry: (scope: Scope) => Entry<T> };
export type QueryClient = ReturnType<typeof createQueryClient>;

const hash = (key: QueryKey) => {
  if (
    !Array.isArray(key) ||
    key.some((part) => !(part === null || typeof part === "string" || typeof part === "boolean" || (typeof part === "number" && Number.isFinite(part))))
  ) {
    throw new Error("Query keys must contain only strings, finite numbers, booleans or null");
  }
  return JSON.stringify(key);
};
const canceled = () => new DOMException("Query demand ended", "AbortError");
const notifyActivity = (scope: Scope) => {
  for (const listener of scope.activity) listener();
};
const timed = (callback: () => void, delay: number) => (Number.isFinite(delay) ? setTimeout(callback, Math.min(delay, 2_147_483_647)) : undefined);

function abortable<T>(work: Promise<T>, signal: AbortSignal): Promise<T> {
  return new Promise((resolve, reject) => {
    const abort = () => reject(canceled());
    signal.addEventListener("abort", abort, { once: true });
    if (signal.aborted) abort();
    void work.then(resolve, reject).finally(() => signal.removeEventListener("abort", abort));
  });
}
function wait(signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const abort = () => {
      clearTimeout(timer);
      reject(canceled());
    };
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", abort);
      resolve();
    }, 250);
    signal.addEventListener("abort", abort, { once: true });
    if (signal.aborted) abort();
  });
}

class Entry<T> implements EntryBase {
  readonly watchers = new Map<{ notify: () => void }, QueryDemand>();
  private activeCount = 0;
  private intervalCount = 0;
  private record: QueryRecord<T> | undefined;
  private error: Error | undefined;
  private failed = false;
  private dirty = true;
  private generation = 0;
  private invalidation = 0;
  private leases = 0;
  private closed = false;
  private running: { controller: AbortController; promise: Promise<T> } | undefined;
  private gc: ReturnType<typeof setTimeout> | undefined;
  private poll: ReturnType<typeof setTimeout> | undefined;
  private pollInterval: number | undefined;
  private expiry: ReturnType<typeof setTimeout> | undefined;
  private expiryTarget: number | undefined;
  readonly key: QueryKey;
  readonly tags: readonly ResourceTag[];
  readonly definition: object;
  private readonly scope: Scope;
  private readonly read: (signal: AbortSignal) => Promise<T>;
  private readonly policy: Policy;
  private readonly same: (left: T, right: T) => boolean;
  private readonly remove: () => void;
  constructor(
    key: QueryKey,
    tags: readonly ResourceTag[],
    definition: object,
    scope: Scope,
    read: (signal: AbortSignal) => Promise<T>,
    same: (left: T, right: T) => boolean,
    policy: Policy,
    remove: () => void,
  ) {
    this.key = key;
    this.tags = tags;
    this.definition = definition;
    this.scope = scope;
    this.read = read;
    this.same = same;
    this.policy = policy;
    this.remove = remove;
    this.schedule();
  }
  snapshot = (): QuerySnapshot<T> => ({
    status: this.failed ? "error" : this.record ? "success" : this.running ? "pending" : "idle",
    record: this.record,
    error: this.error,
    fetching: !!this.running,
    stale: this.dirty || !this.record || Date.now() - this.record.updatedAt >= (this.policy.staleTime ?? 0),
  });
  private keep = (value: T): T => (this.record && this.same(this.record.value, value) ? this.record.value : value);
  private active = () => this.activeCount > 0;
  hasActiveError = () => this.active() && this.failed;
  private notify = () => {
    for (const observer of this.watchers.keys()) observer.notify();
  };
  private clearTimers() {
    clearTimeout(this.gc);
    clearTimeout(this.poll);
    clearTimeout(this.expiry);
    this.gc = undefined;
    this.poll = undefined;
    this.pollInterval = undefined;
    this.expiry = undefined;
    this.expiryTarget = undefined;
  }
  private schedule() {
    if (this.closed) {
      this.clearTimers();
      return;
    }
    if (this.watchers.size === 0 && this.leases === 0) {
      this.gc ??= timed(() => this.dispose(), this.policy.gcTime ?? 30_000);
    } else if (this.gc !== undefined) {
      clearTimeout(this.gc);
      this.gc = undefined;
    }
    this.expire();
    if (this.running || this.intervalCount === 0) {
      if (this.poll !== undefined) {
        clearTimeout(this.poll);
        this.poll = undefined;
        this.pollInterval = undefined;
      }
      return;
    }
    let minInterval = Infinity;
    for (const d of this.watchers.values()) {
      if (d.enabled && d.paused !== true && d.interval !== false && d.interval < minInterval) minInterval = d.interval;
    }
    if (!Number.isFinite(minInterval)) {
      if (this.poll !== undefined) {
        clearTimeout(this.poll);
        this.poll = undefined;
        this.pollInterval = undefined;
      }
      return;
    }
    if (this.poll !== undefined && this.pollInterval === minInterval) return;
    clearTimeout(this.poll);
    this.pollInterval = minInterval;
    this.poll = timed(() => {
      this.poll = undefined;
      this.pollInterval = undefined;
      this.background();
    }, minInterval);
  }
  private expire() {
    if (this.closed || !this.record || this.snapshot().stale || this.watchers.size === 0) {
      if (this.expiry !== undefined) {
        clearTimeout(this.expiry);
        this.expiry = undefined;
        this.expiryTarget = undefined;
      }
      return;
    }
    const target = this.record.updatedAt + (this.policy.staleTime ?? 0);
    if (!Number.isFinite(target)) {
      if (this.expiry !== undefined) {
        clearTimeout(this.expiry);
        this.expiry = undefined;
        this.expiryTarget = undefined;
      }
      return;
    }
    if (this.expiry !== undefined && this.expiryTarget === target) return;
    clearTimeout(this.expiry);
    this.expiryTarget = target;
    this.expiry = timed(() => {
      this.expiry = undefined;
      this.expiryTarget = undefined;
      this.notify();
      this.expire();
    }, target - Date.now());
  }
  private cancel(): boolean {
    this.generation++;
    this.running?.controller.abort();
    if (this.running) {
      this.running = undefined;
      this.scope.active--;
      notifyActivity(this.scope);
      return true;
    }
    return false;
  }
  private settled(work: Promise<T>): Promise<QuerySnapshot<T>> {
    return work.then(this.snapshot, this.snapshot);
  }
  private background() {
    void this.settled(this.fetch(true));
  }
  refetch = () => this.settled(this.acquire(true));
  subscribe(listener: () => void, demand: QueryDemand) {
    if (this.closed) throw new Error("Query entry is disposed");
    const observer = { notify: listener };
    const update = (next: QueryDemand) => {
      if (this.closed) throw new Error("Query entry is disposed");
      if (next.interval !== false && (!Number.isFinite(next.interval) || next.interval <= 0)) throw new Error("Query interval must be positive and finite");
      const prev = this.watchers.get(observer);
      const wasEnabled = prev?.enabled === true;
      const wasActive = wasEnabled && prev.paused !== true;
      const isActive = next.enabled && next.paused !== true;
      const hadInterval = wasActive && prev.interval !== false;
      const hasInterval = isActive && next.interval !== false;
      this.watchers.set(observer, next);
      if (!wasActive && isActive) this.activeCount++;
      else if (wasActive && !isActive) this.activeCount--;
      if (!hadInterval && hasInterval) this.intervalCount++;
      else if (hadInterval && !hasInterval) this.intervalCount--;
      if (isActive && !wasActive) {
        if (!wasEnabled ? this.snapshot().stale : this.dirty || !this.record) this.background();
      }
      const cancelled = !this.active() && this.leases === 0 ? this.cancel() : false;
      this.schedule();
      if (cancelled) this.notify();
    };
    update(demand);
    return {
      update,
      stop: () => {
        if (this.closed) return;
        const prev = this.watchers.get(observer);
        if (!prev) return;
        this.watchers.delete(observer);
        if (prev.enabled && prev.paused !== true) {
          this.activeCount--;
          if (prev.interval !== false) this.intervalCount--;
        }
        const cancelled = !this.active() && this.leases === 0 ? this.cancel() : false;
        this.schedule();
        if (cancelled) this.notify();
      },
    };
  }
  async acquire(force = false): Promise<T> {
    this.leases++;
    this.schedule();
    try {
      return await this.fetch(force);
    } finally {
      this.leases--;
      if (!this.active() && this.leases === 0) this.cancel();
      this.schedule();
    }
  }
  fetch(force = false): Promise<T> {
    if (this.closed || this.scope.closed) return Promise.reject(canceled());
    if (this.running) return this.running.promise;
    if (!force && !this.snapshot().stale && this.record) return Promise.resolve(this.record.value);
    const generation = ++this.generation;
    const controller = new AbortController();
    const signal = controller.signal;
    const current = () => generation === this.generation && !signal.aborted && !this.closed;
    const run = async (attempt = 0): Promise<T> => {
      if (!current()) throw canceled();
      const invalidation = this.invalidation;
      let value: T;
      try {
        value = await abortable(
          Promise.resolve().then(() => this.read(signal)),
          signal,
        );
      } catch (error) {
        if (!current()) throw canceled();
        if (invalidation !== this.invalidation) return run();
        if (attempt < (this.policy.retry ?? 0) && this.policy.retryWhen?.(error) === true) {
          await wait(signal);
          return run(attempt + 1);
        }
        this.failed = true;
        this.error = error instanceof Error ? error : new Error("Query failed", { cause: error });
        throw this.error;
      }
      if (!current()) throw canceled();
      if (invalidation !== this.invalidation) return run();
      this.record = { value: this.keep(value), updatedAt: Date.now() };
      this.dirty = false;
      this.failed = false;
      this.error = undefined;
      return this.record.value;
    };
    const promise = Promise.resolve()
      .then(() => run())
      .finally(() => {
        if (generation !== this.generation) return;
        this.running = undefined;
        this.scope.active--;
        notifyActivity(this.scope);
        this.schedule();
        this.notify();
      });
    this.running = { controller, promise };
    this.scope.active++;
    notifyActivity(this.scope);
    this.schedule();
    this.notify();
    return promise;
  }
  invalidate = (): Promise<unknown> => {
    this.invalidation++;
    this.dirty = true;
    this.notify();
    return this.active() || this.leases > 0 ? this.fetch(true) : Promise.resolve();
  };
  setData(update: (old: QueryRecord<T> | undefined) => { value: T } | undefined) {
    const next = update(this.record);
    if (!next) return;
    this.cancel();
    this.record = { value: this.keep(next.value), updatedAt: Date.now() };
    this.failed = false;
    this.error = undefined;
    this.dirty = false;
    this.schedule();
    this.notify();
  }
  clear = () => {
    this.cancel();
    this.record = undefined;
    this.error = undefined;
    this.failed = false;
    this.dirty = true;
    this.schedule();
    this.notify();
  };
  dispose = () => {
    if (this.closed) return;
    this.closed = true;
    this.watchers.clear();
    this.activeCount = 0;
    this.intervalCount = 0;
    this.clear();
    this.remove();
  };
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

/** Fast structural equality with early exit and zero JSON string allocation on query settlement. */
export function deepEqual(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true;
  if (Array.isArray(a) && Array.isArray(b)) {
    if (a.length !== b.length) return false;
    for (let i = 0; i < a.length; i += 1) {
      if (!deepEqual(a[i], b[i])) return false;
    }
    return true;
  }
  if (!isRecord(a) || !isRecord(b)) return false;
  const keysA = Object.keys(a);
  const keysB = Object.keys(b);
  if (keysA.length !== keysB.length) return false;
  for (const k of keysA) {
    if (!Object.prototype.hasOwnProperty.call(b, k) || !deepEqual(a[k], b[k])) return false;
  }
  return true;
}

/** A query over a typed fetch (`api.*`): the answer is already in its type, so nothing decodes it again. */
export const defineQuery = <A = void, T = never>(
  options: Policy & {
    key: (input: A) => QueryKey;
    fetch: (input: A, context: { signal: AbortSignal }) => Promise<T>;
    tags?: (input: A) => readonly ResourceTag[];
  },
): ((input: A) => QueryDescriptor<T>) => {
  for (const n of [options.staleTime ?? 0, options.gcTime ?? 300_000]) if (n < 0 || Number.isNaN(n)) throw new Error("Query durations must be nonnegative");
  if (!Number.isInteger(options.retry ?? 0) || (options.retry ?? 0) < 0) throw new Error("Query retry must be a nonnegative integer");
  const directFetch = options.fetch;
  const readFor = (input: A) => (signal: AbortSignal) => directFetch(input, { signal });
  const same = (left: T, right: T) => deepEqual(left, right);
  const stores = new WeakMap<Scope, Map<string, Entry<T>>>();
  return (input) => {
    const key = Object.freeze([...options.key(input)]);
    const tags = Object.freeze([...(options.tags?.(input) ?? [])]);
    const id = hash(key);
    return {
      key,
      entry(scope) {
        if (scope.closed) throw new Error("Query client is disposed");
        if (scope.entries.has(id) && scope.entries.get(id)?.definition !== options) throw new Error(`Conflicting query definition: ${id}`);
        let store = stores.get(scope);
        if (!store) {
          store = new Map();
          stores.set(scope, store);
        }
        const found = store.get(id);
        if (found) return found;
        const entries = store;
        const entry = new Entry(key, tags, options, scope, readFor(input), same, options, () => {
          entries.delete(id);
          scope.entries.delete(id);
        });
        entries.set(id, entry);
        scope.entries.set(id, entry);
        return entry;
      },
    };
  };
};

export function createQueryClient() {
  const scope: Scope = { entries: new Map(), activity: new Set(), closed: false, active: 0 };
  return {
    read: <T>(query: QueryDescriptor<T>) => query.entry(scope).snapshot(),
    fetch: <T>(query: QueryDescriptor<T>, force = false) => query.entry(scope).acquire(force),
    refetch: <T>(query: QueryDescriptor<T>) => query.entry(scope).refetch(),
    prefetch: <T>(query: QueryDescriptor<T>) => query.entry(scope).acquire(),
    subscribe: <T>(query: QueryDescriptor<T>, listener: () => void, demand: QueryDemand) => query.entry(scope).subscribe(listener, demand),
    setData: <T>(query: QueryDescriptor<T>, update: (old: QueryRecord<T> | undefined) => { value: T } | undefined) => query.entry(scope).setData(update),
    invalidate: (filter?: { key: QueryKey; prefix?: never } | { prefix: QueryKey; key?: never }) => {
      const key = filter?.key ?? filter?.prefix;
      if (key) hash(key);
      return Promise.allSettled(
        [...scope.entries.values()]
          .filter((entry) => !key || (key.every((part, i) => entry.key[i] === part) && (!filter?.key || entry.key.length === key.length)))
          .map((entry) => entry.invalidate()),
      );
    },
    invalidateTags: (tags: readonly ResourceTag[]) => {
      if (tags.length === 0) return Promise.resolve([]);
      const wanted = new Set(tags.map(resourceTagKey));
      return Promise.allSettled(
        [...scope.entries.values()].filter((entry) => entry.tags.some((tag) => wanted.has(resourceTagKey(tag)))).map((entry) => entry.invalidate()),
      );
    },
    fetching: () => scope.active,
    hasActiveErrors: () => [...scope.entries.values()].some((entry) => entry.hasActiveError()),
    subscribeActivity: (listener: () => void) => {
      scope.activity.add(listener);
      return () => {
        scope.activity.delete(listener);
      };
    },
    clear: () => {
      for (const entry of scope.entries.values()) entry.clear();
    },
    dispose: () => {
      scope.closed = true;
      scope.activity.clear();
      for (const entry of scope.entries.values()) entry.dispose();
      scope.entries.clear();
    },
  };
}
