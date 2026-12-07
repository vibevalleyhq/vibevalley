import { computed, signal, Text, View } from "nsh";
import { Button } from "nsh/base";

import { t } from "@vibevalley/i18n";

import { Icon } from "../design/Icon";
import { motionClass } from "../design/motion";
import { act } from "../infra/bridge";
import { useFilesFrame, useGitFrame, useRailFrame } from "../infra/frame";
import { readChatPaneParams } from "../infra/hostParams";
import { useVdpNode } from "../infra/vdpProbe";
import { FileTree } from "./FileTree";
import { GitPanel, type GitTab } from "./GitPanel";

type FilesSection = "files" | "changes" | "branches" | "commits";

function normPath(path: string | undefined): string {
  if (!path) return "";
  return path.replace(/\/+$/u, "");
}

/**
 * Right-companion Project Files & Git Changes pane, fused from the standalone `/code` page and old Inspector.
 * Focuses directly on the active session's worktree; shows a compact worktree switcher ONLY when multiple
 * worktrees exist for this repository (zero selector noise when only a single tree exists).
 */
export function WorkspaceFilesPane() {
  const { cwd } = readChatPaneParams();
  const files = useFilesFrame();
  const git = useGitFrame();
  const rail = useRailFrame();
  const manualSection = signal<FilesSection | undefined>(undefined);
  const section = computed<FilesSection>(() => manualSection() ?? (rail()?.panel === "git" ? "changes" : "files"));

  useVdpNode({ testId: "workspace-files-pane", role: "region" });

  const sessionCwd = normPath(cwd);
  const activeProject = computed(() => (rail()?.projects ?? []).find((p) => p.active));
  const worktrees = computed(() => {
    const fromGit = git()?.worktrees ?? [];
    if (fromGit.length > 0) return fromGit;
    return activeProject()?.worktrees ?? [];
  });
  const hasMultipleWorktrees = computed(() => worktrees().length > 1);
  const selectedWorktree = signal<string | undefined>(undefined);
  const focusedWorktreePath = computed(() => {
    const picked = selectedWorktree();
    if (picked) return picked;
    const list = worktrees();
    if (list.length === 0) return sessionCwd;
    const match = list.find((w) => normPath(w.path) === sessionCwd || sessionCwd.startsWith(`${normPath(w.path)}/`));
    return normPath(match?.path ?? activeProject()?.path ?? list[0]?.path);
  });

  const conflictCount = computed(() => git()?.conflicts?.length ?? 0);
  const gitCount = computed(() => (git()?.staged?.length ?? 0) + (git()?.changes?.length ?? 0) + conflictCount());
  const gitTab = computed((): GitTab => {
    const s = section();
    if (s === "branches") return "branches";
    if (s === "commits") return "commits";
    return "changes";
  });

  const tabs: { id: FilesSection; label: string; badge?: () => number; danger?: () => boolean }[] = [
    { id: "files", label: t("web.shell.sidebar.files") },
    { id: "changes", label: t("web.shell.sidebar.gitChanges"), badge: gitCount, danger: () => conflictCount() > 0 },
    { id: "branches", label: t("web.shell.sidebar.gitBranches") },
    { id: "commits", label: t("web.shell.sidebar.gitCommits") },
  ];

  return (
    <View testID="workspace-files-pane" class="min-h-0 flex-1 bg-page">
      <View class="shrink-0 flex-row items-center justify-between gap-2 border-b border-line bg-side px-2.5 py-1.5">
        <View role="tablist" class="flex-row items-center gap-0.5">
          <Each of={tabs} key={(item) => item.id}>
            {(item) => {
              const active = () => section() === item().id;
              const count = () => item().badge?.() ?? 0;
              const danger = () => item().danger?.() === true;
              return (
                <Button
                  testID={`files-companion-tab-${item().id}`}
                  accessibilityLabel={count() > 0 ? `${item().label} (${count()})` : item().label}
                  onPress={() => manualSection.set(item().id)}
                  selected={active()}
                  class={`h-6 flex-row items-center gap-1 rounded-md px-2 ${motionClass("transition-opacity duration-120 ease-out")} focus-visible:outline-2 focus-visible:outline-focus ${
                    active() ? "bg-page shadow-raise" : "bg-transparent hover:bg-hover"
                  }`}
                >
                  <Text class={`text-xs ${active() ? "font-medium text-ink" : "text-muted"}`}>{item().label}</Text>
                  <If when={count() > 0}>
                    <View class={`h-4 min-w-4 items-center justify-center rounded-full px-1 ${danger() ? "bg-bad-soft" : "bg-hover"}`}>
                      <Text class={`text-2xs font-semibold tabular-nums ${danger() ? "text-berry" : active() ? "text-ink" : "text-muted"}`}>
                        {String(count())}
                      </Text>
                    </View>
                  </If>
                </Button>
              );
            }}
          </Each>
        </View>
      </View>

      <If when={hasMultipleWorktrees()}>
        <View testID="files-companion-worktrees" class="shrink-0 flex-row flex-wrap items-center gap-1 border-b border-line bg-side/50 px-2.5 py-1.5">
          <Each of={worktrees()} key={(w) => w.path}>
            {(wt) => {
              const isCurrent = () => normPath(wt().path) === focusedWorktreePath();
              const label = () => wt().branch?.trim() || wt().path.split("/").pop() || wt().path;
              return (
                <Button
                  testID={`files-companion-wt-${label()}`}
                  selected={isCurrent()}
                  onPress={() => {
                    selectedWorktree.set(normPath(wt().path));
                    act({ type: "open_diff_adjacent", path: wt().path, staged: false });
                  }}
                  class={`h-5 flex-row items-center gap-1 rounded-sm border px-1.5 focus-visible:outline-2 focus-visible:outline-focus ${
                    isCurrent() ? "border-line bg-page" : "border-transparent bg-transparent hover:bg-hover"
                  }`}
                >
                  <Icon name="branch" size={10} tone={isCurrent() ? "accent" : "faint"} />
                  <Text class={`font-mono text-2xs ${isCurrent() ? "font-medium text-ink" : "text-muted"}`}>{label()}</Text>
                </Button>
              );
            }}
          </Each>
        </View>
      </If>

      <View class="min-h-0 flex-1">
        <If when={section() === "files"} else={<GitPanel frame={git()} tab={gitTab()} />}>
          <FileTree frame={files()} />
        </If>
      </View>
    </View>
  );
}
