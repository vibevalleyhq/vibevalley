import { computed, signal, Text, View } from "nsh";

import { list, t } from "@vibevalley/i18n";
import type { BacklogTriageSuggestion, MorningDigest, RepoHealth, RepoHealthStatus } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { ConfirmDialog } from "../../design/ConfirmButton";
import { Icon } from "../../design/Icon";
import { Banner, Quiet } from "../../design/layout";
import { SkeletonLines } from "../../design/Skeleton";
import { toast } from "../../design/toasts";
import { createAct } from "../../infra/act";
import { api, reasonOf } from "../../infra/api";
import { useNow } from "../../infra/base/dom";
import { ago, formatTokens } from "../../infra/base/format";
import { useRefreshSlice } from "../../infra/frame";
import { defineEndpointQuery, mutateEndpoint, ready, resourceTag, retryRead, useQuery, useQueryClient } from "../../infra/query";
import { Link as A } from "../../infra/router";

const morningDigestEndpoint = defineEndpointQuery("issue.digest.get", retryRead);
const morningDigestQuery = () => morningDigestEndpoint({});

const backlogTriageQuery = defineEndpointQuery("issue.triage.list", retryRead);

function healthToneClasses(status: RepoHealthStatus): {
  readonly box: string;
  readonly ink: string;
} {
  switch (status) {
    case "on_track":
      return { box: "bg-ok-soft", ink: "text-ok-ink" };
    case "at_risk":
      return { box: "bg-warn-soft", ink: "text-warn-ink" };
    case "off_track":
      return { box: "bg-bad-soft", ink: "text-berry" };
  }
}

const ENUM_TOKEN_RE = /\b(urgent|high|medium|low|backlog|todo|in_progress|in_review|done|canceled)\b/giu;

/** Localizes raw priority/status enum tokens leaked in triage suggestion text. */
function formatTriageText(text: string): string {
  return text.replace(ENUM_TOKEN_RE, (raw) => {
    const key = raw.toLowerCase();
    switch (key) {
      case "urgent":
      case "high":
      case "medium":
      case "low":
        return t(`shared.priority.${key}`);
      case "backlog":
      case "todo":
      case "in_progress":
      case "in_review":
      case "done":
      case "canceled":
        return t(`shared.status.${key}`);
      default:
        return raw;
    }
  });
}

