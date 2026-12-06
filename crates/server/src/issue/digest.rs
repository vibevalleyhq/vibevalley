//! Router read/digest/triage/retro endpoint handlers on [`Board`].

use v_core::core::OptionStrExt;
use v_core::core::time::Clock;
use vibevalley_core::Move;
use vibevalley_core::brief::milestones_of;
use vibevalley_core::i18n::t;
use vibevalley_core::rules::short_title;
use vibevalley_protocol::{
    ActorKind, ApiError, AppliedIssue, BacklogTriageConfirmInput, BacklogTriageDismissInput, BacklogTriageSuggestInput, BacklogTriageSuggestion, BizCode,
    Caller, Changes, Channel, Issue, IssueDigestGetInput, IssueFilter, IssueHistory, IssueRequest, IssueSplitInput, IssueStatus, IssueStatusUpdateInput,
    IssueTimeline, IssueUpdate, IssueUpdateInput, MorningDigest, Preview, RepoHealth, Run, Session,
};

use super::actions::{Settled, apply_preview_edit, edit_rewords, moves_words, resolve_agent, settle};
use super::board::Board;
use super::edit;
use super::family::ChildDraft;
use crate::context::error::{ApiResultExt, refused_t};

impl Board {
    // --- Router dispatch helpers for all 17 `Issue*` endpoints ---

    pub(crate) async fn issue_list_endpoint(&self, filter: &IssueFilter, clock: &dyn Clock) -> Result<Vec<Issue>, ApiError> {
        let issues = self.issues().await?;
        Ok(vibevalley_core::pick_issues(&issues, filter, clock.now_ms()))
    }

    pub(crate) async fn issue_retro_endpoint(
        &self,
        input: &vibevalley_protocol::IssueRetroGetInput,
        clock: &dyn Clock,
    ) -> Result<vibevalley_protocol::IssueRetroReport, ApiError> {
        let issues = self.issues().await?;
        let window = input.window.unwrap_or(vibevalley_protocol::RetroWindow::Days7);
        Ok(vibevalley_core::issue_retro(&issues, window, clock.now_ms()))
    }

    pub(crate) async fn repo_health_inputs(&self) -> Vec<vibevalley_core::RepoHealthInput> {
        let Some(repos) = &self.repos else {
            return Vec::new();
        };
        repos
            .list_summaries()
            .await
            .into_iter()
            .map(|r| vibevalley_core::RepoHealthInput {
                name: r.name,
                last_commit_at: r.last,
            })
            .collect()
    }

    pub(crate) async fn repo_health_list(&self, evaluated_at: i64) -> Result<Vec<RepoHealth>, ApiError> {
        let (issues, sessions, repos) = tokio::join!(self.issues(), self.sessions(), self.repo_health_inputs());
        let issues = issues?;
        let sessions = sessions?;
        Ok(vibevalley_core::assess_repos_health(&repos, &issues, &sessions, evaluated_at))
    }

    pub(crate) async fn repo_summaries_with_health(&self, repo: &crate::repo::Repo, evaluated_at: i64) -> Vec<vibevalley_protocol::RepoSummary> {
        let mut summaries = repo.list_summaries().await;
        if summaries.is_empty() {
            return summaries;
        }
        let inputs: Vec<vibevalley_core::RepoHealthInput> = summaries
            .iter()
            .map(|r| vibevalley_core::RepoHealthInput {
                name: r.name.clone(),
                last_commit_at: r.last,
            })
            .collect();
        if let (Ok(issues), Ok(sessions)) = tokio::join!(self.issues(), self.sessions()) {
            let healths = vibevalley_core::assess_repos_health(&inputs, &issues, &sessions, evaluated_at);
            for summary in &mut summaries {
                if let Some(health) = healths.iter().find(|h| h.repo == summary.name) {
                    summary.health = Some(health.clone());
                }
            }
        }
        summaries
    }

    async fn save_triage_store(&self, store: &super::board::TriageStore) -> Result<(), ApiError> {
        let json = serde_json::to_string_pretty(store).map_internal()?;
        tokio::fs::write(&self.triage_path, json).await.map_internal()
    }

