import { cleanup, Clipboard, computed, effect, keymap, signal, Text, untracked, View, windowSize } from "nsh";

import { t } from "@vibevalley/i18n";
import type { HostCodeViewportKind, HostGitCommit, HostGitFileRow, HostPaletteFileMatch } from "@vibevalley/protocol";

import { Button } from "../../design/Button";
import { useModalOverlay } from "../../design/Dialog";
import { Icon } from "../../design/Icon";
import { IconButton } from "../../design/IconButton";
import { Popover } from "../../design/Popover";
import { usePaneWidth } from "../../design/Splitter";
import { toast } from "../../design/toasts";
import { api } from "../../infra/api";
import { useNow } from "../../infra/base/dom";
import { act, frame } from "../../infra/bridge";
import { useBoardSlice, useSessionsSlice } from "../../infra/frame";
import { readHostParams } from "../../infra/hostParams";
import { ready, useRepos } from "../../infra/query";
import { useLocation } from "../../infra/router";
import { useVdpNode } from "../../infra/vdpProbe";
import { CodeLeftPane } from "./CodeLeftPane";
import { CodeTopBar, type WorktreeMeta } from "./CodeTopBar";
import {
  type ChangeStatusFilter,
  type CodeChangeItem,
  type CodeTab,
  type DiffDisplayMode,
  filterCommits,
  flattenChanges,
  mergeRepoOptions,
  normPath,
} from "./model";

const TOP_BAR_HEIGHT = 48;
const VIEWER_HEADER_HEIGHT = 40;

