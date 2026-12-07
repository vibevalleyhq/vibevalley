use std::collections::{BTreeMap, BTreeSet, HashMap};
use std::future::Future;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::Duration;

use gpui::{AppContext as _, Context, Window};
use v_core::git::{Branch, Commit, GitError, LineChanges, Repo, Status, Worktree};
use v_vfs::{FsChange, Watcher};
use vibevalley_workspace::ProjectId;

use crate::hosted::frames;
use crate::shell::pane_entity::PaneEntity;

use super::super::{GitSummary, Shell};
use super::SidebarTopics;

type GitSnapshot = (
    Repo,
    Status,
    HashMap<PathBuf, &'static str>,
    Vec<Branch>,
    Vec<Worktree>,
    HashMap<PathBuf, frames::WorktreeActivity>,
    Vec<Commit>,
    Option<LineChanges>,
);

impl Shell {
    /// Reads the branch and worktrees of every project the sidebar lists.
    pub fn refresh_summaries(&mut self, cx: &mut Context<Self>) {
        self.workspace.summaries_gen = self.workspace.summaries_gen.wrapping_add(1);
        let generation = self.workspace.summaries_gen;
        let roots: Vec<(ProjectId, PathBuf)> = self.workspace.ws.projects().iter().map(|p| (p.id(), p.root().to_path_buf())).collect();
        Self::bg_tokio(
            cx,
            async move {
                const MAX_SUMMARY_CONCURRENCY: usize = 4;
                let sem = Arc::new(tokio::sync::Semaphore::new(MAX_SUMMARY_CONCURRENCY));
                let mut set = tokio::task::JoinSet::new();
                for (id, root) in roots {
                    let sem = Arc::clone(&sem);
                    set.spawn(async move {
                        let _permit = sem.acquire_owned().await.ok();
                        let Ok(Some(repo)) = Repo::discover(&root).await else { return None };
                        let (status, worktrees) = tokio::join!(repo.status(), repo.worktrees());
                        let branch = status.ok().and_then(|s| s.branch);
                        let worktrees = worktrees.unwrap_or_default();
                        Some((id, GitSummary { branch, worktrees }))
                    });
                }
                let mut out = Vec::new();
                while let Some(joined) = set.join_next().await {
                    if let Ok(Some(entry)) = joined {
                        out.push(entry);
                    }
                }
                out
            },
            move |s, read, cx| {
                if s.workspace.summaries_gen != generation {
                    return;
                }
                let next: HashMap<ProjectId, GitSummary> = read.into_iter().collect();
                if s.workspace.git_summaries != next {
                    s.workspace.git_summaries = next;
                    s.push_sidebar_topics(SidebarTopics::RAIL, cx);
                }
            },
        );
    }

