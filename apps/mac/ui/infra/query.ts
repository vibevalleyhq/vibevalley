import { isRetryableError } from "@vibevalley/protocol";

import type { SlicesSource } from "./frame";
import type { QueryClient } from "./query/cache";
import { defineEndpointQuery } from "./query/endpoint";
import { useQuery } from "./query/solid";
export { defineQuery, type QueryClient } from "./query/cache";
export {
  defineEndpointQuery,
  endpointQuery,
  mutateEndpoint,
  useEndpointMutation,
  useEndpointQuery,
  type EndpointMutation,
  type EndpointMutationOptions,
  type EndpointQueryOptions,
  type MutateEndpointOptions,
  type UseEndpointQueryOptions,
} from "./query/endpoint";
export { QueryProvider, ready, useQuery, useQueryClient, type QueryResult } from "./query/solid";
export { resourceTag, type ResourceTag } from "@vibevalley/protocol/store";

export const retryRead = {
  retry: 1,
  retryWhen: isRetryableError,
};
export function refetchOnRelink(source: SlicesSource, client: QueryClient) {
  let was = source.link();
  return source.subscribeLink(() => {
    const now = source.link();
    if (now === "open" && was === "lost") void client.invalidate();
    was = now;
  });
}
const METADATA_STALE_MS = 30_000;

export const agentsQuery = defineEndpointQuery("agent.list", { staleTime: METADATA_STALE_MS, ...retryRead });
const templatesQuery = defineEndpointQuery("agent.template.list", { staleTime: METADATA_STALE_MS, ...retryRead });
const reposQuery = defineEndpointQuery("repo.list", { staleTime: METADATA_STALE_MS, ...retryRead });
export const providerVoicesQuery = defineEndpointQuery("provider.voice.list");
export const providerQuery = defineEndpointQuery("provider.get", { staleTime: METADATA_STALE_MS, ...retryRead });
export const settingsQuery = defineEndpointQuery("setting.get", { staleTime: METADATA_STALE_MS, ...retryRead });
export const runtimesQuery = defineEndpointQuery("runtime.list", { staleTime: METADATA_STALE_MS, ...retryRead });

export const useAgents = () => useQuery(() => agentsQuery(undefined));
export const useAgentTemplates = () => useQuery(() => templatesQuery(undefined));
export const useRepos = () => useQuery(() => reposQuery(undefined), { interval: () => 30_000 });
export const useSettings = () => useQuery(() => settingsQuery(undefined));
export const useRuntimes = () => useQuery(() => runtimesQuery(undefined), { interval: () => 60_000 });
