import { Clipboard, Scroll, signal, Text, View } from "nsh";

import { list, t } from "@vibevalley/i18n";
import type { RepoActivity, RepoHealth, RepoHealthStatus, RepoLanguages, RepoSummary } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { ConfirmButton } from "../../design/ConfirmButton";
import { Dialog } from "../../design/Dialog";
import { OpenTerminal } from "../../design/domain/OpenTerminal";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { Empty, ListCard, ListRow, Card, PageHeader } from "../../design/layout";
import { homeRelativePath, middleEllipsis } from "../../design/textOverflow";
import { Bubble } from "../../design/Tip";
import { toast } from "../../design/toasts";
import { mix } from "../../design/tone";
import { Keyed, useNow } from "../../infra/base/dom";
import { act as hostAct } from "../../infra/bridge";
import { useBoardSlice } from "../../infra/frame";
import { readHostParams } from "../../infra/hostParams";
import { defineEndpointQuery, ready, retryRead, useEndpointMutation, useQuery, useRepos } from "../../infra/query";
import { languageShares, number, sortRepos } from "../../infra/repos";
import { Link as A, useRouter } from "../../infra/router";
import { createMemo, untrack } from "../../infra/solid";
import { useVdpNode } from "../../infra/vdpProbe";
import { dateText, type Recency, recencyOf, recencyText, since } from "./calendar";
import { type Asked, CommitCalendar, Hands, Languages, NewRepoForm, Stat } from "./RepoPanels";

const languagesQuery = defineEndpointQuery("repo.language.list", { ...retryRead, staleTime: 30_000 });
const activityQuery = defineEndpointQuery("repo.activity.get", { ...retryRead, staleTime: 30_000 });
const useSurvey = (repo: () => string) => ({
  languages: useQuery(() => languagesQuery({ id: repo() })),
  activity: useQuery(() => activityQuery({ id: repo() })),
});

/** Recency tint for a repository card, from freshly worked (leaf) to quiet (bark). */
const recencyShade: Record<Recency, () => string> = {
  never: () => mix("bark", 0.16),
  day: () => mix("leaf", 0.35),
  week: () => mix("leaf", 0.24),
  month: () => mix("leaf", 0.14),
  quarter: () => mix("wheat", 0.24),
  older: () => mix("bark", 0.18),
};

const recencyIconTone: Record<Recency, "leaf" | "wheat" | "muted"> = {
  never: "muted",
  day: "leaf",
  week: "leaf",
  month: "leaf",
  quarter: "wheat",
  older: "muted",
};

function healthBadgeClasses(status: RepoHealthStatus): { box: string; ink: string } {
  switch (status) {
    case "on_track":
      return { box: "bg-ok-soft", ink: "text-ok-ink" };
    case "at_risk":
      return { box: "bg-warn-soft", ink: "text-warn-ink" };
    case "off_track":
      return { box: "bg-bad-soft", ink: "text-berry" };
  }
}

/** A repo's recency badge tile. */
function Plot(props: { recency: Recency; size: number; label?: string }) {
  return (
    <View
      role={props.label ? "image" : undefined}
      accessibilityLabel={props.label}
      class="shrink-0 items-center justify-center rounded-md border border-line"
      style={{ width: props.size, height: props.size, backgroundColor: recencyShade[props.recency]() }}
    >
      <Icon name="repos" size={Math.max(16, Math.round(props.size * 0.45))} tone={recencyIconTone[props.recency]} />
    </View>
  );
}

