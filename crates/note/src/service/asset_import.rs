//! Note asset import & directory-backed cover helpers (`note.asset.import`, `note.cover.set`).

use std::path::{Component, Path};
use std::time::Duration;

use base64::{Engine as _, engine::general_purpose::STANDARD as BASE64};
use sha2::{Digest, Sha256};
use vibevalley_core::SliceMask;
use vibevalley_kit::net::outbound::{PublicDownload, public_https};
use vibevalley_protocol::{
    ApiError, BizCode, BlockKind, DocBlock, MediaJob, MediaPhase, NoteAssetImportRequest, NoteAssetImportResult, NoteCoverSetRequest,
    NoteDocAppendBlockRequest, NoteFileEncoding, NoteFileWriteItem, NoteFileWriteRequest,
};

use super::collab_ops::commit_meta_for_maker;
use super::{Maker, NOTE_USER_ORIGIN, NoteManager, new_id, refused};
use crate::storage::{read_preset_asset_async, validate_image_bytes};
use crate::{ASSET_FILE_MAX_BYTES, NotePathZone, validate_note_path};

const DOWNLOAD_TIMEOUT: Duration = Duration::from_secs(30);

enum ImportSource<'a> {
    SourcePath(&'a str),
    AttachmentId(&'a str),
    MediaJobId(&'a str),
    Url(&'a str),
}

struct LoadedSource {
    bytes: Vec<u8>,
    slug: String,
    default_source: String,
    default_prompt: Option<String>,
}

fn non_empty_trimmed<'a>(raw: Option<&'a str>, field: &str) -> Result<Option<&'a str>, ApiError> {
    match raw {
        None => Ok(None),
        Some(s) => {
            let trimmed = s.trim();
            if trimmed.is_empty() {
                return Err(refused(format!("{field} cannot be empty")));
            }
            Ok(Some(trimmed))
        }
    }
}

fn select_single_source<'a>(req: &'a NoteAssetImportRequest) -> Result<ImportSource<'a>, ApiError> {
    let sp = non_empty_trimmed(req.source_path.as_deref(), "sourcePath")?;
    let att = non_empty_trimmed(req.attachment_id.as_deref(), "attachmentId")?;
    let job = non_empty_trimmed(req.media_job_id.as_deref(), "mediaJobId")?;
    let url = non_empty_trimmed(req.url.as_deref(), "url")?;

    let mut chosen: Option<ImportSource<'a>> = None;
    let mut count = 0usize;
    if let Some(v) = sp {
        chosen = Some(ImportSource::SourcePath(v));
        count += 1;
    }
    if let Some(v) = att {
        chosen = Some(ImportSource::AttachmentId(v));
        count += 1;
    }
    if let Some(v) = job {
        chosen = Some(ImportSource::MediaJobId(v));
        count += 1;
    }
    if let Some(v) = url {
        chosen = Some(ImportSource::Url(v));
        count += 1;
    }
    if count != 1 {
        return Err(refused("provide exactly one of sourcePath, attachmentId, mediaJobId, or url"));
    }
    Ok(chosen.expect("count == 1"))
}

fn has_parent_dir(raw: &str) -> bool {
    raw.contains('\\') || Path::new(raw).components().any(|c| matches!(c, Component::ParentDir))
}

fn sanitize_slug(raw: &str) -> String {
    let mut out = String::with_capacity(raw.len().min(48));
    let mut prev_dash = false;
    for ch in raw.chars() {
        if out.len() >= 48 {
            break;
        }
        if ch.is_ascii_alphanumeric() {
            out.push(ch.to_ascii_lowercase());
            prev_dash = false;
        } else if (ch == '-' || ch == '_' || ch == ' ') && !out.is_empty() && !prev_dash {
            out.push('-');
            prev_dash = true;
        }
    }
    let trimmed = out.trim_matches('-');
    if trimmed.is_empty() { "image".to_owned() } else { trimmed.to_owned() }
}

fn short_hash(bytes: &[u8]) -> String {
    let full = hex::encode(Sha256::digest(bytes));
    full[..8].to_owned()
}

