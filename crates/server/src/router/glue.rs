//! Assembled domain container ([`AppCore`]) and thin endpoint/subscription glue
//! helpers invoked by [`super::Router`].

use std::collections::BTreeMap;
use std::sync::Arc;
use std::time::Duration;

use serde::de::DeserializeOwned;
use vibevalley_core::SliceMask;
use vibevalley_oar::{Registry, set_observer};
use vibevalley_protocol::{
    ApiError, BizCode, Caller, EndpointId, NativeEndpointId, Op, ParticipantId, RepoTemplates, SayRequest, SessionSendInput, SubscriptionId, ops,
};

use super::Router;
use crate::agent::Agent;
use crate::channel::Chat;
use crate::connector::Connector;
use crate::context::api::{CallerContext, DomainSubscription, NativeEndpointInput, NativeEndpointOutput};
use crate::context::{Context, Sink};
use crate::cron::Scheduler as CronScheduler;
use crate::debug::DebugKit;
use crate::game::Game;
use crate::issue::{Board, Pull};
use crate::machine::Machine;
use crate::note::Manager as NoteManager;
use crate::orchestration::Orchestration;
use crate::provider::Provider;
use crate::repo::Repo;
use crate::runtime::Runtime;
use crate::setting::Setting;
use crate::storage::Storage;
use crate::voice::Voice;

pub const SHUTDOWN_DRAIN_GRACE: Duration = Duration::from_secs(10);
pub const RUNTIME_SHUTDOWN_GRACE: Duration = Duration::from_secs(5);
/// Total upper bound for graceful server shutdown (module drain + runtime drain + 1s headroom).
pub const SHUTDOWN_BUDGET: Duration = Duration::from_secs(16);

pub(crate) struct AppCore {
    pub ctx: Arc<Context>,
    pub registry: Arc<Registry>,
    pub version: String,
    pub setting: Arc<Setting>,
    pub provider: Arc<Provider>,
    pub storage: Arc<Storage>,
    pub repo: Arc<Repo>,
    pub runtime: Arc<Runtime>,
    pub board: Arc<Board>,
    pub pull: Arc<Pull>,
    pub agent: Arc<Agent>,
    pub note: Arc<NoteManager>,
    pub channel: Arc<Chat>,
    pub connector: Arc<Connector>,
    pub cron: Arc<CronScheduler>,
    pub voice: Arc<Voice>,
    pub orchestration: Arc<Orchestration>,
    pub machine: Arc<Machine>,
    pub debug: Arc<DebugKit>,
    pub game: Arc<Game>,
}

impl AppCore {
    pub(crate) fn register_lifecycle(&self) {
        use vibevalley_kit::app::ShutdownPhase::{Modules, Persistence, Runtime};
        let lc = &self.ctx.kit.lifecycle;
        let (machine, note, voice) = (self.machine.clone(), self.note.clone(), self.voice.clone());
        lc.on_shutdown_blocking(Modules, "machine", move || machine.close());
        lc.on_shutdown_blocking(Modules, "note", move || note.close());
        lc.on_shutdown_blocking(Modules, "voice", move || voice.close());
        let (game, storage, repo) = (self.game.clone(), self.storage.clone(), self.repo.clone());
        lc.on_shutdown_async(Modules, "game", move || async move { game.close_async().await });
        lc.on_shutdown_async(Modules, "storage", move || async move { storage.close_async().await });
        lc.on_shutdown_async(Modules, "repo", move || async move { repo.close_async().await });
        let (board, pull, orch, agent) = (self.board.clone(), self.pull.clone(), self.orchestration.clone(), self.agent.clone());
        lc.on_shutdown_async(Modules, "board", move || async move { board.close_async().await });
        lc.on_shutdown_async(Modules, "pull", move || async move { pull.close_async().await });
        lc.on_shutdown_async(Modules, "orchestration", move || async move { orch.close_async().await });
        lc.on_shutdown_async(Modules, "agent", move || async move { agent.close_async().await });
        let (rt, svc) = (self.runtime.clone(), self.ctx.service.clone());
        lc.on_shutdown_async(Runtime, "runtime", move || async move { rt.close_async().await });
        lc.on_shutdown_async(Persistence, "service", move || async move { svc.close().await });
    }

    pub(crate) async fn close_all_async(&self) {
        set_observer(None);
        self.ctx.token().cancel();
        let _ = self
            .ctx
            .kit
            .lifecycle
            .shutdown_all(&self.ctx.task, SHUTDOWN_DRAIN_GRACE, RUNTIME_SHUTDOWN_GRACE)
            .await;
    }
}

