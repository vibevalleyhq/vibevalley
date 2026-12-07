//! Transactional multi-agent collaborative whiteboard operations (`note.canvas.*`)
//! backed by Loro CRDT and automatic live presence broadcasting (#367).

use serde_json::Value;
use vibevalley_core::error::ApiResultExt as _;
use vibevalley_protocol::{
    ApiError, CanvasAgentPresence, CanvasGuidance, CanvasPatchOpKind, JsNumber, Note, NoteCanvasAddStickyRequest, NoteCanvasAllocateFrameRequest,
    NoteCanvasApplyTemplateRequest, NoteCanvasApplyTemplateResult, NoteCanvasDrawFlowchartRequest, NoteCanvasFrameResult, NoteCanvasMutationResult,
    NoteCanvasPatchRequest, NoteCanvasPinImageRequest, NoteFileEncoding, NoteFileWriteItem, NotePresence, NotePresenceKind, NotePresenceUpdateRequest,
    NoteType, WhiteboardTemplateMode,
};

use super::collab_ops::{commit_meta_for_maker, write_board_json_entry_only};
use super::commit_tx::{NoteTxAction, NoteTxCommit, apply_origin_override};
use super::{Maker, NoteManager, is_user_actor, new_id, refused};
use crate::canvas::{
    BOARD_FILE_PATH, BoardDoc, CanvasLayoutError, Rect2, add_sticky, allocate_frame, apply_meeting_template, decode_element_value, draw_flowchart,
    encode_board_json, encode_element_value, extract_deduped_todo_items, grid_style_from_value, parse_board_json, pin_image, rect_to_wire,
    render_meeting_minutes_markdown, summarize_canvas, sync_canvas_patches_into_doc, viewport_from_value,
};
use crate::doc::{DocDocument, markdown_to_blocks, serialize_doc_document};

const AGENT_PRESENCE_TONES: [&str; 5] = ["water", "leaf", "wheat", "berry", "accent"];

fn deterministic_agent_tone(id: &str) -> String {
    let hash = id.bytes().fold(0usize, |acc, b| acc.wrapping_mul(31).wrapping_add(b as usize));
    AGENT_PRESENCE_TONES[hash % AGENT_PRESENCE_TONES.len()].to_owned()
}

fn parse_board_from_disk(disk_files: &std::collections::BTreeMap<String, Vec<u8>>) -> Result<BoardDoc, ApiError> {
    if let Some(bytes) = disk_files.get(BOARD_FILE_PATH)
        && let Ok(text) = std::str::from_utf8(bytes)
    {
        parse_board_json(text).map_err(refused)
    } else {
        Ok(BoardDoc::default())
    }
}

fn display_name_for_actor(raw: &str) -> String {
    let trimmed = raw.trim();
    let stripped = trimmed
        .strip_prefix("agent:")
        .or_else(|| trimmed.strip_prefix("orchestrator:"))
        .or_else(|| trimmed.strip_prefix("session:"))
        .unwrap_or(trimmed);
    if stripped.is_empty() { "Agent".to_owned() } else { stripped.to_owned() }
}

struct CanvasPresenceBroadcast<'a> {
    note_id: &'a str,
    maker: &'a Maker,
    origin: Option<&'a str>,
    agent: Option<&'a CanvasAgentPresence>,
    target_id: &'a str,
    bounds: Rect2,
    default_status: &'a str,
}

