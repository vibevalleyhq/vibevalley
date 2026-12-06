import { computed, List, signal, Text, untracked, View, type JSX, type ListRef } from "nsh";

import { t } from "@vibevalley/i18n";
import {
  type ChatMessage,
  type Channel,
  type MessageHit,
  DEFAULT_ORCHESTRATOR,
  isHumanParticipant,
  type Outcome,
  participantRawId,
} from "@vibevalley/protocol";

import { OrchestratorFace, UserFace } from "../../../design/domain/Face";
import { Icon } from "../../../design/Icon";
import type { IconName } from "../../../design/icons";
import { Markdown } from "../../../design/Markdown";
import { motionClass } from "../../../design/motion";
import { Tag, type TagTone } from "../../../design/Tag";
import { Bubble } from "../../../design/Tip";
import { toast } from "../../../design/toasts";
import { mix } from "../../../design/tone";
import { useAgent, useOrchestrators } from "../../../infra/agents";
import { api } from "../../../infra/api";
import { useNow } from "../../../infra/base/dom";
import { clockText, tookText, spentText, workbenchClock } from "../../../infra/base/format";
import { createSelector } from "../../../infra/base/selector";
import { followed, useMessage } from "../../../infra/channelFollow";
import { channelOf } from "../../../infra/channelMeta";
import { useCollabSlice, useIssue, useSession, useSessionsMap, useSessionsSlice, useThreadOwner } from "../../../infra/frame";
import { plainText } from "../../../infra/rich";
import { useRouter, Link as A } from "../../../infra/router";
import { createEffect } from "../../../infra/solid";
import { useLatest } from "../../../infra/state/atom";
import { useIntentRunner, useIntents } from "../../../infra/state/intent";
import { RunSteps } from "../../agent";
import { NoteCard } from "../../note";
import { chatSay, editingId, pendingLines, prefillComposer, setEditingId } from "../model/composing";
import { useMarkedFollowed, useMarkRead } from "../model/marks";
import { feedOf, firstUnreadId, latestHandedByMessage, orchestratorTyping, messagePath, chatPath, parentAt, unreadIn } from "../model/places";
import { Attachments, EditBox, Embeds, handleChannelGenUiAction, LinkedMessages, MessageBody, MessageTools, Reactions, ReplyQuote } from "./MessageParts";
import { Dot, PhaseGlyph, SenderFace, ThinkingDots, phaseDot, sessionPhaseText, dutyShort, runtimeLabel } from "./presence";

type FeedItem = ReturnType<typeof feedOf>[number];

const starterKeys = ["web.channel.starterReview", "web.channel.starterFix", "web.channel.starterWeekly"] as const;

function Starters(props: { channel: string }) {
  return (
    <View testID="chat-starters" accessibilityLabel={t("web.channel.starterTitle")} class="-mt-4 items-center gap-2 pb-8">
      <Text class="text-xs text-faint">{t("web.channel.starterTitle")}</Text>
      <View class="flex-row flex-wrap justify-center gap-2 px-4">
        <Each of={starterKeys} key={(k) => k}>
          {(k) => (
            <View
              role="button"
              testID={`chat-starter-${k().split(".").at(-1) ?? ""}`}
              onPress={() => prefillComposer(props.channel, t(k()))}
              class={`h-7 flex-row items-center gap-1.5 rounded-full border border-line px-3 ${motionClass("transition-transform duration-120 ease-out")} hover:bg-hover active:translate-y-px`}
            >
              <Icon name="chat" size={12} tone="muted" />
              <Text class="text-xs text-ink">{t(k())}</Text>
            </View>
          )}
        </Each>
      </View>
    </View>
  );
}

const outcomeTag: Record<Outcome, { label: string; tone: TagTone; icon: IconName }> = {
  completed: { label: t("shared.outcome.completed"), tone: "ok", icon: "check" },
  failed: { label: t("shared.outcome.failed"), tone: "bad", icon: "cross" },
  interrupted: { label: t("shared.outcome.interrupted"), tone: "wait", icon: "stop" },
};

