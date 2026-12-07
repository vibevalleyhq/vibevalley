//! `host.video*` bridge handlers for the standalone directory-based `/video` Dolly workbench.

use std::path::PathBuf;

use gpui::{AppContext as _, Context};
use vibevalley_protocol::{
    HostVideoAudioTrack, HostVideoDefaultRoot, HostVideoEngineKind, HostVideoExportFramePayload, HostVideoExportMp4Payload, HostVideoExportResult,
    HostVideoFileContent, HostVideoFileKind, HostVideoInitPayload, HostVideoProject, HostVideoProjectFile, HostVideoProjectSummary, HostVideoReadFilePayload,
    HostVideoScanPayload, HostVideoSceneEntry, HostVideoWriteFilePayload, HostVideoWriteResult, host_ops,
};
use vibevalley_server::gateway::bridge::{BizCode, Envelope};

use crate::hosted::Replier;
use crate::platform::video_export::{VideoMp4ExportOptions, export_project_mp4};

use super::super::Shell;
use super::reply_result;

#[derive(Debug)]
enum VideoInitError {
    MissingName,
    CreateVideosRoot { path: PathBuf, source: std::io::Error },
    Dolly(v_dolly::DollyError),
}

impl std::fmt::Display for VideoInitError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::MissingName => f.write_str("project name is required"),
            Self::CreateVideosRoot { path, source } => write!(f, "failed to create videos root {}: {source}", path.display()),
            Self::Dolly(err) => write!(f, "{err}"),
        }
    }
}

impl std::error::Error for VideoInitError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::CreateVideosRoot { source, .. } => Some(source),
            Self::Dolly(err) => Some(err),
            Self::MissingName => None,
        }
    }
}

fn map_file_kind(kind: v_dolly::DollyProjectFileKind) -> HostVideoFileKind {
    match kind {
        v_dolly::DollyProjectFileKind::Manifest => HostVideoFileKind::Manifest,
        v_dolly::DollyProjectFileKind::Script => HostVideoFileKind::Script,
        v_dolly::DollyProjectFileKind::Spec => HostVideoFileKind::Spec,
        v_dolly::DollyProjectFileKind::Audio => HostVideoFileKind::Audio,
        v_dolly::DollyProjectFileKind::Asset => HostVideoFileKind::Asset,
        v_dolly::DollyProjectFileKind::Other => HostVideoFileKind::Other,
    }
}

fn map_engine_kind(kind: v_dolly::DollyProjectEngineKind) -> HostVideoEngineKind {
    match kind {
        v_dolly::DollyProjectEngineKind::Standalone => HostVideoEngineKind::Standalone,
        v_dolly::DollyProjectEngineKind::DollyTsx => HostVideoEngineKind::DollyTsx,
    }
}

fn map_snapshot(snap: v_dolly::DollyProjectSnapshot) -> HostVideoProject {
    HostVideoProject {
        root: snap.root,
        name: snap.name,
        has_manifest: snap.has_manifest,
        engine_kind: map_engine_kind(snap.engine_kind),
        width: snap.manifest.width,
        height: snap.manifest.height,
        fps: snap.manifest.fps,
        duration_secs: snap.manifest.duration_secs,
        entry: snap.manifest.entry,
        active_entry: snap.active_entry,
        audio_wav: snap.audio_wav,
        scenes: snap
            .manifest
            .scenes
            .into_iter()
            .map(|s| HostVideoSceneEntry {
                id: s.id,
                label: s.label,
                file: s.file,
                start_secs: s.start_secs,
                duration_secs: s.duration_secs,
            })
            .collect(),
        audio_tracks: snap
            .manifest
            .audio_tracks
            .into_iter()
            .map(|a| HostVideoAudioTrack {
                id: a.id,
                label: a.label,
                file: a.file,
                start_secs: a.start_secs,
                gain: a.gain,
            })
            .collect(),
        files: snap
            .files
            .into_iter()
            .map(|f| HostVideoProjectFile {
                path: f.path,
                name: f.name,
                kind: map_file_kind(f.kind),
                bytes: f.bytes,
                modified_ms: f.modified_ms,
            })
            .collect(),
    }
}