impl NoteManager {
    async fn broadcast_canvas_agent_presence(&self, input: CanvasPresenceBroadcast<'_>) {
        let CanvasPresenceBroadcast {
            note_id,
            maker,
            origin,
            agent,
            target_id,
            bounds,
            default_status,
        } = input;
        fn trim_opt(s: Option<&str>) -> Option<&str> {
            s.map(str::trim).filter(|v| !v.is_empty())
        }
        let explicit_id = trim_opt(agent.and_then(|a| a.id.as_deref()));
        let peer_id = match explicit_id.or_else(|| trim_opt(origin)).or_else(|| trim_opt(Some(maker.by.as_str()))) {
            Some(id) => id.to_owned(),
            None => return,
        };
        if is_user_actor(&peer_id) && explicit_id.is_none() {
            return;
        }
        let name = trim_opt(agent.and_then(|a| a.name.as_deref())).map_or_else(|| display_name_for_actor(&peer_id), ToOwned::to_owned);
        let color = trim_opt(agent.and_then(|a| a.color.as_deref())).map_or_else(|| deterministic_agent_tone(&peer_id), ToOwned::to_owned);
        let avatar = trim_opt(agent.and_then(|a| a.avatar.as_deref())).map(ToOwned::to_owned);
        let status = trim_opt(agent.and_then(|a| a.status.as_deref())).unwrap_or(default_status).to_owned();

        let _ = self
            .update_presence(&NotePresenceUpdateRequest {
                id: note_id.to_owned(),
                presence: Some(NotePresence {
                    id: peer_id,
                    name,
                    color: Some(color),
                    avatar,
                    kind: NotePresenceKind::Highlight,
                    x: Some(JsNumber(bounds.x)),
                    y: Some(JsNumber(bounds.y)),
                    w: Some(JsNumber(bounds.w)),
                    h: Some(JsNumber(bounds.h)),
                    status: Some(status),
                    node_id: Some(target_id.to_owned()),
                    offset: None,
                    end_offset: None,
                    selector: Some(target_id.to_owned()),
                    selected_ids: None,
                    guidance: None,
                    path: Some(BOARD_FILE_PATH.to_owned()),
                    viewport: None,
                    session_id: (!maker.from.is_empty() && maker.from != maker.by).then(|| maker.from.clone()),
                    updated_at: self.host.now(),
                }),
                peer_id: None,
            })
            .await;
    }

    /// Publishes an agent visual-guidance command (`focus` or `highlight`) onto the note's
    /// shared [`PresenceHub`] so every local or remote whiteboard subscriber follows in real time.
    pub async fn broadcast_canvas_guidance(
        &self,
        note_id: &str,
        peer_id: &str,
        peer_name: &str,
        status: &str,
        guidance: CanvasGuidance,
    ) -> Result<(), ApiError> {
        let target = guidance.element_ids.first().cloned();
        let _ = self
            .update_presence(&NotePresenceUpdateRequest {
                id: note_id.to_owned(),
                presence: Some(NotePresence {
                    id: peer_id.to_owned(),
                    name: peer_name.to_owned(),
                    color: Some(deterministic_agent_tone(peer_id)),
                    avatar: None,
                    kind: NotePresenceKind::Highlight,
                    x: None,
                    y: None,
                    w: None,
                    h: None,
                    status: (!status.trim().is_empty()).then(|| status.to_owned()),
                    node_id: target.clone(),
                    offset: None,
                    end_offset: None,
                    selector: target,
                    selected_ids: (!guidance.element_ids.is_empty()).then(|| guidance.element_ids.clone()),
                    guidance: Some(guidance),
                    path: Some(BOARD_FILE_PATH.to_owned()),
                    viewport: None,
                    session_id: None,
                    updated_at: self.host.now(),
                }),
                peer_id: None,
            })
            .await?;
        Ok(())
    }