/** A channel's messages, newest at the bottom; filter keeps those containing it. */
export function MessageList(props: {
  channel: Channel | undefined;
  filter?: string | undefined;
  point?: number | undefined;
  unavailable?: boolean | undefined;
  surface?: "page" | "side" | undefined;
  onClearSearch?: (() => void) | undefined;
  emptyText: string;
  /** A few first things to say, offered in an empty channel. */
  starters?: boolean | undefined;
}) {
  const collab = useCollabSlice();
  const sessions = useSessionsSlice();
  const router = useRouter();
  const id = () => props.channel?.id;
  const said = useMarkedFollowed(id);
  // Scrolled up from the newest: the number it was at then, so what came after is counted for the way back.
  const awayFrom = signal<number | undefined>(undefined);
  useMarkRead(
    () => props.channel,
    (reason) => toast(reason, "bad"),
    () => awayFrom() === undefined,
  );
  let log: ListRef | undefined;
  // The message an address points at: older pages are read until it is among them, then it is scrolled to and lit up a while.
  const lit = signal<number | undefined>(undefined);
  const isLit = createSelector(() => lit());
  createEffect(
    () => {
      const at = id();
      const n = props.point;
      const f = said();
      if (!at || n === undefined || !f.ready) return undefined;
      if (f.messages.some((m) => m.number === n)) return `here:${at}:${n}`;
      const first = f.messages[0]?.number;
      // A failed read changes the step, so the walk back goes on after a pause instead of stopping silently.
      return !f.complete && first !== undefined && first > n ? `older:${at}:${first}:${f.error === undefined ? "" : "failed"}` : undefined;
    },
    (step) => {
      if (!step) return;
      const [what = "", at = "", n = "", failed = ""] = step.split(":");
      if (what === "older") {
        if (failed === "") return void followed.loadOlder(at);
        const again = setTimeout(() => void followed.loadOlder(at), olderRetryMs);
        return () => clearTimeout(again);
      }
      const index = untracked(items).findIndex((item) => item.message.number === Number(n) && item.message.channel === at);
      if (index >= 0) setTimeout(() => log?.scrollToIndex({ index, viewPosition: 0.5 }), 0);
      lit.set(Number(n));
      const off = setTimeout(() => lit.set(undefined), litMs);
      return () => clearTimeout(off);
    },
  );

  // Where the user had read to as the list opened: the new ones below a line.
  const readTo = untracked(() => props.channel?.read ?? 0);
  const searching = computed(() => (props.filter ?? "").trim() !== "");
  // A search is the server's, over the whole channel and its threads, not only the pages read here.
  const search = useLatest(
    () => {
      const text = (props.filter ?? "").trim();
      const at = id();
      // A string, so the same words in the same channel again ask nothing.
      return text && at ? `${at}\n${text}` : undefined;
    },
    (key) => {
      const [channel = "", text = ""] = key.split("\n");
      return api.channel.message.search({ text, channel });
    },
    searchWaitMs,
  );
  const hits = computed((): readonly MessageHit[] | undefined => {
    const a = search();
    return a?.state === "done" ? a.value : undefined;
  });
  const searchFailed = computed(() => {
    const a = search();
    return a?.state === "failed" ? a.reason : undefined;
  });
  const items = computed(() =>
    searching()
      ? feedOf(
          collab()?.chat,
          [...(hits() ?? [])].toReversed().map((h) => h.message),
        )
      : feedOf(collab()?.chat, said().messages),
  );
  const handedByMessage = computed(() => (searching() ? undefined : latestHandedByMessage(items().map((it) => it.message))));
  const hitAddressById = computed(() => {
    const list = hits();
    if (!list || list.length === 0) return undefined;
    return new Map(list.map((h) => [h.message.id, h.address]));
  });
  const addressOf = (m: ChatMessage) => (m.channel === id() ? undefined : hitAddressById()?.get(m.id));
  // The newest number when the first page came in: later arrivals land while the user is looking at the channel.
  let openedTo: number | undefined;
  const firstNew = computed(() => {
    const f = said();
    if (searching() || !f.ready) return undefined;
    openedTo ??= f.messages.at(-1)?.number ?? 0;
    return firstUnreadId(f.messages, readTo, openedTo);
  });
  const parent = useMessage(() => (props.channel ? parentAt(collab()?.chat, props.channel) : undefined));
  const hasOlder = computed(() => !!id() && said().messages.length > 0 && !said().complete);
  const typing = computed(() => {
    if (props.unavailable === true) return undefined;
    const active = orchestratorTyping(sessions()?.sessions, props.channel);
    if (!active) return undefined;
    // Suppress duplicate `<ThinkingDots />` once a streamed reply from this orchestrator is already landing.
    const last = said().messages.at(-1);
    if (
      last !== undefined &&
      last.deleted === undefined &&
      last.actor.kind === "agent" &&
      last.from === active.agent &&
      active.since !== undefined &&
      last.at >= active.since &&
      last.text.trim().length > 0
    ) {
      return undefined;
    }
    return active;
  });
  const clock = useNow();
  // Thinking or writing, and for how long the round has gone on.
  const roundText = (mood: "thinking" | "speaking", since: number | undefined) => {
    const what = mood === "speaking" ? t("web.channel.messages.typing") : t("web.channel.messages.thinking");
    return since === undefined ? what : t("web.channel.messages.roundFor", { what, took: tookText(Math.max(0, clock() - since)) });
  };
  const orchestrators = useOrchestrators();
  const newest = computed(() => said().messages.at(-1)?.number ?? 0);
  const unseen = computed(() => {
    const from = awayFrom();
    return from === undefined ? 0 : said().messages.filter((m) => m.number > from && !isHumanParticipant(m.from)).length;
  });
  const onScroll = (e: { offset: { y: number }; contentSize: { height: number }; size: { height: number } }) => {
    // Near the top, the page before is read without a press; the follower drops a second ask while one is out.
    const ch = untracked(id);
    if (e.offset.y < olderPx && ch && untracked(hasOlder) && !untracked(searching)) void followed.loadOlder(ch);
    const away = e.contentSize.height - e.size.height - e.offset.y > awayPx;
    if (away && untracked(awayFrom) === undefined) awayFrom.set(untracked(newest));
    if (!away && untracked(awayFrom) !== undefined) awayFrom.set(undefined);
  };
  const toLatest = () => log?.scrollToEnd({ animated: true });

  const measureClass = "mx-auto w-full max-w-3xl px-4";

  const header = () => (
    <View class={`${measureClass} pt-3`}>
      <If when={items().length > 0 || searching()}>
        <View class="items-center pb-2">
          <If
            when={hasOlder() && !searching()}
            else={
              <Text class="text-xs text-muted">
                {searching()
                  ? search()?.state !== "done" && searchFailed() === undefined
                    ? t("web.channel.messages.searching")
                    : t("web.channel.messages.containingCount", { text: (props.filter ?? "").trim(), n: items().length })
                  : t("web.channel.messages.start")}
              </Text>
            }
          >
            <View
              role="button"
              testID="messages-older"
              onPress={() => {
                const ch = id();
                if (ch) void followed.loadOlder(ch);
              }}
              class="rounded-sm px-2 py-1"
            >
              <Text class="text-xs text-faint hover:text-ink">
                {said().loadingOlder ? t("web.channel.messages.loadingOlder") : t("web.channel.messages.older")}
              </Text>
            </View>
          </If>
        </View>
      </If>
      <If when={parent()}>
        {(m) => (
          <View class="mb-2 border-b border-line pb-2">
            <MessageRow m={m()} continues={false} replyChannel={props.channel?.id} surface={props.surface} />
          </View>
        )}
      </If>
      <If when={searching() ? searchFailed() : said().error}>
        {(why) => (
          <Text testID="messages-failed" class="py-8 text-center text-sm text-berry">
            {searching() ? t("web.channel.messages.searchFailed", { why: why() }) : t("web.channel.messages.readFailed", { why: why() })}
          </Text>
        )}
      </If>
      <If when={items().length === 0 && (searching() ? hits() !== undefined : said().ready && !said().error)}>
        <Text testID="messages-empty" class="py-8 text-center text-sm text-muted">
          {searching() ? t("web.channel.messages.notFound") : props.emptyText}
        </Text>
        <If when={!searching() && props.starters === true ? id() : undefined}>{(channel) => <Starters channel={channel()} />}</If>
      </If>
    </View>
  );

  const footer = () => (
    <View class={`${measureClass} pb-4`}>
      <If when={!searching()}>
        <PendingLines channel={id()} messages={said().messages} />
      </If>
      <If when={typing()}>
        {(typer) => (
          <Frame
            face={<OrchestratorFace size={36} agent={typer().agent} />}
            name={orchestrators().find((a) => a.id === typer().agent)?.name || t("web.channel.orchestrator")}
            meta={roundText(typer().mood, typer().since)}
          >
            <View class="h-5 flex-row items-center">
              <ThinkingDots />
            </View>
          </Frame>
        )}
      </If>
    </View>
  );

  return (
    <View class="min-h-0 flex-1">
      <List
        ref={(r) => (log = r)}
        each={items()}
        keyExtractor={(item) => item.message.id}
        estimatedItemSize={72}
        alignment="bottom"
        initialScrollAtEnd
        maintainVisibleContentPosition={{ autoscrollToBottomThreshold: awayPx }}
        onScroll={onScroll}
        testID="messages"
        accessibilityLabel={t("web.channel.messages.label")}
        class="min-h-0 flex-1"
        header={header()}
        footer={footer()}
      >
        {(item) => (
          <View class={measureClass}>
            <FeedRow
              item={item()}
              here={id()}
              lit={isLit(item().message.number) && item().message.channel === id()}
              firstNew={item().message.id === firstNew()}
              inChannel={props.channel?.type === "channel"}
              surface={props.surface}
              where={addressOf(item().message)}
              handedBy={handedByMessage()?.get(item().message.id) ?? (searching() ? undefined : [])}
              onJump={
                searching()
                  ? () => {
                      props.onClearSearch?.();
                      router.navigate(messagePath(channelOf(collab()?.chat, item().message.channel), item().message.number));
                    }
                  : undefined
              }
            />
          </View>
        )}
      </List>
      <If when={awayFrom() !== undefined}>
        <View class="pointer-events-none absolute right-0 bottom-3.5 left-0 items-center">
          <View
            role="button"
            testID="to-latest"
            accessibilityLabel={unseen() > 0 ? t("web.channel.messages.newBelow", { n: unseen() }) : t("web.channel.messages.toLatest")}
            onPress={toLatest}
            class={`pointer-events-auto h-8 flex-row items-center gap-1.5 rounded-full border bg-elevated px-3.5 shadow-float ${
              unseen() > 0 ? "border-accent" : "border-line"
            } ${motionClass("transition-transform duration-120 ease-out")} hover:bg-hover active:translate-y-px`}
          >
            <Icon name="moveDown" size={12} tone={unseen() > 0 ? "accent" : "muted"} />
            <Text class={`text-xs font-medium tabular-nums ${unseen() > 0 ? "text-accent" : "text-ink"}`}>
              {unseen() > 0 ? t("web.channel.messages.newBelow", { n: unseen() }) : t("web.channel.messages.toLatest")}
            </Text>
          </View>
        </View>
      </If>
    </View>
  );
}

