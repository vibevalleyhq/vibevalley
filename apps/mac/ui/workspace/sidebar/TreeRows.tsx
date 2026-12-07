import { Clipboard, computed, signal, Text, View, type ViewRef } from "nsh";
import { Button, MenuItem, MenuSeparator } from "nsh/base";

import { t } from "@vibevalley/i18n";

import { Icon } from "../../design/Icon";
import { ActiveBar } from "../../design/layout";
import { Menu } from "../../design/Menu";
import { menuRowClass } from "../../design/MenuRow";
import { motionClass, popupTransition } from "../../design/motion";
import { homeRelativePath, middleEllipsis } from "../../design/textOverflow";
import { Bubble } from "../../design/Tip";
import { api, background } from "../../infra/api";
import { act } from "../../infra/bridge";
import { useVdpNode } from "../../infra/vdpProbe";
import { menuPopupClass, menuSeparatorClass, ShellIconButton } from "../chrome";
import { RepoContextMenu } from "./ContextMenus";
import {
  formatSessionTooltip,
  formatSummaryTooltip,
  INDENT_STEP,
  isRepoExpandable,
  repoFoldKey,
  ROW_BASE_PAD,
  rowClass,
  summarizeRepo,
  type RepoNode,
  type RepoSessionItem,
  type SidebarTreeCtx,
} from "./model";
import { CollapsedSummary, TabIconStatus } from "./StatusWidgets";

