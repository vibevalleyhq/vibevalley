//! Pure bidirectional reconciliation between `DocDocument` (`MediaAnnotation`) and a UI review acceptance table
//! (`BaseRow`, `#145`): each annotation is a 走查发现 row.

use std::collections::BTreeMap;

use vibevalley_protocol::{
    AcceptanceResult, BaseAnnotationRef, BaseCellValue, BaseColumnKind, BaseRow, BaseSheet, MediaAnnotation, MediaAnnotationSeverity, MediaAnnotationStatus,
    ReviewSyncDirection,
};

use crate::note::acceptance::{ACC_COL_KIND, ACC_COL_MEDIA, ACC_COL_RESULT, ACC_COL_SEVERITY, ACC_COL_STANDARD, ACC_COL_TO_ISSUE, AcceptanceRowKind};
use crate::note::annotation::{collect_doc_annotations, mutate_doc_annotation_by_id};
use crate::note::base::{BaseDocument, cell_as_text, text_cell};
use crate::note::doc::DocDocument;

/// The columns of the UI review acceptance table that `MediaAnnotation`s sync with.
pub const REVIEW_COL_TITLE: &str = ACC_COL_STANDARD;
pub const REVIEW_COL_SEVERITY: &str = ACC_COL_SEVERITY;
pub const REVIEW_COL_RESULT: &str = ACC_COL_RESULT;
pub const REVIEW_COL_SCREENSHOT: &str = ACC_COL_MEDIA;
pub const REVIEW_COL_TO_ISSUE: &str = ACC_COL_TO_ISSUE;

/// Outcome of a pure bidirectional reconciliation between a `Doc` and a `Base` review checklist.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ReviewReconcileOutcome {
    pub sheet_id: String,
    pub linked_count: u32,
    pub updated_annotations: u32,
    pub updated_rows: u32,
    pub doc_changed: bool,
    pub base_changed: bool,
}

/// Extracted field patch derived from a `BaseRow` to propagate back onto a linked `MediaAnnotation`.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct BaseRowAnnotationPatch {
    pub title: Option<String>,
    pub severity: Option<MediaAnnotationSeverity>,
    pub status: Option<MediaAnnotationStatus>,
    pub issue_id: Option<Option<String>>,
}

/// An annotation is open while its row is pending or failing, and resolved once it passes or does not apply.
fn status_of_result(result: AcceptanceResult) -> MediaAnnotationStatus {
    match result {
        AcceptanceResult::Pending | AcceptanceResult::Fail => MediaAnnotationStatus::Open,
        AcceptanceResult::Pass | AcceptanceResult::NotApplicable => MediaAnnotationStatus::Resolved,
    }
}

/// The verdict an annotation's status asks for, keeping the row's verdict when it already agrees.
fn result_for_status(current: Option<AcceptanceResult>, status: MediaAnnotationStatus) -> AcceptanceResult {
    match current {
        Some(r) if status_of_result(r) == status => r,
        _ => match status {
            MediaAnnotationStatus::Open => AcceptanceResult::Fail,
            MediaAnnotationStatus::Resolved => AcceptanceResult::Pass,
        },
    }
}

fn find_col_id(sheet: &BaseSheet, canonical: &str, kind: BaseColumnKind, aliases: &[&str]) -> Option<String> {
    if let Some(c) = sheet.columns.iter().find(|c| c.id == canonical) {
        return Some(c.id.clone());
    }
    if let Some(c) = sheet
        .columns
        .iter()
        .find(|c| c.kind == kind && aliases.iter().any(|a| c.name.eq_ignore_ascii_case(a)))
    {
        return Some(c.id.clone());
    }
    sheet.columns.iter().find(|c| c.kind == kind).map(|c| c.id.clone())
}

fn find_named_col_id(sheet: &BaseSheet, canonical: &str, aliases: &[&str]) -> Option<String> {
    if let Some(c) = sheet.columns.iter().find(|c| c.id == canonical) {
        return Some(c.id.clone());
    }
    sheet
        .columns
        .iter()
        .find(|c| aliases.iter().any(|a| c.name.eq_ignore_ascii_case(a) || c.id.eq_ignore_ascii_case(a)))
        .map(|c| c.id.clone())
}

