import { t } from "@vibevalley/i18n";
import { isClosedIssueStatus, type HostRailProject, type HostRailRunningState, type HostRailTab, type RepoSummary, type SliceMap } from "@vibevalley/protocol";

import { coreBridge } from "../../infra/rich";
import type { GitWorktree } from "../GitPanel";
import type { RepoDetailTarget } from "../RepoDetailPanel";

export type RailRunningState = HostRailRunningState;
export type RailTab = HostRailTab;
type RailProject = HostRailProject;
export type VvRepo = RepoSummary;

export type WorktreeGroup = {
  id: string;
  label: string;
  branch?: string | null;
  path: string;
  isMain: boolean;
  active: boolean;
  sessionAgent?: string;
  sessionRunning: boolean;
  agentName?: string;
  issueLabel?: string;
  shortHash?: string;
  tabs: RailTab[];
};

export type RepoSessionItem = {
  /** Persisted server session id. */
  readonly id: string;
  /** Open workspace chat tab id when currently mounted in a pane. */
  readonly tabId?: number | undefined;
  /** Owning workspace project root for `activate_tab` / `close_tab_at`. */
  readonly tabProjectPath?: string | undefined;
  /** Working directory (repo root or worktree path). */
  readonly path: string;
  /** Non-main worktree branch badge (undefined when on main worktree). */
  readonly branchBadge?: string | undefined;
  /** Bound issue number (e.g. `42` -> `#42`) when executing an issue. */
  readonly issueNumber?: number | undefined;
  readonly title: string;
  readonly runtime?: string | undefined;
  readonly state: RailRunningState;
  readonly failed: boolean;
  readonly attention: boolean;
  readonly active: boolean;
  readonly activityAt: number;
};

export type RepoNode = {
  projectId?: number;
  name: string;
  path: string;
  branch?: string | null;
  active: boolean;
  groups: WorktreeGroup[];
  /** Two-level `Project -> Sessions` primary list (backed by `SessionsSlice`). */
  sessions: RepoSessionItem[];
  /** One of VibeValley's repos (repo.list), not a folder opened for its terminals. */
  vibevalley: boolean;
};

export type RailTally = {
  working: number;
  ready: number;
  attention: number;
  tabs: number;
};

export interface SidebarTreeCtx {
  readonly hoveredKey: () => string | null;
  readonly setHoveredKey: (key: string | null) => void;
  readonly openMenuKey: () => string | null;
  readonly setOpenMenuKey: (key: string | null) => void;
  readonly sweepPhase: () => boolean;
  readonly engineLogoSrc: (agent: string | undefined) => string | undefined;
  readonly isRepoExpanded: (repo: RepoNode) => boolean;
  readonly setFold: (key: string, expanded: boolean) => void;
  readonly toggleFold: (key: string, current: boolean) => void;
  readonly openRepoDetail: (path: string) => void;
}

/** Left inset of a repo row; child session rows step in by one `INDENT_STEP`. */
export const ROW_BASE_PAD = 8;
/** Every row leads with a `size-4` icon box; a child steps in by exactly one box, so its icon starts where its parent's icon ends. */
export const INDENT_STEP = 16;

export const rowClass = (selected: boolean) => `relative h-7 flex-row items-center gap-1.5 rounded-md pr-1.5 ${selected ? "bg-selected" : "hover:bg-hover"}`;
export const repoFoldKey = (repo: RepoNode) => `repo:${repo.path}`;
export const isRepoExpandable = (repo: RepoNode) => repo.sessions.length > 0;

export function normPath(p: string | undefined): string {
  if (!p) return "";
  const trimmed = p.replace(/\/+$/u, "");
  return trimmed || "/";
}

function tabRunningState(tab: RailTab): RailRunningState {
  if (tab.runningState) return tab.runningState;
  return tab.running === true ? "working" : "idle";
}

export function summarizeRepo(repo: RepoNode): RailTally {
  let working = 0;
  let ready = 0;
  let attention = 0;
  for (const session of repo.sessions) {
    if (session.state === "working") working += 1;
    else if (session.state === "ready") ready += 1;
    if (session.attention) attention += 1;
  }
  return { working, ready, attention, tabs: repo.sessions.length };
}

