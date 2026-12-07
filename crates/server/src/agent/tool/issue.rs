//! Issues and the helpers on them.

use schemars::JsonSchema;
use serde::Deserialize;
use vibevalley_core::i18n::t;
use vibevalley_protocol::{
    AcceptanceCheck, AcceptancePreset, ActorKind, BacklogTriageSuggestInput, Caller, Deliverable, DeliveryReceipt, HumanPauseSource, Issue, IssueAnswer,
    IssueDigestGetInput, IssueFilter, IssueMandate, IssueRefineInput, IssueRelation, IssueReportMemory, IssueReviewInput, IssueStatus, IssueStatusUpdateInput,
    IssueTimeline, IssueUpdate, MandateStrength, SubmitBranch, TriagePatch,
};

use super::registry::{Route, RouteSource, ToolRegistry, Who};
use super::replies::{render, replies};
use super::schema::ReportQuestionSchema;
use super::shared::{
    EmptyArgs, IssueFields, LooseIdArgs, OneOrMany, ToolApiExt, ToolCallError, ToolDisplayExt, ToolOutcome, ToolTextResult, given, issue_update_input,
    lenient_id, parse_priority_opt, parse_status, parse_status_opt, repo_health_str,
};
use super::toolset::is_user_execution_session;
use crate::agent::profile::text;
use crate::agent::runtime::{Report, ReportQuestion, ReportStatus, RunMode};
use crate::issue::ChildDraft;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum AuthTier {
    CreateAndStart,
    Split,
    Update,
    Done,
}

async fn is_approved_cron(f: &ToolRegistry, route: &Route) -> bool {
    if route.source != Some(RouteSource::Cron) {
        return false;
    }
    let Some(cron_id) = route.cron_id.as_deref().map(str::trim).filter(|id| !id.is_empty()) else {
        return false;
    };
    f.cron.find(cron_id).await.is_ok_and(|c| {
        !c.pending
            && (c.enabled || (matches!(c.when, vibevalley_protocol::CronWhen::Once(_)) && c.last_run.is_some()))
            && (c.by == ActorKind::User || !matches!(c.when, vibevalley_protocol::CronWhen::Once(_)) || c.agent.is_some())
    })
}

async fn authorize_orchestrator(f: &ToolRegistry, route: &Route, tier: AuthTier) -> ToolOutcome<()> {
    if route.user {
        return Ok(());
    }
    let rep = &replies().issue;
    match tier {
        AuthTier::Done => Err(ToolCallError::denied(rep.auth_done_denied.clone())),
        AuthTier::CreateAndStart | AuthTier::Split | AuthTier::Update => {
            if is_approved_cron(f, route).await {
                Ok(())
            } else {
                Err(ToolCallError::denied(rep.auth_background_denied.clone()))
            }
        }
    }
}

async fn authorize_who(f: &ToolRegistry, who: &Who, tier: AuthTier) -> ToolOutcome<()> {
    match who {
        Who::Orchestrator(route) => authorize_orchestrator(f, route, tier).await,
        Who::Helper { session, mode } if is_user_execution_session(session, *mode) => Ok(()),
        Who::Helper { .. } | Who::LocalReadOnly => Err(ToolCallError::denied(replies().issue.auth_helper_denied.clone())),
    }
}

