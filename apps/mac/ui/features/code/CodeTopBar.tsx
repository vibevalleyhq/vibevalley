import { computed, Scroll, signal, Text, View } from "nsh";
import { Input } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { HostGitPanelFrame, HostGitWorktree } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { Icon } from "../../design/Icon";
import type { IconName } from "../../design/icons";
import { Popover } from "../../design/Popover";
import { act } from "../../infra/bridge";
import { type CodeRepoOption, currentWorktreeLabel, filterBranches, formatRelativeTime, normPath } from "./model";

interface SlotButtonProps {
  readonly testId: string;
  readonly icon: IconName;
  readonly label: string;
  readonly value: string;
  readonly meta?: string;
  readonly active?: boolean;
  readonly disabled?: boolean;
}

function SlotTrigger(props: SlotButtonProps) {
  return (
    <View
      testID={props.testId}
      class={`h-full w-full min-w-0 flex-row items-center gap-2 overflow-hidden border-r border-line px-3 ${props.disabled === true ? "opacity-50" : "cursor-pointer hover:bg-hover"}`}
    >
      <View class="shrink-0">
        <Icon name={props.icon} size={15} tone={props.active === true ? "accent" : "muted"} />
      </View>
      <View class="min-w-0 flex-1 overflow-hidden">
        <Text class="truncate text-2xs leading-tight text-faint">{props.label}</Text>
        <View class="min-w-0 flex-row items-center gap-1.5 overflow-hidden">
          <Text class="min-w-0 flex-1 truncate text-xs leading-tight font-semibold text-ink">{props.value}</Text>
          <If when={props.meta}>{(meta) => <Text class="shrink-0 text-2xs text-muted tabular-nums">{meta()}</Text>}</If>
        </View>
      </View>
      <View class="shrink-0">
        <Icon name="choose" size={12} tone="faint" />
      </View>
    </View>
  );
}

