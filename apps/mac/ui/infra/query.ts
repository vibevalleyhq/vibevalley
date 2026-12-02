import { isRetryableError, type ProviderVoiceRequest } from "@vibevalley/protocol";
import { resourceTag } from "@vibevalley/protocol/store";

import { api } from "./api";
import type { SlicesSource } from "./frame";
import { defineQuery, type QueryClient } from "./query/cache";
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

export const agentsQuery = defineQuery({
  key: () => ["agents"],
  tags: () => [resourceTag.agents()],
  fetch: (_: void, context) => api.agent.list(context),
  staleTime: METADATA_STALE_MS,
  ...retryRead,
});
const templatesQuery = defineQuery({
  key: () => ["agent-templates"],
  tags: () => [resourceTag.agentTemplates()],
  fetch: (_: void, context) => api.agent.template.list(context),
  staleTime: METADATA_STALE_MS,
  ...retryRead,
});
const reposQuery = defineQuery({
  key: () => ["repos"],
  tags: () => [resourceTag.repos()],
  fetch: (_: void, context) => api.repo.list(context),
  staleTime: METADATA_STALE_MS,
  ...retryRead,
});
export const providerVoicesQuery = defineQuery({
  key: (input: ProviderVoiceRequest) => ["provider-voices", input.connection, input.revision, input.after ?? null],
  tags: (input) => [resourceTag.providerVoices(input.connection)],
  fetch: (input, context) => api.provider.voice.list(input, context),
});

export const providerQuery = defineQuery({
  key: () => ["providers"],
  tags: () => [resourceTag.providers()],
  fetch: (_: void, context) => api.provider.get(context),
  staleTime: METADATA_STALE_MS,
  ...retryRead,
});
export const settingsQuery = defineQuery({
  key: () => ["settings"],
  tags: () => [resourceTag.settings()],
  fetch: (_: void, context) => api.setting.get(context),
  staleTime: METADATA_STALE_MS,
  ...retryRead,
});
export const runtimesQuery = defineQuery({
  key: () => ["runtimes"],
  tags: () => [resourceTag.runtimes()],
  fetch: (_: void, context) => api.runtime.list(context),
  staleTime: METADATA_STALE_MS,
  ...retryRead,
});

export const useAgents = () => useQuery(agentsQuery);
export const useAgentTemplates = () => useQuery(templatesQuery);
export const useRepos = () => useQuery(reposQuery, { interval: () => 30_000 });
export const useSettings = () => useQuery(settingsQuery);
export const useRuntimes = () => useQuery(runtimesQuery, { interval: () => 60_000 });