impl Shell {
    pub(super) fn host_video_default_root(&self, reply: Replier, cx: &mut Context<Self>) {
        Self::bg(
            cx,
            move || {
                let videos_root = crate::platform::env::videos_root();
                let mut seen = std::collections::HashSet::new();
                let mut projects: Vec<HostVideoProjectSummary> = v_dolly::list_projects_in_dir(&videos_root)
                    .into_iter()
                    .map(|p| {
                        seen.insert(p.root.clone());
                        HostVideoProjectSummary {
                            root: p.root,
                            name: p.name,
                            has_manifest: p.has_manifest,
                            modified_ms: p.modified_ms,
                        }
                    })
                    .collect();

                // Surface real Dolly TSX projects (starting with `P932-asset-code`) from the Dolly checkout.
                for repo_proj in v_dolly::engine::discover_repo_projects().into_iter().take(12) {
                    let canon = std::fs::canonicalize(&repo_proj).unwrap_or(repo_proj);
                    let root_str = canon.display().to_string();
                    if !seen.insert(root_str.clone()) {
                        continue;
                    }
                    let name = canon.file_name().and_then(|s| s.to_str()).unwrap_or("Dolly Project").to_owned();
                    let modified_ms = std::fs::metadata(&canon)
                        .ok()
                        .and_then(|m| m.modified().ok())
                        .and_then(|t| t.duration_since(std::time::UNIX_EPOCH).ok())
                        .map_or(0, |d| d.as_millis() as u64);
                    projects.push(HostVideoProjectSummary {
                        root: root_str,
                        name,
                        has_manifest: true,
                        modified_ms,
                    });
                }

                HostVideoDefaultRoot {
                    root: videos_root.display().to_string(),
                    projects,
                }
            },
            move |_, result, _| reply.send(Envelope::answer::<host_ops::VideoDefaultRoot>(result)),
        );
    }

    pub(super) fn host_video_scan(&self, req: HostVideoScanPayload, reply: Replier, cx: &mut Context<Self>) {
        let root = PathBuf::from(req.root);
        Self::bg(
            cx,
            move || v_dolly::scan_project_dir(&root).map(map_snapshot),
            move |_, result, _| reply_result::<host_ops::VideoScan, _>(reply, BizCode::InvalidInput, result),
        );
    }

    pub(super) fn host_video_init(&self, req: HostVideoInitPayload, reply: Replier, cx: &mut Context<Self>) {
        let explicit_root = req.root.map(|s| s.trim().to_owned()).filter(|s| !s.is_empty());
        let name = req.name.map(|s| s.trim().to_owned()).filter(|s| !s.is_empty());
        Self::bg(
            cx,
            move || -> Result<HostVideoProject, VideoInitError> {
                let target_root = match explicit_root {
                    Some(dir) => PathBuf::from(dir),
                    None => {
                        let project_name = name.as_deref().ok_or(VideoInitError::MissingName)?;
                        let videos_root = crate::platform::env::videos_root();
                        std::fs::create_dir_all(&videos_root).map_err(|source| VideoInitError::CreateVideosRoot {
                            path: videos_root.clone(),
                            source,
                        })?;
                        v_dolly::resolve_default_project_dir(&videos_root, project_name).map_err(VideoInitError::Dolly)?
                    }
                };
                v_dolly::init_project_dir(&target_root, name.as_deref())
                    .map(map_snapshot)
                    .map_err(VideoInitError::Dolly)
            },
            move |_, result, _| reply_result::<host_ops::VideoInit, _>(reply, BizCode::InvalidInput, result),
        );
    }

    pub(super) fn host_video_read_file(&self, req: HostVideoReadFilePayload, reply: Replier, cx: &mut Context<Self>) {
        let root = PathBuf::from(req.root);
        let rel = req.path;
        Self::bg(
            cx,
            move || {
                v_dolly::read_project_file(&root, &rel).map(|content| HostVideoFileContent {
                    bytes: content.len(),
                    path: rel,
                    content,
                })
            },
            move |_, result, _| reply_result::<host_ops::VideoReadFile, _>(reply, BizCode::InvalidInput, result),
        );
    }

    pub(super) fn host_video_write_file(&self, req: HostVideoWriteFilePayload, reply: Replier, cx: &mut Context<Self>) {
        let root = PathBuf::from(req.root);
        let rel = req.path;
        let content = req.content;
        Self::bg(
            cx,
            move || v_dolly::write_project_file(&root, &rel, &content).map(|(bytes, sha256)| HostVideoWriteResult { path: rel, bytes, sha256 }),
            move |_, result, _| reply_result::<host_ops::VideoWriteFile, _>(reply, BizCode::InvalidInput, result),
        );
    }

