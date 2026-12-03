use std::path::{Path, PathBuf};

use gpui::{AnyWindowHandle, AppContext as _, AsyncApp, Context, PathPromptOptions, WeakEntity, Window};
use vibevalley_protocol::{
    HostCodeCommitFilesPayload, HostCodeSearchFilesPayload, HostGitFileRow, HostOpenFilePayload, HostPaletteFileMatch, HostReadFilePayload,
    HostSaveFilePayload, HostSavedFile, host_ops,
};
use vibevalley_server::gateway::bridge::{BizCode, Envelope, refusal};

use crate::host::percent_decode;
use crate::hosted::Replier;

use super::super::Shell;
use super::reply_result;

impl Shell {
    pub(super) fn host_reveal(&self, path: String, cx: &mut Context<Self>) -> Envelope {
        if !path.starts_with('/') {
            return refusal(BizCode::InvalidInput, "reveal takes an absolute path");
        }
        let path = PathBuf::from(path);
        Self::bg(cx, move || crate::host::reveal(&path), |_, _, _| {});
        Envelope::void()
    }

    pub(super) fn host_open_file(&self, req: HostOpenFilePayload, reply: Replier, window: &mut Window, cx: &mut Context<Self>) {
        if let Some(worktree) = req.worktree {
            self.open_worktree_file(worktree, req.path, reply, window, cx);
            return;
        }
        self.open_system_file(req.path, reply, cx);
    }

    fn open_worktree_file(&self, worktree: String, rel: String, reply: Replier, window: &mut Window, cx: &mut Context<Self>) {
        let window_handle = window.window_handle();
        cx.spawn(async move |this, cx| {
            let resolved = cx
                .background_spawn(async move { crate::host::worktree_file(Path::new(&worktree), Path::new(&rel)).ok_or(rel) })
                .await;
            match resolved {
                Ok((root, file)) => apply_worktree_open(this, root, file, reply, window_handle, cx),
                Err(missing) => {
                    reply.send(refusal(
                        BizCode::Refused,
                        vibevalley_i18n::t("desktop.files.missingInWorktree", &[("path", missing.into())]),
                    ));
                }
            }
        })
        .detach();
    }

    fn open_system_file(&self, path: String, reply: Replier, cx: &mut Context<Self>) {
        // Opens a file in the system's default app (a PDF, a picture).
        if !path.starts_with('/') {
            reply.send(refusal(BizCode::InvalidInput, "openFile takes the absolute path of an existing file"));
            return;
        }
        let path = PathBuf::from(path);
        Self::bg(
            cx,
            move || open_existing_system_file(&path),
            move |_, result, _| {
                reply.send(match result {
                    Ok(()) => Envelope::void(),
                    Err(()) => refusal(BizCode::InvalidInput, "openFile takes the absolute path of an existing file"),
                });
            },
        );
    }

    pub(super) fn host_pick_file(&self, reply: Replier, cx: &mut Context<Self>) {
        let chosen = cx.prompt_for_paths(PathPromptOptions {
            files: true,
            directories: false,
            multiple: false,
            prompt: None,
        });
        cx.spawn(async move |_, cx| {
            let result = match extract_picked_path(chosen.await) {
                Ok(Some(path)) => cx.background_spawn(async move { crate::host::file_info(&path) }).await.map(Some),
                Ok(None) => Ok(None),
                Err(error) => Err(error),
            };
            reply_result::<host_ops::PickFile>(reply, BizCode::Refused, result);
        })
        .detach();
    }

    pub(super) fn host_pick_folder(&self, reply: Replier, cx: &mut Context<Self>) {
        let chosen = cx.prompt_for_paths(PathPromptOptions {
            files: false,
            directories: true,
            multiple: false,
            prompt: None,
        });
        cx.spawn(async move |_, cx| {
            let result = match extract_picked_path(chosen.await) {
                Ok(Some(path)) => cx.background_spawn(async move { crate::host::folder_info(&path) }).await.map(Some),
                Ok(None) => Ok(None),
                Err(error) => Err(error),
            };
            reply_result::<host_ops::PickFolder>(reply, BizCode::Refused, result);
        })
        .detach();
    }

    pub(super) fn host_save_file(&self, req: HostSaveFilePayload, reply: Replier, cx: &mut Context<Self>) {
        let source = PathBuf::from(req.path);
        if !source.is_absolute() {
            reply.send(refusal(BizCode::InvalidInput, "saveFile requires an absolute path to a regular file"));
            return;
        }
        let requested_name = req.name.filter(|n| !n.is_empty() && !n.contains('/') && !n.contains('\\'));
        cx.spawn(async move |_, cx| {
            let probe = source.clone();
            if !cx.background_spawn(async move { probe.is_file() }).await {
                reply.send(refusal(BizCode::InvalidInput, "saveFile requires an absolute path to a regular file"));
                return;
            }
            let directory = std::env::var_os("HOME").map(PathBuf::from).unwrap_or_else(std::env::temp_dir);
            let chosen = cx.update(|cx| {
                let name = requested_name.as_deref().or_else(|| source.file_name().and_then(|s| s.to_str()));
                cx.prompt_for_new_path(&directory, name)
            });
            let result = match extract_new_path(chosen.await) {
                Ok(Some(target)) => cx.background_spawn(async move { crate::host::copy_file(&source, &target).map(|_| true) }).await,
                Ok(None) => Ok(false),
                Err(error) => Err(error),
            };
            reply_result::<host_ops::SaveFile>(reply, BizCode::Refused, result.map(|saved| HostSavedFile { saved }));
        })
        .detach();
    }

