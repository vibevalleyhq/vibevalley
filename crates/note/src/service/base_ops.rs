//! Multi-Dimensional Database Base view projection, row upsert, and Agent column execution (#32, #38, #40, #191).

use std::collections::{BTreeMap, HashMap};

use vibevalley_protocol::{
    ApiError, BaseCellValue, BaseColumn, BaseColumnKind, BaseColumnMutateRequest, BaseCreateRequest, BaseCreateResult, BaseMutateOp, BaseRow,
    BaseRowMutateRequest, BaseRunAgentColumnRequest, BaseRunAgentColumnResult, BaseSheet, BaseUpsertRowRequest, BaseViewMutateRequest, BaseViewRequest,
    BaseViewSnapshot, DocBlock, NoteFileEncoding, NoteFileWriteItem, NoteFileWriteRequest, NoteRequest, NoteType,
};

use super::collab_ops::upsert_file_for_write;
use super::commit_tx::{NoteTxAction, NoteTxCommit, apply_origin_override};
use super::{Maker, NOTE_USER_ORIGIN, NoteManager, is_user_actor, new_id, refused};
use crate::base::{
    BaseDocument, cell_as_text, ensure_primary_column, format_agent_prompt, format_validation_errors, parse_base_document, primary_column, project_base_view,
    project_base_view_doc, row_primary_title, serialize_base_document, text_cell, upsert_row, validate_row_cells,
};
use crate::doc::{DocDocument, serialize_doc_document};
use crate::starter::base_document_for_template;
use crate::store_types::{NoteMetaUpdate, NoteRow};

/// Prepared Agent Action target item passed to the issue/agent execution coordinator in `router/glue.rs`.
#[derive(Debug, Clone)]
pub struct PreparedAgentCellTask {
    pub row_id: String,
    pub row_title: String,
    pub rendered_prompt: String,
    pub agent_id: Option<String>,
    pub target_column_id: Option<String>,
    pub spawn_issue_repo: Option<String>,
}

/// Prepared plan for `note.base.runAgentColumn`.
#[derive(Debug, Clone)]
pub struct PreparedAgentColumnRun {
    pub note_id: String,
    pub sheet_id: String,
    pub column_id: String,
    pub origin: Option<String>,
    pub tasks: Vec<PreparedAgentCellTask>,
}

/// Outcome recorded back into `structure/base.json` after executing each row task.
#[derive(Debug, Clone)]
pub struct ExecutedAgentCellOutcome {
    pub row_id: String,
    pub column_id: String,
    pub target_column_id: Option<String>,
    pub status: String,
    pub summary: String,
    pub session_id: Option<String>,
    pub spawned_issue_id: Option<String>,
}

fn find_sheet_idx(doc: &BaseDocument, sheet_id: Option<&str>) -> Result<usize, ApiError> {
    match sheet_id {
        Some(sid) => doc
            .sheets
            .iter()
            .position(|s| s.id == sid)
            .ok_or_else(|| refused(format!("sheet {sid} not found"))),
        None if doc.sheets.is_empty() => Err(refused("base has no sheets")),
        None => Ok(0),
    }
}

fn default_cells(columns: &[BaseColumn]) -> BTreeMap<String, BaseCellValue> {
    columns
        .iter()
        .filter_map(|c| c.default_value.as_ref().map(|dv| (c.id.clone(), dv.clone())))
        .collect()
}

fn reorder_by_id<T>(items: &mut Vec<T>, ordered_ids: &[String], id_of: impl Fn(&T) -> String) {
    let mut by_id: HashMap<String, T> = items.drain(..).map(|x| (id_of(&x), x)).collect();
    let mut next = Vec::with_capacity(by_id.len());
    for id in ordered_ids {
        if let Some(item) = by_id.remove(id) {
            next.push(item);
        }
    }
    next.extend(by_id.into_values());
    *items = next;
}

impl NoteManager {
    fn project_in_memory(&self, id: &str, doc: &BaseDocument, sheet_id: Option<String>, view_id: Option<String>) -> Result<BaseViewSnapshot, ApiError> {
        project_base_view_doc(
            id,
            doc,
            &BaseViewRequest {
                query: None,
                id: id.to_owned(),
                sheet_id,
                view_id,
            },
        )
        .map_err(refused)
    }

