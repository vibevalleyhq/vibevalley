//! Note read, listing, export source resolution, link extraction, and wire projection.

use std::collections::BTreeMap;

use v_net::stream::{self, StreamExt as _};
use vibevalley_core::i18n::t;
use vibevalley_protocol::{
    ApiError, BizCode, EmbedMeta, Note as Wire, NoteAssetImportRequest, NoteAssetImportResult, NoteContent, NoteEmbedUnfurlRequest, NoteLinkRef,
    NoteListRequest, NoteType, NoteVersion, Preview,
};

use super::{NoteManager, asset_import};
use crate::base::extract_base_links;
use crate::doc::project_doc_view;
use crate::links::{dedup_links, extract_markdown_links};
use crate::store_types::{NoteListFilter, NoteRow, VersionRow};
use crate::type_spec;

const LIST_LIMIT: i64 = 500;

impl NoteManager {
    /// Resolves `(row, snapshot_storage_id)` for HTML export after flushing pending batch writes.
    pub async fn resolve_export_source(&self, id: &str, version: Option<i64>) -> Result<(NoteRow, Option<String>), ApiError> {
        if version.is_none() {
            self.flush_pending_writes(id).await;
        }
        let row = self.row(id).await?;
        let storage_id = match version {
            Some(ver) => {
                let v = self.host.get_version(&row.id, ver).await?.ok_or_else(|| {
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
        Ok((row, storage_id))
    }

    pub(super) fn extract_note_parsed_links(note_id: &str, title: &str, ty: NoteType, files: &BTreeMap<String, Vec<u8>>) -> Vec<NoteLinkRef> {
        match ty {
            NoteType::Doc => project_doc_view(note_id, title, files).extracted_links,
            NoteType::Base => {
                let mut acc = extract_base_links(files);
                for (path, bytes) in files {
                    if path != "structure/base.json"
                        && path.starts_with("structure/")
                        && (path.ends_with(".md") || path.ends_with(".txt") || path.ends_with(".json"))
                        && let Ok(text) = std::str::from_utf8(bytes)
                    {
                        acc.extend(extract_markdown_links(text));
                    }
                }
                dedup_links(acc)
            }
            NoteType::Media => {
                let mut acc = Vec::new();
                if let Some(bytes) = files.get(crate::media::MEDIA_FILE_PATH)
                    && let Ok(text) = std::str::from_utf8(bytes)
                    && let Ok(doc) = crate::media::parse_media_document(text)
                {
                    acc.extend(crate::media::extract_media_links(&doc));
                }
                for (path, bytes) in files {
                    if path != crate::media::MEDIA_FILE_PATH
                        && path.starts_with("structure/")
                        && (path.ends_with(".md") || path.ends_with(".txt") || path.ends_with(".json"))
                        && let Ok(text) = std::str::from_utf8(bytes)
                    {
                        acc.extend(extract_markdown_links(text));
                    }
                }
                dedup_links(acc)
            }
            NoteType::Canvas => {
                let mut acc = Vec::new();
                for (path, bytes) in files {
                    if path.starts_with("structure/")
                        && (path.ends_with(".md") || path.ends_with(".txt") || path.ends_with(".json"))
                        && let Ok(text) = std::str::from_utf8(bytes)
                    {
                        acc.extend(extract_markdown_links(text));
                    }
                }
                dedup_links(acc)
            }
        }
    }

    pub(super) async fn wire_of(&self, row: NoteRow, versions: Vec<VersionRow>) -> Result<Wire, ApiError> {
        let ty = row.note_type;
        let preview = match row.preview {
            Some(mut cached) => {
                if matches!(cached, vibevalley_protocol::NotePreview::Media { .. }) {
                    self.storage.hydrate_preview(&row.id, &mut cached).await;
                }
                cached
            }
            None => self.storage.preview(&row.id, ty, row.seq).await,
        };
        let cover = self.storage.cover(&row.id).await;
        let wire_versions = versions
            .into_iter()
            .map(|v| NoteVersion {
                version: v.version,
                size: v.size,
                note: v.note.unwrap_or_default(),
                by: v.by_id,
                by_name: v.by_name,
                at: v.created_at,
            })
            .collect();
        Ok(Wire {
            id: row.id,
            title: row.title,
            note_type: ty,
            parent_id: row.parent_id,
            sort_order: row.sort_order,
            in_tree: Some(row.in_tree),
            by: row.by_id,
            by_name: row.by_name,
            version: row.version,
            seq: row.seq,
            versions: wire_versions,
            at: row.created_at,
            updated: row.updated_at,
            preview: Some(Box::new(preview)),
            cover: cover.map(Box::new),
        })
    }

    pub async fn import_asset(&self, req: &NoteAssetImportRequest) -> Result<NoteAssetImportResult, ApiError> {
        asset_import::import_asset(self, req).await
    }

    pub async fn unfurl_embed(&self, req: &NoteEmbedUnfurlRequest) -> Result<EmbedMeta, ApiError> {
        self.embed.unfurl(&req.url).await
    }

    pub async fn list(&self, req: &NoteListRequest) -> Result<Vec<Wire>, ApiError> {
        let type_filter = req.note_type;
        let filter = if let Some(ch) = req.channel.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            NoteListFilter::InChannel {
                channel: ch.to_owned(),
                note_type: type_filter,
            }
        } else if let Some(iss) = req.issue.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            let issue_id = self.issue_id_for_ref(iss).await?;
            NoteListFilter::ForIssue {
                issue_id,
                note_type: type_filter,
            }
        } else if let Some(pid) = req.parent_id.as_deref().map(str::trim) {
            NoteListFilter::Children {
                parent_id: (!pid.is_empty()).then(|| pid.to_owned()),
                note_type: type_filter,
            }
        } else {
            NoteListFilter::All {
                note_type: type_filter,
                limit: LIST_LIMIT,
            }
        };
        let rows = self.host.list_notes(filter).await?;
        let note_ids: Vec<String> = rows.iter().map(|r| r.id.clone()).collect();
        let mut versions_map = self.host.versions_by_note_ids(&note_ids).await?;
        stream::iter(rows.into_iter().map(|row| {
            let versions = versions_map.remove(&row.id).unwrap_or_default();
            self.wire_of(row, versions)
        }))
        .buffered(16)
        .collect::<Vec<_>>()
        .await
        .into_iter()
        .collect()
    }

    pub async fn get(&self, id: &str) -> Result<Wire, ApiError> {
        let row = self.row(id).await?;
        let versions = self.host.list_versions(&row.id).await?;
        self.wire_of(row, versions).await
    }

    pub async fn content(&self, id: &str, version: Option<i64>) -> Result<NoteContent, ApiError> {
        if version.is_none() {
            self.flush_pending_writes(id).await;
        }
        let row = self.row(id).await?;
        let ty = row.note_type;
        let spec = type_spec(ty);
        let (target_version, storage_id) = match version {
            Some(ver) => {
                let v = self.host.get_version(&row.id, ver).await?.ok_or_else(|| {
                    ApiError::new(
                        BizCode::NoteNotFound,
                        t(
                            "server.note.noVersion",
                            &[("title", row.title.as_str().into()), ("version", ver.into()), ("latest", row.version.into())],
                        ),
                    )
                })?;
                (v.version, Some(v.storage_id))
            }
            None => (row.version, None),
        };
        let file = self.storage.read_file(&row.id, &row.title, spec.entry_path, storage_id.as_deref()).await?;
        Ok(NoteContent {
            version: target_version,
            content: file.content,
        })
    }

    pub async fn preview_remove(&self, id: &str) -> Result<Preview, ApiError> {
        let row = self.row(id).await?;
        let versions = self.host.list_versions(&row.id).await?;
        let n = versions.len();
        let does = vec![t("server.note.preview.remove", &[("title", row.title.as_str().into()), ("n", n.into())])];
        Ok(Preview { does })
    }
}
