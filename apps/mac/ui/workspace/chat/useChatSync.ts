import { cleanup, effect, host, untracked, type Signal } from "nsh";

import { t } from "@vibevalley/i18n";
import type { ChatSessionProjection } from "@vibevalley/protocol";
import { applyChatDelta } from "@vibevalley/protocol/store";

import {
  asThoughtLevel,
  clampThoughtLevel,
  defaultThoughtLevelFor,
  fetchWorkspaceAgents,
  fetchWorkspaceRuntimes,
  preferredModelFor,
  refreshWorkspaceRuntime,
  watchWorkspaceSession,
  type ChatPhase,
  type SessionEvent,
  type SessionInteractionRequest,
  type SessionPermissionMode,
  type SessionPermissionRequest,
  type SessionSlashCommand,
  type SessionSwarmState,
  type SessionWatchEvent,
  type ThoughtLevel,
  type WorkspaceAgentOption,
  type WorkspaceRuntimeOption,
} from "../chatSession";
import { phaseFromSessionTag } from "./chatHelpers";

const WATCH_RETRY_MIN_MS = 1_000;
const WATCH_RETRY_MAX_MS = 15_000;
const RUNTIMES_RETRY_MS = 5_000;

export interface ChatSyncSignals {
  readonly runtimes: Signal<readonly WorkspaceRuntimeOption[]>;
  readonly agents: Signal<readonly WorkspaceAgentOption[]>;
  readonly sessionId: Signal<string>;
  readonly runtime: Signal<string>;
  readonly agentId: Signal<string>;
  readonly model: Signal<string>;
  readonly thoughtLevel: Signal<ThoughtLevel | undefined>;
  readonly permissionMode: Signal<SessionPermissionMode>;
  readonly refreshingRuntime: Signal<string | undefined>;
  readonly phase: Signal<ChatPhase>;
  readonly errorText: Signal<string | undefined>;
  readonly chat: Signal<ChatSessionProjection>;
  readonly localSteps: Signal<readonly SessionEvent[]>;
  readonly steeredSeqs: Signal<ReadonlySet<number>>;
  readonly pendingPermissions: Signal<readonly SessionPermissionRequest[]>;
  readonly pendingInteractions: Signal<readonly SessionInteractionRequest[]>;
  readonly commands: Signal<readonly SessionSlashCommand[]>;
  readonly swarm: Signal<SessionSwarmState | undefined>;
  readonly swarmOpen: Signal<boolean>;
  readonly currentAgent: () => WorkspaceAgentOption | undefined;
  readonly currentModels: () => readonly WorkspaceRuntimeOption["models"][number][];
  readonly inFlightOptimistic: Set<number>;
  readonly resetSessionViewState: (clearDraft: boolean) => void;
}