fn resolve_target_asset_path(target_path: Option<&str>, slug: &str, bytes: &[u8], ext: &str) -> Result<String, ApiError> {
    let Some(raw) = target_path.map(str::trim).filter(|s| !s.is_empty()) else {
        return Ok(format!("asset/{}-{}.{ext}", sanitize_slug(slug), short_hash(bytes)));
    };
    if has_parent_dir(raw) {
        return Err(refused(format!("invalid targetPath '{raw}': path traversal not allowed")));
    }
    let trimmed = raw.trim_start_matches("./");
    let candidate = if trimmed.starts_with("asset/") {
        trimmed.to_owned()
    } else if !trimmed.contains('/') {
        format!("asset/{trimmed}")
    } else {
        return Err(refused(format!("invalid targetPath '{raw}': must reside under asset/")));
    };
    let stem_with_ext = match Path::new(&candidate).extension().and_then(|e| e.to_str()) {
        Some(existing_ext) if existing_ext.eq_ignore_ascii_case(ext) => candidate,
        Some(_) => {
            let p = Path::new(&candidate).with_extension(ext);
            p.to_string_lossy().replace('\\', "/")
        }
        None => format!("{candidate}.{ext}"),
    };
    if validate_note_path(&stem_with_ext).map_err(refused)? != NotePathZone::Asset {
        return Err(refused(format!("invalid targetPath '{stem_with_ext}': must reside under asset/")));
    }
    Ok(stem_with_ext)
}

async fn load_source_async(mgr: &NoteManager, source: ImportSource<'_>) -> Result<LoadedSource, ApiError> {
    match source {
        ImportSource::SourcePath(raw) => {
            if raw.starts_with("preset:") {
                let (bytes, _mime, _ext) = read_preset_asset_async(raw).await?;
                let slug = raw.trim_start_matches("preset:");
                return Ok(LoadedSource {
                    bytes,
                    slug: slug.to_owned(),
                    default_source: "preset".to_owned(),
                    default_prompt: None,
                });
            }
            if has_parent_dir(raw) {
                return Err(refused(format!("invalid sourcePath '{raw}': path traversal not allowed")));
            }
            let path = Path::new(raw);
            let meta = tokio::fs::metadata(path)
                .await
                .map_err(|e| refused(format!("cannot read sourcePath '{raw}': {e}")))?;
            if !meta.is_file() {
                return Err(refused(format!("sourcePath '{raw}' is not a regular file")));
            }
            if meta.len() as usize > ASSET_FILE_MAX_BYTES {
                return Err(refused(format!("sourcePath '{raw}' exceeds {ASSET_FILE_MAX_BYTES} byte limit")));
            }
            let bytes = tokio::fs::read(path)
                .await
                .map_err(|e| refused(format!("failed to read sourcePath '{raw}': {e}")))?;
            let slug = path.file_stem().and_then(|s| s.to_str()).unwrap_or("image").to_owned();
            Ok(LoadedSource {
                bytes,
                slug,
                default_source: "upload".to_owned(),
                default_prompt: None,
            })
        }
        ImportSource::AttachmentId(att_id) => {
            let (name, bytes) = mgr
                .host
                .read_attachment_for_import_async(att_id)
                .await?
                .ok_or_else(|| ApiError::new(BizCode::NotFound, format!("attachment not found: {att_id}")))?;
            let slug = Path::new(&name).file_stem().and_then(|s| s.to_str()).unwrap_or("attachment").to_owned();
            Ok(LoadedSource {
                bytes,
                slug,
                default_source: "library".to_owned(),
                default_prompt: None,
            })
        }
        ImportSource::MediaJobId(job_id) => {
            let job = mgr.host.media_job_async(job_id).await?;
            let MediaJob::MediaImageJob(img) = job else {
                return Err(refused(format!("media job '{job_id}' is not an image job")));
            };
            if img.phase != MediaPhase::Ready {
                let detail = if img.problem.trim().is_empty() {
                    format!("{:?}", img.phase)
                } else {
                    img.problem
                };
                return Err(refused(format!("media job '{job_id}' is not ready: {detail}")));
            }
            let att = img
                .attachment
                .ok_or_else(|| refused(format!("media job '{job_id}' has no output attachment")))?;
            let (_name, bytes) = mgr
                .host
                .read_attachment_for_import_async(&att.id)
                .await?
                .ok_or_else(|| ApiError::new(BizCode::NotFound, format!("attachment not found: {}", att.id)))?;
            Ok(LoadedSource {
                bytes,
                slug: format!("ai-{}", img.id),
                default_source: "ai".to_owned(),
                default_prompt: Some(img.prompt),
            })
        }
        ImportSource::Url(raw_url) => {
            let parsed = url::Url::parse(raw_url).map_err(|e| refused(format!("invalid url: {e}")))?;
            if !public_https(&parsed) {
                return Err(refused("url must be a public https URL"));
            }
            let fetched = PublicDownload::get_bytes_async(raw_url, DOWNLOAD_TIMEOUT, ASSET_FILE_MAX_BYTES)
                .await
                .map_err(|e| refused(format!("failed to download image url: {e:?}")))?;
            let slug = parsed
                .path_segments()
                .and_then(|mut segs| segs.next_back())
                .and_then(|last| Path::new(last).file_stem().and_then(|s| s.to_str()))
                .unwrap_or("remote")
                .to_owned();
            Ok(LoadedSource {
                bytes: fetched.bytes,
                slug,
                default_source: "url".to_owned(),
                default_prompt: None,
            })
        }
    }
}