    async fn commit_canvas_mutation<T, F>(
        &self,
        note_id: &str,
        maker: &Maker,
        origin: Option<&str>,
        summary: Option<&str>,
        default_summary: &str,
        mutate: F,
    ) -> Result<(i64, T), ApiError>
    where
        F: FnOnce(&mut BoardDoc) -> Result<(T, Vec<(String, Value)>), CanvasLayoutError>,
    {
        let outcome = self
            .commit_note_tx(note_id, |mut ctx| async move {
                let ty = ctx.row.note_type;
                if ty != NoteType::Canvas {
                    return Err(refused(format!("note `{}` is `{}`, expected `canvas`", ctx.row.id, ty.as_str())));
                }
                let mut board = parse_board_from_disk(&ctx.disk_files)?;
                let (value, changed_elements) = mutate(&mut board).map_err(refused)?;
                if changed_elements.is_empty() {
                    return Ok(NoteTxAction::Skip((ctx.row.seq, value)));
                }

                let encoded = encode_board_json(&board).map_err(refused)?;
                let written_metas = self
                    .storage
                    .write_files(
                        &ctx.row.id,
                        ty,
                        &ctx.row.title,
                        &[NoteFileWriteItem {
                            path: BOARD_FILE_PATH.to_owned(),
                            content: encoded.clone(),
                            encoding: Some(NoteFileEncoding::Utf8),
                            mime: Some("application/json".to_owned()),
                            expected_hash: None,
                        }],
                    )
                    .await?;

                sync_canvas_patches_into_doc(&ctx.doc, &board, &changed_elements).internal_ctx("collab sync canvas elements")?;
                write_board_json_entry_only(&ctx.doc)?;

                let effective_summary = summary.map(str::trim).filter(|s| !s.is_empty()).unwrap_or(default_summary).to_owned();
                let mut meta = commit_meta_for_maker(maker, Some(effective_summary), ctx.at);
                apply_origin_override(&mut meta, origin);
                let record_human_touched = is_user_actor(&meta.author);

                ctx.disk_files.insert(BOARD_FILE_PATH.to_owned(), encoded.into_bytes());
                Ok(NoteTxAction::commit(
                    NoteTxCommit::with_commit(ctx.doc, ctx.disk_files, meta)
                        .written(written_metas)
                        .human_touched(record_human_touched),
                    value,
                ))
            })
            .await?;

        match outcome {
            super::commit_tx::NoteTxOutcome::Committed(edit, value) => Ok((edit.seq, value)),
            super::commit_tx::NoteTxOutcome::Skipped((seq, value)) => Ok((seq, value)),
        }
    }

    /// Allocates a non-overlapping Frame (`container`) on a `canvas` whiteboard and broadcasts agent presence.
    pub async fn canvas_allocate_frame(&self, maker: &Maker, req: &NoteCanvasAllocateFrameRequest) -> Result<NoteCanvasFrameResult, ApiError> {
        let generated_id = new_id("frm");
        let (seq, (frame_id, bounds)) = self
            .commit_canvas_mutation(
                &req.id,
                maker,
                req.origin.as_deref(),
                req.summary.as_deref(),
                "Allocate whiteboard frame",
                |board| {
                    let alloc = allocate_frame(board, req, &generated_id)?;
                    Ok(((alloc.frame_id, alloc.bounds), alloc.changed))
                },
            )
            .await?;

        self.broadcast_canvas_agent_presence(CanvasPresenceBroadcast {
            note_id: &req.id,
            maker,
            origin: req.origin.as_deref(),
            agent: req.agent.as_ref(),
            target_id: &frame_id,
            bounds,
            default_status: "分配画布区域…",
        })
        .await;

        Ok(NoteCanvasFrameResult {
            note_id: req.id.clone(),
            seq,
            frame_id,
            title: req.title.trim().to_owned(),
            bounds: rect_to_wire(bounds),
        })
    }

    #[allow(clippy::too_many_arguments)]
    async fn run_canvas_mutation<F>(
        &self,
        note_id: &str,
        maker: &Maker,
        origin: Option<&str>,
        summary: Option<&str>,
        agent: Option<&CanvasAgentPresence>,
        default_summary: &str,
        default_status: &str,
        use_frame_target: bool,
        mutate: F,
    ) -> Result<NoteCanvasMutationResult, ApiError>
    where
        F: FnOnce(&mut BoardDoc) -> Result<crate::canvas::CanvasMutation, CanvasLayoutError>,
    {
        let (seq, m) = self
            .commit_canvas_mutation(note_id, maker, origin, summary, default_summary, |board| {
                let m = mutate(board)?;
                let changed = m.changed.clone();
                Ok((m, changed))
            })
            .await?;

        let target_id = if use_frame_target {
            Some(m.frame_id.as_deref().unwrap_or_default())
        } else {
            m.created_ids.first().map(String::as_str)
        };
        if let Some(target_id) = target_id {
            self.broadcast_canvas_agent_presence(CanvasPresenceBroadcast {
                note_id,
                maker,
                origin,
                agent,
                target_id,
                bounds: m.bounds,
                default_status,
            })
            .await;
        }

        Ok(NoteCanvasMutationResult {
            note_id: note_id.to_owned(),
            seq,
            frame_id: if use_frame_target { Some(m.frame_id.unwrap_or_default()) } else { m.frame_id },
            created_ids: m.created_ids,
            bounds: rect_to_wire(m.bounds),
        })
    }