/** One row of the feed: its day, the line over the new ones, then a notice or a message. */
function FeedRow(props: {
  item: FeedItem;
  here: string | undefined;
  lit: boolean;
  firstNew: boolean;
  inChannel: boolean;
  surface?: "page" | "side" | undefined;
  where: string | undefined;
  handedBy?: readonly string[] | undefined;
  onJump: (() => void) | undefined;
}) {
  const m = () => props.item.message;
  return (
    <View testID={`message-${m().number}`} class="rounded-md" style={props.lit ? { backgroundColor: mix("wheat", 0.25) } : undefined}>
      <If when={props.item.day}>{(day) => <DayLine label={day()} />}</If>
      <If when={props.firstNew}>
        <DayLine label={t("web.channel.messages.newMessages")} tone="new" />
      </If>
      <If
        when={m().kind === "notice" || m().actor.kind === "system"}
        else={
          <MessageRow
            m={m()}
            continues={props.item.continues && !props.firstNew}
            thread={props.item.thread}
            inChannel={props.inChannel}
            surface={props.surface}
            where={props.where}
            handedBy={props.handedBy}
            onJump={props.onJump}
          />
        }
      >
        <Text testID="message-notice" class="px-6 py-2 text-center text-xs leading-relaxed text-muted">
          {m().text}
        </Text>
      </If>
    </View>
  );
}

