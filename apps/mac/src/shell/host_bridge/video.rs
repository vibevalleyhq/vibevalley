//! `host.video*` bridge handlers for the standalone directory-based `/video` Dolly workbench.

use std::path::PathBuf;

use gpui::{AppContext as _, Context};
use vibevalley_protocol::{
    HostVideoAudioTrack, HostVideoExportFramePayload, HostVideoExportResult, HostVideoFileContent, HostVideoFileKind, HostVideoInitPayload, HostVideoProject,
    HostVideoProjectFile, HostVideoReadFilePayload, HostVideoScanPayload, HostVideoSceneEntry, HostVideoWriteFilePayload, HostVideoWriteResult, host_ops,
};
use vibevalley_server::gateway::bridge::BizCode;

use crate::hosted::Replier;

use super::super::Shell;
use super::reply_result;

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

fn map_snapshot(snap: v_dolly::DollyProjectSnapshot) -> HostVideoProject {
    HostVideoProject {
        root: snap.root,
        name: snap.name,
        has_manifest: snap.has_manifest,
        width: snap.manifest.width,
        height: snap.manifest.height,
        fps: snap.manifest.fps,
        duration_secs: snap.manifest.duration_secs,
        entry: snap.manifest.entry,
        active_entry: snap.active_entry,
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
    pub(super) fn host_video_scan(&self, req: HostVideoScanPayload, reply: Replier, cx: &mut Context<Self>) {
        let root = PathBuf::from(req.root);
        Self::bg(
            cx,
            move || v_dolly::scan_project_dir(&root).map(map_snapshot),
            move |_, result, _| reply_result::<host_ops::VideoScan>(reply, BizCode::InvalidInput, result),
        );
    }

    pub(super) fn host_video_init(&self, req: HostVideoInitPayload, reply: Replier, cx: &mut Context<Self>) {
        let root = PathBuf::from(req.root);
        let name = req.name;
        Self::bg(
            cx,
            move || v_dolly::init_project_dir(&root, name.as_deref()).map(map_snapshot),
            move |_, result, _| reply_result::<host_ops::VideoInit>(reply, BizCode::InvalidInput, result),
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
            move |_, result, _| reply_result::<host_ops::VideoReadFile>(reply, BizCode::InvalidInput, result),
        );
    }

    pub(super) fn host_video_write_file(&self, req: HostVideoWriteFilePayload, reply: Replier, cx: &mut Context<Self>) {
        let root = PathBuf::from(req.root);
        let rel = req.path;
        let content = req.content;
        Self::bg(
            cx,
            move || v_dolly::write_project_file(&root, &rel, &content).map(|(bytes, sha256)| HostVideoWriteResult { path: rel, bytes, sha256 }),
            move |_, result, _| reply_result::<host_ops::VideoWriteFile>(reply, BizCode::InvalidInput, result),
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
                    })
                },
                move |_, result, _| reply_result::<host_ops::VideoExportFrame>(reply, BizCode::InvalidInput, result),
            );
            return;
        }
        let suggested = format!("frame-{:.2}s.svg", time_secs.max(0.0));
        let prompt = cx.prompt_for_new_path(&root, Some(&suggested));
        cx.spawn(async move |_, cx| {
            let chosen = prompt.await.ok().and_then(Result::ok).flatten();
            let Some(out_path) = chosen else {
                reply_result::<host_ops::VideoExportFrame>(
                    reply,
                    BizCode::InvalidInput,
                    Ok(HostVideoExportResult {
                        saved: false,
                        out_path: None,
                        bytes: 0,
                        sha256: None,
                    }),
                );
                return;
            };
            let result = cx
                .background_spawn(async move {
                    v_dolly::export_project_frame_svg(&root, &entry, time_secs, dark, &out_path).map(|(bytes, sha256)| HostVideoExportResult {
                        saved: true,
                        out_path: Some(out_path.display().to_string()),
                        bytes,
                        sha256: Some(sha256),
                    })
                })
                .await;
            reply_result::<host_ops::VideoExportFrame>(reply, BizCode::InvalidInput, result);
        })
        .detach();
    }
}