    pub(super) fn host_video_export_frame(&self, req: HostVideoExportFramePayload, reply: Replier, cx: &mut Context<Self>) {
        let root = PathBuf::from(req.root);
        let entry = req.entry;
        let time_secs = req.time_secs;
        let dark = req.dark;
        if let Some(explicit_out) = req.out_path {
            let out_path = PathBuf::from(explicit_out);
            Self::bg(
                cx,
                move || {
                    v_dolly::export_project_frame_svg(&root, &entry, time_secs, dark, &out_path).map(|(bytes, sha256)| HostVideoExportResult {
                        saved: true,
                        out_path: Some(out_path.display().to_string()),
                        bytes,
                        sha256: Some(sha256),
                        frames: Some(1),
                        duration_secs: None,
                    })
                },
                move |_, result, _| reply_result::<host_ops::VideoExportFrame, _>(reply, BizCode::InvalidInput, result),
            );
            return;
        }
        let suggested = format!("frame-{:.2}s.svg", time_secs.max(0.0));
        let prompt = cx.prompt_for_new_path(&root, Some(&suggested));
        cx.spawn(async move |_, cx| {
            let chosen = prompt.await.ok().and_then(Result::ok).flatten();
            let Some(out_path) = chosen else {
                reply.send(Envelope::answer::<host_ops::VideoExportFrame>(HostVideoExportResult {
                    saved: false,
                    out_path: None,
                    bytes: 0,
                    sha256: None,
                    frames: None,
                    duration_secs: None,
                }));
                return;
            };
            let result = cx
                .background_spawn(async move {
                    v_dolly::export_project_frame_svg(&root, &entry, time_secs, dark, &out_path).map(|(bytes, sha256)| HostVideoExportResult {
                        saved: true,
                        out_path: Some(out_path.display().to_string()),
                        bytes,
                        sha256: Some(sha256),
                        frames: Some(1),
                        duration_secs: None,
                    })
                })
                .await;
            reply_result::<host_ops::VideoExportFrame, _>(reply, BizCode::InvalidInput, result);
        })
        .detach();
    }

    pub(super) fn host_video_export_mp4(&self, req: HostVideoExportMp4Payload, reply: Replier, cx: &mut Context<Self>) {
        let root = PathBuf::from(req.root);
        let opts = VideoMp4ExportOptions {
            entry: req.entry,
            fps: req.fps,
            width: req.width,
            height: req.height,
            dark: req.dark,
        };
        if let Some(explicit_out) = req.out_path {
            let out_path = PathBuf::from(explicit_out);
            Self::bg(
                cx,
                move || {
                    export_project_mp4(&root, opts, &out_path).map(|r| HostVideoExportResult {
                        saved: true,
                        out_path: Some(out_path.display().to_string()),
                        bytes: r.bytes,
                        sha256: Some(r.sha256),
                        frames: Some(r.frames),
                        duration_secs: Some(r.duration_secs),
                    })
                },
                move |_, result, _| reply_result::<host_ops::VideoExportMp4, _>(reply, BizCode::InvalidInput, result),
            );
            return;
        }
        let stem = root
            .file_name()
            .and_then(|s| s.to_str())
            .map(v_dolly::slugify_project_name)
            .unwrap_or_else(|| "video".to_owned());
        let suggested = format!("{stem}.mp4");
        let prompt = cx.prompt_for_new_path(&root, Some(&suggested));
        cx.spawn(async move |_, cx| {
            let chosen = prompt.await.ok().and_then(Result::ok).flatten();
            let Some(mut out_path) = chosen else {
                reply.send(Envelope::answer::<host_ops::VideoExportMp4>(HostVideoExportResult {
                    saved: false,
                    out_path: None,
                    bytes: 0,
                    sha256: None,
                    frames: None,
                    duration_secs: None,
                }));
                return;
            };
            if out_path.extension().is_none() {
                out_path.set_extension("mp4");
            }
            let result = cx
                .background_spawn(async move {
                    export_project_mp4(&root, opts, &out_path).map(|r| HostVideoExportResult {
                        saved: true,
                        out_path: Some(out_path.display().to_string()),
                        bytes: r.bytes,
                        sha256: Some(r.sha256),
                        frames: Some(r.frames),
                        duration_secs: Some(r.duration_secs),
                    })
                })
                .await;
            reply_result::<host_ops::VideoExportMp4, _>(reply, BizCode::InvalidInput, result);
        })
        .detach();
    }
}