/** The user's lines on their way here (composing.ts), under the messages, drawn as the landed message will be: sending, or failed with a retry. */
function PendingLines(props: { channel: string | undefined; messages: readonly ChatMessage[] }) {
  const says = useIntents(chatSay);
  const lines = computed(() => pendingLines(says.list(), props.channel, props.messages));
  return (
    <Each of={lines()} key={(l) => l.key}>
      {(l) => (
        <View testID={`pending-line-${l().state}`} style={{ opacity: l().state === "sending" ? 0.6 : 1 }}>
          <Frame
            face={<UserFace size={36} />}
            name={t("web.channel.messages.user")}
            meta={l().state === "sending" ? t("web.channel.messages.sending") : t("web.channel.messages.notSent")}
            quote={(() => {
              const replyTo = l().replyTo;
              return replyTo !== undefined && props.channel ? { channel: props.channel, number: replyTo } : undefined;
            })()}
          >
            <If when={l().text}>
              <Markdown text={l().text} mentions />
            </If>
            <If when={l().attachments.length > 0}>
              <Attachments files={l().attachments} />
            </If>
            <If when={l().state === "failed"}>
              <View class="mt-1 flex-row items-center gap-2">
                <Text class="min-w-0 shrink truncate text-xs text-berry">{l().reason ?? t("web.channel.messages.notSent")}</Text>
                <View
                  role="button"
                  testID="pending-retry"
                  onPress={() => void says.retry(l().key)}
                  class="flex-row items-center gap-1 rounded-md px-1.5 py-0.5 hover:bg-hover"
                >
                  <Icon name="retry" size={12} tone="muted" />
                  <Text class="text-xs text-muted">{t("web.channel.messages.retrySend")}</Text>
                </View>
                <View
                  role="button"
                  testID="pending-drop"
                  onPress={() => says.drop(l().key)}
                  class="flex-row items-center gap-1 rounded-md px-1.5 py-0.5 hover:bg-hover"
                >
                  <Icon name="close" size={12} tone="muted" />
                  <Text class="text-xs text-muted">{t("web.channel.messages.dropSend")}</Text>
                </View>
              </View>
            </If>
          </Frame>
        </View>
      )}
    </Each>
  );
}

