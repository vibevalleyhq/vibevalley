import { cleanup, computed, effect, List, signal, Text, untracked, View, type ListRef } from "nsh";

import { t } from "@vibevalley/i18n";
import type { ChatFeedItem, ChatToolStepProjection } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { Icon } from "../../design/Icon";
import { Dot } from "../../design/Tag";
import { toast } from "../../design/toasts";
import { mix } from "../../design/tone";
import { api, reasonOf } from "../../infra/api";
import { variant } from "../../infra/base/dom";
import { useInterval } from "../../infra/base/timer";
import { act } from "../../infra/bridge";
import { defaultOf } from "../../infra/channelMeta";
import { useCollabSlice } from "../../infra/frame";
import {
  formatHumanDuration,
  formatTokens,
  formatUsd,
  type ChatPhase,
  type InteractionAnswer,
  type SessionEvent,
  type SessionInteractionRequest,
  type SessionPermissionDecision,
  type SessionPermissionRequest,
} from "../chatSession";
import { ShellIconButton } from "../chrome";
import { ActivityGroup, MemoryRecalledRow, SubagentGroup, ThinkingBlock, ToolCallCard } from "./ActivityWidgets";
import { AttachmentThumbs } from "./AttachmentThumbs";
import { classifyChatError, errorCategoryLabel, extractDraftParts, formatMessageTime, parseRetryAfterSeconds, partitionBatchPermissions } from "./chatHelpers";
import { ChatMarkdown, LiveDurationPill, ShimmerText, WorkingSpinner } from "./ChatPrimitives";
import { PlanCard } from "./PlanCard";
import { InteractionCard, PermissionCard } from "./PromptCards";
import { skillIconFor } from "./slash";
import { CopyTextButton } from "./ToolPreviews";

const AWAY_THRESHOLD_PX = 48;

function UserMessageParts(props: { readonly text: string; readonly cwd?: string | undefined }) {
  const parts = computed(() => extractDraftParts(props.text));
  const resolvePath = (raw: string) => {
    if (raw.startsWith("/") || !props.cwd) return raw;
    return `${props.cwd.replace(/\/+$/u, "")}/${raw}`;
  };
  return (
    <If when={parts().length > 0}>
      <View testID="chat-user-parts" class="flex-row flex-wrap items-center gap-1.5 pb-0.5">
        <Each of={parts()} key={(p) => p.key}>
          {(part) => {
            const openablePath = () => {
              const p = part();
              return p.kind === "file" ? resolvePath(p.path) : undefined;
            };
            const pillStyle = () => {
              const p = part();
              switch (p.kind) {
                case "skill":
                  return { box: "border-accent/40 bg-selected", text: "font-medium text-accent", icon: skillIconFor(p.label), tone: "accent" as const };
                case "issue":
                  return { box: "border-line bg-warn-soft", text: "font-medium text-warn-ink", icon: "issues" as const, tone: "warn-ink" as const };
                case "note":
                  return { box: "border-line bg-ok-soft", text: "font-medium text-ok-ink", icon: "notes" as const, tone: "ok-ink" as const };
                case "file":
                  return {
                    box: "border-line bg-page hover:bg-hover",
                    text: "text-ink",
                    icon: p.isImage ? ("media" as const) : ("file" as const),
                    tone: "muted" as const,
                  };
              }
            };
            return (
              <View
                role={openablePath() !== undefined ? "button" : undefined}
                testID={`chat-user-part-${part().kind}-${part().label}`}
                onPress={() => {
                  const target = openablePath();
                  if (target !== undefined) act({ type: "open_file", path: target });
                }}
                class={`h-5.5 max-w-48 flex-row items-center gap-1 rounded-md border px-1.5 ${pillStyle().box}`}
              >
                <Icon name={pillStyle().icon} size={11} tone={pillStyle().tone} />
                <Text class={`min-w-0 shrink truncate font-mono text-2xs ${pillStyle().text}`}>{part().label}</Text>
              </View>
            );
          }}
        </Each>
      </View>
    </If>
  );
}

