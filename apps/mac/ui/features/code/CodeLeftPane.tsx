import { computed, List, Scroll, Text, View } from "nsh";
import { Input, Tree } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { HostFileTreeFrame, HostGitCommit, HostGitFileRow, HostGitPanelFrame, HostPaletteFileMatch, HostTreeItem } from "@vibevalley/protocol";

import { Icon } from "../../design/Icon";
import { Splitter } from "../../design/Splitter";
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

function flattenTreeMatches(items: readonly HostTreeItem[], query: string, out: HostPaletteFileMatch[] = []): HostPaletteFileMatch[] {
  const q = query.trim().toLowerCase();
  for (const item of items) {
    if (item.disabled === true) continue;
    if (item.children) {
      flattenTreeMatches(item.children, query, out);
    } else if (!q || item.id.toLowerCase().includes(q) || item.label.toLowerCase().includes(q)) {
      const { dir, name } = splitFilePath(item.id);
      out.push({ id: item.id, label: name || item.label, detail: dir, indices: [] });
      if (out.length >= 100) break;
    }
  }
  return out;
}

export function CodeLeftPane(props: {
  readonly width: number;
  readonly tab: CodeTab;
  readonly onTabChange: (tab: CodeTab) => void;
  readonly gitFrame: HostGitPanelFrame | null;
  readonly filesFrame: HostFileTreeFrame | null;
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
  readonly filesQuery: string;
  readonly onFilesQueryChange: (q: string) => void;
  readonly fileMatches: readonly HostPaletteFileMatch[] | null;
  readonly fileSearchLoading: boolean;
  readonly selectedFilePath: string | null;
  readonly onSelectFile: (path: string) => void;
  readonly nowMs: number;
}) {
  const totalChanges = computed(() => totalChangedCount(props.gitFrame));
  const fallbackFileMatches = computed(() => {
    const q = props.filesQuery.trim();
    if (!q) return [];
    if (props.fileMatches !== null) return props.fileMatches;
    return flattenTreeMatches(props.filesFrame?.items ?? [], q);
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
        {tabButton("files", t("web.code.tab.files"))}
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
          <View class="shrink-0 flex-row items-center justify-between border-b border-line px-3 py-1.5">
            <Text testID="code-changes-summary" class="text-2xs font-medium text-muted tabular-nums">
              {props.changeItems.length === 1 ? t("web.code.list.changedFileSingle") : t("web.code.list.changedFiles", { n: props.changeItems.length })}
            </Text>
            <If when={props.gitFrame?.added !== undefined || props.gitFrame?.removed !== undefined}>
              <View class="flex-row items-center gap-1.5">
                <Text class="font-mono text-2xs font-medium text-ok-ink tabular-nums">{`+${props.gitFrame?.added ?? 0}`}</Text>
                <Text class="font-mono text-2xs font-medium text-berry tabular-nums">{`−${props.gitFrame?.removed ?? 0}`}</Text>
              </View>
            </If>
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
                    role="button"
                    testID={`code-change-${item().path}`}
                    onPress={() => props.onSelectChange(item())}
                    class={`cursor-pointer flex-row items-center gap-2 border-l-2 px-2.5 py-1.5 ${
                      selected() ? "border-accent bg-hover" : "border-transparent hover:bg-hover"
                    }`}
                  >
                    <View class="min-w-0 flex-1">
                      <View class="flex-row items-center gap-1.5">
                        <Text class={`min-w-0 truncate text-xs ${selected() ? "font-semibold text-ink" : "font-medium text-ink"}`}>{item().name}</Text>
                        <If when={item().staged}>
                          <View class="h-1.5 w-1.5 shrink-0 rounded-full bg-ok-ink" />
                        </If>
                      </View>
                      <If when={item().dir}>
                        <Text class="truncate text-2xs text-faint">{item().dir}</Text>
                      </If>
                    </View>
                    <StatusBadge code={item().code} tone={item().tone} />
                  </View>
                );
              }}
            </List>
          </If>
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
                                      <Text class={`truncate text-2xs ${fileSelected() ? "font-semibold text-ink" : "text-ink"}`}>{parts().name}</Text>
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

      {/* Files Tab */}
      <If when={props.tab === "files"}>
        <View class="min-h-0 flex-1">
          <View class="shrink-0 border-b border-line p-2">
            <Input
              testID="code-files-search"
              value={props.filesQuery}
              onChange={({ value }) => props.onFilesQueryChange(value)}
              placeholder={t("web.code.filter.filesPlaceholder")}
              class="h-7.5 rounded-md border border-line bg-elevated px-2.5 text-xs text-ink placeholder:text-faint focus:border-focus"
            />
          </View>
          <If
            when={props.filesQuery.trim().length > 0}
            else={
              <If
                when={(props.filesFrame?.items.length ?? 0) > 0}
                else={
                  <View testID="code-files-empty" class="flex-1 items-center justify-center gap-1.5 p-6">
                    <Icon name="folder" size={20} tone="muted" />
                    <Text class="text-xs text-muted">{t("web.code.list.noFiles")}</Text>
                  </View>
                }
              >
                <Scroll class="min-h-0 flex-1" contentClass="py-1">
                  <Tree
                    items={props.filesFrame?.items ?? []}
                    expanded={props.filesFrame?.expanded ?? []}
                    selected={props.selectedFilePath ?? null}
                    onExpand={({ id }) => act({ type: "expand_dir", path: id })}
                    onCollapse={({ id }) => act({ type: "collapse_dir", path: id })}
                    onAction={({ id }) => {
                      if (!id.includes("\u0000")) props.onSelectFile(id);
                    }}
                    renderItem={(entry) => (
                      <View testID={`code-tree-${entry.id}`} class="flex-row items-center gap-1.5 rounded px-1.5 py-1 hover:bg-hover">
                        <Icon
                          name={entry.folder ? "folder" : "file"}
                          size={13}
                          tone={entry.folder ? "muted" : props.selectedFilePath === entry.id ? "accent" : "muted"}
                        />
                        <Text class={`min-w-0 flex-1 truncate text-xs ${props.selectedFilePath === entry.id ? "font-semibold text-ink" : "text-ink"}`}>
                          {entry.label}
                        </Text>
                      </View>
                    )}
                  />
                </Scroll>
              </If>
            }
          >
            <View class="min-h-0 flex-1">
              <View class="shrink-0 border-b border-line px-3 py-1">
                <Text class="text-2xs text-faint">
                  {props.fileSearchLoading ? t("web.code.list.searchingFiles") : t("web.code.list.searchResults", { n: fallbackFileMatches().length })}
                </Text>
              </View>
              <List viewport="parent" each={fallbackFileMatches()} keyExtractor={(m) => m.id} estimatedItemSize={40} contentClass="py-1">
                {(match) => {
                  const selected = () => props.selectedFilePath === match().id;
                  return (
                    <View
                      role="button"
                      testID={`code-search-file-${match().id}`}
                      onPress={() => props.onSelectFile(match().id)}
                      class={`cursor-pointer flex-row items-center gap-2 border-l-2 px-2.5 py-1.5 ${
                        selected() ? "border-accent bg-hover" : "border-transparent hover:bg-hover"
                      }`}
                    >
                      <Icon name="file" size={13} tone={selected() ? "accent" : "muted"} />
                      <View class="min-w-0 flex-1">
                        <Text class="truncate text-xs font-medium text-ink">{match().label}</Text>
                        <If when={match().detail}>
                          <Text class="truncate text-2xs text-faint">{match().detail}</Text>
                        </If>
                      </View>
                    </View>
                  );
                }}
              </List>
            </View>
          </If>
        </View>
      </If>

      <Splitter pane="code.left" side="right" width={props.width} min={240} max={420} label={t("web.code.title")} />
    </View>
  );
}
