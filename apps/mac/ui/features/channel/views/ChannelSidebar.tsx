import { Clipboard, computed, keymap, Scroll, signal, Text, View } from "nsh";
import { MenuItem } from "nsh/base";

import { t } from "@vibevalley/i18n";
import { type Agent, type Channel, isHumanParticipant, type SessionView } from "@vibevalley/protocol";

import { OrchestratorFace } from "../../../design/domain/Face";
import { Icon } from "../../../design/Icon";
import { ActiveBar, Kbd, SidebarSection } from "../../../design/layout";
import { ContextMenu } from "../../../design/Menu";
import { motionClass } from "../../../design/motion";
import { Popover } from "../../../design/Popover";
import { Segmented } from "../../../design/Segmented";
import { type DotTone } from "../../../design/Tag";
import { Bubble } from "../../../design/Tip";
import { toast } from "../../../design/toasts";
import { mix, tone } from "../../../design/tone";
import { createAct } from "../../../infra/act";
import { useAgent, useOrchestrators } from "../../../infra/agents";
import { api } from "../../../infra/api";
import { useNow } from "../../../infra/base/dom";
import { channelTime } from "../../../infra/base/format";
import { useViewport } from "../../../infra/base/viewport";
import { orchestratorMood, type OrchestratorMood, useCollabSlice, useSessionsSlice } from "../../../infra/frame";
import { ready, settingsQuery, useAgents, useQuery, useRuntimes } from "../../../infra/query";
import { fixOf } from "../../../infra/readiness";
import { useRouter } from "../../../infra/router";
import { runsHref } from "../../agent";
import { useMarkedChat } from "../model/marks";
import { archivedOf, type ChatFilter, channelName, chatPath, directPeerOf, sidebarChannelsOf, unreadTotal, unreadUnder } from "../model/places";
import { Count, Dot, dutyShort, HelperFace, orchestratorDotTone, phaseDot, sessionPhaseText } from "./presence";
import { switcher } from "./QuickSwitcher";

export const orchestratorMoodLabels: Record<OrchestratorMood, string> = {
  idle: t("web.channel.mood.idle"),
  listening: t("web.channel.mood.listening"),
  thinking: t("web.channel.mood.thinking"),
  speaking: t("web.channel.mood.speaking"),
  unavailable: t("web.channel.mood.unavailable"),
};

const channelAvatarTones = ["accent", "water", "leaf", "wheat", "berry"] as const;
type ChannelAvatarTone = (typeof channelAvatarTones)[number];
const channelAvatarInk: Record<ChannelAvatarTone, "accent" | "water" | "ok-ink" | "warn-ink" | "berry"> = {
  accent: "accent",
  water: "water",
  leaf: "ok-ink",
  wheat: "warn-ink",
  berry: "berry",
};

function channelAvatarTone(channel: Channel | undefined) {
  const seed = channel?.id ?? channel?.name ?? "";
  let hash = 0;
  for (let i = 0; i < seed.length; i += 1) {
    hash = (hash * 31 + seed.charCodeAt(i)) >>> 0;
  }
  return channelAvatarTones[hash % channelAvatarTones.length] ?? "accent";
}

/** A square icon button of the chat's bars (VibeValley's channelIconButtonStyles). */
export function BarButton(props: {
  icon: Parameters<typeof Icon>[0]["name"];
  label: string;
  onPress: () => void;
  size?: 12 | 14 | 16 | 20;
  compact?: boolean;
  pressed?: boolean;
  disabled?: boolean;
  testid?: string;
}) {
  const box = () => (props.compact === true ? "h-6 w-6" : "h-7 w-7");
  const iconSize = () => props.size ?? (props.compact === true ? 14 : 16);
  return (
    <View
      role="button"
      testID={props.testid}
      accessibilityLabel={props.label}
      accessibilityState={props.pressed === undefined ? undefined : { selected: props.pressed }}
      tooltip={<Bubble text={props.label} />}
      disabled={props.disabled}
      onPress={() => props.onPress()}
      class={`${box()} shrink-0 items-center justify-center rounded-md hover:bg-hover ${
        props.pressed === true ? "bg-selected" : ""
      } ${props.disabled === true ? "opacity-50" : "active:translate-y-px"}`}
    >
      <Icon name={props.icon} size={iconSize()} tone={props.pressed === true ? "ink" : "muted"} />
    </View>
  );
}