    async fn mutate_base_doc_tx<R, F, Fut>(
        &self,
        maker: &Maker,
        note_id: &str,
        origin: Option<String>,
        summary: &str,
        mutate: F,
    ) -> Result<(BaseDocument, R), ApiError>
    where
        F: FnOnce(NoteRow, BaseDocument, i64) -> Fut,
        Fut: std::future::Future<Output = Result<(BaseDocument, R, bool), ApiError>>,
    {
        let outcome = self
            .commit_note_tx(note_id, |mut ctx| async move {
                let ty = ctx.row.note_type;
                if ty != NoteType::Base {
                    return Err(refused(format!("note `{}` is `{}`, expected `base`", ctx.row.id, ty.as_str())));
                }
                let raw = ctx
                    .disk_files
                    .get("structure/base.json")
                    .and_then(|b| std::str::from_utf8(b).ok())
                    .ok_or_else(|| refused("missing structure/base.json"))?;
                let before = parse_base_document(raw).map_err(refused)?;
                let (mut doc, value, should_commit) = mutate(ctx.row.clone(), before.clone(), ctx.at).await?;
                if !should_commit {
                    return Ok(NoteTxAction::Skip((doc, value)));
                }
                self.settle_acceptance(maker, &ctx.row.id, Some(&before), &mut doc).await?;
                let encoded = serialize_base_document(&doc).map_err(refused)?;

                let written_metas = self
                    .storage
                    .write_files(
                        &ctx.row.id,
                        ty,
                        &ctx.row.title,
                        &[NoteFileWriteItem {
                            path: "structure/base.json".to_owned(),
                            content: encoded.clone(),
                            encoding: Some(NoteFileEncoding::Utf8),
                            mime: Some("application/json".to_owned()),
                            expected_hash: None,
                        }],
                    )
                    .await?;

                upsert_file_for_write(&ctx.doc, "structure/base.json", "application/json", encoded.as_bytes())?;

                let mut meta = super::collab_ops::commit_meta_for_maker(maker, Some(summary.to_owned()), ctx.at);
                apply_origin_override(&mut meta, origin.as_deref());
                let record_human_touched = is_user_actor(&meta.author);

                ctx.disk_files.insert("structure/base.json".to_owned(), encoded.into_bytes());

                Ok(NoteTxAction::commit(
                    NoteTxCommit::with_commit(ctx.doc, ctx.disk_files, meta)
                        .written(written_metas)
                        .human_touched(record_human_touched),
                    (doc, value),
                ))
            })
            .await?;
        Ok(outcome.into_value())
    }

    pub(super) async fn load_base_doc(&self, id: &str) -> Result<BaseDocument, ApiError> {
        let row = self.row(id).await?;
        let ty = row.note_type;
        if ty != NoteType::Base {
            return Err(refused(format!("note `{}` is `{}`, expected `base`", row.id, ty.as_str())));
        }
        let bytes = self
            .storage
            .read_raw_entry(&row.id, "structure/base.json")
            .await?
            .ok_or_else(|| refused("missing structure/base.json"))?;
        let raw = std::str::from_utf8(&bytes).map_err(|e| refused(format!("base.json UTF-8 error: {e}")))?;
        parse_base_document(raw).map_err(refused)
    }

    /// Projects `structure/base.json` into a filtered, sorted, grouped, summarized [`BaseViewSnapshot`].
    pub async fn base_view(&self, req: &BaseViewRequest) -> Result<BaseViewSnapshot, ApiError> {
        self.flush_pending_writes(&req.id).await;
        let row = self.row(&req.id).await?;
        let ty = row.note_type;
        if ty != NoteType::Base {
            return Err(refused(format!("note `{}` is `{}`, expected `base`", row.id, ty.as_str())));
        }
        let bytes = self
            .storage
            .read_raw_entry(&row.id, "structure/base.json")
            .await?
            .ok_or_else(|| refused("missing structure/base.json"))?;
        let raw_files = BTreeMap::from([("structure/base.json".to_owned(), bytes)]);
        project_base_view(&row.id, &raw_files, req).map_err(refused)
    }

    pub(super) async fn save_base_doc(&self, maker: &Maker, note_id: &str, doc: &BaseDocument, origin: Option<String>, summary: &str) -> Result<(), ApiError> {
        let outcome = self
            .commit_note_tx_inner(note_id, |mut ctx| async move {
                let ty = ctx.row.note_type;
                let before = ctx
                    .disk_files
                    .get("structure/base.json")
                    .and_then(|b| std::str::from_utf8(b).ok())
                    .and_then(|raw| parse_base_document(raw).ok());
                let mut doc = doc.clone();
                self.settle_acceptance(maker, note_id, before.as_ref(), &mut doc).await?;
                let encoded = serialize_base_document(&doc).map_err(refused)?;

                let written_metas = self
                    .storage
                    .write_files(
                        &ctx.row.id,
                        ty,
                        &ctx.row.title,
                        &[NoteFileWriteItem {
                            path: "structure/base.json".to_owned(),
                            content: encoded.clone(),
                            encoding: Some(NoteFileEncoding::Utf8),
                            mime: Some("application/json".to_owned()),
                            expected_hash: None,
                        }],
                    )
                    .await?;

                upsert_file_for_write(&ctx.doc, "structure/base.json", "application/json", encoded.as_bytes())?;

                let mut meta = super::collab_ops::commit_meta_for_maker(maker, Some(summary.to_owned()), ctx.at);
                apply_origin_override(&mut meta, origin.as_deref());
                let record_human_touched = is_user_actor(&meta.author);

                ctx.disk_files.insert("structure/base.json".to_owned(), encoded.into_bytes());

                Ok(NoteTxAction::<(), ()>::commit(
                    NoteTxCommit::with_commit(ctx.doc, ctx.disk_files, meta)
                        .written(written_metas)
                        .human_touched(record_human_touched),
                    (),
                ))
            })
            .await?;
        outcome.into_value();
        Ok(())
    }