pub(crate) async fn repo_templates(c: &AppCore, id: &str) -> Result<RepoTemplates, ApiError> {
    let issues = c.board.issues_async().await.map_err(|e| ApiError::new(BizCode::InternalError, e.to_string()))?;
    let mut out = c.repo.templates_async(id, &issues, |a| c.agent.profile.is_orchestrator(a)).await?;
    c.game.append_purchased_templates(&mut out);
    Ok(out)
}

pub(crate) async fn issue_review(c: &AppCore, r: <ops::IssueReview as Op>::Input) -> Result<<ops::IssueReview as Op>::Result, ApiError> {
    let pass = r.pass;
    let i = c.orchestration.issue.review_endpoint_async(r).await?;
    c.game.record_issue_review_async(&i, pass).await;
    Ok(i)
}

pub(crate) async fn issue_status_update(c: &AppCore, r: &<ops::IssueStatusUpdate as Op>::Input) -> Result<<ops::IssueStatusUpdate as Op>::Result, ApiError> {
    let a = c.orchestration.issue.status_update_endpoint_async(r).await?;
    c.game.on_issue_status_updated_async(&a.id, a.status).await;
    Ok(a)
}

pub(crate) async fn issue_split(c: &AppCore, req: &vibevalley_protocol::IssueSplitInput) -> Result<String, ApiError> {
    let split = c.board.issue_split_endpoint_async(req).await?;
    c.game.on_issue_split();
    Ok(split)
}

pub(crate) async fn channel_send(c: &AppCore, body: SayRequest) -> Result<(), ApiError> {
    let picked_agent = body.agent.as_deref().and_then(|a| c.agent.profile.agent(a)).map(|p| p.id);
    let g = c.game.clone();
    if c.channel.handle_message_send(body, picked_agent, Some(&|s| g.want(s))).await? {
        c.game.on_call_live();
    }
    Ok(())
}

pub(crate) async fn channel_direct(c: &AppCore, agent_name: &str, from: Option<ParticipantId>) -> Result<String, ApiError> {
    let name = agent_name.trim();
    let pr = &c.agent.profile;
    let found = pr
        .named(name)
        .or_else(|| pr.agent(name))
        .or_else(|| pr.orchestrators().into_iter().find(|o| o.name == name));
    let resolved = found.map(|a| (a.clone(), pr.is_orchestrator(&a.id)));
    c.channel.handle_direct_create(resolved.as_ref().map(|(a, o)| (a, *o)), agent_name, from).await
}

pub(crate) async fn library_add(
    c: &AppCore,
    ctx: &CallerContext,
    req: &vibevalley_protocol::LibraryAddRequest,
) -> Result<vibevalley_protocol::LibraryItem, ApiError> {
    let by = c.note.added_by_for_caller_async(ctx).await;
    c.note.library.add_async(req, &by).await
}

pub(crate) async fn setting_update(c: &AppCore, r: <ops::SettingUpdate as Op>::Input) -> Result<<ops::SettingUpdate as Op>::Result, ApiError> {
    let locale_changed = r.locale.is_some();
    let github_token_changed = r.github_token.is_some();
    let status = c.setting.save_async(r).await?;
    if locale_changed {
        c.ctx.mark_dirty(SliceMask::ALL);
    }
    if github_token_changed {
        c.repo.invalidate_github_cache();
    }
    Ok(status)
}

pub(crate) async fn mcp_save(c: &AppCore, r: <ops::RuntimeMcpServerSave as Op>::Input) -> Result<<ops::RuntimeMcpServerSave as Op>::Result, ApiError> {
    let res = c.runtime.save_host_mcp_server_endpoint_async(r).await?;
    c.agent.profile.fleet.sync_host_mcp_servers(res.host, &res.servers);
    Ok(res)
}

pub(crate) async fn mcp_toggle(c: &AppCore, r: <ops::RuntimeMcpServerToggle as Op>::Input) -> Result<<ops::RuntimeMcpServerToggle as Op>::Result, ApiError> {
    let res = c.runtime.toggle_host_mcp_server_endpoint_async(r).await?;
    c.agent.profile.fleet.sync_host_mcp_servers(res.host, &res.servers);
    Ok(res)
}

