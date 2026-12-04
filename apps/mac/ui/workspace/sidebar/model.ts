import { t } from "@vibevalley/i18n";
import { isClosedIssueStatus, type HostRailProject, type HostRailRunningState, type HostRailTab, type RepoSummary, type SliceMap } from "@vibevalley/protocol";

import { coreBridge } from "../../infra/rich";
import { worktreeShortHash } from "../chrome";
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

export type RepoNode = {
  projectId?: number;
  name: string;
  path: string;
  branch?: string | null;
  active: boolean;
  groups: WorktreeGroup[];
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
  readonly isGroupExpanded: (group: WorktreeGroup) => boolean;
  readonly setFold: (key: string, expanded: boolean) => void;
  readonly toggleFold: (key: string, current: boolean) => void;
  readonly openRepoDetail: (path: string) => void;
}

/** Left inset of a repo row; each tree level below it (worktree, then terminal/chat tab) steps in by one `INDENT_STEP`. */
export const ROW_BASE_PAD = 8;
/** Every row leads with a `size-4` icon box; a child steps in by exactly one box, so its icon starts where its parent's icon ends. */
export const INDENT_STEP = 16;

export const rowClass = (selected: boolean) => `relative h-7 flex-row items-center gap-1.5 rounded-md pr-1.5 ${selected ? "bg-selected" : "hover:bg-hover"}`;
export const repoFoldKey = (repo: RepoNode) => `repo:${repo.path}`;
export const groupFoldKey = (group: WorktreeGroup) => `wt:${group.path}`;
export const isRepoExpandable = (repo: RepoNode) => repo.groups.length > 1 || (repo.groups[0]?.tabs.length ?? 0) > 0;
export const isGroupExpandable = (group: WorktreeGroup) => group.tabs.length > 0;

export function normPath(p: string | undefined): string {
  if (!p) return "";
  const trimmed = p.replace(/\/+$/u, "");
  return trimmed || "/";
}

export function tabRunningState(tab: RailTab): RailRunningState {
  if (tab.runningState) return tab.runningState;
  return tab.running === true ? "working" : "idle";
}

export function summarizeGroup(group: WorktreeGroup): RailTally {
  let working = group.sessionRunning ? 1 : 0;
  let ready = 0;
  let attention = 0;
  for (const tab of group.tabs) {
    const state = tabRunningState(tab);
    if (state === "working") working += 1;
    else if (state === "ready") ready += 1;
    if (tab.attention === true) attention += 1;
  }
  return { working, ready, attention, tabs: group.tabs.length };
}

export function summarizeRepo(repo: RepoNode): RailTally {
  let working = 0;
  let ready = 0;
  let attention = 0;
  let tabs = 0;
  for (const group of repo.groups) {
    const g = summarizeGroup(group);
    working += g.working;
    ready += g.ready;
    attention += g.attention;
    tabs += g.tabs;
  }
  return { working, ready, attention, tabs };
}

export function disambiguatorMap(repos: RepoNode[]): Map<string, string> {
  const native = coreBridge()?.disambiguateRepoPaths;
  if (native) {
    return new Map(native(repos.map((r) => ({ name: r.name, path: r.path }))).map((e) => [e.path, e.hint]));
  }
  const byName = new Map<string, RepoNode[]>();
  for (const r of repos) {
    const list = byName.get(r.name) ?? [];
    list.push(r);
    byName.set(r.name, list);
  }
  const result = new Map<string, string>();
  for (const [, group] of byName) {
    if (group.length < 2) continue;
    const parents = group.map((r) => {
      const segs = r.path.split("/").filter(Boolean);
      return segs.length >= 2 ? segs[segs.length - 2] : r.path;
    });
    const parentCounts = new Map<string, number>();
    for (const parent of parents) {
      parentCounts.set(parent, (parentCounts.get(parent) ?? 0) + 1);
    }
    for (let i = 0; i < group.length; i++) {
      const r = group[i];
      const parent = parents[i];
      if ((parentCounts.get(parent) ?? 0) > 1) {
        const segs = r.path.split("/").filter(Boolean);
        const hint = segs.length >= 3 ? `${segs[segs.length - 3]}/${segs[segs.length - 2]}` : parent;
        result.set(r.path, hint);
      } else {
        result.set(r.path, parent);
      }
    }
  }
  return result;
}