    pub(crate) async fn triage_list(&self, clock: &dyn Clock) -> Result<Vec<BacklogTriageSuggestion>, ApiError> {
        let (issues, repos) = tokio::join!(self.issues(), self.repo_health_inputs());
        let issues = issues?;
        let store = self.triage.lock().await;
        let mut out = vibevalley_core::suggest_backlog_triage(&issues, &repos, clock.now_ms(), &store.dismissed);
        for custom in &store.custom {
            if !store.dismissed.contains(&custom.id)
                && !out.iter().any(|s| s.id == custom.id)
                && issues.iter().any(|i| i.id == custom.issue_id && i.status == IssueStatus::Backlog)
            {
                out.push(custom.clone());
            }
        }
        Ok(out)
    }

    pub(crate) async fn issue_triage_suggest_endpoint(
        &self,
        caller: Caller,
        input: BacklogTriageSuggestInput,
        clock: &dyn Clock,
    ) -> Result<BacklogTriageSuggestion, ApiError> {
        let item = self.get(&input.issue_id).await?;
        if item.status != IssueStatus::Backlog {
            return Err(ApiError::new(
                BizCode::IssueRefused,
                t("server.issue.triage.onlyBacklog", &[("n", item.number.into())]),
            ));
        }
        let has_patch = input.patch.priority.is_some()
            || input.patch.repo.is_some()
            || input.patch.agent.is_some()
            || input.patch.tags.is_some()
            || input.patch.status.is_some()
            || input.patch.relations.is_some()
            || input.patch.due_at.is_some();
        if !has_patch {
            return Err(ApiError::new(BizCode::IssueRefused, t("server.issue.triage.emptyPatch", &[])));
        }
        let reason = input.reason.trim();
        if reason.is_empty() {
            return Err(ApiError::new(BizCode::IssueRefused, t("server.issue.triage.emptyReason", &[])));
        }
        let all_issues = self.issues().await?;
        let mut patch = input.patch;
        if let Some(rels) = patch.relations {
            patch.relations = Some(super::board::resolve_relations(&all_issues, Some(&item.id), &rels)?);
        }
        let summary = input.summary.trimmed_non_empty().map(String::from).unwrap_or_else(|| reason.to_string());
        let source = match caller {
            Caller::User | Caller::Remote => ActorKind::User,
            Caller::Orchestrator | Caller::Session => ActorKind::Agent,
        };
        let suggestion = BacklogTriageSuggestion {
            id: format!("triage:{}", uuid::Uuid::now_v7()),
            issue_id: item.id,
            issue_number: item.number,
            issue_title: item.title,
            reason: reason.to_string(),
            summary,
            source,
            patch,
            created_at: clock.now_ms(),
        };
        let mut store = self.triage.lock().await;
        store.custom.push(suggestion.clone());
        self.save_triage_store(&store).await?;
        Ok(suggestion)
    }

    pub(crate) async fn issue_triage_confirm_endpoint(&self, input: &BacklogTriageConfirmInput, clock: &dyn Clock) -> Result<AppliedIssue, ApiError> {
        let suggestions = self.triage_list(clock).await?;
        let suggestion = suggestions
            .into_iter()
            .find(|s| s.id == input.id)
            .ok_or_else(|| ApiError::new(BizCode::IssueNotFound, t("server.issue.triage.notFound", &[("id", input.id.clone().into())])))?;
        let current = self.get(&suggestion.issue_id).await?;
        if current.status != IssueStatus::Backlog {
            return Err(ApiError::new(
                BizCode::IssueRefused,
                t("server.issue.triage.onlyBacklog", &[("n", current.number.into())]),
            ));
        }
        let patch = &suggestion.patch;
        let merged_relations = patch.relations.as_ref().map(|proposed| {
            let mut next = current.relations.clone();
            for rel in proposed {
                if !next.contains(rel) {
                    next.push(rel.clone());
                }
            }
            next
        });
        let has_field_edits = patch.priority.is_some()
            || patch.repo.is_some()
            || patch.agent.is_some()
            || patch.tags.is_some()
            || merged_relations.is_some()
            || patch.due_at.is_some();
        let mut updated = current;
        if has_field_edits {
            updated = self
                .update_from_input(IssueUpdateInput {
                    id: updated.id.clone(),
                    priority: patch.priority,
                    repo: patch.repo.clone(),
                    agent: patch.agent.clone(),
                    tags: patch.tags.clone(),
                    relations: merged_relations,
                    due_at: patch.due_at,
                    ..Default::default()
                })
                .await?;
        }
        if let Some(target_status) = patch.status
            && target_status != IssueStatus::Backlog
        {
            updated = self
                .status_from_input(&IssueStatusUpdateInput {
                    id: updated.id.clone(),
                    status: target_status,
                    text: None,
                    agent: None,
                    edit: None,
                    delivery_receipt: None,
                    request_key: None,
                    revision: None,
                })
                .await?;
        }
        let mut store = self.triage.lock().await;
        store.custom.retain(|c| c.id != input.id);
        store.dismissed.insert(input.id.clone());
        self.save_triage_store(&store).await?;
        Ok(AppliedIssue::from_issue(updated, self.seq()))
    }