    async fn validate_sheet_row_server(
        &self,
        sheet: &BaseSheet,
        row_id: Option<&str>,
        cells: &BTreeMap<String, BaseCellValue>,
        existing_rows: &[BaseRow],
    ) -> Result<(), ApiError> {
        if let Err(errs) = validate_row_cells(sheet, row_id, cells, existing_rows) {
            return Err(refused(format!("Base schema validation failed: {}", format_validation_errors(&errs))));
        }
        for col in &sheet.columns {
            let Some(constraints) = col.constraints.as_ref() else {
                continue;
            };
            let Some(cell) = cells.get(&col.id) else {
                continue;
            };
            if let (Some(allowed_repo), BaseCellValue::IssueRef { issue_id }) = (constraints.allowed_repo.as_deref(), cell)
                && !issue_id.trim().is_empty()
                && let Some(iss_repo) = self.host.issue_repo(issue_id.trim()).await?
            {
                let matches_repo = iss_repo
                    .as_deref()
                    .and_then(|r| std::path::Path::new(r).file_name())
                    .and_then(|n| n.to_str())
                    .is_some_and(|n| n == allowed_repo)
                    || iss_repo.as_deref() == Some(allowed_repo);
                if !matches_repo {
                    return Err(refused(format!(
                        "[{} ({})]: issue '{}' does not belong to allowed repo '{allowed_repo}'",
                        col.id, col.name, issue_id
                    )));
                }
            }
            if let (Some(allowed_types), BaseCellValue::NoteRef { note_id }) = (constraints.allowed_note_types.as_ref(), cell)
                && !note_id.trim().is_empty()
                && !allowed_types.is_empty()
                && let Some(target_note) = self.host.get_note(note_id.trim()).await?
                && !allowed_types.contains(&target_note.note_type)
            {
                return Err(refused(format!(
                    "[{} ({})]: note '{}' has type '{}', expected one of {:?}",
                    col.id,
                    col.name,
                    note_id,
                    target_note.note_type.as_str(),
                    allowed_types.iter().map(|t| t.as_str()).collect::<Vec<_>>()
                )));
            }
        }
        Ok(())
    }

    async fn sync_backing_doc_title(&self, doc_note_id: &str, new_title: &str) {
        let trimmed = new_title.trim();
        if trimmed.is_empty() {
            return;
        }
        let Ok(Some(row)) = self.host.get_note(doc_note_id).await else {
            return;
        };
        if row.title == trimmed {
            return;
        }
        let ty = row.note_type;
        let _ = self.storage.sync_manifest_title(&row.id, ty, trimmed).await;
        let _ = self
            .host
            .update_note_meta(NoteMetaUpdate {
                note_id: row.id,
                new_title: Some(trimmed.to_owned()),
                in_tree: None,
                tree_order: None,
                explicit_issue: None,
                at: self.host.now(),
            })
            .await;
    }

    async fn ensure_row_page(
        &self,
        maker: &Maker,
        base_id: &str,
        base_title: &str,
        sheet: &BaseSheet,
        row: &mut BaseRow,
        doc_blocks: Option<&[DocBlock]>,
    ) -> Result<bool, ApiError> {
        let mut changed = false;
        let title = row_primary_title(sheet, row).unwrap_or_else(|| format!("{base_title} · {}", row.id));
        if row.note_id.trim().is_empty() {
            let content = doc_blocks
                .filter(|b| !b.is_empty())
                .map(|blocks| {
                    serialize_doc_document(&DocDocument {
                        version: 1,
                        blocks: blocks.to_vec(),
                    })
                })
                .transpose()
                .map_err(refused)?;
            let created = Box::pin(self.create(
                maker,
                &NoteRequest {
                    markdown: None,
                    title,
                    note_type: NoteType::Doc,
                    parent_id: Some(base_id.to_owned()),
                    sort_order: Some(0),
                    in_tree: Some(false),
                    content,
                    files: None,
                    announce: Some(false),
                    note: None,
                    channel: None,
                    issue: None,
                },
            ))
            .await?;
            row.note_id = created.id;
            changed = true;
        } else {
            self.sync_backing_doc_title(&row.note_id, &title).await;
            if let Some(blocks) = doc_blocks
                && !blocks.is_empty()
            {
                let encoded = serialize_doc_document(&DocDocument {
                    version: 1,
                    blocks: blocks.to_vec(),
                })
                .map_err(refused)?;
                let meta = super::collab_ops::commit_meta_for_maker(maker, Some("Update row page blocks".to_owned()), self.host.now());
                let _ = self
                    .write_files_with_meta(
                        maker,
                        &NoteFileWriteRequest {
                            id: row.note_id.clone(),
                            files: vec![NoteFileWriteItem {
                                path: "structure/doc.json".to_owned(),
                                content: encoded,
                                encoding: Some(NoteFileEncoding::Utf8),
                                mime: Some("application/json".to_owned()),
                                expected_hash: None,
                            }],
                            origin: Some(NOTE_USER_ORIGIN.to_owned()),
                            summary: Some("Update row page blocks".to_owned()),
                            announce: Some(false),
                        },
                        &meta,
                    )
                    .await?;
            }
        }
        Ok(changed)
    }

