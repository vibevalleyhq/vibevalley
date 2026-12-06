import { computed, effect, keymap, List, Scroll, signal, Text, untracked, View } from "nsh";
import { Input } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { HostGitCommit, HostGitFileRow, HostGitPanelFrame } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { ConfirmDialog } from "../../design/ConfirmButton";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { Splitter } from "../../design/Splitter";
import { toast } from "../../design/toasts";
import { act } from "../../infra/bridge";
import {
  changeBadgeToneClass,
  type ChangeStatusFilter,
  type CodeChangeItem,
  type CodeTab,
  formatRelativeTime,
  splitFilePath,
  totalChangedCount,
} from "./model";

const STATUS_FILTERS: readonly ChangeStatusFilter[] = ["all", "modified", "added", "deleted", "staged"];

function statusFilterLabel(f: ChangeStatusFilter): string {
  switch (f) {
    case "all":
      return t("web.code.filter.all");
    case "modified":
      return t("web.code.filter.modified");
    case "added":
      return t("web.code.filter.added");
    case "deleted":
      return t("web.code.filter.deleted");
    case "staged":
      return t("web.code.filter.staged");
  }
}

function StatusBadge(props: { readonly code: string; readonly tone: string }) {
  const cls = () => changeBadgeToneClass(props.tone);
  return (
    <View class={`h-4.5 min-w-4.5 shrink-0 items-center justify-center rounded px-1 ${cls().box}`}>
      <Text class={`font-mono text-2xs leading-none font-semibold ${cls().ink}`}>{props.code}</Text>
    </View>
  );
}