    /// Draws a structured auto-laid-out flowchart inside a target Frame in one atomic CRDT commit.
    pub async fn canvas_draw_flowchart(&self, maker: &Maker, req: &NoteCanvasDrawFlowchartRequest) -> Result<NoteCanvasMutationResult, ApiError> {
        let fallback_frame_id = new_id("frm");
        self.run_canvas_mutation(
            &req.id,
            maker,
            req.origin.as_deref(),
            req.summary.as_deref(),
            req.agent.as_ref(),
            "Draw whiteboard flowchart",
            "绘制流程图…",
            true,
            |board| draw_flowchart(board, req, &fallback_frame_id),
        )
        .await
    }

    /// Posts a categorized sticky note (`topic`, `decision`, `risk`, `todo`) on a `canvas` whiteboard.
    pub async fn canvas_add_sticky(&self, maker: &Maker, req: &NoteCanvasAddStickyRequest) -> Result<NoteCanvasMutationResult, ApiError> {
        let generated_id = new_id("stk");
        self.run_canvas_mutation(
            &req.id,
            maker,
            req.origin.as_deref(),
            req.summary.as_deref(),
            req.agent.as_ref(),
            "Add whiteboard sticky note",
            "贴便签…",
            false,
            |board| add_sticky(board, req, &generated_id),
        )
        .await
    }

    /// Pins a generated or local image card (`type: "image"`) onto a `canvas` whiteboard.
    pub async fn canvas_pin_image(&self, maker: &Maker, req: &NoteCanvasPinImageRequest) -> Result<NoteCanvasMutationResult, ApiError> {
        let generated_id = new_id("img");
        self.run_canvas_mutation(
            &req.id,
            maker,
            req.origin.as_deref(),
            req.summary.as_deref(),
            req.agent.as_ref(),
            "Pin image card on whiteboard",
            "贴图…",
            false,
            |board| pin_image(board, req, &generated_id),
        )
        .await
    }

    /// Applies a curated 4-zone meeting template (`apply`) or reorganizes an existing
    /// freeform whiteboard into the template's semantic zones (`organize`).
    pub async fn canvas_apply_template(&self, maker: &Maker, req: &NoteCanvasApplyTemplateRequest) -> Result<NoteCanvasApplyTemplateResult, ApiError> {
        let mode = req.mode.unwrap_or_default();
        let default_summary = match mode {
            WhiteboardTemplateMode::Apply => format!("Apply `{}` whiteboard meeting template", req.template.as_str()),
            WhiteboardTemplateMode::Organize => format!("Organize whiteboard into `{}` template", req.template.as_str()),
        };
        let (seq, applied) = self
            .commit_canvas_mutation(&req.id, maker, req.origin.as_deref(), req.summary.as_deref(), &default_summary, |board| {
                let applied = apply_meeting_template(board, req);
                let changed = applied.changed.clone();
                Ok((applied, changed))
            })
            .await?;

        if let Some(target_id) = applied.frame_ids.first() {
            let default_status = match mode {
                WhiteboardTemplateMode::Apply => "铺设会议模板…",
                WhiteboardTemplateMode::Organize => "按模板整理画布…",
            };
            self.broadcast_canvas_agent_presence(CanvasPresenceBroadcast {
                note_id: &req.id,
                maker,
                origin: req.origin.as_deref(),
                agent: req.agent.as_ref(),
                target_id,
                bounds: applied.bounds,
                default_status,
            })
            .await;
        }

        Ok(NoteCanvasApplyTemplateResult {
            note_id: req.id.clone(),
            seq,
            template: applied.template,
            mode: applied.mode,
            frame_ids: applied.frame_ids,
            created_ids: applied.created_ids,
            moved_ids: applied.moved_ids,
            bounds: rect_to_wire(applied.bounds),
        })
    }