    pub(crate) async fn dismiss_triage(&self, input: &BacklogTriageDismissInput) -> Result<(), ApiError> {
        let mut store = self.triage.lock().await;
        store.custom.retain(|c| c.id != input.id);
        store.dismissed.insert(input.id.clone());
        self.save_triage_store(&store).await?;
        Ok(())
    }

    pub(crate) async fn morning_digest(&self, window_start: i64, window_end: i64) -> Result<MorningDigest, ApiError> {
        let (issues, sessions, repos) = tokio::join!(self.issues(), self.sessions(), self.repo_health_inputs());
        let issues = issues?;
        let sessions = sessions?;
        let mut sids = std::collections::HashSet::<String>::new();
        let mut issue_ids = Vec::with_capacity(issues.len());
        for issue in &issues {
            issue_ids.push(issue.id.clone());
            for exec in issue.executions() {
                sids.insert(exec.session().to_owned());
            }
            if let Some(r) = &issue.refining {
                sids.insert(r.session.clone());
            }
        }
        if !issue_ids.is_empty()
            && let Ok(helper_sids) = self.ctx.service.link.helper_session_ids_for_issues(&issue_ids).await
        {
            sids.extend(helper_sids);
        }
        let sid_list: Vec<String> = sids.into_iter().collect();
        let runs = if sid_list.is_empty() {
            Vec::new()
        } else {
            self.ctx.service.session.runs_for_sessions(&sid_list).await.unwrap_or_default()
        };
        let store = self.triage.lock().await;
        Ok(vibevalley_core::build_morning_digest(&vibevalley_core::MorningDigestInput {
            repos: &repos,
            issues: &issues,
            sessions: &sessions,
            runs: &runs,
            window_start,
            window_end,
            custom_triage: &store.custom,
            dismissed_ids: &store.dismissed,
        }))
    }

    pub(crate) async fn issue_digest_get_endpoint(&self, input: &IssueDigestGetInput, clock: &dyn Clock) -> Result<MorningDigest, ApiError> {
        let hours = input.window_hours.unwrap_or(24).clamp(1, 168);
        let window_end = clock.now_ms();
        let window_start = window_end.saturating_sub(hours * 60 * 60_000);
        self.morning_digest(window_start, window_end).await
    }

    pub(crate) async fn issue_create_endpoint(&self, req: &IssueRequest) -> Result<AppliedIssue, ApiError> {
        let key = req.request_key.clone();
        self.create_keys
            .once(key.as_deref(), async move {
                let issue = self.create_from_request(req).await?;
                Ok(AppliedIssue::from_issue(issue, self.seq()))
            })
            .await
    }

    pub(crate) async fn issue_update_endpoint(&self, input: IssueUpdateInput) -> Result<AppliedIssue, ApiError> {
        let issue = self.update_from_input(input).await?;
        Ok(AppliedIssue::from_issue(issue, self.seq()))
    }

    pub(crate) async fn delete_issue(&self, id: &str) -> Result<(), ApiError> {
        let id = self.get(id).await?.id;
        Ok(self.remove(&id).await?)
    }

    pub(crate) async fn preview_delete_issue(&self, id: &str) -> Result<Preview, ApiError> {
        let item = self.get(id).await?;
        if item.was_sent() {
            return Err(refused_t(BizCode::IssueRefused, "server.issue.started", &[]));
        }
        let mut does = vec![t(
            "server.issue.does.deleteIssue",
            &[("n", item.number.into()), ("title", short_title(&item.title).into())],
        )];
        if let Some(r) = &item.refining {
            does.push(t("server.issue.does.drafterLeaves", &[("name", r.name.clone().into())]));
        }
        Ok(Preview { does })
    }

