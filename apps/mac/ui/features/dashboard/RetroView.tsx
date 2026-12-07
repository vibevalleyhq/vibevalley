import { computed, Scroll, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";
import {
  ISSUE_STATUS_TONES,
  type IssueRetroReport,
  type IssueStatus,
  type IssueStatusTone,
  type RetroBreakdownBucket,
  type RetroWindow,
  RetroWindowValues,
} from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { useCopy } from "../../design/copy";
import { Icon } from "../../design/Icon";
import type { IconName } from "../../design/icons";
import { Banner, Empty, Quiet } from "../../design/layout";
import { Segmented } from "../../design/Segmented";
import { SkeletonLines } from "../../design/Skeleton";
import { CountPill, Tag, type TagTone } from "../../design/Tag";
import { Bubble } from "../../design/Tip";
import { toast } from "../../design/toasts";
import { reasonOf } from "../../infra/api";
import { useNow } from "../../infra/base/dom";
import { ago } from "../../infra/base/format";
import { useBoardSlice } from "../../infra/frame";
import { issueRetroQuery, ready, resourceTag, useAgentsMap, useQuery, useQueryClient } from "../../infra/query";
import { Link as A, useRouter, useSearch } from "../../infra/router";
import { createEffect } from "../../infra/solid";
import { KpiCard } from "./Kpi";
import { formatRetroCsv, formatRetroMarkdown, retroDurationText, retroRateText, retroWindowLabel } from "./retroMarkdown";

const STATUS_TAG_TONE: Readonly<Record<IssueStatusTone, TagTone>> = {
  leaf: "ok",
  wheat: "wait",
  water: "info",
  muted: "neutral",
  faint: "neutral",
};

const statusTagTone = (status: IssueStatus): TagTone => STATUS_TAG_TONE[ISSUE_STATUS_TONES[status]];

const BREAKDOWN_PREVIEW = 8;
const RETRO_TABLE_PREVIEW = 10;
type BreakdownSort = "total" | "rework" | "overdue";
const RETRO_SORT_OPTIONS: readonly { readonly mode: BreakdownSort; readonly icon: IconName; readonly label: () => string }[] = [
  { mode: "total", icon: "issues", label: () => t("web.base.dashboard.retro.kpi.throughput") },
  { mode: "rework", icon: "retry", label: () => t("web.base.dashboard.retro.kpi.rework") },
  { mode: "overdue", icon: "warn", label: () => t("web.base.dashboard.retro.overdue.title") },
];

function parseRetroWindow(search: URLSearchParams): RetroWindow {
  switch (search.get("window")) {
    case "7d":
      return "7d";
    case "14d":
      return "14d";
    case "30d":
      return "30d";
    case "all":
      return "all";
    default:
      return "7d";
  }
}

function BreakdownCard(props: {
  testid: string;
  title: string;
  kind: "repo" | "tag" | "agent";
  buckets: readonly RetroBreakdownBucket[];
  agentName: (id: string) => string;
}) {
  const expanded = signal(false);
  const sortBy = signal<BreakdownSort>("total");
  const sortedBuckets = computed(() => {
    const mode = sortBy();
    if (mode === "total") return props.buckets;
    return props.buckets.toSorted((a, b) => {
      const diff = mode === "rework" ? b.reworkCount - a.reworkCount : b.overdueCount - a.overdueCount;
      return diff !== 0 ? diff : b.totalCount - a.totalCount;
    });
  });
  const maxTotal = computed(() => Math.max(1, ...props.buckets.map((b) => b.totalCount)));
  const overflow = computed(() => sortedBuckets().length > BREAKDOWN_PREVIEW);
  const shown = computed(() => (expanded() || !overflow() ? sortedBuckets() : sortedBuckets().slice(0, BREAKDOWN_PREVIEW)));
  const labelOf = (key: string) => {
    if (key !== "") return props.kind === "agent" ? props.agentName(key) : key;
    switch (props.kind) {
      case "repo":
        return t("web.base.dashboard.retro.breakdown.noRepo");
      case "tag":
        return t("web.base.dashboard.retro.breakdown.untagged");
      case "agent":
        return t("web.base.dashboard.retro.breakdown.unassigned");
    }
  };

  return (
    <View testID={props.testid} class="min-w-64 flex-1 rounded-xl border border-line bg-elevated">
      <View class="flex-row items-center justify-between gap-2 border-b border-line px-4 py-2.5">
        <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
          <Text class="truncate text-xs font-semibold text-muted">{props.title}</Text>
          <CountPill count={props.buckets.length} />
        </View>
        <If when={props.buckets.length > 1}>
          <View class="flex-row items-center gap-0.5 rounded-sm bg-side p-0.5">
            {RETRO_SORT_OPTIONS.map(({ mode, icon, label }) => (
              <View
                role="button"
                testID={`${props.testid}-sort-${mode}`}
                accessibilityLabel={label()}
                tooltip={<Bubble text={label()} />}
                onPress={() => sortBy.set(mode)}
                class={`size-5.5 items-center justify-center rounded-xs ${sortBy() === mode ? "bg-page" : "hover:bg-hover"}`}
              >
                <Icon name={icon} size={11} tone={sortBy() === mode ? "ink" : "muted"} />
              </View>
            ))}
          </View>
        </If>
      </View>
      <If
        when={props.buckets.length > 0}
        else={
          <View class="px-4 py-4">
            <Quiet>{t("web.base.dashboard.retro.breakdown.empty")}</Quiet>
          </View>
        }
      >
        <>
          <View class="flex-1 gap-3 px-4 py-3">
            <Each of={shown()} key={(b) => b.key}>
              {(bucket) => {
                const total = () => bucket().totalCount;
                const overdue = () => Math.min(total(), bucket().overdueCount);
                const rework = () => Math.min(Math.max(0, total() - overdue()), bucket().reworkCount);
                const done = () => Math.min(Math.max(0, total() - overdue() - rework()), bucket().completedCount);
                const other = () => Math.max(0, total() - overdue() - rework() - done());
                const remainder = () => Math.max(0, maxTotal() - total());
                const meta = () =>
                  t("web.base.dashboard.retro.breakdown.bucketMeta", {
                    done: bucket().completedCount,
                    rework: bucket().reworkCount,
                    overdue: bucket().overdueCount,
                  });
                const drillHref = () => {
                  const key = bucket().key;
                  if (key === "") return undefined;
                  const param = props.kind === "repo" ? "repo" : props.kind === "tag" ? "tag" : "agent";
                  return `/issues?${param}=${encodeURIComponent(key)}`;
                };
                const inner = () => (
                  <>
                    <View class="flex-row items-center justify-between gap-2">
                      <Text class="min-w-0 flex-1 truncate text-xs font-medium text-ink">{labelOf(bucket().key)}</Text>
                      <Text class="shrink-0 text-xs font-semibold text-ink tabular-nums">{String(total())}</Text>
                    </View>
                    <View class="h-1.5 flex-row overflow-hidden rounded-full bg-hover">
                      <If when={done() > 0}>
                        <View class="h-full bg-leaf" style={{ flexGrow: done(), flexBasis: 0 }} />
                      </If>
                      <If when={other() > 0}>
                        <View class="h-full bg-accent" style={{ flexGrow: other(), flexBasis: 0 }} />
                      </If>
                      <If when={rework() > 0}>
                        <View class="h-full bg-wheat" style={{ flexGrow: rework(), flexBasis: 0 }} />
                      </If>
                      <If when={overdue() > 0}>
                        <View class="h-full bg-berry" style={{ flexGrow: overdue(), flexBasis: 0 }} />
                      </If>
                      <If when={remainder() > 0}>
                        <View style={{ flexGrow: remainder(), flexBasis: 0 }} />
                      </If>
                    </View>
                    <View class="flex-row items-center justify-between gap-2">
                      <Text class="min-w-0 flex-1 truncate text-2xs text-faint">{meta()}</Text>
                      <If when={bucket().medianCycleMs !== undefined}>
                        <Text class="shrink-0 text-2xs text-faint tabular-nums">
                          {t("web.base.dashboard.retro.breakdown.medianShort", {
                            median: retroDurationText(bucket().medianCycleMs),
                          })}
                        </Text>
                      </If>
                    </View>
                  </>
                );
                return (
                  <If when={drillHref()} else={<View class="gap-1">{inner()}</View>}>
                    {(href) => (
                      <A
                        href={href()}
                        testID={`${props.testid}-row-${bucket().key}`}
                        class="-mx-1.5 gap-1 rounded-md px-1.5 py-1 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                      >
                        {inner()}
                      </A>
                    )}
                  </If>
                );
              }}
            </Each>
          </View>
          <If when={overflow()}>
            <View class="border-t border-line px-2 py-1.5">
              <Button
                size="compact"
                tone="quiet"
                testID={`${props.testid}-toggle`}
                icon={expanded() ? "collapseAll" : "expandAll"}
                onPress={() => expanded.set(!expanded())}
              >
                {expanded() ? t("web.base.dashboard.retro.breakdown.showLess") : t("web.base.dashboard.retro.breakdown.showAll", { n: props.buckets.length })}
              </Button>
            </View>
          </If>
        </>
      </If>
    </View>
  );
}

export function RetroView() {
  const router = useRouter();
  const search = useSearch();
  const now = useNow();
  const window = computed<RetroWindow>(() => parseRetroWindow(search()));
  const overdueExpanded = signal(false);
  const reworkExpanded = signal(false);
  const { copied, copy } = useCopy({ onCopied: () => toast(t("web.base.dashboard.retro.copiedToast"), "info") });
  const queryClient = useQueryClient();
  const board = useBoardSlice();
  const agentById = useAgentsMap();

  const setWindow = (next: RetroWindow) => {
    const href = next === "7d" ? "/dashboard/retro" : `/dashboard/retro?window=${next}`;
    router.navigate(href, { replace: true });
  };

  const retro = useQuery(() => issueRetroQuery({ window: window() }));
  const report = computed<IssueRetroReport | undefined>(() => ready(retro, undefined));
  const agentName = (id: string) => agentById().get(id)?.name ?? id;

  let lastBoardSeq: number | undefined;
  createEffect(() => {
    const seq = board()?.seq;
    if (seq === undefined) return;
    if (lastBoardSeq !== undefined && lastBoardSeq !== seq) {
      void queryClient.invalidateTags([resourceTag.issueRetro()]);
    }
    lastBoardSeq = seq;
  });

  const windowOptions = computed(() =>
    RetroWindowValues.map((value) => ({
      value,
      label: retroWindowLabel(value),
    })),
  );

  const copyReport = () => {
    const current = report();
    if (!current) return;
    copy(formatRetroMarkdown(current, agentName));
  };

  const copyCsv = () => {
    const current = report();
    if (!current) return;
    copy(formatRetroCsv(current, agentName));
  };

  return (
    <Scroll testID="dashboard-retro" class="min-h-0 flex-1 bg-page" contentClass="mx-auto w-full max-w-5xl gap-5 p-6">
      <View testID="retro-toolbar" class="flex-row flex-wrap items-center justify-between gap-3 rounded-xl border border-line bg-elevated px-4 py-3">
        <View class="min-w-0 flex-1 gap-0.5">
          <Text role="header" class="truncate text-sm font-semibold text-ink">
            {t("web.base.dashboard.retro.title")}
          </Text>
          <Text testID="retro-subtitle" class="truncate text-xs text-muted">
            {report()
              ? `${t("web.base.dashboard.retro.subtitle", { n: report()!.totalIssues })} · ${ago(report()!.generatedAt, now())}`
              : t("web.base.reading")}
          </Text>
        </View>
        <View class="flex-row flex-wrap items-center gap-2">
          <Segmented label={t("web.base.dashboard.retro.windowLabel")} testid="retro-window" value={window()} options={windowOptions()} onChange={setWindow} />
          <Button testID="retro-copy-csv" size="compact" icon="copy" disabled={!report()} onPress={copyCsv}>
            CSV
          </Button>
          <Button testID="retro-copy-report" tone="primary" size="compact" icon={copied() ? "check" : "copy"} disabled={!report()} onPress={copyReport}>
            {copied() ? t("web.base.dashboard.retro.copiedReport") : t("web.base.dashboard.retro.copyReport")}
          </Button>
        </View>
      </View>

      <If when={retro.error()}>
        {(err) => (
          <Banner tone="bad" role="alert" testID="retro-error">
            <View class="flex-row flex-wrap items-center justify-between gap-2">
              <Text class="min-w-0 flex-1 text-xs text-berry">{reasonOf(err())}</Text>
              <Button size="compact" icon="refresh" onPress={() => void retro.refetch()}>
                {t("web.base.dashboard.retro.retry")}
              </Button>
            </View>
          </Banner>
        )}
      </If>

      <If
        when={report()}
        else={
          <If when={retro.fetching()}>
            <View testID="retro-loading" class="rounded-xl border border-line bg-elevated p-5">
              <SkeletonLines rows={4} />
            </View>
          </If>
        }
      >
        {(r) => (
          <>
            <View testID="retro-kpis" class="flex-row flex-wrap gap-3">
              <KpiCard
                testid="retro-kpi-throughput"
                icon="issues"
                label={t("web.base.dashboard.retro.kpi.throughput")}
                value={String(r().completedCount)}
                extra={
                  r().completionRatePct !== undefined
                    ? t("web.base.dashboard.retro.kpi.completionRate", {
                        pct: r().completionRatePct ?? 0,
                      })
                    : undefined
                }
                sub={t("web.base.dashboard.retro.kpi.throughputSub", {
                  done: r().completedCount,
                  canceled: r().canceledCount,
                  open: r().openCount,
                })}
              />
              <KpiCard
                testid="retro-kpi-cycle"
                icon="clock"
                label={t("web.base.dashboard.retro.kpi.cycleTime")}
                value={retroDurationText(r().cycleTime.medianMs)}
                extra={t("web.base.dashboard.retro.kpi.samples", { n: r().cycleTime.sampleCount })}
                sub={t("web.base.dashboard.retro.kpi.medianP90", {
                  median: retroDurationText(r().cycleTime.medianMs),
                  p90: retroDurationText(r().cycleTime.p90Ms),
                })}
              />
              <KpiCard
                testid="retro-kpi-review"
                icon="log"
                label={t("web.base.dashboard.retro.kpi.reviewWait")}
                value={retroDurationText(r().reviewWait.medianMs)}
                extra={t("web.base.dashboard.retro.kpi.samples", { n: r().reviewWait.sampleCount })}
                sub={t("web.base.dashboard.retro.kpi.medianP90", {
                  median: retroDurationText(r().reviewWait.medianMs),
                  p90: retroDurationText(r().reviewWait.p90Ms),
                })}
              />
              <KpiCard
                testid="retro-kpi-due"
                icon="calendar"
                label={t("web.base.dashboard.retro.kpi.dueSla")}
                value={r().onTimeCount === 0 && r().overdueCount > 0 ? "—" : retroRateText(r().onTimeRatePct)}
                extra={r().upcomingDueCount > 0 ? `+${r().upcomingDueCount}` : undefined}
                sub={t("web.base.dashboard.retro.kpi.dueSub", {
                  onTime: r().onTimeCount,
                  overdue: r().overdueCount,
                  noDue: r().withoutDueCount,
                })}
                tone={r().overdueCount > 0 ? (r().onTimeCount === 0 ? "warn" : "bad") : undefined}
              />
              <KpiCard
                testid="retro-kpi-rework"
                icon="retry"
                label={t("web.base.dashboard.retro.kpi.rework")}
                value={retroRateText(r().reworkRatePct)}
                sub={t("web.base.dashboard.retro.kpi.reworkSub", {
                  issues: r().reworkIssueCount,
                  findings: r().totalFindingsCount,
                  unresolved: r().unresolvedFindingsCount,
                })}
                alert={r().unresolvedFindingsCount > 0}
              />
            </View>

            <If
              when={r().totalIssues > 0}
              else={
                <Empty variant="filtered" compact testid="retro-empty" icon="clock">
                  {t("web.base.dashboard.retro.empty")}
                </Empty>
              }
            >
              <>
                <View testID="retro-breakdowns" class="flex-row flex-wrap items-stretch gap-4">
                  <BreakdownCard
                    testid="retro-breakdown-repo"
                    title={t("web.base.dashboard.retro.breakdown.byRepo")}
                    kind="repo"
                    buckets={r().byRepo}
                    agentName={agentName}
                  />
                  <BreakdownCard
                    testid="retro-breakdown-tag"
                    title={t("web.base.dashboard.retro.breakdown.byTag")}
                    kind="tag"
                    buckets={r().byTag}
                    agentName={agentName}
                  />
                  <BreakdownCard
                    testid="retro-breakdown-agent"
                    title={t("web.base.dashboard.retro.breakdown.byAgent")}
                    kind="agent"
                    buckets={r().byAgent}
                    agentName={agentName}
                  />
                </View>

                <View testID="retro-tables" class="gap-4">
                  <View testID="retro-overdue-table" class="overflow-hidden rounded-xl border border-line bg-elevated">
                    <View class="flex-row items-center justify-between gap-2 border-b border-line px-4 py-2.5">
                      <Text class="text-xs font-semibold text-muted">{t("web.base.dashboard.retro.overdue.title")}</Text>
                      <CountPill count={r().overdueItems.length} tone={r().overdueItems.length > 0 ? "bad" : "neutral"} />
                    </View>
                    <If
                      when={r().overdueItems.length > 0}
                      else={
                        <View class="px-4 py-4">
                          <Quiet>{t("web.base.dashboard.retro.overdue.empty")}</Quiet>
                        </View>
                      }
                    >
                      <View>
                        <View class="flex-row items-center gap-3 bg-side px-4 py-1.5">
                          <Text class="min-w-0 flex-1 text-xs font-medium text-muted">{t("web.base.dashboard.retro.overdue.issue")}</Text>
                          <Text class="w-24 shrink-0 text-xs font-medium text-muted">{t("web.base.dashboard.retro.overdue.status")}</Text>
                          <Text class="w-36 shrink-0 text-xs font-medium text-muted">{t("web.base.dashboard.retro.overdue.owner")}</Text>
                          <Text class="w-24 shrink-0 text-right text-xs font-medium text-muted">{t("web.base.dashboard.retro.overdue.delay")}</Text>
                        </View>
                        <Each of={overdueExpanded() ? r().overdueItems : r().overdueItems.slice(0, RETRO_TABLE_PREVIEW)} key={(item) => item.id}>
                          {(item) => {
                            const owner = () => [item().repo, item().agent ? agentName(item().agent!) : undefined].filter(Boolean).join(" / ") || "—";
                            return (
                              <A
                                href={`/issues/${encodeURIComponent(item().id)}`}
                                testID={`retro-overdue-row-${item().id}`}
                                class="flex-row flex-wrap items-center gap-x-3 gap-y-1 border-t border-line px-4 py-2.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                              >
                                <View class="min-w-44 flex-1 flex-row items-center gap-2">
                                  <Text class="shrink-0 text-xs text-faint tabular-nums">{`#${item().number}`}</Text>
                                  <Text class="min-w-0 flex-1 truncate text-sm font-medium text-ink">{item().title}</Text>
                                </View>
                                <View class="w-24 shrink-0">
                                  <Tag label={t(`shared.status.${item().status}`)} tone={statusTagTone(item().status)} />
                                </View>
                                <Text class="w-36 shrink-0 truncate text-xs text-muted">{owner()}</Text>
                                <Text class="w-24 shrink-0 text-right text-xs font-medium text-berry tabular-nums">
                                  {`+${retroDurationText(item().overdueMs)}`}
                                </Text>
                              </A>
                            );
                          }}
                        </Each>
                        <If when={r().overdueItems.length > RETRO_TABLE_PREVIEW}>
                          <View class="border-t border-line px-3 py-1.5">
                            <Button
                              size="compact"
                              tone="quiet"
                              testID="retro-overdue-toggle"
                              icon={overdueExpanded() ? "collapseAll" : "expandAll"}
                              onPress={() => overdueExpanded.set(!overdueExpanded())}
                            >
                              {overdueExpanded()
                                ? t("web.base.dashboard.retro.breakdown.showLess")
                                : t("web.base.dashboard.retro.breakdown.showAll", { n: r().overdueItems.length })}
                            </Button>
                          </View>
                        </If>
                      </View>
                    </If>
                  </View>

                  <View testID="retro-rework-table" class="overflow-hidden rounded-xl border border-line bg-elevated">
                    <View class="flex-row items-center justify-between gap-2 border-b border-line px-4 py-2.5">
                      <Text class="text-xs font-semibold text-muted">{t("web.base.dashboard.retro.rework.title")}</Text>
                      <CountPill count={r().reworkItems.length} />
                    </View>
                    <If
                      when={r().reworkItems.length > 0}
                      else={
                        <View class="px-4 py-4">
                          <Quiet>{t("web.base.dashboard.retro.rework.empty")}</Quiet>
                        </View>
                      }
                    >
                      <View>
                        <View class="flex-row items-center gap-3 bg-side px-4 py-1.5">
                          <Text class="min-w-0 flex-1 text-xs font-medium text-muted">{t("web.base.dashboard.retro.rework.issue")}</Text>
                          <Text class="w-24 shrink-0 text-xs font-medium text-muted">{t("web.base.dashboard.retro.rework.status")}</Text>
                          <Text class="w-36 shrink-0 text-xs font-medium text-muted">{t("web.base.dashboard.retro.rework.owner")}</Text>
                          <Text class="w-32 shrink-0 text-right text-xs font-medium text-muted">{t("web.base.dashboard.retro.rework.findings")}</Text>
                        </View>
                        <Each of={reworkExpanded() ? r().reworkItems : r().reworkItems.slice(0, RETRO_TABLE_PREVIEW)} key={(item) => item.id}>
                          {(item) => {
                            const owner = () => [item().repo, item().agent ? agentName(item().agent!) : undefined].filter(Boolean).join(" / ") || "—";
                            const findingsLabel = () =>
                              item().unresolvedCount > 0
                                ? `${item().findingsCount} · ${t("web.base.dashboard.retro.rework.unresolved", { n: item().unresolvedCount })}`
                                : `${item().findingsCount} · ${t("web.base.dashboard.retro.rework.allResolved")}`;
                            return (
                              <A
                                href={`/issues/${encodeURIComponent(item().id)}`}
                                testID={`retro-rework-row-${item().id}`}
                                class="flex-row flex-wrap items-center gap-x-3 gap-y-1 border-t border-line px-4 py-2.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                              >
                                <View class="min-w-44 flex-1 flex-row items-center gap-2">
                                  <Text class="shrink-0 text-xs text-faint tabular-nums">{`#${item().number}`}</Text>
                                  <Text class="min-w-0 flex-1 truncate text-sm font-medium text-ink">{item().title}</Text>
                                </View>
                                <View class="w-24 shrink-0">
                                  <Tag label={t(`shared.status.${item().status}`)} tone={statusTagTone(item().status)} />
                                </View>
                                <Text class="w-36 shrink-0 truncate text-xs text-muted">{owner()}</Text>
                                <View class="w-32 shrink-0 items-end">
                                  <Tag label={findingsLabel()} tone={item().unresolvedCount > 0 ? "bad" : "ok"} />
                                </View>
                              </A>
                            );
                          }}
                        </Each>
                        <If when={r().reworkItems.length > RETRO_TABLE_PREVIEW}>
                          <View class="border-t border-line px-3 py-1.5">
                            <Button
                              size="compact"
                              tone="quiet"
                              testID="retro-rework-toggle"
                              icon={reworkExpanded() ? "collapseAll" : "expandAll"}
                              onPress={() => reworkExpanded.set(!reworkExpanded())}
                            >
                              {reworkExpanded()
                                ? t("web.base.dashboard.retro.breakdown.showLess")
                                : t("web.base.dashboard.retro.breakdown.showAll", { n: r().reworkItems.length })}
                            </Button>
                          </View>
                        </If>
                      </View>
                    </If>
                  </View>
                </View>
              </>
            </If>
          </>
        )}
      </If>
    </Scroll>
  );
}