function SessionRow(props: { session: RepoSessionItem; ctx: SidebarTreeCtx }) {
  const rowKey = () => `sess:${props.session.id}`;
  const isSelected = computed(() => props.session.active);
  const isHovered = () => props.ctx.hoveredKey() === rowKey();
  const isMenuOpen = () => props.ctx.openMenuKey() === rowKey();
  const showMenu = computed(() => isHovered() || isMenuOpen());
  const logoSrc = () => props.ctx.engineLogoSrc(props.session.runtime);
  const iconTone = () => (props.session.state === "working" ? "leaf" : isSelected() ? "ink" : "muted");
  const tabMenuDangerClass = "h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-bad-soft focus:bg-bad-soft";

  const openSession = () => {
    if (props.session.tabId !== undefined) {
      act({ type: "activate_tab", path: props.session.tabProjectPath ?? props.session.path, tab_id: props.session.tabId });
      return;
    }
    act({
      type: "new_chat_at",
      path: props.session.path,
      ...(props.session.runtime ? { runtime: props.session.runtime } : {}),
      session_id: props.session.id,
    });
  };

  return (
    <View
      testID={`sidebar-session-row-${props.session.id}`}
      onMouseEnter={() => props.ctx.setHoveredKey(rowKey())}
      onMouseLeave={() => {
        if (props.ctx.hoveredKey() === rowKey()) props.ctx.setHoveredKey(null);
      }}
      tooltip={<Bubble text={formatSessionTooltip(props.session)} />}
      class={rowClass(isSelected())}
      style={{ paddingLeft: ROW_BASE_PAD + INDENT_STEP }}
    >
      <If when={isSelected()}>
        <ActiveBar />
      </If>
      <Button onPress={openSession} class="h-7 min-w-0 flex-1 flex-row items-center gap-1.5 rounded-sm focus-visible:outline-2 focus-visible:outline-focus">
        <TabIconStatus
          statusKey={props.session.tabId ?? props.session.id}
          logoSrc={logoSrc()}
          fallbackIcon="chat"
          iconTone={iconTone()}
          state={props.session.state}
          failed={props.session.failed}
          attention={props.session.attention}
          selected={isSelected()}
          sweepPhase={props.ctx.sweepPhase()}
        />
        <If when={props.session.issueNumber !== undefined}>
          <Text class="shrink-0 font-mono text-2xs font-medium text-muted">{`#${props.session.issueNumber}`}</Text>
        </If>
        <Text class="min-w-0 flex-1 truncate text-sm font-medium text-ink">{props.session.title}</Text>
        <If when={!showMenu() ? props.session.branchBadge : undefined}>
          {(branch) => (
            <View
              testID={`sidebar-session-branch-${props.session.id}`}
              class="max-w-20 shrink-0 flex-row items-center gap-0.5 rounded-sm bg-page/70 px-1 py-px"
            >
              <Icon name="branch" size={9} tone="faint" />
              <Text class="truncate font-mono text-2xs text-muted">{branch()}</Text>
            </View>
          )}
        </If>
      </Button>
      <If when={showMenu()}>
        <Menu
          open={isMenuOpen()}
          onOpenChange={(e) => {
            if (e.open) props.ctx.setOpenMenuKey(rowKey());
            else if (props.ctx.openMenuKey() === rowKey()) props.ctx.setOpenMenuKey(null);
          }}
          placement="bottom"
          align="end"
          offset={4}
          popupClass={`${menuPopupClass} ${motionClass("transition-opacity duration-120 ease-out")}`}
          popupStartingClass={popupTransition("opacity-0")}
          popupEndingClass={popupTransition("opacity-0")}
          trigger={
            <View
              testID={`sidebar-session-more-${props.session.id}`}
              accessibilityLabel={t("web.shell.sidebar.tabMore")}
              tooltip={<Bubble text={t("web.shell.sidebar.tabMore")} />}
              class={`size-5 shrink-0 items-center justify-center rounded-sm ${motionClass("transition-opacity duration-120 ease-out")} hover:bg-selected aria-expanded:bg-selected focus-visible:outline-2 focus-visible:outline-focus`}
            >
              <Icon name="more" size={13} tone="muted" />
            </View>
          }
        >
          <MenuItem
            testID={`sidebar-session-menu-trajectory-${props.session.id}`}
            onSelect={() => act({ type: "open_route", path: `/runs?session=${props.session.id}` })}
            class={menuRowClass}
          >
            <Icon name="log" size={13} tone="muted" />
            <Text class="text-sm text-ink">{t("web.issue.detail.openTrajectory")}</Text>
          </MenuItem>
          <MenuItem
            testID={`sidebar-session-menu-term-${props.session.id}`}
            onSelect={() => act({ type: "new_terminal_at", path: props.session.path })}
            class={menuRowClass}
          >
            <Icon name="terminal" size={13} tone="muted" />
            <Text class="text-sm text-ink">{t("web.shell.sidebar.newTerminalHere")}</Text>
          </MenuItem>
          <MenuItem
            testID={`sidebar-session-menu-reveal-${props.session.id}`}
            onSelect={() => background(api.host.reveal(props.session.path))}
            class={menuRowClass}
          >
            <Icon name="folder" size={13} tone="muted" />
            <Text class="text-sm text-ink">{t("web.shell.sidebar.revealInFinder")}</Text>
          </MenuItem>
          <MenuItem testID={`sidebar-session-menu-copy-${props.session.id}`} onSelect={() => void Clipboard.writeText(props.session.path)} class={menuRowClass}>
            <Icon name="copy" size={13} tone="muted" />
            <Text class="text-sm text-ink">{t("web.shell.sidebar.copyPath")}</Text>
          </MenuItem>
          <If when={props.session.tabId !== undefined}>
            <MenuSeparator class={menuSeparatorClass} />
            <MenuItem
              testID={`sidebar-session-menu-close-${props.session.id}`}
              onSelect={() => {
                if (props.ctx.hoveredKey() === rowKey()) props.ctx.setHoveredKey(null);
                if (props.ctx.openMenuKey() === rowKey()) props.ctx.setOpenMenuKey(null);
                if (props.session.tabId !== undefined) {
                  act({ type: "close_tab_at", path: props.session.tabProjectPath ?? props.session.path, tab_id: props.session.tabId });
                }
              }}
              class={tabMenuDangerClass}
            >
              <Icon name="close" size={13} tone="berry" />
              <Text class="text-sm text-berry">{t("web.shell.sidebar.closeTab")}</Text>
            </MenuItem>
          </If>
        </Menu>
      </If>
    </View>
  );
}

