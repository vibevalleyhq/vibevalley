import { Clipboard, computed, effect, keymap, signal, Text, untracked, View, windowSize } from "nsh";

import { t } from "@vibevalley/i18n";
import { type Channel, isHumanParticipant } from "@vibevalley/protocol";

import { Dialog, hasOpenModal } from "../../../design/Dialog";
import { TextInput } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import type { IconName } from "../../../design/icons";
import { layers } from "../../../design/layerStack";
import { MoreMenu, type MoreItem } from "../../../design/MoreMenu";
import { Splitter, usePaneWidth } from "../../../design/Splitter";
import { Tabs } from "../../../design/Tabs";
import { Bubble } from "../../../design/Tip";
import { toast } from "../../../design/toasts";
import { useActive } from "../../../infra/base/activity";
import { Keyed } from "../../../infra/base/dom";
import { workbenchClock } from "../../../infra/base/format";
import { followed } from "../../../infra/channelFollow";
import { channelOf } from "../../../infra/channelMeta";
import { useLiveVoice } from "../../../infra/liveVoice";
import { ready, settingsQuery, useQuery } from "../../../infra/query";
import { fixOf } from "../../../infra/readiness";
import { useRouter } from "../../../infra/router";
import { createMemo } from "../../../infra/solid";
import { useVdpNode } from "../../../infra/vdpProbe";
import { activeNoteViewContext, clearActiveNoteViewContext, NoteCanvas } from "../../note";
import { prefillComposer } from "../model/composing";
import { useMarkedChat } from "../model/marks";
import { channelLabel, channelName, chatPath, pointedAt, topOf, topsOf } from "../model/places";
import { listenToReports, setListenToReports, useChannelReportPlayback } from "../model/reportPlayback";
import { FarmSearch, Members, Pins, ThreadList, ThreadPane } from "./ChannelPanels";
import { BarButton, ChannelAvatar, Sidebar } from "./ChannelSidebar";
import { Composer, FileDrop } from "./Composer";
import { ChannelSettingsDialog, NewChannelDialog } from "./Dialogs";
import { MessageList } from "./MessageList";
import { ChannelIssues, Crons } from "./Tabs";

/** Tailwind's md (48rem), lg (64rem), and 3-pane comfort threshold (1520px). */
const md = () => windowSize().width >= 768;
const lg = () => windowSize().width >= 1024;
const wide3 = () => windowSize().width >= 1520;

/** /chat is the general; /chat/<id> a channel, or a thread shown beside its channel. */
export function ChatPage() {
  return <Chat />;
}