    /// Ensures every row in a `base` note has a backing hidden `NoteType::Doc` page (`in_tree: false`).
    pub(super) async fn ensure_base_row_pages(&self, maker: &Maker, base_id: &str, base_title: &str) -> Result<(), ApiError> {
        let mut doc = self.load_base_doc(base_id).await?;
        let mut dirty = false;
        for sheet in &mut doc.sheets {
            let had_primary = sheet.columns.iter().any(|c| c.is_primary == Some(true));
            ensure_primary_column(sheet);
            if !had_primary && sheet.columns.iter().any(|c| c.is_primary == Some(true)) {
                dirty = true;
            }
            let snapshot_sheet = sheet.clone();
            for row in &mut sheet.rows {
                if self.ensure_row_page(maker, base_id, base_title, &snapshot_sheet, row, None).await? {
                    dirty = true;
                }
            }
        }
        if dirty {
            self.save_base_doc(maker, base_id, &doc, Some(NOTE_USER_ORIGIN.to_owned()), "Bind Row=Page doc notes")
                .await?;
        }
        Ok(())
    }

    /// Propagates a title rename from a backing Doc row page back to its parent Base's primary column cell.
    pub(super) async fn sync_row_page_title_to_parent_base(&self, row_note_id: &str, parent_base_id: &str, new_title: &str) {
        let maker = Maker {
            from: NOTE_USER_ORIGIN.to_owned(),
            by: NOTE_USER_ORIGIN.to_owned(),
            run: None,
        };
        let _ = self
            .mutate_base_doc_tx(
                &maker,
                parent_base_id,
                Some(NOTE_USER_ORIGIN.to_owned()),
                "Sync row page title",
                |_row, mut doc, now| async move {
                    let mut changed = false;
                    for sheet in &mut doc.sheets {
                        let Some(pcol_id) = primary_column(sheet).map(|c| c.id.clone()) else {
                            continue;
                        };
                        for row in &mut sheet.rows {
                            if row.note_id == row_note_id && row.cells.get(&pcol_id).map(cell_as_text).as_deref() != Some(new_title) {
                                row.cells.insert(pcol_id.clone(), text_cell(new_title));
                                row.updated_at = now;
                                changed = true;
                            }
                        }
                    }
                    Ok((doc, (), changed))
                },
            )
            .await;
    }

    /// Inserts or updates a row in `structure/base.json` atomically under the per-note lock
    /// and returns the in-memory projected [`BaseViewSnapshot`].
    pub async fn base_upsert_row(&self, maker: &Maker, req: &BaseUpsertRowRequest) -> Result<BaseViewSnapshot, ApiError> {
        let (doc, (sheet_id, row_id)) = self
            .mutate_base_doc_tx(maker, &req.id, req.origin.clone(), "Upsert base row", |base_row, mut doc, now| async move {
                let gen_id = new_id("row");
                let sheet_ref = &doc.sheets[find_sheet_idx(&doc, req.sheet_id.as_deref())?];
                let target_row_id = req.row_id.as_deref().map(str::trim).filter(|s| !s.is_empty());
                let mut merged_cells = target_row_id
                    .and_then(|rid| sheet_ref.rows.iter().find(|r| r.id == rid))
                    .map(|existing| existing.cells.clone())
                    .unwrap_or_else(|| default_cells(&sheet_ref.columns));
                for (k, v) in &req.cells {
                    merged_cells.insert(k.clone(), v.clone());
                }
                self.validate_sheet_row_server(sheet_ref, target_row_id, &merged_cells, &sheet_ref.rows).await?;

                let (sheet_id, row_id) = upsert_row(&mut doc, req, now, &gen_id).map_err(refused)?;
                if let Some(sheet) = doc.sheets.iter_mut().find(|s| s.id == sheet_id) {
                    ensure_primary_column(sheet);
                    let snapshot_sheet = sheet.clone();
                    if let Some(row) = sheet.rows.iter_mut().find(|r| r.id == row_id) {
                        self.ensure_row_page(maker, &req.id, &base_row.title, &snapshot_sheet, row, None).await?;
                    }
                }
                Ok((doc, (sheet_id, row_id), true))
            })
            .await?;

        self.sync_base_row_to_doc_annotation(maker, &doc, &sheet_id, &row_id, req.origin.as_deref())
            .await;

        self.project_in_memory(&req.id, &doc, Some(sheet_id), None)
    }