export function CodeLeftPane(props: {
  readonly width: number;
  readonly tab: CodeTab;
  readonly onTabChange: (tab: CodeTab) => void;
  readonly gitFrame: HostGitPanelFrame | null;
  readonly changeItems: readonly CodeChangeItem[];
  readonly changesQuery: string;
  readonly onChangesQueryChange: (q: string) => void;
  readonly statusFilter: ChangeStatusFilter;
  readonly onStatusFilterChange: (f: ChangeStatusFilter) => void;
  readonly selectedChangeId: string | null;
  readonly onSelectChange: (item: CodeChangeItem) => void;
  readonly commits: readonly HostGitCommit[];
  readonly historyQuery: string;
  readonly onHistoryQueryChange: (q: string) => void;
  readonly selectedCommitId: string | null;
  readonly onSelectCommit: (commit: HostGitCommit) => void;
  readonly commitFiles: readonly HostGitFileRow[];
  readonly commitFilesLoading: boolean;
  readonly selectedCommitFile: string | null;
  readonly onSelectCommitFile: (path: string) => void;
  readonly nowMs: number;
  readonly active?: boolean;
}) {
  const totalChanges = computed(() => totalChangedCount(props.gitFrame));
  const stagedPaths = computed(() => (props.gitFrame?.staged ?? []).map((r) => r.path));
  const unstagedPaths = computed(() => (props.gitFrame?.changes ?? []).map((r) => r.path));
  const pendingDiscardPath = signal<string | null>(null);
  const commitMessage = signal("");
  const commitFocused = signal(false);
  const committing = signal(false);
  let commitStartFrame: HostGitPanelFrame | null = null;

  const canCommit = computed(() => !committing() && stagedPaths().length > 0 && commitMessage().trim() !== "");

  const submitCommit = () => {
    const message = commitMessage().trim();
    if (!message || committing() || stagedPaths().length === 0) return;
    commitStartFrame = untracked(() => props.gitFrame);
    committing.set(true);
    act({ type: "commit", message });
  };

  effect(() => {
    const frameVal = props.gitFrame;
    if (!frameVal || frameVal === commitStartFrame) return;
    if (committing() && frameVal.busy !== true) {
      committing.set(false);
      commitStartFrame = null;
      if (!frameVal.error && (frameVal.staged?.length ?? 0) === 0) {
        commitMessage.set("");
        toast(t("web.shell.git.commitSuccess"));
      }
    }
  });

  effect(() => {
    if (props.active === false || !commitFocused() || !canCommit()) return;
    return keymap.bind("mod+enter", () => submitCommit(), { when: "always" });
  });

  const tabButton = (id: CodeTab, label: string, count?: number) => {
    const active = () => props.tab === id;
    return (
      <View
        role="tab"
        testID={`code-tab-${id}`}
        accessibilityState={{ selected: active() }}
        onPress={() => props.onTabChange(id)}
        class={`h-9 min-w-0 flex-1 cursor-pointer flex-row items-center justify-center gap-1.5 overflow-hidden border-b-2 px-2 ${
          active() ? "border-accent bg-elevated" : "border-transparent hover:bg-hover"
        }`}
      >
        <Text class={`truncate text-xs font-medium ${active() ? "text-ink" : "text-muted"}`}>{label}</Text>
        <If when={count !== undefined && count > 0}>
          <View class={`h-4 min-w-4 items-center justify-center rounded-full px-1 ${active() ? "bg-accent" : "bg-hover"}`}>
            <Text class={`text-2xs leading-none font-semibold tabular-nums ${active() ? "text-page" : "text-muted"}`}>
              {count! > 999 ? "999+" : String(count)}
            </Text>
          </View>
        </If>
      </View>
    );
  };

  return (
    <View testID="code-left-pane" class="relative h-full min-h-0 shrink-0 border-r border-line bg-side" style={{ width: props.width }}>
      {/* Tab bar */}
      <View role="tablist" class="shrink-0 flex-row border-b border-line bg-side">
        {tabButton("changes", t("web.code.tab.changes"), totalChanges())}
        {tabButton("history", t("web.code.tab.history"))}
      </View>

      {/* Changes Tab */}
      <If when={props.tab === "changes"}>
        <View class="min-h-0 flex-1">
          <View class="shrink-0 gap-1.5 border-b border-line p-2">
            <Input
              testID="code-filter-input"
              value={props.changesQuery}
              onChange={({ value }) => props.onChangesQueryChange(value)}
              placeholder={t("web.code.filter.changesPlaceholder")}
              class="h-7.5 rounded-md border border-line bg-elevated px-2.5 text-xs text-ink placeholder:text-faint focus:border-focus"
            />
            <Scroll horizontal class="shrink-0" contentClass="flex-row gap-1">
              <Each of={STATUS_FILTERS} key={(f) => f}>
                {(f) => {
                  const active = () => props.statusFilter === f();
                  return (
                    <View
                      role="button"
                      testID={`code-filter-${f()}`}
                      onPress={() => props.onStatusFilterChange(f())}
                      class={`cursor-pointer rounded-md px-2 py-0.5 ${active() ? "bg-hover" : "hover:bg-hover"}`}
                    >
                      <Text class={`text-2xs font-medium ${active() ? "text-ink" : "text-muted"}`}>{statusFilterLabel(f())}</Text>
                    </View>
                  );
                }}
              </Each>
            </Scroll>
          </View>
          <View class="shrink-0 flex-row items-center justify-between gap-2 border-b border-line px-3 py-1.5">
            <Text testID="code-changes-summary" class="min-w-0 truncate text-2xs font-medium text-muted tabular-nums">
              {props.changeItems.length === 1 ? t("web.code.list.changedFileSingle") : t("web.code.list.changedFiles", { n: props.changeItems.length })}
            </Text>
            <View class="shrink-0 flex-row items-center gap-1.5">
              <If when={props.gitFrame?.added !== undefined || props.gitFrame?.removed !== undefined}>
                <View class="flex-row items-center gap-1">
                  <Text class="font-mono text-2xs font-medium text-ok-ink tabular-nums">{`+${props.gitFrame?.added ?? 0}`}</Text>
                  <Text class="font-mono text-2xs font-medium text-berry tabular-nums">{`−${props.gitFrame?.removed ?? 0}`}</Text>
                </View>
              </If>
              <If when={unstagedPaths().length > 0}>
                <IconButton
                  testid="code-stage-all"
                  icon="add"
                  size={12}
                  label={t("web.shell.git.stageAll")}
                  onClick={() => act({ type: "stage", paths: unstagedPaths() })}
                />
              </If>
              <If when={stagedPaths().length > 0}>
                <IconButton
                  testid="code-unstage-all"
                  icon="minus"
                  size={12}
                  label={t("web.shell.git.unstageAll")}
                  onClick={() => act({ type: "unstage", paths: stagedPaths() })}
                />
              </If>
            </View>
          </View>
          <If
            when={props.changeItems.length > 0}
            else={
              <View testID="code-changes-empty" class="flex-1 items-center justify-center gap-1.5 p-6">
                <Icon name="check" size={20} tone="muted" />
                <Text class="text-xs font-medium text-ink">{totalChanges() > 0 ? t("web.code.list.noFilterMatches") : t("web.code.list.noChanges")}</Text>
                <If when={totalChanges() === 0}>
                  <Text class="text-center text-2xs text-muted">{t("web.code.list.noChangesHint")}</Text>
                </If>
              </View>
            }
          >
            <List viewport="parent" each={props.changeItems} keyExtractor={(item) => item.id} estimatedItemSize={40} contentClass="py-1">
              {(item) => {
                const selected = () => props.selectedChangeId === item().id;
                return (
                  <View
                    class={`group flex-row items-center gap-1.5 border-l-2 px-2.5 py-1.5 ${
                      selected() ? "border-accent bg-hover" : "border-transparent hover:bg-hover"
                    }`}
                  >
                    <View
                      role="button"
                      testID={`code-change-${item().path}`}
                      onPress={() => props.onSelectChange(item())}
                      class="min-w-0 flex-1 cursor-pointer"
                    >
                      <View class="flex-row items-center gap-1.5">
                        <Text class="min-w-0 truncate text-xs font-medium text-ink">{item().name}</Text>
                        <If when={item().staged}>
                          <View class="h-1.5 w-1.5 shrink-0 rounded-full bg-ok-ink" />
                        </If>
                      </View>
                      <If when={item().dir}>
                        <Text class="truncate text-2xs text-faint">{item().dir}</Text>
                      </If>
                    </View>
                    <View class="shrink-0 flex-row items-center gap-0.5">
                      <If
                        when={item().staged}
                        else={
                          <If when={item().section === "changes"}>
                            <IconButton
                              testid={`code-discard-${item().path}`}
                              icon="undo"
                              tone="danger"
                              size={12}
                              label={t("web.shell.git.discardPath", { path: item().path })}
                              onClick={() => pendingDiscardPath.set(item().path)}
                            />
                            <IconButton
                              testid={`code-stage-${item().path}`}
                              icon="add"
                              size={12}
                              label={t("web.shell.git.stagePath", { path: item().path })}
                              onClick={() => act({ type: "stage", paths: [item().path] })}
                            />
                          </If>
                        }
                      >
                        <IconButton
                          testid={`code-unstage-${item().path}`}
                          icon="minus"
                          size={12}
                          label={t("web.shell.git.unstagePath", { path: item().path })}
                          onClick={() => act({ type: "unstage", paths: [item().path] })}
                        />
                      </If>
                      <StatusBadge code={item().code} tone={item().tone} />
                    </View>
                  </View>
                );
              }}
            </List>
          </If>
          <If when={props.gitFrame?.repo === true}>
            <View testID="code-commit-box" class="shrink-0 gap-2 border-t border-line bg-elevated p-2.5">
              <If when={props.gitFrame?.error}>
                {(err) => (
                  <View class="rounded-md border border-berry/25 bg-bad-soft px-2 py-1">
                    <Text class="text-2xs text-berry">{err()}</Text>
                  </View>
                )}
              </If>
              <Input
                testID="code-commit-input"
                value={commitMessage()}
                onChange={({ value }) => commitMessage.set(value)}
                onFocus={() => commitFocused.set(true)}
                onBlur={() => commitFocused.set(false)}
                placeholder={t("web.shell.git.commitPlaceholder")}
                multiline
                class="min-h-14 rounded-md border border-line bg-page px-2 py-1.5 text-xs leading-normal text-ink placeholder:text-faint focus:border-focus"
              />
              <View class="flex-row items-center gap-1.5">
                <Button tone="primary" size="compact" testID="code-commit-btn" disabled={!canCommit()} class="flex-1" onPress={submitCommit}>
                  {committing()
                    ? t("web.shell.git.committing")
                    : stagedPaths().length > 0
                      ? t("web.shell.git.commitStaged", { count: stagedPaths().length })
                      : t("web.shell.git.noStaged")}
                </Button>
                <If when={stagedPaths().length === 0 && unstagedPaths().length > 0}>
                  <Button tone="plain" size="compact" icon="add" testID="code-commit-stage-all" onPress={() => act({ type: "stage", paths: unstagedPaths() })}>
                    {t("web.shell.git.stageAll")}
                  </Button>
                </If>
              </View>
            </View>
          </If>
          <ConfirmDialog
            open={pendingDiscardPath() !== null}
            onClose={() => pendingDiscardPath.set(null)}
            question={t("web.code.viewer.discardAsk", { path: pendingDiscardPath() ?? "" })}
            confirm={t("web.code.viewer.discard")}
            testid="code-discard-confirm"
            onConfirm={() => {
              const target = untracked(pendingDiscardPath);
              pendingDiscardPath.set(null);
              if (target) act({ type: "discard", paths: [target] });
            }}
          />
        </View>
      </If>

      {/* History Tab */}
      <If when={props.tab === "history"}>
        <View class="min-h-0 flex-1">
          <View class="shrink-0 border-b border-line p-2">
            <Input
              testID="code-history-filter"
              value={props.historyQuery}
              onChange={({ value }) => props.onHistoryQueryChange(value)}
              placeholder={t("web.code.filter.historyPlaceholder")}
              class="h-7.5 rounded-md border border-line bg-elevated px-2.5 text-xs text-ink placeholder:text-faint focus:border-focus"
            />
          </View>
          <If
            when={props.commits.length > 0}
            else={
              <View testID="code-history-empty" class="flex-1 items-center justify-center gap-1.5 p-6">
                <Icon name="clock" size={20} tone="muted" />
                <Text class="text-xs font-medium text-ink">
                  {props.historyQuery.trim() ? t("web.code.list.noCommitMatches") : t("web.code.list.noCommits")}
                </Text>
              </View>
            }
          >
            <Scroll class="min-h-0 flex-1" contentClass="py-1">
              <Each of={props.commits} key={(c) => c.id}>
                {(commit) => {
                  const selected = () => props.selectedCommitId === commit().id;
                  return (
                    <View class="border-b border-line">
                      <View
                        role="button"
                        testID={`code-commit-${commit().short}`}
                        onPress={() => props.onSelectCommit(commit())}
                        class={`cursor-pointer gap-1 border-l-2 px-3 py-2 ${selected() ? "border-accent bg-hover" : "border-transparent hover:bg-hover"}`}
                      >
                        <Text class="line-clamp-2 text-xs leading-snug font-medium text-ink">{commit().summary}</Text>
                        <View class="flex-row items-center justify-between gap-2">
                          <Text class="min-w-0 truncate text-2xs text-muted">{commit().author}</Text>
                          <View class="shrink-0 flex-row items-center gap-1.5">
                            <Text class="font-mono text-2xs text-faint">{commit().short}</Text>
                            <Text class="text-2xs text-faint tabular-nums">{formatRelativeTime(commit().time * 1000, props.nowMs)}</Text>
                          </View>
                        </View>
                      </View>
                      <If when={selected()}>
                        <View testID="code-commit-files" class="border-t border-line bg-elevated py-1">
                          <If
                            when={!props.commitFilesLoading}
                            else={
                              <View class="px-3 py-1.5">
                                <Text class="text-2xs text-faint">{t("web.code.list.loadingCommitFiles")}</Text>
                              </View>
                            }
                          >
                            <Each of={props.commitFiles} key={(f) => f.path}>
                              {(f) => {
                                const fileSelected = () => props.selectedCommitFile === f().path;
                                const parts = () => splitFilePath(f().path);
                                return (
                                  <View
                                    role="button"
                                    testID={`code-commit-file-${f().path}`}
                                    onPress={() => props.onSelectCommitFile(f().path)}
                                    class={`cursor-pointer flex-row items-center gap-2 py-1 pr-2.5 pl-5 ${fileSelected() ? "bg-hover" : "hover:bg-hover"}`}
                                  >
                                    <View class="min-w-0 flex-1">
                                      <Text class="truncate text-2xs text-ink">{parts().name}</Text>
                                      <If when={parts().dir}>
                                        <Text class="truncate text-2xs text-faint">{parts().dir}</Text>
                                      </If>
                                    </View>
                                    <StatusBadge code={f().code} tone={f().tone} />
                                  </View>
                                );
                              }}
                            </Each>
                          </If>
                        </View>
                      </If>
                    </View>
                  );
                }}
              </Each>
            </Scroll>
          </If>
        </View>
      </If>

      <Splitter pane="code.left" side="right" width={props.width} min={240} max={420} label={t("web.code.title")} />
    </View>
  );
}