/** `rest` is the path after /repos/. */
export function ReposPage(props: { rest: string }) {
  useVdpNode({ testId: "repos-page", role: "region" });
  const router = useRouter();
  // A minute at a time: enough for "3h ago".
  const now = useNow(60_000);
  const list = useRepos();
  const board = useBoardSlice();
  const sorted = createMemo(() => sortRepos(ready(list, [])));
  const healthFor = (repo: RepoSummary): RepoHealth | undefined => repo.health ?? board()?.repoHealth?.find((h) => h.repo === repo.name);
  const selected = createMemo(() => sorted().find((p) => p.name === (props.rest && decodeURIComponent(props.rest))));
  const creating = signal(false);
  const createMode = signal<"local" | "new" | "github">("github");
  const openAdd = (mode: "local" | "new" | "github") => {
    createMode.set(mode);
    creating.set(true);
  };
  return (
    // The list is the page's side column, against the rail as the chat's and the notes' are (ui/layout.tsx Split edge).
    <View testID="repos-page" class="h-full min-h-0 flex-1">
      <PageHeader
        testid="repos-toolbar"
        right={
          <>
            <Button tone="quiet" icon="folder" testID="mount-local-repo" onPress={() => openAdd("local")}>
              {t("web.repo.mountLocal")}
            </Button>
            <Button tone="primary" icon="add" testID="new-repo" onPress={() => openAdd("github")}>
              {t("web.repo.add")}
            </Button>
          </>
        }
      >
        <Icon name="repos" size={16} />
        <Text role="header" class="min-w-0 truncate text-sm font-semibold text-ink">
          {t("web.base.place.workspace.name")}
        </Text>
      </PageHeader>
      <View class="min-h-0 flex-1 md:flex-row">
        <Scroll class="max-h-60 shrink-0 border-b border-line bg-side md:max-h-none md:w-70 md:border-r md:border-b-0" contentClass="px-2 py-3">
          <ListCard
            bare
            title={t("web.repo.repos")}
            label={t("web.repo.list")}
            testid="repos"
            action={
              <If when={sorted().length > 0}>
                <View class="rounded-sm bg-hover px-1.5 py-px">
                  <Text class="text-2xs font-medium text-muted tabular-nums">{String(sorted().length)}</Text>
                </View>
              </If>
            }
          >
            <If when={ready(list, undefined)} else={<Text class="px-2.5 pb-2 text-sm text-muted">{t("web.repo.finding")}</Text>}>
              <If when={sorted().length > 0} else={<Text class="px-2.5 pb-2 text-sm text-muted">{t("web.repo.none")}</Text>}>
                <ListRow to="/repos" item="" active={!selected()} title={t("web.repo.all")} line={t("web.repo.allLine")} />
                <Each of={sorted()} key={(p) => p.name}>
                  {(p) => {
                    const recency = () => recencyText(recencyOf(p().last, now()));
                    const health = () => healthFor(p());
                    const line = () => {
                      const last = p().last;
                      const base = !p().git ? t("web.repo.notGit") : last !== undefined ? `${recency()} · ${since(last, now())}` : recency();
                      const origin = p().external ? `${t("web.repo.badgeLocal")} · ${base}` : base;
                      const h = health();
                      return h ? `${t(`shared.repoHealth.${h.status}`)} · ${origin}` : origin;
                    };
                    return (
                      <ListRow
                        to={`/repos/${encodeURIComponent(p().name)}`}
                        item={p().name}
                        active={p().name === selected()?.name}
                        title={p().name}
                        line={line()}
                        leading={<Plot recency={recencyOf(p().last, now())} size={40} />}
                      />
                    );
                  }}
                </Each>
              </If>
            </If>
          </ListCard>
        </Scroll>
        <Scroll class="min-h-120 min-w-0 flex-1 bg-page md:min-h-0" contentClass="p-4">
          {/* Keyed by the name, a plain value: the panel's queries ask about this one repo for its life. */}
          <If when={selected()?.name} else={<ReposOverviewEmpty repos={sorted()} healthFor={healthFor} now={now()} onMountLocal={() => openAdd("local")} />}>
            {(name) => <Keyed key={name()}>{() => <RepoPanel name={untrack(name)} repos={sorted} healthFor={healthFor} now={now()} />}</Keyed>}
          </If>
        </Scroll>
      </View>
      <Dialog
        open={creating()}
        onClose={() => creating.set(false)}
        title={createMode() === "local" ? t("web.repo.mountLocal") : t("web.repo.add")}
        size="sm"
        height="fixed"
        scroll={false}
        testid="new-repo-dialog"
      >
        <NewRepoForm
          initialMode={createMode()}
          onDone={(made) => {
            creating.set(false);
            if (made) router.navigate(`/repos/${encodeURIComponent(made.name)}`);
          }}
        />
      </Dialog>
    </View>
  );
}