/// Applies a [`MediaAnnotation`]'s fields onto a matching (or newly created) [`BaseRow`] in `sheet`.
/// Returns `(row_id, changed)`.
pub fn apply_annotation_to_base_row(
    sheet: &mut BaseSheet,
    doc_note_id: &str,
    block_id: &str,
    asset_src: Option<&str>,
    ann: &MediaAnnotation,
    now: i64,
    generated_row_id: &str,
) -> (String, bool) {
    let title_col = find_col_id(sheet, REVIEW_COL_TITLE, BaseColumnKind::Text, &["title", "标题", "标准", "name"]);
    let severity_col = find_named_col_id(sheet, REVIEW_COL_SEVERITY, &["severity", "严重度", "priority"]);
    let result_col = find_named_col_id(sheet, REVIEW_COL_RESULT, &["result", "结果", "status", "状态"]);
    let screenshot_col = find_col_id(sheet, REVIEW_COL_SCREENSHOT, BaseColumnKind::Media, &["screenshot", "截图", "附件", "media"]);
    let kind_col = sheet.columns.iter().any(|c| c.id == ACC_COL_KIND).then(|| ACC_COL_KIND.to_owned());

    let target_ref = BaseAnnotationRef {
        note_id: doc_note_id.to_owned(),
        block_id: block_id.to_owned(),
        annotation_id: ann.id.clone(),
        number: Some(ann.number),
    };

    let existing_idx = ann
        .base_row_id
        .as_deref()
        .and_then(|rid| sheet.rows.iter().position(|r| r.id == rid))
        .or_else(|| {
            sheet.rows.iter().position(|r| {
                r.annotation_ref
                    .as_ref()
                    .is_some_and(|aref| aref.note_id == doc_note_id && aref.block_id == block_id && aref.annotation_id == ann.id)
            })
        });

    let mut changed = false;
    let row = if let Some(idx) = existing_idx {
        &mut sheet.rows[idx]
    } else {
        let row_id = ann
            .base_row_id
            .as_deref()
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .unwrap_or(generated_row_id)
            .to_owned();
        let mut cells = BTreeMap::new();
        if let Some(col_id) = &kind_col {
            cells.insert(col_id.clone(), text_cell(AcceptanceRowKind::Finding.as_str()));
        }
        sheet.rows.push(BaseRow {
            id: row_id,
            cells,
            note_id: String::new(),
            annotation_ref: Some(target_ref.clone()),
            created_at: now,
            updated_at: now,
        });
        changed = true;
        sheet.rows.last_mut().expect("just pushed row")
    };

    if row.annotation_ref.as_ref() != Some(&target_ref) {
        row.annotation_ref = Some(target_ref);
        changed = true;
    }

    if let Some(col_id) = title_col {
        let next = text_cell(&ann.title);
        if row.cells.get(&col_id) != Some(&next) {
            row.cells.insert(col_id, next);
            changed = true;
        }
    }
    if let Some(col_id) = severity_col {
        let next = text_cell(ann.severity.as_str());
        if row.cells.get(&col_id) != Some(&next) {
            row.cells.insert(col_id, next);
            changed = true;
        }
    }
    if let Some(col_id) = result_col {
        let current = row.cells.get(&col_id).and_then(|c| AcceptanceResult::parse(&cell_as_text(c)));
        let next = text_cell(result_for_status(current, ann.status).as_str());
        if row.cells.get(&col_id) != Some(&next) {
            row.cells.insert(col_id, next);
            changed = true;
        }
    }
    if let Some(col_id) = screenshot_col
        && let Some(src) = asset_src.map(str::trim).filter(|s| !s.is_empty())
    {
        let next = text_cell(src);
        if row.cells.get(&col_id) != Some(&next) {
            row.cells.insert(col_id, next);
            changed = true;
        }
    }
    if changed {
        row.updated_at = now;
    }
    (row.id.clone(), changed)
}

