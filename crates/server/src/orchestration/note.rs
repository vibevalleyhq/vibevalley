//! Note, media, library, and issue-body orchestration (`orchestration::note`):
//! connects pure [`NoteManager`] with [`Chat`] announcements/channel lookup and
//! [`Board`] issue-body / base-agent-column workflows.

use std::path::PathBuf;
use std::sync::Arc;

use vibevalley_core::{CanonicalLink, SliceMask};
use vibevalley_i18n::t;
use vibevalley_kit::broadcast::subscribe;
use vibevalley_note::doc::{DocDocument, markdown_to_blocks, serialize_doc_document};
use vibevalley_protocol::{
    ApiError, AppliedIssue, BaseRunAgentColumnRequest, BaseRunAgentColumnResult, BizCode, Caller, EntityKind, EntityLink, EntityLinkDeleteRequest,
    EntityLinkListRequest, EntityLinkListResult, EntityLinkUpsertRequest, EntityRef, IssueUpdateInput, LinkOrigin, MediaUnderstandingAuthorizationRequest,
    MediaUnderstandingJob, Note, NoteCanvasMeetingWrapUpRequest, NoteCanvasMeetingWrapUpResult, NoteCanvasWrapUpIssue, NoteCard, NoteFileWriteRequest,
    NoteFileWriteResult, NoteListRequest, NoteRequest, NoteSuggestionCreateInput, NoteType, NoteUpdateRequest, NoteVersionRequest, RelationKind,
    SuggestionChange,
};

use crate::channel::{ChannelMessageEvent, Chat};
use crate::context::Context;
use crate::context::api::CallerContext;
use crate::issue::{Board, NewIssue};
use crate::note::{ExecutedAgentCellOutcome, Manager as NoteManager};

fn channel_sender(from: &str) -> String {
    if from == "user" { crate::channel::local_user_id() } else { from.to_owned() }
}

fn serialize_markdown_doc(markdown: &str) -> Result<String, ApiError> {
    let doc = DocDocument {
        version: 1,
        blocks: markdown_to_blocks(markdown),
    };
    serialize_doc_document(&doc).map_err(|e| ApiError::new(BizCode::NoteRefused, e))
}

/// Application-layer workflow coordinating `note`, `media`, `library`, `channel`, and `issue`.
pub struct NoteWorkflow {
    ctx: Arc<Context>,
    note: Arc<NoteManager>,
    channel: Arc<Chat>,
    board: Arc<Board>,
}

impl NoteWorkflow {
    pub fn start(ctx: Arc<Context>, note: Arc<NoteManager>, channel: Arc<Chat>, board: Arc<Board>) -> Arc<Self> {
        let wf = Arc::new(Self {
            ctx: ctx.clone(),
            note: note.clone(),
            channel: channel.clone(),
            board,
        });
        Self::spawn_bridges(&ctx, &note, &channel);
        wf
    }

    fn spawn_bridges(ctx: &Context, note: &Arc<NoteManager>, channel: &Arc<Chat>) {
        // 1. Media job completion/failure announcements -> Chat attachments.
        let media_rx = note.subscribe_media_announcements();
        let ch = Arc::downgrade(channel);
        let _ = subscribe("note.media_announcements", media_rx).spawn_on(&ctx.task, move |ann| {
            let ch = ch.clone();
            async move {
                let Some(chat) = ch.upgrade() else { return false };
                if let Err(err) = chat.post_attachments(&ann.from, &ann.channel, &ann.text, ann.attachments, ann.send_key).await {
                    tracing::warn!(channel = %ann.channel, error = %err, "media announcement post failed");
                }
                true
            }
        });

        // 2. Chat messages with attachments -> Library catalog indexing.
        let msg_rx = channel.subscribe_message_events();
        let lib = Arc::downgrade(&note.library);
        let _ = subscribe("note.chat_library", msg_rx).spawn_on(&ctx.task, move |ev| {
            let lib = lib.clone();
            async move {
                let (ChannelMessageEvent::Posted { message, .. } | ChannelMessageEvent::Edited(message)) = ev;
                let Some(library) = lib.upgrade() else { return false };
                let _ = library.record_said(&message).await;
                true
            }
        });
    }