function ReposOverviewEmpty(props: {
  repos: readonly RepoSummary[];
  healthFor: (r: RepoSummary) => RepoHealth | undefined;
  now: number;
  onMountLocal: () => void;
}) {
  return (
    <If
      when={props.repos.length > 0}
      else={
        <Empty
          icon="repos"
          testid="repos-empty"
          action={
            <Button icon="folder" testID="repos-empty-mount" onPress={props.onMountLocal}>
              {t("web.repo.mountLocal")}
            </Button>
          }
        >
          {t("web.repo.none")}
        </Empty>
      }
    >
      <View testID="repos-all-overview" class="mx-auto w-full max-w-4xl gap-3">
        <Card title={t("web.repo.allOverviewTitle", { n: props.repos.length })} testid="repos-overview-card">
          <View class="gap-1">
            <Each of={props.repos} key={(r) => r.name}>
              {(r, i) => {
                const h = () => props.healthFor(r());
                const style = () => (h() ? healthBadgeClasses(h()!.status) : undefined);
                return (
                  <A
                    href={`/repos/${encodeURIComponent(r().name)}`}
                    testID={`repos-overview-row-${r().name}`}
                    class={`flex-row items-center justify-between gap-3 rounded-md px-2.5 py-2 hover:bg-hover ${i() > 0 ? "border-t border-line" : ""}`}
                  >
                    <View class="min-w-0 flex-1 flex-row items-center gap-2.5">
                      <Plot recency={recencyOf(r().last, props.now)} size={28} />
                      <View class="min-w-0 flex-1">
                        <Text class="truncate text-sm font-medium text-ink">{r().name}</Text>
                        <Text class="truncate font-mono text-2xs text-faint">{formatRepoPath(r().path)}</Text>
                      </View>
                    </View>
                    <If when={h()}>
                      {(health) => (
                        <View class="shrink-0 flex-row items-center gap-2">
                          <Text class="text-xs text-muted tabular-nums">
                            {t("web.issue.digest.healthProgress", { working: health().inProgressIssues, review: health().inReviewIssues })}
                          </Text>
                          <View class={`rounded-sm px-1.5 py-0.5 ${style()?.box ?? ""}`}>
                            <Text class={`text-2xs font-medium ${style()?.ink ?? "text-muted"}`}>{t(`shared.repoHealth.${health().status}`)}</Text>
                          </View>
                        </View>
                      )}
                    </If>
                  </A>
                );
              }}
            </Each>
          </View>
        </Card>
      </View>
    </If>
  );
}

function RepoPanel(props: { name: string; repos: () => RepoSummary[]; healthFor: (r: RepoSummary) => RepoHealth | undefined; now: number }) {
  const repo = createMemo<RepoSummary | undefined>((last) => props.repos().find((p) => p.name === props.name) ?? last);
  return (
    <View testID="repo" class="mx-auto w-full max-w-4xl gap-3">
      <If when={repo()}>{(p) => <Details repo={p()} health={props.healthFor(p())} now={props.now} />}</If>
    </View>
  );
}