    pub fn refresh_git(&mut self, id: ProjectId, cx: &mut Context<Self>) {
        let Some(pv) = self.workspace.projects.get_mut(&id) else { return };
        pv.git_gen = pv.git_gen.wrapping_add(1);
        let generation = pv.git_gen;
        pv.git_busy = true;
        let root = pv.tree.root.clone();
        Self::bg_tokio(
            cx,
            async move {
                let Some(repo) = Repo::discover(&root).await? else {
                    return Ok::<Option<GitSnapshot>, GitError>(None);
                };
                let (status_res, branches_res, worktrees_res, log_res, lines_res) =
                    tokio::join!(repo.status(), repo.branches(), repo.worktrees(), repo.log(None, 0, 50), repo.line_changes());
                let status = status_res?;
                let branches = branches_res.unwrap_or_default();
                let worktrees = worktrees_res.unwrap_or_default();
                let log = log_res.unwrap_or_default();
                let lines = lines_res.ok();
                let mut worktree_activity = HashMap::new();
                if worktrees.len() > 1 {
                    const MAX_WORKTREE_GIT_CONCURRENCY: usize = 4;
                    let build_activity = |st: Option<&Status>, log: &[Commit]| {
                        let (changed, conflicts, ahead, behind) = match st {
                            Some(s) => {
                                let conflicts = s
                                    .entries
                                    .iter()
                                    .filter(|e| e.index == v_core::git::Change::Conflicted || e.worktree == v_core::git::Change::Conflicted)
                                    .count();
                                (s.entries.len(), conflicts, s.ahead, s.behind)
                            }
                            None => (0, 0, 0, 0),
                        };
                        frames::WorktreeActivity {
                            changed,
                            conflicts,
                            ahead,
                            behind,
                            summary: log.first().map(|c| c.summary.clone()),
                        }
                    };
                    let cur_root = repo.root().to_path_buf();
                    let mut secondary_paths = Vec::new();
                    for w in &worktrees {
                        if w.path == cur_root {
                            worktree_activity.insert(w.path.clone(), build_activity(Some(&status), &log));
                        } else {
                            secondary_paths.push(w.path.clone());
                        }
                    }
                    let sem = Arc::new(tokio::sync::Semaphore::new(MAX_WORKTREE_GIT_CONCURRENCY));
                    let mut set = tokio::task::JoinSet::new();
                    for path in secondary_paths {
                        let sem = Arc::clone(&sem);
                        set.spawn(async move {
                            let _permit = sem.acquire_owned().await.ok();
                            let act = if let Ok(Some(wrepo)) = Repo::discover(&path).await {
                                let (wstatus, wlog) = tokio::join!(wrepo.status(), wrepo.log(None, 0, 1));
                                build_activity(wstatus.ok().as_ref(), &wlog.unwrap_or_default())
                            } else {
                                frames::WorktreeActivity::default()
                            };
                            (path, act)
                        });
                    }
                    while let Some(joined) = set.join_next().await {
                        if let Ok((path, act)) = joined {
                            worktree_activity.insert(path, act);
                        }
                    }
                }
                let tones = frames::path_tones(repo.root(), &status);
                Ok(Some((repo, status, tones, branches, worktrees, worktree_activity, log, lines)))
            },
            move |s, result, cx| {
                let Some(pv) = s.workspace.projects.get_mut(&id) else { return };
                if pv.git_gen != generation {
                    return;
                }
                pv.git_busy = false;
                match result {
                    Ok(Some((repo, status, tones, branches, worktrees, worktree_activity, log, lines))) => {
                        pv.tones = tones;
                        pv.repo_root = Some(repo.root().to_path_buf());
                        s.workspace.git_summaries.insert(
                            id,
                            GitSummary {
                                branch: status.branch.clone(),
                                worktrees: worktrees.clone(),
                            },
                        );
                        pv.status = Some(status);
                        pv.branches = branches;
                        pv.worktrees = worktrees;
                        pv.worktree_activity = worktree_activity;
                        pv.log = log;
                        pv.lines = lines;
                        pv.git_error = None;
                    }
                    Ok(None) => {
                        pv.status = None;
                        pv.git_error = Some("This project is not a git repository.".into());
                    }
                    Err(e) => pv.git_error = Some(e.to_string()),
                }
                s.push_sidebar(cx);
                s.reload_diffs(id, cx);
            },
        );
    }

    pub(in crate::shell) fn on_fs_changes_batch(&mut self, batches: Vec<(ProjectId, Vec<FsChange>)>, cx: &mut Context<Self>) {
        for (id, changes) in coalesce_fs_batches(batches) {
            self.on_fs_changes(id, changes, cx);
        }
    }

    pub(in crate::shell) fn on_fs_changes(&mut self, id: ProjectId, changes: Vec<FsChange>, cx: &mut Context<Self>) {
        let mut git = false;
        let mut need_dir_refresh = false;
        let mut files = BTreeSet::new();
        if let Some(pv) = self.workspace.projects.get_mut(&id) {
            for change in &changes {
                if Watcher::is_git_state_path(&change.path) {
                    git = true;
                    continue;
                }
                git = true;
                pv.tree.invalidate(&change.path);
                files.insert(change.path.clone());
            }
            need_dir_refresh = pv.tree.children.is_empty() || !files.is_empty();
        }
        if !files.is_empty() {
            for ((p, _), pane) in &self.workspace.panes {
                if *p == id {
                    match &pane.entity {
                        PaneEntity::File(viewer) => {
                            let path = viewer.read(cx).path();
                            if files.contains(path) {
                                viewer.update(cx, |v, cx| v.reload(cx));
                            }
                        }
                        PaneEntity::Detail(_) | PaneEntity::Diff(_) | PaneEntity::Hosted(_) | PaneEntity::Diorama(_) => {}
                    }
                }
            }
        }
        if need_dir_refresh && self.workspace.dir_refresh_pending.insert(id) {
            cx.spawn(async move |this, cx| {
                cx.background_executor().timer(Duration::from_millis(100)).await;
                let _ = this.update(cx, |s, cx| {
                    s.workspace.dir_refresh_pending.remove(&id);
                    s.load_dirs(id, cx);
                });
            })
            .detach();
        }
        if git && self.workspace.git_refresh_pending.insert(id) {
            // Debounced: a checkout or build touches many files at once.
            cx.spawn(async move |this, cx| {
                cx.background_executor().timer(Duration::from_millis(300)).await;
                let _ = this.update(cx, |s, cx| {
                    s.workspace.git_refresh_pending.remove(&id);
                    s.refresh_git(id, cx);
                });
            })
            .detach();
        }
    }

