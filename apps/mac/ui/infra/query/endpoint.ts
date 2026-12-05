import { signal, type Accessor } from "nsh";

import type { Op, OpInput, OpResult } from "@vibevalley/protocol";
import { endpointQueryKey, endpointReadTags, endpointWriteTags, type ResourceTag } from "@vibevalley/protocol/store";
import type { SharedActionOptions } from "@vibevalley/protocol/ui";

import { createAction } from "../action";
import { callEndpoint } from "../api";
import { defineQuery, type QueryClient, type QueryDescriptor, type QueryKey } from "./cache";
import { type QueryResult, useQuery, useQueryClient } from "./solid";

export interface EndpointQueryOptions<O extends Op> {
  readonly staleTime?: number;
  readonly gcTime?: number;
  readonly retry?: number;
  readonly retryWhen?: (error: unknown) => boolean;
  /** Optional explicit cache key override for gradual migration while unowned call sites still invalidate by prefix. */
  readonly key?: (input: OpInput<O>) => QueryKey;
  /** Extra resource tags added alongside `endpointReadTags(op, input)`. */
  readonly extraTags?: (input: OpInput<O>) => readonly ResourceTag[];
}

export interface UseEndpointQueryOptions {
  readonly enabled?: Accessor<boolean>;
  readonly interval?: Accessor<number | false>;
  readonly keepPrevious?: boolean;
}

export interface MutateEndpointOptions<O extends Op> {
  readonly signal?: AbortSignal;
  /** Additional tags invalidated alongside `endpointWriteTags(op, input, result)`. */
  readonly extraTags?: readonly ResourceTag[] | ((result: OpResult<O>, input: OpInput<O>) => readonly ResourceTag[]);
  /** Whether to await tag invalidation before resolving (default: true). */
  readonly awaitInvalidation?: boolean;
}

export interface EndpointMutationOptions<O extends Op> {
  readonly concurrency?: SharedActionOptions["concurrency"];
  readonly formatError?: (error: unknown) => string;
  readonly isOffline?: () => boolean;
  /** Report refusals via the default host toast reporter (default: true). */
  readonly toastError?: boolean;
  readonly onError?: (reason: string, error: unknown) => void;
  readonly onSuccess?: (result: OpResult<O>, input: OpInput<O>) => void | Promise<void>;
  readonly extraTags?: (input: OpInput<O>, result: OpResult<O>) => readonly ResourceTag[];
  readonly awaitInvalidation?: boolean;
}

export interface EndpointMutation<O extends Op> {
  /** Runs the mutation with offline guard, refusal reporting, and automatic tag invalidation. Returns `undefined` when dropped or failed. */
  readonly mutate: (input: OpInput<O>) => Promise<OpResult<O> | undefined>;
  /** Runs the mutation and rethrows refusals/errors after updating `error()` and reporting. */
  readonly mutateAsync: (input: OpInput<O>) => Promise<OpResult<O>>;
  readonly pending: Accessor<boolean>;
  readonly error: Accessor<string | undefined>;
  readonly last: Accessor<OpResult<O> | undefined>;
  readonly clearError: () => void;
  readonly abort: () => void;
  readonly reset: () => void;
}

export type EndpointQueryFactory<O extends Op> = [OpInput<O>] extends [undefined]
  ? (input?: undefined) => QueryDescriptor<OpResult<O>>
  : (input: OpInput<O>) => QueryDescriptor<OpResult<O>>;

/** Defines a typed query bound to a generated protocol op, deriving its cache key and resource tags automatically. */
export function defineEndpointQuery<O extends Op>(op: O, options?: EndpointQueryOptions<O>): EndpointQueryFactory<O> {
  const customKey = options?.key;
  const extraTags = options?.extraTags;
  const factory = defineQuery<OpInput<O>, OpResult<O>>({
    ...(options?.staleTime !== undefined ? { staleTime: options.staleTime } : {}),
    ...(options?.gcTime !== undefined ? { gcTime: options.gcTime } : {}),
    ...(options?.retry !== undefined ? { retry: options.retry } : {}),
    ...(options?.retryWhen !== undefined ? { retryWhen: options.retryWhen } : {}),
    key: (input) => (customKey !== undefined ? customKey(input) : endpointQueryKey(op, input)),
    tags: (input) => {
      const base = endpointReadTags(op, input);
      const extra = extraTags?.(input);
      return extra === undefined || extra.length === 0 ? base : [...base, ...extra];
    },
    fetch: (input, context) => callEndpoint(op, input, context),
  });
  return factory;
}