    pub(crate) async fn issue_status_update_endpoint(&self, input: &IssueStatusUpdateInput) -> Result<AppliedIssue, ApiError> {
        let key = input.request_key.clone();
        self.status_keys
            .once(key.as_deref(), async move {
                let issue = self.status_from_input(input).await?;
                Ok(AppliedIssue::from_issue(issue, self.seq()))
            })
            .await
    }

    pub(crate) async fn preview_status_update(&self, input: &IssueStatusUpdateInput) -> Result<Preview, ApiError> {
        let mut item = self.get(&input.id).await?;
        Self::verify_approval(&item, input.status, input.revision.as_ref())?;
        if let Some(edit) = &input.edit {
            if edit_rewords(edit) && item.was_sent() {
                return Err(refused_t(BizCode::IssueRefused, "server.issue.started", &[]));
            }
            apply_preview_edit(&mut item, edit);
        }
        if let Some(raw_agent) = &input.agent {
            let agent = resolve_agent(self, raw_agent);
            if !agent.is_empty() && item.assigned_agent() != Some(agent.as_str()) {
                if input.status != IssueStatus::Todo {
                    return Err(refused_t(BizCode::IssueRefused, "server.issue.handOverOnTodo", &[]));
                }
                let execution = self.execution();
                if execution.profile_info(&agent).is_none() && execution.check_agent(&agent).is_err() {
                    return Err(refused_t(BizCode::IssueRefused, "server.issue.profileGone", &[("id", agent.into())]));
                }
                edit::assign(&mut item, &agent, 0);
                if item.status == IssueStatus::Todo {
                    let settled = Settled {
                        mv: Move::Start,
                        to: IssueStatus::Todo,
                        said: input.text.as_deref().unwrap_or("").trim().to_string(),
                    };
                    return Ok(Preview {
                        does: moves_words(self, &item, &settled).await?,
                    });
                }
            }
        }
        let settled = settle(&item, input.status, input.text.as_deref().unwrap_or(""), input.delivery_receipt.as_ref())?;
        Ok(Preview {
            does: moves_words(self, &item, &settled).await?,
        })
    }

    pub(crate) async fn issue_split_endpoint(&self, input: &IssueSplitInput) -> Result<String, ApiError> {
        let mut parent = self.get(&input.id).await?;
        if let Some(title) = input.title.trimmed_non_empty() {
            parent = self
                .edit(
                    &parent.id,
                    &IssueUpdate {
                        title: Some(title.into()),
                        ..Default::default()
                    },
                )
                .await?;
        }
        let drafts = input
            .tasks
            .iter()
            .map(|d| ChildDraft {
                id: d.id.clone(),
                title: d.title.clone().unwrap_or_default(),
                brief: d.brief.clone(),
                needs: d.needs.clone().unwrap_or_default(),
                acceptance: d.acceptance.unwrap_or(false),
                check: d.check.clone(),
                scope: d.scope.clone().unwrap_or_default(),
                agent: d.agent.clone().filter(|a| !a.trim().is_empty()),
            })
            .collect();
        let made = self.split(&parent.id, drafts).await?;
        let mut out = t("server.issue.split.created", &[("n", parent.number.into()), ("count", made.len().into())]);
        for child in made {
            out.push_str(&format!("\n{}: vv://issue/{}", child.title, child.id));
        }
        Ok(out)
    }