pub(super) async fn import_asset_async(mgr: &NoteManager, req: &NoteAssetImportRequest) -> Result<NoteAssetImportResult, ApiError> {
    let _row = mgr.row_async(&req.id).await?;
    let source = select_single_source(req)?;
    let loaded = load_source_async(mgr, source).await?;

    if loaded.bytes.len() > ASSET_FILE_MAX_BYTES {
        return Err(refused(format!("asset exceeds {ASSET_FILE_MAX_BYTES} byte limit")));
    }
    let (mime, ext, _w, _h) = validate_image_bytes(&loaded.bytes, true)?;
    let asset_path = resolve_target_asset_path(req.target_path.as_deref(), &loaded.slug, &loaded.bytes, ext)?;

    let origin = req
        .origin
        .as_deref()
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .unwrap_or(NOTE_USER_ORIGIN)
        .to_owned();
    let maker = Maker {
        from: origin.clone(),
        by: origin.clone(),
        run: None,
    };
    let meta = commit_meta_for_maker(&maker, Some(format!("Import asset {asset_path}")), mgr.host.now());

    let write_res = mgr
        .write_files_with_meta_async(
            &maker,
            &NoteFileWriteRequest {
                id: req.id.clone(),
                files: vec![NoteFileWriteItem {
                    path: asset_path.clone(),
                    content: BASE64.encode(&loaded.bytes),
                    encoding: Some(NoteFileEncoding::Base64),
                    mime: Some(mime.to_owned()),
                    expected_hash: None,
                }],
                origin: Some(origin.clone()),
                summary: Some(format!("Import asset {asset_path}")),
                announce: Some(false),
            },
            &meta,
        )
        .await?;
    mgr.host.mark_dirty(SliceMask::COLLAB);

    let file = write_res
        .files
        .into_iter()
        .find(|f| f.path == asset_path)
        .ok_or_else(|| ApiError::new(BizCode::InternalError, "imported asset missing from write result"))?;

    let appended_block_id = if req.append_media_block == Some(true) {
        let block_id = new_id("blk");
        let caption = req.caption.as_deref().map(str::trim).filter(|s| !s.is_empty()).map(str::to_owned);
        let block = DocBlock {
            id: block_id.clone(),
            kind: BlockKind::Media {
                media_kind: vibevalley_protocol::MediaKind::Image,
                src: asset_path.clone(),
                caption,
                annotations: None,
            },
            collapsed: None,
            children: None,
        };
        mgr.doc_append_block_async(
            &maker,
            &NoteDocAppendBlockRequest {
                id: req.id.clone(),
                block,
                after_block_id: req.after_block_id.clone(),
                origin: Some(origin),
            },
        )
        .await?;
        Some(block_id)
    } else {
        None
    };

    let cover = if req.set_as_cover == Some(true) {
        let cover_source = req
            .source
            .as_deref()
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(str::to_owned)
            .or(Some(loaded.default_source));
        let cover_prompt = req
            .prompt
            .as_deref()
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(str::to_owned)
            .or(loaded.default_prompt);
        mgr.set_cover_async(&NoteCoverSetRequest {
            id: req.id.clone(),
            seq: None,
            mime: None,
            data: None,
            width: None,
            height: None,
            asset_path: Some(asset_path.clone()),
            focal_y: req.focal_y,
            source: cover_source,
            prompt: cover_prompt,
            clear: None,
        })
        .await?
    } else {
        None
    };

    let note = mgr.get_async(&req.id).await?;
    Ok(NoteAssetImportResult {
        note,
        asset_path,
        file,
        cover,
        appended_block_id,
    })
}