pub(crate) async fn mcp_remove(c: &AppCore, r: <ops::RuntimeMcpServerRemove as Op>::Input) -> Result<<ops::RuntimeMcpServerRemove as Op>::Result, ApiError> {
    let res = c.runtime.remove_host_mcp_server_endpoint_async(r).await?;
    c.agent.profile.fleet.sync_host_mcp_servers(res.host, &res.servers);
    Ok(res)
}

pub(crate) async fn session_send(c: &AppCore, ctx: &CallerContext, r: SessionSendInput) -> Result<vibevalley_protocol::Session, ApiError> {
    c.runtime
        .send_workspace_endpoint_async(r, vibevalley_protocol::normalize_trace_id(Some(ctx.trace_id.clone())))
        .await
}

pub(crate) async fn issue_diff(c: &AppCore, cal: Caller, r: &<ops::IssueDiffGet as Op>::Input) -> Result<<ops::IssueDiffGet as Op>::Result, ApiError> {
    c.orchestration
        .issue
        .diff_endpoint_async(cal, &r.id, r.since_tree.as_deref(), Some(&|s| c.game.reviewed(s)))
        .await
}

pub(crate) async fn dispatch_native_domain(s: &Storage, input: NativeEndpointInput) -> Result<NativeEndpointOutput, ApiError> {
    match input {
        NativeEndpointInput::Attachment(id) => Ok(NativeEndpointOutput::AttachmentFile(s.file_async(&id).await?)),
        NativeEndpointInput::MediaInput(id) => Ok(NativeEndpointOutput::AttachmentFile(s.input_content_async(&id).await?)),
        NativeEndpointInput::MediaInputUpload(id, path) => Ok(NativeEndpointOutput::MediaInput(s.upload_input_file_async(&id, path).await?)),
    }
}

pub(crate) async fn open_sub_domain(core: &AppCore, input: DomainSubscription, sink: Sink) -> Result<(), ApiError> {
    match input {
        DomainSubscription::ChannelFollow(q) => core.channel.follow(&q.id, q.after, sink),
        DomainSubscription::ChannelReports(q) => core.channel.reports(q.after, sink),
        DomainSubscription::NoteFollow(q) => core.note.follow_files_async(&q.id, q.after, sink).await,
        DomainSubscription::NoteSuggestionFollow(q) => core.note.follow_suggestions_async(&q.id, sink).await,
        DomainSubscription::NotePresenceFollow(q) => core.note.follow_presence_async(&q.id, sink).await,
        DomainSubscription::SessionWatch(q) => core.runtime.watch_session_async(q, sink).await,
        DomainSubscription::IssueWatch(q) => core.orchestration.issue.watch_issue_async(q, sink).await,
    }
}

impl Router {
    pub fn has_observer(&self) -> bool {
        self.gw.observer.is_some()
    }
    pub fn has_fault_gate(&self) -> bool {
        self.gw.fault_gate.is_some()
    }
    pub fn active_subscription_count(&self) -> u32 {
        self.gw.subs.len()
    }
    pub fn answers(&self, op: &str) -> bool {
        EndpointId::from_op(op).is_some() || NativeEndpointId::from_op(op).is_some()
    }
    pub fn answers_subscription(&self, name: &str) -> bool {
        SubscriptionId::from_name(name).is_some()
    }
    pub fn slice_seqs(&self) -> BTreeMap<String, i64> {
        self.core.ctx.feed.slice_seqs()
    }
    pub fn slice_watcher_counts(&self) -> BTreeMap<String, u32> {
        self.core.ctx.feed.watcher_counts()
    }
    pub async fn invoke_async<O: Op>(&self, ctx: &CallerContext, input: O::Input) -> Result<O::Result, ApiError>
    where
        O::Result: DeserializeOwned,
    {
        let p = serde_json::to_value(input).map_err(|e| ApiError::new(BizCode::InvalidInput, e.to_string()))?;
        let env = self.dispatch_op(ctx.clone(), O::NAME.to_owned(), p).await;
        if let Some(err) = env.error() {
            return Err(err);
        }
        crate::context::ApiResultExt::map_internal(serde_json::from_value(env.data.unwrap_or(serde_json::Value::Null)))
    }
    pub async fn invoke_as_async<O: Op>(&self, caller: Caller, input: O::Input) -> Result<O::Result, ApiError>
    where
        O::Result: DeserializeOwned,
    {
        self.invoke_async::<O>(&CallerContext::from_caller(caller), input).await
    }
    pub(crate) fn close_subscriptions(&self) {
        self.gw.subs.close_all();
    }
}
