//! Workspace sidebar repository / worktree / session tree projection and path disambiguation.
//!
//! Moves per-frame repo/worktree ownership resolution, session attribution, label formatting,
//! and colliding-name path disambiguation off the JS UI thread into pure Rust.

use std::collections::{HashMap, HashSet};

use vibevalley_protocol::{Issue, PhaseView, RepoSummary, SessionView};

/// Minimal git worktree descriptor passed from the workspace rail / git panel.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct SidebarWorktreeInput {
    pub path: String,
    pub branch: Option<String>,
    pub main: bool,
}

/// Minimal host rail project descriptor (opaque tabs stay on the TS side keyed by path).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct SidebarProjectInput {
    pub id: u32,
    pub name: String,
    pub path: String,
    pub main_root: Option<String>,
    pub branch: Option<String>,
    pub worktrees: Option<Vec<SidebarWorktreeInput>>,
}

/// One projected worktree or session group under a [`SidebarRepoNode`].
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct SidebarWorktreeGroup {
    pub id: String,
    pub label: String,
    pub branch: Option<String>,
    pub path: String,
    pub is_main: bool,
    pub active: bool,
    pub session_agent: Option<String>,
    pub session_running: bool,
    pub agent_name: Option<String>,
    pub issue_label: Option<String>,
    pub short_hash: Option<String>,
}

/// One projected top-level repository node in the workspace sidebar.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct SidebarRepoNode {
    pub project_id: Option<u32>,
    pub name: String,
    pub path: String,
    pub branch: Option<String>,
    pub active: bool,
    pub groups: Vec<SidebarWorktreeGroup>,
    pub vibevalley: bool,
}

/// Normalizes a filesystem path by stripping trailing slashes while preserving `"/"`.
fn norm_path(p: &str) -> String {
    if p.is_empty() {
        return String::new();
    }
    let trimmed = p.trim_end_matches('/');
    if trimmed.is_empty() { "/".to_owned() } else { trimmed.to_owned() }
}

/// Extracts an up-to-8-char hex short hash from a `worktree-agent-<hex6+>` branch or path segment.
fn worktree_short_hash(branch_or_path: &str) -> Option<String> {
    const PREFIX: &str = "worktree-agent-";
    for seg in branch_or_path.split('/') {
        if seg.len() >= PREFIX.len() + 6 && seg.as_bytes()[..PREFIX.len()].eq_ignore_ascii_case(PREFIX.as_bytes()) {
            let rest = &seg[PREFIX.len()..];
            let hex_len = rest.bytes().take_while(u8::is_ascii_hexdigit).count();
            if hex_len >= 6 {
                return Some(rest[..hex_len.min(8)].to_owned());
            }
        }
    }
    None
}

/// Computes parent (or `grandparent/parent`) path hints for repositories that share the same basename.
pub fn disambiguate_repo_paths(repos: &[(String, String)]) -> HashMap<String, String> {
    let mut by_name: HashMap<&str, Vec<&str>> = HashMap::new();
    for (name, path) in repos {
        by_name.entry(name.as_str()).or_default().push(path.as_str());
    }
    let mut result = HashMap::new();
    for paths in by_name.into_values() {
        if paths.len() < 2 {
            continue;
        }
        let parents: Vec<&str> = paths
            .iter()
            .map(|p| {
                let segs: Vec<&str> = p.split('/').filter(|s| !s.is_empty()).collect();
                if segs.len() >= 2 { segs[segs.len() - 2] } else { *p }
            })
            .collect();
        let mut parent_counts: HashMap<&str, usize> = HashMap::new();
        for &parent in &parents {
            *parent_counts.entry(parent).or_insert(0) += 1;
        }
        for (path, parent) in paths.iter().zip(parents.iter()) {
            if parent_counts.get(parent).copied().unwrap_or(0) > 1 {
                let segs: Vec<&str> = path.split('/').filter(|s| !s.is_empty()).collect();
                let hint = if segs.len() >= 3 {
                    format!("{}/{}", segs[segs.len() - 3], segs[segs.len() - 2])
                } else {
                    (*parent).to_owned()
                };
                result.insert((*path).to_owned(), hint);
            } else {
                result.insert((*path).to_owned(), (*parent).to_owned());
            }
        }
    }
    result
}

