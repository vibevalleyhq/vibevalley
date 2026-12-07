import { computed, effect, List, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import { type Channel, type ChatMessage, createLogger, LOCAL_USER_PARTICIPANT, reportIgnored } from "@vibevalley/protocol";
import { messageId } from "@vibevalley/protocol/schema";
import { mergeChannelMessages } from "@vibevalley/protocol/store";

import { Icon } from "../design/Icon";
import type { MobileLayout } from "../design/layout";
import { RemoteAttachmentStrip } from "../design/RemoteAttachmentStrip";
import { EmptyPanel, SectionCard, SplitPane, StatusTag, TopBar } from "../design/ui";
import { WidgetMarkdownText } from "../design/WidgetCard";
import { createAction } from "../infra/action";
import { errorMessage, hapticImpact, hapticNotification, type RemoteSession } from "../infra/session";
import { createDraftMap, MobileComposerBar } from "./shared";

interface OptimisticChannelMessage {
  readonly channelId: string;
  readonly sendKey: string;
  readonly message: ChatMessage;
}

const channelLog = createLogger("mobile.channels");

/** A direct message goes by its title, a channel or thread by `#name`. */
const channelLabel = (c: Channel | undefined): string => (c?.type === "direct" ? c.title : `#${c?.name ?? c?.title ?? ""}`);

export function ChannelsTab(props: {
  readonly session: RemoteSession;
  readonly layout: () => MobileLayout;
  readonly selectedChannelId: () => string | undefined;
  readonly onSelectChannel: (id: string | undefined) => void;
}) {
  const messages = signal<readonly ChatMessage[]>([]);
  const pendingMessages = signal<readonly OptimisticChannelMessage[]>([]);
  const { drafts, setDraft } = createDraftMap();
  const draft = computed(() => {
    const id = props.selectedChannelId();
    return id === undefined ? "" : (drafts()[id] ?? "");
  });
  const streamError = signal<string | undefined>(undefined);
  const loadFeed = createAction({ concurrency: "restart", formatError: errorMessage });
  const sendAct = createAction({ formatError: errorMessage });
  const loading = loadFeed.pending;
  const sending = sendAct.pending;
  const sendError = () => sendAct.error() ?? loadFeed.error() ?? streamError();
  let localSendSeq = 0;
  let retrySend: { readonly channelId: string; readonly text: string; readonly sendKey: string } | undefined;

  const isDual = computed(() => props.layout().mode === "dual_pane");

  const channels = computed(() => {
    const list = (props.session.collab()?.chat?.channels ?? []).filter((c) => c.type !== "thread");
    const active = list.filter((c) => c.archived === undefined);
    return active.length > 0 ? active : list;
  });

  const selectedChannel = computed(() => {
    const id = props.selectedChannelId();
    if (id === undefined) return undefined;
    return channels().find((c) => c.id === id);
  });

  const hasDraft = computed(() => draft().trim() !== "");
  const canSend = computed(() => props.selectedChannelId() !== undefined && !sending() && hasDraft());

  const displayedMessages = computed((): readonly ChatMessage[] => {
    const channelId = props.selectedChannelId();
    const canonical = messages();
    if (channelId === undefined) return canonical;
    const canonicalKeys = new Set<string>();
    for (const msg of canonical) {
      if (msg.sendKey !== undefined) canonicalKeys.add(msg.sendKey);
    }
    const pending = pendingMessages()
      .filter((item) => item.channelId === channelId && !canonicalKeys.has(item.sendKey))
      .map((item) => item.message);
    if (pending.length === 0) return canonical;
    return [...canonical, ...pending];
  });

  const isEmptyFeed = computed(() => !loading() && displayedMessages().length === 0);
  const detailTitle = computed(() => (selectedChannel() ? channelLabel(selectedChannel()) : (props.selectedChannelId() ?? "")));

  effect(() => {
    if (!isDual()) return;
    const list = channels();
    const current = props.selectedChannelId();
    if (list.length > 0 && (current === undefined || !list.some((c) => c.id === current))) {
      props.onSelectChannel(list[0]?.id);
    }
  });

  effect(() => {
    const channelId = props.selectedChannelId();
    if (channelId === undefined) {
      messages.set([]);
      loadFeed.reset();
      sendAct.clearError();
      streamError.set(undefined);
      return;
    }

    const controller = new AbortController();
    let stopFollow: (() => void) | undefined;
    messages.set([]);
    sendAct.clearError();
    streamError.set(undefined);

    const applyReloadedMessages = (reloaded: readonly ChatMessage[]) => {
      const ordered = mergeChannelMessages([], reloaded);
      messages.set(ordered);
      const reloadedKeys = new Set(ordered.map((m) => m.sendKey).filter((k): k is string => k !== undefined));
      if (reloadedKeys.size > 0) {
        pendingMessages.update((prev) => prev.filter((item) => item.channelId !== channelId || !reloadedKeys.has(item.sendKey)));
      }
    };

    const loadAndFollow = async () => {
      const maxRevision =
        (await loadFeed.run(async (abortSignal) => {
          const listed = await props.session.api.channel.message.list({ id: channelId, limit: 50 }, { signal: abortSignal });
          const ordered = mergeChannelMessages([], listed);
          messages.set(ordered);
          let latest = 0;
          let latestNumber = 0;
          for (const msg of ordered) {
            if (msg.revision > latest) latest = msg.revision;
            if (msg.number > latestNumber) latestNumber = msg.number;
          }
          if (latestNumber > 0) {
            void props.session.api.channel
              .markRead({ id: channelId, number: latestNumber })
              .catch((err: unknown) => reportIgnored("mobile.channels.markRead", err));
          }
          return latest;
        }, controller.signal)) ?? 0;

      if (controller.signal.aborted) return;
      stopFollow = props.session.subscribe(
        "channel.follow",
        { id: channelId, after: maxRevision },
        (ev) => {
          if (controller.signal.aborted) return;
          switch (ev._tag) {
            case "Message": {
              const incoming = ev.message;
              messages.update((prev) => mergeChannelMessages(prev, [incoming]));
              pendingMessages.update((prev) => {
                let matched = false;
                return prev.filter((item) => {
                  if (matched || item.channelId !== incoming.channel) return true;
                  const matchesKey = incoming.sendKey !== undefined && incoming.sendKey === item.sendKey;
                  const matchesText = incoming.sendKey === undefined && incoming.text === item.message.text;
                  if (matchesKey || matchesText) {
                    matched = true;
                    return false;
                  }
                  return true;
                });
              });
              break;
            }
            case "Delta":
              messages.update((prev) => {
                const idx = prev.findIndex((m) => m.id === ev.messageId);
                if (idx < 0) return prev;
                const cur = prev[idx];
                if (cur === undefined) return prev;
                const next = [...prev];
                next[idx] = { ...cur, text: cur.text + ev.chunk };
                return next;
              });
              break;
            case "Reset":
              void props.session.api.channel.message
                .list({ id: channelId, limit: 50 }, { signal: controller.signal })
                .then((reloaded) => {
                  if (!controller.signal.aborted) applyReloadedMessages(reloaded);
                })
                .catch((err: unknown) => {
                  if (controller.signal.aborted) return;
                  const message = errorMessage(err);
                  channelLog.error("channel reset reload error", { channelId, error: message });
                  streamError.set(message);
                });
              break;
          }
        },
        () => {
          // Follow stream closed; loaded history remains visible.
        },
      );
    };

    void loadAndFollow();

    return () => {
      controller.abort();
      stopFollow?.();
    };
  });

  const sendReply = async () => {
    const channelId = untracked(props.selectedChannelId);
    const text = untracked(draft).trim();
    if (channelId === undefined || text === "" || untracked(sending)) return;

    const sendKey =
      retrySend !== undefined && retrySend.channelId === channelId && retrySend.text === text ? retrySend.sendKey : `mobile-${Date.now()}-${++localSendSeq}`;
    retrySend = undefined;

    let maxNumber = 0;
    for (const m of untracked(messages)) {
      if (m.number > maxNumber) maxNumber = m.number;
    }
    for (const item of untracked(pendingMessages)) {
      if (item.channelId === channelId && item.message.number > maxNumber) maxNumber = item.message.number;
    }

    const senderName = untracked(props.session.credentials)?.deviceName ?? "You";
    const optimisticMessage: ChatMessage = {
      id: messageId(`pending:${sendKey}`),
      number: maxNumber + 1,
      channel: channelId,
      from: LOCAL_USER_PARTICIPANT,
      actor: { kind: "user", id: LOCAL_USER_PARTICIPANT, name: senderName },
      name: senderName,
      kind: "chat",
      text,
      mentions: [],
      outcome: null,
      spoken: false,
      sendKey,
      at: Date.now(),
      revision: 0,
      reactions: [],
      attachments: [],
      embeds: [],
    };

    setDraft(channelId, "");
    loadFeed.clearError();
    streamError.set(undefined);
    pendingMessages.update((prev) => [...prev, { channelId, sendKey, message: optimisticMessage }]);

    const sent = await sendAct.run(async () => {
      await props.session.api.channel.message.send({ id: channelId, text, sendKey });
      return true;
    });
    if (sent === true) {
      hapticImpact("light");
      return;
    }
    pendingMessages.update((prev) => prev.filter((item) => item.sendKey !== sendKey));
    retrySend = { channelId, text, sendKey };
    hapticNotification("error");
    if ((untracked(drafts)[channelId] ?? "") === "") setDraft(channelId, text);
  };

  const renderMaster = () => (
    <If when={channels().length > 0} else={<EmptyPanel testID="channels-empty" icon="chat" message={t("web.remote.channel.empty")} />}>
      <List testID="channels-list" each={channels()} keyExtractor={(ch) => ch.id} estimatedItemSize={72} class="min-h-0 flex-1" contentClass="gap-2.5 p-3.5">
        {(ch) => {
          const active = computed(() => isDual() && props.selectedChannelId() === ch().id);
          return (
            <SectionCard
              testID={`channel-row-${ch().id}`}
              onPress={() => {
                hapticImpact("light");
                props.onSelectChannel(ch().id);
              }}
              class={`gap-1.5 ${active() ? "border-focus bg-selected" : ""}`}
            >
              <View class="flex-row items-center justify-between gap-2">
                <View class="min-w-0 flex-1 flex-row items-center gap-2">
                  <Icon name="chat" size={16} tone="accent" />
                  <Text class="min-w-0 flex-1 truncate text-sm font-semibold text-ink">{channelLabel(ch())}</Text>
                </View>
                <If when={(ch().unread ?? 0) > 0}>
                  <StatusTag label={String(ch().unread ?? 0)} tone="info" />
                </If>
              </View>
              <If when={ch().last}>
                {(last) => (
                  <Text class="truncate text-xs text-muted">
                    {last().name}: {last().text}
                  </Text>
                )}
              </If>
            </SectionCard>
          );
        }}
      </List>
    </If>
  );

  const renderDetail = () => (
    <View testID="channel-detail" class="min-h-0 flex-1">
      <TopBar
        testID="channel-detail-bar"
        backTestID="channel-back"
        title={detailTitle()}
        subtitle={selectedChannel()?.description || undefined}
        onBack={isDual() ? undefined : () => props.onSelectChannel(undefined)}
      />

      <If when={sendError()}>
        {(msg) => (
          <View testID="channel-error" class="mx-4 mt-2 rounded-lg border border-berry bg-bad-soft px-3 py-2">
            <Text class="text-xs font-medium text-berry">{msg()}</Text>
          </View>
        )}
      </If>

      <If
        when={isEmptyFeed()}
        else={
          <List
            testID="channel-messages-list"
            each={displayedMessages()}
            keyExtractor={(msg) => msg.id}
            estimatedItemSize={88}
            alignment="bottom"
            initialScrollAtEnd
            maintainVisibleContentPosition={{ autoscrollToBottomThreshold: 64 }}
            keyboardDismissMode="on-drag"
            class="min-h-0 flex-1"
            contentClass="gap-2.5 p-4"
          >
            {(msg) => (
              <SectionCard testID={`channel-message-${msg().id}`} class="gap-1.5">
                <View class="flex-row items-center justify-between gap-2">
                  <Text class="text-xs font-semibold text-accent">{msg().name}</Text>
                  <Text class="font-mono text-2xs text-faint">#{String(msg().number)}</Text>
                </View>
                <WidgetMarkdownText testID={`channel-message-body-${msg().id}`} text={msg().text} size="sm" />
                <RemoteAttachmentStrip
                  attachments={msg().attachments}
                  baseUrl={() => props.session.credentials()?.baseUrl}
                  signMediaUrl={props.session.signMediaUrl}
                  testIDPrefix={`channel-message-${msg().id}`}
                />
              </SectionCard>
            )}
          </List>
        }
      >
        <EmptyPanel testID="channel-messages-empty" icon="chat" message={t("web.remote.channel.empty")} />
      </If>

      <MobileComposerBar
        inputTestID="channel-reply-input"
        sendTestID="channel-reply-send"
        placeholder={t("web.remote.channel.replyPlaceholder")}
        sendLabel={t("web.remote.channel.send")}
        value={draft()}
        canSend={canSend()}
        onInput={(v) => {
          const cid = untracked(props.selectedChannelId);
          if (cid !== undefined) setDraft(cid, v);
        }}
        onSend={() => {
          void sendReply();
        }}
      />
    </View>
  );

  return (
    <SplitPane
      testID="channels-tab"
      layout={props.layout}
      hasSelection={() => props.selectedChannelId() !== undefined}
      master={renderMaster}
      detail={renderDetail}
      emptyDetail={() => <EmptyPanel testID="channel-detail-empty" icon="chat" message={t("web.remote.channel.empty")} />}
    />
  );
}
