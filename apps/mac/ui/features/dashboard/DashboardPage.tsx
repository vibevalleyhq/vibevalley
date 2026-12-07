import { computed, keymap, Scroll, signal, Text, View } from "nsh";

import { t } from "@vibevalley/i18n";

import { Button } from "../../design/Button";
import { AgentFace, OrchestratorFace } from "../../design/domain/Face";
import { Icon } from "../../design/Icon";
import { PageHeader, Quiet } from "../../design/layout";
import { Segmented } from "../../design/Segmented";
import { CountPill, Dot } from "../../design/Tag";
import { useOrchestrators } from "../../infra/agents";
import { useActive } from "../../infra/base/activity";
import { useNow } from "../../infra/base/dom";
import { ago, spentText } from "../../infra/base/format";
import { useBoardSlice, useInboxSlice, useIssuesMap, useSessionsSlice } from "../../infra/frame";
import { ready, useAgentsMap, useQuery, useRuntimes } from "../../infra/query";
import { Link as A, useRouter } from "../../infra/router";
import { useVdpNode } from "../../infra/vdpProbe";
import { allSessionsQuery, buildRunEntries, runActivityAt, type RunApprovals, type RunEntry, RunsPage, runStatusOf, statusMeta } from "../agent";
import { quotaOf } from "../agent/runtime/quota";
import { ChannelSidePane } from "../channel";
import { waitingOnUser, waitingTargetHref } from "../inbox";
import { KpiCard } from "./Kpi";
import { MorningDigestPanel } from "./MorningDigestPanel";
import { RetroView } from "./RetroView";

export type DashboardTab = "overview" | "retro" | "runs";

function tabPath(tab: DashboardTab): string {
  switch (tab) {
    case "overview":
      return "/dashboard";
    case "retro":
      return "/dashboard/retro";
    case "runs":
      return "/dashboard/runs";
  }
}

function entryTitle(entry: RunEntry): string {
  switch (entry.kind) {
    case "orchestrator":
      return entry.agent.name;
    case "worker":
      return entry.live?.name ?? entry.session.name;
  }
}

function inboxItemHref(target: { readonly kind: string; readonly id?: string }): string {
  switch (target.kind) {
    case "issue":
      return target.id ? `/issues/${encodeURIComponent(target.id)}` : "/issues";
    case "session":
      return target.id ? `/dashboard/runs?session=${encodeURIComponent(target.id)}` : "/dashboard/runs";
    case "runtime":
      return "/runtimes";
    default:
      return "/chat";
  }
}