    pub(in crate::shell) fn reload_diffs(&mut self, id: ProjectId, cx: &mut Context<Self>) {
        for ((p, _), pane) in &self.workspace.panes {
            if *p == id
                && let PaneEntity::Diff(view) = &pane.entity
            {
                view.update(cx, |v, cx| v.reload(cx));
            }
        }
        if self.workspace.ws.active_id() == Some(id) {
            self.chrome.code_viewport_registry.reload_active_diff(cx);
        }
    }

    pub(in crate::shell) fn git_sync_op(&mut self, pull: bool, cx: &mut Context<Self>) {
        let Some(id) = self.workspace.ws.active_id() else { return };
        let Some(pv) = self.workspace.projects.get_mut(&id) else { return };
        pv.git_busy = true;
        pv.git_error = None;
        let root = pv.tree.root.clone();
        self.push_sidebar(cx);
        Self::bg_tokio(
            cx,
            async move {
                let Some(repo) = Repo::discover(&root).await? else {
                    return Err::<i64, GitError>(GitError::NotARepo(root));
                };
                if pull {
                    repo.pull().await?;
                } else {
                    repo.fetch().await?;
                }
                let now_ms = v_core::time::now_ms();
                Ok(now_ms)
            },
            move |s, result, cx| {
                if let Some(pv) = s.workspace.projects.get_mut(&id) {
                    pv.git_busy = false;
                    match result {
                        Ok(ts) => {
                            pv.last_fetched_at = Some(ts);
                            pv.git_error = None;
                        }
                        Err(err) => {
                            pv.git_error = Some(err.to_string());
                        }
                    }
                }
                s.refresh_git(id, cx);
            },
        );
    }

    pub(in crate::shell) fn add_worktree(&mut self, branch: String, window: &mut Window, cx: &mut Context<Self>) {
        let branch = branch.trim().to_string();
        if branch.is_empty() {
            return;
        }
        let Some(active_id) = self.workspace.ws.active_id() else { return };
        let Some(pv) = self.workspace.projects.get(&active_id) else { return };
        let main_root = pv
            .worktrees
            .iter()
            .find(|w| w.is_main)
            .map(|w| w.path.clone())
            .or_else(|| pv.repo_root.clone())
            .unwrap_or_else(|| pv.tree.root.clone());
        let repo_name = main_root.file_name().map(|n| n.to_string_lossy().into_owned()).unwrap_or_else(|| "repo".into());
        let slug: String = branch
            .chars()
            .map(|c| if c.is_ascii_alphanumeric() || c == '-' || c == '_' { c } else { '-' })
            .collect();
        let target_dir = main_root
            .parent()
            .unwrap_or_else(|| Path::new("/tmp"))
            .join(".worktrees")
            .join(format!("{repo_name}-{slug}"));
        if let Some(pv) = self.workspace.projects.get_mut(&active_id) {
            pv.git_busy = true;
            pv.git_error = None;
        }
        self.push_sidebar(cx);
        let window_handle = window.window_handle();
        cx.spawn(async move |this, cx| {
            let result = v_core::rt::current_or_global_handle()
                .spawn(async move {
                    if let Some(parent) = target_dir.parent() {
                        v_core::fs::create_dir_all(parent).await.map_err(|e| GitError::Io(e.to_string()))?;
                    }
                    let Some(repo) = Repo::discover(&main_root).await? else {
                        return Err(GitError::NotARepo(main_root));
                    };
                    let created = repo.worktree_add(&target_dir, &branch, None).await?;
                    Ok::<PathBuf, GitError>(created.root().to_path_buf())
                })
                .await
                .unwrap_or_else(|e| Err(GitError::Io(e.to_string())));
            let _ = cx.update_window(window_handle, |_, window, cx| {
                let _ = this.update(cx, |s, cx| match result {
                    Ok(new_path) => {
                        s.refresh_summaries(cx);
                        if let Some(id) = s.workspace.ws.active_id() {
                            s.refresh_git(id, cx);
                        }
                        s.activate_path(new_path, window, cx, |_, _, _| {});
                    }
                    Err(e) => {
                        if let Some(pv) = s.workspace.projects.get_mut(&active_id) {
                            pv.git_busy = false;
                            pv.git_error = Some(e.to_string());
                        }
                        s.push_sidebar(cx);
                    }
                });
            });
        })
        .detach();
    }