    /// Validates target sheet & `AgentAction` column and prepares rendered prompts per target row.
    pub async fn prepare_base_agent_column(&self, req: &BaseRunAgentColumnRequest) -> Result<PreparedAgentColumnRun, ApiError> {
        self.flush_pending_writes(&req.id).await;
        let doc = self.load_base_doc(&req.id).await?;
        let sheet = &doc.sheets[find_sheet_idx(&doc, req.sheet_id.as_deref())?];
        let col = sheet
            .columns
            .iter()
            .find(|c| c.id == req.column_id)
            .ok_or_else(|| refused(format!("column `{}` not found", req.column_id)))?;
        if col.kind != BaseColumnKind::AgentAction {
            return Err(refused(format!("column `{}` is not an agentAction column", col.name)));
        }
        let cfg = col
            .agent_config
            .as_ref()
            .ok_or_else(|| refused(format!("column `{}` has no agentConfig", col.name)))?;

        let filter_ids = req.row_ids.as_ref();
        let mut tasks = Vec::new();
        for r in &sheet.rows {
            if let Some(wanted) = filter_ids
                && !wanted.iter().any(|id| id == &r.id)
            {
                continue;
            }
            let rendered_prompt = format_agent_prompt(&cfg.prompt_template, sheet, r);
            let row_title = sheet
                .columns
                .first()
                .and_then(|c0| r.cells.get(&c0.id))
                .map(cell_as_text)
                .filter(|s| !s.trim().is_empty())
                .unwrap_or_else(|| format!("Base Row {}", r.id));
            tasks.push(PreparedAgentCellTask {
                row_id: r.id.clone(),
                row_title,
                rendered_prompt,
                agent_id: cfg.agent_id.clone(),
                target_column_id: cfg.target_column_id.clone(),
                spawn_issue_repo: cfg.spawn_issue_repo.clone(),
            });
        }

        Ok(PreparedAgentColumnRun {
            note_id: req.id.clone(),
            sheet_id: sheet.id.clone(),
            column_id: col.id.clone(),
            origin: req.origin.clone(),
            tasks,
        })
    }

    /// Commits [`ExecutedAgentCellOutcome`]s into `structure/base.json` and returns [`BaseRunAgentColumnResult`].
    pub async fn apply_base_agent_column_outcomes(
        &self,
        maker: &Maker,
        plan: &PreparedAgentColumnRun,
        outcomes: &[ExecutedAgentCellOutcome],
    ) -> Result<BaseRunAgentColumnResult, ApiError> {
        let mut doc = self.load_base_doc(&plan.note_id).await?;
        let now = self.host.now();
        let sheet = doc
            .sheets
            .iter_mut()
            .find(|s| s.id == plan.sheet_id)
            .ok_or_else(|| refused("target base sheet vanished"))?;

        let mut updated_row_ids = Vec::new();
        let mut spawned_issue_ids = Vec::new();

        for out in outcomes {
            if let Some(row) = sheet.rows.iter_mut().find(|r| r.id == out.row_id) {
                row.cells.insert(
                    out.column_id.clone(),
                    BaseCellValue::AgentRun {
                        status: out.status.clone(),
                        summary: Some(out.summary.clone()),
                        session_id: out.session_id.clone(),
                        spawned_issue_id: out.spawned_issue_id.clone(),
                        updated_at: now,
                    },
                );
                if let Some(target_col) = &out.target_column_id {
                    row.cells.insert(target_col.clone(), text_cell(&out.summary));
                }
                row.updated_at = now;
                updated_row_ids.push(out.row_id.clone());
                if let Some(iss_id) = &out.spawned_issue_id {
                    spawned_issue_ids.push(iss_id.clone());
                }
            }
        }

        if !updated_row_ids.is_empty() {
            let encoded = serialize_base_document(&doc).map_err(refused)?;
            let meta = super::collab_ops::commit_meta_for_maker(maker, Some("Run Base Agent Column".to_owned()), now);
            self.write_files_with_meta(
                maker,
                &NoteFileWriteRequest {
                    id: plan.note_id.clone(),
                    files: vec![NoteFileWriteItem {
                        path: "structure/base.json".to_owned(),
                        content: encoded,
                        encoding: Some(NoteFileEncoding::Utf8),
                        mime: Some("application/json".to_owned()),
                        expected_hash: None,
                    }],
                    origin: plan.origin.clone().or_else(|| Some("agent:base".to_owned())),
                    summary: Some(format!("Executed agent column {} on {} rows", plan.column_id, updated_row_ids.len())),
                    announce: Some(false),
                },
                &meta,
            )
            .await?;
        }

        Ok(BaseRunAgentColumnResult {
            note_id: plan.note_id.clone(),
            sheet_id: plan.sheet_id.clone(),
            column_id: plan.column_id.clone(),
            executed: updated_row_ids.len() as u32,
            updated_row_ids,
            spawned_issue_ids,
        })
    }