async fn infer_session_repo(f: &ToolRegistry, session: &vibevalley_protocol::Session) -> Option<String> {
    if let Some(repo) = session.repo_name().map(str::trim).filter(|r| !r.is_empty()) {
        return Some(repo.to_owned());
    }
    let cwd = session.cwd.as_deref().map(str::trim).filter(|c| !c.is_empty())?;
    let cwd_path = std::path::Path::new(cwd);
    if let Some(exact) = f.repo.name_for_path(cwd_path).await {
        return Some(exact);
    }
    let canon_cwd = tokio::fs::canonicalize(cwd_path).await.unwrap_or_else(|_| cwd_path.to_path_buf());
    f.repo
        .list()
        .await
        .into_iter()
        .filter(|folder| canon_cwd.starts_with(&folder.path))
        .max_by_key(|folder| folder.path.as_os_str().len())
        .map(|folder| folder.name)
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct ListArgs {
    text: Option<String>,
    repo: Option<String>,
    status: Option<String>,
    closed: Option<bool>,
    wants_user: Option<bool>,
    limit: Option<i64>,
}

pub(super) async fn list(f: &ToolRegistry, _who: &Who, a: ListArgs) -> ToolTextResult {
    let filter = IssueFilter {
        tag: None,
        status: parse_status_opt(&a.status)?,
        text: given(&a.text).map(String::from),
        repo: given(&a.repo).map(String::from),
        limit: None,
        closed: a.closed,
        wants_user: a.wants_user,
    };
    let rep = &replies().issue;
    let found = f.issue.list(&filter).await.tool_msg()?;
    if found.is_empty() {
        return Ok(if a.wants_user == Some(true) {
            rep.list_empty_wants_user.clone()
        } else {
            rep.list_empty.clone()
        });
    }
    let limit = a.limit.filter(|l| *l > 0).map(|l| l as usize).unwrap_or(20);
    let at = f.ctx.now();
    let mut lines = Vec::with_capacity(found.len().min(limit));
    for i in found.iter().take(limit) {
        lines.push(text::issue_line(i, &f.who_of(i).await, at));
    }
    let mut out = lines.join("\n");
    if found.len() > limit {
        let count = (found.len() - limit).to_string();
        out += &render(&rep.list_more, &[("count", &count)]);
    }
    Ok(out)
}

pub(super) async fn get(f: &ToolRegistry, _: &Who, a: LooseIdArgs) -> ToolTextResult {
    let item = match f.issue(&a.id).await {
        Ok(i) => i,
        Err(why) => return Ok(why.to_string()),
    };
    let timeline: Option<IssueTimeline> = f.issue.issue_timeline(&item.id).await.ok();
    let at = f.ctx.now();
    let rep = &replies().issue;
    let mut lines = vec![text::issue_detail(&item, &f.who_of(&item).await, timeline.as_ref(), at)];
    if !item.attachments.is_empty() {
        lines.push(rep.attachments_header.clone());
        for att in &item.attachments {
            let size = att.size.to_string();
            let path = f.storage.path_of(&att.id).display().to_string();
            lines.push(render(
                &rep.attachment_item,
                &[("name", &att.name), ("kind", &att.r#type), ("size", &size), ("path", &path)],
            ));
        }
    }
    if let Some(w) = f.worker_of(&item).await {
        lines.push(text::session_line(&w, at, Some(item.number)));
        lines.push(render(&rep.cwd_line, &[("cwd", w.cwd.as_deref().unwrap_or(""))]));
        let last = w.last_run.as_ref().map(|r| r.summary.clone()).filter(|t| !t.is_empty());
        let body = last.map(|t| text::tail(&t, 2000)).unwrap_or_else(|| rep.none_yet.clone());
        lines.push(render(&rep.last_report, &[("body", &body)]));
    }
    Ok(lines.join("\n"))
}

pub(super) async fn diff(f: &ToolRegistry, _who: &Who, a: LooseIdArgs) -> ToolTextResult {
    let item = match f.issue(&a.id).await {
        Ok(i) => i,
        Err(why) => return Ok(why.to_string()),
    };
    Ok(match f.issue.diff(&item.id, None).await {
        Ok(changes) => text::changes_text(&changes),
        Err(why) => render(&replies().issue.diff_failed, &[("msg", &why.message)]),
    })
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct ReviewArgs {
    #[serde(default, deserialize_with = "lenient_id")]
    #[schemars(required)]
    id: String,
    #[serde(default)]
    #[schemars(required)]
    pass: bool,
    findings: Option<OneOrMany>,
    text: Option<String>,
}

pub(super) async fn review(f: &ToolRegistry, who: &Who, a: ReviewArgs) -> ToolTextResult {
    let item = match f.issue(&a.id).await {
        Ok(i) => i,
        Err(why) => return Ok(why.to_string()),
    };
    let rep = &replies().issue;
    match who {
        Who::Orchestrator(_) => authorize_who(f, who, AuthTier::Update).await?,
        Who::Helper { session: h, mode } => {
            let helper_issue = f.ctx.service.issue_for_session(&h.id).await.ok().flatten();
            if *mode != crate::agent::runtime::RunMode::ReadOnlyReview || helper_issue.as_ref().map(|i| i.id.as_str()) != Some(item.id.as_str()) {
                return Err(ToolCallError::denied(rep.review_only_reviewer.clone()));
            }
        }
        Who::LocalReadOnly => return Err(ToolCallError::denied(rep.review_only_reviewer.clone())),
    }
    let input = IssueReviewInput {
        revision: None,
        id: item.id,
        pass: a.pass,
        findings: a.findings.map(OneOrMany::into_vec),
        text: a.text,
    };
    Ok(match f.issue.review_from_input(input).await.tool_msg() {
        Ok(done) if a.pass => {
            let number = done.number.to_string();
            render(&rep.review_passed, &[("number", &number)])
        }
        Ok(done) => {
            let number = done.number.to_string();
            let count = done.findings.iter().filter(|x| !x.resolved).count().to_string();
            render(&rep.review_rejected, &[("number", &number), ("count", &count)])
        }
        Err(why) => why.to_string(),
    })
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct CommentArgs {
    #[serde(default, deserialize_with = "lenient_id")]
    #[schemars(required)]
    id: String,
    #[serde(default)]
    #[schemars(required)]
    text: String,
}

pub(super) async fn comment(f: &ToolRegistry, who: &Who, a: CommentArgs) -> ToolTextResult {
    match who {
        Who::Orchestrator(_) => {}
        Who::Helper { session, mode } if is_user_execution_session(session, *mode) => {}
        Who::Helper { .. } | Who::LocalReadOnly => return Err(ToolCallError::denied(replies().issue.auth_helper_denied.clone())),
    }
    let item = match f.issue(&a.id).await {
        Ok(i) => i,
        Err(why) => return Ok(why.to_string()),
    };
    let rep = &replies().issue;
    Ok(match f.issue.comment(&item.id, &a.text).await {
        Ok(_) => match f.worker_of(&item).await {
            Some(w) => {
                let number = item.number.to_string();
                render(&rep.comment_sent, &[("number", &number), ("worker", &w.name)])
            }
            None => text::nobody_on(item.number),
        },
        Err(why) => render(&rep.comment_failed, &[("msg", &why.message)]),
    })
}

pub(super) async fn stop(f: &ToolRegistry, who: &Who, a: LooseIdArgs) -> ToolTextResult {
    let rep = &replies().issue;
    let Who::Orchestrator(route) = who else {
        return Err(ToolCallError::denied(rep.stop_helper_denied.clone()));
    };
    let item = match f.issue(&a.id).await {
        Ok(i) => i,
        Err(why) => return Ok(why.to_string()),
    };
    let number = item.number.to_string();
    let Some(w) = f.worker_of(&item).await else {
        if route.user {
            return Ok(match f.issue.stop_with_pause(&item.id, HumanPauseSource::UserChat).await {
                Ok(()) => render(&rep.stop_paused, &[("number", &number)]),
                Err(why) => why.to_string(),
            });
        }
        return Ok(text::nobody_on(item.number));
    };
    let res = if route.user {
        f.issue.stop_with_pause(&item.id, HumanPauseSource::UserChat).await.str_err()
    } else {
        f.runtime.stop(&w.id).await.map(|_| ()).tool_msg()
    };
    Ok(match res {
        Ok(()) => render(&rep.stopped, &[("number", &number)]),
        Err(why) => why.to_string(),
    })
}

pub(super) async fn sessions(f: &ToolRegistry, _: &Who, _: EmptyArgs) -> ToolTextResult {
    let all = f.roster().await;
    if all.is_empty() {
        return Ok(replies().issue.no_sessions.clone());
    }
    let mut lines = Vec::with_capacity(all.len());
    for h in &all {
        lines.push(f.session_line(h).await);
    }
    Ok(lines.join("\n"))
}

async fn chosen(f: &ToolRegistry, who: &Who, named: Option<&str>, brief: &str, needed: bool) -> ToolOutcome<Option<String>> {
    let named = named.unwrap_or("");
    if named.is_empty() && !needed {
        return Ok(None);
    }
    let picked = match who {
        Who::Orchestrator(r) if named.is_empty() => r.picked.as_str(),
        _ => "",
    };
    match f.profile.fleet.choose(brief, named, picked).await {
        Some(a) => Ok(Some(a.id)),
        None if named.is_empty() => Err(ToolCallError::not_found(text::NO_AGENT_TO_DISPATCH)),
        None => Err(ToolCallError::not_found(render(&replies().issue.no_agent_or_runtime, &[("named", named)]))),
    }
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct UpdateArgs {
    #[serde(default, deserialize_with = "lenient_id")]
    #[schemars(required)]
    id: String,
    title: Option<String>,
    deliver: Option<Deliverable>,
    delivery_receipt: Option<DeliveryReceipt>,
    priority: Option<String>,
    relations: Option<Vec<IssueRelation>>,
    #[serde(flatten)]
    fields: IssueFields,
}

pub(super) async fn update(f: &ToolRegistry, who: &Who, a: UpdateArgs) -> ToolTextResult {
    let item = match f.issue(&a.id).await {
        Ok(i) => i,
        Err(why) => return Ok(why.to_string()),
    };
    let helper_owns_issue = match who {
        Who::Helper { session: h, .. } => f.ctx.service.issue_for_session(&h.id).await.ok().flatten().is_some_and(|i| i.id == item.id),
        Who::Orchestrator(_) | Who::LocalReadOnly => false,
    };
    let helper_receipt_only = helper_owns_issue
        && a.delivery_receipt.is_some()
        && a.title.is_none()
        && a.deliver.is_none()
        && a.priority.is_none()
        && a.relations.is_none()
        && a.fields == IssueFields::default();
    if !helper_receipt_only {
        authorize_who(f, who, AuthTier::Update).await?;
    }
    let priority = parse_priority_opt(&a.priority)?;
    let mut upd = a.fields.into_update(a.title, priority, false);
    upd.deliver = a.deliver;
    upd.delivery_receipt = a.delivery_receipt;
    upd.relations = a.relations;
    if let Some(name) = given(&upd.agent) {
        let Some(profile) = f.profile.named(name) else {
            return Ok(text::no_profile_named(name));
        };
        upd.agent = Some(profile.id);
    }
    let rep = &replies().issue;
    Ok(match f.issue.update_from_input(issue_update_input(item.id, upd)).await.tool_msg() {
        Ok(done) => {
            let line = text::issue_line(&done, &f.who_of(&done).await, f.ctx.now());
            render(&rep.updated, &[("line", &text::slice_from(&line, 2))])
        }
        Err(why) => render(&rep.update_failed, &[("why", why.as_str())]),
    })
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct StatusArgs {
    #[serde(default, deserialize_with = "lenient_id")]
    #[schemars(required)]
    id: String,
    #[serde(default)]
    #[schemars(required)]
    status: String,
    text: Option<String>,
    agent: Option<String>,
    delivery_receipt: Option<DeliveryReceipt>,
}

pub(super) async fn status(f: &ToolRegistry, who: &Who, a: StatusArgs) -> ToolTextResult {
    let to = parse_status(&a.status)?;
    let tier = if to == IssueStatus::Done { AuthTier::Done } else { AuthTier::Update };
    authorize_who(f, who, tier).await?;
    let item = match f.issue(&a.id).await {
        Ok(i) => i,
        Err(why) => return Ok(why.to_string()),
    };
    let mut req = IssueStatusUpdateInput {
        revision: None,
        id: item.id.clone(),
        status: to,
        text: given(&a.text).map(String::from),
        agent: None,
        edit: None,
        delivery_receipt: a.delivery_receipt,
        request_key: None,
    };
    let rep = &replies().issue;
    let needed = to == IssueStatus::Todo && item.status == IssueStatus::Backlog && item.assigned_agent().is_none();
    match chosen(f, who, given(&a.agent), &format!("{}\n{}", item.title, item.description), needed).await {
        Ok(Some(agent)) => req.agent = Some(agent),
        Ok(None) => {}
        Err(why) => return Ok(render(&rep.status_failed, &[("why", why.as_str())])),
    }
    if to == IssueStatus::Todo && item.mandate.strength == MandateStrength::Inferred {
        let upgrade_envelope = match who {
            Who::Orchestrator(route) if route.user => Some(route.envelope.clone()),
            Who::Helper { session, mode } if is_user_execution_session(session, *mode) => Some(format!("session:{}", session.id)),
            _ => None,
        };
        if let Some(envelope) = upgrade_envelope {
            let mut upgraded = IssueMandate::explicit(&envelope, item.mandate.auto_submit_pr);
            upgraded.max_bot_review_rounds = item.mandate.max_bot_review_rounds;
            let _ = f.issue.set_mandate(&item.id, upgraded).await;
        }
    }
    Ok(match f.issue.status_from_input(&req).await.tool_msg() {
        Ok(done) => {
            if to == IssueStatus::Done && done.status == IssueStatus::Done {
                format!("#{} {}", done.number, text::closed(&done))
            } else {
                let line = text::issue_line(&done, &f.who_of(&done).await, f.ctx.now());
                render(&rep.status_updated, &[("line", &text::slice_from(&line, 2))])
            }
        }
        Err(why) => render(&rep.status_failed, &[("why", why.as_str())]),
    })
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct CreateArgs {
    #[serde(default)]
    #[schemars(required)]
    title: String,
    deliver: Option<Deliverable>,
    relations: Option<Vec<IssueRelation>>,
    priority: Option<String>,
    channel: Option<String>,
    #[serde(default)]
    start: bool,
    #[serde(default)]
    draft: bool,
    auto_submit_pr: Option<bool>,
    acceptance_preset: Option<AcceptancePreset>,
    #[serde(flatten)]
    fields: IssueFields,
}

pub(super) async fn create(f: &ToolRegistry, who: &Who, a: CreateArgs) -> ToolTextResult {
    let rep = &replies().issue;
    if a.start && a.draft {
        return Ok(rep.create_start_and_draft_conflict.clone());
    }
    let (mandate, default_channel_id, session_default_repo) = match who {
        Who::Orchestrator(route) => {
            if a.start || a.draft {
                authorize_orchestrator(f, route, AuthTier::CreateAndStart).await?;
            }
            if a.auto_submit_pr == Some(true) && !route.user {
                return Err(ToolCallError::denied(rep.create_auto_pr_denied.clone()));
            }
            let mandate = if route.user {
                IssueMandate::explicit(&route.envelope, a.auto_submit_pr == Some(true))
            } else if is_approved_cron(f, route).await {
                IssueMandate::explicit(&format!("cron:{}", route.cron_id.as_deref().unwrap_or("")), false)
            } else {
                IssueMandate::inferred(&route.envelope)
            };
            (mandate, route.channel.clone(), None)
        }
        Who::Helper { session, mode } if is_user_execution_session(session, *mode) => {
            let mandate = IssueMandate::explicit(&format!("session:{}", session.id), a.auto_submit_pr == Some(true));
            let repo = infer_session_repo(f, session).await;
            (mandate, f.chat.default_channel(), repo)
        }
        Who::Helper { .. } | Who::LocalReadOnly => return Err(ToolCallError::denied(rep.create_helper_denied.clone())),
    };
    let mut channel = f.chat.top_of(&default_channel_id);
    if let Some(name) = given(&a.channel) {
        match f.chat.channel_by_name(name) {
            Some(c) => channel = c,
            None => return Ok(render(&rep.create_channel_not_found, &[("name", name)])),
        }
    }
    let priority = match parse_priority_opt(&a.priority) {
        Ok(pr) => pr,
        Err(msg) => return Ok(msg.to_string()),
    };
    let brief = format!("{}\n{}", a.title, a.fields.description.as_deref().unwrap_or_default());
    let named_agent = given(&a.fields.agent).map(str::to_owned);
    let explicit_repo = given(&a.fields.repo).map(str::to_owned);
    let mut req = a.fields.into_create_request(a.title, None, priority, a.acceptance_preset);
    req.deliver = a.deliver;
    req.relations = a.relations;
    req.auto_submit_pr = a.auto_submit_pr;
    match explicit_repo {
        Some(r) => req.repo = Some(r),
        None if session_default_repo.is_some() => req.repo = session_default_repo,
        None if !channel.repo.is_empty() => req.repo = Some(channel.repo.clone()),
        None if a.start => return Ok(render(&rep.create_no_default_repo, &[("channel", &channel.name)])),
        None => {}
    }
    match chosen(f, who, named_agent.as_deref(), &brief, a.start).await {
        Ok(Some(agent)) => req.agent = Some(agent),
        Ok(None) => {}
        Err(why) => return Ok(render(&rep.create_failed, &[("why", why.as_str())])),
    }
    let applied = match f.issue.create_from_request_with_mandate(&req, Some(mandate)).await.tool_msg() {
        Ok(i) => i,
        Err(why) => return Ok(render(&rep.create_save_failed, &[("why", why.as_str())])),
    };
    let answer = if applied.deliver == Deliverable::Answer {
        rep.deliver_answer_tag.as_str()
    } else {
        ""
    };
    let number = applied.number.to_string();
    let title = vibevalley_core::rules::short_title(&applied.title);
    let noted = render(&rep.created_prefix, &[("number", &number), ("title", &title), ("answer", answer)]);
    if a.draft {
        return Ok(
            match f
                .issue
                .refine(&IssueRefineInput {
                    id: applied.id.clone(),
                    ..Default::default()
                })
                .await
                .tool_msg()
            {
                Ok(_) => render(&rep.created_drafting, &[("noted", &noted)]),
                Err(why) => render(&rep.created_draft_failed, &[("noted", &noted), ("why", why.as_str())]),
            },
        );
    }
    if !a.start {
        return Ok(render(&rep.created_backlog, &[("noted", &noted)]));
    }
    if let Err(why) = f
        .issue
        .status_from_input(&IssueStatusUpdateInput {
            revision: None,
            id: applied.id.clone(),
            status: IssueStatus::Todo,
            text: None,
            agent: None,
            edit: None,
            delivery_receipt: None,
            request_key: None,
        })
        .await
        .tool_msg()
    {
        return Ok(render(&rep.created_start_failed, &[("noted", &noted), ("why", why.as_str())]));
    }
    let Ok(now_item) = f.issue(&applied.id).await else {
        return Ok(render(&rep.created_queued, &[("noted", &noted), ("channel", &channel.name)]));
    };
    Ok(match f.worker_of(&now_item).await {
        Some(h) => {
            let where_at = now_item
                .repo
                .as_deref()
                .filter(|r| !r.is_empty())
                .map(|r| render(&rep.assigned_to_repo, &[("repo", r)]))
                .unwrap_or_else(|| rep.assigned_start.clone());
            render(
                &rep.created_dispatched,
                &[
                    ("noted", &noted),
                    ("channel", &channel.name),
                    ("worker", &h.name),
                    ("worker_id", &h.id),
                    ("where_at", &where_at),
                ],
            )
        }
        None => render(&rep.created_queued, &[("noted", &noted), ("channel", &channel.name)]),
    })
}

async fn helper_issue(f: &ToolRegistry, who: &Who) -> ToolOutcome<(vibevalley_protocol::Session, RunMode, Issue)> {
    let rep = &replies().issue;
    let Who::Helper { session: me, mode } = who else {
        return Err(ToolCallError::denied(rep.helper_only.clone()));
    };
    let issue = f
        .ctx
        .service
        .issue_for_session(&me.id)
        .await
        .ok()
        .flatten()
        .ok_or_else(|| ToolCallError::denied(rep.not_issue_helper.clone()))?;
    Ok(((**me).clone(), *mode, issue))
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct Task {
    #[serde(default)]
    #[schemars(required)]
    id: String,
    #[serde(default)]
    #[schemars(required)]
    title: String,
    #[serde(default)]
    #[schemars(required)]
    brief: String,
    #[serde(default)]
    needs: Vec<String>,
    #[serde(default)]
    acceptance: bool,
    check: Option<String>,
    #[serde(default)]
    scope: Vec<String>,
    agent: Option<String>,
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct SplitArgs {
    title: Option<String>,
    #[serde(default)]
    #[schemars(required)]
    tasks: Vec<Task>,
}

pub(super) async fn split(f: &ToolRegistry, who: &Who, a: SplitArgs) -> ToolTextResult {
    if let Who::Orchestrator(route) = who {
        authorize_orchestrator(f, route, AuthTier::Split).await?;
    }
    let (_me, mode, mut issue) = helper_issue(f, who).await?;
    let rep = &replies().issue;
    if mode != RunMode::Execution {
        return Err(ToolCallError::denied(render(&rep.split_read_only, &[("mode", mode.label_zh())])));
    }
    if issue.mandate.strength != MandateStrength::Explicit {
        return Err(ToolCallError::denied(rep.split_inferred_mandate.clone()));
    }
    if issue.mandate.is_paused() {
        return Err(ToolCallError::denied(rep.split_paused.clone()));
    }
    if let Some(title) = given(&a.title) {
        issue = f
            .issue
            .edit(
                &issue.id,
                &IssueUpdate {
                    title: Some(title.into()),
                    ..Default::default()
                },
            )
            .await
            .str_err()?;
    }
    let drafts: Vec<ChildDraft> = a
        .tasks
        .into_iter()
        .map(|t| ChildDraft {
            id: t.id,
            title: t.title,
            brief: t.brief,
            needs: t.needs,
            acceptance: t.acceptance,
            check: given(&t.check).map(String::from),
            scope: t.scope,
            agent: given(&t.agent).map(String::from),
        })
        .collect();
    let children = f.issue.split(&issue.id, drafts).await.str_err()?;
    let lines: Vec<String> = children.iter().map(|c| format!("- #{} {}", c.number, c.title)).collect();
    let number = issue.number.to_string();
    let count = children.len().to_string();
    Ok(render(&rep.split_done, &[("number", &number), ("count", &count), ("lines", &lines.join("\n"))]))
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct ReportArgs {
    #[serde(default)]
    #[schemars(required)]
    summary: String,
    #[serde(default)]
    #[schemars(with = "Vec<ReportQuestionSchema>")]
    questions: Vec<ReportQuestion>,
    #[serde(default)]
    checks: Vec<AcceptanceCheck>,
    #[serde(default)]
    remember: Vec<IssueReportMemory>,
    #[serde(default)]
    pr_submit: bool,
    answer: Option<IssueAnswer>,
    delivery_receipt: Option<DeliveryReceipt>,
}

pub(super) async fn report(f: &ToolRegistry, who: &Who, a: ReportArgs) -> ToolTextResult {
    let rep = &replies().issue;
    let Ok((me, mode, issue)) = helper_issue(f, who).await else {
        return Ok(rep.report_not_issue_helper.clone());
    };
    if mode == RunMode::Drafting {
        return Err(ToolCallError::denied(rep.report_drafting_denied.clone()));
    }
    if !a.checks.is_empty() && matches!(mode, RunMode::ReadOnlyReview | RunMode::ReadOnlyCollaborator) {
        return Err(ToolCallError::denied(rep.report_readonly_checks_denied.clone()));
    }
    if !a.checks.is_empty() {
        let Some(note_id) = issue.acceptance_note_id.as_deref() else {
            return Err(ToolCallError::not_found(t("server.acceptance.noTable", &[("number", issue.number.into())])));
        };
        let maker = crate::note::Maker {
            from: me.id.clone(),
            by: me.name.clone(),
            run: None,
        };
        f.note
            .acceptance_apply_checks(&maker, note_id, &a.checks)
            .await
            .map_err(|e| ToolCallError::failed(render(&rep.failed, &[("msg", &e.message)])))?;
    }
    let mut delivery_receipt = a.delivery_receipt;
    if a.pr_submit {
        if mode == RunMode::ReadOnlyAnswer {
            return Err(ToolCallError::denied(rep.report_readonly_pr_denied.clone()));
        }
        let submitted_receipt = submit(f, who, Some(&a.summary)).await?;
        if delivery_receipt.is_none() {
            delivery_receipt = submitted_receipt;
        }
    }
    let report = Report {
        status: if a.questions.is_empty() { ReportStatus::Done } else { ReportStatus::Blocked },
        summary: a.summary,
        questions: a.questions,
        answer: a.answer,
        remember: a.remember,
        delivery_receipt,
    };
    f.runtime.report(&me.id, &report).await.str_err()?;
    Ok(rep.report_recorded.clone())
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct PrArgs {
    summary: Option<String>,
}

pub(super) async fn pr_submit(f: &ToolRegistry, who: &Who, a: PrArgs) -> ToolTextResult {
    let receipt = submit(f, who, a.summary.as_deref()).await?;
    let label = match receipt.as_ref() {
        Some(DeliveryReceipt::PullRequest { url, .. }) => url.clone(),
        _ => String::new(),
    };
    Ok(render(&replies().issue.pr_submitted, &[("label", &label)]))
}

async fn submit(f: &ToolRegistry, who: &Who, summary: Option<&str>) -> ToolOutcome<Option<DeliveryReceipt>> {
    let (me, _mode, issue) = helper_issue(f, who)
        .await
        .map_err(|_| ToolCallError::denied(t("server.issue.prSubmitNotCurrent", &[])))?;
    if issue.mandate.strength != MandateStrength::Explicit || !issue.mandate.auto_submit_pr {
        return Err(ToolCallError::denied(t("server.issue.prSubmitNotAllowed", &[])));
    }
    let (Deliverable::PullRequest, Some(cwd)) = (issue.deliver, me.cwd.clone()) else {
        return Err(ToolCallError::invalid_input(t("server.issue.prSubmitUnavailable", &[])));
    };
    let repo = v_core::git::Repo::discover(std::path::Path::new(&cwd))
        .await
        .str_err()?
        .ok_or_else(|| ToolCallError::failed("not a git repository"))?;
    let branch = repo
        .head()
        .await
        .str_err()?
        .ok_or_else(|| ToolCallError::failed(t("server.issue.prSubmitUnavailable", &[])))?;
    let sha = repo.commit_id("HEAD").await.str_err()?;
    let written = match v_core::git::read::git_path(repo.root(), std::path::Path::new("vibevalley-pr.md")) {
        Ok(p) => tokio::fs::read_to_string(&p).await.ok().and_then(|text| pull_request_text(&text)),
        Err(_) => None,
    };
    let (title, body) = written.unwrap_or_else(|| (issue.title.clone(), summary.unwrap_or("").to_string()));
    let req = SubmitBranch {
        cwd,
        branch,
        sha,
        base: f.runtime.base_branch(&me.id).unwrap_or_else(|| "main".into()),
        title,
        body,
        dry_run: None,
    };
    let data = f.pull.publish(&req, Some(&issue.id)).await.tool_msg()?;
    let url = data.url.clone().unwrap_or_else(|| data.branch.clone());
    let receipt = DeliveryReceipt::PullRequest {
        url,
        number: data.number,
        branch: Some(data.branch),
        summary: summary.map(|s| s.trim().to_string()).filter(|s| !s.is_empty()),
    };
    let _ = f
        .issue
        .update_from_input(issue_update_input(
            issue.id.clone(),
            IssueUpdate {
                delivery_receipt: Some(receipt.clone()),
                ..Default::default()
            },
        ))
        .await;
    Ok(Some(receipt))
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct DigestArgs {
    window_hours: Option<i64>,
}

pub(super) async fn digest_get(f: &ToolRegistry, _who: &Who, a: DigestArgs) -> ToolTextResult {
    let digest = f
        .issue
        .issue_digest_get_endpoint(&IssueDigestGetInput { window_hours: a.window_hours }, f.ctx.clock.as_ref())
        .await
        .tool_msg()?;
    let rep = &replies().issue;
    let mut parts = Vec::new();
    let p = &digest.progress;
    let asking = p.asking.len().to_string();
    let reviewing = p.reviewing.len().to_string();
    let stuck = p.stuck.len().to_string();
    let working = p.working.len().to_string();
    let completed_recent = p.completed_recent.len().to_string();
    let runs_total = p.runs_total.to_string();
    let runs_completed = p.runs_completed.to_string();
    let runs_failed = p.runs_failed.to_string();
    let runs_interrupted = p.runs_interrupted.to_string();
    parts.push(render(
        &rep.digest_progress,
        &[
            ("asking", &asking),
            ("reviewing", &reviewing),
            ("stuck", &stuck),
            ("working", &working),
            ("completed_recent", &completed_recent),
            ("runs_total", &runs_total),
            ("runs_completed", &runs_completed),
            ("runs_failed", &runs_failed),
            ("runs_interrupted", &runs_interrupted),
        ],
    ));
    for item in p.asking.iter().chain(p.stuck.iter()).chain(p.reviewing.iter()).take(8) {
        let detail = if item.detail.is_empty() {
            String::new()
        } else {
            format!(" — {}", item.detail)
        };
        parts.push(format!("  - #{} {}{detail}", item.number, item.title));
    }

    let mut health_lines = vec![rep.digest_health_header.clone()];
    if digest.repo_health.is_empty() {
        health_lines.push(rep.digest_health_empty.clone());
    } else {
        for h in &digest.repo_health {
            let in_progress = h.in_progress_issues.to_string();
            let in_review = h.in_review_issues.to_string();
            let blocked = h.blocked_issues.to_string();
            let stuck = h.stuck_issues.to_string();
            let overdue = h.overdue_issues.to_string();
            health_lines.push(render(
                &rep.digest_health_row,
                &[
                    ("repo", &h.repo),
                    ("status", repo_health_str(h.status)),
                    ("in_progress", &in_progress),
                    ("in_review", &in_review),
                    ("blocked", &blocked),
                    ("stuck", &stuck),
                    ("overdue", &overdue),
                ],
            ));
        }
    }
    parts.push(health_lines.join("\n"));

    let mut triage_lines = vec![rep.digest_triage_header.clone()];
    if digest.triage.is_empty() {
        triage_lines.push(rep.digest_triage_empty.clone());
    } else {
        for s in &digest.triage {
            let number = s.issue_number.to_string();
            triage_lines.push(render(
                &rep.digest_triage_row,
                &[
                    ("id", &s.id),
                    ("number", &number),
                    ("title", &s.issue_title),
                    ("summary", &s.summary),
                    ("reason", &s.reason),
                ],
            ));
        }
    }
    parts.push(triage_lines.join("\n"));
    Ok(parts.join("\n\n"))
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct TriageSuggestArgs {
    #[serde(deserialize_with = "lenient_id")]
    issue_id: String,
    reason: String,
    summary: Option<String>,
    priority: Option<String>,
    repo: Option<String>,
    agent: Option<String>,
    tags: Option<Vec<String>>,
    status: Option<String>,
    relations: Option<Vec<IssueRelation>>,
}

pub(super) async fn triage_suggest(f: &ToolRegistry, who: &Who, a: TriageSuggestArgs) -> ToolTextResult {
    let rep = &replies().issue;
    let Who::Orchestrator(_) = who else {
        return Err(ToolCallError::denied(rep.triage_orchestrator_only.clone()));
    };
    let created = f
        .issue
        .issue_triage_suggest_endpoint(
            Caller::Orchestrator,
            BacklogTriageSuggestInput {
                issue_id: a.issue_id,
                reason: a.reason,
                summary: a.summary,
                patch: TriagePatch {
                    priority: parse_priority_opt(&a.priority)?,
                    repo: a.repo,
                    agent: a.agent,
                    tags: a.tags,
                    status: parse_status_opt(&a.status)?,
                    relations: a.relations,
                    due_at: None,
                },
            },
            f.ctx.clock.as_ref(),
        )
        .await
        .tool_msg()?;
    let number = created.issue_number.to_string();
    Ok(render(
        &rep.triage_created,
        &[
            ("id", &created.id),
            ("number", &number),
            ("title", &created.issue_title),
            ("summary", &created.summary),
        ],
    ))
}

fn pull_request_text(text: &str) -> Option<(String, String)> {
    let mut lines = text.lines();
    let title = lines.next()?.trim_start_matches('#').trim().to_string();
    if title.is_empty() {
        return None;
    }
    Some((title, lines.collect::<Vec<_>>().join("\n").trim().to_string()))
}

#[cfg(test)]
mod tests {
    #[test]
    fn a_pull_request_file_reads_as_title_and_body() {
        assert_eq!(
            super::pull_request_text("# feat(x): add y\n\n## What changed\n- y\n"),
            Some(("feat(x): add y".into(), "## What changed\n- y".into()))
        );
        assert_eq!(super::pull_request_text("\nbody"), None);
    }
}
