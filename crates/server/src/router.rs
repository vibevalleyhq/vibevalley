//! Thin compile-time exhaustive [`Router`] implementing [`Server`] over all
//! `EndpointId`, `NativeEndpointId`, and `SubscriptionId` variants via the
//! shared 4-stage RPC [`Pipeline`].

mod glue;

use std::future::ready;
use std::sync::{Arc, Weak};

use serde_json::Value;
use vibevalley_protocol::{ApiError, BizCode, Caller, EndpointId, EndpointId as E, Envelope, Health, LiveEvent, SliceKind, ops as o};

pub(crate) use self::glue::AppCore;
pub use self::glue::SHUTDOWN_BUDGET;
use crate::context::{SliceSubscription, bridge_live_receiver};
use crate::gateway::api::{
    BoxFuture, CallerContext, GatewayMeta, GatewayPorts, Server, SharedFaultGate, SharedHostDebug, flush_and_snapshot_json, flush_and_subscribe_slice,
    handle_boxed as h, handle_sync_boxed as hs, handle_void_boxed as hv, ok_boxed as ok, ok_fut_boxed as ok_fut, ok_json, ok_try_boxed as ok_try,
    open_subscription_channel, run_rpc,
};
use crate::gateway::remote::Remote;

pub struct Router {
    pub(crate) me: Weak<Self>,
    pub(crate) core: Arc<AppCore>,
    pub(crate) remote: Arc<Remote>,
    pub(crate) gw: GatewayMeta,
}

impl Router {
    pub(crate) fn new(core: Arc<AppCore>, remote: Arc<Remote>, gw: GatewayMeta) -> Arc<Self> {
        Arc::new_cyclic(|me| Self {
            me: me.clone(),
            core,
            remote,
            gw,
        })
    }

    fn server_arc(&self) -> Result<Arc<dyn Server>, ApiError> {
        self.me
            .upgrade()
            .map(|r| r as Arc<dyn Server>)
            .ok_or_else(|| ApiError::new(BizCode::ServiceUnavailable, "router dropped"))
    }

    pub async fn call_as(&self, caller: Caller, op: &str, payload: Value) -> Envelope {
        self.dispatch_op(CallerContext::from_caller(caller), op.to_owned(), payload).await
    }

    pub(crate) async fn dispatch_op(&self, ctx: CallerContext, op: String, payload: Value) -> Envelope {
        run_rpc(
            self,
            &self.gw,
            ctx,
            op,
            payload,
            |r, c, id, p| r.dispatch_endpoint(c, id, p),
            |r, n| Box::pin(glue::dispatch_native_domain(&r.core.storage, n)),
        )
        .await
    }