    pub async fn list_notes(&self, req: &NoteListRequest) -> Result<Vec<Note>, ApiError> {
        let mut resolved = req.clone();
        if let Some(ch) = req.channel.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            resolved.channel = Some(self.channel.place_of(&crate::channel::local_user_id(), ch).await?);
        }
        self.note.list(&resolved).await
    }

    pub async fn create_for_caller(&self, ctx: &CallerContext, req: &NoteRequest) -> Result<Note, ApiError> {
        let (maker, _, _) = self.note.caller_meta(ctx);
        let sender = channel_sender(&maker.from);
        let mut resolved = req.clone();
        if let Some(ch) = req.channel.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            resolved.channel = Some(self.channel.place_of(&sender, ch).await?);
        }
        let created = self.note.create_for_caller(ctx, &resolved).await?;
        if req.announce != Some(false)
            && let Some(ch) = req.channel.as_deref().map(str::trim).filter(|s| !s.is_empty())
        {
            let say = NoteManager::say_for_note_event("server.note.made", &created.title, req.note.as_deref().unwrap_or(""));
            let card = NoteCard {
                id: created.id.clone(),
                title: created.title.clone(),
                note_type: created.note_type,
                version: 1,
                note: req.note.clone().unwrap_or_default(),
            };
            let _ = self
                .channel
                .post_card(&sender, ch, &say, card, maker.run.clone(), format!("note:{}:v1", created.id))
                .await;
        }
        Ok(created)
    }

    pub async fn version_for_caller(&self, ctx: &CallerContext, req: &NoteVersionRequest) -> Result<Note, ApiError> {
        self.note.version_for_caller(ctx, req).await
    }

    pub async fn write_for_caller(&self, ctx: &CallerContext, req: &NoteFileWriteRequest) -> Result<NoteFileWriteResult, ApiError> {
        self.note.write_for_caller(ctx, req).await
    }

    pub async fn authorize_understanding(&self, req: MediaUnderstandingAuthorizationRequest) -> Result<MediaUnderstandingJob, ApiError> {
        if !self.channel.place_exists(&req.channel) {
            return Err(ApiError::new(BizCode::MediaRefused, t("server.media.inputInvalid", &[])));
        }
        self.note.media.authorize_understanding(req).await
    }

    pub async fn start_understanding_for_caller(&self, caller: Caller, id: &str) -> Result<MediaUnderstandingJob, ApiError> {
        let ch = self.channel.clone();
        self.note
            .media
            .start_understanding_for_caller_with_agent(caller, id, move |channel| ch.orchestrator_in(channel))
            .await
    }

    pub async fn issue_update(&self, ctx: &CallerContext, mut r: IssueUpdateInput) -> Result<AppliedIssue, ApiError> {
        let current = self.board.get(&r.id).await?;
        if let Some(ref desc) = r.description
            && !matches!(ctx.caller, Caller::User)
        {
            let existing_note = self.note.get(&current.body_note_id).await?;
            let proposed_json = serialize_markdown_doc(desc)?;
            let _ = self
                .note
                .create_suggestion_for_caller(
                    ctx,
                    &NoteSuggestionCreateInput {
                        id: current.body_note_id.clone(),
                        path: "structure/doc.json".to_owned(),
                        base_rev: existing_note.seq,
                        base_hash: None,
                        change: SuggestionChange {
                            content: Some(proposed_json),
                            patch: None,
                            target: None,
                            delete: None,
                            summary: Some("Proposed update to issue body".to_owned()),
                        },
                        cursor_start: None,
                        cursor_end: None,
                        start_offset: None,
                        end_offset: None,
                    },
                )
                .await?;
            r.description = None;
        }

        let next_title = r.title.clone();
        let applied = self.board.issue_update_endpoint(r).await?;

        if let Some(title) = next_title
            && !title.trim().is_empty()
        {
            let _ = self
                .note
                .update(&NoteUpdateRequest {
                    id: applied.body_note_id.clone(),
                    title: Some(title),
                    parent_id: None,
                    sort_order: None,
                    in_tree: None,
                    issue: None,
                })
                .await;
        }

        Ok(applied)
    }

    pub async fn base_run_agent_column(&self, ctx: &CallerContext, r: &BaseRunAgentColumnRequest) -> Result<BaseRunAgentColumnResult, ApiError> {
        let plan = self.note.prepare_base_agent_column(r).await?;
        let mut outcomes = Vec::with_capacity(plan.tasks.len());
        for task in &plan.tasks {
            let mut outcome = ExecutedAgentCellOutcome {
                row_id: task.row_id.clone(),
                column_id: plan.column_id.clone(),
                target_column_id: task.target_column_id.clone(),
                status: "done".to_owned(),
                summary: format!("Prepared task: {}", task.row_title),
                session_id: None,
                spawned_issue_id: None,
            };
            if let Some(repo) = &task.spawn_issue_repo {
                match self
                    .board
                    .create(NewIssue {
                        title: task.row_title.clone(),
                        description: task.rendered_prompt.clone(),
                        repo: Some(PathBuf::from(repo)),
                        agent: task.agent_id.clone().unwrap_or_default(),
                        ..Default::default()
                    })
                    .await
                {
                    Ok(issue) => {
                        outcome.status = "spawned".to_owned();
                        outcome.summary = format!("Spawned issue #{}", issue.number);
                        outcome.spawned_issue_id = Some(issue.id);
                    }
                    Err(err) => {
                        outcome.status = "error".to_owned();
                        outcome.summary = err.to_string();
                    }
                }
            }
            outcomes.push(outcome);
        }
        let (maker, _, _) = self.note.caller_meta(ctx);
        self.note.apply_base_agent_column_outcomes(&maker, &plan, &outcomes).await
    }

    /// Archives a collaborative whiteboard into a structured Block Doc meeting minutes note
    /// linked back to the whiteboard, and optionally batch-creates Issues from `todo` stickies.
    pub async fn canvas_meeting_wrap_up(
        &self,
        ctx: &CallerContext,
        req: &NoteCanvasMeetingWrapUpRequest,
    ) -> Result<NoteCanvasMeetingWrapUpResult, ApiError> {
        let prepared = self
            .note
            .canvas_prepare_meeting_wrap_up(&req.id, req.doc_title.as_deref())
            .await?;

        let created_doc = self
            .create_for_caller(
                ctx,
                &NoteRequest {
                    title: prepared.doc_title.clone(),
                    note_type: NoteType::Doc,
                    parent_id: Some(prepared.board_note_id.clone()),
                    sort_order: None,
                    in_tree: Some(true),
                    content: Some(prepared.doc_json),
                    markdown: None,
                    files: None,
                    announce: Some(false),
                    note: None,
                    channel: req.channel.clone(),
                    issue: None,
                },
            )
            .await?;

        let _ = self
            .entity_link_upsert(
                ctx,
                &EntityLinkUpsertRequest {
                    source: EntityRef::Note { id: created_doc.id.clone() },
                    kind: RelationKind::Link,
                    target: EntityRef::Note {
                        id: prepared.board_note_id.clone(),
                    },
                    origin: None,
                    reason: Some("Meeting minutes archived from whiteboard".to_owned()),
                },
            )
            .await;

        let mut created_issues = Vec::new();
        if req.create_issues == Some(true) {
            let repo_path = req
                .repo
                .as_deref()
                .map(str::trim)
                .filter(|s| !s.is_empty())
                .map(PathBuf::from);
            for (title, description) in prepared.todo_items {
                if let Ok(issue) = self
                    .board
                    .create(NewIssue {
                        title,
                        description,
                        repo: repo_path.clone(),
                        ..Default::default()
                    })
                    .await
                {
                    let _ = self
                        .entity_link_upsert(
                            ctx,
                            &EntityLinkUpsertRequest {
                                source: EntityRef::Note { id: created_doc.id.clone() },
                                kind: RelationKind::Link,
                                target: EntityRef::Issue { id: issue.id.clone() },
                                origin: None,
                                reason: Some("Action item from whiteboard meeting".to_owned()),
                            },
                        )
                        .await;
                    created_issues.push(NoteCanvasWrapUpIssue {
                        id: issue.id,
                        number: issue.number,
                        title: issue.title,
                    });
                }
            }
        }

        Ok(NoteCanvasMeetingWrapUpResult {
            doc_id: created_doc.id,
            doc_title: created_doc.title,
            created_issues,
        })
    }

    async fn resolve_entity_ref(&self, raw: &EntityRef) -> Result<EntityRef, ApiError> {
        let trimmed = raw.id().trim();
        if trimmed.is_empty() {
            return Err(ApiError::new(BizCode::InternalError, "entityId must not be empty"));
        }
        if raw.entity_kind() == EntityKind::Issue
            && let Some(found) = self
                .board
                .issue(trimmed)
                .await
                .map_err(|e| ApiError::new(BizCode::InternalError, e.to_string()))?
        {
            return Ok(EntityRef::Issue { id: found.id });
        }
        Ok(EntityRef::from_parts(raw.entity_kind(), trimmed))
    }

    pub async fn entity_link_list(&self, req: &EntityLinkListRequest) -> Result<EntityLinkListResult, ApiError> {
        let entity_id = if req.entity_kind == EntityKind::Issue {
            self.board
                .issue(req.entity_id.trim())
                .await
                .ok()
                .flatten()
                .map(|i| i.id)
                .unwrap_or_else(|| req.entity_id.trim().to_owned())
        } else {
            req.entity_id.trim().to_owned()
        };
        let normalized = EntityLinkListRequest {
            entity_kind: req.entity_kind,
            entity_id,
            kind: req.kind,
            origin: req.origin,
        };
        self.ctx
            .service
            .link
            .list_for_entity(&normalized)
            .await
            .map_err(|e| ApiError::new(BizCode::InternalError, e.to_string()))
    }

    pub async fn entity_link_upsert(&self, ctx: &CallerContext, req: &EntityLinkUpsertRequest) -> Result<EntityLink, ApiError> {
        let source = self.resolve_entity_ref(&req.source).await?;
        let target = self.resolve_entity_ref(&req.target).await?;
        let origin = match ctx.caller {
            Caller::Orchestrator | Caller::Session => LinkOrigin::Agent,
            _ => match req.origin {
                Some(LinkOrigin::Parsed) => {
                    return Err(ApiError::new(BizCode::InternalError, "cannot manually upsert parsed origin links"));
                }
                Some(explicit_or_agent) => explicit_or_agent,
                None => LinkOrigin::Explicit,
            },
        };
        let (maker, _, _) = self.note.caller_meta(ctx);
        let created_by = if maker.by.trim().is_empty() { "user:self".to_owned() } else { maker.by };
        let canon = CanonicalLink::from_wire(source, req.kind, target, origin, req.reason.clone(), created_by, self.ctx.now())
            .map_err(|e| ApiError::new(BizCode::InternalError, e.to_string()))?;

        let link = if canon.kind == RelationKind::PrimaryThread {
            self.channel.bind_issue_primary_thread(canon.source.id(), canon.target.id()).await?;
            self.ctx
                .service
                .link
                .upsert(&canon)
                .await
                .map_err(|e| ApiError::new(BizCode::InternalError, e.to_string()))?
        } else {
            self.ctx
                .service
                .link
                .upsert(&canon)
                .await
                .map_err(|e| ApiError::new(BizCode::InternalError, e.to_string()))?
        };
        self.ctx.mark_dirty(SliceMask::BOARD | SliceMask::COLLAB);
        Ok(link)
    }

    pub async fn entity_link_delete(&self, _ctx: &CallerContext, req: &EntityLinkDeleteRequest) -> Result<(), ApiError> {
        let source = self.resolve_entity_ref(&req.source).await?;
        let target = self.resolve_entity_ref(&req.target).await?;
        self.ctx
            .service
            .link
            .delete(&source, req.kind, &target)
            .await
            .map_err(|e| ApiError::new(BizCode::InternalError, e.to_string()))?;
        self.ctx.mark_dirty(SliceMask::BOARD | SliceMask::COLLAB);
        Ok(())
    }

    pub fn ctx(&self) -> &Arc<Context> {
        &self.ctx
    }
}