export function disambiguatorMap(repos: RepoNode[]): Map<string, string> {
  const entries = coreBridge()?.disambiguateRepoPaths?.(repos.map((r) => ({ name: r.name, path: r.path }))) ?? [];
  return new Map(entries.map((e) => [e.path, e.hint]));
}

function firstNonEmptyLine(raw: string | undefined): string {
  if (!raw) return "";
  for (const line of raw.split(/\r?\n/u)) {
    const trimmed = line.trim();
    if (trimmed.length > 0) return trimmed;
  }
  return "";
}

export function formatSessionTooltip(session: RepoSessionItem): string {
  const parts: string[] = [session.title.length > 120 ? `${session.title.slice(0, 119)}…` : session.title];
  if (session.branchBadge) parts.push(session.branchBadge);
  if (session.state === "working") {
    parts.push(session.runtime ? t("web.shell.sidebar.runningAgent", { agent: session.runtime }) : t("web.shell.sidebar.running"));
  } else if (session.state === "ready") {
    parts.push(session.runtime ? t("web.shell.sidebar.readyAgent", { agent: session.runtime }) : t("web.shell.sidebar.ready"));
  } else {
    if (session.runtime) parts.push(session.runtime);
    if (session.failed) parts.push(t("web.session.hub.status.failed"));
  }
  if (session.attention) parts.push(t("web.shell.sidebar.chatWaiting"));
  parts.push(`#${session.id}`);
  parts.push(session.path);
  return parts.join(" · ");
}

export function formatSummaryTooltip(base: string, summary: RailTally, collapsed: boolean): string {
  const parts: string[] = [base];
  if (collapsed && summary.tabs > 0) parts.push(t("web.shell.sidebar.terminalCount", { n: summary.tabs }));
  if (summary.working > 0) parts.push(t("web.shell.sidebar.workingCount", { n: summary.working }));
  if (summary.ready > 0) parts.push(t("web.shell.sidebar.readyCount", { n: summary.ready }));
  if (summary.attention > 0) parts.push(t("web.shell.sidebar.attentionCount", { n: summary.attention }));
  return parts.join(" · ");
}

type SidebarSession = SliceMap["sessions"]["sessions"][number];
type SidebarIssue = SliceMap["board"]["issues"][number];

/**
 * Whether a session or issue belongs to the folder at `rootPath`. A session with a `cwd` is attributed by its actual
 * path (and known worktree owner) first so a stale `repo` name never pulls another folder's session across trees.
 */
function belongsTo(
  rootPath: string,
  repoPathByName: ReadonlyMap<string, string>,
  seenRoots: ReadonlySet<string>,
  worktreeOwnerByPath: Partial<Record<string, string>>,
  repo: string | undefined,
  cwd?: string,
): boolean {
  const dir = normPath(cwd);
  if (dir !== "") {
    if (dir === rootPath) return true;
    if (seenRoots.has(dir)) return false;
    const owner = worktreeOwnerByPath[dir];
    if (owner !== undefined) return owner === rootPath;
    if (dir.startsWith(`${rootPath}/`)) {
      for (const other of seenRoots) {
        if (other !== rootPath && other.startsWith(`${rootPath}/`) && (dir === other || dir.startsWith(`${other}/`))) {
          return false;
        }
      }
      return true;
    }
  }
  const registered = repo === undefined ? undefined : repoPathByName.get(repo);
  return registered !== undefined && registered === rootPath;
}

const repoPathsByName = (repos: Iterable<VvRepo>): ReadonlyMap<string, string> => new Map([...repos].map((r) => [r.name, normPath(r.path)]));