function RepoHealthCard(props: { health: RepoHealth }) {
  const reasonText = () => list(props.health.reasons.map((r) => t(`shared.repoHealthReason.${r}`)));
  const style = () => healthBadgeClasses(props.health.status);
  const repoParam = () => encodeURIComponent(props.health.repo);
  const repoIssuesHref = (extra?: string) => `/issues?repo=${repoParam()}${extra ? `&${extra}` : ""}`;
  return (
    <Card title={t("web.repo.health.title")} testid="repo-health-card">
      <If when={props.health.status !== "on_track" && props.health.reasons.length > 0}>
        <View testID="repo-health-verdict" class={`flex-row items-center gap-2 self-start rounded-md px-2 py-1 ${style().box}`}>
          <Icon name="warn" size={14} tone={props.health.status === "off_track" ? "berry" : "wheat"} />
          <Text class={`text-sm font-medium ${style().ink}`}>{reasonText()}</Text>
        </View>
      </If>
      <View class="flex-row flex-wrap gap-x-6 gap-y-2">
        <HealthCountStat
          testid="repo-stat-open"
          label={t("web.repo.health.open")}
          count={props.health.openIssues}
          href={repoIssuesHref("status=todo,in_progress")}
        />
        <HealthCountStat
          testid="repo-stat-in-progress"
          label={t("web.repo.health.inProgress")}
          count={props.health.inProgressIssues}
          href={repoIssuesHref("status=in_progress")}
        />
        <HealthCountStat
          testid="repo-stat-in-review"
          label={t("web.repo.health.inReview")}
          count={props.health.inReviewIssues}
          href={repoIssuesHref("status=in_review")}
        />
        <HealthCountStat
          testid="repo-risk-blocked"
          label={t("web.repo.health.blocked")}
          count={props.health.blockedIssues}
          href={repoIssuesHref("scope=attention")}
          risk
        />
        <HealthCountStat
          testid="repo-risk-stuck"
          label={t("web.repo.health.stuck")}
          count={props.health.stuckIssues}
          href={repoIssuesHref("scope=attention")}
          risk
        />
        <HealthCountStat
          testid="repo-stat-asking"
          label={t("web.repo.health.asking")}
          count={props.health.askingIssues}
          href={repoIssuesHref("scope=attention")}
          risk
        />
        <HealthCountStat
          testid="repo-risk-failed-checks"
          label={t("web.repo.health.failedChecks")}
          count={props.health.failedChecks}
          href={repoIssuesHref("scope=attention")}
          risk
        />
        <HealthCountStat
          testid="repo-risk-overdue"
          label={t("web.repo.health.overdue")}
          count={props.health.overdueIssues}
          href={repoIssuesHref("scope=attention")}
          risk
        />
      </View>
    </Card>
  );
}

function HealthCountStat(props: { label: string; count: number; href: string; testid: string; risk?: boolean }) {
  return (
    <If
      when={props.count > 0}
      else={
        <View class="min-w-18 gap-0.5 opacity-55">
          <Text class="text-xs text-faint">{props.label}</Text>
          <Text class="text-sm font-medium tabular-nums text-faint">0</Text>
        </View>
      }
    >
      <A
        href={props.href}
        testID={props.testid}
        accessibilityLabel={t("web.repo.health.showIssues", { label: props.label, n: props.count })}
        class="min-w-18 gap-0.5 rounded-sm hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus"
      >
        <Text class="text-xs text-muted">{props.label}</Text>
        <Text class={`text-sm font-semibold tabular-nums ${props.risk === true ? "text-warn-ink" : "text-ink"}`}>{String(props.count)}</Text>
      </A>
    </If>
  );
}

function Details(props: { repo: RepoSummary; health: RepoHealth | undefined; now: number }) {
  // Keyed by the name: the queries ask about this one repo for the panel's life.
  const name = untrack(() => props.repo.name);
  const survey = useSurvey(() => name);
  return (
    <>
      <Overview repo={props.repo} health={props.health} languages={survey.languages} activity={survey.activity} now={props.now} />
      <If when={props.health}>{(h) => <RepoHealthCard health={h()} />}</If>
      <Languages languages={survey.languages} />
      <CommitCalendar activity={survey.activity} />
      <Hands activity={ready(survey.activity, undefined)} />
    </>
  );
}