const searchWaitMs = 200;
/** Scrolled to within this of the top, the page before is read. */
const olderPx = 120;
/** A page that could not be read on the way to a pointed-at message is asked again after this. */
const olderRetryMs = 2_000;
/** Scrolled up this far from the newest, the way back shows. */
const awayPx = 240;
const litMs = 2500;

function DayLine(props: { label: string; tone?: "new" }) {
  const line = () => (props.tone === "new" ? "bg-berry" : "bg-line");
  return (
    <View class="flex-row items-center gap-3 py-3">
      <View class={`h-px flex-1 ${line()}`} />
      <Text class={`text-xs ${props.tone === "new" ? "font-semibold text-berry" : "font-medium text-muted"}`}>{props.label}</Text>
      <View class={`h-px flex-1 ${line()}`} />
    </View>
  );
}

function Frame(props: {
  face: JSX.Element;
  dot?: JSX.Element;
  name: string;
  meta: string;
  continues?: boolean;
  /** A continued message's time, shown in the empty face slot while the pointer is over it. */
  clock?: string | undefined;
  /** Resets local hover state when a recycled `<List>` cell binds to another item. */
  resetKey?: string | undefined;
  onHoverChange?: ((hovered: boolean) => void) | undefined;
  /** The message it answers, quoted above it. */
  quote?: { channel: string; number: number } | undefined;
  /** The row's tools, given an accessor for whether the pointer is over the row so menus survive mouse-out. */
  tools?: (hovered: () => boolean) => JSX.Element;
  children: JSX.Element;
}) {
  const hovered = signal(false);
  createEffect(
    () => props.resetKey,
    () => hovered.set(false),
    { defer: true },
  );
  const setHover = (next: boolean) => {
    hovered.set(next);
    props.onHoverChange?.(next);
  };
  return (
    <View
      onMouseEnter={() => setHover(true)}
      onMouseLeave={() => setHover(false)}
      class={`rounded-md px-1 hover:bg-hover ${props.continues === true ? "pt-0.5" : "mt-3 pt-1"}`}
    >
      <If when={props.quote}>
        {(q) => (
          <View class="pl-13">
            <ReplyQuote channel={q().channel} number={q().number} />
          </View>
        )}
      </If>
      <View class="flex-row gap-3">
        <View class="w-10 shrink-0">
          <If
            when={props.continues !== true}
            else={
              <If when={hovered() ? props.clock : undefined}>{(clock) => <Text class="pt-1 text-right text-2xs text-faint tabular-nums">{clock()}</Text>}</If>
            }
          >
            <View class="relative h-9 w-9">
              {props.face}
              <If when={props.dot}>
                <View class="absolute -right-0.5 -bottom-0.5">{props.dot}</View>
              </If>
            </View>
          </If>
        </View>
        <View class="min-w-0 flex-1 pb-0.5">
          <If when={props.continues !== true}>
            <View class="flex-row items-baseline gap-2">
              <Text class="text-sm font-semibold text-ink">{props.name}</Text>
              <Text class="min-w-0 shrink truncate text-xs text-muted tabular-nums">{props.meta}</Text>
            </View>
          </If>
          {props.children}
        </View>
      </View>
      {props.tools?.(() => hovered())}
    </View>
  );
}

