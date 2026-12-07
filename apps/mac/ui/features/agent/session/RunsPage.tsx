import { effect, keymap, List, signal, Text, untracked, View } from "nsh";

import { t } from "@vibevalley/i18n";
import type { Look } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { ConfirmDialog } from "../../../design/ConfirmButton";
import { useCopy } from "../../../design/copy";
import { hasOpenModal } from "../../../design/Dialog";
import { SearchField } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import type { IconName } from "../../../design/icons";
import { layers } from "../../../design/layerStack";
import { Quiet } from "../../../design/layout";
import { Segmented } from "../../../design/Segmented";
import { CountPill, Dot } from "../../../design/Tag";
import { Bubble } from "../../../design/Tip";
import { toast } from "../../../design/toasts";
import { mix } from "../../../design/tone";
import { createAct } from "../../../infra/act";
import { useOrchestrators } from "../../../infra/agents";
import { api, reasonOf } from "../../../infra/api";
import { useActive } from "../../../infra/base/activity";
import { Keyed, useNow } from "../../../infra/base/dom";
import { createSelector } from "../../../infra/base/selector";
import { useBoardSlice, useSessionsSlice } from "../../../infra/frame";
import { mutateEndpoint, ready, resourceTag, settingsQuery, useAgents, useQuery, useQueryClient } from "../../../infra/query";
import { useLocation, useRouter, useSearch } from "../../../infra/router";
import { createEffect, createMemo } from "../../../infra/solid";
import { useVdpNode } from "../../../infra/vdpProbe";
import { allSessionsQuery, entryName, type RunApprovals, scopeLabel } from "./runs/presentation";
import { RunDetail } from "./runs/RunDetail";
import { RunListRow } from "./runs/RunListRow";
import {
  buildRunEntries,
  filterRunEntries,
  parseRunsSearch,
  resolveSelectedRun,
  runActivityAt,
  type RunEntry,
  runsHref,
  type RunsScope,
  runsScopes,
  type RunsSort,
  runsSorts,
} from "./runsView";

export { allSessionsQuery, type RunApprovals };

const DEFAULT_RECENT_WORKERS = 10;

type RunListItem =
  | {
      readonly kind: "header";
      readonly key: string;
      readonly label: string;
      readonly count: number;
      readonly project?: boolean;
      readonly activeCount?: number;
      readonly collapsed?: boolean;
      readonly groupKey?: string;
    }
  | { readonly kind: "entry"; readonly key: string; readonly entry: RunEntry }
  | { readonly kind: "toggleOlder"; readonly key: string; readonly hiddenCount: number; readonly expanded: boolean };