function TriageSuggestionSection(props: { suggestions: readonly BacklogTriageSuggestion[]; onChanged?: () => void }) {
  const act = createAct();
  const busyId = signal<string | undefined>(undefined);
  const client = useQueryClient();
  const refreshBoard = useRefreshSlice("board");
  const confirmAllOpen = signal(false);

  const confirm = async (id: string) => {
    busyId.set(id);
    try {
      const ok = await act.run(async () => {
        await mutateEndpoint(client, "issue.triage.confirm", { id });
        refreshBoard();
        return true;
      });
      if (ok === true) {
        toast(t("web.issue.digest.triageConfirm"));
        props.onChanged?.();
      }
    } finally {
      if (busyId() === id) busyId.set(undefined);
    }
  };

  const confirmAll = async () => {
    const ids = props.suggestions.map((s) => s.id);
    if (ids.length === 0) return;
    let okCount = 0;
    let failCount = 0;
    await act.run(async () => {
      try {
        const results = await Promise.allSettled(ids.map((id) => api.issue.triage.confirm({ id })));
        for (const r of results) {
          if (r.status === "fulfilled") okCount += 1;
          else failCount += 1;
        }
      } finally {
        await client.invalidateTags([resourceTag.issueDigest(), resourceTag.issueTriage(), resourceTag.issues()]);
        refreshBoard();
      }
      return true;
    });
    if (failCount > 0) {
      toast(t("web.issue.digest.triagePartialFailed", { ok: okCount, failed: failCount }), "bad");
    } else if (okCount > 0) {
      toast(t("web.issue.digest.triageConfirm"));
    }
    if (okCount > 0) props.onChanged?.();
  };

  const dismiss = async (id: string) => {
    busyId.set(id);
    try {
      await act.run(async () => {
        await mutateEndpoint(client, "issue.triage.dismiss", { id });
        return true;
      });
      props.onChanged?.();
    } finally {
      if (busyId() === id) busyId.set(undefined);
    }
  };

  return (
    <>
      <View class="flex-row items-center justify-between gap-2">
        <Text class="text-xs font-semibold text-ink">{t("web.issue.digest.triageTitle")}</Text>
        <If when={props.suggestions.length > 0}>
          <View class="flex-row items-center gap-2">
            <Text class="text-xs text-muted">{t("web.issue.digest.pendingCount", { n: props.suggestions.length })}</Text>
            <Button size="compact" tone="primary" testID="triage-confirm-all" disabled={act.busy()} onPress={() => confirmAllOpen.set(true)}>
              {t("web.issue.digest.triageConfirmAll")}
            </Button>
          </View>
        </If>
      </View>
      <ConfirmDialog
        open={confirmAllOpen()}
        onClose={() => confirmAllOpen.set(false)}
        question={t("web.issue.digest.triageConfirmAllAsk", { n: props.suggestions.length })}
        confirm={t("web.issue.digest.triageConfirmAll")}
        testid="triage-confirm-all-dialog"
        onConfirm={() => {
          confirmAllOpen.set(false);
          void confirmAll();
        }}
      />
      <If when={props.suggestions.length > 0} else={<Quiet>{t("web.issue.digest.triageEmpty")}</Quiet>}>
        <View class="gap-2">
          <Each of={props.suggestions} key={(s) => s.id}>
            {(s) => (
              <View testID={`triage-item-${s().id}`} class="flex-row flex-wrap items-center justify-between gap-3 rounded-lg bg-side px-3 py-2.5">
                <View class="min-w-0 flex-1 gap-0.5">
                  <Text testID={`triage-summary-${s().id}`} class="text-sm font-medium text-ink">
                    {formatTriageText(s().summary)}
                  </Text>
                  <Text class="text-xs text-muted">{formatTriageText(s().reason)}</Text>
                  <A
                    href={`/issues/${encodeURIComponent(s().issueId)}`}
                    testID={`triage-issue-${s().id}`}
                    class="group -mx-1 flex-row items-center gap-1 self-start rounded-sm px-1 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                  >
                    <Text class="truncate text-xs text-muted group-hover:text-ink">{`#${s().issueNumber} ${s().issueTitle}`}</Text>
                    <Icon name="open" size={11} tone="muted" />
                  </A>
                </View>
                <View class="shrink-0 flex-row items-center gap-1.5">
                  <Button
                    size="compact"
                    testID={`triage-confirm-${s().id}`}
                    disabled={busyId() === s().id || (act.busy() && busyId() === undefined)}
                    onPress={() => void confirm(s().id)}
                  >
                    {t("web.issue.digest.triageApply")}
                  </Button>
                  <Button
                    size="compact"
                    tone="quiet"
                    testID={`triage-dismiss-${s().id}`}
                    disabled={busyId() === s().id || (act.busy() && busyId() === undefined)}
                    onPress={() => void dismiss(s().id)}
                  >
                    {t("web.issue.digest.triageDismiss")}
                  </Button>
                </View>
              </View>
            )}
          </Each>
        </View>
      </If>
    </>
  );
}

function healthDetail(h: RepoHealth, now: number): string {
  if (h.status !== "on_track" && h.reasons.length > 0) return list(h.reasons.map((r) => t(`shared.repoHealthReason.${r}`)));
  if (h.lastCommitAt !== undefined) return t("web.issue.digest.healthLastCommit", { ago: ago(h.lastCommitAt, now) });
  return t("web.issue.digest.healthProgress", {
    working: h.inProgressIssues,
    review: h.inReviewIssues,
  });
}