export function formatTabTooltip(tab: RailTab, group: WorktreeGroup): string {
  const state = tabRunningState(tab);
  const parts: string[] = [tab.title];
  if (tab.kind === "terminal" || tab.kind === "chat") {
    const label =
      tab.runningLabel && tab.runningLabel !== tab.title ? tab.runningLabel : tab.runningAgent && tab.runningAgent !== "cmd" ? tab.runningAgent : null;
    if (state === "working") {
      parts.push(label ? t("web.shell.sidebar.runningAgent", { agent: label }) : t("web.shell.sidebar.running"));
    } else if (state === "ready") {
      parts.push(label ? t("web.shell.sidebar.readyAgent", { agent: label }) : t("web.shell.sidebar.ready"));
    }
    if (tab.attention === true) parts.push(tab.kind === "chat" ? t("web.shell.sidebar.chatWaiting") : t("web.shell.sidebar.needsAttention"));
  }
  parts.push(group.path);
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
  worktreeOwnerByPath: ReadonlyMap<string, string>,
  repo: string | undefined,
  cwd?: string,
): boolean {
  const dir = normPath(cwd);
  if (dir !== "") {
    if (dir === rootPath) return true;
    if (seenRoots.has(dir)) return false;
    const owner = worktreeOwnerByPath.get(dir);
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
}): RepoNode[] {
  const { projects, vvRepos, sessions, issues, gitWorktrees, activePath: curPath } = args;
  const byPath = new Map<string, RailProject>();
  for (const proj of projects) {
    byPath.set(normPath(proj.path), proj);
  }

  const nativeProject = coreBridge()?.projectSidebarTree;
  if (nativeProject) {
    const projected = nativeProject(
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
    );
    return projected.map((node) => ({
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
  }

  const worktreePaths = new Set<string>();
  const worktreeOwnerByPath = new Map<string, string>();
  for (const proj of projects) {
    const mainPath = proj.mainRoot ? normPath(proj.mainRoot) : normPath(proj.path);
    for (const w of proj.worktrees ?? []) {
      if (!w.main && w.path) {
        const wp = normPath(w.path);
        worktreePaths.add(wp);
        if (mainPath) worktreeOwnerByPath.set(wp, mainPath);
      }
    }
    if (proj.mainRoot && normPath(proj.mainRoot) !== normPath(proj.path)) {
      const pp = normPath(proj.path);
      worktreePaths.add(pp);
      worktreeOwnerByPath.set(pp, normPath(proj.mainRoot));
    }
  }

  const roots: { name: string; path: string }[] = [];
  const seenRoots = new Set<string>();

  for (const proj of projects) {
    const mainPath = proj.mainRoot ? normPath(proj.mainRoot) : normPath(proj.path);
    if (!mainPath || seenRoots.has(mainPath)) continue;
    if (!proj.mainRoot && worktreePaths.has(mainPath)) continue;
    const name = mainPath.split("/").pop() || proj.name;
    roots.push({ name, path: mainPath });
    seenRoots.add(mainPath);
  }

  for (const r of vvRepos) {
    const rp = normPath(r.path);
    if (!rp || seenRoots.has(rp)) continue;
    roots.push({ name: r.name, path: rp });
    seenRoots.add(rp);
  }

  const vvPaths = new Set(vvRepos.map((r) => normPath(r.path)));
  const repoPathByName = repoPathsByName(vvRepos);
  const issueMap = new Map(issues.map((i) => [i.id, i]));

  return roots.map((root) => {
    const mainProj = byPath.get(root.path);
    const mainSession = sessions.find((s) => {
      if (s.freeUser === true || s.orchestrator === true || s.phase._tag === "closed") return false;
      if (!belongsTo(root.path, repoPathByName, seenRoots, worktreeOwnerByPath, s.repo, s.cwd)) return false;
      const cwd = normPath(s.cwd);
      return !cwd || cwd === root.path;
    });
    const defaultTabs: RailTab[] = mainProj?.tabs ?? [];
    const defaultGroup: WorktreeGroup = {
      id: `main:${root.path}`,
      label: mainProj?.branch || "main",
      branch: mainProj?.branch,
      path: root.path,
      isMain: true,
      active: curPath === root.path,
      sessionAgent: mainSession?.runtime,
      sessionRunning: mainSession?.phase._tag === "working",
      tabs: defaultTabs,
    };

    const extraGroups: WorktreeGroup[] = [];
    const seenGroupPaths = new Set<string>([root.path]);

    const sessionByPath = new Map<string, SidebarSession>();
    for (const s of sessions) {
      if (!belongsTo(root.path, repoPathByName, seenRoots, worktreeOwnerByPath, s.repo, s.cwd)) continue;
      const wp = normPath(s.cwd);
      if (!wp || wp === root.path) continue;
      const prev = sessionByPath.get(wp);
      if (!prev || (prev.phase._tag === "closed" && s.phase._tag !== "closed")) {
        sessionByPath.set(wp, s);
      }
    }

    for (const s of sessions) {
      if (s.phase._tag === "closed" || !belongsTo(root.path, repoPathByName, seenRoots, worktreeOwnerByPath, s.repo, s.cwd)) continue;
      const wp = normPath(s.cwd);
      if (!wp || seenGroupPaths.has(wp) || seenRoots.has(wp)) continue;
      seenGroupPaths.add(wp);
      const wtProj = byPath.get(wp);
      const iid = s.issue;
      const issue = iid ? issueMap.get(iid) : undefined;
      const branch = wtProj?.branch;
      const issueLabel = issue ? `#${issue.number} ${issue.title}` : undefined;
      const agentName = s.name || undefined;
      const shortHash = worktreeShortHash(branch ?? undefined) ?? worktreeShortHash(wp);
      const label = agentName && issueLabel ? `${agentName} · ${issueLabel}` : (issueLabel ?? branch ?? (s.brief || agentName || wp));
      const tabs: RailTab[] = wtProj?.tabs ?? [];
      extraGroups.push({
        id: `session:${s.id}`,
        label,
        branch,
        path: wp,
        isMain: false,
        active: curPath === wp,
        sessionAgent: s.runtime,
        sessionRunning: s.phase._tag === "working",
        ...(agentName !== undefined ? { agentName } : {}),
        ...(issueLabel !== undefined ? { issueLabel } : {}),
        ...(shortHash !== undefined ? { shortHash } : {}),
        tabs,
      });
    }

    const knownWorktrees = mainProj?.worktrees ?? (curPath === root.path ? gitWorktrees : undefined) ?? [];
    for (const w of knownWorktrees) {
      const wp = normPath(w.path);
      if (w.main || !wp || seenGroupPaths.has(wp)) continue;
      seenGroupPaths.add(wp);
      const wtProj = byPath.get(wp);
      const folder = wp.split("/").pop() || wp;
      const matchedSession = sessionByPath.get(wp);
      const issue = matchedSession?.issue ? issueMap.get(matchedSession.issue) : undefined;
      const issueLabel = issue ? `#${issue.number} ${issue.title}` : undefined;
      const agentName = matchedSession?.name || undefined;
      const shortHash = worktreeShortHash(w.branch ?? undefined) ?? worktreeShortHash(folder);
      const label = agentName && issueLabel ? `${agentName} · ${issueLabel}` : (issueLabel ?? agentName ?? w.branch ?? folder);
      const tabs: RailTab[] = wtProj?.tabs ?? [];
      extraGroups.push({
        id: `wt:${wp}`,
        label,
        branch: w.branch,
        path: wp,
        isMain: false,
        active: curPath === wp,
        sessionRunning: matchedSession ? matchedSession.phase._tag === "working" : false,
        ...(matchedSession ? { sessionAgent: matchedSession.runtime } : {}),
        ...(agentName !== undefined ? { agentName } : {}),
        ...(issueLabel !== undefined ? { issueLabel } : {}),
        ...(shortHash !== undefined ? { shortHash } : {}),
        tabs,
      });
    }

    for (const proj of projects) {
      const pp = normPath(proj.path);
      if (proj.mainRoot && normPath(proj.mainRoot) === root.path && !seenGroupPaths.has(pp)) {
        seenGroupPaths.add(pp);
        extraGroups.push({
          id: `proj:${proj.id}`,
          label: proj.branch || proj.name,
          branch: proj.branch,
          path: pp,
          isMain: false,
          active: curPath === pp,
          sessionRunning: false,
          tabs: proj.tabs ?? [],
        });
      }
    }

    const allGroups = [defaultGroup, ...extraGroups];
    const repoActive = allGroups.some((g) => g.active);

    return {
      projectId: mainProj?.id,
      name: root.name,
      path: root.path,
      branch: mainProj?.branch,
      active: repoActive,
      groups: allGroups,
      vibevalley: vvPaths.has(root.path),
    };
  });
}

export function buildRepoDetailTarget(args: {
  readonly path: string | null;
  readonly orderedRepos: readonly RepoNode[];
  readonly vvRepoByPath: ReadonlyMap<string, VvRepo>;
  readonly issues: readonly SidebarIssue[];
  readonly sessions: readonly SidebarSession[];
}): RepoDetailTarget | null {
  const { path, orderedRepos, vvRepoByPath, issues, sessions } = args;
  if (!path) return null;
  const repo = orderedRepos.find((r) => r.path === path);
  if (!repo) return null;
  const vv = vvRepoByPath.get(repo.path);
  const repoPathByName = repoPathsByName(vvRepoByPath.values());
  const seenRoots = new Set(orderedRepos.map((r) => r.path));
  const worktreeOwnerByPath = new Map<string, string>();
  for (const r of orderedRepos) {
    for (const g of r.groups) {
      if (!g.isMain) worktreeOwnerByPath.set(g.path, r.path);
    }
  }
  const openIssues = issues.filter(
    (i) => belongsTo(repo.path, repoPathByName, seenRoots, worktreeOwnerByPath, i.repo) && !isClosedIssueStatus(i.status),
  ).length;
  const activeSessions = sessions.filter(
    (s) =>
      s.freeUser !== true &&
      s.orchestrator !== true &&
      s.phase._tag === "working" &&
      belongsTo(repo.path, repoPathByName, seenRoots, worktreeOwnerByPath, s.repo, s.cwd),
  ).length;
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