export function buildRepoTree(args: {
  readonly projects: readonly RailProject[];
  readonly vvRepos: readonly VvRepo[];
  readonly sessions: readonly SidebarSession[];
  readonly issues: readonly SidebarIssue[];
  readonly gitWorktrees: readonly GitWorktree[] | undefined;
  readonly activePath: string;
  readonly attentionSessionIds?: ReadonlySet<string> | undefined;
}): RepoNode[] {
  const { projects, vvRepos, sessions, issues, gitWorktrees, activePath: curPath, attentionSessionIds } = args;
  const byPath = new Map<string, RailProject>();
  for (const proj of projects) {
    byPath.set(normPath(proj.path), proj);
  }

  const projected =
    coreBridge()?.projectSidebarTree?.(
      projects.map((p) => ({
        id: p.id,
        name: p.name,
        path: p.path,
        mainRoot: p.mainRoot ?? null,
        branch: p.branch ?? null,
        worktrees: p.worktrees ? p.worktrees.map((w) => ({ path: w.path, branch: w.branch ?? null, main: w.main })) : null,
      })),
      [...vvRepos],
      [...sessions],
      [...issues],
      gitWorktrees ? gitWorktrees.map((w) => ({ path: w.path, branch: w.branch ?? null, main: w.main })) : null,
      curPath,
    ) ?? [];
  const baseNodes = projected.map((node) => ({
    ...(node.projectId !== undefined && node.projectId !== null ? { projectId: node.projectId } : {}),
    name: node.name,
    path: node.path,
    ...(node.branch !== undefined ? { branch: node.branch } : {}),
    active: node.active,
    vibevalley: node.vibevalley,
    groups: node.groups.map((g) => ({
      id: g.id,
      label: g.label,
      ...(g.branch !== undefined ? { branch: g.branch } : {}),
      path: g.path,
      isMain: g.isMain,
      active: g.active,
      ...(g.sessionAgent !== undefined && g.sessionAgent !== null ? { sessionAgent: g.sessionAgent } : {}),
      sessionRunning: g.sessionRunning,
      ...(g.agentName !== undefined && g.agentName !== null ? { agentName: g.agentName } : {}),
      ...(g.issueLabel !== undefined && g.issueLabel !== null ? { issueLabel: g.issueLabel } : {}),
      ...(g.shortHash !== undefined && g.shortHash !== null ? { shortHash: g.shortHash } : {}),
      tabs: byPath.get(g.path)?.tabs ?? [],
    })),
  }));

  const repoPathByName = repoPathsByName(vvRepos);
  const seenRoots = new Set(baseNodes.map((r) => normPath(r.path)));
  const rawWorktreeBranch: Record<string, string> = {};
  for (const p of projects) {
    for (const w of p.worktrees ?? []) {
      const b = w.branch?.trim();
      if (b) rawWorktreeBranch[normPath(w.path)] = b;
    }
    const pb = p.branch?.trim();
    if (pb) rawWorktreeBranch[normPath(p.path)] = pb;
  }
  for (const w of gitWorktrees ?? []) {
    const b = w.branch?.trim();
    if (b) rawWorktreeBranch[normPath(w.path)] = b;
  }
  const worktreeOwnerByPath: Partial<Record<string, string>> = {};
  const worktreeBranchByPath: Record<string, string> = {};
  for (const r of baseNodes) {
    const rootPath = normPath(r.path);
    for (const g of r.groups) {
      if (!g.isMain) {
        const wtPath = normPath(g.path);
        worktreeOwnerByPath[wtPath] = rootPath;
        const branch = g.branch?.trim() || rawWorktreeBranch[wtPath] || wtPath.split("/").pop() || g.label;
        worktreeBranchByPath[wtPath] = branch;
      }
    }
  }

  const issueNumberById: Record<string, number> = {};
  for (const issue of issues) {
    issueNumberById[issue.id] = issue.number;
  }

  const phaseToState = (s: SidebarSession, hasOpenTab: boolean): RailRunningState => {
    if (s.phase._tag === "working") return "working";
    if (hasOpenTab && s.phase._tag === "resting") return "ready";
    return "idle";
  };

  return baseNodes.map((node) => {
    const rootPath = normPath(node.path);
    const openChatBySessionId: Partial<Record<string, { readonly tab: RailTab; readonly group: WorktreeGroup; readonly rank: number }>> = {};
    for (const group of node.groups) {
      for (const tab of group.tabs) {
        if (tab.kind === "chat" && tab.sessionId) {
          const rank = group.active && tab.active ? 2 : tab.active ? 1 : 0;
          const prev = openChatBySessionId[tab.sessionId];
          if (prev === undefined || rank > prev.rank) {
            openChatBySessionId[tab.sessionId] = { tab, group, rank };
          }
        }
      }
    }

    const items: RepoSessionItem[] = [];
    for (const s of sessions) {
      if (s.orchestrator === true) continue;
      if (s.phase._tag === "closed") continue;
      if (!belongsTo(rootPath, repoPathByName, seenRoots, worktreeOwnerByPath, s.repo, s.cwd)) continue;
      const openChat = openChatBySessionId[s.id];
      const cwdPath = normPath(s.cwd) || openChat?.group.path || node.path;
      const branchBadge = worktreeBranchByPath[cwdPath];
      const issueNumber = s.issue !== undefined ? issueNumberById[s.issue] : undefined;
      const title = firstNonEmptyLine(s.brief) || firstNonEmptyLine(s.name) || s.runtime || s.id;
      const state: RailRunningState = openChat !== undefined ? tabRunningState(openChat.tab) : phaseToState(s, false);
      const failed = s.phase._tag === "failed";
      const attention = openChat?.tab.attention === true || (attentionSessionIds?.has(s.id) ?? false);
      const active = openChat !== undefined && openChat.group.active && openChat.tab.active;
      const activityAt = Math.max(s.hiredAt ?? 0, s.lastRun?.at ?? 0);
      items.push({
        id: s.id,
        tabId: openChat?.tab.id,
        tabProjectPath: openChat?.group.path,
        path: cwdPath,
        branchBadge,
        issueNumber,
        title,
        runtime: s.runtime,
        state,
        failed,
        attention,
        active,
        activityAt,
      });
    }

    items.sort((a, b) => {
      const workDiff = Number(b.state === "working") - Number(a.state === "working");
      if (workDiff !== 0) return workDiff;
      const timeDiff = b.activityAt - a.activityAt;
      if (timeDiff !== 0) return timeDiff;
      return a.title.localeCompare(b.title);
    });

    return {
      ...node,
      sessions: items,
    };
  });
}