    pub(crate) async fn issue_timeline(&self, id: &str) -> Result<IssueTimeline, ApiError> {
        let item = self.get(id).await?;
        let runs = self.runs(&item.id).await?;
        let sessions = self.sessions().await?;
        let activities = self.ctx.service.issue.list_activities(&item.id).await.map_internal()?;
        let mut issue_labels = std::collections::HashMap::<String, String>::new();
        for act in &activities {
            match &act.payload {
                vibevalley_protocol::IssueActivityPayload::ParentChanged { from, to } => {
                    for id_opt in [from.as_deref(), to.as_deref()] {
                        if let Some(ref_id) = id_opt
                            && !issue_labels.contains_key(ref_id)
                            && let Ok(Some(found)) = self.ctx.service.issue.get_by_ref(ref_id).await
                        {
                            issue_labels.insert(ref_id.to_owned(), format!("#{}", found.number));
                        }
                    }
                }
                vibevalley_protocol::IssueActivityPayload::DependenciesChanged { added, removed } => {
                    for ref_id in added.iter().chain(removed.iter()) {
                        if !issue_labels.contains_key(ref_id)
                            && let Ok(Some(found)) = self.ctx.service.issue.get_by_ref(ref_id).await
                        {
                            issue_labels.insert(ref_id.clone(), format!("#{}", found.number));
                        }
                    }
                }
                vibevalley_protocol::IssueActivityPayload::RelationsChanged { added, removed } => {
                    for rel in added.iter().chain(removed.iter()) {
                        let ref_id = rel.issue.as_str();
                        if !issue_labels.contains_key(ref_id)
                            && let Ok(Some(found)) = self.ctx.service.issue.get_by_ref(ref_id).await
                        {
                            issue_labels.insert(ref_id.to_owned(), format!("#{}", found.number));
                        }
                    }
                }
                _ => {}
            }
        }
        let execution = self.execution();
        Ok(milestones_of(
            &item,
            &runs,
            &activities,
            |s| sessions.iter().find(|x| x.id == s).map(|x| x.name.clone()),
            |agent_id| execution.profile_info(agent_id).map(|p| p.name),
            |ref_id| issue_labels.get(ref_id).cloned().unwrap_or_else(|| ref_id.to_owned()),
        ))
    }

    pub(crate) async fn issue_runs(&self, id: &str) -> Result<Vec<Run>, ApiError> {
        let item = self.get(id).await?;
        Ok(self.runs(&item.id).await?)
    }

    pub(crate) async fn issue_diff(
        &self,
        caller: Caller,
        id: &str,
        since_tree: Option<&str>,
        on_reviewed: Option<&(dyn Fn(&str) + Send + Sync)>,
    ) -> Result<Changes, ApiError> {
        let item = self.get(id).await?;
        let changes = self.changes_of(&item, since_tree).await?;
        if let Some(on_reviewed) = on_reviewed
            && caller == Caller::User
            && let Some(session) = item.latest_session_id()
            && self.session(session).await.is_some()
        {
            on_reviewed(session);
        }
        Ok(changes)
    }

    /// Every issue with its sessions and its board projection; `channels` name the agents on duty there.
    pub(crate) async fn issue_history(&self, channels: &[Channel], clock: &dyn Clock) -> Result<Vec<IssueHistory>, ApiError> {
        let issues = self.issues().await?;
        let active_sessions = self.sessions().await?;
        let active_by_id: std::collections::HashMap<&str, &Session> = active_sessions.iter().map(|s| (s.id.as_str(), s)).collect();
        let mut needed_past = std::collections::HashSet::<String>::new();
        for issue in &issues {
            for exec in issue.executions() {
                let sid = exec.session();
                if !active_by_id.contains_key(sid) {
                    needed_past.insert(sid.to_owned());
                }
            }
        }
        let past_list: Vec<String> = needed_past.into_iter().collect();
        let past_by_id: std::collections::HashMap<String, Session> = if past_list.is_empty() {
            std::collections::HashMap::new()
        } else {
            self.ctx
                .service
                .session
                .past_many(&past_list)
                .await
                .unwrap_or_default()
                .into_iter()
                .map(|s| (s.id.clone(), s))
                .collect()
        };
        let mut by_issue = vibevalley_core::status::board_summary(&issues, &active_sessions, channels, Some(clock.now_ms())).by_issue;
        let mut out = Vec::with_capacity(issues.len());
        for issue in issues {
            let Some(summary) = by_issue.remove(&issue.id) else {
                continue;
            };
            let ids: Vec<String> = issue.executions().map(|e| e.session().to_string()).collect();
            let mut sessions = Vec::with_capacity(ids.len());
            let mut missing_sessions = Vec::new();
            for id in &ids {
                if let Some(active) = active_by_id.get(id.as_str()) {
                    if !sessions.iter().any(|x: &Session| &x.id == id) {
                        sessions.push((*active).clone());
                    }
                } else if let Some(past) = past_by_id.get(id) {
                    if !sessions.iter().any(|x: &Session| &x.id == id) {
                        sessions.push(past.clone());
                    }
                } else {
                    missing_sessions.push(id.clone());
                }
            }
            out.push(IssueHistory {
                issue,
                summary,
                sessions,
                missing_sessions,
            });
        }
        Ok(out)
    }
}
