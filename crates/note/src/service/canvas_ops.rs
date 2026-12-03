//! Transactional multi-agent collaborative whiteboard operations (`note.canvas.*`)
//! backed by Loro CRDT and automatic live presence broadcasting (#367).

use serde_json::Value;
use vibevalley_core::error::ApiResultExt as _;
use vibevalley_protocol::{
    ApiError, CanvasAgentPresence, JsNumber, Note, NoteCanvasAddStickyRequest, NoteCanvasAllocateFrameRequest, NoteCanvasApplyTemplateRequest,
    NoteCanvasApplyTemplateResult, NoteCanvasDrawFlowchartRequest, NoteCanvasFrameResult, NoteCanvasMutationResult, NoteCanvasPinImageRequest,
    NoteFileEncoding, NoteFileWriteItem, NotePresence, NotePresenceKind, NotePresenceUpdateRequest, NoteType, WhiteboardTemplateMode,
};

use super::collab_ops::{commit_meta_for_maker, upsert_file_for_write};
use super::commit_tx::{NoteTxAction, NoteTxCommit, apply_origin_override};
use super::{Maker, NoteManager, is_user_actor, new_id, refused};
use crate::canvas::{
    BOARD_FILE_PATH, CanvasDocument, Rect, add_sticky, allocate_frame, apply_meeting_template, draw_flowchart, extract_deduped_todo_items, pin_image,
    render_meeting_minutes_markdown, summarize_canvas, sync_canvas_patches_into_doc,
};
use crate::doc::{DocDocument, markdown_to_blocks, serialize_doc_document};

const AGENT_PRESENCE_TONES: [&str; 5] = ["water", "leaf", "wheat", "berry", "accent"];

fn deterministic_agent_tone(id: &str) -> String {
    let hash = id.bytes().fold(0usize, |acc, b| acc.wrapping_mul(31).wrapping_add(b as usize));
    AGENT_PRESENCE_TONES[hash % AGENT_PRESENCE_TONES.len()].to_owned()
}

fn parse_board_from_disk(disk_files: &std::collections::BTreeMap<String, Vec<u8>>) -> Result<CanvasDocument, ApiError> {
    if let Some(bytes) = disk_files.get(BOARD_FILE_PATH)
        && let Ok(text) = std::str::from_utf8(bytes)
    {
        CanvasDocument::parse(text).map_err(refused)
    } else {
        Ok(CanvasDocument::default())
    }
}

fn display_name_for_actor(raw: &str) -> String {
    let trimmed = raw.trim();
    let stripped = trimmed
        .strip_prefix("agent:")
        .or_else(|| trimmed.strip_prefix("orchestrator:"))
        .or_else(|| trimmed.strip_prefix("session:"))
        .unwrap_or(trimmed);
    if stripped.is_empty() {
        "Agent".to_owned()
    } else {
        stripped.to_owned()
    }
}