function Chat() {
  useVdpNode({ testId: "chat-page", role: "region" });
  const router = useRouter();
  const id = () => decodeURIComponent((router.path().split("?")[0] ?? "").replace(/^\/chat\/?/u, "")) || undefined;
  const chat = useMarkedChat();
  const shown = createMemo(() => channelOf(chat(), id()));
  const channel = createMemo(() => topOf(chat(), shown()) ?? topsOf(chat())[0]);
  const thread = createMemo(() => (shown()?.type === "thread" ? shown() : undefined));
  const threadWidth = usePaneWidth("thread", 416, 320, 720);
  const noteWidth = usePaneWidth("channelNote", 520, 360, 900);
  const drawer = signal(false);
  /** The one dialog over the page: a new channel or the search; opening one closes the other. */
  const dialog = signal<"none" | "new" | "search">("none");
  const routeActive = useActive();
  effect(() => {
    if (!routeActive()) dialog.set("none");
  });
  // A message's address (?m=) lights it up in the pane it is in: the thread's, or the channel's.
  const point = () => pointedAt(router.path());
  // A note opened beside the talk that made it (?note=).
  const note = () => new URLSearchParams(router.path().split("?")[1] ?? "").get("note") ?? undefined;
  // Drop stale cross-page note context (e.g. a Base viewed earlier) when /chat has no side-by-side ?note=.
  effect(() => {
    const openNoteId = note();
    const ctx = untracked(activeNoteViewContext);
    if (ctx && ctx.noteId !== openNoteId) {
      clearActiveNoteViewContext();
    }
  });
  const closeNote = () => {
    const [path, query] = router.path().split("?");
    const params = new URLSearchParams(query ?? "");
    params.delete("note");
    const qs = params.toString();
    router.navigate(`${path}${qs ? `?${qs}` : ""}`, { replace: true });
  };

  effect(() => {
    if (!routeActive()) return;
    return keymap.bind("mod+shift+f", () => dialog.set("search"), { when: "always" });
  });
  const sidebar = () => (
    <Sidebar channel={channel()} thread={thread()} onNew={() => dialog.set("new")} onSearch={() => dialog.set("search")} onPick={() => drawer.set(false)} />
  );
  return (
    <View testID="chat-page" class="h-full flex-1 flex-row overflow-hidden">
      <If when={md()}>
        <View class="w-72 shrink-0">{sidebar()}</View>
      </If>
      <If when={!md() && drawer()}>
        <View class="absolute inset-0 z-30">
          <View class="absolute inset-0 bg-scrim" onPress={() => drawer.set(false)} />
          <View class="absolute top-0 bottom-0 left-0 w-72 shadow-float">{sidebar()}</View>
        </View>
      </If>
      {/* Only once the chat is in: keyed before it, the channel's arrival would start a tab picked meanwhile over. */}
      <If when={chat()}>
        <Keyed key={channel()?.id ?? ""}>
          {() => <ChannelMain channel={channel()} point={thread() ? undefined : point()} onDrawer={() => drawer.set(!drawer())} />}
        </Keyed>
      </If>
      <If when={thread() && (!note() || wide3() || !lg()) ? thread() : undefined}>
        {(open) => (
          <View class={`border-l border-line bg-page ${lg() ? "shrink-0" : "absolute inset-0 z-20"}`} style={lg() ? { width: threadWidth() } : undefined}>
            <If when={lg()}>
              <Splitter pane="thread" side="left" width={threadWidth()} min={320} max={720} label={t("web.channel.threadWidth")} />
            </If>
            <Keyed key={open().id}>{() => <ThreadPane thread={open()} point={point()} onClose={() => router.navigate(chatPath(untracked(channel)))} />}</Keyed>
          </View>
        )}
      </If>
      <If when={note()}>
        {(id) => (
          <View class={`border-l border-line bg-page ${lg() ? "shrink-0" : "absolute inset-0 z-30"}`} style={lg() ? { width: noteWidth() } : undefined}>
            <If when={lg()}>
              <Splitter pane="channelNote" side="left" width={noteWidth()} min={360} max={900} label={t("web.channel.noteWidth")} />
            </If>
            <Keyed key={id()}>{() => <NoteCanvas id={untracked(id)} onClose={closeNote} />}</Keyed>
          </View>
        )}
      </If>
      <NewChannelDialog
        open={dialog() === "new"}
        onClose={() => dialog() === "new" && dialog.set("none")}
        onCreated={(newId) => router.navigate(`/chat/${newId}`)}
      />
      <FarmSearch open={dialog() === "search"} onClose={() => dialog() === "search" && dialog.set("none")} />
    </View>
  );
}

type Tab = "chat" | "issues" | "crons";

const tabs: { tab: Tab; icon: IconName; label: string }[] = [
  { tab: "chat", icon: "chat", label: t("web.channel.tab.chat") },
  { tab: "issues", icon: "issues", label: t("web.channel.tab.issues") },
  { tab: "crons", icon: "clock", label: t("web.channel.tab.crons") },
];

type HeaderOverlay = "none" | "threads" | "pins";

/** Fold secondary channel tabs into the h-11 header on wide viewports (>= 960px) when the main pane has room without truncation. */
function isWideChannelHead(viewportWidth: number, mainPaneWidth: number, searchOpen: boolean): boolean {
  if (viewportWidth < 960) return false;
  if (mainPaneWidth <= 0) return true;
  return mainPaneWidth >= (searchOpen ? 760 : 560);
}