export function CodePage(_props: { readonly rest: string }) {
  useVdpNode({ testId: "code-page", role: "region" });

  const now = useNow(30_000);
  const leftWidth = usePaneWidth("code.left", 288, 240, 420);
  const railFrame = frame("rail");
  const gitFrame = frame("git");
  const filesFrame = frame("files");
  const reposQuery = useRepos();
  const board = useBoardSlice();
  const sessionsSlice = useSessionsSlice();

  const tab = signal<CodeTab>("changes");
  const changesQuery = signal("");
  const statusFilter = signal<ChangeStatusFilter>("all");
  const historyQuery = signal("");
  const filesQuery = signal("");

  const selectedChangeId = signal<string | null>(null);
  const selectedCommitId = signal<string | null>(null);
  const selectedCommitFile = signal<string | null>(null);
  const selectedFilePath = signal<string | null>(null);

  const commitFiles = signal<HostGitFileRow[]>([]);
  const commitFilesLoading = signal(false);
  const fileMatches = signal<HostPaletteFileMatch[] | null>(null);
  const fileSearchLoading = signal(false);

  const diffMode = signal<DiffDisplayMode>("unified");
  const ignoreWhitespace = signal(false);
  const wordWrap = signal(false);
  const viewAsSource = signal(false);
  const optionsOpen = signal(false);

  useModalOverlay(optionsOpen);

  const repoOptions = computed(() => mergeRepoOptions(railFrame()?.projects ?? [], ready(reposQuery, [])));
  const activeRepo = computed(() => repoOptions().find((r) => r.active) ?? repoOptions()[0]);

  const changeItems = computed(() => flattenChanges(gitFrame(), changesQuery(), statusFilter()));
  const filteredCommits = computed(() => filterCommits(gitFrame()?.log, historyQuery()));

  const selectedChange = computed<CodeChangeItem | null>(() => {
    const id = selectedChangeId();
    if (!id) return null;
    return changeItems().find((c) => c.id === id) ?? null;
  });

  const selectedCommit = computed<HostGitCommit | null>(() => {
    const id = selectedCommitId();
    if (!id) return null;
    return filteredCommits().find((c) => c.id === id) ?? null;
  });

  // Auto-select first changed file when changes arrive and nothing is focused yet.
  effect(() => {
    if (tab() !== "changes") return;
    const items = changeItems();
    const cur = untracked(selectedChangeId);
    if (items.length > 0 && (!cur || !items.some((i) => i.id === cur))) {
      selectedChangeId.set(items[0].id);
      viewAsSource.set(false);
    }
  });

  // Load commit changed files on demand when a commit is selected.
  let commitReqSeq = 0;
  effect(() => {
    const sha = selectedCommitId();
    if (!sha) {
      commitFiles.set([]);
      commitFilesLoading.set(false);
      return;
    }
    const seq = ++commitReqSeq;
    commitFilesLoading.set(true);
    api.host
      .codeCommitFiles({ commitId: sha })
      .then((rows) => {
        if (seq !== commitReqSeq) return;
        commitFiles.set(rows);
        commitFilesLoading.set(false);
      })
      .catch(() => {
        if (seq !== commitReqSeq) return;
        commitFiles.set([]);
        commitFilesLoading.set(false);
      });
  });

  // Fuzzy file search via native Rust FileIndex when query is non-empty.
  let searchReqSeq = 0;
  effect(() => {
    const q = filesQuery().trim();
    if (!q) {
      fileMatches.set(null);
      fileSearchLoading.set(false);
      return;
    }
    const seq = ++searchReqSeq;
    fileSearchLoading.set(true);
    api.host
      .codeSearchFiles({ query: q })
      .then((hits) => {
        if (seq !== searchReqSeq) return;
        fileMatches.set(hits);
        fileSearchLoading.set(false);
      })
      .catch(() => {
        if (seq !== searchReqSeq) return;
        fileMatches.set(null);
        fileSearchLoading.set(false);
      });
  });

  const worktreeMetaMap = computed(() => {
    const map = new Map<string, WorktreeMeta>();
    const issues = board()?.issues ?? [];
    const issuesById = new Map(issues.map((i) => [i.id, i]));
    const sessions = (sessionsSlice()?.sessions ?? []).toSorted((a, b) => Number(a.phase._tag === "closed") - Number(b.phase._tag === "closed"));
    for (const session of sessions) {
      const target = normPath(session.cwd);
      if (!target || map.has(target)) continue;
      const issue = session.issue ? issuesById.get(session.issue) : undefined;
      const running = session.phase._tag === "working";
      const parts = [session.name, issue ? `#${issue.number} ${issue.title}` : undefined].filter(Boolean);
      map.set(target, { badge: parts.join(" · ") || null, running });
    }
    return map;
  });
  const worktreeMeta = (path: string): WorktreeMeta => worktreeMetaMap().get(normPath(path)) ?? { badge: null, running: false };

  const focusedViewport = computed<{
    readonly kind: HostCodeViewportKind;
    readonly path: string | null;
    readonly staged: boolean;
    readonly commitId: string | null;
    readonly badge?: { code: string; tone: string };
  }>(() => {
    const currentTab = tab();
    if (currentTab === "changes") {
      const ch = selectedChange();
      if (!ch) return { kind: "empty", path: null, staged: false, commitId: null };
      if (viewAsSource()) {
        return { kind: "file", path: ch.path, staged: false, commitId: null, badge: { code: ch.code, tone: ch.tone } };
      }
      return { kind: "diff", path: ch.path, staged: ch.staged, commitId: null, badge: { code: ch.code, tone: ch.tone } };
    }
    if (currentTab === "history") {
      const c = selectedCommit();
      if (!c) return { kind: "empty", path: null, staged: false, commitId: null };
      const cf = selectedCommitFile();
      if (cf && viewAsSource()) {
        return { kind: "file", path: cf, staged: false, commitId: null };
      }
      return { kind: "diff", path: cf, staged: false, commitId: c.id };
    }
    const fp = selectedFilePath();
    if (!fp) return { kind: "empty", path: null, staged: false, commitId: null };
    return { kind: "file", path: fp, staged: false, commitId: null };
  });

  const isGlobalShell = () => readHostParams().globalShell;
  const location = useLocation();
  const onCodeRoute = computed(() => location().pathname === "/code" || location().pathname.startsWith("/code/"));
  const railWidth = computed(() => (windowSize().width < 640 ? 56 : 76));

  // Sync native GPUI DiffView / FileViewer viewport bounds and target to Rust Shell.
  effect(() => {
    const vp = focusedViewport();
    const visible = onCodeRoute() && vp.kind !== "empty";
    const left = railWidth() + leftWidth();
    const top = TOP_BAR_HEIGHT + VIEWER_HEADER_HEIGHT;
    act({
      type: "code_viewport",
      active: visible,
      left,
      top,
      kind: visible ? vp.kind : "empty",
      path: vp.path ?? undefined,
      staged: vp.staged,
      commit_id: vp.commitId ?? undefined,
      mode: diffMode(),
      ignore_whitespace: ignoreWhitespace(),
      word_wrap: wordWrap(),
    });
  });

  cleanup(() => {
    act({
      type: "code_viewport",
      active: false,
      left: 0,
      top: 0,
      kind: "empty",
    });
  });

  // Keyboard navigation: Up/Down step changed files, S toggles Split/Unified, Cmd+P jumps to Files search.
  const stepChange = (delta: number) => {
    if (tab() !== "changes") return false;
    const items = changeItems();
    if (items.length === 0) return false;
    const idx = items.findIndex((i) => i.id === selectedChangeId());
    const nextIdx = idx < 0 ? 0 : Math.max(0, Math.min(items.length - 1, idx + delta));
    selectedChangeId.set(items[nextIdx].id);
    viewAsSource.set(false);
    return true;
  };

  keymap.bind(
    {
      down: () => stepChange(1),
      up: () => stepChange(-1),
      s: () => {
        if (focusedViewport().kind !== "diff") return false;
        diffMode.set(diffMode() === "unified" ? "split" : "unified");
        return true;
      },
      "cmd+p": () => {
        tab.set("files");
        return true;
      },
    },
    { passThrough: true },
  );

  const handleSelectPath = (path: string) => {
    selectedChangeId.set(null);
    selectedCommitId.set(null);
    selectedCommitFile.set(null);
    selectedFilePath.set(null);
    viewAsSource.set(false);
    act({ type: "code_select_path", path });
  };

  const hasRepo = computed(() => gitFrame()?.repo === true || activeRepo() !== undefined);
  const canToggleSource = computed(() => {
    const vp = focusedViewport();
    return Boolean(vp.path) && (tab() === "changes" || (tab() === "history" && Boolean(selectedCommitFile())));
  });

  return (
    <View testID="code-page" class="h-full min-h-0 flex-1 bg-page">
      {/* Zone 1: 4-slot GitHub-Desktop-style top bar */}
      <CodeTopBar
        repos={repoOptions()}
        activeRepo={activeRepo()}
        gitFrame={gitFrame()}
        worktreeMeta={worktreeMeta}
        nowMs={now()}
        onSelectPath={handleSelectPath}
      />

      {/* Zone 2 & 3: Left Pane + Right Native Code Viewport */}
      <View class="min-h-0 flex-1 flex-row">
        <CodeLeftPane
          width={leftWidth()}
          tab={tab()}
          onTabChange={(next) => tab.set(next)}
          gitFrame={gitFrame()}
          filesFrame={filesFrame()}
          changeItems={changeItems()}
          changesQuery={changesQuery()}
          onChangesQueryChange={(q) => changesQuery.set(q)}
          statusFilter={statusFilter()}
          onStatusFilterChange={(f) => statusFilter.set(f)}
          selectedChangeId={selectedChangeId()}
          onSelectChange={(item) => {
            selectedChangeId.set(item.id);
            viewAsSource.set(false);
          }}
          commits={filteredCommits()}
          historyQuery={historyQuery()}
          onHistoryQueryChange={(q) => historyQuery.set(q)}
          selectedCommitId={selectedCommitId()}
          onSelectCommit={(commit) => {
            selectedCommitId.set(commit.id);
            selectedCommitFile.set(null);
            viewAsSource.set(false);
          }}
          commitFiles={commitFiles()}
          commitFilesLoading={commitFilesLoading()}
          selectedCommitFile={selectedCommitFile()}
          onSelectCommitFile={(path) => {
            selectedCommitFile.set(path);
            viewAsSource.set(false);
          }}
          filesQuery={filesQuery()}
          onFilesQueryChange={(q) => filesQuery.set(q)}
          fileMatches={fileMatches()}
          fileSearchLoading={fileSearchLoading()}
          selectedFilePath={selectedFilePath()}
          onSelectFile={(path) => selectedFilePath.set(path)}
          nowMs={now()}
        />

        {/* Zone 3: Right Pane */}
        <View testID="code-right-pane" class="min-h-0 min-w-0 flex-1">
          {/* Sticky file header bar (40px) */}
          <View testID="code-viewer-header" class="h-10 shrink-0 flex-row items-center justify-between gap-2 border-b border-line bg-elevated px-3">
            <View class="min-w-0 flex-1 flex-row items-center gap-2">
              <Icon name={focusedViewport().kind === "file" ? "file" : "diff"} size={14} tone="muted" />
              <If
                when={focusedViewport().path}
                else={
                  <If when={focusedViewport().commitId} else={<Text class="truncate text-xs text-faint">{t("web.code.viewer.emptyTitle")}</Text>}>
                    {(sha) => (
                      <Text testID="code-focused-path" class="truncate font-mono text-xs font-medium text-ink">
                        {sha().slice(0, 10)}
                      </Text>
                    )}
                  </If>
                }
              >
                {(p) => (
                  <View
                    role="button"
                    testID="code-focused-path"
                    onPress={() => {
                      void Clipboard.writeText(p());
                      toast(t("web.code.viewer.copiedPath"));
                    }}
                    class="min-w-0 cursor-pointer flex-row items-center gap-1.5 rounded px-1 py-0.5 hover:bg-hover"
                  >
                    <Text class="min-w-0 truncate font-mono text-xs font-medium text-ink">{p()}</Text>
                    <Icon name="copy" size={11} tone="faint" />
                  </View>
                )}
              </If>
            </View>

            <View class="shrink-0 flex-row items-center gap-1.5">
              <If when={focusedViewport().kind === "diff"}>
                <View class="flex-row items-center rounded-md border border-line bg-side p-0.5">
                  <View
                    role="button"
                    testID="code-mode-unified"
                    onPress={() => diffMode.set("unified")}
                    class={`cursor-pointer rounded px-2 py-0.5 ${diffMode() === "unified" ? "bg-elevated" : "hover:bg-hover"}`}
                  >
                    <Text class={`text-2xs font-medium ${diffMode() === "unified" ? "text-ink" : "text-muted"}`}>{t("web.code.viewer.unified")}</Text>
                  </View>
                  <View
                    role="button"
                    testID="code-mode-split"
                    onPress={() => diffMode.set("split")}
                    class={`cursor-pointer rounded px-2 py-0.5 ${diffMode() === "split" ? "bg-elevated" : "hover:bg-hover"}`}
                  >
                    <Text class={`text-2xs font-medium ${diffMode() === "split" ? "text-ink" : "text-muted"}`}>{t("web.code.viewer.split")}</Text>
                  </View>
                </View>

                <Popover
                  layer="code-view-options"
                  triggerTestId="code-options-btn"
                  open={optionsOpen()}
                  onOpenChange={({ open }) => optionsOpen.set(open)}
                  placement="bottom"
                  trigger={
                    <IconButton
                      testid="code-options-btn"
                      icon="settings"
                      label={t("web.code.viewer.viewOptions")}
                      size={14}
                      onClick={() => optionsOpen.set(!optionsOpen())}
                    />
                  }
                >
                  <View testID="code-options-popover" class="w-52 gap-1 rounded-lg border border-line bg-elevated p-1.5 shadow-md">
                    <View
                      role="button"
                      testID="code-opt-ignore-ws"
                      onPress={() => ignoreWhitespace.set(!ignoreWhitespace())}
                      class="cursor-pointer flex-row items-center justify-between rounded-md px-2 py-1.5 hover:bg-hover"
                    >
                      <Text class="text-xs text-ink">{t("web.code.viewer.ignoreWhitespace")}</Text>
                      <If when={ignoreWhitespace()}>
                        <Icon name="check" size={13} tone="accent" />
                      </If>
                    </View>
                    <View
                      role="button"
                      testID="code-opt-word-wrap"
                      onPress={() => wordWrap.set(!wordWrap())}
                      class="cursor-pointer flex-row items-center justify-between rounded-md px-2 py-1.5 hover:bg-hover"
                    >
                      <Text class="text-xs text-ink">{t("web.code.viewer.wordWrap")}</Text>
                      <If when={wordWrap()}>
                        <Icon name="check" size={13} tone="accent" />
                      </If>
                    </View>
                  </View>
                </Popover>
              </If>

              <If when={canToggleSource()}>
                <Button
                  tone="quiet"
                  size="compact"
                  icon={viewAsSource() ? "diff" : "file"}
                  testID="code-toggle-source-btn"
                  onPress={() => viewAsSource.set(!viewAsSource())}
                >
                  {viewAsSource() ? t("web.code.viewer.viewDiff") : t("web.code.viewer.viewSource")}
                </Button>
              </If>
            </View>
          </View>

          {/* Right Pane Viewport Body */}
          <If
            when={focusedViewport().kind !== "empty"}
            else={
              <View testID="code-viewer-empty" class="flex-1 items-center justify-center gap-2 bg-page p-8">
                <Icon name={hasRepo() ? "diff" : "repos"} size={28} tone="muted" />
                <Text class="text-sm font-semibold text-ink">{hasRepo() ? t("web.code.viewer.emptyTitle") : t("web.code.viewer.noRepoTitle")}</Text>
                <Text class="max-w-sm text-center text-xs text-muted">{hasRepo() ? t("web.code.viewer.emptyHint") : t("web.code.viewer.noRepoHint")}</Text>
              </View>
            }
          >
            <If when={!isGlobalShell()} else={<View testID="code-native-slot" class="flex-1 bg-transparent" />}>
              {/* Web / test preview surface when native GPUI shell is not mounted */}
              <View testID="code-viewer-preview" class="flex-1 items-center justify-center gap-2 bg-page p-8">
                <Icon name={focusedViewport().kind === "file" ? "file" : "diff"} size={24} tone="accent" />
                <Text class="font-mono text-xs font-medium text-ink">
                  {focusedViewport().kind === "file"
                    ? t("web.code.viewer.nativeFileHint", { path: focusedViewport().path ?? "" })
                    : focusedViewport().path
                      ? t("web.code.viewer.nativeDiffHint", { path: focusedViewport().path ?? "" })
                      : t("web.code.viewer.nativeCommitHint", { sha: (focusedViewport().commitId ?? "").slice(0, 10) })}
                </Text>
              </View>
            </If>
          </If>
        </View>
      </View>
    </View>
  );
}