/** Where the conversation was summarized: a quiet rule across the feed, with what is left. */
function CompactedMarker(props: { step: Extract<SessionEvent, { type: "context/compacted" }> }) {
  const left = () => props.step.tokens?.contextUsed;
  return (
    <View testID={`chat-compacted-${props.step.seq}`} class="flex-row items-center gap-2 py-1">
      <View class="h-px flex-1 bg-line" />
      <Icon name="collapse" size={12} tone="faint" />
      <Text class="text-2xs text-faint">
        {[
          t("web.shell.chat.compacted"),
          props.step.text === "manual" ? t("web.shell.chat.compactedManual") : t("web.shell.chat.compactedAuto"),
          ...(left() !== undefined ? [t("web.shell.chat.compactedLeft", { tokens: formatTokens(left() ?? 0) })] : []),
        ].join(" · ")}
      </Text>
      <View class="h-px flex-1 bg-line" />
    </View>
  );
}

/** Unified footer action bar below user and assistant messages: persistent icon copy + hover-revealed secondary actions. */
function MessageActionBar(props: {
  readonly step: SessionEvent;
  readonly editable: boolean;
  readonly onRetry?: ((step: SessionEvent) => void) | undefined;
  readonly onEdit?: ((step: SessionEvent) => void) | undefined;
  readonly onForward?: ((step: SessionEvent) => void) | undefined;
}) {
  const timeLabel = computed(() => formatMessageTime(props.step.time));
  return (
    <View testID={`chat-msg-actions-${props.step.seq}`} class="flex-row items-center gap-0.5 pl-0.5">
      <View class="opacity-65 hover:opacity-100 group-hover:opacity-100 group-focus-within:opacity-100">
        <CopyTextButton testID={`chat-msg-copy-${props.step.seq}`} text={props.step.text} label={t("web.shell.chat.copyMarkdown")} />
      </View>
      <View class="pointer-events-none flex-row items-center gap-0.5 opacity-0 group-hover:pointer-events-auto group-hover:opacity-100 group-focus-within:pointer-events-auto group-focus-within:opacity-100">
        <If when={props.onForward !== undefined && props.step.text.trim().length > 0}>
          <ShellIconButton
            compact
            testID={`chat-msg-forward-${props.step.seq}`}
            icon="chat"
            size={11}
            label={t("web.channel.sendTo", { label: "#general" })}
            onPress={() => props.onForward?.(props.step)}
          />
        </If>
        <If when={props.onRetry !== undefined}>
          <ShellIconButton
            compact
            testID={`chat-msg-retry-${props.step.seq}`}
            icon="retry"
            size={11}
            label={t("web.shell.chat.retryMessage")}
            onPress={() => props.onRetry?.(props.step)}
          />
        </If>
        <If when={props.editable && props.onEdit !== undefined}>
          <ShellIconButton
            compact
            testID={`chat-msg-edit-${props.step.seq}`}
            icon="edit"
            size={11}
            label={t("web.shell.chat.editMessage")}
            onPress={() => props.onEdit?.(props.step)}
          />
        </If>
        <If when={timeLabel().length > 0}>
          <Text class="px-1 text-2xs text-faint tabular-nums">{timeLabel()}</Text>
        </If>
      </View>
    </View>
  );
}

function RetryNoticeRow(props: { readonly step: SessionEvent }) {
  const totalSeconds = computed(() => parseRetryAfterSeconds(props.step.text));
  const computeRemaining = (total: number | undefined, time: number): number | undefined => {
    if (total === undefined) return undefined;
    const elapsed = Math.floor(Math.max(0, Date.now() - time) / 1_000);
    return Math.max(0, total - elapsed);
  };
  const remainingSeconds = signal<number | undefined>(untracked(() => computeRemaining(totalSeconds(), props.step.time)));
  effect(() => {
    const initial = computeRemaining(totalSeconds(), props.step.time);
    remainingSeconds.set(initial);
  });
  useInterval(
    () => {
      remainingSeconds.set(computeRemaining(totalSeconds(), props.step.time));
    },
    1_000,
    () => (remainingSeconds() ?? 0) > 0,
  );
  return (
    <View testID={`chat-retry-${props.step.seq}`} class="flex-row items-center gap-2 rounded-md bg-warn-soft px-3 py-1.5">
      <Icon name="retry" size={12} tone="warn-ink" />
      <Text class="min-w-0 flex-1 text-xs text-warn-ink">{props.step.text}</Text>
      <If when={remainingSeconds() !== undefined && (remainingSeconds() ?? 0) > 0}>
        <View testID={`chat-retry-countdown-${props.step.seq}`} class="shrink-0 rounded-full bg-page px-2 py-px">
          <Text class="text-2xs font-medium text-warn-ink tabular-nums">{t("web.shell.chat.retryCountdown", { s: remainingSeconds() ?? 0 })}</Text>
        </View>
      </If>
    </View>
  );
}