const defaultEndpointQueries = new Map<Op, (input: never) => QueryDescriptor<unknown>>();

/** Appends reactive revision/version tokens to a typed endpoint query descriptor without bypassing contract tags. */
export function keyedQuery<T>(descriptor: QueryDescriptor<T>, ...extraKey: QueryKey): QueryDescriptor<T> {
  return extraKey.length === 0 ? descriptor : { ...descriptor, key: [...descriptor.key, ...extraKey] };
}

/** Shared singleton query descriptor factory for `op`, preventing conflicting definitions across components. */
export function endpointQuery<O extends Op>(op: O): EndpointQueryFactory<O> {
  const existing = defaultEndpointQueries.get(op);
  if (existing !== undefined) {
    // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- keyed by Op in the map above
    return existing as EndpointQueryFactory<O>;
  }
  const created = defineEndpointQuery(op);
  defaultEndpointQueries.set(op, created);
  return created;
}

/** Reactive query hook bound directly to a protocol op with automatic cache key and resource-tag wiring. */
export function useEndpointQuery<O extends Op>(op: O, input: Accessor<OpInput<O>>, options?: UseEndpointQueryOptions): QueryResult<OpResult<O>> {
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- endpointQuery(op) accepts OpInput<O>
  const factory = endpointQuery(op) as (arg: OpInput<O>) => QueryDescriptor<OpResult<O>>;
  return useQuery(() => factory(input()), options);
}

/** Executes a typed protocol write op and invalidates all affected resource tags after commit. */
export async function mutateEndpoint<O extends Op>(queries: QueryClient, op: O, input: OpInput<O>, options?: MutateEndpointOptions<O>): Promise<OpResult<O>> {
  const result = await callEndpoint(op, input, options?.signal !== undefined ? { signal: options.signal } : undefined);
  const baseTags = endpointWriteTags(op, input, result);
  const extra = typeof options?.extraTags === "function" ? options.extraTags(result, input) : options?.extraTags;
  const tags = extra === undefined || extra.length === 0 ? baseTags : [...baseTags, ...extra];
  if (tags.length > 0) {
    const pendingInvalidation = queries.invalidateTags(tags);
    if (options?.awaitInvalidation !== false) {
      await pendingInvalidation;
    } else {
      void pendingInvalidation;
    }
  }
  return result;
}

/** Reactive mutation hook bound to a protocol op with offline guard, refusal reporting, and automatic resource-tag invalidation. */
export function useEndpointMutation<O extends Op>(op: O, options?: EndpointMutationOptions<O>): EndpointMutation<O> {
  const queries = useQueryClient();
  const last = signal<OpResult<O> | undefined>(undefined);
  const action = createAction({
    concurrency: options?.concurrency,
    formatError: options?.formatError,
    isOffline: options?.isOffline,
    toastError: options?.toastError ?? true,
    onError: options?.onError,
  });

  const execute = async (input: OpInput<O>, abortSignal: AbortSignal): Promise<OpResult<O>> => {
    const result = await mutateEndpoint(queries, op, input, {
      signal: abortSignal,
      extraTags: options?.extraTags !== undefined ? (res, inp) => options.extraTags?.(inp, res) ?? [] : undefined,
      awaitInvalidation: options?.awaitInvalidation,
    });
    last.set(result);
    await options?.onSuccess?.(result, input);
    return result;
  };

  const mutate = (input: OpInput<O>): Promise<OpResult<O> | undefined> => action.run((abortSignal) => execute(input, abortSignal));

  const mutateAsync = async (input: OpInput<O>): Promise<OpResult<O>> => {
    let thrown: { readonly value: unknown } | undefined;
    let settled = false;
    let output!: OpResult<O>;
    await action.run(async (abortSignal) => {
      try {
        output = await execute(input, abortSignal);
        settled = true;
        return output;
      } catch (err) {
        thrown = { value: err };
        throw err;
      }
    });
    if (thrown !== undefined) throw thrown.value;
    if (!settled) {
      const reason = action.error();
      throw new Error(reason ?? `Mutation ${op} did not complete`);
    }
    return output;
  };

  return {
    mutate,
    mutateAsync,
    pending: action.pending,
    error: action.error,
    last,
    clearError: action.clearError,
    abort: action.abort,
    reset: () => {
      action.reset();
      last.set(undefined);
    },
  };
}