/// Clears `annotation_ref` on any row in `sheet` referencing `(doc_note_id, block_id, annotation_id)`.
pub fn clear_annotation_ref_on_base_sheet(sheet: &mut BaseSheet, doc_note_id: &str, block_id: &str, annotation_id: &str, now: i64) -> Option<String> {
    for row in &mut sheet.rows {
        if row
            .annotation_ref
            .as_ref()
            .is_some_and(|aref| aref.note_id == doc_note_id && aref.block_id == block_id && aref.annotation_id == annotation_id)
        {
            row.annotation_ref = None;
            row.updated_at = now;
            return Some(row.id.clone());
        }
    }
    None
}

/// Extracts review fields from a [`BaseRow`] so edits on the Base checklist can sync back to a linked [`MediaAnnotation`].
pub fn extract_annotation_patch_from_base_row(sheet: &BaseSheet, row: &BaseRow) -> BaseRowAnnotationPatch {
    let mut patch = BaseRowAnnotationPatch::default();
    if let Some(col_id) = find_col_id(sheet, REVIEW_COL_TITLE, BaseColumnKind::Text, &["title", "标题", "标准", "name"])
        && let Some(cell) = row.cells.get(&col_id)
    {
        let title = cell_as_text(cell).trim().to_owned();
        if !title.is_empty() {
            patch.title = Some(title);
        }
    }
    if let Some(col_id) = find_named_col_id(sheet, REVIEW_COL_SEVERITY, &["severity", "严重度", "priority"])
        && let Some(cell) = row.cells.get(&col_id)
    {
        patch.severity = MediaAnnotationSeverity::parse(&cell_as_text(cell));
    }
    if let Some(col_id) = find_named_col_id(sheet, REVIEW_COL_RESULT, &["result", "结果", "status", "状态"])
        && let Some(cell) = row.cells.get(&col_id)
    {
        let raw = cell_as_text(cell);
        patch.status = AcceptanceResult::parse(&raw)
            .map(status_of_result)
            .or_else(|| MediaAnnotationStatus::parse(&raw));
    }
    if let Some(col_id) = find_col_id(sheet, REVIEW_COL_TO_ISSUE, BaseColumnKind::AgentAction, &["issue", "转工单"])
        && let Some(BaseCellValue::AgentRun {
            spawned_issue_id: Some(issue_id),
            ..
        }) = row.cells.get(&col_id)
        && !issue_id.trim().is_empty()
    {
        patch.issue_id = Some(Some(issue_id.trim().to_owned()));
    }
    patch
}

/// Applies a [`BaseRowAnnotationPatch`] onto a [`MediaAnnotation`]; returns `true` if any field changed.
pub fn apply_base_row_patch_to_annotation(ann: &mut MediaAnnotation, patch: &BaseRowAnnotationPatch, now: i64) -> bool {
    let mut changed = false;
    if let Some(ref title) = patch.title
        && ann.title != *title
    {
        ann.title = title.clone();
        changed = true;
    }
    if let Some(sev) = patch.severity
        && ann.severity != sev
    {
        ann.severity = sev;
        changed = true;
    }
    if let Some(status) = patch.status
        && ann.status != status
    {
        ann.status = status;
        changed = true;
    }
    if let Some(ref issue_opt) = patch.issue_id
        && ann.issue_id != *issue_opt
    {
        ann.issue_id = issue_opt.clone();
        changed = true;
    }
    if changed {
        ann.updated_at = Some(now);
    }
    changed
}