const DEFAULT_VISIBLE_SESSIONS = 8;

export function RepoNodeRow(props: { repo: RepoNode; parentHint?: string | undefined; ctx: SidebarTreeCtx }) {
  const rowKey = () => `repo:${props.repo.path}`;
  const showAllSessions = signal(false);
  const expandable = computed(() => isRepoExpandable(props.repo));
  const expanded = computed(() => props.ctx.isRepoExpanded(props.repo));
  const isHovered = computed(() => props.ctx.hoveredKey() === rowKey());
  const summary = computed(() => summarizeRepo(props.repo));
  const hasActiveSession = computed(() => props.repo.sessions.some((s) => s.active));
  const isRepoSelected = computed(() => props.repo.active && (!expandable() || !expanded() || !hasActiveSession()));
  const visibleSessions = computed(() => {
    const all = props.repo.sessions;
    if (showAllSessions() || all.length <= DEFAULT_VISIBLE_SESSIONS) return all;
    const pinnedIds = new Set(all.filter((s) => s.active || s.tabId !== undefined || s.state === "working" || s.attention).map((s) => s.id));
    const fillLimit = Math.max(0, DEFAULT_VISIBLE_SESSIONS - pinnedIds.size);
    const keepIds = new Set(pinnedIds);
    let filled = 0;
    for (const s of all) {
      if (keepIds.has(s.id)) continue;
      if (filled >= fillLimit) break;
      keepIds.add(s.id);
      filled += 1;
    }
    return all.filter((s) => keepIds.has(s.id));
  });
  const hiddenSessionCount = computed(() => Math.max(0, props.repo.sessions.length - visibleSessions().length));
  const repoTip = () => formatSummaryTooltip(props.repo.path, summary(), expandable() && !expanded());
  let repoRowRef: ViewRef | undefined;
  useVdpNode({
    testId: `sidebar-repo-row-${props.repo.name}`,
    role: "button",
    text: () => props.repo.name,
    getRef: () => repoRowRef,
    onPress: () => {
      if (expandable()) props.ctx.toggleFold(repoFoldKey(props.repo), expanded());
      act({ type: "activate_path", path: props.repo.path });
    },
  });

  return (
    <View testID={`workspace-repo-${props.repo.name}`} class="gap-px py-0.5">
      <RepoContextMenu
        repo={props.repo}
        ctx={props.ctx}
        trigger={
          <View
            ref={(el) => {
              repoRowRef = el;
            }}
            onMouseEnter={() => props.ctx.setHoveredKey(rowKey())}
            onMouseLeave={() => {
              if (props.ctx.hoveredKey() === rowKey()) props.ctx.setHoveredKey(null);
            }}
            tooltip={<Bubble text={repoTip()} />}
            class={`relative min-h-11 flex-row items-start gap-1 rounded-md py-1.5 pr-1.5 ${isRepoSelected() ? "bg-selected" : "hover:bg-hover"}`}
            style={{ paddingLeft: ROW_BASE_PAD }}
          >
            <If when={isRepoSelected()}>
              <ActiveBar />
            </If>
            <Button
              testID={`sidebar-repo-row-${props.repo.name}`}
              onPress={() => {
                if (expandable()) props.ctx.toggleFold(repoFoldKey(props.repo), expanded());
                act({ type: "activate_path", path: props.repo.path });
              }}
              class="min-w-0 flex-1 flex-row items-start gap-1.5 rounded-sm focus-visible:outline-2 focus-visible:outline-focus"
            >
              <View class="mt-0.5 size-4 shrink-0 items-center justify-center">
                <Icon
                  name={props.repo.vibevalley ? "repos" : "folder"}
                  size={14}
                  tone={props.repo.active ? "leaf" : expandable() && expanded() ? "ink" : "muted"}
                />
              </View>
              <View class="min-w-0 flex-1 gap-0.5">
                <View class="min-w-0 flex-row items-center gap-1">
                  <Text class={`shrink truncate text-sm font-semibold ${expandable() && !expanded() && !props.repo.active ? "text-muted" : "text-ink"}`}>
                    {props.repo.name}
                  </Text>
                  <If when={props.parentHint}>{(hint) => <Text class="shrink truncate text-2xs text-faint">{hint()}</Text>}</If>
                </View>
                <Text testID={`sidebar-repo-path-${props.repo.name}`} style={middleEllipsis} class="line-clamp-1 min-w-0 font-mono text-2xs text-faint">
                  {homeRelativePath(props.repo.path)}
                </Text>
              </View>
            </Button>

            <View class="mt-0.5 shrink-0 flex-row items-center gap-0.5">
              <If
                when={isHovered()}
                else={
                  <If
                    when={expandable() && !expanded()}
                    else={
                      <If when={props.repo.branch}>
                        {(branch) => (
                          <View class="max-w-21 shrink flex-row items-center gap-1">
                            <Icon name="branch" size={11} tone="faint" />
                            <Text class="shrink truncate font-mono text-2xs text-muted">{branch()}</Text>
                          </View>
                        )}
                      </If>
                    }
                  >
                    <CollapsedSummary testID={`sidebar-repo-summary-${props.repo.name}`} summary={summary()} />
                  </If>
                }
              >
                <ShellIconButton
                  compact
                  testID={`sidebar-new-chat-repo-${props.repo.name}`}
                  icon="add"
                  size={12}
                  label={t("web.shell.sidebar.newChatHere")}
                  onPress={() => {
                    props.ctx.setFold(repoFoldKey(props.repo), true);
                    act({ type: "new_chat_at", path: props.repo.path });
                  }}
                />
                <ShellIconButton
                  compact
                  testID={`sidebar-new-term-repo-${props.repo.name}`}
                  icon="terminal"
                  size={12}
                  label={t("web.shell.sidebar.newTerminalHere")}
                  onPress={() => act({ type: "new_terminal_at", path: props.repo.path })}
                />
                <If when={props.repo.projectId !== undefined && !props.repo.vibevalley}>
                  <ShellIconButton
                    compact
                    icon="close"
                    size={11}
                    label={t("web.shell.sidebar.closeFolder", { name: props.repo.name })}
                    onPress={() => {
                      if (props.ctx.hoveredKey() === rowKey()) props.ctx.setHoveredKey(null);
                      act({ type: "close_project", id: props.repo.projectId! });
                    }}
                  />
                </If>
              </If>
            </View>
          </View>
        }
      />
      <If when={expandable() && expanded()}>
        <View class="gap-px">
          <Each of={visibleSessions()} key={(s) => s.id}>
            {(s) => <SessionRow session={s()} ctx={props.ctx} />}
          </Each>
          <If when={hiddenSessionCount() > 0 || (showAllSessions() && props.repo.sessions.length > DEFAULT_VISIBLE_SESSIONS)}>
            <Button
              testID={`sidebar-repo-more-sessions-${repoFoldKey(props.repo)}`}
              onPress={() => showAllSessions.set(!showAllSessions())}
              class="h-6 flex-row items-center gap-1 rounded-md pr-2 text-left hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
              style={{ paddingLeft: ROW_BASE_PAD + INDENT_STEP }}
            >
              <Icon name={showAllSessions() ? "moveUp" : "choose"} size={10} tone="faint" />
              <Text class="text-2xs text-faint tabular-nums">
                {showAllSessions() ? t("web.session.hub.hideOlder") : t("web.session.hub.showOlder", { n: hiddenSessionCount() })}
              </Text>
            </Button>
          </If>
        </View>
      </If>
    </View>
  );
}