/** Built again for each channel (Keyed): its tab and search start over in another one. */
function ChannelMain(props: { channel: Channel | undefined; point: number | undefined; onDrawer: () => void }) {
  const router = useRouter();
  const settingsQueryState = useQuery(settingsQuery);
  const lacks = computed(() => {
    const readiness = ready(settingsQueryState, undefined)?.readiness.orchestrator;
    return readiness?.ready === false ? fixOf(readiness.missing) : undefined;
  });
  const tab = signal<Tab>("chat");
  const overlay = signal<HeaderOverlay>("none");
  const threadsOpen = () => overlay() === "threads";
  const pinsOpen = () => overlay() === "pins";
  const search = signal<string | undefined>(undefined);
  const settings = signal(false);
  const paneActive = useActive();
  effect(() => {
    if (!paneActive()) {
      overlay.set("none");
      settings.set(false);
    }
  });
  // ⌘F opens the channel's search; Esc closes it while it is open.
  const searchOpen = computed(() => search() !== undefined);
  effect(() => {
    if (!paneActive()) return;
    return keymap.bind(
      "mod+f",
      () => {
        search.set(untracked(search) ?? "");
        tab.set("chat");
      },
      { when: "always" },
    );
  });
  effect(() => {
    if (!paneActive() || !searchOpen()) return;
    return keymap.bind(
      "escape",
      () => {
        if (hasOpenModal() || layers.entries().length > 0) return;
        search.set(undefined);
      },
      { when: "always" },
    );
  });
  const membersOpen = signal(false);
  effect(() => {
    if (!paneActive()) membersOpen.set(false);
  });
  effect(() => {
    if (!paneActive() || !membersOpen()) return;
    const handle = layers.open({
      kind: "floating",
      name: "channel-members",
      outside: () => membersOpen.set(false),
      escape: () => membersOpen.set(false),
    });
    const offEsc = keymap.bind("escape", () => handle.escape(), { when: "always" });
    return () => {
      offEsc();
      handle.close();
    };
  });
  const mainWidth = signal(0);
  const wideHead = computed(() => isWideChannelHead(windowSize().width, mainWidth(), search() !== undefined));
  const tabItems = createMemo(() =>
    (props.channel?.type === "direct" ? tabs.filter((entry) => entry.tab === "chat") : tabs).map((e) => ({
      value: e.tab,
      label: e.label,
      icon: e.icon,
    })),
  );
  const name = () => channelName(props.channel);
  useChannelReportPlayback(() => props.channel?.id);
  const about = () =>
    [props.channel?.description, props.channel?.repo ? t("web.channel.defaultRepo", { repo: props.channel.repo }) : ""].filter(Boolean).join(" · ");
  const moreItems = computed<MoreItem[]>(() => {
    const c = props.channel;
    if (!c) return [];
    const items: MoreItem[] = [];
    if (c.type === "channel") {
      items.push({
        key: "threads",
        label: t("web.channel.threadList.title"),
        icon: "thread",
        onSelect: () => overlay.set("threads"),
      });
    }
    items.push({
      key: "pins",
      label: t("web.channel.pins.open"),
      icon: "pin",
      onSelect: () => overlay.set("pins"),
    });
    items.push({
      key: "members",
      label: t("web.channel.members.open"),
      icon: "agents",
      onSelect: () => {
        const next = !untracked(membersOpen);
        membersOpen.set(next);
        if (next) tab.set("chat");
      },
    });
    items.push({
      key: "listen-reports",
      label: listenToReports() ? t("web.channel.listenReportsActive") : t("web.channel.listenReports"),
      icon: "audio",
      onSelect: () => setListenToReports(!untracked(listenToReports)),
    });
    items.push({
      key: "export-markdown",
      label: t("web.shell.chat.copyMarkdown"),
      icon: "copy",
      onSelect: () => {
        const ch = props.channel;
        if (!ch) return;
        const msgs = followed.get(ch.id).messages.filter((m) => m.deleted === undefined);
        const lines: string[] = [`# ${channelLabel(ch)}`, ""];
        for (const m of msgs) {
          const author = isHumanParticipant(m.from) ? t("web.channel.messages.user") : m.name;
          lines.push(`### ${author} (${workbenchClock(m.at)})`, "", m.text, "");
        }
        void Clipboard.writeText(lines.join("\n"));
        toast(t("web.base.rich.copied"), "info");
      },
    });
    items.push({ key: "settings", label: t("web.channel.settings"), icon: "settings", onSelect: () => settings.set(true) });
    return items;
  });
  const liveVoice = useLiveVoice({
    id: () => `channel-${props.channel?.id ?? "general"}`,
    onError: (why) => toast(why, "bad"),
  });
  return (
    <View
      accessibilityLabel={channelLabel(props.channel)}
      testID="channel-main"
      onLayout={(e) => {
        const w = Math.floor(e.bounds.size.width);
        if (w > 0 && w !== untracked(mainWidth)) mainWidth.set(w);
      }}
      class="min-w-0 flex-1"
    >
      <View testID="channel-head" desktop={{ windowDrag: true }} class="h-11 shrink-0 flex-row items-center gap-2 border-b border-line px-3.5">
        <If when={!md()}>
          <BarButton icon="chat" size={16} label={t("web.channel.channels")} testid="channels-drawer" onPress={() => props.onDrawer()} />
        </If>
        <ChannelAvatar channel={props.channel} size={24} />
        <View class="min-w-0 flex-1 flex-row items-center gap-2 overflow-hidden">
          <View
            class="min-w-0 shrink"
            tooltip={
              <If when={props.channel?.default === true}>
                <Bubble text={t("web.channel.defaultHint")} />
              </If>
            }
          >
            <Text role="header" class="truncate text-sm font-semibold text-ink">
              {name()}
            </Text>
          </View>
          <If when={about()}>
            <Text class="min-w-0 flex-1 truncate text-xs text-muted">{about()}</Text>
          </If>
        </View>
        <If when={wideHead()}>
          <View testID="channel-head-tabs" class="shrink-0 flex-row items-center gap-2">
            <View class="h-4 w-px shrink-0 bg-line" />
            <Tabs look="pills" label={t("web.channel.inChannel")} value={tab()} onChange={(v) => tab.set(v)} items={tabItems()} />
            <View class="h-4 w-px shrink-0 bg-line" />
          </View>
        </If>
        <View class="shrink-0 flex-row items-center gap-1">
          <If when={search() !== undefined}>
            <View class="mr-1 w-56">
              <TextInput
                testID="message-search"
                autoFocus
                value={search() ?? ""}
                onInput={(v) => search.set(v)}
                placeholder={t("web.channel.findHint")}
                accessibilityLabel={t("web.channel.find")}
              />
            </View>
          </If>
          <If when={listenToReports()}>
            <View
              role="button"
              testID="channel-listen-reports-pill"
              accessibilityLabel={t("web.channel.listenReportsActive")}
              tooltip={<Bubble text={t("web.channel.listenReportsActive")} />}
              onPress={() => setListenToReports(false)}
              class="h-6 shrink-0 flex-row items-center gap-1 rounded-full bg-selected px-2 hover:bg-hover"
            >
              <Icon name="audio" size={12} tone="accent" />
              <Text class="text-2xs font-medium text-accent">{t("web.channel.listenReports")}</Text>
            </View>
          </If>
          <BarButton
            icon="record"
            size={14}
            testid="channel-live-voice"
            label={t("web.voice.voice.section.label")}
            pressed={liveVoice.active()}
            disabled={liveVoice.busy()}
            onPress={() => void (liveVoice.active() ? liveVoice.stop() : liveVoice.start())}
          />
          <BarButton
            icon="search"
            size={16}
            testid="message-search-toggle"
            label={t("web.channel.findMessages")}
            pressed={search() !== undefined}
            onPress={() => {
              search.set(search() === undefined ? "" : undefined);
              tab.set("chat");
            }}
          />
          <If when={moreItems().length > 0}>
            <MoreMenu label={t("web.channel.more.label")} testid="channel-more-menu" items={moreItems()} />
          </If>
        </View>
      </View>
      <If when={!wideHead()}>
        <View testID="channel-subbar-tabs" class="shrink-0 border-b border-line px-4">
          <Tabs look="line" label={t("web.channel.inChannel")} value={tab()} onChange={(v) => tab.set(v)} items={tabItems()} />
        </View>
      </If>
      <If when={tab() === "chat"}>
        <View class="relative min-h-0 flex-1 flex-row">
          <FileDrop channel={props.channel}>
            <MessageList
              channel={props.channel}
              filter={search()}
              point={props.point}
              unavailable={lacks() !== undefined}
              onClearSearch={() => search.set(undefined)}
              emptyText={t("web.channel.empty", { label: channelLabel(props.channel) })}
              starters
            />
            <Composer
              channel={props.channel}
              unavailable={lacks()}
              placeholder={t(lacks() ? "web.channel.sendToPeople" : "web.channel.sendTo", { label: channelLabel(props.channel) })}
            />
          </FileDrop>
          <If when={membersOpen() ? props.channel : undefined}>
            {(c) => (
              <View testID="members-overlay" class="absolute inset-0 z-20">
                <View testID="members-backdrop" class="absolute inset-0" onPress={() => membersOpen.set(false)} />
                <View class="absolute top-2 right-2 bottom-2 w-64 overflow-hidden rounded-xl border border-line bg-elevated shadow-float">
                  <Members channel={c()} onClose={() => membersOpen.set(false)} />
                </View>
              </View>
            )}
          </If>
        </View>
      </If>
      <If when={props.channel}>
        {(c) => (
          <>
            <If when={tab() === "issues"}>
              <ChannelIssues channel={c()} />
            </If>
            <If when={tab() === "crons"}>
              <Crons
                channel={c()}
                onExample={(text) => {
                  tab.set("chat");
                  // After the chat tab has mounted its composer, which ignores words put in before it was there.
                  setTimeout(() => prefillComposer(c().id, text), 0);
                }}
              />
            </If>
            <Dialog
              open={threadsOpen() && c().type === "channel"}
              onClose={() => overlay.set("none")}
              title={t("web.channel.threadList.title")}
              size="sm"
              height="fixed"
              scroll={false}
              testid="threads-dialog"
            >
              <View class="min-h-0 flex-1 p-3">
                <ThreadList channel={c()} onPick={() => overlay.set("none")} />
              </View>
            </Dialog>
            <Dialog
              open={pinsOpen()}
              onClose={() => overlay.set("none")}
              title={t("web.channel.pins.title")}
              size="sm"
              height="fixed"
              scroll={false}
              testid="pins-dialog"
            >
              <View class="min-h-0 flex-1 p-3">
                <Pins channel={c()} onPick={() => overlay.set("none")} />
              </View>
            </Dialog>
            <ChannelSettingsDialog channel={c()} open={settings()} onClose={() => settings.set(false)} onGone={() => router.navigate("/chat")} />
          </>
        )}
      </If>
    </View>
  );
}