    pub(in crate::shell) fn remove_worktree(&mut self, path: PathBuf, force: bool, window: &mut Window, cx: &mut Context<Self>) {
        let Some(active_id) = self.workspace.ws.active_id() else { return };
        let Some(pv) = self.workspace.projects.get(&active_id) else { return };
        let main_root = pv
            .worktrees
            .iter()
            .find(|w| w.is_main)
            .map(|w| w.path.clone())
            .or_else(|| pv.repo_root.clone())
            .unwrap_or_else(|| pv.tree.root.clone());
        // Never remove the main worktree.
        if path == main_root {
            return;
        }
        // If the removed worktree is open as a workspace project, close it first and switch to the main repo.
        let closing_id = self.workspace.ws.projects().iter().find(|p| p.info.path == path).map(|p| p.info.id);
        if let Some(cid) = closing_id {
            if self.workspace.ws.active_id() == Some(cid) {
                self.activate_path(main_root.clone(), window, cx, |_, _, _| {});
            }
            self.close_project(cid, cx);
        }
        let target_id = self.workspace.ws.active_id().unwrap_or(active_id);
        if let Some(pv) = self.workspace.projects.get_mut(&target_id) {
            pv.git_busy = true;
            pv.git_error = None;
        }
        self.push_sidebar(cx);
        Self::bg_tokio(
            cx,
            async move {
                let Some(repo) = Repo::discover(&main_root).await? else {
                    return Err::<(), GitError>(GitError::NotARepo(main_root));
                };
                repo.worktree_remove(&path, force).await
            },
            move |s, result, cx| {
                if let Err(e) = result {
                    if let Some(pv) = s.workspace.projects.get_mut(&target_id) {
                        pv.git_busy = false;
                        pv.git_error = Some(e.to_string());
                    }
                    s.push_sidebar(cx);
                    return;
                }
                s.refresh_summaries(cx);
                if let Some(id) = s.workspace.ws.active_id() {
                    s.refresh_git(id, cx);
                }
            },
        );
    }

    pub(in crate::shell) fn git_op<F, Fut>(&mut self, op: F, cx: &mut Context<Self>)
    where
        F: FnOnce(Repo) -> Fut + Send + 'static,
        Fut: Future<Output = v_core::git::Result<()>> + Send + 'static,
    {
        let Some(id) = self.workspace.ws.active_id() else { return };
        let Some(root) = self.workspace.projects.get(&id).map(|p| p.repo_root.clone().unwrap_or(p.tree.root.clone())) else {
            return;
        };
        Self::bg_tokio(
            cx,
            async move {
                let repo = Repo::discover(&root).await?.ok_or(GitError::NotARepo(root))?;
                op(repo).await
            },
            move |s, result, cx| {
                if let Err(e) = result
                    && let Some(pv) = s.workspace.projects.get_mut(&id)
                {
                    pv.git_error = Some(e.to_string());
                }
                s.refresh_git(id, cx);
            },
        );
    }
}

pub(super) fn coalesce_fs_batches(batches: Vec<(ProjectId, Vec<FsChange>)>) -> Vec<(ProjectId, Vec<FsChange>)> {
    let mut by_project: BTreeMap<ProjectId, BTreeMap<PathBuf, FsChange>> = BTreeMap::new();
    for (id, changes) in batches {
        let map = by_project.entry(id).or_default();
        for change in changes {
            map.insert(change.path.clone(), change);
        }
    }
    by_project.into_iter().map(|(id, map)| (id, map.into_values().collect())).collect()
}
