import { subscribeLive } from "../../../infra/frame";
import { defineEndpointQuery, retryRead, useQueryClient, type QueryClient } from "../../../infra/query";
import { type Accessor, createEffect, createSignal } from "../../../infra/solid";
import { emptyProjectionState, SessionLogs, type SessionProjectionState } from "./runs";

const eventQuery = defineEndpointQuery("session.event.list", { staleTime: 5_000, gcTime: 30_000, ...retryRead });
const logScopes = new WeakMap<QueryClient, SessionLogs>();
function logsFor(client: QueryClient) {
  const existing = logScopes.get(client);
  if (existing) return existing;
  const logs = new SessionLogs((id) => client.fetch(eventQuery({ id }), true), subscribeLive);
  logScopes.set(client, logs);
  return logs;
}

/** A session's current retained log and Rust trajectory projection (the orchestrator's is `"orchestrator"`). */
export function createSessionProjection(id: Accessor<string>, enabled: Accessor<boolean>): Accessor<SessionProjectionState> {
  const logs = logsFor(useQueryClient());
  const [state, setState] = createSignal<SessionProjectionState>(emptyProjectionState);
  createEffect(
    () => (enabled() ? id() : undefined),
    (session) => {
      setState(emptyProjectionState);
      return session !== undefined ? logs.subscribeProjection(session, setState) : undefined;
    },
  );
  return state;
}