    fn dispatch_endpoint<'a>(&'a self, ctx: &'a CallerContext, id: EndpointId, p: Value) -> BoxFuture<'a, Result<Value, ApiError>> {
        let (c, clk, cal, n) = (&self.core, &*self.core.ctx.clock, ctx.caller, &self.core.note);
        let (pr, mem, orch, w) = (&c.agent.profile, &c.agent.memory, &c.agent.orchestrator, &c.orchestration);
        let (m, lib, ch, rt) = (&n.media, &n.library, &c.channel, &c.runtime);
        let (brd, st, dbg, se) = (&c.board, &c.storage, &c.debug, rt.session_engine());
        match id {
            E::AgentList => ok(pr.all()),
            E::AgentValidate => h::<o::AgentValidate, _, _, ApiError>(p, |r| async move { Ok(pr.validate(&r.agents).await) }),
            E::AgentCreate => h::<o::AgentCreate, _, _, _>(p, |r| pr.agent_create(r)),
            E::AgentUpdate => h::<o::AgentUpdate, _, _, _>(p, |r| pr.agent_update(r)),
            E::AgentRegister => h::<o::AgentRegister, _, _, _>(p, |r| pr.agent_register(r)),
            E::AgentDelete => hv::<o::AgentDelete, _, _, _, _>(p, |r| async move { pr.agent_delete(&r.id).await }),
            E::AgentPreviewDelete => hs::<o::AgentPreviewDelete, _, _>(p, |r| pr.agent_preview_delete(&r.id)),
            E::AgentTemplateList => ok_fut(pr.templates()),
            E::AgentTemplateInstall => {
                h::<o::AgentTemplateInstall, _, _, _>(p, |r| async move { pr.agent_template_install(&r.id, r.runtime.as_deref()).await })
            }
            E::AgentTemplateUpdate => h::<o::AgentTemplateUpdate, _, _, _>(p, |r| async move { pr.agent_template_update(&r.agent).await }),
            E::AgentTemplateAdd => h::<o::AgentTemplateAdd, _, _, _>(p, |r| async move { pr.agent_template_add(&r.path).await }),
            E::AgentTemplateDelete => hv::<o::AgentTemplateDelete, _, _, _, _>(p, |r| async move { pr.agent_template_delete(&r.id).await }),
            E::SkillList => ok(pr.skills()),
            E::SkillCreate => h::<o::SkillCreate, _, _, _>(p, |r| pr.skill_create(r)),
            E::SkillUpdate => h::<o::SkillUpdate, _, _, _>(p, |r| pr.skill_update(r)),
            E::SkillDelete => hv::<o::SkillDelete, _, _, _, _>(p, |r| async move { pr.skill_delete(&r.id).await }),
            E::RuntimeList => ok(pr.runtimes()),
            E::RuntimeRefresh => h::<o::RuntimeRefresh, _, _, _>(p, |r| async move { pr.runtime_refresh(&r.id).await }),
            E::RuntimeSettingUpdate => h::<o::RuntimeSettingUpdate, _, _, _>(p, |r| pr.runtime_setting_update_input(r)),
            E::RuntimeMcpList => hs::<o::RuntimeMcpList, _, ApiError>(p, |r| Ok(rt.list_mcp_hosts_endpoint(r))),
            E::RuntimeMcpInstall => hs::<o::RuntimeMcpInstall, _, _>(p, |r| rt.install_mcp_host_endpoint(r)),
            E::RuntimeMcpUninstall => hs::<o::RuntimeMcpUninstall, _, _>(p, |r| rt.uninstall_mcp_host_endpoint(r)),
            E::RuntimeMcpServerList => h::<o::RuntimeMcpServerList, _, _, _>(p, |r| rt.list_host_mcp_servers(r)),
            E::RuntimeMcpServerSave => h::<o::RuntimeMcpServerSave, _, _, _>(p, |r| glue::mcp_save(c, r)),
            E::RuntimeMcpServerToggle => h::<o::RuntimeMcpServerToggle, _, _, _>(p, |r| glue::mcp_toggle(c, r)),
            E::RuntimeMcpServerRemove => h::<o::RuntimeMcpServerRemove, _, _, _>(p, |r| glue::mcp_remove(c, r)),
            E::MemoryList => h::<o::MemoryList, _, _, ApiError>(p, |r| async move { Ok(mem.list(&r.agent).await) }),
            E::MemoryRecall => h::<o::MemoryRecall, _, _, ApiError>(p, |r| async move { Ok(mem.recall_preview(r).await) }),
            E::MemoryCreate => h::<o::MemoryCreate, _, _, _>(p, |r| mem.create_endpoint(cal, ctx.client.as_ref().map(|x| x.id.as_str()), r)),
            E::MemorySearch => h::<o::MemorySearch, _, _, ApiError>(p, |r| async move { Ok(mem.search(r).await) }),
            E::MemoryDelete => hv::<o::MemoryDelete, _, _, _, _>(p, |r| async move { mem.forget(&r.agent, &r.memory).await }),
            E::MemoryPreviewDelete => h::<o::MemoryPreviewDelete, _, _, _>(p, |r| async move { mem.preview_forget(&r.agent, &r.memory).await }),
            E::RepoPrSubmit => h::<o::RepoPrSubmit, _, _, _>(p, |r| async move { c.pull.submit_pr(cal, &r).await }),
            E::GithubGet => ok(c.repo.github_status()),
            E::GithubRefresh => ok_fut(c.repo.refresh_github()),
            E::RepoList => ok_fut(brd.repo_summaries_with_health(&c.repo, clk.now_ms())),
            E::RepoValidate => hs::<o::RepoValidate, _, ApiError>(p, |r| Ok(c.repo.validate_repo(&r))),
            E::RepoCreate => h::<o::RepoCreate, _, _, _>(p, |r| async move { c.repo.create_repo(&r).await }),
            E::RepoMount => h::<o::RepoMount, _, _, _>(p, |r| async move { c.repo.mount_repo(&r).await }),
            E::RepoUnmount => hv::<o::RepoUnmount, _, _, _, _>(p, |r| async move { c.repo.unmount_repo(&r.id).await }),
            E::RepoLanguageList => h::<o::RepoLanguageList, _, _, _>(p, |r| async move { c.repo.languages_endpoint(&r.id).await }),
            E::RepoTemplateList => h::<o::RepoTemplateList, _, _, _>(p, |r| async move { glue::repo_templates(c, &r.id).await }),
            E::RepoActivityGet => h::<o::RepoActivityGet, _, _, _>(p, |r| async move { c.repo.activity_endpoint(&r.id).await }),
            E::SessionStop => hv::<o::SessionStop, _, _, _, _>(p, |r| async move { w.issue.stop_session(&r.id).await }),
            E::SessionList => h::<o::SessionList, _, _, _>(p, |r| se.list_settled(r.profile, r.controller, r.limit)),
            E::SessionGet => h::<o::SessionGet, _, _, _>(p, |r| async move { se.get_settled(&r.id).await }),
            E::SessionEventList => h::<o::SessionEventList, _, _, ApiError>(p, |r| async move { Ok(se.event_list(&r).await) }),
            E::SessionOpenWorkspace => h::<o::SessionOpenWorkspace, _, _, _>(p, |r| se.open_workspace(r)),
            E::SessionCloseWorkspace => hv::<o::SessionCloseWorkspace, _, _, _, ApiError>(p, |r| async move {
                se.close_workspace(&r.id).await;
                Ok(())
            }),
            E::SessionSend => h::<o::SessionSend, _, _, _>(p, |r| glue::session_send(c, ctx, r)),
            E::SessionRespondPermission => hv::<o::SessionRespondPermission, _, _, _, _>(p, |r| se.respond_permission(r)),
            E::SessionRespondInteraction => hv::<o::SessionRespondInteraction, _, _, _, _>(p, |r| se.respond_interaction(r)),
            E::SessionSetConfig => h::<o::SessionSetConfig, _, _, _>(p, |r| se.set_workspace_config(r)),
            E::SessionChildTranscript => h::<o::SessionChildTranscript, _, _, _>(p, |r| se.read_child_transcript(r)),
            E::SessionCompact => h::<o::SessionCompact, _, _, _>(p, |r| async move { orch.compact_session(&r.id).await }),
            E::SessionRunCode => h::<o::SessionRunCode, _, _, _>(p, |r| orch.run_code(r)),
            E::SessionEvalCreate => h::<o::SessionEvalCreate, _, _, _>(p, |r| async move { orch.mark_wrong(r.id.as_deref(), r.on.0 as i64, &r.want).await }),
            E::SessionApprovalList => h::<o::SessionApprovalList, _, _, _>(p, |r| async move { orch.approvals(r.id.as_deref()).await }),
            E::SessionApprovalResolve => hv::<o::SessionApprovalResolve, _, _, _, _>(p, |r| orch.resolve_approval(r)),
            E::IssueConversationGet => h::<o::IssueConversationGet, _, _, _>(p, |r| async move { w.issue.conversation(&r.id).await }),
            E::IssueGithubList => h::<o::IssueGithubList, _, _, _>(p, |r| async move { c.pull.issue_github(&r.id).await }),
            E::IssueCommentList => {
                h::<o::IssueCommentList, _, _, _>(p, |r| async move { brd.list_comments(&r.id, r.limit.map(|n| n.0 as usize), r.before).await })
            }
            E::IssueCommentCreate => h::<o::IssueCommentCreate, _, _, _>(p, |r| async move { glue::issue_comment_create(c, cal, &r).await }),
            E::IssueCommentDelete => hv::<o::IssueCommentDelete, _, _, _, _>(p, |r| async move { brd.delete_comment(&r.id, &r.comment_id).await }),
            E::IssueDiffGet => h::<o::IssueDiffGet, _, _, _>(p, |r| async move { glue::issue_diff(c, cal, &r).await }),
            E::IssueHistoryList => ok_try(w.issue.history_list(clk)),
            E::IssueList => h::<o::IssueList, _, _, _>(p, |r| async move { w.issue.list(&r, clk).await }),
            E::IssueReview => h::<o::IssueReview, _, _, _>(p, |r| glue::issue_review(c, r)),
            E::IssueSplit => h::<o::IssueSplit, _, _, _>(p, |r| async move { glue::issue_split(c, &r).await }),
            E::IssueGet => h::<o::IssueGet, _, _, _>(p, |r| async move { w.issue.get(&r.id).await }),
            E::IssueRunList => h::<o::IssueRunList, _, _, _>(p, |r| async move { brd.issue_runs(&r.id).await }),
            E::IssueTimelineGet => h::<o::IssueTimelineGet, _, _, _>(p, |r| async move { brd.issue_timeline(&r.id).await }),
            E::IssueCreate => h::<o::IssueCreate, _, _, _>(p, |r| async move { w.issue.create(&r).await }),
            E::IssueUpdate => h::<o::IssueUpdate, _, _, _>(p, |r| w.note.issue_update(ctx, r)),
            E::IssueEvidenceAttach => h::<o::IssueEvidenceAttach, _, _, _>(p, |r| async move { n.issue_evidence_attach_for_caller(ctx, &r).await }),
            E::IssueDelete => hv::<o::IssueDelete, _, _, _, _>(p, |r| async move { brd.delete_issue(&r.id).await }),
            E::IssuePreviewDelete => h::<o::IssuePreviewDelete, _, _, _>(p, |r| async move { brd.preview_delete_issue(&r.id).await }),
            E::IssueStatusUpdate => h::<o::IssueStatusUpdate, _, _, _>(p, |r| async move { glue::issue_status_update(c, &r).await }),
            E::IssueStatusPreviewUpdate => h::<o::IssueStatusPreviewUpdate, _, _, _>(p, |r| async move { brd.preview_status_update(&r).await }),
            E::IssueRefine => h::<o::IssueRefine, _, _, _>(p, |r| async move { w.issue.refine(&r).await }),
            E::IssueRetroGet => h::<o::IssueRetroGet, _, _, _>(p, |r| async move { brd.issue_retro_endpoint(&r, clk).await }),
            E::IssueDigestGet => h::<o::IssueDigestGet, _, _, _>(p, |r| async move { brd.issue_digest_get_endpoint(&r, clk).await }),
            E::IssueTriageList => ok_try(brd.triage_list(clk)),
            E::IssueTriageSuggest => h::<o::IssueTriageSuggest, _, _, _>(p, |r| brd.issue_triage_suggest_endpoint(cal, r, clk)),
            E::IssueTriageConfirm => h::<o::IssueTriageConfirm, _, _, _>(p, |r| async move { w.issue.confirm_triage(&r, clk).await }),
            E::IssueTriageDismiss => hv::<o::IssueTriageDismiss, _, _, _, _>(p, |r| async move { brd.dismiss_triage(&r).await }),
            E::CronCreate => h::<o::CronCreate, _, _, _>(p, |r| w.cron.create_endpoint(cal, r)),
            E::CronList => ok_try(c.cron.list()),
            E::CronUpdate => hv::<o::CronUpdate, _, _, _, _>(p, |r| async move { c.cron.update_endpoint(&r.id, r.enabled).await }),
            E::CronDelete => hv::<o::CronDelete, _, _, _, _>(p, |r| async move { c.cron.remove(&r.id).await }),
            E::CronPreviewDelete => h::<o::CronPreviewDelete, _, _, _>(p, |r| async move { c.cron.preview_remove(&r.id).await }),
            E::ChannelMessageSend => hv::<o::ChannelMessageSend, _, _, _, _>(p, |r| glue::channel_send(c, r)),
            E::ChannelCreate => h::<o::ChannelCreate, _, _, _>(p, |r| ch.handle_create(r)),
            E::ChannelUpdate => h::<o::ChannelUpdate, _, _, _>(p, |r| ch.handle_update(r)),
            E::ChannelMessageList => h::<o::ChannelMessageList, _, _, _>(p, |r| ch.handle_message_list(r)),
            E::ChannelMarkRead => hv::<o::ChannelMarkRead, _, _, _, _>(p, |r| ch.handle_mark_read(r)),
            E::ChannelMessageUpdate => h::<o::ChannelMessageUpdate, _, _, _>(p, |r| ch.handle_message_update(r)),
            E::ChannelMessageDelete => hv::<o::ChannelMessageDelete, _, _, _, _>(p, |r| ch.handle_message_delete(r)),
            E::ChannelMessagePreviewDelete => h::<o::ChannelMessagePreviewDelete, _, _, _>(p, |r| ch.handle_message_preview_delete(r)),
            E::ChannelMessageSearch => h::<o::ChannelMessageSearch, _, _, _>(p, |r| ch.handle_message_search(r)),
            E::ChannelReactionSet => h::<o::ChannelReactionSet, _, _, _>(p, |r| ch.handle_reaction_set(r)),
            E::ChannelPinSet => h::<o::ChannelPinSet, _, _, _>(p, |r| ch.handle_pin_set(r)),
            E::ChannelPinList => h::<o::ChannelPinList, _, _, _>(p, |r| ch.handle_pin_list(r)),
            E::ChannelThreadCreate => h::<o::ChannelThreadCreate, _, _, _>(p, |r| ch.handle_thread_create(r)),
            E::ChannelArchiveSet => hv::<o::ChannelArchiveSet, _, _, _, _>(p, |r| ch.handle_archive_set(r)),
            E::ChannelDelete => hv::<o::ChannelDelete, _, _, _, _>(p, |r| ch.handle_delete(r)),
            E::ChannelPreviewDelete => h::<o::ChannelPreviewDelete, _, _, _>(p, |r| ch.handle_preview_delete(r)),
            E::ChannelDirectCreate => h::<o::ChannelDirectCreate, _, _, _>(p, |r| async move { glue::channel_direct(c, &r.agent, r.from).await }),
            E::ChannelNotifySet => hv::<o::ChannelNotifySet, _, _, _, _>(p, |r| ch.handle_notify_set(r)),
            E::ChannelMarkUnread => hv::<o::ChannelMarkUnread, _, _, _, _>(p, |r| ch.handle_mark_unread(r)),
            E::ChannelList => ok_try(ch.handle_list()),
            E::ChannelUnreadList => ok_fut(ch.handle_unread_list()),
            E::AttachmentCreate => h::<o::AttachmentCreate, _, _, _>(p, |r| st.attach(r)),
            E::AttachmentImportPath => h::<o::AttachmentImportPath, _, _, _>(p, |r| st.import_path(r)),
            E::MediaInputCreate => h::<o::MediaInputCreate, _, _, _>(p, |r| async move { st.create_input(&r).await }),
            E::MediaInputAdopt => h::<o::MediaInputAdopt, _, _, _>(p, |r| async move { st.adopt_input(&r.attachment).await }),
            E::MediaInputList => ok_try(st.list_inputs()),
            E::MediaInputDelete => hv::<o::MediaInputDelete, _, _, _, _>(p, |r| async move { st.delete_input(&r.id).await }),
            E::MediaInputPreviewDelete => h::<o::MediaInputPreviewDelete, _, _, _>(p, |r| async move { st.preview_delete_input(&r.id).await }),
            E::MediaDialogueCreate => h::<o::MediaDialogueCreate, _, _, _>(p, |r| m.create_speakers_for_caller(cal, r)),
            E::MediaVoiceDesignCreate => h::<o::MediaVoiceDesignCreate, _, _, _>(p, |r| m.create_voice_design_for_caller(cal, r)),
            E::MediaCloneCreate => h::<o::MediaCloneCreate, _, _, _>(p, |r| m.clone_voice(r)),
            E::MediaTranscriptionCreate => h::<o::MediaTranscriptionCreate, _, _, _>(p, |r| m.transcription(r)),
            E::MediaAudioResume => h::<o::MediaAudioResume, _, _, _>(p, |r| async move { m.audio_resume(&r.id).await }),
            E::MediaAudioPreviewCleanup => h::<o::MediaAudioPreviewCleanup, _, _, _>(p, |r| async move { m.preview_audio_cleanup(&r.id).await }),
            E::MediaAudioCleanup => h::<o::MediaAudioCleanup, _, _, _>(p, |r| async move { m.audio_cleanup(&r.id).await }),
            E::MediaImageCreate => h::<o::MediaImageCreate, _, _, _>(p, |r| m.create_image_for_caller(cal, r)),
            E::MediaUnderstandingCreate => h::<o::MediaUnderstandingCreate, _, _, _>(p, |r| m.understanding(r)),
            E::MediaUnderstandingAuthorize => h::<o::MediaUnderstandingAuthorize, _, _, _>(p, |r| w.note.authorize_understanding(r)),
            E::MediaUnderstandingStart => {
                h::<o::MediaUnderstandingStart, _, _, _>(p, |r| async move { w.note.start_understanding_for_caller(cal, &r.id).await })
            }
            E::MediaSpeechCreate => h::<o::MediaSpeechCreate, _, _, _>(p, |r| m.create_speech_for_caller(cal, r)),
            E::MediaSpeechResume => h::<o::MediaSpeechResume, _, _, _>(p, |r| async move { m.resume(&r.id).await }),
            E::MediaUnderstandingCleanup => h::<o::MediaUnderstandingCleanup, _, _, _>(p, |r| async move { m.understanding_cleanup(&r.id).await }),
            E::MediaJobGet => h::<o::MediaJobGet, _, _, _>(p, |r| async move { m.get(&r.id).await }),
            E::MediaJobCancel => h::<o::MediaJobCancel, _, _, _>(p, |r| async move { m.cancel(&r.id).await }),
            E::MediaJobPreviewRelease => h::<o::MediaJobPreviewRelease, _, _, _>(p, |r| async move { m.preview_release(&r.id).await }),
            E::MediaJobRelease => h::<o::MediaJobRelease, _, _, _>(p, |r| async move { m.release(&r.id).await }),
            E::MediaJobDownload => h::<o::MediaJobDownload, _, _, _>(p, |r| async move { m.retry_download(&r.id).await }),
            E::MediaJobList => ok_try(m.list()),
            E::LibraryItemList => h::<o::LibraryItemList, _, _, _>(p, |r| async move { lib.list(&r).await }),
            E::LibraryItemAdd => h::<o::LibraryItemAdd, _, _, _>(p, |r| async move { glue::library_add(c, ctx, &r).await }),
            E::LibraryItemDelete => hv::<o::LibraryItemDelete, _, _, _, _>(p, |r| async move { lib.remove(&r.id).await }),
            E::LibraryItemPreviewDelete => h::<o::LibraryItemPreviewDelete, _, _, _>(p, |r| async move { lib.preview_remove(&r.id).await }),
            E::NoteList => h::<o::NoteList, _, _, _>(p, |r| async move { w.note.list_notes(&r).await }),
            E::NoteGet => h::<o::NoteGet, _, _, _>(p, |r| async move { n.get(&r.id).await }),
            E::NoteContentGet => h::<o::NoteContentGet, _, _, _>(p, |r| async move { n.content(&r.id, r.version).await }),
            E::NoteCreate => h::<o::NoteCreate, _, _, _>(p, |r| async move { w.note.create_for_caller(ctx, &r).await }),
            E::NoteVersionCreate => h::<o::NoteVersionCreate, _, _, _>(p, |r| async move { w.note.version_for_caller(ctx, &r).await }),
            E::NoteUpdate => h::<o::NoteUpdate, _, _, _>(p, |r| async move { n.update(&r).await }),
            E::NoteDelete => hv::<o::NoteDelete, _, _, _, _>(p, |r| async move { n.remove(&r.id).await }),
            E::NotePreviewDelete => h::<o::NotePreviewDelete, _, _, _>(p, |r| async move { n.preview_remove(&r.id).await }),
            E::NoteTreeMove => h::<o::NoteTreeMove, _, _, _>(p, |r| async move { n.move_tree(&r).await }),
            E::NoteLinkList => h::<o::NoteLinkList, _, _, _>(p, |r| async move { w.note.entity_link_list(&r).await }),
            E::EntityLinkList => h::<o::EntityLinkList, _, _, _>(p, |r| async move { w.note.entity_link_list(&r).await }),
            E::EntityLinkUpsert => h::<o::EntityLinkUpsert, _, _, _>(p, |r| async move { w.note.entity_link_upsert(ctx, &r).await }),
            E::EntityLinkDelete => hv::<o::EntityLinkDelete, _, _, _, _>(p, |r| async move { w.note.entity_link_delete(ctx, &r).await }),
            E::NoteDocView => h::<o::NoteDocView, _, _, _>(p, |r| async move { n.doc_view(&r.id).await }),
            E::NoteDocAppendBlock => h::<o::NoteDocAppendBlock, _, _, _>(p, |r| async move { n.doc_append_block_for_caller(ctx, &r).await }),
            E::NoteDocApplyOps => h::<o::NoteDocApplyOps, _, _, _>(p, |r| async move { n.doc_apply_ops_for_caller(ctx, &r).await }),
            E::NoteCanvasAllocateFrame => h::<o::NoteCanvasAllocateFrame, _, _, _>(p, |r| async move { n.canvas_allocate_frame_for_caller(ctx, &r).await }),
            E::NoteCanvasDrawFlowchart => h::<o::NoteCanvasDrawFlowchart, _, _, _>(p, |r| async move { n.canvas_draw_flowchart_for_caller(ctx, &r).await }),
            E::NoteCanvasAddSticky => h::<o::NoteCanvasAddSticky, _, _, _>(p, |r| async move { n.canvas_add_sticky_for_caller(ctx, &r).await }),
            E::NoteCanvasPinImage => h::<o::NoteCanvasPinImage, _, _, _>(p, |r| async move { n.canvas_pin_image_for_caller(ctx, &r).await }),
            E::NoteCanvasApplyTemplate => h::<o::NoteCanvasApplyTemplate, _, _, _>(p, |r| async move { n.canvas_apply_template_for_caller(ctx, &r).await }),
            E::NoteCanvasMeetingWrapUp => h::<o::NoteCanvasMeetingWrapUp, _, _, _>(p, |r| async move { w.note.canvas_meeting_wrap_up(ctx, &r).await }),
            E::NoteCanvasPatch => h::<o::NoteCanvasPatch, _, _, _>(p, |r| async move { n.canvas_patch_for_caller(ctx, &r).await }),
            E::NoteBaseView => h::<o::NoteBaseView, _, _, _>(p, |r| async move { n.base_view(&r).await }),
            E::NoteBaseUpsertRow => h::<o::NoteBaseUpsertRow, _, _, _>(p, |r| async move { n.base_upsert_row_for_caller(ctx, &r).await }),
            E::NoteBaseCreate => h::<o::NoteBaseCreate, _, _, _>(p, |r| async move { n.base_create_for_caller(ctx, &r).await }),
            E::NoteBaseColumnMutate => h::<o::NoteBaseColumnMutate, _, _, _>(p, |r| async move { n.base_column_mutate_for_caller(ctx, &r).await }),
            E::NoteBaseViewMutate => h::<o::NoteBaseViewMutate, _, _, _>(p, |r| async move { n.base_view_mutate_for_caller(ctx, &r).await }),
            E::NoteBaseRowMutate => h::<o::NoteBaseRowMutate, _, _, _>(p, |r| async move { n.base_row_mutate_for_caller(ctx, &r).await }),
            E::NoteBaseRunAgentColumn => h::<o::NoteBaseRunAgentColumn, _, _, _>(p, |r| async move { w.note.base_run_agent_column(ctx, &r).await }),
            E::NoteAnnotationUpsert => h::<o::NoteAnnotationUpsert, _, _, _>(p, |r| async move { n.annotation_upsert_for_caller(ctx, &r).await }),
            E::NoteAnnotationDelete => h::<o::NoteAnnotationDelete, _, _, _>(p, |r| async move { n.annotation_delete_for_caller(ctx, &r).await }),
            E::NoteBaseSyncReview => h::<o::NoteBaseSyncReview, _, _, _>(p, |r| async move { n.base_sync_review_for_caller(ctx, &r).await }),
            E::NoteFileList => h::<o::NoteFileList, _, _, _>(p, |r| async move { n.list_files(&r).await }),
            E::NoteFileGet => h::<o::NoteFileGet, _, _, _>(p, |r| async move { n.get_file(&r).await }),
            E::NoteFileWrite => h::<o::NoteFileWrite, _, _, _>(p, |r| async move { w.note.write_for_caller(ctx, &r).await }),
            E::NoteFileDelete => h::<o::NoteFileDelete, _, _, _>(p, |r| async move { n.delete_file_for_caller(ctx, &r).await }),
            E::NoteSuggestionList => h::<o::NoteSuggestionList, _, _, _>(p, |r| async move { n.suggestions(&r.id).await }),
            E::NoteSuggestionCreate => h::<o::NoteSuggestionCreate, _, _, _>(p, |r| async move { n.create_suggestion_for_caller(ctx, &r).await }),
            E::NoteSuggestionAccept => h::<o::NoteSuggestionAccept, _, _, _>(p, |r| async move { n.accept_suggestion_for_caller(ctx, &r).await }),
            E::NoteSuggestionReject => h::<o::NoteSuggestionReject, _, _, _>(p, |r| async move { n.reject_suggestion_for_caller(ctx, &r).await }),
            E::NoteTypeList => ok_try(n.list_types()),
            E::NoteTypeRead => h::<o::NoteTypeRead, _, _, _>(p, |r| async move { n.read_type(&r).await }),
            E::NotePresenceUpdate => hv::<o::NotePresenceUpdate, _, _, _, _>(p, |r| async move { n.update_presence(&r).await }),
            E::NoteHistoryList => h::<o::NoteHistoryList, _, _, _>(p, |r| async move { n.history_list(&r).await }),
            E::NoteHistoryPreview => h::<o::NoteHistoryPreview, _, _, _>(p, |r| async move { n.history_preview(&r).await }),
            E::NoteHistoryRestore => h::<o::NoteHistoryRestore, _, _, _>(p, |r| async move { n.history_restore_for_caller(ctx, &r).await }),
            E::NoteHistoryFork => h::<o::NoteHistoryFork, _, _, _>(p, |r| async move { n.history_fork_for_caller(ctx, &r).await }),
            E::NoteHistoryUndoOrigin => h::<o::NoteHistoryUndoOrigin, _, _, _>(p, |r| async move { n.history_undo_origin_for_caller(ctx, &r).await }),
            E::NoteHistoryCompact => h::<o::NoteHistoryCompact, _, _, _>(p, |r| async move { n.history_compact(&r).await }),
            E::NoteCollabExport => h::<o::NoteCollabExport, _, _, _>(p, |r| async move { n.collab_export(&r).await }),
            E::NoteCollabImport => h::<o::NoteCollabImport, _, _, _>(p, |r| async move { n.collab_import_for_caller(ctx, &r).await }),
            E::NoteCoverSet => h::<o::NoteCoverSet, _, _, _>(p, |r| async move { n.set_cover(&r).await }),
            E::NoteAssetImport => h::<o::NoteAssetImport, _, _, _>(p, |r| async move { n.import_asset(&r).await }),
            E::NoteExportHtml => h::<o::NoteExportHtml, _, _, _>(p, |r| async move { n.export_html(&r).await }),
            E::NoteEmbedUnfurl => h::<o::NoteEmbedUnfurl, _, _, _>(p, |r| async move { n.unfurl_embed(&r).await }),
            E::ConnectorLogin => h::<o::ConnectorLogin, _, _, _>(p, |r| c.connector.handle_login(r)),
            E::ConnectorVerify => h::<o::ConnectorVerify, _, _, _>(p, |r| c.connector.handle_verify(r)),
            E::ConnectorLogout => h::<o::ConnectorLogout, _, _, _>(p, |r| c.connector.handle_logout(r)),
            E::ConnectorChannelSet => h::<o::ConnectorChannelSet, _, _, _>(p, |r| w.connector.handle_channel_set(r)),
            E::VoiceMossVerify => ok_fut(c.voice.handle_moss_verify()),
            E::ProviderGet => ok(c.provider.status()),
            E::ProviderUpdate => h::<o::ProviderUpdate, _, _, _>(p, |r| async move { c.provider.update(&r).await }),
            E::ProviderVerify => h::<o::ProviderVerify, _, _, _>(p, |r| async move { c.provider.verify(&r).await }),
            E::ProviderVoiceList => h::<o::ProviderVoiceList, _, _, _>(p, |r| async move { c.provider.voices(&r).await }),
            E::SettingGet => ok(c.setting.status()),
            E::SettingValidate => hs::<o::SettingValidate, _, ApiError>(p, |r| Ok(c.setting.validate(&r))),
            E::SettingUpdate => h::<o::SettingUpdate, _, _, _>(p, |r| glue::setting_update(c, r)),
            E::ServerHealthGet => ok(Health {
                ok: true,
                version: c.version.clone(),
            }),
            E::DebugSnapshot => ok_try(dbg.snapshot()),
            E::DebugTimelineList => hs::<o::DebugTimelineList, _, _>(p, |r| dbg.timeline_list(&r)),
            E::DebugTimelineClear => Box::pin(ready(dbg.timeline_clear().map(|_| Value::Null))),
            E::DebugTrajectoryList => ok_try(dbg.trajectory_list()),
            E::DebugTrajectoryGet => h::<o::DebugTrajectoryGet, _, _, _>(p, |r| async move { dbg.trajectory_get(&r).await }),
            E::DebugTrajectoryExport => h::<o::DebugTrajectoryExport, _, _, _>(p, |r| async move { dbg.trajectory_export(&r).await }),
            E::DebugOverrideSet => hs::<o::DebugOverrideSet, _, _>(p, |r| dbg.override_set(r)),
            E::DebugBundleExport => ok_try(dbg.bundle_export()),
            E::RemoteStatus => ok_try(self.remote.status()),
            E::RemoteEnable => h::<o::RemoteEnable, _, _, _>(p, |r| async move { self.remote.enable(r, self.server_arc()?).await }),
            E::RemoteDisable => ok_try(self.remote.disable()),
            E::RemotePairCreate => Box::pin(ready(self.remote.pair_create().and_then(ok_json))),
            E::RemotePairExchange => h::<o::RemotePairExchange, _, _, _>(p, |r| self.remote.pair_exchange(r)),
            E::RemoteDeviceRevoke => hv::<o::RemoteDeviceRevoke, _, _, _, _>(p, |r| self.remote.revoke_device(r)),
            E::RemoteDeviceRotate => ok_try(self.remote.rotate_device_token(&ctx.principal)),
            E::RemoteMediaSign => h::<o::RemoteMediaSign, _, _, _>(p, |r| self.remote.sign_media_url(&ctx.principal, r)),
            E::RemoteWhoami => ok_try(self.remote.whoami(&ctx.principal, cal)),
            E::MachineList => ok(c.machine.list()),
            E::GameShopList => ok_try(c.game.shop_list()),
            E::GameShopBuy => h::<o::GameShopBuy, _, _, _>(p, |r| async move { c.game.shop_buy(&r).await }),
        }
    }
}