function DashboardOverview() {
  const sessionsSlice = useSessionsSlice();
  const board = useBoardSlice();
  const inbox = useInboxSlice();
  const orchestrators = useOrchestrators();
  const agentById = useAgentsMap();
  const runtimes = useRuntimes();
  const sessions = useQuery(allSessionsQuery);
  const now = useNow();
  const pageActive = useActive();

  const workingSessions = computed(() => (sessionsSlice()?.sessions ?? []).filter((s) => s.freeUser !== true && s.phase._tag === "working"));
  const waitingCount = computed(() => waitingOnUser(inbox()?.items ?? []));
  const waitingHref = computed(() => waitingTargetHref(inbox()?.items ?? []));
  const laneCounts = computed(() => board()?.boardSummary.laneCounts);
  const openIssueCount = computed(() => (laneCounts()?.todo ?? 0) + (laneCounts()?.inProgress ?? 0));
  const reviewIssueCount = computed(() => laneCounts()?.inReview ?? 0);
  const slicesReady = computed(() => board() !== undefined && sessionsSlice() !== undefined && inbox() !== undefined);

  const issueById = useIssuesMap();
  let cachedEntries: readonly RunEntry[] = [];
  const allEntries = computed(() => {
    if (!pageActive()) return cachedEntries;
    cachedEntries = buildRunEntries({
      orchestrators: orchestrators(),
      sessions: ready(sessions, []),
      liveSessions: sessionsSlice()?.sessions ?? [],
      issues: board()?.issues ?? [],
    });
    return cachedEntries;
  });
  const recentRuns = computed(() => allEntries().slice(0, 5));

  const recentSpendSummary = computed(() => {
    let tokens = 0;
    let cny = 0;
    let hasCny = false;
    const cutoff = now() - 86_400_000;
    for (const entry of allEntries()) {
      if (runActivityAt(entry) < cutoff && !entry.active) continue;
      const spent =
        entry.kind === "worker"
          ? (entry.live?.spent ?? entry.session.spent ?? entry.live?.lastRun?.spent ?? entry.session.lastRun?.spent)
          : (entry.live?.spent ?? entry.live?.lastRun?.spent);
      if (!spent) continue;
      tokens += spent.tokens;
      if (spent.cny !== undefined) {
        cny += spent.cny;
        hasCny = true;
      }
    }
    return tokens > 0 ? spentText({ tokens, ...(hasCny ? { cny } : {}) }) : undefined;
  });

  type ActionItem = {
    readonly key: string;
    readonly href: string;
    readonly title: string;
    readonly meta: string;
    readonly tone: "bad" | "warn" | "info";
    readonly testid?: string | undefined;
  };

  const actionQueue = computed<readonly ActionItem[]>(() => {
    const out: ActionItem[] = [];
    for (const item of inbox()?.items ?? []) {
      if (item.target.kind === "chat") continue;
      out.push({
        key: `inbox:${item.id}`,
        href: inboxItemHref(item.target),
        title: item.who || t("web.base.dashboard.pending.waiting"),
        meta: item.text || t("web.base.dashboard.pending.waiting"),
        tone: "bad",
      });
    }
    for (const entry of allEntries()) {
      const status = runStatusOf(entry);
      if (status !== "failed" && status !== "interrupted") continue;
      out.push({
        key: `run:${entry.id}`,
        href: `/dashboard/runs?session=${encodeURIComponent(entry.id)}`,
        title: entryTitle(entry),
        meta: t(`web.session.hub.status.${status}`),
        tone: "bad",
      });
    }
    for (const issue of board()?.issues ?? []) {
      if (issue.status !== "in_review") continue;
      out.push({
        key: `review:${issue.id}`,
        href: `/issues/${encodeURIComponent(issue.id)}`,
        title: `#${issue.number} ${issue.title}`,
        meta: t("web.base.dashboard.pending.inReview"),
        tone: "warn",
      });
    }
    return out.slice(0, 6);
  });

  const fleetRuntimes = computed(() => ready(runtimes, []).filter((r) => r.settings.enabled));

  return (
    <Scroll testID="dashboard-overview" class="min-h-0 flex-1 bg-page" contentClass="mx-auto w-full max-w-5xl gap-5 p-6">
      <View class="flex-row flex-wrap gap-3">
        <KpiCard
          href="/dashboard/runs?scope=active"
          testid="dashboard-stat-working"
          icon="log"
          label={t("web.base.dashboard.stats.working")}
          value={String(workingSessions().length)}
          sub={recentSpendSummary()}
        />
        <KpiCard
          href={waitingHref()}
          testid="dashboard-stat-waiting"
          icon="chat"
          label={t("web.base.dashboard.stats.waiting")}
          value={String(waitingCount())}
          alert={waitingCount() > 0}
        />
        <KpiCard
          href="/issues?status=todo,in_progress"
          testid="dashboard-stat-issues"
          icon="issues"
          label={t("web.base.dashboard.stats.issues")}
          value={String(openIssueCount())}
        />
        <KpiCard
          href="/issues?status=in_review"
          testid="dashboard-stat-review"
          icon="check"
          label={t("web.base.dashboard.stats.review")}
          value={String(reviewIssueCount())}
          tone={reviewIssueCount() > 0 ? "warn" : undefined}
        />
      </View>

      <View class="flex-row flex-wrap items-start gap-4">
        <View testID="dashboard-pulse" class="min-w-72 flex-1 rounded-xl border border-line bg-elevated">
          <View class="flex-row items-center justify-between gap-2 border-b border-line px-4 py-2.5">
            <View class="flex-row items-center gap-2">
              <Text class="text-xs font-semibold text-muted">{t("web.base.dashboard.pulse.title")}</Text>
              <CountPill count={workingSessions().length} />
              <If when={workingSessions().length > 0}>
                <Text class="text-2xs text-faint">{t("web.base.dashboard.pulse.active", { n: workingSessions().length })}</Text>
              </If>
            </View>
            <A href="/dashboard/runs" testID="dashboard-open-runs" class="text-xs text-muted underline hover:text-ink">
              {t("web.base.dashboard.pulse.openRuns")}
            </A>
          </View>
          <If
            when={workingSessions().length > 0}
            else={
              <View class="px-4 py-5">
                <Quiet>{t("web.base.dashboard.pulse.empty")}</Quiet>
              </View>
            }
          >
            <View>
              <Each of={workingSessions().slice(0, 6)} key={(s) => s.id}>
                {(s, i) => {
                  const profileId = () => s().profile ?? "";
                  const issue = () => (s().issue ? issueById().get(s().issue!) : undefined);
                  const issueText = () => (issue() ? `#${issue()!.number} ${issue()!.title}` : s().issue);
                  const isOrch = () => s().orchestrator === true;
                  const contextPct = () => {
                    const tel = s().telemetry;
                    if (!tel || (tel.contextWindow ?? 0) <= 0 || (tel.contextUsed ?? 0) <= 0) return 0;
                    return Math.min(100, Math.round(((tel.contextUsed ?? 0) / (tel.contextWindow ?? 1)) * 100));
                  };
                  const spentLabel = () => (s().spent ? spentText(s().spent!) : undefined);
                  return (
                    <A
                      href={`/dashboard/runs?session=${encodeURIComponent(s().id)}`}
                      class={`flex-row items-center gap-3 px-4 py-2.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus ${i() > 0 ? "border-t border-line" : ""}`}
                    >
                      <If
                        when={isOrch()}
                        else={<AgentFace agentId={profileId()} name={s().name} runtime={s().runtime} look={agentById().get(profileId())?.look} size={26} />}
                      >
                        <OrchestratorFace size={26} agent={profileId()} />
                      </If>
                      <View class="min-w-0 flex-1 gap-0.5">
                        <View class="flex-row items-center gap-1.5">
                          <Text class="min-w-0 shrink truncate text-sm font-medium text-ink">{s().name}</Text>
                          <If when={contextPct() >= 80}>
                            <Text class="shrink-0 rounded-sm bg-warn-soft px-1 py-px text-2xs font-medium text-warn-ink tabular-nums">
                              {`${contextPct()}%`}
                            </Text>
                          </If>
                        </View>
                        <Text class="truncate text-xs text-muted">{s().phaseText || issueText() || s().runtime}</Text>
                      </View>
                      <View class="shrink-0 items-end gap-0.5">
                        <Dot tone="water" size={7} ring={false} />
                        <If when={spentLabel()}>{(cost) => <Text class="text-2xs text-faint tabular-nums">{cost()}</Text>}</If>
                      </View>
                    </A>
                  );
                }}
              </Each>
              <If when={workingSessions().length > 6}>
                <A
                  href="/dashboard/runs?scope=active"
                  testID="dashboard-pulse-more"
                  class="flex-row items-center justify-center gap-1 border-t border-line px-4 py-2 text-xs font-medium text-muted hover:bg-hover hover:text-ink"
                >
                  <Text class="text-xs font-medium text-muted tabular-nums">{`+${workingSessions().length - 6}`}</Text>
                  <Icon name="next" size={12} tone="muted" />
                </A>
              </If>
            </View>
          </If>
        </View>

        <View testID="dashboard-pending" class="min-w-64 flex-1 rounded-xl border border-line bg-elevated">
          <View class="flex-row items-center justify-between gap-2 border-b border-line px-4 py-2.5">
            <View class="flex-row items-center gap-2">
              <Text class="text-xs font-semibold text-muted">{t("web.base.dashboard.pending.title")}</Text>
              <If when={actionQueue().length > 0}>
                <CountPill count={actionQueue().length} tone={waitingCount() > 0 ? "bad" : "neutral"} />
              </If>
            </View>
            <A href="/issues" testID="dashboard-open-issues" class="text-xs text-muted underline hover:text-ink">
              {t("web.base.dashboard.pending.openIssues")}
            </A>
          </View>
          <If
            when={actionQueue().length > 0}
            else={
              <If when={slicesReady()}>
                <View testID="dashboard-pending-empty" class="flex-row items-center gap-3 px-4 py-5">
                  <Icon name="check" size={16} tone="leaf" />
                  <View class="min-w-0 flex-1 gap-0.5">
                    <Text class="text-sm font-medium text-ink">{t("web.base.dashboard.pending.zeroTitle")}</Text>
                    <Text class="text-xs text-muted">{t("web.base.dashboard.pending.empty")}</Text>
                  </View>
                </View>
              </If>
            }
          >
            <View>
              <Each of={actionQueue()} key={(item) => item.key}>
                {(item, i) => (
                  <A
                    href={item().href}
                    testID={`dashboard-action-${item().key}`}
                    class={`flex-row items-center gap-2.5 px-4 py-2.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus ${i() > 0 ? "border-t border-line" : ""}`}
                  >
                    <Dot tone={item().tone === "bad" ? "berry" : item().tone === "warn" ? "wheat" : "water"} size={7} ring={false} />
                    <View class="min-w-0 flex-1 gap-0.5">
                      <Text class="truncate text-sm font-medium text-ink">{item().title}</Text>
                      <Text class="truncate text-xs text-muted">{item().meta}</Text>
                    </View>
                    <Icon name="open" size={12} tone="faint" />
                  </A>
                )}
              </Each>
            </View>
          </If>
        </View>
      </View>

      <MorningDigestPanel />

      <View testID="dashboard-recent-runs" class="rounded-xl border border-line bg-elevated">
        <View class="flex-row items-center justify-between gap-2 border-b border-line px-4 py-2.5">
          <Text class="text-xs font-semibold text-muted">{t("web.base.dashboard.recent.title")}</Text>
          <A href="/dashboard/runs" class="text-xs text-muted underline hover:text-ink">
            {t("web.base.dashboard.pulse.openRuns")}
          </A>
        </View>
        <If
          when={recentRuns().length > 0}
          else={
            <View class="px-4 py-5">
              <Quiet>{t("web.base.dashboard.recent.empty")}</Quiet>
            </View>
          }
        >
          <View>
            <Each of={recentRuns()} key={(entry) => `${entry.kind}:${entry.id}`}>
              {(entry, i) => {
                const badge = () => runStatusOf(entry());
                const at = () => runActivityAt(entry());
                return (
                  <A
                    href={`/dashboard/runs?session=${encodeURIComponent(entry().id)}`}
                    class={`flex-row items-center justify-between gap-3 px-4 py-2.5 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus ${i() > 0 ? "border-t border-line" : ""}`}
                  >
                    <View class="min-w-0 flex-1 flex-row items-center gap-2.5">
                      <Dot tone={statusMeta(badge()).dot} size={7} ring={false} />
                      <Text class="truncate text-sm font-medium text-ink">{entryTitle(entry())}</Text>
                      <Text class="truncate text-xs text-muted">{t(`web.session.hub.status.${badge()}`)}</Text>
                    </View>
                    <If when={at() > 0}>
                      <Text class="shrink-0 text-xs text-faint tabular-nums">{ago(at(), now())}</Text>
                    </If>
                  </A>
                );
              }}
            </Each>
          </View>
        </If>
      </View>

      <If when={fleetRuntimes().length > 0}>
        <View testID="dashboard-fleet-health" class="rounded-xl border border-line bg-elevated">
          <View class="flex-row items-center justify-between gap-2 border-b border-line px-4 py-2.5">
            <Text class="text-xs font-semibold text-muted">{t("web.base.place.runtimes.label")}</Text>
            <A href="/runtimes" testID="dashboard-open-runtimes" class="text-xs text-muted underline hover:text-ink">
              {t("web.base.place.runtimes.label")}
            </A>
          </View>
          <View class="flex-row flex-wrap gap-2.5 p-3">
            <Each of={fleetRuntimes()} key={(r) => r.id}>
              {(rt) => {
                const q = () => quotaOf(rt());
                const ok = () => rt().installation.status === "available";
                const barTone = () => (q().level === "empty" ? "bg-berry" : q().level === "low" ? "bg-wheat" : q().level === "gold" ? "bg-accent" : "bg-leaf");
                return (
                  <A
                    href={ok() ? `/dashboard/runs?runtime=${encodeURIComponent(rt().id)}` : "/runtimes"}
                    testID={`dashboard-fleet-${rt().id}`}
                    class="min-w-44 flex-1 gap-1.5 rounded-lg border border-line bg-page px-3 py-2 hover:border-faint hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                  >
                    <View class="flex-row items-center justify-between gap-2">
                      <View class="min-w-0 flex-1 flex-row items-center gap-1.5">
                        <Dot tone={ok() ? "leaf" : "berry"} size={6} ring={false} />
                        <Text class="truncate text-xs font-medium text-ink">{rt().preset.label}</Text>
                      </View>
                      <If when={q().short}>
                        <Text class="shrink-0 text-2xs font-medium text-muted tabular-nums">{q().short}</Text>
                      </If>
                    </View>
                    <View class="h-1 w-full overflow-hidden rounded-full bg-hover">
                      <View class={`h-full rounded-full ${barTone()}`} style={{ width: `${Math.round(q().fill * 100)}%` }} />
                    </View>
                  </A>
                );
              }}
            </Each>
          </View>
        </View>
      </If>
    </Scroll>
  );
}