/** Three-part Morning Digest card rendered on DashboardOverview. */
export function MorningDigestPanel() {
  const now = useNow();
  const query = useQuery(() => morningDigestQuery());
  const digest = computed<MorningDigest | undefined>(() => ready(query, undefined));

  return (
    <View testID="dashboard-morning-digest" class="rounded-xl border border-line bg-elevated">
      <View class="flex-row flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-2.5">
        <View class="min-w-0 flex-1 gap-0.5">
          <Text class="text-xs font-semibold text-muted">{t("web.issue.digest.title")}</Text>
          <Text class="text-xs text-faint">{t("web.issue.digest.subtitle")}</Text>
        </View>
        <Button size="compact" icon="refresh" testID="digest-refresh" disabled={query.fetching()} onPress={() => void query.refetch()}>
          {t("web.issue.digest.refresh")}
        </Button>
      </View>

      <If when={query.error()}>
        {(err) => (
          <View class="p-4">
            <Banner tone="bad" role="alert" testID="digest-error">
              <View class="flex-row flex-wrap items-center justify-between gap-2">
                <Text class="min-w-0 flex-1 text-xs text-berry">{reasonOf(err())}</Text>
                <Button size="compact" icon="refresh" onPress={() => void query.refetch()}>
                  {t("web.base.dashboard.retro.retry")}
                </Button>
              </View>
            </Banner>
          </View>
        )}
      </If>

      <If
        when={digest()}
        else={
          <If when={query.fetching()}>
            <View testID="digest-loading" class="p-4">
              <SkeletonLines rows={3} />
            </View>
          </If>
        }
      >
        {(d) => {
          const p = () => d().progress;
          const attentionItems = computed(() => [...p().asking, ...p().stuck, ...p().reviewing].slice(0, 6));
          const hasProgress = () =>
            p().asking.length > 0 ||
            p().reviewing.length > 0 ||
            p().stuck.length > 0 ||
            p().working.length > 0 ||
            p().completedRecent.length > 0 ||
            p().runsTotal > 0;
          return (
            <View class="gap-4 p-4">
              <View testID="digest-part-progress" class="gap-1.5">
                <Text class="text-xs font-semibold text-ink">{t("web.issue.digest.progressTitle")}</Text>
                <If when={hasProgress()} else={<Quiet>{t("web.issue.digest.quiet")}</Quiet>}>
                  <Text class="text-xs text-muted tabular-nums">
                    {t("web.issue.digest.runsLine", {
                      total: p().runsTotal,
                      completed: p().runsCompleted,
                      failed: p().runsFailed,
                      interrupted: p().runsInterrupted,
                    })}
                    {p().tokensSpent > 0 ? ` · ${formatTokens(p().tokensSpent)} tok` : ""}
                  </Text>
                  <If when={attentionItems().length > 0}>
                    <View class="gap-1 pt-1">
                      <Each of={attentionItems()} key={(item) => item.id}>
                        {(item) => (
                          <A href={`/issues/${encodeURIComponent(item().id)}`} class="text-xs text-muted underline hover:text-ink">
                            {`#${item().number} ${item().title}${item().detail ? ` · ${item().detail}` : ""}`}
                          </A>
                        )}
                      </Each>
                    </View>
                  </If>
                  <If when={p().completedRecent.length > 0}>
                    <View testID="digest-completed-recent" class="flex-row flex-wrap items-center gap-1.5 pt-1">
                      <Each of={p().completedRecent.slice(0, 6)} key={(item) => item.id}>
                        {(item) => (
                          <A
                            href={`/issues/${encodeURIComponent(item().id)}`}
                            class="flex-row items-center gap-1 rounded-md border border-line bg-ok-soft/40 px-2 py-0.5 hover:bg-hover"
                          >
                            <Icon name="check" size={10} tone="leaf" />
                            <Text class="max-w-48 truncate text-2xs font-medium text-ink">{`#${item().number} ${item().title}`}</Text>
                          </A>
                        )}
                      </Each>
                    </View>
                  </If>
                </If>
              </View>

              <View testID="digest-part-health" class="gap-1.5 border-t border-line pt-3">
                <Text class="text-xs font-semibold text-ink">{t("web.issue.digest.healthTitle")}</Text>
                <If when={d().repoHealth.length > 0} else={<Quiet>{t("web.issue.digest.emptyHealth")}</Quiet>}>
                  <View testID="digest-health-list">
                    <Each of={d().repoHealth} key={(h) => h.repo}>
                      {(h, i) => {
                        const tone = () => healthToneClasses(h().status);
                        return (
                          <View class={i() > 0 ? "border-t border-line" : ""}>
                            <A
                              href={h().status === "on_track" ? `/repos/${encodeURIComponent(h().repo)}` : `/issues?repo=${encodeURIComponent(h().repo)}`}
                              class="-mx-2 flex-row flex-wrap items-center justify-between gap-2 rounded-md px-2 py-2 hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
                            >
                              <View class="min-w-0 flex-1 flex-row items-center gap-2">
                                <Text class="text-sm font-medium text-ink">{h().repo}</Text>
                                <View class={`rounded-sm px-1.5 py-0.5 ${tone().box}`}>
                                  <Text class={`text-2xs font-medium ${tone().ink}`}>{t(`shared.repoHealth.${h().status}`)}</Text>
                                </View>
                              </View>
                              <Text testID={`digest-health-detail-${h().repo}`} class="truncate text-right text-xs text-muted tabular-nums">
                                {healthDetail(h(), now())}
                              </Text>
                            </A>
                          </View>
                        );
                      }}
                    </Each>
                  </View>
                </If>
              </View>

              <View testID="digest-part-triage" class="gap-1.5 border-t border-line pt-3">
                <TriageSuggestionSection suggestions={d().triage} />
              </View>
            </View>
          );
        }}
      </If>
    </View>
  );
}

/** Inline confirmable backlog triage strip shown on the Backlog scope of IssuesPage. */
export function BacklogTriagePanel() {
  const query = useQuery(() => backlogTriageQuery());
  const items = computed(() => ready(query, []));
  return (
    <If when={items().length > 0}>
      <View testID="backlog-triage-panel" class="mx-3 mt-2 gap-2 rounded-xl border border-line bg-elevated p-3">
        <TriageSuggestionSection suggestions={items()} />
      </View>
    </If>
  );
}