/** Manages workspace runtime/model catalog sync and live session watch streaming with backoff reconnect. */
export function useChatSync(s: ChatSyncSignals) {
  const attemptedRuntimeRefresh = new Set<string>();

  const ensureRuntimeModels = async (targetRuntimeId: string, force = false) => {
    if (!host.available() || !targetRuntimeId) return;
    const found = untracked(s.runtimes).find((r) => r.id === targetRuntimeId);
    if (!found || !found.available) return;
    if (!force && (found.models.length > 0 || attemptedRuntimeRefresh.has(targetRuntimeId))) return;
    if (untracked(s.refreshingRuntime) === targetRuntimeId) return;
    attemptedRuntimeRefresh.add(targetRuntimeId);
    s.refreshingRuntime.set(targetRuntimeId);
    try {
      const res = await refreshWorkspaceRuntime(targetRuntimeId);
      if (!res.ok) return;
      const updated = res.runtime;
      s.runtimes.set(untracked(s.runtimes).map((r) => (r.id === updated.id ? updated : r)));
      if (untracked(s.runtime) === updated.id) {
        const activeAgent = untracked(s.currentAgent);
        const curModel = untracked(s.model);
        const existing = curModel ? updated.models.find((m) => m.id === curModel) : undefined;
        if (existing) {
          s.thoughtLevel.set(clampThoughtLevel(existing, untracked(s.thoughtLevel)));
        } else {
          const agentPreferred = activeAgent?.model ? updated.models.find((m) => m.id === activeAgent.model) : undefined;
          const chosen = agentPreferred ?? preferredModelFor(updated);
          if (chosen !== undefined) {
            s.model.set(chosen.id);
            s.thoughtLevel.set(clampThoughtLevel(chosen, activeAgent?.effort ?? defaultThoughtLevelFor(chosen)));
          }
        }
      }
    } finally {
      if (untracked(s.refreshingRuntime) === targetRuntimeId) s.refreshingRuntime.set(undefined);
    }
  };

  let runtimesRetry: ReturnType<typeof setTimeout> | undefined;
  let runtimesFailed: string | undefined;
  let paneDisposed = false;
  cleanup(() => {
    paneDisposed = true;
    clearTimeout(runtimesRetry);
  });
  const loadRuntimes = async () => {
    const res = await fetchWorkspaceRuntimes();
    if (paneDisposed) return;
    const failedText = res.ok ? undefined : t("web.shell.chat.runtimesFailed", { why: res.reason });
    if (failedText !== undefined) {
      s.errorText.set(failedText);
      runtimesFailed = failedText;
      runtimesRetry = setTimeout(() => {
        if (!paneDisposed) void loadRuntimes();
      }, RUNTIMES_RETRY_MS);
      return;
    }
    if (runtimesFailed !== undefined && untracked(s.errorText) === runtimesFailed) s.errorText.set(undefined);
    runtimesFailed = undefined;
    const list = res.ok ? res.runtimes : [];
    s.runtimes.set(list);
    const agentList = await fetchWorkspaceAgents(list);
    if (paneDisposed) return;
    s.agents.set(agentList);
    if (untracked(s.agentId) === "") {
      const rt = untracked(s.runtime);
      const matched =
        agentList.find((a) => a.runtime === rt && a.isDefaultRuntime) ?? agentList.find((a) => a.runtime === rt) ?? agentList.find((a) => a.available);
      if (matched) s.agentId.set(matched.id);
    }
    const active = list.find((r) => r.id === untracked(s.runtime));
    const activeAgent = agentList.find((a) => a.id === untracked(s.agentId));
    const curModel = untracked(s.model);
    if (curModel === "") {
      const agentPreferred = activeAgent?.model ? active?.models.find((m) => m.id === activeAgent.model) : undefined;
      const chosen = agentPreferred ?? preferredModelFor(active);
      if (chosen !== undefined) {
        s.model.set(chosen.id);
        s.thoughtLevel.set(clampThoughtLevel(chosen, activeAgent?.effort ?? defaultThoughtLevelFor(chosen)));
      }
    } else {
      const chosen = active?.models.find((m) => m.id === curModel);
      s.thoughtLevel.set(clampThoughtLevel(chosen, untracked(s.thoughtLevel)));
    }
    if (active && active.available && active.models.length === 0) {
      void ensureRuntimeModels(active.id);
    }
  };
  if (host.available()) void loadRuntimes();

  const settleEcho = (step: SessionEvent) => {
    if (step.type !== "user/message" || step.sendKey === undefined) return;
    const echo = untracked(s.localSteps).find((item) => item.type === "user/message" && item.sendKey === step.sendKey);
    if (echo === undefined) return;
    s.inFlightOptimistic.delete(echo.seq);
    s.localSteps.set(untracked(s.localSteps).filter((item) => item !== echo));
    const steered = untracked(s.steeredSeqs);
    if (steered.has(echo.seq)) {
      const next = new Set(steered);
      next.delete(echo.seq);
      next.add(step.seq);
      s.steeredSeqs.set(next);
    }
  };

  const onWatchEvent = (ev: SessionWatchEvent) => {
    switch (ev.kind) {
      case "state": {
        s.phase.set(phaseFromSessionTag(ev.session.phase._tag));
        if (ev.session.profile) s.agentId.set(ev.session.profile);
        if (ev.model !== undefined) s.model.set(ev.model);
        const activeModelId = ev.model ?? untracked(s.model);
        const info = untracked(s.currentModels).find((m) => m.id === activeModelId);
        const nextEffort = asThoughtLevel(ev.effort);
        if (nextEffort !== undefined) {
          s.thoughtLevel.set(info !== undefined ? clampThoughtLevel(info, nextEffort) : nextEffort);
        } else if (ev.effort === undefined || (info !== undefined && info.effortLevels.length === 0)) {
          s.thoughtLevel.set(undefined);
        }
        s.permissionMode.set(ev.permissionMode);
        s.commands.set(ev.commands ?? []);
        s.pendingPermissions.set(ev.pendingPermissions);
        s.pendingInteractions.set(ev.pendingInteractions);
        const hadSwarm = untracked(s.swarm) !== undefined;
        s.swarm.set(ev.swarm);
        if (ev.swarm === undefined) s.swarmOpen.set(false);
        else if (!hadSwarm) s.swarmOpen.set(true);
        break;
      }
      case "history": {
        s.chat.set(ev.projection);
        for (const step of ev.projection.visibleSteps) settleEcho(step);
        s.localSteps.set(untracked(s.localSteps).filter((item) => s.inFlightOptimistic.has(item.seq)));
        break;
      }
      case "event": {
        const step = ev.event;
        s.chat.set(applyChatDelta(untracked(s.chat), ev.delta));
        settleEcho(step);
        switch (step.type) {
          case "run/start":
            s.phase.set("working");
            break;
          case "run/end":
            s.phase.set("ready");
            break;
          case "run/error":
            s.phase.set("error");
            break;
          case "interaction/request":
            if (step.interaction !== undefined) {
              const req = step.interaction;
              s.pendingInteractions.set([...untracked(s.pendingInteractions).filter((i) => i.requestId !== req.requestId), req]);
            }
            break;
          case "interaction/resolved":
            if (step.interactionResolution !== undefined) {
              const rid = step.interactionResolution.requestId;
              s.pendingInteractions.set(untracked(s.pendingInteractions).filter((i) => i.requestId !== rid));
            }
            break;
          case "permission/request":
            if (step.permission !== undefined) {
              const req = step.permission;
              s.pendingPermissions.set([...untracked(s.pendingPermissions).filter((p) => p.requestId !== req.requestId), req]);
            }
            break;
          case "permission/resolved":
            if (step.permission !== undefined) {
              const rid = step.permission.requestId;
              s.pendingPermissions.set(untracked(s.pendingPermissions).filter((p) => p.requestId !== rid));
            }
            break;
          default:
            break;
        }
        break;
      }
      case "missing": {
        s.resetSessionViewState(false);
        break;
      }
    }
  };

  effect(() => {
    const sid = s.sessionId();
    if (!sid || !host.available()) return;
    let stopWatch: (() => void) | undefined;
    let retry: ReturnType<typeof setTimeout> | undefined;
    let delayMs = WATCH_RETRY_MIN_MS;
    let disposed = false;
    const watch = () => {
      stopWatch = watchWorkspaceSession(
        sid,
        (ev) => {
          delayMs = WATCH_RETRY_MIN_MS;
          onWatchEvent(ev);
        },
        () => {
          if (disposed) return;
          const jitteredMs = Math.round(delayMs * (0.75 + Math.random() * 0.25));
          retry = setTimeout(watch, jitteredMs);
          delayMs = Math.min(delayMs * 2, WATCH_RETRY_MAX_MS);
        },
      );
    };
    watch();
    return () => {
      disposed = true;
      if (retry !== undefined) clearTimeout(retry);
      stopWatch?.();
    };
  });

  return { ensureRuntimeModels };
}
