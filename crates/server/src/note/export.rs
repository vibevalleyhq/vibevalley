//! `note.export.html`: a `doc` note as one self-contained, print-ready HTML file under `<home>/exports/`.

use std::path::{Path, PathBuf};

use vibevalley_export::{DocHtmlInput, render_doc_html};
use vibevalley_note::doc::parse_doc_document;
use vibevalley_protocol::{ApiError, NoteExportHtmlRequest, NoteExportHtmlResult, NoteType};

use super::{Manager, q, refused};
use crate::context::ApiResultExt as _;

fn sanitize_export_stem(id: &str) -> String {
    let cleaned: String = id
        .chars()
        .map(|c| if c.is_ascii_alphanumeric() || matches!(c, '-' | '_') { c } else { '_' })
        .collect();
    if cleaned.is_empty() { "note".to_owned() } else { cleaned }
}

async fn write_atomic_async(target: &Path, bytes: &[u8]) -> Result<(), ApiError> {
    vibevalley_kit::fs::write_atomic(target, bytes).await.map_err(q)
}

pub(super) async fn export_html_async(mgr: &Manager, req: &NoteExportHtmlRequest) -> Result<NoteExportHtmlResult, ApiError> {
    let (row, storage_id) = mgr.resolve_export_source_async(&req.id, req.version).await?;
    let ty = row.note_type;
    if ty != NoteType::Doc {
        return Err(refused(format!("note `{}` is `{}`, expected `doc`", row.id, ty.as_str())));
    }

    let doc_file = mgr
        .storage
        .read_file_async(&row.id, &row.title, "structure/doc.json", storage_id.as_deref())
        .await?;
    let doc = parse_doc_document(&doc_file.content).map_err(refused)?;

    let live_note_dir = mgr.storage.note_dir(&row.id);
    let note_dir = match storage_id.as_deref() {
        Some(sid) => mgr.storage.snapshot_dir(&row.id, sid),
        None => live_note_dir.clone(),
    };
    let cover = mgr.storage.cover_async(&row.id).await;
    let cover_path = cover.as_ref().map(|c| PathBuf::from(&c.path)).filter(|p| p.is_file());
    let cover_focal_y = cover.as_ref().and_then(|c| c.focal_y).map(|n| n.0);

    let preset = req.preset.unwrap_or_default();
    let include_speaker_notes = req.include_speaker_notes.unwrap_or(false);
    let print = req.print.unwrap_or(false);
    let title = row.title.clone();

    let html = vibevalley_kit::task::spawn_blocking(move || {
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
    .internal_ctx("html export worker failed")?;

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