/** Expanded dispatches, by message id: survives `<List>` cell recycling and scrolling back. */
const expandedDispatches = signal<ReadonlySet<string>>(new Set());

function setDispatchExpanded(id: string, open: boolean) {
  const next = new Set(untracked(expandedDispatches));
  if (open) next.add(id);
  else next.delete(id);
  expandedDispatches.set(next);
}

/** A dispatch said as what it is for the user: who went to which issue; one line until it is opened, then the whole task. */
function Dispatch(props: { m: ChatMessage }) {
  const says = useIntentRunner(chatSay);
  const open = computed(() => expandedDispatches().has(props.m.id));
  const sent = useSession(() => props.m.session);
  const issue = useIssue(() => {
    const s = sent();
    return s?.issue;
  });
  return (
    <View testID="dispatch" class="flex-row items-start gap-1.5">
      <View class="min-w-0 flex-1">
        <If
          when={open()}
          else={
            <If
              when={issue()}
              else={
                <View role="button" onPress={() => setDispatchExpanded(props.m.id, true)} class="w-full">
                  <Text class="truncate text-base text-ink">{plainText(props.m.text)}</Text>
                </View>
              }
            >
              {(i) => (
                <View class="min-w-0 flex-row items-baseline gap-1.5">
                  <Text class="shrink-0 text-base text-ink">{t("web.channel.messages.sentTo", { who: sent()?.name ?? "" })}</Text>
                  <A href={`/issues/${i().id}`} testID="dispatch-issue" class="min-w-0 shrink">
                    <Text class="truncate text-base font-medium text-ink underline">{`#${i().number} ${i().title}`}</Text>
                  </A>
                  <If when={i().repo}>{(p) => <Text class="shrink-0 text-xs text-muted">{p()}</Text>}</If>
                </View>
              )}
            </If>
          }
        >
          <Markdown text={props.m.text} mentions onGenUiAction={(ev) => handleChannelGenUiAction(says, props.m, ev)} />
        </If>
      </View>
      <View
        role="button"
        onPress={() => setDispatchExpanded(props.m.id, !open())}
        accessibilityLabel={open() ? t("web.channel.messages.foldDispatch") : t("web.channel.messages.unfoldDispatch")}
        accessibilityState={{ expanded: open() }}
        tooltip={<Bubble text={open() ? t("web.channel.messages.foldDispatch") : t("web.channel.messages.unfoldDispatch")} />}
        class={`h-6 w-6 shrink-0 items-center justify-center rounded-md opacity-70 ${motionClass("transition-opacity duration-120 ease-out")} hover:bg-hover hover:opacity-100`}
      >
        <Icon name={open() ? "collapse" : "enlarge"} size={12} tone="muted" />
      </View>
    </View>
  );
}