struct CanvasPresenceBroadcast<'a> {
    note_id: &'a str,
    maker: &'a Maker,
    origin: Option<&'a str>,
    agent: Option<&'a CanvasAgentPresence>,
    target_id: &'a str,
    bounds: Rect,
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
        let explicit_id = agent.and_then(|a| a.id.as_deref()).map(str::trim).filter(|s| !s.is_empty());
        let origin_clean = origin.map(str::trim).filter(|s| !s.is_empty());
        let peer_id = if let Some(id) = explicit_id {
            id.to_owned()
        } else if let Some(orig) = origin_clean {
            orig.to_owned()
        } else if !maker.by.trim().is_empty() {
            maker.by.trim().to_owned()
        } else {
            return;
        };
        if is_user_actor(&peer_id) && explicit_id.is_none() {
            return;
        }
        let name = agent
            .and_then(|a| a.name.as_deref())
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(ToOwned::to_owned)
            .unwrap_or_else(|| display_name_for_actor(&peer_id));
        let color = agent
            .and_then(|a| a.color.as_deref())
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(ToOwned::to_owned)
            .unwrap_or_else(|| deterministic_agent_tone(&peer_id));
        let avatar = agent
            .and_then(|a| a.avatar.as_deref())
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(ToOwned::to_owned);
        let status = agent
            .and_then(|a| a.status.as_deref())
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .unwrap_or(default_status)
            .to_owned();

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
                    path: Some(BOARD_FILE_PATH.to_owned()),
                    viewport: None,
                    session_id: (!maker.from.is_empty() && maker.from != maker.by).then(|| maker.from.clone()),
                    updated_at: self.host.now(),
                }),
                peer_id: None,
            })
            .await;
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
        F: FnOnce(&mut CanvasDocument) -> Result<(T, Vec<(String, Value)>), String>,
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

                let encoded = board.serialize().map_err(refused)?;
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
                upsert_file_for_write(&ctx.doc, BOARD_FILE_PATH, "application/json", encoded.as_bytes())?;

                let effective_summary = summary
                    .map(str::trim)
                    .filter(|s| !s.is_empty())
                    .unwrap_or(default_summary)
                    .to_owned();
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
            bounds: bounds.to_wire(),
        })
    }

    /// Draws a structured auto-laid-out flowchart inside a target Frame in one atomic CRDT commit.
    pub async fn canvas_draw_flowchart(&self, maker: &Maker, req: &NoteCanvasDrawFlowchartRequest) -> Result<NoteCanvasMutationResult, ApiError> {
        let fallback_frame_id = new_id("frm");
        let (seq, (frame_id, created_ids, bounds)) = self
            .commit_canvas_mutation(
                &req.id,
                maker,
                req.origin.as_deref(),
                req.summary.as_deref(),
                "Draw whiteboard flowchart",
                |board| {
                    let m = draw_flowchart(board, req, &fallback_frame_id)?;
                    Ok(((m.frame_id.unwrap_or_default(), m.created_ids, m.bounds), m.changed))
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
            default_status: "绘制流程图…",
        })
        .await;

        Ok(NoteCanvasMutationResult {
            note_id: req.id.clone(),
            seq,
            frame_id: Some(frame_id),
            created_ids,
            bounds: bounds.to_wire(),
        })
    }

    /// Posts a categorized sticky note (`topic`, `decision`, `risk`, `todo`) on a `canvas` whiteboard.
    pub async fn canvas_add_sticky(&self, maker: &Maker, req: &NoteCanvasAddStickyRequest) -> Result<NoteCanvasMutationResult, ApiError> {
        let generated_id = new_id("stk");
        let (seq, (frame_id, created_ids, bounds)) = self
            .commit_canvas_mutation(
                &req.id,
                maker,
                req.origin.as_deref(),
                req.summary.as_deref(),
                "Add whiteboard sticky note",
                |board| {
                    let m = add_sticky(board, req, &generated_id)?;
                    Ok(((m.frame_id, m.created_ids, m.bounds), m.changed))
                },
            )
            .await?;

        if let Some(target_id) = created_ids.first() {
            self.broadcast_canvas_agent_presence(CanvasPresenceBroadcast {
                note_id: &req.id,
                maker,
                origin: req.origin.as_deref(),
                agent: req.agent.as_ref(),
                target_id,
                bounds,
                default_status: "贴便签…",
            })
            .await;
        }

        Ok(NoteCanvasMutationResult {
            note_id: req.id.clone(),
            seq,
            frame_id,
            created_ids,
            bounds: bounds.to_wire(),
        })
    }

    /// Pins a generated or local image card (`type: "image"`) onto a `canvas` whiteboard.
    pub async fn canvas_pin_image(&self, maker: &Maker, req: &NoteCanvasPinImageRequest) -> Result<NoteCanvasMutationResult, ApiError> {
        let generated_id = new_id("img");
        let (seq, (frame_id, created_ids, bounds)) = self
            .commit_canvas_mutation(
                &req.id,
                maker,
                req.origin.as_deref(),
                req.summary.as_deref(),
                "Pin image card on whiteboard",
                |board| {
                    let m = pin_image(board, req, &generated_id)?;
                    Ok(((m.frame_id, m.created_ids, m.bounds), m.changed))
                },
            )
            .await?;

        if let Some(target_id) = created_ids.first() {
            self.broadcast_canvas_agent_presence(CanvasPresenceBroadcast {
                note_id: &req.id,
                maker,
                origin: req.origin.as_deref(),
                agent: req.agent.as_ref(),
                target_id,
                bounds,
                default_status: "贴图…",
            })
            .await;
        }

        Ok(NoteCanvasMutationResult {
            note_id: req.id.clone(),
            seq,
            frame_id,
            created_ids,
            bounds: bounds.to_wire(),
        })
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
            .commit_canvas_mutation(
                &req.id,
                maker,
                req.origin.as_deref(),
                req.summary.as_deref(),
                &default_summary,
                |board| {
                    let applied = apply_meeting_template(board, req)?;
                    let changed = applied.changed.clone();
                    Ok((applied, changed))
                },
            )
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
            bounds: applied.bounds.to_wire(),
        })
    }

    /// Reads and parses `structure/board.json` for a `canvas` whiteboard note.
    pub async fn canvas_read_document(&self, note_id: &str) -> Result<(Note, CanvasDocument), ApiError> {
        let note = self.get(note_id).await?;
        if note.note_type != NoteType::Canvas {
            return Err(refused(format!(
                "note `{}` is `{}`, expected `canvas`",
                note.id,
                note.note_type.as_str()
            )));
        }
        let doc = match self.storage.read_file(&note.id, &note.title, BOARD_FILE_PATH, None).await {
            Ok(file) => CanvasDocument::parse(&file.content).map_err(refused)?,
            Err(_) => CanvasDocument::default(),
        };
        Ok((note, doc))
    }

    /// Reads a whiteboard and prepares structured meeting minutes (`structure/doc.json`)
    /// plus deduplicated `todo` sticky items ready for Issue creation.
    pub async fn canvas_prepare_meeting_wrap_up(
        &self,
        note_id: &str,
        custom_doc_title: Option<&str>,
    ) -> Result<PreparedMeetingWrapUp, ApiError> {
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