    /// Applies element-level Loro CRDT patches (upsert/delete elements or update meta)
    /// onto the latest persisted `BoardDoc`, preserving concurrent changes from other peers.
    pub async fn canvas_patch(&self, maker: &Maker, req: &NoteCanvasPatchRequest) -> Result<NoteCanvasMutationResult, ApiError> {
        let ops = req.ops.clone();
        let outcome = self
            .commit_note_tx(&req.id, |mut ctx| async move {
                let ty = ctx.row.note_type;
                if ty != NoteType::Canvas {
                    return Err(refused(format!("note `{}` is `{}`, expected `canvas`", ctx.row.id, ty.as_str())));
                }
                let mut board = parse_board_from_disk(&ctx.disk_files)?;
                let mut changed_elements: Vec<(String, Value)> = Vec::new();
                let mut touched_ids: Vec<String> = Vec::new();
                let mut meta_changed = false;

                for entry in &ops {
                    match entry.op {
                        CanvasPatchOpKind::UpsertElement => {
                            let id = entry
                                .element_id
                                .as_deref()
                                .map(str::trim)
                                .filter(|s| !s.is_empty())
                                .ok_or_else(|| refused("canvas.patch upsertElement requires non-empty elementId"))?;
                            let raw_json = entry
                                .value_json
                                .as_deref()
                                .ok_or_else(|| refused(format!("canvas.patch upsertElement `{id}` requires valueJson")))?;
                            let val: Value = serde_json::from_str(raw_json).map_err(|e| refused(format!("canvas.patch invalid element json `{id}`: {e}")))?;
                            let el = decode_element_value(id, 0, &val).map_err(|e| refused(format!("canvas.patch decode element `{id}`: {e}")))?;
                            let encoded_val = encode_element_value(&el);
                            if let Some(slot) = board.elements.iter_mut().find(|existing| existing.id.0 == id) {
                                *slot = el;
                            } else {
                                board.elements.push(el);
                            }
                            changed_elements.push((id.to_owned(), encoded_val));
                            touched_ids.push(id.to_owned());
                        }
                        CanvasPatchOpKind::DeleteElement => {
                            let id = entry
                                .element_id
                                .as_deref()
                                .map(str::trim)
                                .filter(|s| !s.is_empty())
                                .ok_or_else(|| refused("canvas.patch deleteElement requires non-empty elementId"))?;
                            let before_len = board.elements.len();
                            board.elements.retain(|el| el.id.0 != id);
                            if board.elements.len() != before_len {
                                changed_elements.push((id.to_owned(), Value::Null));
                            }
                        }
                        CanvasPatchOpKind::SetMeta => {
                            let raw_json = entry.value_json.as_deref().ok_or_else(|| refused("canvas.patch setMeta requires valueJson"))?;
                            let val: Value = serde_json::from_str(raw_json).map_err(|e| refused(format!("canvas.patch invalid meta json: {e}")))?;
                            if let Some(obj) = val.as_object() {
                                if let Some(grid) = obj.get("grid") {
                                    board.meta.grid = grid_style_from_value(Some(grid));
                                }
                                if let Some(theme) = obj.get("theme").and_then(Value::as_str) {
                                    board.theme = Some(theme.to_owned());
                                }
                                if let Some(bg) = obj.get("background").and_then(Value::as_str) {
                                    board.meta.background = Some(bg.to_owned());
                                }
                                if let Some(vp) = obj.get("viewport") {
                                    board.viewport = viewport_from_value(Some(vp));
                                }
                                meta_changed = true;
                            }
                        }
                    }
                }

                if changed_elements.is_empty() && !meta_changed {
                    return Ok(NoteTxAction::Skip((ctx.row.seq, (Vec::new(), Rect2::new(0.0, 0.0, 0.0, 0.0)))));
                }
                board.sort_by_z();
                let bounds = board.content_bounds().unwrap_or(Rect2::new(0.0, 0.0, 0.0, 0.0));
                let encoded = encode_board_json(&board).map_err(refused)?;
                let written_metas = self
                    .storage
                    .write_files(
                        &ctx.row.id,
                        ty,
                        &ctx.row.title,
                        &[NoteFileWriteItem {
                            path: BOARD_FILE_PATH.to_owned(),
                            content: encoded.clone(),
                            encoding: Some(NoteFileEncoding::Utf8),
                            mime: Some("application/json".to_owned()),
                            expected_hash: None,
                        }],
                    )
                    .await?;

                sync_canvas_patches_into_doc(&ctx.doc, &board, &changed_elements).internal_ctx("collab sync canvas patches")?;
                write_board_json_entry_only(&ctx.doc)?;

                let effective_summary = req
                    .summary
                    .as_deref()
                    .map(str::trim)
                    .filter(|s| !s.is_empty())
                    .unwrap_or("Patch whiteboard elements")
                    .to_owned();
                let mut meta = commit_meta_for_maker(maker, Some(effective_summary), ctx.at);
                apply_origin_override(&mut meta, req.origin.as_deref());
                let record_human_touched = is_user_actor(&meta.author);

                ctx.disk_files.insert(BOARD_FILE_PATH.to_owned(), encoded.into_bytes());
                Ok(NoteTxAction::commit(
                    NoteTxCommit::with_commit(ctx.doc, ctx.disk_files, meta)
                        .written(written_metas)
                        .human_touched(record_human_touched),
                    (touched_ids, bounds),
                ))
            })
            .await?;

        let (seq, (created_ids, bounds)) = match outcome {
            super::commit_tx::NoteTxOutcome::Committed(edit, value) => (edit.seq, value),
            super::commit_tx::NoteTxOutcome::Skipped((seq, value)) => (seq, value),
        };
        Ok(NoteCanvasMutationResult {
            note_id: req.id.clone(),
            seq,
            frame_id: None,
            created_ids,
            bounds: rect_to_wire(bounds),
        })
    }

