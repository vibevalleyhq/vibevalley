//! `note.export.html`: a `doc` note as one self-contained, print-ready HTML file under `<home>/exports/`.

use std::path::{Path, PathBuf};

use tokio::io::AsyncWriteExt;
use vibevalley_core::note::doc::parse_doc_document;
use vibevalley_export::{DocHtmlInput, render_doc_html};
use vibevalley_i18n::t;
use vibevalley_protocol::{ApiError, BizCode, NoteExportHtmlRequest, NoteExportHtmlResult, NoteType};

use super::{Manager, note_type_of, q, refused};

fn sanitize_export_stem(id: &str) -> String {
    let cleaned: String = id
        .chars()
        .map(|c| if c.is_ascii_alphanumeric() || matches!(c, '-' | '_') { c } else { '_' })
        .collect();
    if cleaned.is_empty() { "note".to_owned() } else { cleaned }
}

async fn write_atomic_async(target: &Path, bytes: &[u8]) -> Result<(), ApiError> {
    let parent = target
        .parent()
        .ok_or_else(|| ApiError::new(BizCode::InternalError, "export target missing parent dir"))?;
    tokio::fs::create_dir_all(parent).await.map_err(q)?;
    let tmp = parent.join(format!(".tmp-{}", uuid::Uuid::now_v7()));
    {
        let mut f = tokio::fs::OpenOptions::new().write(true).create_new(true).open(&tmp).await.map_err(q)?;
        f.write_all(bytes).await.map_err(q)?;
        f.sync_all().await.map_err(q)?;
    }
    if let Err(err) = tokio::fs::rename(&tmp, target).await {
        let _ = tokio::fs::remove_file(&tmp).await;
        return Err(q(err));
    }
    Ok(())
}

pub(super) async fn export_html_async(mgr: &Manager, req: &NoteExportHtmlRequest) -> Result<NoteExportHtmlResult, ApiError> {
    if req.version.is_none() {
        mgr.flush_pending_writes_async(&req.id).await;
    }

    let row = mgr.row_async(&req.id).await?;
    let ty = note_type_of(&row.note_type)?;
    if ty != NoteType::Doc {
        return Err(refused(format!("note `{}` is `{}`, expected `doc`", row.id, ty.as_str())));
    }

    let storage_id = match req.version {
        Some(ver) => {
            let v = mgr.ctx.service.note.version(&row.id, ver).await.map_err(q)?.ok_or_else(|| {
                ApiError::new(
                    BizCode::NoteNotFound,
                    t(
                        "server.note.noVersion",
                        &[("title", row.title.as_str().into()), ("version", ver.into()), ("latest", row.version.into())],
                    ),
                )
            })?;
            Some(v.storage_id)
        }
        None => None,
    };

    let doc_file = mgr
        .storage
        .note
        .read_file_async(&row.id, &row.title, "structure/doc.json", storage_id.as_deref())
        .await?;
    let doc = parse_doc_document(&doc_file.content).map_err(refused)?;

    let live_note_dir = mgr.storage.note.note_dir(&row.id);
    let note_dir = match storage_id.as_deref() {
        Some(sid) => mgr.storage.note.snapshot_dir(&row.id, sid),
        None => live_note_dir.clone(),
    };
    let cover = mgr.storage.note.cover_async(&row.id).await;
    let cover_path = cover.as_ref().map(|c| PathBuf::from(&c.path)).filter(|p| p.is_file());
    let cover_focal_y = cover.as_ref().and_then(|c| c.focal_y).map(|n| n.0);

    let preset = req.preset.unwrap_or_default();
    let include_speaker_notes = req.include_speaker_notes.unwrap_or(false);
    let print = req.print.unwrap_or(false);
    let title = row.title.clone();

    let html = crate::log::spawn_blocking_traced(move || {
        render_doc_html(&DocHtmlInput {
            title: &title,
            blocks: &doc.blocks,
            note_dir: Some(&note_dir),
            cover_path: cover_path.as_deref(),
            cover_focal_y,
            preset,
            include_speaker_notes,
            print,
        })
    })
    .await
    .map_err(|e| ApiError::new(BizCode::InternalError, format!("html export worker failed: {e}")))?;

    let home_dir = live_note_dir
        .parent()
        .and_then(|p| p.parent())
        .map(Path::to_path_buf)
        .unwrap_or_else(std::env::temp_dir);
    let filename = format!("{}_{}.html", sanitize_export_stem(&row.id), preset.as_str());
    let out_path = home_dir.join("exports").join(&filename);
    write_atomic_async(&out_path, html.as_bytes()).await?;

    let canonical_out = tokio::fs::canonicalize(&out_path).await.unwrap_or(out_path);
    Ok(NoteExportHtmlResult {
        path: canonical_out.to_string_lossy().into_owned(),
        url: format!("/api/v1/note/{}/export.html?preset={}", row.id, preset.as_str()),
        filename,
        bytes: html.len() as u64,
    })
}