export function RunsPage(props: { approvals?: RunApprovals }) {
  useVdpNode({ testId: "runs-page", role: "region" });
  const board = useBoardSlice();
  const sessionsSlice = useSessionsSlice();
  const router = useRouter();
  const location = useLocation();
  const search = useSearch();
  const pageActive = useActive();
  const client = useQueryClient();
  const { copy } = useCopy({ toast: true });
  const batchAct = createAct((msg) => toast(msg, "bad"));
  const basePath = () => (location().pathname.startsWith("/dashboard/runs") ? "/dashboard/runs" : "/runs");
  const now = useNow();
  const orchestrators = useOrchestrators();
  const agents = useAgents();
  const sessions = useQuery(allSessionsQuery);
  const settings = useQuery(settingsQuery);
  const orchestratorReady = () => ready(settings, undefined)?.readiness.orchestrator?.ready !== false;

  const parsed = createMemo(() => parseRunsSearch(search()));
  const query = signal(untracked(() => parsed().q ?? ""));
  const showOlderRuns = signal(false);
  const collapsedProjects = signal<ReadonlySet<string>>(new Set());
  const batchMode = signal(false);
  const batchChecked = signal<ReadonlySet<string>>(new Set());
  const batchConfirm = signal<"stop" | "close" | undefined>(undefined);
  const singleStopId = signal<string | undefined>(undefined);
  const box = signal(0);
  const wide = createMemo(() => box() === 0 || box() >= 768);
  const narrowPane = signal<"list" | "detail">(untracked(() => (parsed().session !== undefined ? "detail" : "list")));

  // Keep search input synced on keep-alive URL navigation / deep links.
  createEffect(
    () => parsed().q ?? "",
    (next) => {
      if (untracked(query).trim() !== next) query.set(next);
    },
  );

  const scope = () => parsed().scope ?? "all";
  const sort = () => parsed().sort ?? "recent";
  const agentFilter = () => parsed().agent;
  const issueFilter = () => parsed().issue;
  const runtimeFilter = () => parsed().runtime;
  const sessionParam = () => parsed().session;

  let cachedEntries: readonly RunEntry[] = [];
  const allEntries = createMemo(() => {
    if (!pageActive()) return cachedEntries;
    cachedEntries = buildRunEntries({
      orchestrators: orchestrators(),
      sessions: ready(sessions, []),
      liveSessions: sessionsSlice()?.sessions ?? [],
      issues: board()?.issues ?? [],
      orchestratorReady: orchestratorReady(),
    });
    return cachedEntries;
  });

  createEffect(
    () => [parsed().session, allEntries().length] as const,
    ([sid]) => {
      if (sid === undefined) {
        if (!untracked(wide)) narrowPane.set("list");
        return;
      }
      if (!untracked(wide)) narrowPane.set("detail");
      const found = untracked(allEntries).find((e) => e.id === sid);
      const repo = found?.kind === "worker" ? found.repo?.trim() : undefined;
      if (repo && untracked(collapsedProjects).has(repo)) {
        const next = new Set(untracked(collapsedProjects));
        next.delete(repo);
        collapsedProjects.set(next);
      }
    },
  );

  const activeCount = createMemo(() => allEntries().filter((e) => e.active).length);

  const filteredEntries = createMemo(() =>
    filterRunEntries(allEntries(), {
      scope: scope(),
      agentId: agentFilter(),
      issueId: issueFilter(),
      runtimeId: runtimeFilter(),
      query: query(),
      sort: sort(),
    }),
  );

  const hasFilters = createMemo(
    () =>
      scope() !== "all" ||
      sort() !== "recent" ||
      agentFilter() !== undefined ||
      issueFilter() !== undefined ||
      runtimeFilter() !== undefined ||
      query().trim().length > 0,
  );

  // Group sessions by Project (`repo`) so multi-project activity stays clearly organized,
  // with resident orchestrators and unassigned runs in their own compact groups.
  const listLayout = createMemo((): { readonly items: readonly RunListItem[]; readonly selectable: readonly RunEntry[] } => {
    const entries = filteredEntries();
    if (hasFilters()) {
      return {
        items: entries.map((entry) => ({ kind: "entry", key: `${entry.kind}:${entry.id}`, entry })),
        selectable: entries,
      };
    }

    const byProject: Partial<Record<string, RunEntry[]>> = {};
    const orchestrators: RunEntry[] = [];
    const unassigned: RunEntry[] = [];

    for (const entry of entries) {
      const repo = entry.kind === "worker" ? entry.repo?.trim() : undefined;
      if (repo !== undefined && repo.length > 0) {
        const list = byProject[repo];
        if (list !== undefined) list.push(entry);
        else byProject[repo] = [entry];
      } else if (entry.kind === "orchestrator") {
        orchestrators.push(entry);
      } else {
        unassigned.push(entry);
      }
    }

    const folded = collapsedProjects();
    const requestedId = sessionParam();
    const projectGroups = Object.entries(byProject)
      .filter((pair): pair is [string, RunEntry[]] => pair[1] !== undefined)
      .map(([repo, list]) => {
        const activeCount = list.filter((e) => e.active).length;
        const latestAt = list.reduce((max, e) => Math.max(max, runActivityAt(e)), 0);
        return { repo, list, activeCount, latestAt };
      })
      .toSorted((a, b) => {
        const activeDiff = Number(b.activeCount > 0) - Number(a.activeCount > 0);
        if (activeDiff !== 0) return activeDiff;
        const timeDiff = b.latestAt - a.latestAt;
        if (timeDiff !== 0) return timeDiff;
        return a.repo.localeCompare(b.repo);
      });

    const buildGrouped = (budgetLimit: number) => {
      const items: RunListItem[] = [];
      const selectable: RunEntry[] = [];
      let inactiveBudget = budgetLimit;
      let hiddenInactive = 0;

      for (const group of projectGroups) {
        const isCollapsed = folded.has(group.repo);
        if (isCollapsed) {
          items.push({
            kind: "header",
            key: `proj:${group.repo}`,
            label: group.repo,
            count: group.list.length,
            project: true,
            activeCount: group.activeCount,
            collapsed: true,
            groupKey: group.repo,
          });
          continue;
        }
        const shownEntries: RunEntry[] = [];
        for (const entry of group.list) {
          if (!entry.active && entry.kind === "worker") {
            if (inactiveBudget <= 0) {
              hiddenInactive += 1;
              continue;
            }
            inactiveBudget -= 1;
          }
          shownEntries.push(entry);
        }
        if (shownEntries.length === 0) continue;
        items.push({
          kind: "header",
          key: `proj:${group.repo}`,
          label: group.repo,
          count: group.list.length,
          project: true,
          activeCount: group.activeCount,
          collapsed: false,
          groupKey: group.repo,
        });
        for (const entry of shownEntries) {
          items.push({ kind: "entry", key: `${entry.kind}:${entry.id}`, entry });
          selectable.push(entry);
        }
      }

      if (orchestrators.length > 0) {
        items.push({ kind: "header", key: "sec:orchestrators", label: t("web.session.hub.sectionOrchestrators"), count: orchestrators.length });
        for (const entry of orchestrators) {
          items.push({ kind: "entry", key: `${entry.kind}:${entry.id}`, entry });
          selectable.push(entry);
        }
      }

      if (unassigned.length > 0) {
        const shownUnassigned: RunEntry[] = [];
        for (const entry of unassigned) {
          if (!entry.active && entry.kind === "worker") {
            if (inactiveBudget <= 0) {
              hiddenInactive += 1;
              continue;
            }
            inactiveBudget -= 1;
          }
          shownUnassigned.push(entry);
        }
        if (shownUnassigned.length > 0) {
          items.push({ kind: "header", key: "sec:recent", label: t("web.session.hub.sectionRecent"), count: shownUnassigned.length });
          for (const entry of shownUnassigned) {
            items.push({ kind: "entry", key: `${entry.kind}:${entry.id}`, entry });
            selectable.push(entry);
          }
        }
      }

      return { items, selectable, hiddenInactive };
    };

    const initial = buildGrouped(showOlderRuns() ? Infinity : DEFAULT_RECENT_WORKERS);
    const requestedEntry = requestedId !== undefined ? entries.find((e) => e.id === requestedId) : undefined;
    const requestedInCollapsedProject =
      requestedEntry !== undefined && requestedEntry.kind === "worker" && requestedEntry.repo !== undefined && folded.has(requestedEntry.repo.trim());
    const needAutoExpand =
      !showOlderRuns() && requestedEntry !== undefined && !requestedInCollapsedProject && !initial.selectable.some((e) => e.id === requestedId);
    const finalLayout = needAutoExpand ? buildGrouped(Infinity) : initial;

    const totalInactiveWorkers = entries.filter((e) => !e.active && e.kind === "worker").length;
    if (finalLayout.hiddenInactive > 0 || ((showOlderRuns() || needAutoExpand) && totalInactiveWorkers > DEFAULT_RECENT_WORKERS)) {
      finalLayout.items.push({
        kind: "toggleOlder",
        key: "sec:toggleOlder",
        hiddenCount: finalLayout.hiddenInactive,
        expanded: showOlderRuns() || needAutoExpand,
      });
    }

    return { items: finalLayout.items, selectable: finalLayout.selectable };
  });

  const toggleProjectGroup = (repo: string) => {
    const next = new Set(collapsedProjects());
    if (next.has(repo)) next.delete(repo);
    else next.add(repo);
    collapsedProjects.set(next);
  };

  const visibleEntries = () => listLayout().selectable;
  const selected = createMemo(() =>
    sessionParam() !== undefined ? resolveSelectedRun(filteredEntries(), sessionParam()) : (visibleEntries()[0] ?? filteredEntries()[0]),
  );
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

  const setSort = (next: RunsSort) => {
    router.navigate(runsHref({ ...parsed(), sort: next }, basePath()), { replace: true });
  };

  const setQuery = (next: string) => {
    query.set(next);
    router.navigate(runsHref({ ...parsed(), q: next.trim() || undefined }, basePath()), { replace: true });
  };

  const clearAgent = () => {
    router.navigate(runsHref({ ...parsed(), agent: undefined }, basePath()), { replace: true });
  };

  const clearIssue = () => {
    router.navigate(runsHref({ ...parsed(), issue: undefined }, basePath()), { replace: true });
  };

  const clearRuntime = () => {
    router.navigate(runsHref({ ...parsed(), runtime: undefined }, basePath()), { replace: true });
  };

  const clearAllFilters = () => {
    query.set("");
    router.navigate(runsHref({ session: parsed().session }, basePath()), { replace: true });
  };

  const pickEntry = (entry: RunEntry) => {
    router.navigate(runsHref({ ...parsed(), session: entry.id }, basePath()), { replace: true });
    if (!wide()) narrowPane.set("detail");
  };

  const toggleBatchItem = (id: string) => {
    const next = new Set(batchChecked());
    if (next.has(id)) next.delete(id);
    else next.add(id);
    batchChecked.set(next);
  };

  const quickStop = (id: string) => {
    void batchAct.run(async () => {
      await mutateEndpoint(client, "session.stop", { id });
      await client.invalidateTags([resourceTag.sessions()]);
    });
  };

  const runBatchAction = (action: "stop" | "close") => {
    const ids = [...batchChecked()];
    if (ids.length === 0 || batchAct.busy()) return;
    const byId = new Map(allEntries().map((e) => [e.id, e]));
    void batchAct.run(async () => {
      const targets = ids.filter((id) => {
        const e = byId.get(id);
        if (!e) return false;
        return action === "stop" ? e.active : e.kind === "worker";
      });
      await Promise.allSettled(targets.map((id) => (action === "stop" ? api.session.stop({ id }) : api.session.closeWorkspace({ id }))));
      await client.invalidateTags([resourceTag.sessions()]);
      batchChecked.set(new Set());
      batchMode.set(false);
      toast(`${targets.length}`, "info");
    });
  };

  // Full keyboard triage across visible runs: Up/Down/J/K navigate, S confirms stop, C copies ID, Esc clears search/batch.
  effect(() => {
    const hasBlockingLayer = layers.entries().some((l) => l.kind !== "pane");
    if (!pageActive() || hasOpenModal() || hasBlockingLayer) return;
    const move = (delta: number) => {
      const list = visibleEntries();
      if (list.length === 0) return;
      const curId = selected()?.id;
      const idx = curId !== undefined ? list.findIndex((e) => e.id === curId) : -1;
      const nextIdx = idx < 0 ? 0 : (idx + delta + list.length) % list.length;
      const next = list[nextIdx];
      if (next === undefined) return;
      pickEntry(next);
    };
    return keymap.bind(
      {
        up: () => move(-1),
        down: () => move(1),
        k: () => move(-1),
        j: () => move(1),
        c: () => {
          const cur = selected();
          if (cur) copy(cur.id);
        },
        s: () => {
          const cur = selected();
          if (cur !== undefined && cur.active) singleStopId.set(cur.id);
        },
        escape: () => {
          if (layers.entries().length > 0) return;
          if (batchMode()) {
            batchMode.set(false);
            batchChecked.set(new Set());
            return;
          }
          if (query().trim().length > 0) {
            setQuery("");
          }
        },
      },
      { when: "notEditing" },
    );
  });

  const sortMeta = (s: RunsSort): { icon: IconName; label: string } => {
    switch (s) {
      case "recent":
        return { icon: "clock", label: t("web.session.hub.sectionRecent") };
      case "cost":
        return { icon: "spend", label: t("web.session.runs.tag.usage") };
      case "errors":
        return { icon: "warn", label: t("web.session.runs.span.error") };
      case "context":
        return { icon: "bolt", label: t("web.session.hub.telemetry.contextCompact", { pct: "%" }).replace("%%", "%") };
    }
  };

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
          <View class="flex-row items-center gap-1.5">
            <If when={activeCount() > 0}>
              <View class="h-5 shrink-0 flex-row items-center gap-1 rounded-sm px-1.5" style={{ backgroundColor: mix("water", 0.14) }}>
                <Dot tone="water" size={6} ring={false} />
                <Text class="text-2xs font-medium text-water tabular-nums">{String(activeCount())}</Text>
              </View>
            </If>
            <View
              role="button"
              testID="runs-batch-toggle"
              accessibilityLabel={t("web.session.hub.list")}
              onPress={() => {
                const next = !batchMode();
                batchMode.set(next);
                if (!next) batchChecked.set(new Set());
              }}
              class={`h-5 shrink-0 flex-row items-center rounded-sm border px-1.5 ${
                batchMode() ? "border-accent bg-selected" : "border-line bg-page hover:bg-hover"
              }`}
            >
              <Icon name="check" size={10} tone={batchMode() ? "accent" : "muted"} />
            </View>
          </View>
        </View>
        <SearchField
          testid="runs-search"
          clearTestid="runs-search-clear"
          clearLabel={t("web.session.hub.clear")}
          value={query()}
          onInput={setQuery}
          placeholder={`${t("web.session.hub.searchHint")} (status:failed repo:...)`}
          label={t("web.session.hub.search")}
          class="w-full"
        />
        <Segmented testid="runs-scope" label={t("web.session.hub.scopeLabel")} value={scope()} onChange={setScope} options={scopeOptions()} />
        <View testID="runs-sort" class="flex-row items-center gap-1">
          <Each of={runsSorts} key={(s) => s}>
            {(s) => {
              const meta = () => sortMeta(s());
              const active = () => sort() === s();
              return (
                <View
                  role="button"
                  testID={`runs-sort-${s()}`}
                  accessibilityLabel={meta().label}
                  tooltip={<Bubble text={meta().label} />}
                  onPress={() => setSort(s())}
                  class={`h-6 flex-1 flex-row items-center justify-center gap-1 rounded-sm border px-1.5 ${
                    active() ? "border-line bg-page" : "border-transparent bg-transparent hover:bg-hover"
                  }`}
                >
                  <Icon name={meta().icon} size={11} tone={active() ? "ink" : "muted"} />
                  <If when={s() === "recent"}>
                    <Text class={`truncate text-2xs ${active() ? "font-semibold text-ink" : "text-muted"}`}>{meta().label}</Text>
                  </If>
                </View>
              );
            }}
          </Each>
        </View>
        <If when={batchMode() && batchChecked().size > 0}>
          <View testID="runs-batch-bar" class="flex-row items-center justify-between gap-1.5 rounded-md border border-line bg-page px-2 py-1">
            <Text class="text-2xs font-medium text-ink tabular-nums">{String(batchChecked().size)}</Text>
            <View class="flex-row items-center gap-1">
              <Button size="compact" tone="danger" icon="stop" testID="runs-batch-stop" disabled={batchAct.busy()} onPress={() => batchConfirm.set("stop")}>
                {t("web.base.stop")}
              </Button>
              <Button size="compact" tone="quiet" icon="close" testID="runs-batch-close" disabled={batchAct.busy()} onPress={() => batchConfirm.set("close")}>
                {t("shared.act.close")}
              </Button>
            </View>
          </View>
        </If>
        <ConfirmDialog
          open={singleStopId() !== undefined}
          onClose={() => singleStopId.set(undefined)}
          question={(() => {
            const id = singleStopId();
            const found = id !== undefined ? allEntries().find((e) => e.id === id) : undefined;
            return found ? `${t("web.base.stop")} · ${entryName(found)}` : t("web.base.stop");
          })()}
          confirm={t("web.base.stop")}
          testid="runs-single-stop-dialog"
          onConfirm={() => {
            const id = singleStopId();
            singleStopId.set(undefined);
            if (id) quickStop(id);
          }}
        />
        <ConfirmDialog
          open={batchConfirm() !== undefined}
          onClose={() => batchConfirm.set(undefined)}
          question={batchConfirm() === "stop" ? `${t("web.base.stop")} (${batchChecked().size})` : `${t("shared.act.close")} (${batchChecked().size})`}
          confirm={batchConfirm() === "stop" ? t("web.base.stop") : t("shared.act.close")}
          testid="runs-batch-confirm-dialog"
          onConfirm={() => {
            const action = batchConfirm();
            batchConfirm.set(undefined);
            if (action) runBatchAction(action);
          }}
        />
        <If when={agentFilterName() !== undefined || issueFilterLabel() !== undefined || runtimeFilter() !== undefined}>
          <View class="flex-row flex-wrap items-center gap-1.5">
            <If when={runtimeFilter()}>
              {(rt) => (
                <View testID="runs-filter-runtime" class="h-6 max-w-full flex-row items-center gap-1 rounded-full border border-line bg-page pr-1 pl-2">
                  <Text class="min-w-0 shrink truncate font-mono text-2xs font-medium text-ink">{`runtime:${rt()}`}</Text>
                  <View
                    role="button"
                    testID="runs-clear-runtime"
                    accessibilityLabel={t("web.session.hub.clear")}
                    tooltip={<Bubble text={t("web.session.hub.clear")} />}
                    onPress={clearRuntime}
                    class="size-4 shrink-0 items-center justify-center rounded-full focus-visible:outline-2 focus-visible:outline-focus hover:bg-hover"
                  >
                    <Icon name="close" size={10} tone="muted" />
                  </View>
                </View>
              )}
            </If>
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
                          showRepo={hasFilters() || ((cur) => cur.kind !== "worker" || !(cur.repo?.trim() ?? ""))(entry())}
                          now={now()}
                          onSelect={() => pickEntry(entry())}
                          batchMode={batchMode()}
                          checked={batchChecked().has(entry().id)}
                          onToggleCheck={() => toggleBatchItem(entry().id)}
                          onQuickStop={() => singleStopId.set(entry().id)}
                          showQuickCopy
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
                      <Icon name={toggle().expanded ? "moveUp" : "choose"} size={10} tone="muted" />
                      <Text class="text-xs font-medium text-muted tabular-nums">
                        {toggle().expanded ? t("web.session.hub.hideOlder") : t("web.session.hub.showOlder", { n: toggle().hiddenCount })}
                      </Text>
                    </View>
                  )}
                </If>
              }
            >
              {(header) => (
                <If
                  when={header().project === true && header().groupKey !== undefined}
                  else={
                    <View class="flex-row items-center justify-between px-2 pt-2 pb-1">
                      <Text class="text-2xs font-semibold text-faint">{header().label}</Text>
                      <Text class="text-2xs text-faint tabular-nums">{String(header().count)}</Text>
                    </View>
                  }
                >
                  <View
                    role="button"
                    testID={`runs-project-header-${header().groupKey ?? ""}`}
                    accessibilityLabel={header().label}
                    accessibilityState={{ expanded: header().collapsed !== true }}
                    onPress={() => {
                      const key = header().groupKey;
                      if (key) toggleProjectGroup(key);
                    }}
                    class="mt-1 flex-row items-center justify-between gap-1.5 rounded-md px-2 py-1 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                  >
                    <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
                      <Icon name={header().collapsed === true ? "expand" : "choose"} size={10} tone="muted" />
                      <Icon name="folder" size={12} tone={(header().activeCount ?? 0) > 0 ? "water" : "muted"} />
                      <Text class="truncate text-xs font-semibold text-ink">{header().label}</Text>
                    </View>
                    <View class="shrink-0 flex-row items-center gap-1.5">
                      <If when={(header().activeCount ?? 0) > 0}>
                        <View class="h-4 flex-row items-center gap-1 rounded-full bg-water/15 px-1.5">
                          <Dot tone="water" size={4} ring={false} />
                          <Text class="text-2xs font-semibold text-water tabular-nums">{String(header().activeCount ?? 0)}</Text>
                        </View>
                      </If>
                      <Text class="text-2xs text-faint tabular-nums">{String(header().count)}</Text>
                    </View>
                  </View>
                </If>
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