export function CodeTopBar(props: {
  readonly repos: readonly CodeRepoOption[];
  readonly activeRepo: CodeRepoOption | undefined;
  readonly gitFrame: HostGitPanelFrame | null;
  readonly nowMs: number;
  readonly onSelectPath: (path: string) => void;
}) {
  const repoOpen = signal(false);
  const worktreeOpen = signal(false);
  const branchOpen = signal(false);
  const repoQuery = signal("");
  const branchQuery = signal("");

  const filteredRepos = computed(() => {
    const q = repoQuery().trim().toLowerCase();
    if (!q) return props.repos;
    return props.repos.filter((r) => r.name.toLowerCase().includes(q) || r.path.toLowerCase().includes(q));
  });

  const worktrees = computed(() => props.gitFrame?.worktrees ?? []);
  const currentWorktree = computed<HostGitWorktree | undefined>(() => worktrees().find((w) => w.current) ?? worktrees()[0]);
  const filteredBranches = computed(() => filterBranches(props.gitFrame?.branches, branchQuery()));

  const ahead = () => props.gitFrame?.ahead ?? 0;
  const behind = () => props.gitFrame?.behind ?? 0;
  const busy = () => props.gitFrame?.busy === true;
  const hasRepo = () => props.gitFrame?.repo === true || props.activeRepo !== undefined;

  const syncSubtitle = computed(() => {
    const ts = props.gitFrame?.lastFetchedAt;
    if (ts === undefined || ts <= 0) return t("web.code.slot.neverFetched");
    return t("web.code.slot.fetchedAgo", { time: formatRelativeTime(ts, props.nowMs) });
  });

  return (
    <View testID="code-top-bar" class="h-12 shrink-0 flex-row items-stretch border-b border-line bg-elevated">
      {/* Slot 1: Current Repository */}
      <View class="w-52 shrink-0">
        <Popover
          layer="code-repo-menu"
          triggerTestId="code-slot-repo"
          open={repoOpen()}
          onOpenChange={({ open }) => {
            repoOpen.set(open);
            if (!open) repoQuery.set("");
          }}
          placement="bottom"
          trigger={
            <SlotTrigger
              testId="code-slot-repo"
              icon="repos"
              label={t("web.code.slot.repo")}
              value={props.activeRepo?.name ?? t("web.code.slot.noRepo")}
              active={repoOpen()}
            />
          }
        >
          <View testID="code-repo-popover" class="w-72 overflow-hidden rounded-lg border border-line bg-elevated shadow-md">
            <View class="border-b border-line p-2">
              <Input
                value={repoQuery()}
                onChange={({ value }) => repoQuery.set(value)}
                placeholder={t("web.code.slot.filterRepos")}
                class="h-7 rounded-md border border-line bg-elevated px-2 text-xs text-ink placeholder:text-faint"
              />
            </View>
            <Scroll class="max-h-64" contentClass="p-1 gap-0.5">
              <Each of={filteredRepos()} key={(r) => r.id}>
                {(repo) => {
                  const isCurrent = () => normPath(repo().path) === normPath(props.activeRepo?.path);
                  return (
                    <View
                      role="button"
                      testID={`code-repo-item-${repo().name}`}
                      onPress={() => {
                        repoOpen.set(false);
                        props.onSelectPath(repo().path);
                      }}
                      class={`flex-row items-center gap-2 rounded-md px-2.5 py-1.5 ${isCurrent() ? "bg-hover" : "hover:bg-hover"}`}
                    >
                      <Icon name="repos" size={14} tone={isCurrent() ? "accent" : "muted"} />
                      <View class="min-w-0 flex-1">
                        <Text class="truncate text-xs font-medium text-ink">{repo().name}</Text>
                        <Text class="truncate text-2xs text-faint">{repo().path}</Text>
                      </View>
                      <If when={isCurrent()}>
                        <Icon name="check" size={13} tone="accent" />
                      </If>
                    </View>
                  );
                }}
              </Each>
            </Scroll>
          </View>
        </Popover>
      </View>

      {/* Slot 2: Current Worktree */}
      <View class="w-56 shrink-0">
        <Popover
          layer="code-worktree-menu"
          triggerTestId="code-slot-worktree"
          open={hasRepo() && worktreeOpen()}
          onOpenChange={({ open }) => {
            if (open && !hasRepo()) return;
            worktreeOpen.set(open);
          }}
          placement="bottom"
          trigger={
            <SlotTrigger
              testId="code-slot-worktree"
              icon="folder"
              label={t("web.code.slot.worktree")}
              value={currentWorktreeLabel(currentWorktree(), props.activeRepo?.name ?? t("web.code.slot.mainWorktree"))}
              meta={worktrees().length > 1 ? String(worktrees().length) : undefined}
              active={worktreeOpen()}
              disabled={!hasRepo()}
            />
          }
        >
          <View testID="code-worktree-popover" class="w-80 overflow-hidden rounded-lg border border-line bg-elevated shadow-md">
            <Scroll class="max-h-72" contentClass="p-1 gap-0.5">
              <If
                when={worktrees().length > 0}
                else={
                  <View class="px-3 py-4">
                    <Text class="text-xs text-muted">{t("web.code.slot.noWorktrees")}</Text>
                  </View>
                }
              >
                <Each of={worktrees()} key={(w) => w.path}>
                  {(wt) => {
                    const label = () => currentWorktreeLabel(wt(), wt().path);
                    return (
                      <View
                        role="button"
                        testID={`code-worktree-item-${wt().branch ?? wt().path}`}
                        onPress={() => {
                          worktreeOpen.set(false);
                          props.onSelectPath(wt().path);
                        }}
                        class={`gap-0.5 rounded-md px-2.5 py-2 ${wt().current ? "bg-hover" : "hover:bg-hover"}`}
                      >
                        <View class="flex-row items-center gap-2">
                          <Icon name={wt().main ? "repos" : "branch"} size={13} tone={wt().current ? "accent" : "muted"} />
                          <Text class="min-w-0 flex-1 truncate text-xs font-medium text-ink">{label()}</Text>
                          <If when={wt().changed > 0}>
                            <View class="rounded bg-warn-soft px-1.5 py-0.5">
                              <Text class="text-2xs font-medium text-warn-ink tabular-nums">{`${wt().changed}`}</Text>
                            </View>
                          </If>
                          <If when={wt().ahead > 0 || wt().behind > 0}>
                            <View class="flex-row items-center gap-1">
                              <View class="flex-row items-center gap-0.5">
                                <Icon name="moveUp" size={10} tone="muted" />
                                <Text class="text-2xs text-muted tabular-nums">{String(wt().ahead)}</Text>
                              </View>
                              <View class="flex-row items-center gap-0.5">
                                <Icon name="moveDown" size={10} tone="muted" />
                                <Text class="text-2xs text-muted tabular-nums">{String(wt().behind)}</Text>
                              </View>
                            </View>
                          </If>
                          <If when={wt().current}>
                            <Icon name="check" size={13} tone="accent" />
                          </If>
                        </View>
                        <If when={wt().sessionBadge}>{(badge) => <Text class="truncate pl-5 text-2xs text-accent">{badge()}</Text>}</If>
                        <Text class="truncate pl-5 text-2xs text-faint">{wt().path}</Text>
                      </View>
                    );
                  }}
                </Each>
              </If>
            </Scroll>
          </View>
        </Popover>
      </View>

      {/* Slot 3: Current Branch */}
      <View class="w-52 shrink-0">
        <Popover
          layer="code-branch-menu"
          triggerTestId="code-slot-branch"
          open={hasRepo() && branchOpen()}
          onOpenChange={({ open }) => {
            if (open && !hasRepo()) return;
            branchOpen.set(open);
            if (!open) branchQuery.set("");
          }}
          placement="bottom"
          trigger={
            <SlotTrigger
              testId="code-slot-branch"
              icon="branch"
              label={t("web.code.slot.branch")}
              value={props.gitFrame?.branch ?? (props.gitFrame?.head ? t("web.code.slot.detachedHead") : "—")}
              active={branchOpen()}
              disabled={!hasRepo()}
            />
          }
        >
          <View testID="code-branch-popover" class="w-72 overflow-hidden rounded-lg border border-line bg-elevated shadow-md">
            <View class="border-b border-line p-2">
              <Input
                value={branchQuery()}
                onChange={({ value }) => branchQuery.set(value)}
                placeholder={t("web.code.slot.filterBranches")}
                class="h-7 rounded-md border border-line bg-elevated px-2 text-xs text-ink placeholder:text-faint"
              />
            </View>
            <Scroll class="max-h-64" contentClass="p-1 gap-0.5">
              <If
                when={filteredBranches().length > 0}
                else={
                  <View class="px-3 py-4">
                    <Text class="text-xs text-muted">{t("web.code.slot.noBranches")}</Text>
                  </View>
                }
              >
                <Each of={filteredBranches()} key={(b) => b.name}>
                  {(b) => (
                    <View
                      role="button"
                      testID={`code-branch-item-${b().name}`}
                      onPress={() => {
                        branchOpen.set(false);
                        if (!b().head) act({ type: "checkout", branch: b().name });
                      }}
                      class={`flex-row items-center gap-2 rounded-md px-2.5 py-1.5 ${b().head ? "bg-hover" : "hover:bg-hover"}`}
                    >
                      <Icon name="branch" size={13} tone={b().head ? "accent" : "muted"} />
                      <View class="min-w-0 flex-1">
                        <Text class="truncate text-xs font-medium text-ink">{b().name}</Text>
                        <If when={b().upstream}>{(up) => <Text class="truncate text-2xs text-faint">{up()}</Text>}</If>
                      </View>
                      <If when={b().head}>
                        <Icon name="check" size={13} tone="accent" />
                      </If>
                    </View>
                  )}
                </Each>
              </If>
            </Scroll>
          </View>
        </Popover>
      </View>

      {/* Slot 4: Fetch / Pull Sync Action Bar */}
      <View testID="code-slot-sync" class="min-w-0 flex-1 flex-row items-center justify-between gap-2 px-3">
        <View class="min-w-0 flex-row items-center gap-2.5">
          <View class="min-w-0">
            <View class="flex-row items-center gap-2">
              <Text class="text-2xs leading-tight text-faint">{t("web.code.slot.sync")}</Text>
              <If when={ahead() > 0 || behind() > 0}>
                <View testID="code-sync-counts" class="flex-row items-center gap-1.5">
                  <View class="flex-row items-center gap-0.5">
                    <Icon name="moveUp" size={10} tone="muted" />
                    <Text class="text-2xs font-medium text-ink tabular-nums">{String(ahead())}</Text>
                  </View>
                  <View class="flex-row items-center gap-0.5">
                    <Icon name="moveDown" size={10} tone="muted" />
                    <Text class="text-2xs font-medium text-ink tabular-nums">{String(behind())}</Text>
                  </View>
                </View>
              </If>
            </View>
            <Text class="truncate text-xs leading-tight text-muted">{syncSubtitle()}</Text>
          </View>
        </View>
        <View class="shrink-0 flex-row items-center gap-1.5">
          <Button tone="quiet" size="compact" icon="refresh" testID="code-fetch-btn" disabled={!hasRepo() || busy()} onPress={() => act({ type: "fetch_git" })}>
            {busy() ? t("web.code.slot.fetching") : t("web.code.slot.fetch")}
          </Button>
          <If when={behind() > 0}>
            <Button
              tone="primary"
              size="compact"
              icon="download"
              testID="code-pull-btn"
              disabled={!hasRepo() || busy()}
              onPress={() => act({ type: "pull_git" })}
            >
              {busy() ? t("web.code.slot.pulling") : `${t("web.code.slot.pull")} (${behind()})`}
            </Button>
          </If>
        </View>
      </View>
    </View>
  );
}
