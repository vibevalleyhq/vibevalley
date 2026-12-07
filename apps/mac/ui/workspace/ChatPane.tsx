import { cleanup, Clipboard, computed, effect, host, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import { type ChatFeedItem, type ChatSessionProjection, type ChatToolStepProjection, type Issue, reportIgnored } from "@vibevalley/protocol";
import { applyChatDelta, EMPTY_CHAT } from "@vibevalley/protocol/store";

import { formatGenUiAction } from "../design/code/GenUi";
import { ConfirmDialog } from "../design/ConfirmButton";
import { Icon } from "../design/Icon";
import { PaneLayer } from "../design/Layer";
import { RichPreviewModal, type RichPreviewPayload } from "../design/RichPreviewModal";
import { DEFAULT_RECENT_RUNS, emptyProjectionState, SessionLogs, type SessionProjectionState } from "../features/agent/session/runs";
import { Trajectory } from "../features/agent/session/Trajectory";
import { api, newSendKey } from "../infra/api";
import { ActivityContext, useActive } from "../infra/base/activity";
import { Keyed, useNow } from "../infra/base/dom";
import { act } from "../infra/bridge";
import type { DictateSlot } from "../infra/dictation";
import { subscribeLive, useFilesFrame, useGitFrame, useRailFrame } from "../infra/frame";
import { readChatPaneParams } from "../infra/hostParams";
import { coreBridge } from "../infra/rich";
import { useVdpNode } from "../infra/vdpProbe";
import type { ComposerBranch } from "./chat/BranchChip";
import { ChatComposer } from "./chat/ChatComposer";
import { ChatFeed, type ChatFeedScrollRequest } from "./chat/ChatFeed";
import {
  buildHashRefItems,
  clearChatDraft,
  computeDeniedToolSeqs,
  computeTurnDurations,
  draftStorageKey,
  flattenTreeFiles,
  loadChatDraft,
  phaseFromSessionTag,
  prioritizeMentionFiles,
  saveChatDraft,
  type HashRefItem,
} from "./chat/chatHelpers";
import { FloatingTaskHud } from "./chat/FloatingTaskHud";
import type { SlashAction } from "./chat/slash";
import { extractHudEditedFiles, extractHudSubagents, extractMentionedIssueNumbers, resolveHudIssues, summarizeTaskHud } from "./chat/taskHudModel";
import {
  asThoughtLevel,
  clampThoughtLevel,
  closeWorkspaceSession,
  compactWorkspaceSession,
  defaultThoughtLevelFor,
  fetchWorkspaceAgents,
  fetchWorkspaceRuntimes,
  keepPastedImage,
  openWorkspaceSession,
  pickWorkspaceFile,
  preferredModelFor,
  refreshWorkspaceRuntime,
  respondWorkspaceInteraction,
  respondWorkspacePermission,
  sendWorkspaceMessage,
  setWorkspaceConfig,
  stopWorkspaceSession,
  watchWorkspaceSession,
  type ChatPhase,
  type ComposerFile,
  type InteractionAnswer,
  type SessionEvent,
  type SessionInteractionRequest,
  type SessionPermissionDecision,
  type SessionPermissionMode,
  type SessionPermissionRequest,
  type SessionSlashCommand,
  type SessionSwarmState,
  type SessionWatchEvent,
  type ThoughtLevel,
  type WorkspaceAgentOption,
  type WorkspaceRuntimeOption,
} from "./chatSession";
import { ShellIconButton } from "./chrome";
import { SwarmPanel } from "./SwarmPanel";

const WATCH_RETRY_MIN_MS = 1_000;
const WATCH_RETRY_MAX_MS = 15_000;
const RUNTIMES_RETRY_MS = 5_000;

/** Lazily mounted Trajectory view inside a workspace chat pane; zero RPCs or live listeners while in Chat mode. */
function WorkspaceSessionTrajectory(props: { readonly sessionId: string; readonly working: boolean; readonly cwd?: string | undefined }) {
  const now = useNow();
  const state = signal<SessionProjectionState>(emptyProjectionState);
  let logs: SessionLogs | undefined;
  effect(() => {
    const sid = props.sessionId;
    if (!sid || !host.available()) {
      state.set(emptyProjectionState);
      return;
    }
    const current = new SessionLogs(({ id, recentRuns }) => api.session.event.list({ id, ...(recentRuns !== undefined ? { recentRuns } : {}) }), subscribeLive);
    logs = current;
    const stop = current.subscribeProjection(sid, (next) => state.set(next));
    return () => {
      stop();
      if (logs === current) logs = undefined;
    };
  });
  return (
    <View testID="chat-trajectory-view" class="min-h-0 flex-1 px-3 pt-2 pb-2">
      <Keyed key={props.sessionId}>
        {() => (
          <Trajectory
            trajectory={state().trajectory}
            hasMore={state().hasMore}
            loadingMore={state().loadingMore}
            onLoadOlder={() => logs?.loadOlder(props.sessionId, DEFAULT_RECENT_RUNS)}
            now={now()}
            working={props.working}
            sessionCwd={props.cwd}
          />
        )}
      </Keyed>
    </View>
  );
}

export function WorkspaceChatPane(props: { readonly dictate?: DictateSlot | undefined }) {
  const { tabId, cwd, repo, sessionId: initialSessionId, runtime: initialRuntime } = readChatPaneParams();
  const parentActive = useActive();
  const filesFrame = useFilesFrame();
  const gitFrame = useGitFrame();
  const railFrame = useRailFrame();

  const runtimes = signal<readonly WorkspaceRuntimeOption[]>([]);
  const agents = signal<readonly WorkspaceAgentOption[]>([]);
  const sessionId = signal<string>(initialSessionId);
  const runtime = signal<string>(initialRuntime);
  const agentId = signal<string>("");
  const model = signal<string>("");
  const thoughtLevel = signal<ThoughtLevel | undefined>(undefined);
  /** The session's mode as the server reports it; before a session, the one it opens with. */
  const permissionMode = signal<SessionPermissionMode>("bypass");
  const commands = signal<readonly SessionSlashCommand[]>([]);
  const phase = signal<ChatPhase>(initialSessionId ? "starting" : "ready");
  /** The chat as the server folds it: its `history` snapshot with each event's delta placed in. */
  const chat = signal<ChatSessionProjection>(EMPTY_CHAT);
  /** What the user sent and the server has not echoed yet, shown after the chat (seq < 0). */
  const localSteps = signal<SessionEvent[]>([]);
  const steeredSeqs = signal<ReadonlySet<number>>(new Set());
  const pendingInteractions = signal<SessionInteractionRequest[]>([]);
  const pendingPermissions = signal<SessionPermissionRequest[]>([]);
  const draft = signal(loadChatDraft(draftStorageKey(initialSessionId, tabId)));
  const attachedFiles = signal<readonly ComposerFile[]>([]);
  const composerFocused = signal(false);
  const focusSeq = signal(0);
  const expandedKeys = signal<ReadonlyMap<string, boolean>>(new Map());
  const swarm = signal<SessionSwarmState | undefined>(undefined);
  const swarmOpen = signal(false);
  const viewMode = signal<"chat" | "trajectory">("chat");
  const sending = signal(false);
  /** Cards being answered, by request id: answering one leaves the others free. */
  const responding = signal<ReadonlySet<string>>(new Set());
  const errorText = signal<string | undefined>(undefined);
  const telemetryOpen = signal(false);
  const richPreview = signal<RichPreviewPayload | undefined>(undefined);
  const refreshingRuntime = signal<string | undefined>(undefined);
  const attemptedRuntimeRefresh = new Set<string>();
  const hashRefs = signal<readonly HashRefItem[]>([]);
  const repoIssues = signal<readonly Issue[]>([]);
  const issueDirectoryRevision = signal(0);
  const paneWidth = signal(0);
  const scrollRequest = signal<ChatFeedScrollRequest | undefined>(undefined);
  let scrollNonce = 0;
  let hashRefsLoadedAt = 0;
  let hashRefsLoading = false;
  let lastMissingIssueKey = "";
  const loadHashRefs = (force = false) => {
    if (!host.available() || hashRefsLoading) return;
    if (!force && Date.now() - hashRefsLoadedAt < 30_000 && untracked(hashRefs).length > 0) return;
    hashRefsLoading = true;
    void Promise.allSettled([api.issue.list({ limit: 80 }), api.note.list({})])
      .then(([issuesRes, notesRes]) => {
        const fetchedIssues = issuesRes.status === "fulfilled" ? issuesRes.value : [];
        if (issuesRes.status === "fulfilled") {
          repoIssues.set(fetchedIssues);
          const rev = coreBridge()?.issueDirectoryRevision?.();
          if (rev !== undefined) {
            issueDirectoryRevision.set(rev);
          }
        }
        hashRefs.set(buildHashRefItems(fetchedIssues, notesRes.status === "fulfilled" ? notesRes.value : []));
        hashRefsLoadedAt = Date.now();
      })
      .finally(() => {
        hashRefsLoading = false;
      });
  };
  let localSeq = 0;
  let lastSentText = "";
  /** Placeholders whose send has not returned yet, by local seq. */
  const inFlightOptimistic = new Set<number>();

  let draftTimer: ReturnType<typeof setTimeout> | undefined;
  const flushDraft = () => {
    if (draftTimer !== undefined) {
      clearTimeout(draftTimer);
      draftTimer = undefined;
    }
    saveChatDraft(draftStorageKey(untracked(sessionId), tabId), untracked(draft));
  };
  const scheduleDraftSave = (nextText: string) => {
    const key = draftStorageKey(untracked(sessionId), tabId);
    if (draftTimer !== undefined) clearTimeout(draftTimer);
    draftTimer = setTimeout(() => {
      draftTimer = undefined;
      saveChatDraft(key, nextText);
    }, 250);
  };
  cleanup(flushDraft);

  const hasDraft = computed(() => draft().trim().length > 0);
  const canSend = computed(() => !sending() && (hasDraft() || attachedFiles().length > 0));
  const currentRuntime = computed(() => runtimes().find((r) => r.id === runtime()));
  const currentAgent = computed(() => {
    const id = agentId();
    const list = agents();
    if (id) {
      const exact = list.find((a) => a.id === id);
      if (exact) return exact;
    }
    const rt = runtime();
    return list.find((a) => a.runtime === rt && a.isDefaultRuntime) ?? list.find((a) => a.runtime === rt);
  });
  const currentRuntimeLabel = computed(() => currentAgent()?.name ?? currentRuntime()?.name ?? runtime());
  const currentModels = computed(() => currentRuntime()?.models ?? []);
  const currentModelInfo = computed(() => currentModels().find((m) => m.id === model()));
  const modelTriggerLabel = computed(() => {
    const agent = currentAgent();
    const m = currentModelInfo();
    if (agent && m) {
      return `${agent.name} · ${m.label}`;
    }
    return m?.label ?? currentRuntimeLabel();
  });
  const effortOptions = computed((): readonly ThoughtLevel[] => currentModelInfo()?.effortLevels ?? []);
  const effectiveThoughtLevel = computed((): ThoughtLevel | undefined => clampThoughtLevel(currentModelInfo(), thoughtLevel()));
  const hasAttention = computed(() => pendingInteractions().length > 0 || pendingPermissions().length > 0);
  const effectivePhase = computed((): ChatPhase => (hasAttention() ? "waiting" : phase()));
  const activeProjection = computed(() => chat());
  const shownSteps = computed(() => chat().visibleSteps);
  const deniedToolSeqs = computed(() => computeDeniedToolSeqs(shownSteps()));
  const turnDurations = computed(() => computeTurnDurations(shownSteps()));
  const lastTurnDurationMs = computed(() => {
    let last: number | undefined;
    for (const ms of turnDurations().values()) last = ms;
    return last;
  });
  const mentionFiles = computed(() => {
    // Only flatten & prioritize the repo file tree when the user actually types `@` in the composer.
    if (!draft().includes("@")) return [];
    const projects = railFrame()?.projects ?? [];
    const currentProject = projects.find((p) => (cwd ? p.path === cwd : p.active)) ?? projects.find((p) => p.active);
    const git = gitFrame();
    const gitFiles = [...(git?.conflicts ?? []), ...(git?.staged ?? []), ...(git?.changes ?? [])].map((f) => f.path);
    return prioritizeMentionFiles(flattenTreeFiles(filesFrame()?.items ?? []), {
      openTabs: currentProject?.tabs,
      gitFiles,
    });
  });
  const currentBranch = computed(() => gitFrame()?.branch);
  const composerBranch = computed((): ComposerBranch | undefined => {
    const git = gitFrame();
    const name = git?.branch;
    if (git == null || name === undefined) return undefined;
    const newest = git.log?.[0];
    return {
      name,
      path: git.worktrees?.find((w) => w.current)?.path ?? (cwd || undefined),
      added: git.added,
      removed: git.removed,
      lastCommitAt: newest === undefined ? undefined : newest.time * 1000,
    };
  });
  const feedItems = computed((): readonly ChatFeedItem[] => {
    const base = chat().feedItems;
    const local = localSteps();
    if (local.length === 0) return base;
    return [
      ...base.map((item) => ({ ...item, trailing: false })),
      ...local.map((step, idx): ChatFeedItem => ({ kind: "step", key: `s:${step.seq}`, step, trailing: idx === local.length - 1 })),
    ];
  });
  const latestTodos = computed(() => {
    const todos = chat().latestTodos;
    if (!todos) return undefined;
    const steered = steeredSeqs();
    // An optimistic non-steer user message in localSteps starts a fresh turn, so clear the previous turn's checklist immediately.
    if (localSteps().some((s) => s.type === "user/message" && !steered.has(s.seq))) return undefined;
    // Once a new non-steer user message lands with a higher seq than the last checklist, hide the stale checklist until the new turn emits update_steps.
    let lastTurnUserSeq = -1;
    for (const s of chat().visibleSteps) {
      if (s.type === "user/message" && !steered.has(s.seq) && s.seq > lastTurnUserSeq) {
        lastTurnUserSeq = s.seq;
      }
    }
    return lastTurnUserSeq > todos.seq ? undefined : todos;
  });
  const telemetry = computed(() => chat().telemetry);
  const rawToolEntries = computed(() => activeProjection()?.toolEntries ?? []);
  const toolEntriesBySeq = computed((): ReadonlyMap<number, ChatToolStepProjection> => new Map(rawToolEntries().map((e) => [e.seq, e])));

  // Separate historical step mentions from composer draft mentions so typing 1 character
  // never re-scans hundreds of historical chat steps.
  const stepMentionedIssueNumbers = computed(() => extractMentionedIssueNumbers(shownSteps(), ""));
  const draftMentionedIssueNumbers = computed(() => extractMentionedIssueNumbers([], draft()));
  const mentionedIssueNumbers = computed(() => {
    const fromSteps = stepMentionedIssueNumbers();
    const fromDraft = draftMentionedIssueNumbers();
    if (fromDraft.length === 0) return fromSteps;
    if (fromSteps.length === 0) return fromDraft;
    const merged = new Set(fromSteps);
    for (const n of fromDraft) merged.add(n);
    return [...merged];
  });
  effect(() => {
    if (!host.available()) return;
    const sid = sessionId();
    const refs = mentionedIssueNumbers();
    if (!sid && refs.length === 0) return;
    const loaded = untracked(repoIssues);
    if (loaded.length === 0) {
      loadHashRefs();
      return;
    }
    const missing = refs.filter((n) => !loaded.some((issue) => issue.number === n));
    if (missing.length > 0) {
      const key = missing.join(",");
      if (key !== lastMissingIssueKey) {
        lastMissingIssueKey = key;
        loadHashRefs(true);
      }
    }
  });

  const hudSubagents = computed(() => extractHudSubagents(feedItems(), toolEntriesBySeq(), effectivePhase() === "working"));
  const hudEditedFiles = computed(() => extractHudEditedFiles(feedItems(), toolEntriesBySeq()));
  const hudIssues = computed(() => resolveHudIssues(repoIssues(), sessionId(), mentionedIssueNumbers()));
  const hudSummary = computed(() =>
    summarizeTaskHud({
      todos: latestTodos(),
      subagents: hudSubagents(),
      swarm: swarm(),
      issues: hudIssues(),
      editedFiles: hudEditedFiles(),
      pendingCount: pendingPermissions().length + pendingInteractions().length,
      working: effectivePhase() === "working",
    }),
  );
  const hudNarrow = computed(() => paneWidth() > 0 && paneWidth() < 720);

  const jumpToPending = () => {
    scrollNonce += 1;
    scrollRequest.set({ kind: "bottom", nonce: scrollNonce });
  };
  const resetSessionViewState = (clearDraftInput: boolean) => {
    const previous = untracked(sessionId);
    if (clearDraftInput) {
      clearChatDraft(draftStorageKey(previous, tabId));
      draft.set("");
      flushDraft();
      attachedFiles.set([]);
    }
    inFlightOptimistic.clear();
    lastSentText = "";
    viewMode.set("chat");
    sessionId.set("");
    chat.set(EMPTY_CHAT);
    localSteps.set([]);
    steeredSeqs.set(new Set());
    expandedKeys.set(new Map());
    pendingPermissions.set([]);
    pendingInteractions.set([]);
    commands.set([]);
    errorText.set(undefined);
    swarm.set(undefined);
    swarmOpen.set(false);
    phase.set("ready");
    if (host.available() && tabId > 0) {
      act({ type: "bind_chat_session", tab_id: tabId, session_id: "", runtime: untracked(runtime) });
    }
  };
  const focusSubagent = (seq: number) => {
    toggleExpand(`subagent:${seq}`, true);
    scrollNonce += 1;
    scrollRequest.set({ kind: "seq", seq, nonce: scrollNonce });
  };

  const toggleExpand = (key: string, next: boolean) => {
    const nextMap = new Map(untracked(expandedKeys));
    nextMap.set(key, next);
    expandedKeys.set(nextMap);
  };

  const ensureRuntimeModels = async (targetRuntimeId: string, force = false) => {
    if (!host.available() || !targetRuntimeId) return;
    const found = untracked(runtimes).find((r) => r.id === targetRuntimeId);
    if (!found || !found.available) return;
    if (!force && (found.models.length > 0 || attemptedRuntimeRefresh.has(targetRuntimeId))) return;
    if (untracked(refreshingRuntime) === targetRuntimeId) return;
    attemptedRuntimeRefresh.add(targetRuntimeId);
    refreshingRuntime.set(targetRuntimeId);
    try {
      const res = await refreshWorkspaceRuntime(targetRuntimeId);
      if (!res.ok) return;
      const updated = res.runtime;
      runtimes.set(untracked(runtimes).map((r) => (r.id === updated.id ? updated : r)));
      if (untracked(runtime) === updated.id) {
        const activeAgent = untracked(currentAgent);
        const curModel = untracked(model);
        const existing = curModel ? updated.models.find((m) => m.id === curModel) : undefined;
        if (existing) {
          thoughtLevel.set(clampThoughtLevel(existing, untracked(thoughtLevel)));
        } else {
          const agentPreferred = activeAgent?.model ? updated.models.find((m) => m.id === activeAgent.model) : undefined;
          const chosen = agentPreferred ?? preferredModelFor(updated);
          if (chosen !== undefined) {
            model.set(chosen.id);
            thoughtLevel.set(clampThoughtLevel(chosen, activeAgent?.effort ?? defaultThoughtLevelFor(chosen)));
          }
        }
      }
    } finally {
      if (untracked(refreshingRuntime) === targetRuntimeId) refreshingRuntime.set(undefined);
    }
  };

  // A failed read says why in the error line and is tried again a little later, until the engines come.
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
      errorText.set(failedText);
      runtimesFailed = failedText;
      runtimesRetry = setTimeout(() => {
        if (!paneDisposed) void loadRuntimes();
      }, RUNTIMES_RETRY_MS);
      return;
    }
    if (runtimesFailed !== undefined && untracked(errorText) === runtimesFailed) errorText.set(undefined);
    runtimesFailed = undefined;
    const list = res.ok ? res.runtimes : [];
    runtimes.set(list);
    const agentList = await fetchWorkspaceAgents(list);
    if (paneDisposed) return;
    agents.set(agentList);
    if (untracked(agentId) === "") {
      const rt = untracked(runtime);
      const matched =
        agentList.find((a) => a.runtime === rt && a.isDefaultRuntime) ?? agentList.find((a) => a.runtime === rt) ?? agentList.find((a) => a.available);
      if (matched) agentId.set(matched.id);
    }
    const active = list.find((r) => r.id === untracked(runtime));
    const activeAgent = agentList.find((a) => a.id === untracked(agentId));
    const curModel = untracked(model);
    if (curModel === "") {
      const agentPreferred = activeAgent?.model ? active?.models.find((m) => m.id === activeAgent.model) : undefined;
      const chosen = agentPreferred ?? preferredModelFor(active);
      if (chosen !== undefined) {
        model.set(chosen.id);
        thoughtLevel.set(clampThoughtLevel(chosen, activeAgent?.effort ?? defaultThoughtLevelFor(chosen)));
      }
    } else {
      const chosen = active?.models.find((m) => m.id === curModel);
      thoughtLevel.set(clampThoughtLevel(chosen, untracked(thoughtLevel)));
    }
    if (active && active.available && active.models.length === 0) {
      void ensureRuntimeModels(active.id);
    }
  };
  if (host.available()) void loadRuntimes();

  /** A placeholder's echo is the `user/message` that brings back its send key; a steer mark moves to the echo. */
  const settleEcho = (step: SessionEvent) => {
    if (step.type !== "user/message" || step.sendKey === undefined) return;
    const echo = untracked(localSteps).find((s) => s.type === "user/message" && s.sendKey === step.sendKey);
    if (echo === undefined) return;
    inFlightOptimistic.delete(echo.seq);
    localSteps.set(untracked(localSteps).filter((s) => s !== echo));
    const steered = untracked(steeredSeqs);
    if (steered.has(echo.seq)) {
      const next = new Set(steered);
      next.delete(echo.seq);
      next.add(step.seq);
      steeredSeqs.set(next);
    }
  };

  const onWatchEvent = (ev: SessionWatchEvent) => {
    switch (ev.kind) {
      case "state": {
        phase.set(phaseFromSessionTag(ev.session.phase._tag));
        if (ev.session.profile) agentId.set(ev.session.profile);
        if (ev.model !== undefined) model.set(ev.model);
        const activeModelId = ev.model ?? untracked(model);
        const info = untracked(currentModels).find((m) => m.id === activeModelId);
        const nextEffort = asThoughtLevel(ev.effort);
        if (nextEffort !== undefined) {
          thoughtLevel.set(info !== undefined ? clampThoughtLevel(info, nextEffort) : nextEffort);
        } else if (ev.effort === undefined || (info !== undefined && info.effortLevels.length === 0)) {
          thoughtLevel.set(undefined);
        }
        permissionMode.set(ev.permissionMode);
        commands.set(ev.commands ?? []);
        pendingPermissions.set(ev.pendingPermissions);
        pendingInteractions.set(ev.pendingInteractions);
        const hadSwarm = untracked(swarm) !== undefined;
        swarm.set(ev.swarm);
        if (ev.swarm === undefined) swarmOpen.set(false);
        else if (!hadSwarm) swarmOpen.set(true);
        break;
      }
      case "history": {
        chat.set(ev.projection);
        // A placeholder the history already echoes is done; one still in flight stays until its echo comes.
        for (const step of ev.projection.visibleSteps) settleEcho(step);
        localSteps.set(untracked(localSteps).filter((s) => inFlightOptimistic.has(s.seq)));
        break;
      }
      case "event": {
        const step = ev.event;
        chat.set(applyChatDelta(untracked(chat), ev.delta));
        settleEcho(step);
        switch (step.type) {
          case "run/start":
            phase.set("working");
            break;
          case "run/end":
            phase.set("ready");
            break;
          case "run/error":
            phase.set("error");
            break;
          case "interaction/request":
            if (step.interaction !== undefined) {
              const req = step.interaction;
              pendingInteractions.set([...untracked(pendingInteractions).filter((i) => i.requestId !== req.requestId), req]);
            }
            break;
          case "interaction/resolved":
            if (step.interactionResolution !== undefined) {
              const rid = step.interactionResolution.requestId;
              pendingInteractions.set(untracked(pendingInteractions).filter((i) => i.requestId !== rid));
            }
            break;
          case "permission/request":
            if (step.permission !== undefined) {
              const req = step.permission;
              pendingPermissions.set([...untracked(pendingPermissions).filter((p) => p.requestId !== req.requestId), req]);
            }
            break;
          case "permission/resolved":
            if (step.permission !== undefined) {
              const rid = step.permission.requestId;
              pendingPermissions.set(untracked(pendingPermissions).filter((p) => p.requestId !== rid));
            }
            break;
          default:
            break;
        }
        break;
      }
      case "missing": {
        resetSessionViewState(false);
        break;
      }
    }
  };

  // The watch ends when the connection drops; a new one starts with the full history, so nothing in between is lost.
  effect(() => {
    const sid = sessionId();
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

  const ensureSession = async (): Promise<string | undefined> => {
    const existing = untracked(sessionId);
    if (existing) return existing;
    phase.set("starting");
    const effort = untracked(effectiveThoughtLevel);
    const profileId = untracked(currentAgent)?.profileId;
    const res = await openWorkspaceSession({
      ...(cwd ? { cwd } : {}),
      repo,
      runtime: untracked(runtime),
      ...(profileId ? { profile: profileId } : {}),
      model: untracked(model) || undefined,
      ...(effort !== undefined ? { effort } : {}),
      permissionMode: untracked(permissionMode),
    });
    if (!res.ok) {
      phase.set("error");
      errorText.set(t("web.shell.chat.sendFailed", { why: res.reason }));
      return undefined;
    }
    const ws = res.workspace;
    if (ws.model !== undefined) model.set(ws.model);
    const activeModelId = ws.model ?? untracked(model);
    const info = untracked(currentModels).find((m) => m.id === activeModelId);
    const wsEffort = asThoughtLevel(ws.effort);
    if (wsEffort !== undefined) {
      thoughtLevel.set(info !== undefined ? clampThoughtLevel(info, wsEffort) : wsEffort);
    } else if (info !== undefined && info.effortLevels.length === 0) {
      thoughtLevel.set(undefined);
    }
    clearChatDraft(draftStorageKey("", tabId));
    sessionId.set(ws.id);
    if (host.available() && tabId > 0) {
      act({ type: "bind_chat_session", tab_id: tabId, session_id: ws.id, runtime: ws.session.runtime });
    }
    return ws.id;
  };

  /** Pasted images are kept as attachments right away; non-image files are surfaced rather than silently dropped. */
  const pasteFiles = async (files: readonly File[]) => {
    for (const file of files) {
      if (!file.type.startsWith("image/")) {
        errorText.set(t("web.shell.chat.nonImageDropped", { name: file.name || "file" }));
        continue;
      }
      const res = await keepPastedImage(file);
      if (res.ok) attachedFiles.set([...untracked(attachedFiles), res.file]);
      else errorText.set(t("web.shell.chat.pasteFailed", { why: res.reason }));
    }
  };

  const pickAttachment = async () => {
    const picked = await pickWorkspaceFile();
    if (!picked) return;
    const prev = untracked(attachedFiles);
    if (prev.some((f) => f.path === picked.path)) return;
    attachedFiles.set([...prev, picked]);
  };

  const updateDraft = (value: string) => {
    draft.set(value);
    scheduleDraftSave(value);
  };

  const send = async (overrideText?: string) => {
    const rawDraft = overrideText ?? untracked(draft);
    const text = rawDraft.trim();
    const files = overrideText !== undefined ? [] : untracked(attachedFiles);
    if ((text.length === 0 && files.length === 0) || untracked(sending)) return;
    if (text.length > 0) lastSentText = text;
    errorText.set(undefined);
    sending.set(true);
    const isSteer = untracked(effectivePhase) === "working" && untracked(currentRuntime)?.supportsSteer !== false;
    if (overrideText === undefined) {
      draft.set("");
      flushDraft();
      attachedFiles.set([]);
    }
    if (untracked(viewMode) === "trajectory") viewMode.set("chat");
    jumpToPending();
    const seq = --localSeq;
    const sendKey = newSendKey();
    const displayText = text.length > 0 ? text : `[${files.map((f) => f.name).join(", ")}]`;
    inFlightOptimistic.add(seq);
    if (isSteer) {
      const next = new Set(untracked(steeredSeqs));
      next.add(seq);
      steeredSeqs.set(next);
    }
    const kept = files.flatMap((f) => (f.attachmentId !== undefined ? [f.attachmentId] : []));
    localSteps.set([
      ...untracked(localSteps),
      { seq, revision: 1, time: Date.now(), type: "user/message", text: displayText, sendKey, ...(kept.length > 0 ? { attachments: kept } : {}) },
    ]);
    phase.set(untracked(sessionId) ? "working" : "starting");

    const rollbackOptimistic = () => {
      inFlightOptimistic.delete(seq);
      localSteps.set(untracked(localSteps).filter((s) => s.seq !== seq));
      if (isSteer) {
        const prevSteered = untracked(steeredSeqs);
        if (prevSteered.has(seq)) {
          const next = new Set(prevSteered);
          next.delete(seq);
          steeredSeqs.set(next);
        }
      }
      if (overrideText === undefined && untracked(draft) === "") {
        draft.set(rawDraft);
        flushDraft();
      }
      if (overrideText === undefined && untracked(attachedFiles).length === 0 && files.length > 0) attachedFiles.set(files);
    };

    try {
      const sid = await ensureSession();
      if (!sid) {
        rollbackOptimistic();
        return;
      }
      phase.set("working");
      const res = await sendWorkspaceMessage(
        sid,
        text,
        sendKey,
        files.filter((f) => f.attachmentId === undefined).map((f) => ({ path: f.path })),
        kept,
      );
      if (!res.ok) {
        rollbackOptimistic();
        errorText.set(t("web.shell.chat.sendFailed", { why: res.reason }));
        if (!isSteer) phase.set("error");
        return;
      }
      inFlightOptimistic.delete(seq);
    } catch (e) {
      rollbackOptimistic();
      errorText.set(t("web.shell.chat.sendFailed", { why: e instanceof Error ? e.message : String(e) }));
      if (!isSteer) phase.set("error");
    } finally {
      inFlightOptimistic.delete(seq);
      sending.set(false);
    }
  };

  const stopping = signal(false);
  const stop = async () => {
    const sid = untracked(sessionId);
    if (!sid || untracked(stopping)) return;
    stopping.set(true);
    try {
      const res = await stopWorkspaceSession(sid);
      if (!res.ok) errorText.set(t("web.shell.chat.stopFailed", { why: res.reason }));
      else phase.set("ready");
    } finally {
      stopping.set(false);
    }
  };

  const applyConfig = async (patch: { model?: string; effort?: ThoughtLevel }): Promise<boolean> => {
    const sid = untracked(sessionId);
    if (!sid) return true;
    if (untracked(currentRuntime)?.supportsConfig === false) return true;
    const res = await setWorkspaceConfig(sid, patch);
    if (!res.ok) {
      errorText.set(t("web.shell.chat.configFailed", { why: res.reason }));
      return false;
    }
    return true;
  };

  const answerInteraction = async (requestId: string, decision: InteractionAnswer) => {
    const sid = untracked(sessionId);
    if (!sid || untracked(responding).has(requestId)) return;
    responding.set(new Set([...untracked(responding), requestId]));
    try {
      const res = await respondWorkspaceInteraction(sid, requestId, decision);
      if (!res.ok) {
        errorText.set(t("web.shell.chat.respondFailed", { why: res.reason }));
      } else {
        pendingInteractions.set(untracked(pendingInteractions).filter((i) => i.requestId !== requestId));
        phase.set("working");
      }
    } finally {
      responding.set(new Set([...untracked(responding)].filter((id) => id !== requestId)));
    }
  };

  const answerPermission = async (requestId: string, decision: SessionPermissionDecision, message?: string) => {
    const sid = untracked(sessionId);
    if (!sid || untracked(responding).has(requestId)) return;
    responding.set(new Set([...untracked(responding), requestId]));
    try {
      const res = await respondWorkspacePermission(sid, requestId, decision, message);
      if (!res.ok) {
        errorText.set(t("web.shell.chat.respondFailed", { why: res.reason }));
      } else {
        pendingPermissions.set(untracked(pendingPermissions).filter((p) => p.requestId !== requestId));
      }
    } finally {
      responding.set(new Set([...untracked(responding)].filter((id) => id !== requestId)));
    }
  };

  const handleGenUiAction = (ev: { action: string; payload: string; label?: string }) => {
    const action = ev.action.trim();
    const payload = ev.payload.trim();
    if (action === "navigate" && payload.startsWith("/")) {
      act({ type: "open_route", path: payload });
      return;
    }
    if (action === "copy" && payload) {
      void Clipboard.writeText(payload).catch((err: unknown) => reportIgnored("chat.copy", err));
      return;
    }
    // The action's words go out on their own; what the user is typing stays in the composer.
    if (action !== "state_change") {
      const text = formatGenUiAction(ev);
      if (text) void send(text);
    }
  };

  const selectAgent = (nextAgentId: string) => {
    const target = agents().find((a) => a.id === nextAgentId);
    if (!target || !target.available) return;
    agentId.set(target.id);
    runtime.set(target.runtime);
    const found = runtimes().find((r) => r.id === target.runtime);
    const agentPreferred = target.model ? found?.models.find((m) => m.id === target.model) : undefined;
    const nextModel = agentPreferred ?? preferredModelFor(found);
    model.set(nextModel?.id ?? "");
    thoughtLevel.set(clampThoughtLevel(nextModel, target.effort ?? defaultThoughtLevelFor(nextModel)));
    if (host.available() && tabId > 0) {
      act({ type: "bind_chat_session", tab_id: tabId, session_id: untracked(sessionId), runtime: target.runtime });
    }
    if (found && found.available && found.models.length === 0) {
      void ensureRuntimeModels(target.runtime);
    }
  };

  const selectRuntime = (nextRt: string) => {
    const matched = agents().find((a) => a.runtime === nextRt && a.isDefaultRuntime) ?? agents().find((a) => a.runtime === nextRt);
    if (matched) agentId.set(matched.id);
    runtime.set(nextRt);
    const found = runtimes().find((r) => r.id === nextRt);
    const nextModel = preferredModelFor(found);
    model.set(nextModel?.id ?? "");
    thoughtLevel.set(defaultThoughtLevelFor(nextModel));
    if (host.available() && tabId > 0) {
      act({ type: "bind_chat_session", tab_id: tabId, session_id: untracked(sessionId), runtime: nextRt });
    }
    if (found && found.available && found.models.length === 0) {
      void ensureRuntimeModels(nextRt);
    }
  };

  const selectModel = (nextModel: string) => {
    const prevModel = untracked(model);
    const prevEffort = untracked(thoughtLevel);
    model.set(nextModel);
    const info = currentModels().find((m) => m.id === nextModel);
    thoughtLevel.set(defaultThoughtLevelFor(info));
    void applyConfig({ model: nextModel }).then((ok) => {
      if (!ok) {
        model.set(prevModel);
        thoughtLevel.set(prevEffort);
      }
    });
  };

  const selectEffort = (next: ThoughtLevel) => {
    const prevEffort = untracked(thoughtLevel);
    thoughtLevel.set(next);
    void applyConfig({ effort: next }).then((ok) => {
      if (!ok) thoughtLevel.set(prevEffort);
    });
  };

  /** Before a session the mode is what it opens with; after, the server's word (a refusal leaves it as it was). */
  const selectPermissionMode = async (next: SessionPermissionMode) => {
    const sid = untracked(sessionId);
    if (!sid) {
      permissionMode.set(next);
      return;
    }
    const res = await setWorkspaceConfig(sid, { permissionMode: next });
    if (res.ok) permissionMode.set(res.workspace.permissionMode);
    else errorText.set(t("web.shell.chat.modeFailed", { why: res.reason }));
  };

  const lastUserMessageText = (): string | undefined => {
    const steps = untracked(shownSteps);
    for (let i = steps.length - 1; i >= 0; i -= 1) {
      const step = steps[i];
      if (step?.type === "user/message" && step.text.trim().length > 0) return step.text;
    }
    return lastSentText || undefined;
  };

  const recallLastMessage = () => {
    const prev = lastUserMessageText();
    if (!prev) return;
    updateDraft(prev);
    focusSeq.set(untracked(focusSeq) + 1);
  };

  const retryMessage = (step: SessionEvent) => {
    if (step.type === "user/message") {
      if (step.text.trim().length > 0) void send(step.text);
      return;
    }
    const steps = untracked(shownSteps);
    const idx = steps.findIndex((s) => s.seq === step.seq);
    const upper = idx >= 0 ? idx : steps.length;
    for (let i = upper - 1; i >= 0; i -= 1) {
      const prev = steps[i];
      if (prev?.type === "user/message" && prev.text.trim().length > 0) {
        void send(prev.text);
        return;
      }
    }
  };

  const editMessage = (step: SessionEvent) => {
    updateDraft(step.text);
    focusSeq.set(untracked(focusSeq) + 1);
  };

  const retryError = () => {
    errorText.set(undefined);
    const prev = lastUserMessageText();
    if (prev) void send(prev);
  };

  const confirmClearOpen = signal(false);

  /** A fresh conversation in this tab: the old session stays in history, the tab binds to none until the next send. */
  const startOver = () => {
    const previous = untracked(sessionId);
    if (previous) void closeWorkspaceSession(previous);
    resetSessionViewState(true);
  };

  const requestStartOver = () => {
    if (untracked(effectivePhase) === "working" || untracked(pendingPermissions).length > 0 || untracked(pendingInteractions).length > 0) {
      confirmClearOpen.set(true);
      return;
    }
    startOver();
  };

  const runSlash = async (action: SlashAction) => {
    errorText.set(undefined);
    switch (action) {
      case "compact": {
        const sid = untracked(sessionId);
        if (!sid) return;
        const res = await compactWorkspaceSession(sid);
        if (!res.ok) errorText.set(t("web.shell.chat.compactFailed", { why: res.reason }));
        return;
      }
      case "clear":
        requestStartOver();
        return;
      case "plan":
        await selectPermissionMode("plan");
        return;
      case "model":
        return;
    }
  };

  useVdpNode({ testId: "workspace-chat-pane", role: "region" });

  return (
    <View testID="workspace-chat-pane" class="min-h-0 flex-1 bg-page">
      <PaneLayer active={swarmOpen() && swarm() !== undefined} name="swarm" onClose={() => swarmOpen.set(false)} />
      <If when={swarmOpen() && swarm() !== undefined}>
        <SwarmPanel sessionId={sessionId()} swarm={swarm()!} onClose={() => swarmOpen.set(false)} />
      </If>

      <If when={sessionId().length > 0}>
        <View class="shrink-0 flex-row items-center justify-end border-b border-line/60 bg-page px-3 py-1">
          <View testID="chat-view-tabs" class="flex-row items-center gap-0.5 rounded-lg border border-line bg-side p-0.5">
            <View
              role="button"
              testID="chat-view-tab-chat"
              accessibilityState={{ selected: viewMode() === "chat" }}
              onPress={() => viewMode.set("chat")}
              class={`h-6 flex-row items-center gap-1 rounded-md px-2 focus-visible:outline-2 focus-visible:outline-focus ${
                viewMode() === "chat" ? "bg-page shadow-raise" : "hover:bg-hover"
              }`}
            >
              <Icon name="chat" size={11} tone={viewMode() === "chat" ? "ink" : "muted"} />
              <Text class={`text-2xs ${viewMode() === "chat" ? "font-medium text-ink" : "text-muted"}`}>{t("web.channel.tab.chat")}</Text>
              <If when={viewMode() === "trajectory" && hasAttention()}>
                <View testID="chat-view-tab-attention" class="size-1.5 rounded-full bg-wheat" />
              </If>
            </View>
            <View
              role="button"
              testID="chat-view-tab-trajectory"
              accessibilityState={{ selected: viewMode() === "trajectory" }}
              onPress={() => viewMode.set("trajectory")}
              class={`h-6 flex-row items-center gap-1 rounded-md px-2 focus-visible:outline-2 focus-visible:outline-focus ${
                viewMode() === "trajectory" ? "bg-page shadow-raise" : "hover:bg-hover"
              }`}
            >
              <Icon name="log" size={11} tone={viewMode() === "trajectory" ? "ink" : "muted"} />
              <Text class={`text-2xs ${viewMode() === "trajectory" ? "font-medium text-ink" : "text-muted"}`}>{t("web.devtools.tabs.trajectory")}</Text>
            </View>
            <View class="mx-0.5 h-3.5 w-px bg-line" />
            <If when={cwd.length > 0}>
              <ShellIconButton
                compact
                testID="chat-open-companion-terminal"
                icon="terminal"
                size={11}
                label={t("web.shell.sidebar.newTerminalHere")}
                onPress={() => act({ type: "new_terminal_at", path: cwd })}
              />
            </If>
            <ShellIconButton
              compact
              testID="chat-open-full-trajectory"
              icon="open"
              size={11}
              label={t("web.issue.detail.openTrajectory")}
              onPress={() => act({ type: "open_route", path: `/runs?session=${sessionId()}` })}
            />
          </View>
        </View>
      </If>

      <View
        class="relative min-h-0 flex-1"
        onLayout={(e) => {
          const w = Math.round(e.bounds.size.width);
          if (w > 0 && w !== untracked(paneWidth)) paneWidth.set(w);
        }}
      >
        <ActivityContext.Provider value={() => parentActive() && !(viewMode() === "trajectory" && sessionId().length > 0)}>
          <View class={viewMode() === "trajectory" && sessionId().length > 0 ? "hidden" : "relative min-h-0 flex-1"}>
            <ChatFeed
              shownStepsCount={shownSteps().length}
              feedItems={feedItems()}
              steeredSeqs={steeredSeqs()}
              effectivePhase={effectivePhase()}
              toolEntriesBySeq={toolEntriesBySeq()}
              deniedToolSeqs={deniedToolSeqs()}
              turnDurations={turnDurations()}
              expandedKeys={expandedKeys()}
              onToggleExpand={toggleExpand}
              pendingPermissions={pendingPermissions()}
              pendingInteractions={pendingInteractions()}
              responding={responding()}
              scrollRequest={scrollRequest()}
              issueRevision={issueDirectoryRevision()}
              repo={repo}
              cwd={cwd || undefined}
              branch={currentBranch()}
              runtimeLabel={currentRuntimeLabel()}
              runtimeAvailable={currentRuntime()?.available}
              onPickExample={(text) => {
                updateDraft(text);
                focusSeq.set(untracked(focusSeq) + 1);
              }}
              onRetryMessage={retryMessage}
              onEditMessage={editMessage}
              onRetryError={retryError}
              onDiagramPress={(ev) => richPreview.set({ kind: "mermaid", source: ev.source })}
              onGenUiAction={handleGenUiAction}
              onRespondPermission={(requestId, decision, message) => void answerPermission(requestId, decision, message)}
              onRespondInteraction={(requestId, decision) => void answerInteraction(requestId, decision)}
            />
            <FloatingTaskHud
              sessionId={sessionId()}
              layerActive={!(viewMode() === "trajectory" && sessionId().length > 0) && !swarmOpen()}
              summary={hudSummary()}
              todos={latestTodos()}
              subagents={hudSubagents()}
              swarm={swarm()}
              issues={hudIssues()}
              editedFiles={hudEditedFiles()}
              telemetry={telemetry()}
              working={effectivePhase() === "working"}
              narrow={hudNarrow()}
              onJumpToPending={jumpToPending}
              onFocusSubagent={focusSubagent}
              onOpenSwarm={() => swarmOpen.set(true)}
              onCompact={sessionId() ? () => void runSlash("compact") : undefined}
            />
          </View>
        </ActivityContext.Provider>
        <If when={viewMode() === "trajectory" && sessionId().length > 0}>
          <WorkspaceSessionTrajectory sessionId={sessionId()} working={effectivePhase() === "working"} cwd={cwd || undefined} />
        </If>
      </View>

      <ChatComposer
        dictate={props.dictate}
        errorText={errorText()}
        onClearError={() => errorText.set(undefined)}
        onRetryError={retryError}
        effectivePhase={effectivePhase()}
        sending={sending()}
        composerFocused={composerFocused()}
        focusSeq={focusSeq()}
        onComposerFocusChange={(focused) => composerFocused.set(focused)}
        attachedFiles={attachedFiles()}
        onRemoveAttachment={(path) => attachedFiles.set(attachedFiles().filter((item) => item.path !== path))}
        onPickAttachment={() => void pickAttachment()}
        onPasteFiles={(files) => void pasteFiles(files)}
        draft={draft()}
        onDraftChange={updateDraft}
        canSend={canSend()}
        onSend={() => void send()}
        onStop={() => void stop()}
        onRecallLastMessage={recallLastMessage}
        mentionFiles={mentionFiles()}
        hashRefs={hashRefs()}
        onHashOpen={loadHashRefs}
        sessionId={sessionId()}
        runtime={runtime()}
        runtimes={runtimes()}
        agents={agents()}
        currentAgent={currentAgent()}
        currentRuntime={currentRuntime()}
        currentRuntimeLabel={currentRuntimeLabel()}
        supportsSteer={currentRuntime()?.supportsSteer !== false}
        model={model()}
        currentModels={currentModels()}
        modelsLoading={refreshingRuntime() === runtime()}
        modelTriggerLabel={modelTriggerLabel()}
        effortOptions={effortOptions()}
        effectiveThoughtLevel={effectiveThoughtLevel()}
        onSelectAgent={selectAgent}
        onSelectRuntime={selectRuntime}
        onSelectModel={selectModel}
        onSelectEffort={selectEffort}
        onRefreshModels={() => void ensureRuntimeModels(untracked(runtime), true)}
        swarm={swarm()}
        swarmOpen={swarmOpen()}
        onToggleSwarm={() => swarmOpen.set(!swarmOpen())}
        telemetry={telemetry()}
        lastTurnDurationMs={lastTurnDurationMs()}
        branch={composerBranch()}
        telemetryOpen={telemetryOpen()}
        onTelemetryOpenChange={(open) => telemetryOpen.set(open)}
        permissionMode={permissionMode()}
        onSelectPermissionMode={(mode) => void selectPermissionMode(mode)}
        commands={commands()}
        onSlashAction={(action) => void runSlash(action)}
      />

      <RichPreviewModal payload={richPreview()} onClose={() => richPreview.set(undefined)} />
      <ConfirmDialog
        open={confirmClearOpen()}
        onClose={() => confirmClearOpen.set(false)}
        question={t("web.shell.repoDetail.newChat")}
        confirm={t("web.shell.repoDetail.newChat")}
        testid="chat-clear-confirm"
        onConfirm={startOver}
      />
    </View>
  );
}
