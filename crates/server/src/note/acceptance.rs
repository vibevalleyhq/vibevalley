//! Writes into an issue's acceptance table that come from people and agents: a worker's verdicts from `issue_report`
//! and before/after evidence. Both land through [`Manager::save_base_doc_async`], which holds the dispatch lock and
//! records who verified a row.

use std::collections::BTreeMap;
use vibevalley_core::note::acceptance::{apply_acceptance_check, attach_compare_evidence, ensure_compare_column, is_acceptance_table, settle_acceptance_edit};

use vibevalley_core::note::base::{BaseDocument, parse_base_document, serialize_base_document};
use vibevalley_i18n::t;
use vibevalley_protocol::{AcceptanceCheck, ApiError, BizCode, ComparePair, EvidenceSide, IssueEvidenceInput, NoteAssetImportRequest, NoteType};

const BASE_FILE: &str = "structure/base.json";

use super::{Maker, Manager, NOTE_USER_ORIGIN, refused};

/// Where a piece of evidence comes from.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum EvidenceSource {
    /// A local image file, such as a VDP screenshot.
    Path(String),
    /// An uploaded attachment, such as a screenshot pasted into the issue thread.
    Attachment(String),
    /// Already in the table's note (`asset/...`) or served as an attachment URL.
    Stored(String),
}

impl EvidenceSource {
    /// Reads what an agent wrote for an image: `asset/...` and attachment URLs stay as they are, `att_...` is an
    /// attachment id, anything else a local path.
    pub fn parse(raw: &str) -> Self {
        let raw = raw.trim();
        if raw.starts_with("asset/") || raw.starts_with("/api/v1/attachment/") {
            EvidenceSource::Stored(raw.to_owned())
        } else if raw.starts_with("att_") && !raw.contains('/') {
            EvidenceSource::Attachment(raw.to_owned())
        } else {
            EvidenceSource::Path(raw.to_owned())
        }
    }
}

impl Manager {
    /// The name a row's 验证人 cell records for `maker`.
    pub(super) fn verifier_name(maker: &Maker) -> String {
        if maker.by == NOTE_USER_ORIGIN {
            t("server.channel.name.user", &[])
        } else {
            maker.by.clone()
        }
    }

    /// Holds a write to an acceptance table to the dispatch lock and stamps who changed a verdict. `before` is the
    /// table on disk; other Bases pass through.
    pub(super) async fn settle_acceptance_async(
        &self,
        maker: &Maker,
        note_id: &str,
        before: Option<&BaseDocument>,
        after: &mut BaseDocument,
    ) -> Result<(), ApiError> {
        let Some(before) = before.filter(|b| is_acceptance_table(b)) else {
            return Ok(());
        };
        let dispatched = self
            .ctx
            .service
            .issue
            .find_by_acceptance_note_id(note_id)
            .await
            .map_err(super::q)?
            .is_some_and(|issue| issue.executions().next().is_some());
        settle_acceptance_edit(before, after, dispatched, &Self::verifier_name(maker), self.ctx.now()).map_err(|e| refused(e.message()))
    }

    /// Holds a raw write of a Base's files (a file write, an accepted suggestion, a restore, an undo, a collab import) to
    /// the same lock: `after` is the new `structure/base.json`, none when it is deleted. Returns the settled file to write
    /// in its place when the note is an acceptance table, so supplements and verifiers are stamped as through the Base
    /// endpoints.
    pub(super) async fn settle_acceptance_file_async(
        &self,
        maker: &Maker,
        note_id: &str,
        ty: NoteType,
        before: &BTreeMap<String, Vec<u8>>,
        after: Option<&[u8]>,
    ) -> Result<Option<String>, ApiError> {
        if ty != NoteType::Base {
            return Ok(None);
        }
        let Some(old) = before
            .get(BASE_FILE)
            .and_then(|b| std::str::from_utf8(b).ok())
            .and_then(|raw| parse_base_document(raw).ok())
            .filter(is_acceptance_table)
        else {
            return Ok(None);
        };
        let mut new = match after.map(|b| std::str::from_utf8(b).map_err(|e| e.to_string()).and_then(parse_base_document)) {
            Some(Ok(doc)) => doc,
            Some(Err(e)) => return Err(refused(format!("{BASE_FILE}: {e}"))),
            None => BaseDocument {
                version: old.version,
                sheets: Vec::new(),
            },
        };
        self.settle_acceptance_async(maker, note_id, Some(&old), &mut new).await?;
        serialize_base_document(&new).map(Some).map_err(refused)
    }

    async fn store_evidence_async(&self, maker: &Maker, note_id: &str, source: EvidenceSource) -> Result<String, ApiError> {
        let (source_path, attachment_id) = match source {
            EvidenceSource::Stored(asset) => return Ok(asset),
            EvidenceSource::Path(p) => (Some(p), None),
            EvidenceSource::Attachment(a) => (None, Some(a)),
        };
        let imported = self
            .import_asset_async(&NoteAssetImportRequest {
                id: note_id.to_owned(),
                source_path,
                attachment_id,
                media_job_id: None,
                url: None,
                target_path: None,
                append_media_block: None,
                after_block_id: None,
                set_as_cover: None,
                focal_y: None,
                source: Some("acceptance".to_owned()),
                prompt: None,
                caption: None,
                origin: Some(maker.by.clone()),
            })
            .await?;
        Ok(imported.asset_path)
    }