export function DashboardPage(props: { tab?: DashboardTab | undefined; approvals?: RunApprovals }) {
  useVdpNode({ testId: "dashboard-page", role: "region" });
  const router = useRouter();
  const sessionsSlice = useSessionsSlice();
  const pageActive = useActive();
  const chatOpen = signal(false);
  keymap.bind(
    {
      "mod+.": () => {
        if (!pageActive()) return false;
        chatOpen.set(!chatOpen());
        return true;
      },
    },
    { when: "always", overFocused: true },
  );
  const tab = () => props.tab ?? "overview";
  const activeCount = computed(() => (sessionsSlice()?.sessions ?? []).filter((s) => s.freeUser !== true && s.phase._tag === "working").length);
  return (
    <View testID="dashboard-page" class="h-full min-h-0 flex-1 flex-row overflow-hidden bg-page">
      <View class="min-h-0 min-w-0 flex-1">
        <PageHeader
          testid="dashboard-header"
          title={t("web.base.dashboard.title")}
          width={tab() === "runs" ? "wide" : "manage"}
          right={
            <View class="flex-row items-center gap-2">
              <Segmented
                label={t("web.base.dashboard.tabsLabel")}
                testid="dashboard-tabs"
                value={tab()}
                options={[
                  { value: "overview", label: t("web.base.dashboard.tab.overview") },
                  { value: "retro", label: t("web.base.dashboard.tab.retro") },
                  {
                    value: "runs",
                    label: t("web.base.dashboard.tab.runs"),
                    count: activeCount() > 0 ? activeCount() : undefined,
                    countTone: "water",
                  },
                ]}
                onChange={(next) => router.navigate(tabPath(next))}
              />
              <Button size="compact" icon="chat" testID="dashboard-toggle-chat" onPress={() => chatOpen.set(!chatOpen())}>
                {t("web.note.whiteboard.chatWithOrchestrator")}
              </Button>
            </View>
          }
        />
        <If when={tab() === "overview"}>
          <DashboardOverview />
        </If>
        <If when={tab() === "retro"}>
          <RetroView />
        </If>
        <If when={tab() === "runs"}>
          <View class="min-h-0 flex-1">
            <RunsPage approvals={props.approvals} />
          </View>
        </If>
      </View>
      <If when={chatOpen()}>
        <View testID="dashboard-chat-drawer" class="min-h-0 w-88 shrink-0 border-l border-line bg-side">
          <ChannelSidePane onClose={() => chatOpen.set(false)} />
        </View>
      </If>
    </View>
  );
}