    /// Creates a new `base` note from a template or custom sheets, applying decoration and Row=Page Doc bindings.
    pub async fn base_create(&self, maker: &Maker, req: &BaseCreateRequest) -> Result<BaseCreateResult, ApiError> {
        let mut doc = if let Some(sheets) = &req.sheets
            && !sheets.is_empty()
        {
            BaseDocument {
                version: 1,
                sheets: sheets.clone(),
            }
        } else {
            base_document_for_template(req.template.unwrap_or_default(), &req.title)
        };
        for sheet in &mut doc.sheets {
            ensure_primary_column(sheet);
        }
        if let Some(dec) = &req.decoration
            && let Some(first_sheet) = doc.sheets.first_mut()
        {
            first_sheet.decoration = Some(dec.clone());
        }
        let encoded = serialize_base_document(&doc).map_err(refused)?;
        let note = self
            .create(
                maker,
                &NoteRequest {
                    markdown: None,
                    title: req.title.clone(),
                    note_type: NoteType::Base,
                    parent_id: req.parent_id.clone(),
                    sort_order: None,
                    in_tree: req.in_tree,
                    content: Some(encoded),
                    files: None,
                    announce: req.announce,
                    note: None,
                    channel: req.channel.clone(),
                    issue: req.issue.clone(),
                },
            )
            .await?;
        let snapshot = self
            .base_view(&BaseViewRequest {
                query: None,
                id: note.id.clone(),
                sheet_id: None,
                view_id: None,
            })
            .await?;
        Ok(BaseCreateResult { note, snapshot })
    }

    /// Atomically adds, updates, deletes, or reorders columns on a Base sheet inside `commit_note_tx`.
    pub async fn base_column_mutate(&self, maker: &Maker, req: &BaseColumnMutateRequest) -> Result<BaseViewSnapshot, ApiError> {
        let (doc, sheet_id) = self
            .mutate_base_doc_tx(maker, &req.id, req.origin.clone(), "Mutate base schema", |_row, mut doc, _now| async move {
                let sheet_idx = find_sheet_idx(&doc, req.sheet_id.as_deref())?;
                let sheet = &mut doc.sheets[sheet_idx];
                let sheet_id = sheet.id.clone();

                match req.op {
                    BaseMutateOp::Add => {
                        let mut col = req.column.clone().ok_or_else(|| refused("column is required for add"))?;
                        if col.id.trim().is_empty() {
                            col.id = new_id("col");
                        }
                        if col.name.trim().is_empty() {
                            return Err(refused("column name cannot be empty"));
                        }
                        if sheet.columns.iter().any(|c| c.id == col.id) {
                            return Err(refused(format!("column '{}' already exists", col.id)));
                        }
                        if col.is_primary == Some(true) {
                            for existing in &mut sheet.columns {
                                existing.is_primary = None;
                            }
                        }
                        sheet.columns.push(col);
                        ensure_primary_column(sheet);
                    }
                    BaseMutateOp::Update | BaseMutateOp::Upsert => {
                        let mut col = req.column.clone().ok_or_else(|| refused("column is required for update"))?;
                        let target_id = req
                            .column_id
                            .as_deref()
                            .map(str::trim)
                            .filter(|s| !s.is_empty())
                            .unwrap_or(col.id.as_str())
                            .to_owned();
                        if target_id.is_empty() {
                            if req.op == BaseMutateOp::Upsert {
                                col.id = new_id("col");
                                sheet.columns.push(col);
                                ensure_primary_column(sheet);
                            } else {
                                return Err(refused("columnId is required for update"));
                            }
                        } else {
                            col.id = target_id.clone();
                            if col.name.trim().is_empty() {
                                return Err(refused("column name cannot be empty"));
                            }
                            if col.is_primary == Some(true) {
                                for existing in &mut sheet.columns {
                                    existing.is_primary = None;
                                }
                            }
                            if let Some(existing) = sheet.columns.iter_mut().find(|c| c.id == target_id) {
                                *existing = col;
                            } else if req.op == BaseMutateOp::Upsert {
                                sheet.columns.push(col);
                            } else {
                                return Err(refused(format!("column '{target_id}' not found")));
                            }
                            ensure_primary_column(sheet);
                        }
                    }
                    BaseMutateOp::Delete => {
                        let target_id = req
                            .column_id
                            .as_deref()
                            .or_else(|| req.column.as_ref().map(|c| c.id.as_str()))
                            .map(str::trim)
                            .filter(|s| !s.is_empty())
                            .ok_or_else(|| refused("columnId is required for delete"))?
                            .to_owned();
                        ensure_primary_column(sheet);
                        let Some(idx) = sheet.columns.iter().position(|c| c.id == target_id) else {
                            return Err(refused(format!("column '{target_id}' not found")));
                        };
                        if sheet.columns[idx].is_primary == Some(true) {
                            return Err(refused("cannot delete primary column"));
                        }
                        sheet.columns.remove(idx);
                        for row in &mut sheet.rows {
                            row.cells.remove(&target_id);
                        }
                        for view in &mut sheet.views {
                            if let Some(hidden) = &mut view.hidden_columns {
                                hidden.retain(|id| id != &target_id);
                            }
                            if let Some(order) = &mut view.column_order {
                                order.retain(|id| id != &target_id);
                            }
                            if let Some(filters) = &mut view.filters {
                                filters.retain(|f| f.column_id != target_id);
                            }
                            if let Some(sorts) = &mut view.sorts {
                                sorts.retain(|s| s.column_id != target_id);
                            }
                            if let Some(summaries) = &mut view.summaries {
                                summaries.retain(|s| s.column_id != target_id);
                            }
                            if view.group_by.as_deref() == Some(target_id.as_str()) {
                                view.group_by = None;
                            }
                        }
                    }
                    BaseMutateOp::Reorder => {
                        let ordered_ids = req.column_ids.as_deref().ok_or_else(|| refused("columnIds is required for reorder"))?;
                        reorder_by_id(&mut sheet.columns, ordered_ids, |c| c.id.clone());
                        for view in &mut sheet.views {
                            if view.column_order.is_some() {
                                view.column_order = Some(ordered_ids.to_vec());
                            }
                        }
                    }
                }
                Ok((doc, sheet_id, true))
            })
            .await?;

        self.project_in_memory(&req.id, &doc, Some(sheet_id), None)
    }

