// VibeValley's infra/query/solid.tsx on nsh: the same exports. The query
// cache itself (cache.ts) is VibeValley's, vendored as it is.
import { cleanup, computed, context, signal, untracked, type Accessor, type JSX } from "nsh";

import { useActive } from "../base/activity";
import { createEffect } from "../solid";
import { createQueryClient, type QueryClient, type QueryDescriptor, type QueryKey, type QuerySnapshot } from "./cache";

const Context = context<QueryClient | undefined>(undefined);
let fallback: QueryClient | undefined;
/** The client of the nearest QueryProvider, else one for the whole app. */
export const useQueryClient = (): QueryClient => Context() ?? (fallback ??= createQueryClient());
export function QueryProvider(props: { client?: QueryClient; children: JSX.Element }) {
  const client = untracked(() => props.client) ?? createQueryClient();
  cleanup(() => client.dispose());
  return <Context.Provider value={client}>{props.children}</Context.Provider>;
}
export type QueryResult<T> = {
  snapshot: Accessor<QuerySnapshot<T>>;
  data: Accessor<T | undefined>;
  error: Accessor<Error | undefined>;
  status: Accessor<QuerySnapshot<T>["status"]>;
  fetching: Accessor<boolean>;
  stale: Accessor<boolean>;
  previous: Accessor<{ key: QueryKey; value: T } | undefined>;
  refetch: () => Promise<QuerySnapshot<T>>;
};
function sameKey(a: QueryKey, b: QueryKey): boolean {
  if (a === b) return true;
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) {
    if (a[i] !== b[i]) return false;
  }
  return true;
}

function sameSnapshot<T>(a: QuerySnapshot<T>, b: QuerySnapshot<T>): boolean {
  return a.status === b.status && a.record === b.record && a.error === b.error && a.fetching === b.fetching && a.stale === b.stale;
}

export function useQuery<T>(
  descriptor: Accessor<QueryDescriptor<T>>,
  options: { enabled?: Accessor<boolean>; interval?: Accessor<number | false>; keepPrevious?: boolean; revision?: Accessor<unknown> } = {},
): QueryResult<T> {
  const client = useQueryClient();
  // A kept-alive route hidden behind another one keeps its cached data but stops polling until it shows again.
  const active = useActive();
  const query = computed(descriptor);
  const initial = untracked(query);
  const observed = signal({ key: initial.key, value: client.read(initial) });
  const snapshot = computed(() => {
    const next = query();
    const current = observed();
    return sameKey(next.key, current.key) ? current.value : client.read(next);
  });
  const previous = signal<{ key: QueryKey; value: T } | undefined>(undefined);
  let bound: { query: QueryDescriptor<T>; subscription: ReturnType<QueryClient["subscribe"]> } | undefined;
  let hasRevision = false;
  let lastRevision: unknown;
  let pendingRevision = false;
  createEffect(
    () => ({
      query: query(),
      enabled: options.enabled?.() ?? true,
      paused: !active(),
      interval: active() ? (options.interval?.() ?? false) : false,
      revision: options.revision?.(),
    }),
    (next) => {
      client.read(next.query);
      if (bound && sameKey(bound.query.key, next.query.key)) {
        bound.subscription.update(next);
        if (options.revision !== undefined) {
          if (hasRevision && !Object.is(lastRevision, next.revision)) {
            pendingRevision = true;
          }
          lastRevision = next.revision;
          hasRevision = true;
          if (pendingRevision && next.enabled && !next.paused) {
            pendingRevision = false;
            void client.invalidate({ key: next.query.key });
          }
        }
        return;
      }
      if (options.keepPrevious === true && bound) {
        const record = client.read(bound.query).record;
        if (record) previous.set({ key: bound.query.key, value: record.value });
      }
      bound?.subscription.stop();
      lastRevision = next.revision;
      hasRevision = options.revision !== undefined;
      pendingRevision = false;
      const update = () => {
        const value = client.read(next.query);
        const current = untracked(observed);
        if (sameKey(current.key, next.query.key) && sameSnapshot(current.value, value)) return;
        observed.set({ key: next.query.key, value });
      };
      bound = { query: next.query, subscription: client.subscribe(next.query, update, next) };
      update();
    },
  );
  cleanup(() => bound?.subscription.stop());
  const data = computed(() => snapshot().record?.value);
  return {
    snapshot,
    data,
    error: () => snapshot().error,
    status: () => snapshot().status,
    fetching: () => snapshot().fetching,
    stale: () => snapshot().stale,
    previous: () => previous(),
    refetch: () => client.refetch(untracked(query)),
  };
}
export const ready = <T, F>(query: Pick<QueryResult<T>, "data">, fallback: F): T | F => query.data() ?? fallback;
