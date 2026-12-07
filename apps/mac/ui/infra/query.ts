import { computed, type Accessor } from "nsh";

import { isRetryableError, type Agent, type RuntimeInfo } from "@vibevalley/protocol";

import type { SlicesSource } from "./frame";
import type { QueryClient } from "./query/cache";
import { defineEndpointQuery, endpointQuery } from "./query/endpoint";
import { ready, useQuery } from "./query/solid";
export { defineQuery, type QueryClient } from "./query/cache";
export { defineEndpointQuery, endpointQuery, keyedQuery, mutateEndpoint, useEndpointMutation } from "./query/endpoint";
export { QueryProvider, ready, useQuery, useQueryClient, type QueryResult } from "./query/solid";
export { resourceTag } from "@vibevalley/protocol/store";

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
export const repoLanguagesQuery = defineEndpointQuery("repo.language.list", { staleTime: METADATA_STALE_MS, ...retryRead });
export const repoActivityQuery = defineEndpointQuery("repo.activity.get", { staleTime: METADATA_STALE_MS, ...retryRead });
export const notesListQuery = defineEndpointQuery("note.list", retryRead);
export const sessionsListQuery = defineEndpointQuery("session.list", retryRead);

// Canonical registry of all desktop read endpoint queries (single source of truth; zero scattered definitions in features/).
export const hostAssetsDirQuery = defineEndpointQuery("host.assetsDir", { staleTime: Infinity, retry: 0 });
export const hostCodeCommitFilesQuery = defineEndpointQuery("host.codeCommitFiles");
export const hostAppletsQuery = defineEndpointQuery("host.appletList", { key: () => ["host", "applets"] });
export const sessionEventsQuery = defineEndpointQuery("session.event.list", { staleTime: 0, gcTime: 30_000, ...retryRead });
export const sessionApprovalsQuery = defineEndpointQuery("session.approval.list", retryRead);
export const settingValidateQuery = defineEndpointQuery("setting.validate", { gcTime: 0 });
export const issueRetroQuery = defineEndpointQuery("issue.retro.get", retryRead);
export const issueDigestQuery = defineEndpointQuery("issue.digest.get", retryRead);
export const issueTriageQuery = defineEndpointQuery("issue.triage.list", retryRead);
export const issueCommentsQuery = defineEndpointQuery("issue.comment.list", retryRead);
export const issueGithubListQuery = defineEndpointQuery("issue.github.list", retryRead);
export const issueHistoryListQuery = defineEndpointQuery("issue.history.list", retryRead);
export const issueTimelineQuery = defineEndpointQuery("issue.timeline.get", retryRead);
export const issueRunsQuery = defineEndpointQuery("issue.run.list", retryRead);
export const debugTimelineListQuery = defineEndpointQuery("debug.timeline.list", { gcTime: 0 });
export const runtimeMcpListQuery = defineEndpointQuery("runtime.mcp.list", retryRead);
export const runtimeMcpServerListQuery = endpointQuery("runtime.mcpServer.list");
export const githubGetQuery = defineEndpointQuery("github.get", retryRead);
export const memoryListQuery = defineEndpointQuery("memory.list", retryRead);
export const memoryRecallQuery = defineEndpointQuery("memory.recall", retryRead);
export const skillsListQuery = defineEndpointQuery("skill.list", retryRead);
export const machinesListQuery = endpointQuery("machine.list");
export const noteGetQuery = endpointQuery("note.get");
export const noteDocViewQuery = endpointQuery("note.doc.view");
export const entityLinksListQuery = endpointQuery("entity.link.list");
export const noteBaseViewQuery = endpointQuery("note.base.view");
export const noteMediaFileQuery = defineEndpointQuery("note.file.get", { staleTime: 60_000, retry: 0 });

export const useAgents = () => useQuery(() => agentsQuery(undefined));
export const useAgentTemplates = () => useQuery(() => templatesQuery(undefined));
export const useRepos = () => useQuery(() => reposQuery(undefined));
export const useSettings = () => useQuery(() => settingsQuery(undefined));
export const useRuntimes = () => useQuery(() => runtimesQuery(undefined));

const EMPTY_AGENTS_MAP: ReadonlyMap<string, Agent> = new Map();
const agentsMapCache = new WeakMap<readonly Agent[], ReadonlyMap<string, Agent>>();

/** Shared WeakMap-cached `id -> Agent` index across all callers for the same query array reference. */
export function useAgentsMap(): Accessor<ReadonlyMap<string, Agent>> {
  const agents = useAgents();
  return computed(() => {
    const list = ready(agents, undefined);
    if (!list || list.length === 0) return EMPTY_AGENTS_MAP;
    let map = agentsMapCache.get(list);
    if (map === undefined) {
      map = new Map(list.map((a) => [a.id, a]));
      agentsMapCache.set(list, map);
    }
    return map;
  });
}

const EMPTY_RUNTIMES_MAP: ReadonlyMap<string, RuntimeInfo> = new Map();
const runtimesMapCache = new WeakMap<readonly RuntimeInfo[], ReadonlyMap<string, RuntimeInfo>>();

/** Shared WeakMap-cached `id -> RuntimeInfo` index across all callers for the same query array reference. */
export function useRuntimesMap(): Accessor<ReadonlyMap<string, RuntimeInfo>> {
  const runtimes = useRuntimes();
  return computed(() => {
    const list = ready(runtimes, undefined);
    if (!list || list.length === 0) return EMPTY_RUNTIMES_MAP;
    let map = runtimesMapCache.get(list);
    if (map === undefined) {
      map = new Map(list.map((r) => [r.id, r]));
      runtimesMapCache.set(list, map);
    }
    return map;
  });
}