export function buildRepoDetailTarget(args: {
  readonly path: string | null;
  readonly orderedRepos: readonly RepoNode[];
  readonly vvRepoByPath: ReadonlyMap<string, VvRepo>;
  readonly issues: readonly SidebarIssue[];
}): RepoDetailTarget | null {
  const { path, orderedRepos, vvRepoByPath, issues } = args;
  if (!path) return null;
  const repo = orderedRepos.find((r) => r.path === path);
  if (!repo) return null;
  const vv = vvRepoByPath.get(repo.path);
  const repoPathByName = repoPathsByName(vvRepoByPath.values());
  const seenRoots = new Set(orderedRepos.map((r) => r.path));
  const worktreeOwnerByPath: Partial<Record<string, string>> = {};
  for (const r of orderedRepos) {
    for (const g of r.groups) {
      if (!g.isMain) worktreeOwnerByPath[g.path] = r.path;
    }
  }
  const openIssues = issues.filter(
    (i) => belongsTo(repo.path, repoPathByName, seenRoots, worktreeOwnerByPath, i.repo) && !isClosedIssueStatus(i.status),
  ).length;
  const activeSessions = repo.sessions.filter((s) => s.state === "working").length;
  const totalTabs = repo.groups.reduce((sum, g) => sum + g.tabs.length, 0);
  return {
    projectId: repo.projectId,
    name: repo.name,
    path: repo.path,
    branch: repo.branch,
    active: repo.active,
    vibevalley: repo.vibevalley,
    external: vv?.external,
    git: vv?.git,
    maxSessions: vv?.maxSessions,
    pullRequest: vv?.pullRequest,
    openIssues,
    activeSessions,
    totalTabs,
    worktrees: repo.groups.map((g) => ({
      id: g.id,
      label: g.label,
      branch: g.branch,
      path: g.path,
      isMain: g.isMain,
      active: g.active,
      sessionRunning: g.sessionRunning,
      ...(g.agentName !== undefined ? { agentName: g.agentName } : {}),
      ...(g.issueLabel !== undefined ? { issueLabel: g.issueLabel } : {}),
      ...(g.shortHash !== undefined ? { shortHash: g.shortHash } : {}),
      tabsCount: g.tabs.length,
    })),
  };
}
