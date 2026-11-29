import type { TextStyle } from "nsh";

import { t } from "@vibevalley/i18n";
import type { HostGitFileRow, HostGitPanelFrame, HostGitWorktree } from "@vibevalley/protocol";
import { HostGitPanelFrame as HostGitPanelFrameSchema } from "@vibevalley/protocol/schema";

export const autoDirection: TextStyle = { writingDirection: "auto" };

export type GitRow = HostGitFileRow;
export type GitWorktree = HostGitWorktree;
export type GitFrame = HostGitPanelFrame;

export const gitFrameSchema = HostGitPanelFrameSchema;

export type GitTab = "changes" | "branches" | "commits";

export interface GitWorktreeMeta {
  readonly badge: string | null;
  readonly running: boolean;
}

export interface WorktreesSectionCtx {
  readonly worktrees: () => readonly GitWorktree[];
  readonly worktreesCount: () => number;
  readonly isOpen: (key: string) => boolean;
  readonly toggleSection: (key: string) => void;
  readonly ensureOpen: (key: string) => void;
  readonly addingWt: () => boolean;
  readonly setAddingWt: (next: boolean) => void;
  readonly newBranch: () => string;
  readonly setNewBranch: (value: string) => void;
  readonly creatingWt: () => boolean;
  readonly canCreate: () => boolean;
  readonly submitNewWorktree: () => void;
  readonly worktreeMeta: (path: string) => GitWorktreeMeta;
  readonly pendingRemove: () => string | null;
  readonly setPendingRemove: (path: string | null) => void;
  readonly removingPath: () => string | null;
  readonly removeError: () => { path: string; text: string } | null;
  readonly removeNotice: () => string | null;
  readonly startRemove: (w: GitWorktree, force: boolean) => void;
}

export function formatCommitTime(epochSec: number): string {
  const nowSec = Math.floor(Date.now() / 1000);
  const diff = nowSec - epochSec;
  if (diff >= 0 && diff < 60) return t("web.shell.git.justNow");
  if (diff >= 60 && diff < 3600) return t("web.shell.git.minutesAgo", { n: Math.floor(diff / 60) });
  if (diff >= 3600 && diff < 86400) return t("web.shell.git.hoursAgo", { n: Math.floor(diff / 3600) });
  if (diff >= 86400 && diff < 86400 * 7) return t("web.shell.git.daysAgo", { n: Math.floor(diff / 86400) });
  const d = new Date(epochSec * 1000);
  const mm = String(d.getMonth() + 1).padStart(2, "0");
  const dd = String(d.getDate()).padStart(2, "0");
  if (d.getFullYear() === new Date().getFullYear()) return `${mm}-${dd}`;
  return `${d.getFullYear()}-${mm}-${dd}`;
}

export function normWtPath(p: string | undefined): string {
  if (!p) return "";
  return p.replace(/\/+$/u, "") || "/";
}