function RunErrorRow(props: { readonly step: SessionEvent; readonly onRetry?: (() => void) | undefined }) {
  const category = computed(() => classifyChatError(props.step.text));
  const categoryLabel = computed(() => errorCategoryLabel(category()));
  return (
    <View testID={`chat-error-step-${props.step.seq}`} class="gap-1.5 rounded-md border border-berry bg-bad-soft px-3 py-2">
      <View class="flex-row items-center justify-between gap-2">
        <View class="flex-row items-center gap-1.5">
          <Icon name="cross" size={13} tone="berry" />
          <View testID={`chat-error-category-${props.step.seq}`} class="rounded-sm bg-page px-1.5 py-px">
            <Text class="text-2xs font-semibold text-berry">{categoryLabel()}</Text>
          </View>
        </View>
        <If when={props.onRetry !== undefined}>
          <Button size="compact" testID={`chat-error-retry-${props.step.seq}`} onPress={() => props.onRetry?.()}>
            {t("web.shell.chat.retryMessage")}
          </Button>
        </If>
      </View>
      <Text class="min-w-0 text-xs text-berry select-text">{props.step.text}</Text>
    </View>
  );
}

export type ChatFeedScrollRequest =
  | { readonly kind: "bottom"; readonly nonce: number }
  | { readonly kind: "seq"; readonly seq: number; readonly nonce: number };