/** Replaces home prefix with `~/` and middle-ellipsizes overly long local paths for display while preserving full path for tooltips and copy. */
function formatRepoPath(rawPath: string, maxLen = 44): string {
  const trimmed = rawPath.trim();
  if (trimmed === "") return "";
  const normalized = homeRelativePath(trimmed);
  if (normalized.length <= maxLen) return normalized;
  const sep = normalized.includes("/") ? "/" : "\\";
  const parts = normalized.split(sep).filter((p) => p.length > 0);
  const leadingSep = normalized.startsWith(sep) ? sep : "";
  if (parts.length >= 3) {
    const first = `${leadingSep}${parts[0] ?? ""}`;
    const lastTwo = `${parts[parts.length - 2] ?? ""}${sep}${parts[parts.length - 1] ?? ""}`;
    const withTwo = `${first}${sep}…${sep}${lastTwo}`;
    if (withTwo.length <= maxLen) return withTwo;
    const lastOne = parts[parts.length - 1] ?? "";
    const withOne = `${first}${sep}…${sep}${lastOne}`;
    if (withOne.length <= maxLen) return withOne;
  }
  const keepTail = Math.max(8, Math.floor((maxLen - 1) * 0.6));
  const keepHead = Math.max(4, maxLen - 1 - keepTail);
  return `${normalized.slice(0, keepHead)}…${normalized.slice(-keepTail)}`;
}

async function copyPath(path: string) {
  try {
    await Clipboard.writeText(path);
    toast(t("web.repo.copied", { path }));
  } catch {
    toast(t("web.repo.notCopied"));
  }
}