fn belongs_to(
    root_path: &str,
    repo_path_by_name: &HashMap<&str, String>,
    seen_roots: &HashSet<String>,
    worktree_owner_by_path: &HashMap<String, String>,
    repo: Option<&str>,
    cwd: Option<&str>,
) -> bool {
    let dir = cwd.map(norm_path).unwrap_or_default();
    if !dir.is_empty() {
        if dir == root_path {
            return true;
        }
        if seen_roots.contains(&dir) {
            return false;
        }
        if let Some(owner) = worktree_owner_by_path.get(&dir) {
            return owner == root_path;
        }
        if dir.starts_with(root_path) && dir.as_bytes().get(root_path.len()) == Some(&b'/') {
            for other in seen_roots {
                if other != root_path
                    && other.starts_with(root_path)
                    && other.as_bytes().get(root_path.len()) == Some(&b'/')
                    && (dir == *other || (dir.starts_with(other.as_str()) && dir.as_bytes().get(other.len()) == Some(&b'/')))
                {
                    return false;
                }
            }
            return true;
        }
    }
    repo.and_then(|r| repo_path_by_name.get(r)).is_some_and(|p| p == root_path)
}

/// Projects the workspace sidebar repository & worktree tree from host projects, registered repos,
/// active sessions, issues, and git worktrees.
pub fn project_sidebar_tree(
    projects: &[SidebarProjectInput],
    vv_repos: &[RepoSummary],
    sessions: &[SessionView],
    issues: &[Issue],
    git_worktrees: Option<&[SidebarWorktreeInput]>,
    active_path: &str,
) -> Vec<SidebarRepoNode> {
    let mut by_path: HashMap<String, &SidebarProjectInput> = HashMap::with_capacity(projects.len());
    for proj in projects {
        by_path.insert(norm_path(&proj.path), proj);
    }

    let mut worktree_paths: HashSet<String> = HashSet::new();
    let mut worktree_owner_by_path: HashMap<String, String> = HashMap::new();
    for proj in projects {
        let proj_path = norm_path(&proj.path);
        let main_path = proj
            .main_root
            .as_deref()
            .map(norm_path)
            .filter(|s| !s.is_empty())
            .unwrap_or_else(|| proj_path.clone());
        if let Some(wts) = &proj.worktrees {
            for w in wts {
                if !w.main && !w.path.is_empty() {
                    let wp = norm_path(&w.path);
                    worktree_paths.insert(wp.clone());
                    if !main_path.is_empty() {
                        worktree_owner_by_path.insert(wp, main_path.clone());
                    }
                }
            }
        }
        if let Some(mr) = proj.main_root.as_deref() {
            let nmr = norm_path(mr);
            if !nmr.is_empty() && nmr != proj_path {
                worktree_paths.insert(proj_path.clone());
                worktree_owner_by_path.insert(proj_path, nmr);
            }
        }
    }

    let mut vv_paths: HashSet<String> = HashSet::with_capacity(vv_repos.len());
    let mut repo_path_by_name: HashMap<&str, String> = HashMap::with_capacity(vv_repos.len());
    let mut vv_name_by_path: HashMap<String, String> = HashMap::with_capacity(vv_repos.len());
    let mut vv_branch_by_path: HashMap<String, String> = HashMap::with_capacity(vv_repos.len());
    for r in vv_repos {
        let rp = norm_path(&r.path);
        if rp.is_empty() {
            continue;
        }
        vv_paths.insert(rp.clone());
        repo_path_by_name.insert(r.name.as_str(), rp.clone());
        vv_name_by_path.insert(rp.clone(), r.name.clone());
        if let Some(branch) = r.branch.as_deref().map(str::trim).filter(|b| !b.is_empty()) {
            vv_branch_by_path.insert(rp, branch.to_owned());
        }
    }

    let mut roots: Vec<(String, String)> = Vec::new();
    let mut seen_roots: HashSet<String> = HashSet::new();

    for proj in projects {
        let has_main_root = proj.main_root.as_deref().is_some_and(|s| !s.is_empty());
        let main_path = if has_main_root {
            norm_path(proj.main_root.as_deref().unwrap_or(""))
        } else {
            norm_path(&proj.path)
        };
        if main_path.is_empty() || seen_roots.contains(&main_path) {
            continue;
        }
        if !has_main_root && worktree_paths.contains(&main_path) {
            continue;
        }
        let name = vv_name_by_path
            .get(&main_path)
            .cloned()
            .unwrap_or_else(|| main_path.rsplit('/').next().filter(|s| !s.is_empty()).unwrap_or(&proj.name).to_owned());
        seen_roots.insert(main_path.clone());
        roots.push((name, main_path));
    }

    for r in vv_repos {
        let rp = norm_path(&r.path);
        if !rp.is_empty() && !seen_roots.contains(&rp) {
            seen_roots.insert(rp.clone());
            roots.push((r.name.clone(), rp));
        }
    }

    // Keep project order strictly stable regardless of whether a repo has been clicked/opened or auto-mounted.
    roots.sort_by(|a, b| {
        a.0.to_ascii_lowercase()
            .cmp(&b.0.to_ascii_lowercase())
            .then_with(|| a.0.cmp(&b.0))
            .then_with(|| a.1.cmp(&b.1))
    });

    let issue_map: HashMap<&str, &Issue> = issues.iter().map(|i| (i.id.as_str(), i)).collect();

    roots
        .into_iter()
        .map(|(root_name, root_path)| {
            let main_proj = by_path.get(&root_path).copied();
            let main_session = sessions.iter().find(|s| {
                if s.free_user || s.orchestrator || matches!(s.phase, PhaseView::Closed(_)) {
                    return false;
                }
                if !belongs_to(
                    &root_path,
                    &repo_path_by_name,
                    &seen_roots,
                    &worktree_owner_by_path,
                    s.repo.as_deref(),
                    s.cwd.as_deref(),
                ) {
                    return false;
                }
                let cwd = s.cwd.as_deref().map(norm_path).unwrap_or_default();
                cwd.is_empty() || cwd == root_path
            });

            let resolved_branch = main_proj
                .and_then(|p| p.branch.as_deref())
                .map(str::trim)
                .filter(|b| !b.is_empty())
                .map(str::to_owned)
                .or_else(|| vv_branch_by_path.get(&root_path).cloned());

            let default_group = SidebarWorktreeGroup {
                id: format!("main:{root_path}"),
                label: resolved_branch.clone().unwrap_or_else(|| "main".to_owned()),
                branch: resolved_branch.clone(),
                path: root_path.clone(),
                is_main: true,
                active: active_path == root_path,
                session_agent: main_session.map(|s| s.runtime.clone()),
                session_running: main_session.is_some_and(|s| matches!(s.phase, PhaseView::Working(_))),
                agent_name: None,
                issue_label: None,
                short_hash: None,
            };

            let mut extra_groups: Vec<SidebarWorktreeGroup> = Vec::new();
            let mut seen_group_paths: HashSet<String> = HashSet::from([root_path.clone()]);

            let mut session_by_path: HashMap<String, &SessionView> = HashMap::new();
            for s in sessions {
                if !belongs_to(
                    &root_path,
                    &repo_path_by_name,
                    &seen_roots,
                    &worktree_owner_by_path,
                    s.repo.as_deref(),
                    s.cwd.as_deref(),
                ) {
                    continue;
                }
                let wp = s.cwd.as_deref().map(norm_path).unwrap_or_default();
                if wp.is_empty() || wp == root_path {
                    continue;
                }
                let replace = match session_by_path.get(&wp) {
                    None => true,
                    Some(prev) => matches!(prev.phase, PhaseView::Closed(_)) && !matches!(s.phase, PhaseView::Closed(_)),
                };
                if replace {
                    session_by_path.insert(wp, s);
                }
            }

            for s in sessions {
                if matches!(s.phase, PhaseView::Closed(_))
                    || !belongs_to(
                        &root_path,
                        &repo_path_by_name,
                        &seen_roots,
                        &worktree_owner_by_path,
                        s.repo.as_deref(),
                        s.cwd.as_deref(),
                    )
                {
                    continue;
                }
                let wp = s.cwd.as_deref().map(norm_path).unwrap_or_default();
                if wp.is_empty() || seen_group_paths.contains(&wp) || seen_roots.contains(&wp) {
                    continue;
                }
                seen_group_paths.insert(wp.clone());
                let wt_proj = by_path.get(&wp).copied();
                let issue = s.issue.as_deref().and_then(|id| issue_map.get(id).copied());
                let branch = wt_proj.and_then(|p| p.branch.clone());
                let issue_label = issue.map(|i| format!("#{} {}", i.number, i.title));
                let agent_name = (!s.name.is_empty()).then(|| s.name.clone());
                let short_hash = branch.as_deref().and_then(worktree_short_hash).or_else(|| worktree_short_hash(&wp));
                let label = match (&agent_name, &issue_label) {
                    (Some(a), Some(il)) => format!("{a} · {il}"),
                    (_, Some(il)) => il.clone(),
                    _ => branch
                        .clone()
                        .or_else(|| (!s.brief.is_empty()).then(|| s.brief.clone()))
                        .or_else(|| agent_name.clone())
                        .unwrap_or_else(|| wp.clone()),
                };
                extra_groups.push(SidebarWorktreeGroup {
                    id: format!("session:{}", s.id),
                    label,
                    branch,
                    path: wp.clone(),
                    is_main: false,
                    active: active_path == wp,
                    session_agent: Some(s.runtime.clone()),
                    session_running: matches!(s.phase, PhaseView::Working(_)),
                    agent_name,
                    issue_label,
                    short_hash,
                });
            }

            let known_worktrees: &[SidebarWorktreeInput] = main_proj
                .and_then(|p| p.worktrees.as_deref())
                .or_else(|| (active_path == root_path).then_some(git_worktrees).flatten())
                .unwrap_or(&[]);
            for w in known_worktrees {
                let wp = norm_path(&w.path);
                if w.main || wp.is_empty() || seen_group_paths.contains(&wp) {
                    continue;
                }
                seen_group_paths.insert(wp.clone());
                let folder = wp.rsplit('/').next().filter(|s| !s.is_empty()).unwrap_or(&wp);
                let matched_session = session_by_path.get(&wp).copied();
                let issue = matched_session.and_then(|s| s.issue.as_deref()).and_then(|id| issue_map.get(id).copied());
                let issue_label = issue.map(|i| format!("#{} {}", i.number, i.title));
                let agent_name = matched_session.and_then(|s| (!s.name.is_empty()).then(|| s.name.clone()));
                let short_hash = w.branch.as_deref().and_then(worktree_short_hash).or_else(|| worktree_short_hash(folder));
                let label = match (&agent_name, &issue_label) {
                    (Some(a), Some(il)) => format!("{a} · {il}"),
                    (_, Some(il)) => il.clone(),
                    (Some(a), None) => a.clone(),
                    (None, None) => w.branch.clone().unwrap_or_else(|| folder.to_owned()),
                };
                extra_groups.push(SidebarWorktreeGroup {
                    id: format!("wt:{wp}"),
                    label,
                    branch: w.branch.clone(),
                    path: wp.clone(),
                    is_main: false,
                    active: active_path == wp,
                    session_agent: matched_session.map(|s| s.runtime.clone()),
                    session_running: matched_session.is_some_and(|s| matches!(s.phase, PhaseView::Working(_))),
                    agent_name,
                    issue_label,
                    short_hash,
                });
            }

            for proj in projects {
                let pp = norm_path(&proj.path);
                if proj.main_root.as_deref().map(norm_path).as_deref() == Some(root_path.as_str()) && !seen_group_paths.contains(&pp) {
                    seen_group_paths.insert(pp.clone());
                    extra_groups.push(SidebarWorktreeGroup {
                        id: format!("proj:{}", proj.id),
                        label: proj.branch.as_deref().filter(|b| !b.is_empty()).unwrap_or(&proj.name).to_owned(),
                        branch: proj.branch.clone(),
                        path: pp.clone(),
                        is_main: false,
                        active: active_path == pp,
                        session_agent: None,
                        session_running: false,
                        agent_name: None,
                        issue_label: None,
                        short_hash: None,
                    });
                }
            }

            let mut groups = Vec::with_capacity(1 + extra_groups.len());
            groups.push(default_group);
            groups.extend(extra_groups);
            let active = groups.iter().any(|g| g.active);

            SidebarRepoNode {
                project_id: main_proj.map(|p| p.id),
                name: root_name,
                path: root_path.clone(),
                branch: resolved_branch,
                active,
                groups,
                vibevalley: vv_paths.contains(&root_path),
            }
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn norm_path_and_worktree_short_hash_behave_consistently() {
        assert_eq!(norm_path(""), "");
        assert_eq!(norm_path("/"), "/");
        assert_eq!(norm_path("/a/b///"), "/a/b");
        assert_eq!(worktree_short_hash("worktree-agent-deadbeef1234").as_deref(), Some("deadbeef"));
        assert_eq!(worktree_short_hash("/tmp/wt/worktree-agent-a1b2c3").as_deref(), Some("a1b2c3"));
        assert_eq!(worktree_short_hash("worktree-agent-12345"), None);
        assert_eq!(worktree_short_hash("feat/main"), None);
    }

    #[test]
    fn disambiguate_repo_paths_resolves_parent_and_grandparent_collisions() {
        let map = disambiguate_repo_paths(&[
            ("app".into(), "/work/team-a/app".into()),
            ("app".into(), "/work/team-b/app".into()),
            ("unique".into(), "/work/unique".into()),
            ("ui".into(), "/a/shared/ui".into()),
            ("ui".into(), "/b/shared/ui".into()),
        ]);
        assert_eq!(map.get("/work/team-a/app").map(String::as_str), Some("team-a"));
        assert_eq!(map.get("/work/team-b/app").map(String::as_str), Some("team-b"));
        assert!(!map.contains_key("/work/unique"));
        assert_eq!(map.get("/a/shared/ui").map(String::as_str), Some("a/shared"));
        assert_eq!(map.get("/b/shared/ui").map(String::as_str), Some("b/shared"));
    }

    #[test]
    fn project_sidebar_tree_groups_worktrees_and_marks_active_repo() {
        let projects = vec![SidebarProjectInput {
            id: 1,
            name: "vibevalley".into(),
            path: "/repo/vibevalley/".into(),
            main_root: None,
            branch: Some("main".into()),
            worktrees: Some(vec![
                SidebarWorktreeInput {
                    path: "/repo/vibevalley".into(),
                    branch: Some("main".into()),
                    main: true,
                },
                SidebarWorktreeInput {
                    path: "/repo/wt/worktree-agent-abcdef1234".into(),
                    branch: Some("worktree-agent-abcdef1234".into()),
                    main: false,
                },
            ]),
        }];
        let nodes = project_sidebar_tree(&projects, &[], &[], &[], None, "/repo/wt/worktree-agent-abcdef1234");
        assert_eq!(nodes.len(), 1);
        assert!(nodes[0].active);
        assert_eq!(nodes[0].groups.len(), 2);
        assert!(nodes[0].groups[0].is_main);
        assert!(!nodes[0].groups[0].active);
        assert!(nodes[0].groups[1].active);
        assert_eq!(nodes[0].groups[1].short_hash.as_deref(), Some("abcdef12"));
    }

    #[test]
    fn regression_project_sidebar_tree_order_stays_stable_when_opening_repo_and_uses_summary_branch() {
        let mk_repo = |name: &str, path: &str, branch: Option<&str>| RepoSummary {
            name: name.into(),
            path: path.into(),
            git: true,
            external: false,
            last: None,
            branch: branch.map(str::to_owned),
            max_sessions: 4,
            pull_request: vibevalley_protocol::PullRequestCapability {
                available: false,
                reason: String::new(),
            },
            health: None,
        };
        let vv_repos = vec![
            mk_repo("gamma", "/work/gamma", Some("feat/gamma")),
            mk_repo("Alpha", "/work/alpha", Some("main")),
            mk_repo("beta", "/work/beta", Some("dev")),
        ];

        // Before clicking/opening any repo, order is canonical alphabetical and branches are already present.
        let before = project_sidebar_tree(&[], &vv_repos, &[], &[], None, "");
        let before_paths: Vec<&str> = before.iter().map(|n| n.path.as_str()).collect();
        assert_eq!(before_paths, vec!["/work/alpha", "/work/beta", "/work/gamma"]);
        assert_eq!(before[0].branch.as_deref(), Some("main"));
        assert_eq!(before[1].branch.as_deref(), Some("dev"));
        assert_eq!(before[2].branch.as_deref(), Some("feat/gamma"));
        assert_eq!(before[2].groups[0].label, "feat/gamma");

        // Opening the last repo ("gamma") into host projects must NOT jump it to the top.
        let opened = vec![SidebarProjectInput {
            id: 7,
            name: "gamma".into(),
            path: "/work/gamma".into(),
            main_root: None,
            branch: Some("feat/gamma".into()),
            worktrees: None,
        }];
        let after = project_sidebar_tree(&opened, &vv_repos, &[], &[], None, "/work/gamma");
        let after_paths: Vec<&str> = after.iter().map(|n| n.path.as_str()).collect();
        assert_eq!(after_paths, before_paths);
        assert!(after[2].active);
        assert_eq!(after[2].project_id, Some(7));
    }
}
