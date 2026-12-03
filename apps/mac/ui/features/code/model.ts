import { t } from "@vibevalley/i18n";
import type { HostGitBranch, HostGitCommit, HostGitFileRow, HostGitPanelFrame, HostGitWorktree, HostRailProject, RepoSummary } from "@vibevalley/protocol";

export type CodeTab = "changes" | "history" | "files";
export type ChangeStatusFilter = "all" | "modified" | "added" | "deleted" | "staged";
export type DiffDisplayMode = "unified" | "split";

export interface CodeChangeItem {
  readonly id: string;
  readonly path: string;
  readonly dir: string;
  readonly name: string;
  readonly code: string;
  readonly tone: string;
  readonly section: "conflicts" | "staged" | "changes";
  readonly staged: boolean;
}

export interface CodeRepoOption {
  readonly id: string;
  readonly name: string;
  readonly path: string;
  readonly branch?: string;
  readonly active: boolean;
}

export function splitFilePath(path: string): { dir: string; name: string } {
  const idx = path.lastIndexOf("/");
  if (idx < 0) return { dir: "", name: path };
  return { dir: path.slice(0, idx), name: path.slice(idx + 1) };
}

export function normPath(path: string | undefined): string {
  if (!path) return "";
  return path.replace(/\/+$/u, "");
}

function matchesStatusFilter(item: CodeChangeItem, filter: ChangeStatusFilter): boolean {
  if (filter === "all") return true;
  if (filter === "staged") return item.staged;
  if (filter === "modified") return item.code === "M" || item.code === "R" || item.code === "T" || item.code === "U";
  if (filter === "added") return item.code === "A" || item.code === "?" || item.code === "C";
  if (filter === "deleted") return item.code === "D";
  return true;
}

export function flattenChanges(frame: HostGitPanelFrame | null, query: string, filter: ChangeStatusFilter): CodeChangeItem[] {
  if (!frame || !frame.repo) return [];
  const q = query.trim().toLowerCase();
  const out: CodeChangeItem[] = [];
  const push = (rows: readonly HostGitFileRow[] | undefined, section: CodeChangeItem["section"], staged: boolean) => {
    if (!rows) return;
    for (const r of rows) {
      const { dir, name } = splitFilePath(r.path);
      const item: CodeChangeItem = {
        id: `${section}:${r.path}`,
        path: r.path,
        dir,
        name,
        code: r.code,
        tone: r.tone,
        section,
        staged,
      };
      if (!matchesStatusFilter(item, filter)) continue;
      if (q && !r.path.toLowerCase().includes(q)) continue;
      out.push(item);
    }
  };
  push(frame.conflicts, "conflicts", false);
  push(frame.staged, "staged", true);
  push(frame.changes, "changes", false);
  return out;
}

export function totalChangedCount(frame: HostGitPanelFrame | null): number {
  if (!frame || !frame.repo) return 0;
  return (frame.conflicts?.length ?? 0) + (frame.staged?.length ?? 0) + (frame.changes?.length ?? 0);
}

export function filterCommits(commits: readonly HostGitCommit[] | undefined, query: string): HostGitCommit[] {
  if (!commits || commits.length === 0) return [];
  const q = query.trim().toLowerCase();
  if (!q) return [...commits];
  return commits.filter(
    (c) => c.summary.toLowerCase().includes(q) || c.author.toLowerCase().includes(q) || c.short.toLowerCase().includes(q) || c.id.toLowerCase().includes(q),
  );
}

export function filterBranches(branches: readonly HostGitBranch[] | undefined, query: string): HostGitBranch[] {
  if (!branches || branches.length === 0) return [];
  const q = query.trim().toLowerCase();
  if (!q) return [...branches];
  return branches.filter((b) => b.name.toLowerCase().includes(q));
}

export function mergeRepoOptions(railProjects: readonly HostRailProject[], repos: readonly RepoSummary[]): CodeRepoOption[] {
  const byPath = new Map<string, CodeRepoOption>();
  for (const p of railProjects) {
    const key = normPath(p.mainRoot ?? p.path);
    if (!key) continue;
    const prev = byPath.get(key);
    if (!prev || p.active) {
      byPath.set(key, {
        id: key,
        name: p.name,
        path: p.mainRoot ?? p.path,
        branch: p.branch ?? prev?.branch,
        active: p.active || (prev?.active ?? false),
      });
    }
  }
  for (const r of repos) {
    const key = normPath(r.path);
    if (!key || byPath.has(key)) continue;
    byPath.set(key, {
      id: key,
      name: r.name,
      path: r.path,
      active: false,
    });
  }
  return [...byPath.values()];
}

export function currentWorktreeLabel(wt: HostGitWorktree | undefined, fallbackName: string): string {
  if (!wt) return fallbackName;
  if (wt.main) return t("web.code.slot.mainWorktree");
  if (wt.branch) return wt.branch;
  return wt.path.split("/").pop() ?? wt.path;
}

export function formatRelativeTime(epochMs: number, nowMs: number): string {
  const diffSec = Math.max(0, Math.floor((nowMs - epochMs) / 1000));
  if (diffSec < 45) return t("web.code.slot.justNow");
  const mins = Math.floor(diffSec / 60);
  if (mins < 60) return `${mins}m`;
  const hours = Math.floor(mins / 60);
  if (hours < 24) return `${hours}h`;
  const days = Math.floor(hours / 24);
  if (days < 30) return `${days}d`;
  const months = Math.floor(days / 30);
  return `${months}mo`;
}

export function changeBadgeToneClass(tone: string): { box: string; ink: string } {
  switch (tone) {
    case "added":
    case "untracked":
      return { box: "bg-ok-soft", ink: "text-ok-ink" };
    case "deleted":
    case "conflicted":
      return { box: "bg-bad-soft", ink: "text-berry" };
    case "renamed":
    case "modified":
    default:
      return { box: "bg-warn-soft", ink: "text-warn-ink" };
  }
}