export function ChannelAvatar(props: { channel: Channel | undefined; size?: number | undefined; dot?: DotTone | undefined }) {
  const orchestrators = useOrchestrators();
  const size = () => props.size ?? 36;
  const peerId = () => directPeerOf(props.channel);
  const isOrchestrator = () => {
    const id = peerId();
    return id !== undefined && orchestrators().some((a) => a.id === id);
  };
  const badgeTone = () => channelAvatarTone(props.channel);
  const glyph = () => {
    const label = channelName(props.channel).replace(/^#/u, "").trim();
    const first = Array.from(label)[0];
    return size() >= 32 && first ? `#${first.toUpperCase()}` : "#";
  };
  return (
    <If
      when={props.channel?.type === "direct"}
      else={
        <View
          testID="channel-avatar-tile"
          class="relative shrink-0 items-center justify-center rounded-md"
          style={{ width: size(), height: size(), backgroundColor: mix(badgeTone(), 0.16) }}
        >
          <Text class={`font-semibold ${size() >= 32 ? "text-xs" : "text-sm"}`} style={{ color: tone(channelAvatarInk[badgeTone()]) }}>
            {glyph()}
          </Text>
        </View>
      }
    >
      <View class="relative shrink-0" style={{ width: size(), height: size() }}>
        <If when={isOrchestrator()} else={<HelperFace agent={peerId() ?? ""} size={size()} />}>
          <OrchestratorFace size={size()} agent={peerId()} />
        </If>
        <If when={props.dot}>
          {(tone) => (
            <View class="absolute -right-0.5 -bottom-0.5">
              <Dot tone={tone()} size={size() >= 32 ? 7 : 5} />
            </View>
          )}
        </If>
      </View>
    </If>
  );
}

export function Sidebar(props: { channel: Channel | undefined; thread: Channel | undefined; onNew: () => void; onSearch: () => void; onPick: () => void }) {
  const collab = useCollabSlice();
  const router = useRouter();
  const chat = useMarkedChat();
  const settings = useQuery(settingsQuery);
  const filter = signal<ChatFilter>("all");
  const menuOpen = signal(false);
  const items = computed(() => sidebarChannelsOf(chat(), filter()));
  const categoryGroups = computed(() => {
    const list = items();
    const uncategorized: Channel[] = [];
    const byCategory = new Map<string, Channel[]>();
    for (const c of list) {
      const cat = c.category?.trim();
      if (!cat) {
        uncategorized.push(c);
      } else {
        const bucket = byCategory.get(cat);
        if (bucket) bucket.push(c);
        else byCategory.set(cat, [c]);
      }
    }
    return {
      uncategorized,
      groups: [...byCategory.entries()].map(([name, channels]) => ({
        name,
        channels,
      })),
    };
  });
  const archived = computed(() => archivedOf(chat()));
  const totalUnread = computed(() => unreadTotal(collab()?.channelSummary));
  const unreadOf = (c: Channel) => unreadUnder(c, collab()?.channelSummary);
  const archivedUnread = computed(() => archived().reduce((sum, c) => sum + unreadOf(c), 0));
  const lacks = computed(() => {
    const readiness = ready(settings, undefined)?.readiness.orchestrator;
    return readiness?.ready === false ? fixOf(readiness.missing) : undefined;
  });
  const vp = useViewport();
  const go = (c: Channel) => {
    router.navigate(chatPath(c));
    props.onPick();
  };
  return (
    <View accessibilityLabel={t("web.channel.side")} testID="channels-side" class="w-full flex-1 border-r border-line bg-side">
      <View desktop={{ windowDrag: true }} class="h-11 shrink-0 flex-row items-center gap-1.5 border-b border-line px-3.5">
        <Text role="header" class="min-w-0 flex-1 truncate text-sm font-semibold text-ink">
          {t("web.channel.tab.chat")}
        </Text>
        <If when={totalUnread() > 0}>
          <View testID="chat-unread-total">
            <Count n={totalUnread()} />
          </View>
        </If>
        <BarButton
          icon="log"
          size={14}
          compact
          testid="chat-open-runs"
          label={t("web.channel.runsEntry")}
          onPress={() => {
            router.navigate(runsHref());
            props.onPick();
          }}
        />
        <Popover
          open={menuOpen()}
          onOpenChange={(e) => menuOpen.set(e.open)}
          placement="bottom"
          align="end"
          offset={4}
          popupClass="w-56 flex-col overflow-hidden rounded-lg border border-line bg-elevated p-1 shadow-float"
          popupStyle={{ maxHeight: Math.min(352, Math.max(180, Math.round(vp().height * 0.7))) }}
          trigger={
            <View
              testID="chat-new"
              accessibilityLabel={t("web.channel.newChat")}
              // No tip while its menu is open: the bubble would sit over the menu it names.
              tooltip={
                <If when={!menuOpen()}>
                  <Bubble text={t("web.channel.newChat")} />
                </If>
              }
              class={`h-6 w-6 shrink-0 items-center justify-center rounded-md ${motionClass("transition-transform duration-120 ease-out")} hover:bg-hover active:translate-y-px ${
                menuOpen() ? "bg-selected" : ""
              }`}
            >
              <Icon name="add" size={14} tone={menuOpen() ? "ink" : "muted"} />
            </View>
          }
        >
          <View class="min-h-0 shrink gap-0.5">
            <View
              role="menuitem"
              testID="new-channel"
              class="shrink-0 flex-row items-center gap-2 rounded-md px-2 py-1.5 hover:bg-hover"
              onPress={() => {
                menuOpen.set(false);
                props.onNew();
              }}
            >
              <Icon name="chat" size={14} tone="muted" />
              <Text class="min-w-0 flex-1 truncate text-sm text-ink">{t("web.channel.newChannel")}</Text>
            </View>
            <View class="my-1 h-px shrink-0 bg-line" />
            <DirectPicker
              onPicked={(id) => {
                menuOpen.set(false);
                router.navigate(`/chat/${id}`);
                props.onPick();
              }}
            />
          </View>
        </Popover>
      </View>
      <View class="shrink-0 gap-2 px-3 pt-2.5 pb-2">
        <View class="flex-row items-center gap-1.5">
          <View
            role="button"
            testID="switcher-open"
            onPress={() => switcher.show()}
            class={`h-8 min-w-0 flex-1 flex-row items-center gap-2 rounded-md border border-line bg-page px-2.5 ${motionClass("transition-transform duration-120 ease-out")} hover:bg-hover active:translate-y-px`}
          >
            <Icon name="search" size={14} tone="faint" />
            <Text class="min-w-0 flex-1 truncate text-sm text-muted">{t("web.channel.switcher.open")}</Text>
            <Kbd>{keymap.label("mod+j")}</Kbd>
          </View>
          <View
            role="button"
            testID="farm-search-open"
            accessibilityLabel={t("web.channel.findMessages")}
            tooltip={<Bubble text={`${t("web.channel.findMessages")} (${keymap.label("mod+shift+f")})`} />}
            onPress={() => props.onSearch()}
            class={`h-8 w-8 shrink-0 items-center justify-center rounded-md border border-line bg-page ${motionClass("transition-transform duration-120 ease-out")} hover:bg-hover active:translate-y-px`}
          >
            <Icon name="search" size={14} tone="muted" />
          </View>
        </View>
        <Segmented
          block
          testid="chat-filter"
          label={t("web.channel.filter.label")}
          value={filter()}
          onChange={(v) => filter.set(v)}
          options={[
            { value: "all", label: t("web.channel.filter.all") },
            { value: "group", label: t("web.channel.filter.group") },
            { value: "direct", label: t("web.channel.filter.direct") },
          ]}
        />
      </View>
      <Scroll class="flex-1" contentClass="gap-0.5 px-2 pb-2">
        <If when={items().length === 0}>
          <Text testID="chat-empty" class="px-2 py-4 text-center text-xs text-muted">
            {t("web.channel.emptyList")}
          </Text>
        </If>
        <Each of={categoryGroups().uncategorized} key={(c) => c.id}>
          {(c) => <ChannelRow channel={c()} here={c().id === props.channel?.id} unread={unreadOf(c())} lacks={lacks()} onClick={() => go(c())} />}
        </Each>
        <Each of={categoryGroups().groups} key={(g) => g.name}>
          {(group) => {
            const groupUnread = computed(() => group().channels.reduce((sum, c) => sum + unreadOf(c), 0));
            return (
              <SidebarSection
                title={group().name}
                count={group().channels.length}
                collapsedBadge={
                  <If when={groupUnread() > 0}>
                    <Count n={groupUnread()} />
                  </If>
                }
                testID={`side-section-cat-${group().name}`}
                class="mt-2 px-1"
              >
                <Each of={group().channels} key={(c) => c.id}>
                  {(c) => <ChannelRow channel={c()} here={c().id === props.channel?.id} unread={unreadOf(c())} lacks={lacks()} onClick={() => go(c())} />}
                </Each>
              </SidebarSection>
            );
          }}
        </Each>
        <If when={filter() !== "group"}>
          <LocalAgentsSection
            openDirectPeers={
              new Set(
                items()
                  .map((c) => directPeerOf(c))
                  .filter((id): id is string => id !== undefined),
              )
            }
            onOpened={(id) => {
              router.navigate(`/chat/${id}`);
              props.onPick();
            }}
          />
        </If>
        <If when={archived().length > 0}>
          <SidebarSection
            title={t("web.channel.manage.archivedTitle")}
            count={archived().length}
            collapsedBadge={
              <If when={archivedUnread() > 0}>
                <Count n={archivedUnread()} />
              </If>
            }
            closed
            testID="side-section-archived"
            toggleTestID="side-section-toggle"
            class="mt-2 px-1"
            listClass="mt-0.5 gap-0.5"
          >
            <Each of={archived()} key={(c) => c.id}>
              {(c) => <ChannelRow channel={c()} here={c().id === props.channel?.id} unread={unreadOf(c())} lacks={lacks()} onClick={() => go(c())} />}
            </Each>
          </SidebarSection>
        </If>
      </Scroll>
    </View>
  );
}

/** One-click DM entries for available assistants and local coding agents that do not already have an open DM row. */
function LocalAgentsSection(props: { openDirectPeers: ReadonlySet<string>; onOpened: (channelId: string) => void }) {
  const allAgents = useAgents();
  const runtimes = useRuntimes();
  const sessionsSlice = useSessionsSlice();
  const act = createAct((msg) => toast(msg, "bad"));
  const localAgents = computed((): readonly Agent[] => {
    const rtList = ready(runtimes, []);
    const availableRuntimes = new Set(rtList.filter((r) => r.installation.status === "available" && r.stop === "").map((r) => r.id));
    return ready(allAgents, [])
      .filter((a) => {
        if (a.enabled === false) return false;
        if (props.openDirectPeers.has(a.id)) return false;
        if (a.role === "orchestrator") return true;
        if (a.role !== "worker") return false;
        if (rtList.length > 0 && a.mode !== "external" && !availableRuntimes.has(a.runtime)) return false;
        return true;
      })
      .toSorted((a, b) => (a.role === b.role ? 0 : a.role === "orchestrator" ? -1 : 1));
  });
  const isWorking = (agentId: string) => (sessionsSlice()?.sessions ?? []).some((s) => s.profile === agentId && s.phase._tag === "working");
  const open = async (agentId: string) => {
    const id = await act.run(() => api.channel.direct.create({ agent: agentId }));
    if (id !== undefined) props.onOpened(id);
  };
  return (
    <If when={localAgents().length > 0}>
      <SidebarSection
        title={t("web.channel.direct.localAgents")}
        count={localAgents().length}
        testID="side-section-local-agents"
        toggleTestID="side-section-local-agents-toggle"
        class="mt-2 px-1"
        listClass="mt-0.5 gap-0.5"
      >
        <Each of={localAgents()} key={(a) => a.id}>
          {(a) => {
            const isOrc = () => a().role === "orchestrator";
            const working = () => isWorking(a().id);
            const statusText = () =>
              isOrc()
                ? t("web.channel.orchestrator")
                : `${a().runtime} · ${working() ? t("web.channel.direct.localAgentWorking") : t("web.channel.direct.localAgentReady")}`;
            return (
              <View
                role="button"
                testID={`local-agent-${a().id}`}
                accessibilityLabel={t("web.channel.direct.open", { name: a().name })}
                onPress={() => void open(a().id)}
                class="flex-row items-center gap-2.5 rounded-md px-2 py-1.5 hover:bg-hover active:bg-selected"
              >
                <View class="relative size-7 shrink-0">
                  <If when={isOrc()} else={<HelperFace agent={a().id} runtime={a().runtime} size={28} />}>
                    <OrchestratorFace size={28} agent={a().id} />
                  </If>
                  <View class="absolute -right-0.5 -bottom-0.5">
                    <Dot tone={working() ? "leaf" : "muted"} size={6} />
                  </View>
                </View>
                <View class="min-w-0 flex-1">
                  <Text class="truncate text-sm font-medium text-ink">{a().name}</Text>
                  <Text class="truncate text-2xs text-muted">{statusText()}</Text>
                </View>
              </View>
            );
          }}
        </Each>
      </SidebarSection>
    </If>
  );
}

/** The profiles the user can talk with alone, the orchestrators first: picking one opens its direct channel, made the
 * first time. */
function DirectPicker(props: { onPicked: (channel: string) => void }) {
  const all = useAgents();
  const agents = computed(() => [...ready(all, [])].toSorted((a, b) => (a.role === b.role ? 0 : a.role === "orchestrator" ? -1 : 1)));
  const act = createAct((msg) => toast(msg, "bad"));
  const open = async (agent: string) => {
    const id = await act.run(() => api.channel.direct.create({ agent }));
    if (id !== undefined) props.onPicked(id);
  };
  return (
    <Scroll testID="direct-picker" accessibilityLabel={t("web.channel.direct.pick")} class="min-h-0 shrink" contentClass="gap-0.5">
      <Text class="px-2 py-1 text-xs font-semibold text-muted">{t("web.channel.direct.pick")}</Text>
      <If when={all.status() === "success" && agents().length === 0}>
        <Text class="px-2 py-1 text-sm text-muted">{t("web.channel.direct.none")}</Text>
      </If>
      <Each of={agents()} key={(a) => a.id}>
        {(a) => (
          <View
            role="menuitem"
            testID={`direct-${a().id}`}
            class="flex-row items-center gap-2 rounded-md px-2 py-1.5 hover:bg-hover"
            onPress={() => void open(a().id)}
          >
            <If when={a().role === "orchestrator"} else={<HelperFace agent={a().id} runtime={a().runtime} size={20} />}>
              <OrchestratorFace size={20} agent={a().id} />
            </If>
            <Text class="min-w-0 flex-1 truncate text-sm text-ink">{a().name}</Text>
          </View>
        )}
      </Each>
    </Scroll>
  );
}

type PreviewLine = { readonly text: string; readonly tone: "muted" | "accent" | "berry" };

const workerSessionMapCache = new WeakMap<readonly SessionView[], ReadonlyMap<string, SessionView>>();

function workerSessionByProfile(sessions: readonly SessionView[] | undefined): ReadonlyMap<string, SessionView> | undefined {
  if (!sessions || sessions.length === 0) return undefined;
  const cached = workerSessionMapCache.get(sessions);
  if (cached) return cached;
  const map = new Map<string, SessionView>();
  for (const h of sessions) {
    if (h.freeUser === true || h.role !== "worker" || !h.profile) continue;
    if (h.phase._tag === "working") {
      map.set(h.profile, h);
    } else if (h.phase._tag === "failed" && !map.has(h.profile)) {
      map.set(h.profile, h);
    }
  }
  workerSessionMapCache.set(sessions, map);
  return map;
}

function ChannelRow(props: {
  channel: Channel;
  here: boolean;
  unread: number;
  lacks: { readonly words: string; readonly href: string } | undefined;
  onClick: () => void;
}) {
  const sessionsSlice = useSessionsSlice();
  const orchestrators = useOrchestrators();
  const now = useNow();
  const peerId = () => directPeerOf(props.channel);
  const isOrc = () => {
    const id = peerId();
    return id !== undefined && orchestrators().some((a) => a.id === id);
  };
  const peerAgent = useAgent(peerId);
  const mood = computed((): OrchestratorMood => {
    const id = peerId();
    return id !== undefined && isOrc() ? orchestratorMood(sessionsSlice()?.sessions, id, props.lacks === undefined) : "idle";
  });
  const workerSession = computed((): SessionView | undefined => {
    if (props.channel.type !== "direct" || isOrc()) return undefined;
    const id = peerId();
    if (!id) return undefined;
    return workerSessionByProfile(sessionsSlice()?.sessions)?.get(id);
  });
  const dotTone = computed((): DotTone | undefined => {
    if (props.channel.type !== "direct") return undefined;
    if (isOrc()) return orchestratorDotTone(mood());
    const session = workerSession();
    return session ? phaseDot(session.phase) : undefined;
  });
  // A channel nobody has written in has no time: its creation would read as activity.
  const timeText = () => channelTime(props.channel.last?.at, now());
  const preview = computed((): PreviewLine => {
    if (props.channel.type === "direct" && isOrc()) {
      if (mood() === "thinking" || mood() === "speaking") return { text: orchestratorMoodLabels[mood()], tone: "accent" };
    }
    const active = workerSession();
    if (active && active.phase._tag === "working") {
      return { text: sessionPhaseText(active, now()), tone: "accent" };
    }
    const last = props.channel.last;
    if (last) {
      const body = last.text.replace(/\s+/gu, " ").trim();
      if (body) {
        const isUser = isHumanParticipant(last.from);
        const who = isUser ? t("web.channel.messages.user") : last.name;
        const formatted = props.channel.type === "channel" ? (who ? `${who}: ${body}` : body) : isUser ? `${who}: ${body}` : body;
        return { text: formatted, tone: "muted" };
      }
    }
    if (props.channel.type === "channel") {
      return { text: props.channel.description || t("web.channel.emptyPreview"), tone: "muted" };
    }
    if (isOrc()) {
      return { text: orchestratorMoodLabels[mood()], tone: "muted" };
    }
    const duty = peerAgent()?.duty;
    return { text: (duty ? dutyShort(duty) : "") || t("web.channel.emptyPreview"), tone: "muted" };
  });
  const quiet = () => props.channel.notify === "none";
  const previewToneClass = () => {
    switch (preview().tone) {
      case "berry":
        return "text-berry";
      case "accent":
        return "text-accent";
      case "muted":
        return "text-muted";
    }
  };
  const copyLabel = () => (props.channel.type === "channel" ? `#${channelName(props.channel)}` : channelName(props.channel));
  return (
    <ContextMenu
      popupClass="min-w-40 rounded-lg border border-line bg-elevated p-1 shadow-float"
      trigger={
        <View
          role="button"
          testID={`channel-row-${props.channel.id}`}
          accessibilityLabel={channelName(props.channel)}
          accessibilityState={{ selected: props.here }}
          onPress={() => props.onClick()}
          class={`relative flex-row items-center gap-2.5 rounded-md px-2 py-2 focus-visible:outline-2 focus-visible:outline-focus ${
            props.here ? "bg-selected" : "hover:bg-hover"
          }`}
        >
          <If when={props.here}>
            <ActiveBar />
          </If>
          <ChannelAvatar channel={props.channel} size={36} dot={dotTone()} />
          <View class="min-w-0 flex-1 gap-0.5">
            <Text class={`truncate text-sm ${props.unread > 0 ? "font-semibold" : "font-medium"} ${quiet() && !props.here ? "text-muted" : "text-ink"}`}>
              {channelName(props.channel)}
            </Text>
            <Text class={`truncate text-xs ${previewToneClass()}`}>{preview().text}</Text>
          </View>
          <View testID="channel-row-meta" class="shrink-0 items-end gap-0.5 self-stretch">
            <View class="h-5 justify-center">
              <If when={timeText()}>{(label) => <Text class="text-2xs text-faint tabular-nums">{label()}</Text>}</If>
            </View>
            <View class="h-4 flex-row items-center gap-1">
              <If when={props.channel.notify === "none"}>
                <View tooltip={<Bubble text={t("web.channel.manage.muted")} />}>
                  <Icon name="hide" size={12} tone="faint" />
                </View>
              </If>
              <If when={props.channel.notify === "mentions"}>
                <Text class="text-2xs text-faint">{t("web.channel.manage.mentionsOnly")}</Text>
              </If>
              <If when={props.unread > 0}>
                <Count n={props.unread} />
              </If>
            </View>
          </View>
        </View>
      }
    >
      <MenuItem
        testID={`channel-ctx-open-${props.channel.id}`}
        onSelect={() => props.onClick()}
        class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-hover"
      >
        <Icon name="chat" size={12} tone="muted" />
        <Text class="text-xs text-ink">{t("web.farm.helper.openChat")}</Text>
      </MenuItem>
      <MenuItem
        testID={`channel-ctx-copy-${props.channel.id}`}
        onSelect={() => {
          const text = copyLabel();
          void Clipboard.writeText(text);
          toast(text);
        }}
        class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-hover"
      >
        <Icon name="copy" size={12} tone="muted" />
        <Text class="text-xs text-ink">{`${t("web.base.rich.copy")} ${copyLabel()}`}</Text>
      </MenuItem>
    </ContextMenu>
  );
}