    /// Atomically adds, updates, deletes, or reorders views and sheet decoration inside `commit_note_tx`.
    pub async fn base_view_mutate(&self, maker: &Maker, req: &BaseViewMutateRequest) -> Result<BaseViewSnapshot, ApiError> {
        let (doc, (sheet_id, target_view_id)) = self
            .mutate_base_doc_tx(maker, &req.id, req.origin.clone(), "Mutate base view", |_row, mut doc, _now| async move {
                let sheet_idx = find_sheet_idx(&doc, req.sheet_id.as_deref())?;
                let sheet = &mut doc.sheets[sheet_idx];
                let sheet_id = sheet.id.clone();

                if let Some(dec) = &req.sheet_decoration {
                    sheet.decoration = Some(dec.clone());
                }

                let mut target_view_id: Option<String> = None;
                match req.op {
                    BaseMutateOp::Add => {
                        let mut view = req.view.clone().ok_or_else(|| refused("view is required for add"))?;
                        if view.id.trim().is_empty() {
                            view.id = new_id("view");
                        }
                        if view.name.trim().is_empty() {
                            view.name = format!("{:?}", view.kind);
                        }
                        if sheet.views.iter().any(|v| v.id == view.id) {
                            return Err(refused(format!("view '{}' already exists", view.id)));
                        }
                        target_view_id = Some(view.id.clone());
                        sheet.views.push(view);
                    }
                    BaseMutateOp::Update | BaseMutateOp::Upsert => {
                        if let Some(mut view) = req.view.clone() {
                            let vid = req
                                .view_id
                                .as_deref()
                                .map(str::trim)
                                .filter(|s| !s.is_empty())
                                .unwrap_or(view.id.as_str())
                                .to_owned();
                            let effective_id = if vid.is_empty() { new_id("view") } else { vid };
                            view.id = effective_id.clone();
                            if let Some(existing) = sheet.views.iter_mut().find(|v| v.id == effective_id) {
                                *existing = view;
                            } else if req.op == BaseMutateOp::Upsert {
                                sheet.views.push(view);
                            } else {
                                return Err(refused(format!("view '{effective_id}' not found")));
                            }
                            target_view_id = Some(effective_id);
                        } else if req.sheet_decoration.is_none() {
                            return Err(refused("view or sheetDecoration is required for update"));
                        }
                    }
                    BaseMutateOp::Delete => {
                        let vid = req
                            .view_id
                            .as_deref()
                            .or_else(|| req.view.as_ref().map(|v| v.id.as_str()))
                            .map(str::trim)
                            .filter(|s| !s.is_empty())
                            .ok_or_else(|| refused("viewId is required for delete"))?
                            .to_owned();
                        if sheet.views.len() <= 1 {
                            return Err(refused("cannot delete the last remaining view"));
                        }
                        let before = sheet.views.len();
                        sheet.views.retain(|v| v.id != vid);
                        if sheet.views.len() == before {
                            return Err(refused(format!("view '{vid}' not found")));
                        }
                        target_view_id = sheet.views.first().map(|v| v.id.clone());
                    }
                    BaseMutateOp::Reorder => {
                        if let Some(view) = &req.view
                            && let Some(idx) = sheet.views.iter().position(|v| v.id == view.id)
                        {
                            let item = sheet.views.remove(idx);
                            sheet.views.insert(0, item);
                            target_view_id = Some(view.id.clone());
                        }
                    }
                }
                Ok((doc, (sheet_id, target_view_id), true))
            })
            .await?;

        self.project_in_memory(&req.id, &doc, Some(sheet_id), target_view_id)
    }