    /// Writes a worker's verdicts into the issue's acceptance table `note_id`, importing the images its compare pairs
    /// name. Every row id must exist, or nothing is written.
    pub async fn acceptance_apply_checks_async(&self, maker: &Maker, note_id: &str, checks: &[AcceptanceCheck]) -> Result<(), ApiError> {
        let mut probe = self.load_base_doc_async(note_id).await?;
        let now = self.ctx.now();
        for check in checks {
            apply_acceptance_check(
                &mut probe,
                &AcceptanceCheck {
                    compare: vec![],
                    ..check.clone()
                },
                now,
            )
            .map_err(refused)?;
        }
        let mut resolved = Vec::with_capacity(checks.len());
        for check in checks {
            let mut compare = Vec::with_capacity(check.compare.len());
            for pair in &check.compare {
                let before = match pair.before.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
                    Some(raw) => Some(self.store_evidence_async(maker, note_id, EvidenceSource::parse(raw)).await?),
                    None => None,
                };
                let after = self.store_evidence_async(maker, note_id, EvidenceSource::parse(&pair.after)).await?;
                compare.push(ComparePair {
                    label: pair.label.clone(),
                    before,
                    after,
                    annotations: pair.annotations.clone(),
                });
            }
            resolved.push(AcceptanceCheck { compare, ..check.clone() });
        }
        let mut doc = self.load_base_doc_async(note_id).await?;
        if resolved.iter().any(|c| !c.compare.is_empty()) {
            ensure_compare_column(&mut doc);
        }
        for check in &resolved {
            apply_acceptance_check(&mut doc, check, now).map_err(refused)?;
        }
        self.save_base_doc_async(maker, note_id, &doc, Some(maker.by.clone()), "Report acceptance checks")
            .await
    }

    /// `issue.evidence.attach`: an image on one side of a compare pair in a row of the issue's acceptance table.
    pub async fn issue_evidence_attach_async(&self, maker: &Maker, input: &IssueEvidenceInput) -> Result<Vec<ComparePair>, ApiError> {
        let issue = self
            .ctx
            .service
            .issue
            .get_by_ref(&input.id)
            .await
            .map_err(super::q)?
            .ok_or_else(|| ApiError::new(BizCode::NotFound, format!("issue {} not found", input.id)))?;
        let note_id = issue
            .acceptance_note_id
            .clone()
            .ok_or_else(|| refused(t("server.acceptance.noTable", &[("number", issue.number.into())])))?;
        let path = input.source_path.as_deref().map(str::trim).filter(|s| !s.is_empty());
        let attachment = input.attachment_id.as_deref().map(str::trim).filter(|s| !s.is_empty());
        let source = match (path, attachment) {
            (Some(p), None) => EvidenceSource::Path(p.to_owned()),
            (None, Some(a)) => EvidenceSource::Attachment(a.to_owned()),
            _ => return Err(refused(t("server.acceptance.evidenceSource", &[]))),
        };
        self.acceptance_attach_evidence_async(maker, &note_id, &input.row, input.side, input.label.as_deref(), source)
            .await
    }

    pub(crate) async fn issue_evidence_attach_for_caller_async(
        &self,
        ctx: &crate::context::api::CallerContext,
        input: &IssueEvidenceInput,
    ) -> Result<Vec<ComparePair>, ApiError> {
        self.issue_evidence_attach_async(&self.caller_meta(ctx).0, input).await
    }

    /// Puts an image on one side of a compare pair in an acceptance table row and returns the row's pairs.
    pub async fn acceptance_attach_evidence_async(
        &self,
        maker: &Maker,
        note_id: &str,
        row: &str,
        side: EvidenceSide,
        label: Option<&str>,
        source: EvidenceSource,
    ) -> Result<Vec<ComparePair>, ApiError> {
        let mut probe = self.load_base_doc_async(note_id).await?;
        attach_compare_evidence(&mut probe, row, side, label, "", self.ctx.now()).map_err(refused)?;
        let asset = self.store_evidence_async(maker, note_id, source).await?;
        let mut doc = self.load_base_doc_async(note_id).await?;
        ensure_compare_column(&mut doc);
        let shots = attach_compare_evidence(&mut doc, row, side, label, &asset, self.ctx.now()).map_err(refused)?;
        self.save_base_doc_async(maker, note_id, &doc, Some(maker.by.clone()), "Attach acceptance evidence")
            .await?;
        Ok(shots)
    }
}

#[cfg(test)]
mod tests {
    use super::EvidenceSource;

    #[test]
    fn evidence_names_read_as_stored_assets_attachments_or_paths() {
        assert_eq!(EvidenceSource::parse("asset/a.png"), EvidenceSource::Stored("asset/a.png".into()));
        assert_eq!(
            EvidenceSource::parse("/api/v1/attachment/att_1"),
            EvidenceSource::Stored("/api/v1/attachment/att_1".into())
        );
        assert_eq!(EvidenceSource::parse(" att_19 "), EvidenceSource::Attachment("att_19".into()));
        assert_eq!(
            EvidenceSource::parse("/tmp/vv-vdp/issues.png"),
            EvidenceSource::Path("/tmp/vv-vdp/issues.png".into())
        );
    }
}