export function ChatFeed(props: {
  readonly shownStepsCount: number;
  readonly feedItems: readonly ChatFeedItem[];
  readonly steeredSeqs: ReadonlySet<number>;
  readonly effectivePhase: ChatPhase;
  readonly toolEntriesBySeq: ReadonlyMap<number, ChatToolStepProjection>;
  readonly deniedToolSeqs?: ReadonlySet<number> | undefined;
  readonly turnDurations?: ReadonlyMap<number, number> | undefined;
  readonly expandedKeys?: ReadonlyMap<string, boolean> | undefined;
  readonly onToggleExpand?: ((key: string, next: boolean) => void) | undefined;
  readonly pendingPermissions: readonly SessionPermissionRequest[];
  readonly pendingInteractions: readonly SessionInteractionRequest[];
  /** Request ids whose answer is on its way. */
  readonly responding: ReadonlySet<string>;
  readonly scrollRequest?: ChatFeedScrollRequest | undefined;
  readonly issueRevision?: number | undefined;
  readonly repo?: string | undefined;
  readonly cwd?: string | undefined;
  readonly branch?: string | undefined;
  readonly runtimeLabel?: string | undefined;
  readonly runtimeAvailable?: boolean | undefined;
  readonly onPickExample?: ((text: string) => void) | undefined;
  readonly onRetryMessage?: ((step: SessionEvent) => void) | undefined;
  readonly onEditMessage?: ((step: SessionEvent) => void) | undefined;
  readonly onRetryError?: (() => void) | undefined;
  readonly onDiagramPress: (ev: { source: string }) => void;
  readonly onGenUiAction: (ev: { action: string; payload: string; label?: string }) => void;
  readonly onRespondPermission: (requestId: string, decision: SessionPermissionDecision, message?: string) => void;
  readonly onRespondInteraction: (requestId: string, decision: InteractionAnswer) => void;
}) {
  const collab = useCollabSlice();
  let listRef: ListRef | undefined;
  let jumpingToLatest = false;
  let jumpUnlockTimer: ReturnType<typeof setTimeout> | undefined;
  const tailSignature = (items: readonly ChatFeedItem[]): { readonly count: number; readonly key: string; readonly rev: number } => {
    const last = items.at(-1);
    if (!last) return { count: 0, key: "", rev: 0 };
    if (last.kind === "step") return { count: items.length, key: last.key, rev: last.step.revision * 1_000_000 + last.step.text.length };
    if (last.kind === "activity") return { count: items.length, key: last.key, rev: last.summary.totalSteps * 1_000 + last.summary.runningCount };
    return { count: items.length, key: last.key, rev: last.steps.length };
  };
  const awayAnchor = signal<{ readonly count: number; readonly key: string; readonly rev: number } | undefined>(undefined);
  const scrolledUp = computed(() => awayAnchor() !== undefined);
  const unreadCount = computed(() => {
    const from = awayAnchor();
    return from === undefined ? 0 : Math.max(0, props.feedItems.length - from.count);
  });
  const pendingActionCount = computed(() => props.pendingPermissions.length + props.pendingInteractions.length);
  const hasStreamingUnread = computed(() => {
    const from = awayAnchor();
    if (from === undefined) return false;
    const cur = tailSignature(props.feedItems);
    return cur.count > from.count || cur.key !== from.key || cur.rev !== from.rev;
  });

  const onScroll = (e: { offset: { y: number }; contentSize: { height: number }; size: { height: number } }) => {
    const away = e.contentSize.height - e.size.height - e.offset.y > AWAY_THRESHOLD_PX;
    if (jumpingToLatest) {
      if (!away) {
        jumpingToLatest = false;
        if (jumpUnlockTimer !== undefined) {
          clearTimeout(jumpUnlockTimer);
          jumpUnlockTimer = undefined;
        }
      }
      return;
    }
    if (away && untracked(awayAnchor) === undefined) {
      awayAnchor.set(untracked(() => tailSignature(props.feedItems)));
    } else if (!away && untracked(awayAnchor) !== undefined) {
      awayAnchor.set(undefined);
    }
  };

  const jumpToLatest = () => {
    jumpingToLatest = true;
    if (jumpUnlockTimer !== undefined) clearTimeout(jumpUnlockTimer);
    jumpUnlockTimer = setTimeout(() => {
      jumpingToLatest = false;
      jumpUnlockTimer = undefined;
    }, 450);
    awayAnchor.set(undefined);
    listRef?.scrollToEnd({ animated: true });
  };

  let scrollIndexTimer: ReturnType<typeof setTimeout> | undefined;
  let scrollBottomTimer: ReturnType<typeof setTimeout> | undefined;
  let lastHandledNonce = -1;
  cleanup(() => {
    clearTimeout(jumpUnlockTimer);
    clearTimeout(scrollIndexTimer);
    clearTimeout(scrollBottomTimer);
  });

  effect(() => {
    if (props.feedItems.length === 0 && untracked(awayAnchor) !== undefined) {
      awayAnchor.set(undefined);
    }
  });

  effect(() => {
    const req = props.scrollRequest;
    if (!req || req.nonce === lastHandledNonce) return;
    lastHandledNonce = req.nonce;
    if (req.kind === "bottom") {
      clearTimeout(scrollBottomTimer);
      scrollBottomTimer = setTimeout(() => jumpToLatest(), 0);
      return;
    }
    const items = untracked(() => props.feedItems);
    const index = items.findIndex((it) => {
      if (it.kind === "step") return it.step.seq === req.seq;
      if (it.kind === "subagent") return it.task.seq === req.seq;
      return it.steps.some((entry) => entry.step.seq === req.seq);
    });
    if (index >= 0) {
      clearTimeout(scrollIndexTimer);
      scrollIndexTimer = setTimeout(() => listRef?.scrollToIndex({ index, viewPosition: 0.35 }), 0);
    }
  });

  const contentPaddingClass = () => "gap-3 px-4 py-4";

  const waitingForFirstToken = computed(() => {
    if (props.effectivePhase !== "working" && props.effectivePhase !== "starting") return false;
    if (props.pendingPermissions.length > 0 || props.pendingInteractions.length > 0) return false;
    const last = props.feedItems.at(-1);
    if (last === undefined) return true;
    if (last.kind !== "step") return false;
    const tpe = last.step.type;
    if (tpe === "user/message" || tpe === "permission/resolved" || tpe === "interaction/resolved" || tpe === "memory/recalled" || tpe === "context/compacted") {
      return true;
    }
    return tpe === "tool/call" && last.step.ok !== undefined;
  });

  const streamingReply = computed(() => {
    if (props.effectivePhase !== "working") return false;
    if (props.pendingPermissions.length > 0 || props.pendingInteractions.length > 0) return false;
    const last = props.feedItems.at(-1);
    return last !== undefined && last.kind === "step" && last.step.type === "assistant/message";
  });

  const workingFallbackStart = signal<number>(Date.now());
  effect(() => {
    if (waitingForFirstToken()) {
      workingFallbackStart.set(Date.now());
    }
  });

  const workingStartedAt = computed(() => {
    const last = props.feedItems.at(-1);
    if (last !== undefined) {
      if (last.kind === "step") return last.step.time;
      if (last.kind === "subagent") return last.steps.at(-1)?.step.time ?? last.task.time;
      return last.steps.at(-1)?.step.time ?? workingFallbackStart();
    }
    return workingFallbackStart();
  });

  const examplePrompts = computed(() => [t("web.shell.chat.emptyExample1"), t("web.shell.chat.emptyExample2"), t("web.shell.chat.emptyExample3")]);

  const empty = () => (
    <If when={props.shownStepsCount === 0 && props.pendingInteractions.length === 0 && props.pendingPermissions.length === 0 && !waitingForFirstToken()}>
      <View testID="chat-empty" class="items-center justify-center gap-3 py-12">
        <Icon name="chat" size={24} tone="faint" />
        <View class="items-center gap-1">
          <Text class="text-sm font-semibold text-ink">{t("web.shell.chat.emptyTitle")}</Text>
          <Text class="max-w-md text-center text-xs text-muted">{t("web.shell.chat.emptyHint")}</Text>
        </View>
        <If when={props.repo !== undefined || props.branch !== undefined || props.runtimeLabel !== undefined}>
          <View testID="chat-empty-context" class="flex-row flex-wrap items-center justify-center gap-1.5">
            <If when={props.repo}>
              {(r) => (
                <View class="flex-row items-center gap-1 rounded-md border border-line bg-side px-2 py-0.5">
                  <Icon name="folder" size={11} tone="muted" />
                  <Text class="font-mono text-2xs text-muted">{r()}</Text>
                </View>
              )}
            </If>
            <If when={props.branch}>
              {(b) => (
                <View class="flex-row items-center gap-1 rounded-md border border-line bg-side px-2 py-0.5">
                  <Icon name="branch" size={11} tone="muted" />
                  <Text class="font-mono text-2xs text-muted">{b()}</Text>
                </View>
              )}
            </If>
            <If when={props.runtimeLabel}>
              {(rt) => (
                <View class="flex-row items-center gap-1.5 rounded-md border border-line bg-side px-2 py-0.5">
                  <Dot tone={props.runtimeAvailable !== false ? "leaf" : "berry"} size={6} ring={false} />
                  <Text class="text-2xs text-muted">
                    {`${rt()} · ${props.runtimeAvailable !== false ? t("web.shell.chat.runtimeReady") : t("web.shell.chat.runtimeUnavailable")}`}
                  </Text>
                </View>
              )}
            </If>
          </View>
        </If>
        <If when={props.onPickExample !== undefined}>
          <View testID="chat-empty-examples" class="flex-row flex-wrap items-center justify-center gap-1.5 pt-1">
            <Each of={examplePrompts()} key={(ex) => ex}>
              {(ex) => (
                <Button size="compact" onPress={() => props.onPickExample?.(ex())}>
                  {ex()}
                </Button>
              )}
            </Each>
          </View>
        </If>
      </View>
    </If>
  );

  const batchPermissions = computed(() => partitionBatchPermissions(props.pendingPermissions));
  const pendingSafe = computed(() => batchPermissions().safe.filter((p) => !props.responding.has(p.requestId)));
  const pendingIdle = computed(() => props.pendingPermissions.filter((p) => !props.responding.has(p.requestId)));
  const allowAllSafe = () => {
    for (const perm of untracked(pendingSafe)) {
      props.onRespondPermission(perm.requestId, "allowOnce");
    }
  };
  const denyAllPending = () => {
    for (const perm of untracked(pendingIdle)) {
      props.onRespondPermission(perm.requestId, "deny");
    }
  };

  const footer = () => (
    <If when={waitingForFirstToken() || streamingReply() || props.pendingPermissions.length > 0 || props.pendingInteractions.length > 0}>
      <View class="gap-3">
        <If when={waitingForFirstToken()}>
          <View testID="chat-working-indicator" class="flex-row items-center gap-2 px-1.5 py-1">
            <WorkingSpinner size={12} />
            <ShimmerText
              text={props.effectivePhase === "starting" ? t("web.shell.chat.startingSession") : t("web.shell.chat.thinkingBeforeReply")}
              active
              class="truncate text-xs font-medium text-muted"
            />
            <LiveDurationPill startedAt={workingStartedAt()} />
          </View>
        </If>
        <If when={streamingReply()}>
          <View testID="chat-streaming-indicator" class="flex-row items-center gap-1.5 px-1.5 py-0.5">
            <WorkingSpinner size={10} />
            <Text class="text-2xs text-muted">{t("web.shell.chat.streamingReply")}</Text>
          </View>
        </If>

        <If when={props.pendingPermissions.length > 1}>
          <View testID="chat-permission-batch" class="flex-row flex-wrap items-center justify-between gap-2 rounded-lg border border-line bg-side px-3 py-2">
            <View class="flex-row items-center gap-1.5">
              <Icon name="lock" size={12} tone="warn-ink" />
              <Text class="text-xs font-semibold text-ink tabular-nums">
                {t("web.shell.chat.permissionQueueCount", { n: props.pendingPermissions.length })}
              </Text>
            </View>
            <View class="flex-row items-center gap-1.5">
              <If when={pendingSafe().length > 0}>
                <Button size="compact" tone="primary" testID="chat-permission-allow-safe" onPress={allowAllSafe}>
                  {t("web.shell.chat.permissionAllowAllSafe", { n: pendingSafe().length })}
                </Button>
              </If>
              <Button size="compact" tone="quiet" testID="chat-permission-deny-all" disabled={pendingIdle().length === 0} onPress={denyAllPending}>
                {t("web.shell.chat.permissionDenyAll")}
              </Button>
            </View>
          </View>
        </If>

        <Each of={props.pendingPermissions} key={(p) => p.requestId}>
          {(perm, idx) => (
            <If
              when={perm().plan}
              else={
                <PermissionCard
                  permission={perm()}
                  busy={props.responding.has(perm().requestId)}
                  isPrimary={idx() === 0}
                  onRespond={(d, msg) => props.onRespondPermission(perm().requestId, d, msg)}
                />
              }
            >
              {(plan) => (
                <PlanCard
                  permission={perm()}
                  plan={plan()}
                  busy={props.responding.has(perm().requestId)}
                  isPrimary={idx() === 0}
                  baseDir={props.cwd}
                  issueRevision={props.issueRevision}
                  onDiagramPress={props.onDiagramPress}
                  onGenUiAction={props.onGenUiAction}
                  onApprove={() => props.onRespondPermission(perm().requestId, "allowOnce")}
                  onKeepPlanning={(message) => props.onRespondPermission(perm().requestId, "deny", message)}
                />
              )}
            </If>
          )}
        </Each>

        <Each of={props.pendingInteractions} key={(i) => i.requestId}>
          {(inter, idx) => (
            <InteractionCard
              interaction={inter()}
              busy={props.responding.has(inter().requestId)}
              isPrimary={props.pendingPermissions.length === 0 && idx() === 0}
              onRespond={(d) => props.onRespondInteraction(inter().requestId, d)}
            />
          )}
        </Each>
      </View>
    </If>
  );

  return (
    <View class="relative min-h-0 flex-1">
      <List
        ref={(r) => (listRef = r)}
        testID="chat-stream"
        each={props.feedItems}
        keyExtractor={(item) => item.key}
        estimatedItemSize={72}
        initialScrollAtEnd
        maintainVisibleContentPosition={{ autoscrollToBottomThreshold: AWAY_THRESHOLD_PX }}
        onScroll={onScroll}
        class="min-h-0 flex-1"
        contentClass={contentPaddingClass()}
        empty={empty}
        footer={footer}
      >
        {(item) => (
          <If
            when={variant(item(), "kind", "activity")}
            else={
              <If
                when={variant(item(), "kind", "step")}
                else={
                  <If when={variant(item(), "kind", "subagent")}>
                    {(group) => (
                      <SubagentGroup
                        item={group()}
                        working={props.effectivePhase === "working"}
                        toolEntries={props.toolEntriesBySeq}
                        deniedToolSeqs={props.deniedToolSeqs}
                        expandedKeys={props.expandedKeys}
                        onToggleExpand={props.onToggleExpand}
                      />
                    )}
                  </If>
                }
              >
                {(single) => (
                  <View testID={`chat-step-${single().step.seq}`} class="gap-1.5">
                    <If when={variant(single().step, "type", "user/message")}>
                      {(step) => (
                        <View class="group items-start gap-1">
                          <View
                            class="max-w-[86%] self-start gap-1 rounded-xl border border-line bg-side px-3 py-2"
                            style={props.steeredSeqs.has(step().seq) ? { borderColor: mix("water", 0.35), backgroundColor: mix("water", 0.08) } : undefined}
                          >
                            <If when={props.steeredSeqs.has(step().seq)}>
                              <View class="flex-row items-center gap-1.5">
                                <View class="rounded-sm px-1.5 py-px" style={{ backgroundColor: mix("water", 0.14) }}>
                                  <Text class="text-2xs font-medium text-water">{t("web.shell.chat.steerTag")}</Text>
                                </View>
                              </View>
                            </If>
                            <UserMessageParts text={step().text} cwd={props.cwd} />
                            <Text class="text-sm text-ink select-text">{step().text}</Text>
                            <If when={step().attachments}>{(ids) => <AttachmentThumbs ids={ids()} />}</If>
                          </View>
                          <MessageActionBar
                            step={step()}
                            editable={step().seq > 0}
                            onRetry={step().seq > 0 ? props.onRetryMessage : undefined}
                            onEdit={step().seq > 0 ? props.onEditMessage : undefined}
                          />
                        </View>
                      )}
                    </If>

                    <If when={single().step.type === "assistant/thinking"}>
                      <ThinkingBlock
                        step={single().step}
                        durationMs={single().durationMs}
                        running={single().trailing && props.effectivePhase === "working"}
                        expandedKeys={props.expandedKeys}
                        onToggleExpand={props.onToggleExpand}
                      />
                    </If>

                    <If when={variant(single().step, "type", "tool/call")}>
                      {(step) => (
                        <ToolCallCard
                          step={step()}
                          durationMs={single().durationMs}
                          projected={props.toolEntriesBySeq.get(step().seq)}
                          denied={props.deniedToolSeqs?.has(step().seq)}
                          expandedKeys={props.expandedKeys}
                          onToggleExpand={props.onToggleExpand}
                        />
                      )}
                    </If>

                    <If when={single().step.type === "memory/recalled"}>
                      <MemoryRecalledRow step={single().step} />
                    </If>

                    <If when={single().step.type === "assistant/message"}>
                      <View class="group relative gap-1 rounded-lg px-1 py-0.5">
                        <ChatMarkdown
                          text={single().step.text}
                          streaming={single().trailing && props.effectivePhase === "working"}
                          baseDir={props.cwd}
                          issueRevision={props.issueRevision}
                          onDiagramPress={props.onDiagramPress}
                          onGenUiAction={props.onGenUiAction}
                        />
                        <If when={!(single().trailing && props.effectivePhase === "working")}>
                          <MessageActionBar
                            step={single().step}
                            editable={false}
                            onRetry={props.onRetryMessage}
                            onForward={(step) => {
                              const text = step.text.trim();
                              if (!text) return;
                              const target = defaultOf(collab()?.chat);
                              const targetId = target?.id ?? "general";
                              const targetLabel = `#${target?.name ?? targetId}`;
                              void api.channel.message
                                .send({ id: targetId, text })
                                .then(() => toast(t("web.channel.sendTo", { label: targetLabel }), "info"))
                                .catch((err: unknown) => toast(reasonOf(err), "bad"));
                            }}
                          />
                        </If>
                      </View>
                    </If>

                    <If when={variant(single().step, "type", "permission/resolved")}>
                      {(step) => (
                        <View
                          testID={`chat-permission-resolved-${step().seq}`}
                          class="flex-row items-center gap-2 rounded-md border border-line bg-side px-3 py-1.5"
                        >
                          <View class={`h-5 items-center justify-center rounded-sm px-1.5 ${step().ok === false ? "bg-warn-soft" : "bg-ok-soft"}`}>
                            <Text class={`text-2xs font-semibold ${step().ok === false ? "text-warn-ink" : "text-ok-ink"}`}>
                              {step().ok === false ? t("web.shell.chat.permissionDenied") : t("web.shell.chat.permissionAllowed")}
                            </Text>
                          </View>
                          <If when={step().permission?.tool}>{(toolName) => <Text class="shrink-0 font-mono text-xs text-ink">{toolName()}</Text>}</If>
                          <If when={step().text}>
                            <Text class="min-w-0 flex-1 truncate text-xs text-muted">{step().text}</Text>
                          </If>
                        </View>
                      )}
                    </If>

                    <If when={variant(single().step, "type", "interaction/resolved")}>
                      {(step) => (
                        <View class="flex-row items-center gap-2 rounded-md border border-line bg-side px-3 py-1.5">
                          <View
                            class={`h-5 items-center justify-center rounded-sm px-1.5 ${step().interactionResolution?.accepted === false ? "bg-bad-soft" : "bg-ok-soft"}`}
                          >
                            <Text class={`text-2xs font-semibold ${step().interactionResolution?.accepted === false ? "text-berry" : "text-ok-ink"}`}>
                              {step().interactionResolution?.accepted === false
                                ? t("web.shell.chat.interactionDeclined")
                                : t("web.shell.chat.interactionAnswered")}
                            </Text>
                          </View>
                          <Text class="min-w-0 flex-1 truncate text-xs text-muted">{step().interactionResolution?.choice ?? step().text}</Text>
                        </View>
                      )}
                    </If>

                    <If when={variant(single().step, "type", "llm/usage")}>
                      {(usage) => {
                        const dur = () => formatHumanDuration(props.turnDurations?.get(usage().seq));
                        const cost = () => usage().tokens?.costMicros;
                        return (
                          <If when={cost() !== undefined || dur() !== undefined}>
                            <View testID={`chat-turn-cost-${usage().seq}`} class="flex-row items-center justify-end gap-2">
                              <If when={dur()}>
                                {(d) => (
                                  <Text testID={`chat-turn-duration-${usage().seq}`} class="text-2xs text-faint tabular-nums">
                                    {t("web.shell.chat.turnDuration", { duration: d() })}
                                  </Text>
                                )}
                              </If>
                              <If when={cost()}>
                                {(c) => <Text class="text-2xs text-faint tabular-nums">{t("web.shell.chat.turnCost", { cost: formatUsd(c()) })}</Text>}
                              </If>
                            </View>
                          </If>
                        );
                      }}
                    </If>

                    <If when={variant(single().step, "type", "hook/notice")}>
                      {(step) => (
                        <View testID={`chat-hook-${step().seq}`} class="flex-row items-start gap-2 rounded-md bg-warn-soft px-3 py-1.5">
                          <Icon name="warn" size={12} tone="warn-ink" />
                          <View class="min-w-0 flex-1 gap-0.5">
                            <Text class="text-xs font-medium text-warn-ink">
                              {step().ok === false
                                ? t("web.shell.chat.hookBlocked", { hook: step().tool ?? "" })
                                : t("web.shell.chat.hookFailed", { hook: step().tool ?? "" })}
                            </Text>
                            <If when={step().text}>
                              <Text class="font-mono text-2xs text-warn-ink select-text">{step().text}</Text>
                            </If>
                          </View>
                        </View>
                      )}
                    </If>

                    <If when={variant(single().step, "type", "context/compacted")}>{(step) => <CompactedMarker step={step()} />}</If>

                    <If when={single().step.type === "run/error"}>
                      <RunErrorRow step={single().step} onRetry={props.onRetryError} />
                    </If>

                    <If when={single().step.type === "llm/retry"}>
                      <RetryNoticeRow step={single().step} />
                    </If>
                  </View>
                )}
              </If>
            }
          >
            {(activity) => (
              <ActivityGroup
                item={activity()}
                working={props.effectivePhase === "working"}
                toolEntries={props.toolEntriesBySeq}
                deniedToolSeqs={props.deniedToolSeqs}
                expandedKeys={props.expandedKeys}
                onToggleExpand={props.onToggleExpand}
              />
            )}
          </If>
        )}
      </List>

      <If when={scrolledUp()}>
        <View style={{ pointerEvents: "box-none" }} class="absolute right-4 bottom-3">
          <If
            when={pendingActionCount() > 0}
            else={
              <Button size="compact" testID="chat-jump-latest" onPress={jumpToLatest} class="rounded-full border border-line bg-elevated px-2.5 shadow-float">
                {unreadCount() > 0
                  ? `${t("web.shell.chat.jumpToLatest")} · ${t("web.shell.chat.unreadCount", { n: unreadCount() })}`
                  : hasStreamingUnread() || props.effectivePhase === "working"
                    ? `${t("web.shell.chat.jumpToLatest")} · ${t("web.shell.chat.streamingUnread")}`
                    : t("web.shell.chat.jumpToLatest")}
              </Button>
            }
          >
            <View
              role="button"
              testID="chat-jump-latest"
              onPress={jumpToLatest}
              class="h-7 cursor-pointer flex-row items-center gap-1.5 rounded-full border border-wheat bg-warn-soft px-3 shadow-float hover:opacity-90 focus-visible:outline-2 focus-visible:outline-focus"
            >
              <Icon name="warn" size={12} tone="warn-ink" />
              <Text class="text-xs font-semibold text-warn-ink">{t("web.shell.chat.pendingApprovalJump", { n: pendingActionCount() })}</Text>
              <Icon name="moveDown" size={11} tone="warn-ink" />
            </View>
          </If>
        </View>
      </If>
    </View>
  );
}