    /// Reads and parses `structure/board.json` for a `canvas` whiteboard note.
    pub async fn canvas_read_document(&self, note_id: &str) -> Result<(Note, BoardDoc), ApiError> {
        let note = self.get(note_id).await?;
        if note.note_type != NoteType::Canvas {
            return Err(refused(format!("note `{}` is `{}`, expected `canvas`", note.id, note.note_type.as_str())));
        }
        let doc = match self.storage.read_file(&note.id, &note.title, BOARD_FILE_PATH, None).await {
            Ok(file) => parse_board_json(&file.content).map_err(refused)?,
            Err(_) => BoardDoc::default(),
        };
        Ok((note, doc))
    }

    /// Reads a whiteboard and prepares structured meeting minutes (`structure/doc.json`)
    /// plus deduplicated `todo` sticky items ready for Issue creation.
    pub async fn canvas_prepare_meeting_wrap_up(&self, note_id: &str, custom_doc_title: Option<&str>) -> Result<PreparedMeetingWrapUp, ApiError> {
        let (board_note, board_doc) = self.canvas_read_document(note_id).await?;
        let summary = summarize_canvas(&board_doc);
        let doc_title = custom_doc_title
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(ToOwned::to_owned)
            .unwrap_or_else(|| format!("{} · Meeting Minutes", board_note.title));
        let markdown = render_meeting_minutes_markdown(&board_note.title, &board_note.id, &summary);
        let doc_struct = DocDocument {
            version: 1,
            blocks: markdown_to_blocks(&markdown),
        };
        let doc_json = serialize_doc_document(&doc_struct).map_err(refused)?;
        let todo_items = extract_deduped_todo_items(&summary, &board_note.title, &board_note.id);
        Ok(PreparedMeetingWrapUp {
            board_note_id: board_note.id,
            board_title: board_note.title,
            doc_title,
            doc_json,
            todo_items,
        })
    }
}

/// Prepared payload for archiving a collaborative whiteboard into a meeting minutes Doc and Issues.
#[derive(Debug, Clone)]
pub struct PreparedMeetingWrapUp {
    pub board_note_id: String,
    pub board_title: String,
    pub doc_title: String,
    pub doc_json: String,
    pub todo_items: Vec<(String, String)>,
}