function MessageRow(props: {
  m: ChatMessage;
  continues: boolean;
  thread?: Channel | undefined;
  inChannel?: boolean;
  replyChannel?: string | undefined;
  surface?: "page" | "side" | undefined;
  where?: string | undefined;
  handedBy?: readonly string[] | undefined;
  onJump?: (() => void) | undefined;
}) {
  const rowHovered = signal(false);
  createEffect(
    () => props.m.id,
    () => rowHovered.set(false),
    { defer: true },
  );
  const sessionsById = useSessionsMap();
  const editing = computed(() => editingId() === props.m.id);
  const setEditing = (on: boolean) => setEditingId(on ? props.m.id : undefined);
  const orchestrators = useOrchestrators();
  const nameOf = (who: string) => {
    if (isHumanParticipant(who)) return t("web.channel.messages.user");
    const raw = participantRawId(who);
    return (
      orchestrators().find((a) => a.id === who || a.id === raw)?.name ??
      (who === DEFAULT_ORCHESTRATOR || raw === DEFAULT_ORCHESTRATOR ? t("web.channel.orchestrator") : undefined) ??
      sessionsById().get(who)?.name ??
      sessionsById().get(raw)?.name ??
      who
    );
  };
  const meta = computed(() =>
    [props.where ? t("web.channel.messages.inThread", { address: props.where }) : "", props.m.pinned !== undefined ? t("web.channel.messages.pinned") : ""]
      .filter(Boolean)
      .join(" · "),
  );
  const agentOf = useAgent(() => props.m.agent);
  const workerSession = useSession(() => (props.m.actor.kind === "agent" && props.m.actor.role === "worker" ? props.m.from : undefined));
  const session = workerSession;
  const who = computed(() => {
    if (!(props.m.actor.kind === "agent" && props.m.actor.role === "worker")) return "";
    const agent = agentOf();
    const s = session();
    return [`@${props.m.from}`, s ? (runtimeLabel[s.runtime] ?? s.runtime) : "", agent?.duty ? dutyShort(agent.duty) : ""].filter(Boolean).join(" ");
  });
  const outcome = computed(() => outcomeTag[props.m.outcome ?? "completed"]);
  return (
    <Frame
      face={<SenderFace m={props.m} />}
      dot={<If when={session()}>{(s) => <Dot tone={phaseDot(s().phase)} size={8} />}</If>}
      name={props.m.actor.kind === "user" ? t("web.channel.messages.user") : props.m.name}
      meta={`${who() ? `${who()}  ` : ""}${workbenchClock(props.m.at)}${meta() ? `  ${meta()}` : ""}`}
      continues={props.continues}
      clock={clockText(props.m.at)}
      resetKey={props.m.id}
      onHoverChange={(h) => rowHovered.set(h)}
      quote={props.m.replyTo !== undefined ? { channel: props.m.channel, number: props.m.replyTo } : undefined}
      tools={(hovered) => (
        <If
          when={props.onJump}
          else={
            <If when={props.m.deleted === undefined && !props.where}>
              <MessageTools
                m={props.m}
                inChannel={props.inChannel === true}
                replyChannel={props.replyChannel}
                onEdit={() => setEditing(true)}
                shown={hovered()}
              />
            </If>
          }
        >
          {(jump) => (
            <View
              role="button"
              testID="message-jump"
              onPress={() => jump()()}
              class="absolute -top-3 right-2 z-10 rounded-md border border-line bg-elevated px-2 py-0.5 shadow-float hover:bg-hover"
            >
              <Text class="text-xs text-ink">{t("web.channel.more.jump")}</Text>
            </View>
          )}
        </If>
      )}
    >
      <If when={props.m.kind === "dispatch"}>
        <View class="mb-1">
          <Tag icon="send" label={t("web.channel.messages.dispatch")} tone="wait" />
        </View>
      </If>
      <If when={props.m.kind === "report"}>
        <View class="mb-1">
          <Tag icon={outcome().icon} label={outcome().label} tone={outcome().tone} />
        </View>
      </If>
      <If
        when={props.m.kind === "dispatch" && props.m.deleted === undefined}
        else={
          <If when={editing()} else={<MessageBody m={props.m} surface={props.surface} />}>
            <EditBox m={props.m} onDone={() => setEditing(false)} />
          </If>
        }
      >
        <Dispatch m={props.m} />
      </If>
      <If when={props.m.attachments.length > 0 ? props.m.attachments : undefined}>{(files) => <Attachments files={files()} />}</If>
      <If when={props.m.deleted === undefined ? props.m.note : undefined}>{(card) => <NoteCard card={card()} />}</If>
      <If when={props.m.deleted === undefined && props.m.text !== "" ? props.m.text : undefined}>{(text) => <LinkedMessages text={text()} />}</If>
      <If when={props.m.deleted === undefined && props.m.embeds.length > 0 ? props.m.embeds : undefined}>{(embeds) => <Embeds embeds={embeds()} />}</If>
      <If when={props.m.reactions.length > 0}>
        <Reactions m={props.m} names={nameOf} hovered={rowHovered()} handedBy={props.handedBy} />
      </If>
      <If when={props.m.spent && props.m.kind === "report" ? props.m.spent : undefined}>
        {(spent) => (
          <View class="mt-1 flex-row items-center gap-1">
            <Icon name="spend" size={12} tone="muted" />
            <Text class="text-xs text-muted">{t("web.channel.messages.spent", { spent: spentText(spent()) })}</Text>
          </View>
        )}
      </If>
      <If when={props.m.actor.kind === "agent" && props.m.actor.role === "orchestrator" && props.m.kind !== "dispatch"}>
        <RunSteps session={props.m.from} run={props.m.run} orchestrator />
      </If>
      <If when={props.m.actor.kind === "agent" && props.m.actor.role === "worker" && props.m.kind === "report"}>
        <RunSteps session={props.m.from} run={props.m.run} />
      </If>
      <If when={props.thread}>{(thread) => <ThreadPreview thread={thread()} />}</If>
    </Frame>
  );
}