/// Bidirectionally reconciles all `Media` / `Compare` annotations in `doc` with the target sheet of `base_doc`.
pub fn reconcile_review_checklist(
    doc_note_id: &str,
    doc: &mut DocDocument,
    base_doc: &mut BaseDocument,
    sheet_id: Option<&str>,
    direction: ReviewSyncDirection,
    now: i64,
    mut make_row_id: impl FnMut() -> String,
) -> Result<ReviewReconcileOutcome, String> {
    let sheet = match sheet_id {
        Some(sid) => base_doc
            .sheets
            .iter_mut()
            .find(|s| s.id == sid)
            .ok_or_else(|| format!("sheet {sid} not found"))?,
        None => base_doc.sheets.first_mut().ok_or_else(|| "base has no sheets".to_owned())?,
    };
    let effective_sheet_id = sheet.id.clone();
    let entries = collect_doc_annotations(&doc.blocks);

    let mut linked_count = 0u32;
    let mut updated_annotations = 0u32;
    let mut updated_rows = 0u32;
    let mut doc_changed = false;
    let mut base_changed = false;

    for entry in &entries {
        match direction {
            ReviewSyncDirection::DocToBase => {
                let gen_id = make_row_id();
                let (row_id, row_changed) =
                    apply_annotation_to_base_row(sheet, doc_note_id, &entry.block_id, Some(&entry.asset_src), &entry.annotation, now, &gen_id);
                if row_changed {
                    updated_rows += 1;
                    base_changed = true;
                }
                if entry.annotation.base_row_id.as_deref() != Some(row_id.as_str()) {
                    let updated = mutate_doc_annotation_by_id(&mut doc.blocks, &entry.block_id, &entry.annotation.id, |ann| {
                        ann.base_row_id = Some(row_id.clone());
                        ann.updated_at = Some(now);
                        true
                    });
                    if updated {
                        updated_annotations += 1;
                        doc_changed = true;
                    }
                }
                linked_count += 1;
            }
            ReviewSyncDirection::BaseToDoc => {
                let matched_row = entry
                    .annotation
                    .base_row_id
                    .as_deref()
                    .and_then(|rid| sheet.rows.iter().find(|r| r.id == rid))
                    .or_else(|| {
                        sheet.rows.iter().find(|r| {
                            r.annotation_ref
                                .as_ref()
                                .is_some_and(|aref| aref.note_id == doc_note_id && aref.block_id == entry.block_id && aref.annotation_id == entry.annotation.id)
                        })
                    })
                    .cloned();

                if let Some(row) = matched_row {
                    let patch = extract_annotation_patch_from_base_row(sheet, &row);
                    let row_id = row.id.clone();
                    let changed = mutate_doc_annotation_by_id(&mut doc.blocks, &entry.block_id, &entry.annotation.id, |ann| {
                        let mut c = apply_base_row_patch_to_annotation(ann, &patch, now);
                        if ann.base_row_id.as_deref() != Some(row_id.as_str()) {
                            ann.base_row_id = Some(row_id.clone());
                            c = true;
                        }
                        c
                    });
                    if changed {
                        updated_annotations += 1;
                        doc_changed = true;
                    }
                    if let Some(row_mut) = sheet.rows.iter_mut().find(|r| r.id == row_id) {
                        let want_ref = BaseAnnotationRef {
                            note_id: doc_note_id.to_owned(),
                            block_id: entry.block_id.clone(),
                            annotation_id: entry.annotation.id.clone(),
                            number: Some(entry.annotation.number),
                        };
                        if row_mut.annotation_ref.as_ref() != Some(&want_ref) {
                            row_mut.annotation_ref = Some(want_ref);
                            row_mut.updated_at = now;
                            updated_rows += 1;
                            base_changed = true;
                        }
                    }
                    linked_count += 1;
                } else {
                    let gen_id = make_row_id();
                    let (row_id, row_changed) =
                        apply_annotation_to_base_row(sheet, doc_note_id, &entry.block_id, Some(&entry.asset_src), &entry.annotation, now, &gen_id);
                    if row_changed {
                        updated_rows += 1;
                        base_changed = true;
                    }
                    let updated = mutate_doc_annotation_by_id(&mut doc.blocks, &entry.block_id, &entry.annotation.id, |ann| {
                        if ann.base_row_id.as_deref() != Some(row_id.as_str()) {
                            ann.base_row_id = Some(row_id.clone());
                            ann.updated_at = Some(now);
                            true
                        } else {
                            false
                        }
                    });
                    if updated {
                        updated_annotations += 1;
                        doc_changed = true;
                    }
                    linked_count += 1;
                }
            }
        }
    }

    Ok(ReviewReconcileOutcome {
        sheet_id: effective_sheet_id,
        linked_count,
        updated_annotations,
        updated_rows,
        doc_changed,
        base_changed,
    })
}