    // A file the user dropped on a view: nsh gives views file: URLs and no way to read them.
    pub(super) fn host_read_file(&self, req: HostReadFilePayload, reply: Replier, cx: &mut Context<Self>) {
        let path = req.path.strip_prefix("file://").unwrap_or(&req.path);
        let path = percent_decode(path);
        if !path.starts_with('/') {
            reply.send(refusal(BizCode::InvalidInput, "readFile takes an absolute path or a file: URL"));
            return;
        }
        let path = PathBuf::from(path);
        Self::bg(
            cx,
            move || crate::host::read_file(&path),
            move |_, result, _| reply_result::<host_ops::ReadFile>(reply, BizCode::InvalidInput, result),
        );
    }

    pub(super) fn host_code_commit_files(&self, req: HostCodeCommitFilesPayload, reply: Replier, cx: &mut Context<Self>) {
        let Some(root) = self.workspace.ws.active().map(|p| p.root().to_path_buf()) else {
            reply.send(Envelope::answer::<host_ops::CodeCommitFiles>(Vec::new()));
            return;
        };
        let commit_id = req.commit_id;
        Self::bg(
            cx,
            move || -> Result<Vec<HostGitFileRow>, String> {
                let Some(repo) = vibevalley_git::Repo::discover_blocking(&root).map_err(|e| e.to_string())? else {
                    return Ok(Vec::new());
                };
                let files = repo.commit_files_blocking(&commit_id).map_err(|e| e.to_string())?;
                Ok(files
                    .into_iter()
                    .map(|f| {
                        let (code, tone) = match f.change {
                            vibevalley_git::Change::Added => ("A", "added"),
                            vibevalley_git::Change::Deleted => ("D", "deleted"),
                            vibevalley_git::Change::Renamed => ("R", "renamed"),
                            vibevalley_git::Change::Copied => ("C", "added"),
                            vibevalley_git::Change::Conflicted => ("U", "conflicted"),
                            vibevalley_git::Change::Untracked => ("?", "untracked"),
                            _ => ("M", "modified"),
                        };
                        HostGitFileRow {
                            path: f.path.to_string_lossy().into_owned(),
                            code: code.to_string(),
                            tone: tone.to_string(),
                        }
                    })
                    .collect())
            },
            move |_, result, _| reply_result::<host_ops::CodeCommitFiles>(reply, BizCode::Refused, result),
        );
    }

    pub(super) fn host_code_search_files(&self, req: HostCodeSearchFilesPayload, reply: Replier, cx: &mut Context<Self>) {
        let Some(active_id) = self.workspace.ws.active_id() else {
            reply.send(Envelope::answer::<host_ops::CodeSearchFiles>(Vec::new()));
            return;
        };
        let Some(index) = self.workspace.projects.get(&active_id).and_then(|pv| pv.index.clone()) else {
            reply.send(Envelope::answer::<host_ops::CodeSearchFiles>(Vec::new()));
            return;
        };
        let query = req.query;
        Self::bg(
            cx,
            move || {
                let hits = index.query(&query, 80);
                hits.into_iter()
                    .map(|m| {
                        let id = m.path.to_string_lossy().into_owned();
                        let label = m
                            .path
                            .file_name()
                            .map(|n| n.to_string_lossy().into_owned())
                            .unwrap_or_else(|| id.clone());
                        let detail = m
                            .path
                            .parent()
                            .map(|p| p.to_string_lossy().into_owned())
                            .unwrap_or_default();
                        HostPaletteFileMatch {
                            id,
                            label,
                            detail,
                            indices: m.indices,
                        }
                    })
                    .collect::<Vec<_>>()
            },
            move |_, matches, _| {
                reply.send(Envelope::answer::<host_ops::CodeSearchFiles>(matches));
            },
        );
    }
}

fn open_existing_system_file(path: &Path) -> Result<(), ()> {
    if !path.exists() {
        return Err(());
    }
    if let Err(e) = crate::host::open(path) {
        tracing::warn!(path = %path.display(), error = %e, "failed to open system file");
    }
    Ok(())
}

fn apply_worktree_open(this: WeakEntity<Shell>, root: PathBuf, file: PathBuf, reply: Replier, window_handle: AnyWindowHandle, cx: &mut AsyncApp) {
    let _ = cx.update_window(window_handle, |_, window, cx| {
        let _ = this.update(cx, |shell, cx| {
            shell.with_project_at(root, window, cx, move |s, id, window, cx| {
                reply.send(match id {
                    Ok(id) => {
                        s.activate_project(id, window, cx);
                        s.open_file(file, None, window, cx);
                        Envelope::void()
                    }
                    Err(why) => refusal(BizCode::Refused, why),
                });
            });
        });
    });
}

fn extract_picked_path<E1: ToString, E2: ToString>(outcome: Result<Result<Option<Vec<PathBuf>>, E1>, E2>) -> Result<Option<PathBuf>, String> {
    match outcome {
        Ok(Ok(Some(paths))) => Ok(paths.into_iter().next()),
        Ok(Ok(None)) => Ok(None),
        Ok(Err(error)) => Err(error.to_string()),
        Err(error) => Err(error.to_string()),
    }
}

fn extract_new_path<E1: ToString, E2: ToString>(outcome: Result<Result<Option<PathBuf>, E1>, E2>) -> Result<Option<PathBuf>, String> {
    match outcome {
        Ok(Ok(path)) => Ok(path),
        Ok(Err(error)) => Err(error.to_string()),
        Err(error) => Err(error.to_string()),
    }
}
