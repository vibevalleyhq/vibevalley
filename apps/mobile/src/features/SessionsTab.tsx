import { computed, effect, List, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import { PHASE_TONES, type PhaseTone, type PhaseView, type SessionEvent, type SessionPermissionDecision, type SessionView } from "@vibevalley/protocol";

import type { IconName } from "../../design/icons";
import { Icon } from "../design/Icon";
import type { MobileLayout } from "../design/layout";
import { EmptyPanel, MarkdownText, PillButton, SearchInput, SectionCard, SplitPane, StatusTag, TopBar, type TagTone } from "../design/ui";
import { createAction } from "../infra/action";
import { errorMessage, hapticImpact, hapticNotification, hapticSelection, type RemoteSession } from "../infra/session";
import { CopyPillButton, createDraftMap, InteractionRequestCard, MobileComposerBar, PermissionRequestCard } from "./shared";

interface OptimisticSessionEvent {
  readonly sessionId: string;
  readonly knownSeqs: ReadonlySet<number>;
  readonly event: SessionEvent;
}

const PHASE_TAG_TONE: Readonly<Record<PhaseTone, TagTone>> = {
  water: "info",
  leaf: "ok",
  berry: "bad",
  wheat: "wait",
  muted: "neutral",
};

const phaseTone = (phase: PhaseView): TagTone => PHASE_TAG_TONE[PHASE_TONES[phase._tag]];

function eventIcon(type: SessionEvent["type"]): IconName {
  switch (type) {
    case "tool/call":
    case "tool/result":
      return "terminal";
    case "assistant/thinking":
      return "idea";
    case "assistant/message":
    case "user/message":
      return "chat";
    case "permission/request":
    case "permission/resolved":
      return "lock";
    case "interaction/request":
    case "interaction/resolved":
      return "reply";
    case "run/error":
      return "warn";
    case "run/start":
    case "run/end":
    case "memory/recalled":
    case "llm/retry":
    case "llm/usage":
    case "context/compacted":
      return "bolt";
    case "hook/notice":
      return "warn";
  }
}

function phaseSubtitle(session: SessionView): string {
  if (session.phase._tag === "working") {
    return session.phase.doing.label || session.phase.doing.actionText || session.brief;
  }
  return session.brief || session.runtime;
}

function isMarkdownEvent(type: SessionEvent["type"]): boolean {
  return type === "assistant/message" || type === "assistant/thinking" || type === "user/message";
}

export function SessionsTab(props: {
  readonly session: RemoteSession;
  readonly layout: () => MobileLayout;
  readonly selectedSessionId: () => string | undefined;
  readonly onSelectSession: (id: string | undefined) => void;
}) {
  const { drafts: promptDrafts, setDraft: setPromptDraft } = createDraftMap();
  const searchQuery = signal("");
  const busyAction = signal<string | undefined>(undefined);
  const { drafts: interactionDrafts, setDraft: setInteractionDraft } = createDraftMap();
  const actionError = signal<string | undefined>(undefined);
  const sayError = (msg: string) => {
    actionError.set(msg);
    hapticNotification("error");
  };
  const sendAct = createAction({ isOffline: () => props.session.connectionState() !== "connected", onError: sayError });
  const stopAct = createAction({ isOffline: () => props.session.connectionState() !== "connected", onError: sayError });
  const sending = sendAct.pending;
  const stopping = stopAct.pending;
  const pendingEvents = signal<readonly OptimisticSessionEvent[]>([]);
  // Keyed by `${sessionId}:${seq}` so confirming seq N in one session never suppresses deduplication in another.
  const confirmedSeqKeys = new Set<string>();
  let localEventSeq = 0;

  const isDual = computed(() => props.layout().mode === "dual_pane");

  const sessionList = computed(() => props.session.sessions()?.sessions ?? []);
  const expandedOutputs = signal<ReadonlySet<number>>(new Set());
  const filteredSessions = computed(() => {
    const q = searchQuery().trim().toLowerCase();
    const list = sessionList();
    const matched =
      q === ""
        ? list
        : list.filter((s) => {
            const hay = [s.id, s.name, s.runtime, s.brief, s.phaseText, props.session.machineLabel(s.machine) ?? ""].join(" ").toLowerCase();
            return hay.includes(q);
          });
    // Pin sessions needing attention (failed) or actively working to the top for fast mobile triage.
    const rank = (s: SessionView) => (s.phase._tag === "failed" ? 0 : s.phase._tag === "working" ? 1 : 2);
    return matched.toSorted((a, b) => rank(a) - rank(b));
  });
  const hasSearchQuery = computed(() => searchQuery().trim() !== "");
  const clearSearch = () => {
    hapticSelection();
    searchQuery.set("");
  };
  const selectedView = computed(() => {
    const id = props.selectedSessionId();
    if (id === undefined) return undefined;
    return sessionList().find((s) => s.id === id);
  });

  effect(() => {
    if (!isDual()) return;
    const list = sessionList();
    const current = props.selectedSessionId();
    if (list.length > 0 && (current === undefined || !list.some((s) => s.id === current))) {
      const preferred = list.find((s) => s.phase._tag === "working") ?? list[0];
      props.onSelectSession(preferred?.id);
    }
  });

  effect(() => {
    const id = props.selectedSessionId();
    actionError.set(undefined);
    if (id === undefined) return;
    return props.session.ensureSessionWatch(id);
  });

  const watchState = computed(() => {
    const id = props.selectedSessionId();
    return id !== undefined ? props.session.sessionWatchState(id) : undefined;
  });

  const isWorking = computed(() => {
    const livePhase = watchState()?.session?.phase._tag;
    if (livePhase !== undefined) return livePhase === "working";
    return selectedView()?.phase._tag === "working";
  });

  const pendingPermissions = computed(() => watchState()?.pendingPermissions ?? []);
  const pendingInteractions = computed(() => watchState()?.pendingInteractions ?? []);

  effect(() => {
    const id = props.selectedSessionId();
    const canonical = watchState()?.chat.visibleSteps ?? [];
    if (id === undefined || canonical.length === 0) return;
    const currentPending = untracked(pendingEvents);
    if (!currentPending.some((item) => item.sessionId === id)) return;
    const consumedSeqs = new Set<number>();
    const next = currentPending.filter((item) => {
      if (item.sessionId !== id) return true;
      const match = canonical.find(
        (ev) =>
          !confirmedSeqKeys.has(`${id}:${ev.seq}`) &&
          !consumedSeqs.has(ev.seq) &&
          !item.knownSeqs.has(ev.seq) &&
          ev.type === "user/message" &&
          ev.text === item.event.text,
      );
      if (match) {
        consumedSeqs.add(match.seq);
        confirmedSeqKeys.add(`${id}:${match.seq}`);
        return false;
      }
      return true;
    });
    if (next.length !== currentPending.length) {
      pendingEvents.set(next);
    }
  });

  const displayedEvents = computed((): readonly SessionEvent[] => {
    const id = props.selectedSessionId();
    const canonical = watchState()?.chat.visibleSteps ?? [];
    if (id === undefined) return canonical;
    const pendingForSession = pendingEvents().filter((item) => item.sessionId === id);
    if (pendingForSession.length === 0) return canonical;

    const consumedSeqs = new Set<number>();
    const remaining: SessionEvent[] = [];
    for (const opt of pendingForSession) {
      const match = canonical.find(
        (ev) =>
          !confirmedSeqKeys.has(`${id}:${ev.seq}`) &&
          !consumedSeqs.has(ev.seq) &&
          !opt.knownSeqs.has(ev.seq) &&
          ev.type === "user/message" &&
          ev.text === opt.event.text,
      );
      if (match) {
        consumedSeqs.add(match.seq);
      } else {
        remaining.push(opt.event);
      }
    }
    if (remaining.length === 0) return canonical;
    return [...canonical, ...remaining];
  });

  const currentPromptDraft = computed(() => {
    const id = props.selectedSessionId();
    return id !== undefined ? (promptDrafts()[id] ?? "") : "";
  });
  const hasPromptDraft = computed(() => currentPromptDraft().trim() !== "");
  const canSend = computed(() => props.selectedSessionId() !== undefined && !sending() && hasPromptDraft());
  const detailTitle = computed(() => selectedView()?.name ?? watchState()?.session?.name ?? props.selectedSessionId() ?? "");
  const detailSubtitle = computed(() => selectedView()?.runtime ?? watchState()?.session?.runtime);
  const detailMachine = computed(() => props.session.machineLabel(selectedView()?.machine ?? watchState()?.session?.machine));

  const sendPrompt = async () => {
    const id = untracked(props.selectedSessionId);
    const text = (id !== undefined ? (untracked(promptDrafts)[id] ?? "") : "").trim();
    if (id === undefined || text === "" || untracked(sending)) return;

    const canonical = untracked(watchState)?.chat.visibleSteps ?? [];
    const knownSeqs = new Set(canonical.map((ev) => ev.seq));
    const seq = --localEventSeq;
    const optEvent: SessionEvent = {
      seq,
      revision: 1,
      time: Date.now(),
      type: "user/message",
      text,
    };

    setPromptDraft(id, "");
    actionError.set(undefined);
    pendingEvents.update((prev) => [...prev, { sessionId: id, knownSeqs, event: optEvent }]);

    const ok = await sendAct.run(async (abortSignal) => {
      await props.session.api.session.send({ id, text }, { signal: abortSignal });
      return true;
    });
    if (ok === true) {
      hapticImpact("light");
    } else {
      pendingEvents.update((prev) => prev.filter((item) => item.event.seq !== seq));
      if ((untracked(promptDrafts)[id] ?? "") === "") setPromptDraft(id, text);
    }
  };

  const stopSession = async () => {
    const id = untracked(props.selectedSessionId);
    if (id === undefined || untracked(stopping)) return;
    actionError.set(undefined);
    await stopAct.run(async (abortSignal) => {
      await props.session.api.session.stop({ id }, { signal: abortSignal });
      hapticNotification("warning");
    });
  };

  const respondPermission = async (requestId: string, decision: SessionPermissionDecision) => {
    const id = untracked(props.selectedSessionId);
    if (id === undefined || untracked(busyAction) === requestId) return;
    busyAction.set(requestId);
    actionError.set(undefined);
    try {
      await props.session.respondPermission({ id, requestId, decision });
      hapticNotification(decision === "deny" ? "warning" : "success");
    } catch (err: unknown) {
      if (untracked(props.selectedSessionId) === id) actionError.set(errorMessage(err));
      hapticNotification("error");
    } finally {
      if (untracked(busyAction) === requestId) busyAction.set(undefined);
    }
  };

  const respondInteraction = async (
    requestId: string,
    payload: { readonly optionId?: string; readonly optionIds?: readonly string[]; readonly text?: string },
  ) => {
    const id = untracked(props.selectedSessionId);
    if (id === undefined || untracked(busyAction) === requestId) return;
    busyAction.set(requestId);
    actionError.set(undefined);
    try {
      await props.session.respondInteraction({
        id,
        requestId,
        ...(payload.optionId !== undefined ? { optionId: payload.optionId } : {}),
        ...(payload.optionIds !== undefined ? { optionIds: [...payload.optionIds] } : {}),
        ...(payload.text !== undefined ? { text: payload.text } : {}),
      });
      setInteractionDraft(requestId, "");
      hapticImpact("light");
    } catch (err: unknown) {
      if (untracked(props.selectedSessionId) === id) actionError.set(errorMessage(err));
      hapticNotification("error");
    } finally {
      if (untracked(busyAction) === requestId) busyAction.set(undefined);
    }
  };

  const renderMaster = () => (
    <If when={sessionList().length > 0} else={<EmptyPanel testID="sessions-empty" icon="terminal" message={t("web.remote.session.empty")} />}>
      <View class="min-h-0 flex-1">
        <View class="border-b border-line bg-side px-3.5 py-2.5">
          <SearchInput
            testID="session-search-input"
            clearTestID="session-search-clear"
            value={searchQuery()}
            onInput={(v) => searchQuery.set(v)}
            placeholder={t("web.session.hub.searchHint")}
            clearLabel={t("web.session.hub.clear")}
          />
        </View>
        <If
          when={filteredSessions().length > 0}
          else={
            <EmptyPanel
              testID="sessions-empty"
              icon="search"
              message={t("web.session.hub.emptyFiltered")}
              actionLabel={hasSearchQuery() ? t("web.session.hub.clearFilter") : undefined}
              actionIcon="refresh"
              actionTestID="sessions-clear-filters"
              onAction={clearSearch}
            />
          }
        >
          <List
            testID="sessions-list"
            each={filteredSessions()}
            keyExtractor={(s) => s.id}
            estimatedItemSize={88}
            class="min-h-0 flex-1"
            contentClass="gap-2.5 p-3.5"
          >
            {(s) => {
              const active = computed(() => isDual() && props.selectedSessionId() === s().id);
              return (
                <SectionCard
                  testID={`session-row-${s().id}`}
                  onPress={() => {
                    hapticImpact("light");
                    props.onSelectSession(s().id);
                  }}
                  class={`gap-2 ${active() ? "border-focus bg-selected" : ""}`}
                >
                  <View class="flex-row items-center justify-between gap-2">
                    <Text class="min-w-0 flex-1 truncate text-sm font-semibold text-ink">{s().name}</Text>
                    <StatusTag label={s().phaseText || s().phase._tag} tone={phaseTone(s().phase)} dot />
                  </View>
                  <Text class="truncate text-xs text-muted">{phaseSubtitle(s())}</Text>
                  <View class="flex-row flex-wrap items-center gap-2">
                    <View class="flex-row items-center gap-1.5">
                      <Icon name="runtimes" size={12} tone="faint" />
                      <Text class="font-mono text-2xs text-faint">{s().runtime}</Text>
                    </View>
                    <If when={props.session.machineLabel(s().machine)}>
                      {(label) => <StatusTag testID={`session-machine-${s().id}`} label={label()} icon="devices" tone="neutral" />}
                    </If>
                  </View>
                </SectionCard>
              );
            }}
          </List>
        </If>
      </View>
    </If>
  );

  const renderTrajectoryHeader = () => (
    <View class="gap-3 pb-1">
      <If when={detailMachine()}>
        {(label) => (
          <View class="flex-row items-center gap-2">
            <StatusTag testID="session-detail-machine" label={label()} icon="devices" tone="info" />
          </View>
        )}
      </If>

      <Each of={pendingPermissions()} key={(req) => req.requestId}>
        {(req) => (
          <PermissionRequestCard
            testIDPrefix="session"
            title={req().tool}
            titleClass="text-xs font-semibold text-warn-ink"
            request={req()}
            showInput
            busy={busyAction() === req().requestId}
            onRespond={(decision) => {
              void respondPermission(req().requestId, decision);
            }}
          />
        )}
      </Each>

      <Each of={pendingInteractions()} key={(req) => req.requestId}>
        {(req) => (
          <InteractionRequestCard
            testIDPrefix="session"
            inputTestID={`session-interaction-input-${req().requestId}`}
            submitTestID={`session-interaction-send-${req().requestId}`}
            request={req()}
            draft={interactionDrafts()[req().requestId] ?? ""}
            busy={busyAction() === req().requestId}
            onDraft={(v) => setInteractionDraft(req().requestId, v)}
            onRespond={(payload) => {
              void respondInteraction(req().requestId, payload);
            }}
          />
        )}
      </Each>

      <Text class="text-xs font-semibold tracking-wide text-muted">{t("web.remote.session.events")}</Text>
    </View>
  );

  const renderDetail = () => (
    <View testID="session-detail" class="min-h-0 flex-1">
      <TopBar
        testID="session-detail-bar"
        backTestID="session-back"
        title={detailTitle()}
        subtitle={detailSubtitle()}
        onBack={isDual() ? undefined : () => props.onSelectSession(undefined)}
        right={
          <View class="flex-row items-center gap-1.5">
            <CopyPillButton testID="session-copy-id" copyKey={props.selectedSessionId()} text={props.selectedSessionId()} label={t("web.base.rich.copy")} />
            <If when={isWorking()}>
              <PillButton
                testID="session-stop-button"
                tone="danger"
                size="sm"
                icon="stop"
                label={t("web.remote.session.stop")}
                disabled={stopping()}
                onPress={() => {
                  void stopSession();
                }}
              />
            </If>
          </View>
        }
      />

      <If when={actionError()}>
        {(msg) => (
          <View testID="session-error" class="mx-4 mt-2 rounded-lg border border-berry bg-bad-soft px-3 py-2">
            <Text class="text-xs font-medium text-berry">{msg()}</Text>
          </View>
        )}
      </If>

      <List
        testID="session-events-list"
        each={displayedEvents()}
        keyExtractor={(ev) => String(ev.seq)}
        estimatedItemSize={96}
        maintainVisibleContentPosition={{ autoscrollToBottomThreshold: 64 }}
        keyboardDismissMode="on-drag"
        class="min-h-0 flex-1"
        contentClass="gap-2.5 p-4"
        header={renderTrajectoryHeader()}
        empty={<EmptyPanel testID="session-events-empty" icon="log" message={t("web.remote.session.empty")} />}
      >
        {(ev) => {
          const eventTitle = () => {
            const e = ev();
            if (e.type === "tool/call") return e.tool ?? e.actionText ?? e.type;
            if ("tool" in e && e.tool) return e.tool;
            return e.type;
          };
          const eventOutput = () => {
            const e = ev();
            return "output" in e ? e.output : undefined;
          };
          const isError = () => {
            const e = ev();
            return e.type === "run/error" || (e.type === "tool/call" && e.ok === false);
          };
          const isToolSettled = () => {
            const e = ev();
            return e.type === "tool/call" && e.ok !== undefined;
          };
          const timeText = () => {
            const ts = ev().time;
            if (!Number.isFinite(ts) || ts <= 0) return "";
            const d = new Date(ts);
            return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}:${String(d.getSeconds()).padStart(2, "0")}`;
          };
          const toggleOutput = () => {
            const seq = ev().seq;
            const next = new Set(expandedOutputs());
            if (next.has(seq)) next.delete(seq);
            else next.add(seq);
            expandedOutputs.set(next);
          };
          return (
            <SectionCard testID={`session-event-${String(ev().seq)}`} class={`gap-1.5 ${isError() ? "border-berry bg-bad-soft/30" : ""}`}>
              <View class="flex-row items-center gap-2">
                <Icon name={eventIcon(ev().type)} size={14} tone={isError() ? "berry" : "muted"} />
                <Text class={`min-w-0 flex-1 truncate font-mono text-xs font-medium ${isError() ? "text-berry" : "text-muted"}`}>{eventTitle()}</Text>
                <If when={isToolSettled()}>
                  <StatusTag label={isError() ? "ERR" : "OK"} tone={isError() ? "bad" : "ok"} />
                </If>
                <If when={timeText().length > 0}>
                  <Text class="font-mono text-2xs text-faint tabular-nums">{timeText()}</Text>
                </If>
                <Text class="font-mono text-2xs text-faint">#{String(ev().seq)}</Text>
              </View>
              <If when={ev().text}>
                {(text) => (
                  <If when={isMarkdownEvent(ev().type)} else={<Text class={`text-sm ${isError() ? "text-berry" : "text-ink"}`}>{text()}</Text>}>
                    <MarkdownText testID={`session-event-md-${String(ev().seq)}`} text={text()} size="sm" />
                  </If>
                )}
              </If>
              <If when={eventOutput()}>
                {(output) => {
                  const long = () => output().length > 400;
                  const open = () => expandedOutputs().has(ev().seq);
                  return (
                    <View class="gap-1 rounded-md bg-code-bg px-2.5 py-2">
                      <Text class="font-mono text-xs text-code-ink">{long() && !open() ? `${output().slice(0, 400)}…` : output()}</Text>
                      <If when={long()}>
                        <View role="button" testID={`session-event-toggle-${String(ev().seq)}`} onPress={toggleOutput} class="self-start">
                          <Text class="text-2xs font-medium text-accent">
                            {open() ? t("web.session.trajectory.collapseAll") : t("web.session.trajectory.expandAll")}
                          </Text>
                        </View>
                      </If>
                    </View>
                  );
                }}
              </If>
            </SectionCard>
          );
        }}
      </List>

      <MobileComposerBar
        inputTestID="session-prompt-input"
        sendTestID="session-prompt-send"
        placeholder={t("web.remote.session.promptPlaceholder")}
        sendLabel={t("web.remote.session.send")}
        value={currentPromptDraft()}
        canSend={canSend()}
        onInput={(v) => {
          const id = props.selectedSessionId();
          if (id !== undefined) setPromptDraft(id, v);
        }}
        onSend={() => {
          void sendPrompt();
        }}
      />
    </View>
  );

  return (
    <SplitPane
      testID="sessions-tab"
      layout={props.layout}
      hasSelection={() => props.selectedSessionId() !== undefined}
      master={renderMaster}
      detail={renderDetail}
      emptyDetail={() => <EmptyPanel testID="session-detail-empty" icon="terminal" message={t("web.remote.session.empty")} />}
    />
  );
}