#[cfg(test)]
mod tests {
    use vibevalley_protocol::{AcceptancePreset, BlockKind, DocBlock, JsNumber, MediaAnnotationKind, MediaAnnotationRect};

    use super::*;
    use crate::note::acceptance::acceptance_base_document;

    #[test]
    fn template_and_bidirectional_reconcile_sync_doc_and_base() {
        let mut base_doc = acceptance_base_document(AcceptancePreset::UiReview, &[], Some("vibevalley"), 1);

        let mut doc = DocDocument {
            version: 1,
            blocks: vec![DocBlock {
                id: "b_media".to_owned(),
                kind: BlockKind::Media {
                    media_kind: vibevalley_protocol::MediaKind::Image,
                    src: "asset/light.png".to_owned(),
                    caption: Some("Light mode".to_owned()),
                    annotations: Some(vec![MediaAnnotation {
                        id: "ann-1".to_owned(),
                        number: 1,
                        kind: Some(MediaAnnotationKind::Rect),
                        rect: MediaAnnotationRect {
                            x: JsNumber(0.1),
                            y: JsNumber(0.2),
                            w: JsNumber(0.3),
                            h: JsNumber(0.15),
                        },
                        to: None,
                        side: None,
                        severity: MediaAnnotationSeverity::P0,
                        title: "Broken header alignment".to_owned(),
                        body: None,
                        status: MediaAnnotationStatus::Open,
                        issue_id: None,
                        base_row_id: None,
                        author: Some("user".to_owned()),
                        created_at: Some(10),
                        updated_at: Some(10),
                    }]),
                },
                collapsed: None,
                children: None,
            }],
        };

        let mut seq = 0u32;
        let out = reconcile_review_checklist("n_doc", &mut doc, &mut base_doc, None, ReviewSyncDirection::DocToBase, 100, || {
            seq += 1;
            format!("row-{seq}")
        })
        .unwrap();
        assert_eq!(out.linked_count, 1);
        assert_eq!(out.updated_rows, 1);
        assert_eq!(out.updated_annotations, 1);
        assert_eq!(base_doc.sheets[0].rows.len(), 1);
        let row = &mut base_doc.sheets[0].rows[0];
        assert_eq!(row.id, "row-1");
        assert_eq!(
            row.annotation_ref
                .as_ref()
                .map(|r| (r.note_id.as_str(), r.block_id.as_str(), r.annotation_id.as_str())),
            Some(("n_doc", "b_media", "ann-1"))
        );
        assert_eq!(cell_as_text(&row.cells[REVIEW_COL_SCREENSHOT]), "asset/light.png");

        // Now edit the Base row status -> resolved and link an issue, then reconcile BaseToDoc.
        assert_eq!(cell_as_text(&row.cells[ACC_COL_KIND]), "finding");
        assert_eq!(cell_as_text(&row.cells[REVIEW_COL_RESULT]), "fail");
        row.cells.insert(REVIEW_COL_RESULT.to_owned(), text_cell("pass"));
        row.cells.insert(REVIEW_COL_SEVERITY.to_owned(), text_cell("p2"));
        row.cells.insert(
            REVIEW_COL_TO_ISSUE.to_owned(),
            BaseCellValue::AgentRun {
                status: "done".to_owned(),
                summary: None,
                session_id: None,
                spawned_issue_id: Some("i145".to_owned()),
                updated_at: 150,
            },
        );

        let out2 = reconcile_review_checklist("n_doc", &mut doc, &mut base_doc, None, ReviewSyncDirection::BaseToDoc, 200, || {
            "unused".to_owned()
        })
        .unwrap();
        assert_eq!(out2.updated_annotations, 1);
        assert!(out2.doc_changed);
        let entries = collect_doc_annotations(&doc.blocks);
        assert_eq!(entries[0].annotation.status, MediaAnnotationStatus::Resolved);
        assert_eq!(entries[0].annotation.severity, MediaAnnotationSeverity::P2);
        assert_eq!(entries[0].annotation.issue_id.as_deref(), Some("i145"));
        assert_eq!(entries[0].annotation.base_row_id.as_deref(), Some("row-1"));
    }
}
