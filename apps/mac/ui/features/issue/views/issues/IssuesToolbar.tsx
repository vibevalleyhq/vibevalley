import { Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import { IssueScopeValues, IssueStatusValues } from "@vibevalley/protocol";

import { Button } from "../../../../design/Button";
import { SearchField, Select } from "../../../../design/Field";
import { Icon } from "../../../../design/Icon";
import { IconButton } from "../../../../design/IconButton";
import { PageHeader } from "../../../../design/layout";
import { motionClass } from "../../../../design/motion";
import { Popover } from "../../../../design/Popover";
import { Segmented } from "../../../../design/Segmented";
import { CountPill } from "../../../../design/Tag";
import { Bubble } from "../../../../design/Tip";
import { useMinWidth, useWidthBelow } from "../../../../infra/base/viewport";
import { useBoardSlice } from "../../../../infra/frame";
import { createMemo } from "../../../../infra/solid";
import { type BoardCard, type BoardFilter, cardAgent, cardRepo, filterAny, noFilter } from "../../model/cards";
import { type BoardLook, boardViews, encodeActorRef, viewLabel } from "../../model/display";
import { useNameOf } from "../../model/history";
import { isSelfOwner, OWNER_ME } from "../../model/meta";
import { DisplayMenu } from "../DisplayMenu";
import { useOwnerLabel } from "../IssueMetaControls";

export function IssuesToolbar(props: {
  filter: BoardFilter;
  cards: BoardCard[];
  shown: number;
  onFilter: (f: BoardFilter) => void;
  look: BoardLook;
  onLook: (l: BoardLook) => void;
  refreshing: boolean;
  onRefresh: () => void;
  onNew: () => void;
  onShortcuts: () => void;
  hideClear?: boolean | undefined;
  onSearchSubmit?: (() => void) | undefined;
}) {
  const nameOf = useNameOf();
  const repos = createMemo(() => [...new Set(props.cards.map(cardRepo).filter((p): p is string => !!p))].toSorted());
  const agents = createMemo(() =>
    [...new Set(props.cards.map(cardAgent).filter((a): a is string => !!a))].toSorted((a, b) => nameOf()(a).localeCompare(nameOf()(b))),
  );
  const board = useBoardSlice();
  // The server ranks the workspace's tags (`BoardSummary.tags`).
  const tags = createMemo(() => board()?.boardSummary.tags ?? []);
  const repoOptions = createMemo(() => [...new Set([...repos(), ...(props.filter.repo ? [props.filter.repo] : [])])].map((p) => ({ value: p, label: p })));
  const agentOptions = createMemo(() =>
    [...new Set([...agents(), ...(props.filter.agent ? [props.filter.agent] : [])])].map((a) => ({ value: a, label: nameOf()(a) })),
  );
  const tagOptions = createMemo(() => [...new Set([...tags(), ...(props.filter.tag ? [props.filter.tag] : [])])].map((tag) => ({ value: tag, label: tag })));
  const statusOptions = createMemo(() => {
    const base: { value: string; label: string }[] = IssueStatusValues.map((s) => ({ value: s, label: t(`shared.status.${s}`) }));
    if (props.filter.status === "todo,in_progress") {
      return [{ value: "todo,in_progress", label: t("web.issue.page.todoAndInProgress") }, ...base];
    }
    return base;
  });
  const scopeOptions = createMemo(() =>
    IssueScopeValues.map((s) => ({
      value: s,
      label: t(`shared.scope.${s}`),
    })),
  );
  const isFiltered = createMemo(() => filterAny(props.filter));
  const narrowToolbar = useWidthBelow(768);
  const wideScope = useMinWidth(1240);
  const facetFilterCount = createMemo(
    () =>
      Number(props.filter.repo !== "") +
      Number(props.filter.agent !== "") +
      Number(props.filter.tag !== "") +
      Number(props.filter.status !== "") +
      Number(props.filter.owner !== ""),
  );
  const ownerLabel = useOwnerLabel();
  // Me first, then the other owners the cards have.
  const ownerOptions = createMemo(() => {
    const others = new Map<string, string>();
    for (const c of props.cards) {
      const owner = c.issue.owner;
      if (owner === undefined || isSelfOwner(owner)) continue;
      others.set(encodeActorRef(owner), ownerLabel()(owner));
    }
    return [
      { value: OWNER_ME, label: t("web.issue.owner.mine") },
      ...[...others].map(([value, label]) => ({ value, label })).toSorted((a, b) => a.label.localeCompare(b.label)),
    ];
  });
  const popoverFilterCount = createMemo(() => facetFilterCount() + Number(props.filter.scope !== "all"));

  const filterPopover = () => (
    <Popover
      placement="bottom"
      align="start"
      offset={6}
      popupClass="w-72 gap-2.5 rounded-lg border border-line bg-elevated p-3 shadow-float"
      popupStyle={{ maxWidth: narrowToolbar() ? 240 : 288 }}
      trigger={
        <View
          testID="issue-filter-popover"
          role="button"
          accessibilityLabel={t("web.issue.page.filter")}
          class={`h-7 shrink-0 flex-row items-center gap-1.5 rounded-md border border-line px-2.5 ${
            popoverFilterCount() > 0 ? "bg-selected" : "bg-page hover:bg-hover"
          } ${motionClass("transition-transform duration-120 ease-out")} active:translate-y-px`}
        >
          <Icon name="filter" size={14} tone={popoverFilterCount() > 0 ? "accent" : "muted"} />
          <Text class="whitespace-nowrap text-sm text-ink">{t("web.issue.page.filter")}</Text>
          <If when={popoverFilterCount() > 0}>
            <CountPill count={popoverFilterCount()} active />
          </If>
        </View>
      }
    >
      <View testID="issue-filter-popover-menu" accessibilityLabel={t("web.issue.page.filter")} class="gap-2.5">
        <View class="gap-1">
          <Text class="text-xs font-medium text-muted">{t("web.issue.scope.label")}</Text>
          <Segmented
            label={t("web.issue.scope.label")}
            testid="issue-scope"
            block
            value={props.filter.scope}
            onChange={(scope) => props.onFilter({ ...props.filter, scope })}
            options={scopeOptions()}
          />
        </View>
        <View class="gap-1">
          <Text class="text-xs font-medium text-muted">{t("web.issue.page.byRepo")}</Text>
          <Select
            size="control"
            class="w-full"
            label={t("web.issue.page.byRepo")}
            testid="filter-repo"
            filter
            searchable={repoOptions().length > 6}
            value={props.filter.repo}
            placeholder={t("web.issue.page.allRepos")}
            options={repoOptions()}
            onChange={(repo) => props.onFilter({ ...props.filter, repo })}
          />
        </View>
        <View class="gap-1">
          <Text class="text-xs font-medium text-muted">{t("web.issue.page.byHelper")}</Text>
          <Select
            size="control"
            class="w-full"
            label={t("web.issue.page.byHelper")}
            testid="filter-agent"
            filter
            searchable={agentOptions().length > 6}
            value={props.filter.agent}
            placeholder={t("web.issue.page.allHelpers")}
            options={agentOptions()}
            onChange={(agent) => props.onFilter({ ...props.filter, agent })}
          />
        </View>
        <View class="gap-1">
          <Text class="text-xs font-medium text-muted">{t("web.issue.tags.byTag")}</Text>
          <Select
            size="control"
            class="w-full"
            label={t("web.issue.tags.byTag")}
            testid="filter-tag"
            filter
            searchable={tagOptions().length > 6}
            value={props.filter.tag}
            placeholder={t("web.issue.tags.allTags")}
            options={tagOptions()}
            onChange={(tag) => props.onFilter({ ...props.filter, tag })}
          />
        </View>
        <View class="gap-1">
          <Text class="text-xs font-medium text-muted">{t("web.issue.owner.label")}</Text>
          <Select
            size="control"
            class="w-full"
            label={t("web.issue.owner.label")}
            testid="filter-owner"
            filter
            searchable={ownerOptions().length > 6}
            value={props.filter.owner}
            placeholder={t("web.issue.owner.anyone")}
            options={ownerOptions()}
            onChange={(owner) => props.onFilter({ ...props.filter, owner })}
          />
        </View>
        <View class="gap-1">
          <Text class="text-xs font-medium text-muted">{t("web.issue.page.byStatus")}</Text>
          <Select
            size="control"
            class="w-full"
            label={t("web.issue.page.byStatus")}
            testid="filter-status"
            filter
            value={props.filter.status}
            placeholder={t("web.issue.page.allStatuses")}
            options={statusOptions()}
            onChange={(status) => props.onFilter({ ...props.filter, status, ...(status ? { scope: "all" } : {}) })}
          />
        </View>
        <If when={isFiltered()}>
          <View class="flex-row items-center justify-between gap-2 border-t border-line pt-2">
            <Text class="text-xs text-muted tabular-nums">{t("web.issue.page.shown", { shown: props.shown, of: props.cards.length })}</Text>
            <Button size="compact" tone="quiet" testID="filter-popover-clear" onPress={() => props.onFilter(noFilter)}>
              {t("web.issue.page.clear")}
            </Button>
          </View>
        </If>
      </View>
    </Popover>
  );

  const viewSwitcher = () => (
    <Segmented
      label={t("web.issue.page.view")}
      testid="issue-view"
      value={props.look.view}
      onChange={(view) => props.onLook({ ...props.look, view })}
      options={boardViews.map((v) => ({ value: v, label: viewLabel[v] }))}
    />
  );

  const refreshButton = () => (
    <View
      role="button"
      testID="issue-refresh"
      accessibilityLabel={props.refreshing ? t("web.issue.page.refreshing") : t("web.issue.page.refresh")}
      accessibilityState={{ busy: props.refreshing }}
      tooltip={<Bubble text={props.refreshing ? t("web.issue.page.refreshing") : t("web.issue.page.refresh")} />}
      onPress={() => props.onRefresh()}
      class={`h-7 w-7 shrink-0 flex-row items-center justify-center rounded-md border border-line ${
        props.refreshing ? "bg-selected" : "bg-page hover:bg-hover"
      } ${motionClass("transition-transform duration-120 ease-out")} active:translate-y-px focus-visible:outline-2 focus-visible:outline-focus`}
    >
      <If when={props.refreshing} else={<Icon name="refresh" size={14} tone="muted" />}>
        <View testID="issue-syncing" class={motionClass("animate-spin")}>
          <Icon name="refresh" size={14} tone="water" />
        </View>
      </If>
    </View>
  );

  const shortcutsButton = () => (
    <IconButton testid="issue-shortcuts-open" icon="command" size={14} label={`${t("web.base.shortcuts.title")} (?)`} onClick={props.onShortcuts} />
  );

  const newButton = () => (
    <View class="shrink-0" tooltip={<Bubble text={`${t("web.issue.new.title")} (C)`} />}>
      <Button tone="primary" icon="add" testID="issue-toolbar-new" onPress={props.onNew}>
        {t("web.issue.new.card")}
      </Button>
    </View>
  );

  const clearButton = () => (
    <If when={isFiltered()}>
      <View
        role="button"
        testID="filter-clear"
        onPress={() => props.onFilter(noFilter)}
        class={`h-7 shrink-0 flex-row items-center rounded-md px-2 ${motionClass("transition-transform duration-120 ease-out")} hover:bg-hover active:translate-y-px`}
      >
        <Text class="whitespace-nowrap text-xs font-medium text-muted underline">{t("web.issue.page.clear")}</Text>
      </View>
    </If>
  );

  return (
    <If
      when={!narrowToolbar()}
      else={
        <View testID="issues-toolbar" desktop={{ windowDrag: true }} class="shrink-0 flex-col border-b border-line bg-page px-4">
          <View class="h-10 flex-row items-center gap-1.5">
            <SearchField
              testid="issue-search"
              clearTestid="issue-search-clear"
              value={props.filter.query}
              onInput={(query) => props.onFilter({ ...props.filter, query })}
              onSubmit={props.onSearchSubmit}
              placeholder={t("web.issue.page.find")}
              label={t("web.issue.page.findLabel")}
              class="min-w-0 flex-1"
            />
            {filterPopover()}
            {clearButton()}
            {refreshButton()}
            {newButton()}
          </View>
          <View class="h-9 flex-row items-center justify-between gap-2 border-t border-line">
            <View class="min-w-0 shrink-0">{viewSwitcher()}</View>
            <View class="shrink-0 flex-row items-center gap-1.5">
              <DisplayMenu look={props.look} onChange={props.onLook} />
              {shortcutsButton()}
            </View>
          </View>
        </View>
      }
    >
      <PageHeader
        testid="issues-toolbar"
        class="bg-page"
        right={
          <>
            {viewSwitcher()}
            <DisplayMenu look={props.look} onChange={props.onLook} />
            {refreshButton()}
            {shortcutsButton()}
            {newButton()}
          </>
        }
      >
        <SearchField
          testid="issue-search"
          clearTestid="issue-search-clear"
          value={props.filter.query}
          onInput={(query) => props.onFilter({ ...props.filter, query })}
          onSubmit={props.onSearchSubmit}
          placeholder={t("web.issue.page.find")}
          label={t("web.issue.page.findLabel")}
          class="min-w-20 max-w-60 flex-1"
        />
        {filterPopover()}
        <If when={wideScope() && isFiltered() && props.hideClear !== true}>
          <Text class="shrink-0 whitespace-nowrap text-xs text-muted tabular-nums">
            {t("web.issue.page.shown", { shown: props.shown, of: props.cards.length })}
          </Text>
        </If>
        <If when={props.hideClear !== true}>{clearButton()}</If>
      </PageHeader>
    </If>
  );
}
