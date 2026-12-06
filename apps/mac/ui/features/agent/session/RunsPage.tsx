import { effect, keymap, List, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { Look } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { SearchField } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import { Quiet } from "../../../design/layout";
import { Segmented } from "../../../design/Segmented";
import { CountPill, Dot } from "../../../design/Tag";
import { Bubble } from "../../../design/Tip";
import { mix } from "../../../design/tone";
import { useOrchestrators } from "../../../infra/agents";
import { reasonOf } from "../../../infra/api";
import { Keyed, useNow } from "../../../infra/base/dom";
import { createSelector } from "../../../infra/base/selector";
import { useBoardSlice, useSessionsSlice } from "../../../infra/frame";
import { ready, settingsQuery, useAgents, useQuery } from "../../../infra/query";
import { useLocation, useRouter, useSearch } from "../../../infra/router";
import { createMemo } from "../../../infra/solid";
import { useVdpNode } from "../../../infra/vdpProbe";
import { allSessionsQuery, type RunApprovals, scopeLabel } from "./runs/presentation";
import { RunDetail } from "./runs/RunDetail";
import { RunListRow } from "./runs/RunListRow";
import { buildRunEntries, filterRunEntries, parseRunsSearch, resolveSelectedRun, type RunEntry, runsHref, type RunsScope, runsScopes } from "./runsView";

export { allSessionsQuery, type RunApprovals };

const DEFAULT_RECENT_WORKERS = 10;

type RunListItem =
  | { readonly kind: "header"; readonly key: string; readonly label: string; readonly count: number }
  | { readonly kind: "entry"; readonly key: string; readonly entry: RunEntry }
  | { readonly kind: "toggleOlder"; readonly key: string; readonly hiddenCount: number; readonly expanded: boolean };

export function RunsPage(props: { approvals?: RunApprovals }) {
  useVdpNode({ testId: "runs-page", role: "region" });
  const board = useBoardSlice();
  const sessionsSlice = useSessionsSlice();
  const router = useRouter();
  const location = useLocation();
  const search = useSearch();
  const basePath = () => (location().pathname.startsWith("/dashboard/runs") ? "/dashboard/runs" : "/runs");
  const now = useNow();
  const orchestrators = useOrchestrators();
  const agents = useAgents();
  const sessions = useQuery(allSessionsQuery);
  const settings = useQuery(settingsQuery);
  const orchestratorReady = () => ready(settings, undefined)?.readiness.orchestrator?.ready !== false;

  const query = signal("");
  const showOlderRuns = signal(false);
  const box = signal(0);
  const wide = createMemo(() => box() === 0 || box() >= 768);
  const parsed = createMemo(() => parseRunsSearch(search()));
  const narrowPane = signal<"list" | "detail">(untracked(() => (parsed().session !== undefined ? "detail" : "list")));

  const scope = () => parsed().scope ?? "all";
  const agentFilter = () => parsed().agent;
  const issueFilter = () => parsed().issue;
  const sessionParam = () => parsed().session;

  const allEntries = createMemo(() =>
    buildRunEntries({
      orchestrators: orchestrators(),
      sessions: ready(sessions, []),
      liveSessions: sessionsSlice()?.sessions ?? [],
      issues: board()?.issues ?? [],
      orchestratorReady: orchestratorReady(),
    }),
  );

  const activeCount = createMemo(() => allEntries().filter((e) => e.active).length);

  const filteredEntries = createMemo(() =>
    filterRunEntries(allEntries(), {
      scope: scope(),
      agentId: agentFilter(),
      issueId: issueFilter(),
      query: query(),
    }),
  );

  const hasFilters = createMemo(() => scope() !== "all" || agentFilter() !== undefined || issueFilter() !== undefined || query().trim().length > 0);

  // When unfiltered, group into Active / Assistants / Recent (capped to DEFAULT_RECENT_WORKERS until expanded).
  const listLayout = createMemo((): { readonly items: readonly RunListItem[]; readonly selectable: readonly RunEntry[] } => {
    const entries = filteredEntries();
    if (hasFilters()) {
      return {
        items: entries.map((entry) => ({ kind: "entry", key: `${entry.kind}:${entry.id}`, entry })),
        selectable: entries,
      };
    }

    const active = entries.filter((e) => e.active);
    const orchestrators = entries.filter((e) => !e.active && e.kind === "orchestrator");
    const inactiveWorkers = entries.filter((e) => !e.active && e.kind === "worker");
    const requestedId = sessionParam();
    const selectedBeyondCap = requestedId !== undefined && inactiveWorkers.findIndex((e) => e.id === requestedId) >= DEFAULT_RECENT_WORKERS;
    const expanded = showOlderRuns() || selectedBeyondCap;
    const shownWorkers = expanded ? inactiveWorkers : inactiveWorkers.slice(0, DEFAULT_RECENT_WORKERS);
    const hiddenCount = Math.max(0, inactiveWorkers.length - shownWorkers.length);

    const items: RunListItem[] = [];
    if (active.length > 0) {
      items.push({ kind: "header", key: "sec:active", label: t("web.session.hub.sectionActive"), count: active.length });
      for (const entry of active) items.push({ kind: "entry", key: `${entry.kind}:${entry.id}`, entry });
    }
    if (orchestrators.length > 0) {
      items.push({ kind: "header", key: "sec:orchestrators", label: t("web.session.hub.sectionOrchestrators"), count: orchestrators.length });
      for (const entry of orchestrators) items.push({ kind: "entry", key: `${entry.kind}:${entry.id}`, entry });
    }
    if (shownWorkers.length > 0) {
      items.push({ kind: "header", key: "sec:recent", label: t("web.session.hub.sectionRecent"), count: inactiveWorkers.length });
      for (const entry of shownWorkers) items.push({ kind: "entry", key: `${entry.kind}:${entry.id}`, entry });
      if (hiddenCount > 0 || (expanded && inactiveWorkers.length > DEFAULT_RECENT_WORKERS)) {
        items.push({ kind: "toggleOlder", key: "sec:toggleOlder", hiddenCount, expanded });
      }
    }

    return { items, selectable: [...active, ...orchestrators, ...shownWorkers] };
  });

  const visibleEntries = () => listLayout().selectable;
  const selected = createMemo(() => resolveSelectedRun(filteredEntries(), sessionParam()));
  const isSelectedRun = createSelector(() => selected()?.id);

  const agentById = createMemo(() => new Map(ready(agents, []).map((a) => [a.id, a])));
  const issueById = createMemo(() => new Map<string, NonNullable<ReturnType<typeof board>>["issues"][number]>((board()?.issues ?? []).map((i) => [i.id, i])));
  const lookOf = (entry: RunEntry): Look | undefined => (entry.kind === "worker" ? agentById().get(entry.session.profile ?? "")?.look : undefined);

  const agentFilterName = createMemo(() => {
    const id = agentFilter();
    if (!id) return undefined;
    return agentById().get(id)?.name ?? id;
  });

  const issueFilterLabel = createMemo(() => {
    const id = issueFilter();
    if (!id) return undefined;
    const found = issueById().get(id);
    return found ? `#${found.number} ${found.title}` : id;
  });
  const scopeOptions = createMemo(() =>
    runsScopes.map((item) => ({
      value: item,
      label: scopeLabel(item),
      count: item === "active" && activeCount() > 0 ? activeCount() : undefined,
      countTone: "water" as const,
    })),
  );

  const setScope = (next: RunsScope) => {
    router.navigate(runsHref({ ...parsed(), scope: next }, basePath()), { replace: true });
  };

  const clearAgent = () => {
    router.navigate(runsHref({ ...parsed(), agent: undefined }, basePath()), { replace: true });
  };

  const clearIssue = () => {
    router.navigate(runsHref({ ...parsed(), issue: undefined }, basePath()), { replace: true });
  };

  const clearAllFilters = () => {
    query.set("");
    router.navigate(runsHref({ session: parsed().session }, basePath()), { replace: true });
  };

  const pickEntry = (entry: RunEntry) => {
    router.navigate(runsHref({ ...parsed(), session: entry.id }, basePath()), { replace: true });
    if (!wide()) narrowPane.set("detail");
  };

  // Up/Down arrow navigation across visible runs (only when focus is outside text inputs).
  effect(() => {
    const move = (delta: number) => {
      const list = visibleEntries();
      if (list.length === 0) return false;
      const curId = selected()?.id;
      const idx = curId !== undefined ? list.findIndex((e) => e.id === curId) : -1;
      const nextIdx = idx < 0 ? 0 : (idx + delta + list.length) % list.length;
      const next = list[nextIdx];
      if (next === undefined) return false;
      pickEntry(next);
      return true;
    };
    return keymap.bind({ up: () => move(-1), down: () => move(1) });
  });

  const listPane = () => (
    <View
      testID="runs-list-pane"
      accessibilityLabel={t("web.session.hub.list")}
      class={`min-h-0 flex-col bg-side ${wide() ? "w-76 shrink-0 border-r border-line" : "flex-1"}`}
    >
      <View class="shrink-0 gap-1.5 border-b border-line bg-side px-2.5 py-2">
        <View class="flex-row items-center justify-between gap-2 px-0.5">
          <View class="min-w-0 flex-row items-center gap-1.5">
            <Text class="truncate text-xs font-semibold text-muted">{t("web.session.hub.list")}</Text>
            <If when={sessions.status() !== "pending" || allEntries().length > 0}>
              <CountPill count={filteredEntries().length} />
            </If>
          </View>
          <If when={activeCount() > 0}>
            <View class="h-5 shrink-0 flex-row items-center gap-1 rounded-sm px-1.5" style={{ backgroundColor: mix("water", 0.14) }}>
              <Dot tone="water" size={6} ring={false} />
              <Text class="text-2xs font-medium text-water tabular-nums">{String(activeCount())}</Text>
            </View>
          </If>
        </View>
        <SearchField
          testid="runs-search"
          clearTestid="runs-search-clear"
          clearLabel={t("web.session.hub.clear")}
          value={query()}
          onInput={(v) => query.set(v)}
          placeholder={t("web.session.hub.searchHint")}
          label={t("web.session.hub.search")}
          class="w-full"
        />
        <Segmented testid="runs-scope" label={t("web.session.hub.scopeLabel")} value={scope()} onChange={setScope} options={scopeOptions()} />
        <If when={agentFilterName() !== undefined || issueFilterLabel() !== undefined}>
          <View class="flex-row flex-wrap items-center gap-1.5">
            <If when={agentFilterName()}>
              {(name) => (
                <View testID="runs-filter-agent" class="h-6 max-w-full flex-row items-center gap-1 rounded-full border border-line bg-page pr-1 pl-2">
                  <Text class="min-w-0 shrink truncate text-2xs font-medium text-ink">{t("web.session.hub.filterAgent", { name: name() })}</Text>
                  <View
                    role="button"
                    testID="runs-clear-agent"
                    accessibilityLabel={t("web.session.hub.clear")}
                    tooltip={<Bubble text={t("web.session.hub.clear")} />}
                    onPress={clearAgent}
                    class="size-4 shrink-0 items-center justify-center rounded-full focus-visible:outline-2 focus-visible:outline-focus hover:bg-hover"
                  >
                    <Icon name="close" size={10} tone="muted" />
                  </View>
                </View>
              )}
            </If>
            <If when={issueFilterLabel()}>
              {(label) => (
                <View testID="runs-filter-issue" class="h-6 max-w-full flex-row items-center gap-1 rounded-full border border-line bg-page pr-1 pl-2">
                  <Text class="min-w-0 shrink truncate text-2xs font-medium text-ink">{t("web.session.hub.filterIssue", { label: label() })}</Text>
                  <View
                    role="button"
                    testID="runs-clear-issue"
                    accessibilityLabel={t("web.session.hub.clear")}
                    tooltip={<Bubble text={t("web.session.hub.clear")} />}
                    onPress={clearIssue}
                    class="size-4 shrink-0 items-center justify-center rounded-full focus-visible:outline-2 focus-visible:outline-focus hover:bg-hover"
                  >
                    <Icon name="close" size={10} tone="muted" />
                  </View>
                </View>
              )}
            </If>
          </View>
        </If>
      </View>
      <List
        each={listLayout().items}
        keyExtractor={(item) => item.key}
        estimatedItemSize={72}
        class="min-h-0 flex-1"
        contentClass="gap-0.5 p-1.5"
        empty={() => (
          <View testID="runs-empty" class="gap-2.5 px-2.5 py-6">
            <Quiet>
              {sessions.error() && allEntries().length === 0
                ? reasonOf(sessions.error())
                : sessions.status() === "pending" && allEntries().length === 0
                  ? t("web.base.reading")
                  : hasFilters()
                    ? t("web.session.hub.emptyFiltered")
                    : t("web.session.hub.empty")}
            </Quiet>
            <If when={hasFilters()}>
              <Button size="compact" testID="runs-clear-filters" class="self-start" onPress={clearAllFilters}>
                {t("web.session.hub.clearFilter")}
              </Button>
            </If>
          </View>
        )}
      >
        {(item) => {
          const headerOf = () => {
            const cur = item();
            return cur.kind === "header" ? cur : undefined;
          };
          const toggleOf = () => {
            const cur = item();
            return cur.kind === "toggleOlder" ? cur : undefined;
          };
          const entryOf = () => {
            const cur = item();
            return cur.kind === "entry" ? cur.entry : undefined;
          };
          return (
            <If
              when={headerOf()}
              else={
                <If
                  when={toggleOf()}
                  else={
                    <If when={entryOf()}>
                      {(entry) => (
                        <RunListRow
                          entry={entry()}
                          look={lookOf(entry())}
                          selected={isSelectedRun(entry().id)}
                          now={now()}
                          onSelect={() => pickEntry(entry())}
                        />
                      )}
                    </If>
                  }
                >
                  {(toggle) => (
                    <View
                      role="button"
                      testID="runs-toggle-older"
                      onPress={() => showOlderRuns.set(!toggle().expanded)}
                      class="mt-1 flex-row items-center justify-center gap-1.5 rounded-md border border-line bg-page px-2.5 py-1.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                    >
                      <Icon name={toggle().expanded ? "choose" : "expand"} size={10} tone="muted" />
                      <Text class="text-xs font-medium text-muted tabular-nums">
                        {toggle().expanded ? t("web.session.hub.hideOlder") : t("web.session.hub.showOlder", { n: toggle().hiddenCount })}
                      </Text>
                    </View>
                  )}
                </If>
              }
            >
              {(header) => (
                <View class="flex-row items-center justify-between px-2 pt-2 pb-1">
                  <Text class="text-2xs font-semibold text-faint">{header().label}</Text>
                  <Text class="text-2xs text-faint tabular-nums">{String(header().count)}</Text>
                </View>
              )}
            </If>
          );
        }}
      </List>
    </View>
  );

  const detailPane = () => (
    <View testID="runs-detail-pane" class="min-h-0 min-w-0 flex-1 bg-page">
      <If
        when={selected()}
        else={
          <View class="flex-1 items-center justify-center p-6">
            <Quiet>{allEntries().length === 0 ? t("web.session.hub.empty") : t("web.session.hub.pick")}</Quiet>
          </View>
        }
      >
        {(entry) => (
          <Keyed key={`${entry().kind}:${entry().id}`}>
            {() => (
              <RunDetail
                entry={entry()}
                look={lookOf(entry())}
                now={now()}
                showBack={!wide()}
                onBack={() => narrowPane.set("list")}
                onOpenSession={(id) => router.navigate(runsHref({ ...parsed(), session: id }, basePath()), { replace: true })}
                approvals={props.approvals}
              />
            )}
          </Keyed>
        )}
      </If>
    </View>
  );

  return (
    <View testID="runs-page" onLayout={(e) => box.set(e.bounds.size.width)} class="h-full min-h-0 flex-1 flex-row bg-page">
      <If
        when={wide()}
        else={
          <If when={narrowPane() === "detail" && selected() !== undefined} else={listPane()}>
            {detailPane()}
          </If>
        }
      >
        {listPane()}
        {detailPane()}
      </If>
    </View>
  );
}