function ThreadPreview(props: { thread: Channel }) {
  const router = useRouter();
  const now = useNow();
  const unread = () => unreadIn(props.thread);
  const last = () => props.thread.last;
  const session = useThreadOwner(() => props.thread);
  return (
    <View
      role="button"
      testID={`thread-preview-${props.thread.id}`}
      onPress={() => router.navigate(chatPath(props.thread))}
      class="mt-2 w-full max-w-xl gap-1.5 rounded-lg border border-line bg-page px-3 py-2 hover:bg-hover"
    >
      <View class="w-full flex-row items-center gap-1.5">
        <Icon name="thread" size={14} tone="accent" />
        <Text class="text-sm font-semibold text-accent">
          {props.thread.replies > 0
            ? t("web.channel.replies", { n: props.thread.replies })
            : props.thread.subjectKind === "issue"
              ? t("web.channel.issues.thread")
              : t("web.channel.names.thread")}
        </Text>
        <If when={unread() > 0}>
          <Tag label={t("web.channel.messages.unread", { n: unread() })} tone="ok" />
        </If>
        <If when={session()} else={<View class="flex-1" />}>
          {(s) => (
            <>
              <PhaseGlyph phase={s().phase} size={12} />
              <Text class="min-w-0 flex-1 truncate text-xs text-muted">{sessionPhaseText(s(), now())}</Text>
            </>
          )}
        </If>
        <View class="opacity-60">
          <Icon name="expand" size={12} tone="muted" />
        </View>
      </View>
      <If when={last()}>
        {(m) => (
          <View class="w-full flex-row items-center gap-2">
            <Text class="shrink-0 text-sm font-medium text-ink">{isHumanParticipant(m().from) ? t("web.channel.messages.user") : m().name}</Text>
            <Text class="min-w-0 flex-1 truncate text-sm text-muted">{plainText(m().text)}</Text>
            <Text class="shrink-0 text-xs text-muted">{workbenchClock(m().at)}</Text>
          </View>
        )}
      </If>
    </View>
  );
}