impl Server for Router {
    fn call_with_raw(self: Arc<Self>, ctx: CallerContext, op: String, payload: Value) -> BoxFuture<'static, Envelope> {
        Box::pin(async move { self.dispatch_op(ctx, op, payload).await })
    }
    fn slice_snapshot_json(&self, slice: SliceKind) -> Arc<str> {
        self.core.ctx.feed.snapshot_json(slice)
    }
    fn slice_snapshot_json_raw(self: Arc<Self>, slice: SliceKind) -> BoxFuture<'static, Arc<str>> {
        Box::pin(flush_and_snapshot_json(self.core.ctx.feed.clone(), slice))
    }
    fn subscribe_slice(&self, slice: SliceKind) -> Option<SliceSubscription> {
        Some(self.core.ctx.feed.subscribe(slice))
    }
    fn subscribe_slice_raw(self: Arc<Self>, slice: SliceKind) -> BoxFuture<'static, Option<SliceSubscription>> {
        Box::pin(flush_and_subscribe_slice(self.core.ctx.feed.clone(), slice))
    }
    fn subscribe_typed_raw(&self, slice: SliceKind) -> Option<Box<dyn std::any::Any + Send + Sync>> {
        Some(self.core.ctx.feed.subscribe_typed_raw(slice))
    }
    fn fault_gate(&self) -> Option<SharedFaultGate> {
        self.gw.fault_gate.clone()
    }
    fn live(&self) -> tokio::sync::mpsc::Receiver<LiveEvent> {
        bridge_live_receiver(self.core.ctx.live.subscribe_live(), self.core.ctx.token())
    }
    fn subscribe_live(&self) -> Option<tokio::sync::broadcast::Receiver<LiveEvent>> {
        Some(self.core.ctx.live.subscribe_live())
    }
    fn subscribe_with_raw(
        self: Arc<Self>,
        ctx: CallerContext,
        name: String,
        payload: Value,
    ) -> BoxFuture<'static, Result<(u64, tokio::sync::mpsc::Receiver<Value>), Envelope>> {
        Box::pin(async move { open_subscription_channel(&self.gw, &ctx, &name, payload, |sub, sink| glue::open_sub_domain(&self.core, sub, sink)).await })
    }
    fn ports(&self) -> GatewayPorts {
        self.gw.ports.clone()
    }
    fn host_debug(&self) -> Option<SharedHostDebug> {
        self.gw.host_debug.clone()
    }
    fn unsubscribe(&self, id: u64) {
        self.gw.subs.remove(id);
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;

    use serde_json::json;
    use vibevalley_protocol::{Caller, RemoteWhoami};

    use crate::app::{Config, TestOverrides, create_app_with_overrides};
    use crate::gateway::api::{CallerContext, Server};

    async fn test_router(dir: &std::path::Path) -> crate::app::App {
        let mut registry = v_oar::Registry::new();
        registry.register(Arc::new(v_oar::scripted::ScriptedRuntime::demo()));
        let cfg = Config::for_test(dir);
        create_app_with_overrides(cfg, TestOverrides::new().with_registry(Arc::new(registry)))
            .await
            .unwrap()
    }

    #[tokio::test]
    async fn router_rejects_unknown_op_and_enforces_remote_scope_and_returns_contract_hash() {
        let dir = tempfile::tempdir().unwrap();
        let app = test_router(dir.path()).await;
        let server: Arc<dyn Server> = app.server();

        // 1. Unknown op returns non-zero biz_code
        let unknown = server.clone().call_with_raw(CallerContext::local(), "no.such.endpoint".into(), json!({})).await;
        assert_ne!(unknown.biz_code, 0, "unknown endpoint must fail: {unknown:?}");

        // 2. Remote caller is denied on local-only setting mutation
        let denied = server
            .clone()
            .call_with_raw(CallerContext::from_caller(Caller::Remote), "setting.set".into(), json!({}))
            .await;
        assert_ne!(denied.biz_code, 0, "remote caller must be denied setting.set: {denied:?}");

        // 3. remote.whoami returns deterministic 16-hex contractHash
        let whoami_env = server.call_with_raw(CallerContext::local(), "remote.whoami".into(), json!({})).await;
        assert_eq!(whoami_env.biz_code, 0, "remote.whoami must succeed: {whoami_env:?}");
        let whoami: RemoteWhoami = serde_json::from_value(whoami_env.data.unwrap()).unwrap();
        assert_eq!(whoami.contract_hash.as_deref(), Some(vibevalley_protocol::contract_fingerprint().as_str()));

        app.close().await;
    }
}