    /// Atomically adds, updates, deletes, or reorders Base rows inside `commit_note_tx` with Row=Page Doc lifecycle.
    pub async fn base_row_mutate(&self, maker: &Maker, req: &BaseRowMutateRequest) -> Result<BaseViewSnapshot, ApiError> {
        let (doc, (sheet_id, touched_row_ids, deleted_doc_ids)) = self
            .mutate_base_doc_tx(maker, &req.id, req.origin.clone(), "Mutate base rows", |base_row, mut doc, now| async move {
                let sheet_idx = find_sheet_idx(&doc, req.sheet_id.as_deref())?;
                let sheet_id = doc.sheets[sheet_idx].id.clone();
                ensure_primary_column(&mut doc.sheets[sheet_idx]);

                let mut deleted_doc_ids: Vec<String> = Vec::new();
                let mut touched_row_ids: Vec<String> = Vec::new();

                match req.op {
                    BaseMutateOp::Add | BaseMutateOp::Update | BaseMutateOp::Upsert => {
                        let items = req.rows.as_deref().ok_or_else(|| refused("rows is required for add/update/upsert"))?;
                        for item in items {
                            let row_id_opt = item.row_id.as_deref().map(str::trim).filter(|s| !s.is_empty());
                            let existing_idx = row_id_opt.and_then(|rid| doc.sheets[sheet_idx].rows.iter().position(|r| r.id == rid));
                            if req.op == BaseMutateOp::Update && existing_idx.is_none() {
                                return Err(refused(format!("row '{}' not found", row_id_opt.unwrap_or(""))));
                            }

                            let mut merged_cells = existing_idx
                                .map(|idx| doc.sheets[sheet_idx].rows[idx].cells.clone())
                                .unwrap_or_else(|| default_cells(&doc.sheets[sheet_idx].columns));
                            for (k, v) in &item.cells {
                                merged_cells.insert(k.clone(), v.clone());
                            }
                            if let Some(cover_path) = item.cover_asset_path.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
                                let cover_col = item
                                    .cover_column_id
                                    .as_deref()
                                    .filter(|cid| doc.sheets[sheet_idx].columns.iter().any(|c| c.id == *cid))
                                    .map(str::to_owned)
                                    .or_else(|| {
                                        doc.sheets[sheet_idx]
                                            .columns
                                            .iter()
                                            .find(|c| c.kind == BaseColumnKind::Media)
                                            .map(|c| c.id.clone())
                                    });
                                if let Some(cid) = cover_col {
                                    merged_cells.insert(cid, text_cell(cover_path));
                                }
                            }

                            let eff_row_id = row_id_opt.map(str::to_owned).unwrap_or_else(|| new_id("row"));
                            self.validate_sheet_row_server(
                                &doc.sheets[sheet_idx],
                                existing_idx.map(|_| eff_row_id.as_str()),
                                &merged_cells,
                                &doc.sheets[sheet_idx].rows,
                            )
                            .await?;

                            let sheet_snapshot = doc.sheets[sheet_idx].clone();
                            if let Some(idx) = existing_idx {
                                let row = &mut doc.sheets[sheet_idx].rows[idx];
                                row.cells = merged_cells;
                                row.updated_at = now;
                                self.ensure_row_page(maker, &req.id, &base_row.title, &sheet_snapshot, row, item.doc_blocks.as_deref())
                                    .await?;
                                touched_row_ids.push(row.id.clone());
                            } else {
                                let mut new_row = BaseRow {
                                    id: eff_row_id.clone(),
                                    cells: merged_cells,
                                    note_id: String::new(),
                                    annotation_ref: None,
                                    created_at: now,
                                    updated_at: now,
                                };
                                self.ensure_row_page(maker, &req.id, &base_row.title, &sheet_snapshot, &mut new_row, item.doc_blocks.as_deref())
                                    .await?;
                                touched_row_ids.push(new_row.id.clone());
                                doc.sheets[sheet_idx].rows.push(new_row);
                            }
                        }
                    }
                    BaseMutateOp::Delete => {
                        let row_ids = req.row_ids.as_deref().ok_or_else(|| refused("rowIds is required for delete"))?;
                        let mut kept = Vec::with_capacity(doc.sheets[sheet_idx].rows.len());
                        for row in doc.sheets[sheet_idx].rows.drain(..) {
                            if row_ids.iter().any(|id| id == &row.id) {
                                if !row.note_id.trim().is_empty() {
                                    deleted_doc_ids.push(row.note_id);
                                }
                            } else {
                                kept.push(row);
                            }
                        }
                        doc.sheets[sheet_idx].rows = kept;
                    }
                    BaseMutateOp::Reorder => {
                        let row_ids = req.row_ids.as_deref().ok_or_else(|| refused("rowIds is required for reorder"))?;
                        reorder_by_id(&mut doc.sheets[sheet_idx].rows, row_ids, |r| r.id.clone());
                    }
                }
                Ok((doc, (sheet_id, touched_row_ids, deleted_doc_ids), true))
            })
            .await?;

        for row_id in &touched_row_ids {
            self.sync_base_row_to_doc_annotation(maker, &doc, &sheet_id, row_id, req.origin.as_deref())
                .await;
        }

        for doc_id in deleted_doc_ids {
            if let Ok(Some(child_row)) = self.host.get_note(&doc_id).await
                && child_row.parent_id.as_deref() == Some(req.id.as_str())
                && !child_row.in_tree
            {
                let _ = self.remove(&doc_id).await;
            }
        }

        self.project_in_memory(&req.id, &doc, Some(sheet_id), None)
    }
}
