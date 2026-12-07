import { computed, effect, host, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { DEFAULT_RECENT_RUNS, emptyProjectionState, SessionLogs, type SessionProjectionState } from "../features/agent/session/runs";
import { Trajectory } from "../features/agent/session/Trajectory";
import { api } from "../infra/api";
import { Keyed, useNow } from "../infra/base/dom";
import { act } from "../infra/bridge";
import { subscribeLive, useSessionsSlice } from "../infra/frame";
import { readChatPaneParams } from "../infra/hostParams";
import { useVdpNode } from "../infra/vdpProbe";
import { ShellIconButton } from "./chrome";

/**
 * Right-companion Trajectory pane strictly scoped to the active Session.
 */
export function WorkspaceTrajectoryPane() {
  const { sessionId, cwd } = readChatPaneParams();
  const now = useNow();
  const sessions = useSessionsSlice();
  const state = signal<SessionProjectionState>(emptyProjectionState);
  let logs: SessionLogs | undefined;

  useVdpNode({ testId: "workspace-trajectory-pane", role: "region" });

  const working = computed(() => {
    if (!sessionId) return false;
    const found = (sessions()?.sessions ?? []).find((s) => s.id === sessionId);
    return found?.phase._tag === "working";
  });

  effect(() => {
    if (!sessionId || !host.available()) {
      state.set(emptyProjectionState);
      return;
    }
    const current = new SessionLogs(({ id, recentRuns }) => api.session.event.list({ id, ...(recentRuns !== undefined ? { recentRuns } : {}) }), subscribeLive);
    logs = current;
    const stop = current.subscribeProjection(sessionId, (next) => state.set(next));
    return () => {
      stop();
      if (logs === current) logs = undefined;
    };
  });

  if (!sessionId) {
    return (
      <View testID="workspace-trajectory-pane" class="min-h-0 flex-1 items-center justify-center bg-page p-6">
        <Text class="text-sm text-muted">{t("web.session.trajectory.quiet")}</Text>
      </View>
    );
  }

  return (
    <View testID="workspace-trajectory-pane" class="min-h-0 flex-1 bg-page px-3 pt-2 pb-2">
      <Keyed key={sessionId}>
        {() => (
          <Trajectory
            trajectory={state().trajectory}
            hasMore={state().hasMore}
            loadingMore={state().loadingMore}
            onLoadOlder={() => logs?.loadOlder(sessionId, DEFAULT_RECENT_RUNS)}
            now={now()}
            working={working()}
            sessionCwd={cwd || undefined}
            head={
              <ShellIconButton
                compact
                testID="trajectory-open-full"
                icon="open"
                size={12}
                label={t("web.issue.detail.openTrajectory")}
                onPress={() => act({ type: "open_route", path: `/runs?session=${sessionId}` })}
              />
            }
          />
        )}
      </Keyed>
    </View>
  );
}