function Overview(props: { repo: RepoSummary; health: RepoHealth | undefined; languages: Asked<RepoLanguages>; activity: Asked<RepoActivity>; now: number }) {
  const router = useRouter();
  const unmountMut = useEndpointMutation("repo.unmount");
  const unmountRepo = async () => {
    const repoName = props.repo.name;
    try {
      await unmountMut.mutateAsync({ id: repoName });
      toast(t("web.repo.unmounted", { name: repoName }));
      router.navigate("/repos");
    } catch {
      // Refusal already surfaced by useEndpointMutation.
    }
  };
  const recency = createMemo(() => recencyOf(props.repo.last, props.now));
  const counted = () => ready(props.languages, undefined);
  const worked = () => ready(props.activity, undefined);
  const lines = createMemo(() => counted()?.languages.reduce((n, l) => n + l.code + l.comments, 0));
  const notCounted = () => !!props.languages.error();
  const firstCommit = () => {
    const w = worked();
    return w?.first !== undefined
      ? dateText(w.first)
      : w
        ? t("web.repo.noCommits")
        : props.activity.fetching()
          ? t("web.base.form.asking")
          : t("web.repo.noCommits");
  };
  const codeLines = () => {
    const n = lines();
    return n !== undefined
      ? t("web.repo.lines", { n: number(n) })
      : notCounted()
        ? t("web.repo.uncounted")
        : props.languages.fetching()
          ? t("web.base.form.asking")
          : t("web.repo.uncounted");
  };
  const languageCount = createMemo(() => {
    const c = counted();
    return c ? languageShares(c.languages, undefined).length : undefined;
  });
  const commitTotal = () => {
    const w = worked();
    return w ? t("web.repo.commits", { n: number(w.total) }) : props.activity.fetching() ? t("web.base.form.asking") : t("web.repo.commits", { n: "0" });
  };
  const languageTotal = () => {
    const count = languageCount();
    return count !== undefined
      ? t("web.repo.kinds", { n: count })
      : notCounted()
        ? t("web.repo.uncounted")
        : props.languages.fetching()
          ? t("web.base.form.asking")
          : t("web.repo.uncounted");
  };
  const busy = createMemo(() => props.languages.fetching() || props.activity.fetching());
  const badge = () => {
    switch (recency()) {
      case "day":
      case "week":
      case "month":
        return { box: "bg-ok-soft", ink: "text-ok-ink" };
      case "quarter":
        return { box: "bg-warn-soft", ink: "text-warn-ink" };
      case "older":
      case "never":
        return { box: "bg-hover", ink: "text-muted" };
    }
  };
  return (
    <View testID="repo-overview" class="gap-3 rounded-lg border border-line bg-page p-4">
      <View class="flex-row items-center gap-3">
        <Plot recency={recency()} size={40} label={t("web.repo.recency.label", { label: recencyText(recency()) })} />
        <View class="min-w-0 flex-1 flex-row flex-wrap items-center gap-2.5">
          <Text role="header" class="truncate text-xl font-semibold text-ink">
            {props.repo.name}
          </Text>
          <View testID="repo-origin-badge" class="rounded-sm bg-hover px-1.5 py-0.5">
            <Text class="text-xs font-medium text-muted">{props.repo.external ? t("web.repo.badgeLocal") : t("web.repo.badgeManaged")}</Text>
          </View>
          <View class={`rounded-sm px-1.5 py-0.5 ${badge().box}`}>
            <Text class={`text-xs font-medium ${badge().ink}`}>{recencyText(recency())}</Text>
          </View>
        </View>
        <View testID="repo-count-row" class="shrink-0 flex-row items-center gap-1.5">
          <If when={counted()}>{(c) => <Text class="text-xs tabular-nums text-faint">{t("web.repo.countedAgo", { ago: since(c().at, props.now) })}</Text>}</If>
          <IconButton
            icon="refresh"
            testid="repo-recount"
            label={busy() ? t("web.repo.counting") : t("web.repo.recount")}
            disabled={busy()}
            onClick={() => {
              void Promise.allSettled([props.languages.refetch(), props.activity.refetch()]);
            }}
          />
          <If when={props.repo.external}>
            <ConfirmButton
              testid="repo-unmount"
              icon="close"
              tone="danger"
              label={unmountMut.pending() ? t("web.repo.unmounting") : t("web.repo.unmount")}
              title={t("web.repo.unmountTip")}
              disabled={unmountMut.pending()}
              onConfirm={unmountRepo}
            />
          </If>
        </View>
      </View>
      <View class="gap-3 pl-13">
        <View class="flex-row flex-wrap gap-x-6 gap-y-2">
          <Stat label={t("web.repo.firstCommit")} value={firstCommit()} />
          <Stat label={t("web.repo.commitCount")} value={commitTotal()} />
          <Stat label={t("web.repo.code")} value={codeLines()} />
          <Stat label={t("web.repo.languages")} value={languageTotal()} />
        </View>
        <View class="flex-row flex-wrap items-center gap-1.5">
          <Icon name="folder" size={14} tone="muted" />
          <View class="min-w-0 shrink" tooltip={<Bubble text={props.repo.path} />}>
            <Text testID="repo-path" style={middleEllipsis} class="line-clamp-1 min-w-0 font-mono text-xs text-muted">
              {formatRepoPath(props.repo.path)}
            </Text>
          </View>
          <IconButton icon="copy" size={14} testid="repo-copy" label={t("web.repo.copyPath")} onClick={() => void copyPath(props.repo.path)} />
          <OpenTerminal cwd={props.repo.path} title={props.repo.name} testid="repo-terminal" />
          <If when={readHostParams().globalShell}>
            <Button size="compact" icon="terminal" testID="repo-open-workspace" onPress={() => hostAct({ type: "activate_path", path: props.repo.path })}>
              {t("web.repo.openWorkspace")}
            </Button>
          </If>
        </View>
      </View>
    </View>
  );
}
