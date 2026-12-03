use vibevalley_core::{IssueEvent, Move, status_move};
use vibevalley_protocol::{
    ActorRef, Assignment, Deliverable, DeliveryReceipt, Issue, IssueActivityPayload, IssueActivityRecord, IssueCanceled, IssueStageKind as StageKind,
    IssueStatus, Landing, PullRequestState, RunTriggerKind, SessionClose,
};

use super::super::store::{BoardError, IssueChange, Result, find_issue};
use super::helpers::{clean_tags, default_words, effective_assignee, normalize_owner_with_port, normalize_timestamp, resolve_blocked_by, resolve_relations};
use super::{Board, NewIssue};

impl Board {
    pub(in crate::issue) async fn record_issue_activities(&self, was: &Issue, now: &Issue, actor: ActorRef, at: i64) {
        let records = vibevalley_core::brief::diff_issue_activities(was, now, actor, at, || format!("ia_{}", uuid::Uuid::now_v7()));
        if !records.is_empty()
            && let Err(err) = self.ctx.service.issue.append_activities(&records).await
        {
            tracing::warn!(issue_id = %now.id, error = %err, "issue.activity failed to persist property changes");
        }
    }

    pub(in crate::issue) async fn record_status_activity(&self, issue_id: &str, from: IssueStatus, to: IssueStatus, actor: ActorRef, at: i64) {
        if from == to {
            return;
        }
        let record = IssueActivityRecord {
            id: format!("ia_{}", uuid::Uuid::now_v7()),
            issue_id: issue_id.into(),
            actor,
            payload: IssueActivityPayload::StatusChanged { from, to },
            created_at: at,
        };
        if let Err(err) = self.ctx.service.issue.append_activities(&[record]).await {
            tracing::warn!(issue_id = %issue_id, error = %err, "issue.activity failed to persist status change");
        }
    }

    pub(in crate::issue) fn change_async<'a>(
        &'a self,
        id: &'a str,
        change: IssueChange,
    ) -> std::pin::Pin<Box<dyn std::future::Future<Output = Result<Issue>> + Send + 'a>> {
        Box::pin(async move {
            let prev = self.state.issue(id).await.ok().flatten();
            let updated = self.state.change(id, change).await?;
            if let Some(was) = prev {
                let at = self.ctx.now();
                self.record_issue_activities(&was, &updated, ActorRef::self_user(), at).await;
                if was.status != updated.status {
                    self.emit_event(IssueEvent::StatusChanged {
                        issue_id: updated.id.clone(),
                        issue_number: updated.number,
                        from: was.status,
                        to: updated.status,
                        assignee: effective_assignee(&updated),
                        at,
                    });
                }
            }
            Ok(updated)
        })
    }

    pub async fn create(&self, new: NewIssue) -> Result<Issue> {
        let machine_id = new.machine_id.as_deref().map(str::trim).filter(|m| !m.is_empty()).map(String::from);
        let repo_root_from_repo = match &new.repo {
            Some(path) => {
                let raw = path.to_string_lossy();
                let norm = self.normalize_repo_hint(&raw).await;
                (!norm.is_empty()).then_some(norm)
            }
            None => None,
        };
        let explicit_owner = new.owner.is_some();
        if !new.agent.trim().is_empty() {
            self.execution.check_agent(new.agent.trim())?;
        }
        let (title, description) =
            vibevalley_core::brief::issue_words(&new.title, &new.description).ok_or_else(|| BoardError::Other("the issue has no title".into()))?;
        if new
            .constraints
            .as_ref()
            .is_some_and(|c| c.acceptance && c.check.as_deref().unwrap_or("").is_empty())
        {
            return Err(BoardError::Other("an acceptance issue needs a check command".into()));
        }
        let attachments = self.resolve_attachments(&new.attachments).await?;

        let id = {
            let _work = self.work.lock().await;
            let all_issues = self.issues().await?;
            let parent = match &new.parent {
                Some(p) => Some(find_issue(&all_issues, p).cloned().ok_or_else(|| BoardError::NoIssue(p.clone()))?),
                None => None,
            };
            let blocked_by = resolve_blocked_by(&all_issues, None, &new.blocked_by)?;
            let relations = resolve_relations(&all_issues, None, &new.relations)?;
            if let Some(p) = &parent
                && p.status.is_closed()
            {
                return Err(BoardError::Other(format!("issue #{} is closed", p.number)));
            }
            let repo_root = repo_root_from_repo.or_else(|| parent.as_ref().and_then(|p| p.repo.clone()));
            let stored_max = all_issues.iter().map(|t| t.number).max().unwrap_or(0);
            let number = self.state.next("issue", stored_max).await?;
            let id = format!("i{number}");
            let mut graph: Vec<(String, Option<String>, Vec<String>)> =
                all_issues.iter().map(|t| (t.id.clone(), t.parent.clone(), t.blocked_by.clone())).collect();
            graph.push((id.clone(), parent.as_ref().map(|p| p.id.clone()), blocked_by.clone()));
            let problems = vibevalley_core::dependency_problems(&graph);
            if !problems.is_empty() {
                return Err(BoardError::Other(format!("the dependencies do not form a DAG: {problems:?}")));
            }
            let at = self.ctx.now();
            let mut issue = Issue::new(&id, number, title.clone(), at);
            if let Some(existing_id) = new.body_note_id.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
                let Some(existing_note) = self.ctx.service.note.get(existing_id).await? else {
                    return Err(BoardError::Other(format!("note {existing_id} not found")));
                };
                let ids = super::super::acceptance::IssueNoteIds::fresh();
                let progress = self
                    .create_acceptance_note(
                        &ids.acceptance,
                        &existing_note.id,
                        new.acceptance_preset,
                        &new.acceptance,
                        repo_root.as_deref(),
                        at,
                    )
                    .await?;
                issue.description = existing_note
                    .preview
                    .as_ref()
                    .map(vibevalley_note::summary_from_note_preview)
                    .unwrap_or_default();
                issue.body_note_id = existing_note.id;
                issue.acceptance_note_id = Some(ids.acceptance);
                issue.acceptance = Some(progress);
            } else {
                let notes = self
                    .create_issue_notes(&title, &description, new.acceptance_preset, &new.acceptance, repo_root.as_deref(), at)
                    .await?;
                notes.bind(&mut issue);
                issue.description = description.clone();
            }
            issue.deliver = new.deliver;
            issue.repo = repo_root;
            issue.machine_id = machine_id;
            issue.priority = parent.as_ref().map(|p| p.priority).unwrap_or(new.priority);
            let parent_agent = parent.as_ref().and_then(|p| p.assigned_agent()).map(String::from);
            issue.parent = parent.map(|p| p.id);
            issue.blocked_by = blocked_by;
            issue.relations = relations.clone();
            if let Some(ref repo_id) = issue.repo {
                issue.projects = vec![repo_id.clone()];
            }
            issue.constraints = new.constraints;
            issue.cron = new.cron;
            issue.attachments = attachments;
            issue.tags = clean_tags(&new.tags);
            issue.start_at = normalize_timestamp(new.start_at);
            issue.due_at = normalize_timestamp(new.due_at);
            issue.owner = normalize_owner_with_port(self.execution.as_ref(), new.owner).or_else(|| Some(ActorRef::self_user()));
            if let Some(mut m) = new.mandate {
                if new.auto_submit_pr {
                    m.auto_submit_pr = true;
                }
                issue.mandate = m;
            } else if new.auto_submit_pr {
                issue.mandate = vibevalley_protocol::IssueMandate::explicit("", true);
            }
            let agent = new.agent.trim().to_string();
            let agent = if agent.is_empty() { parent_agent.unwrap_or_default() } else { agent };
            if !agent.is_empty() {
                issue.assignments = vec![Assignment {
                    id: format!("{id}-a1"),
                    issue: id.clone(),
                    agent,
                    assigned_at: at,
                    ended_at: None,
                    executions: vec![],
                }];
            }
            self.state.put_issues(std::slice::from_ref(&issue)).await?;
            let link_svc = self.ctx.service.link.clone();
            let created_id = id.clone();
            let repo_id = issue.repo.clone();
            if let Err(err) = self
                .ctx
                .service
                .transaction::<_, crate::service::DbError>(move |tx| {
                    Box::pin(async move {
                        if !relations.is_empty() {
                            link_svc.replace_issue_relations_in_tx(tx, &created_id, &relations, "user:self", at).await?;
                        }
                        if let Some(r) = repo_id.as_deref() {
                            link_svc
                                .sync_primary_project_in_tx(tx, &vibevalley_protocol::EntityRef::Issue { id: created_id.clone() }, Some(r), "user:self", at)
                                .await?;
                        }
                        Ok(())
                    })
                })
                .await
            {
                tracing::warn!(issue_id = %id, error = %err, "issue.create failed to persist canonical entity_links");
            }
            id
        };
        let created = self.stored(&id).await?;
        if (!created.assignments.is_empty() || explicit_owner)
            && let Some(assignee) = effective_assignee(&created)
        {
            self.emit_event(IssueEvent::Assigned {
                issue_id: created.id.clone(),
                issue_number: created.number,
                status: created.status,
                assignee,
                at: created.created_at,
            });
        }
        let prompt_markdown = self.read_body_note_markdown(&created).await;
        let links = vibevalley_note::links::extract_markdown_links(&prompt_markdown);
        if let Err(err) = self
            .ctx
            .service
            .link
            .replace_parsed_links(
                &vibevalley_protocol::EntityRef::Issue { id: created.id.clone() },
                &links,
                "user:self",
                self.ctx.now(),
            )
            .await
        {
            tracing::warn!(issue_id = %created.id, error = %err, "issue.create failed to sync markdown entity links");
        }
        Ok(created)
    }

    pub(in crate::issue) fn verify_approval(issue: &Issue, to: IssueStatus, seen: Option<&vibevalley_protocol::ReviewRevision>) -> Result<()> {
        if let Some(seen) = seen
            && (to != IssueStatus::Done || issue.delivery_evidence.as_ref().and_then(|e| e.reviews.last()).map(|r| &r.revision) != Some(seen))
        {
            return Err(BoardError::Other(vibevalley_i18n::t("server.issue.reviewChanged", &[])));
        }
        Ok(())
    }

    /// The user moves an issue on the board. `words` carry what to do this
    /// time for a round or a reopen.
    pub fn move_to_async<'a>(
        &'a self,
        reference: &'a str,
        to: IssueStatus,
        words: Option<&'a str>,
    ) -> std::pin::Pin<Box<dyn std::future::Future<Output = Result<Move>> + Send + 'a>> {
        self.move_with_receipt_async(reference, to, words, None, None)
    }

    pub fn move_reviewed_async<'a>(
        &'a self,
        reference: &'a str,
        to: IssueStatus,
        words: Option<&'a str>,
        seen: Option<&'a vibevalley_protocol::ReviewRevision>,
    ) -> std::pin::Pin<Box<dyn std::future::Future<Output = Result<Move>> + Send + 'a>> {
        self.move_with_receipt_async(reference, to, words, seen, None)
    }

    pub(crate) fn assigned_external(&self, issue: &Issue) -> bool {
        issue
            .assigned_agent()
            .and_then(|a| self.execution.profile_info(a))
            .is_some_and(|p| p.is_external)
    }

    pub fn move_with_receipt_async<'a>(
        &'a self,
        reference: &'a str,
        to: IssueStatus,
        words: Option<&'a str>,
        seen: Option<&'a vibevalley_protocol::ReviewRevision>,
        delivery_receipt: Option<DeliveryReceipt>,
    ) -> std::pin::Pin<Box<dyn std::future::Future<Output = Result<Move>> + Send + 'a>> {
        Box::pin(async move {
            let initial = self.stored(reference).await?;
            let issue_guard = self.issue_lock(&initial.id).await;
            let words = words.map(str::trim).filter(|w| !w.is_empty()).map(String::from);
            let (issue, mv) = {
                let _work = self.work.lock().await;
                let issue = self.stored(&initial.id).await?;
                Self::verify_approval(&issue, to, seen)?;
                let mv = match status_move(&issue, to).map_err(BoardError::Refused)? {
                    // An external agent runs outside VibeValley: the issue only changes lane.
                    Move::Start if self.assigned_external(&issue) => Move::Track,
                    mv => mv,
                };
                match mv {
                    Move::Start => {
                        if let Some(agent) = issue.assigned_agent() {
                            self.execution.check_agent(agent)?;
                        }
                        if issue.mandate.is_paused() {
                            self.change_async(&issue.id, IssueChange::Resumed).await?;
                        }
                        if let Some(w) = &words {
                            self.record_pre_hire_words(&issue, w, None).await?;
                        }
                        self.change_async(&issue.id, IssueChange::Queued).await?;
                    }
                    Move::Unqueue => {
                        if issue.queued_at.is_some() {
                            self.change_async(&issue.id, IssueChange::Unqueued).await?;
                        }
                        if issue.status != IssueStatus::Backlog {
                            let mut unqueued = self.stored(&issue.id).await?;
                            let prev_status = unqueued.status;
                            unqueued.status = IssueStatus::Backlog;
                            unqueued.queued_at = None;
                            unqueued.reviewed_at = None;
                            self.state.put_issues(&[unqueued]).await?;
                            self.record_status_activity(&issue.id, prev_status, IssueStatus::Backlog, ActorRef::self_user(), self.ctx.now())
                                .await;
                        }
                    }
                    Move::Round | Move::Reopen => {
                        let required = mv == Move::Reopen || issue.stage.state == StageKind::Reviewing;
                        if words.is_none() && required {
                            return Err(BoardError::WordsRequired);
                        }
                        self.room_for_round(&issue).await?;
                        self.change_async(&issue.id, IssueChange::Reopened).await?;
                    }
                    Move::Revive => {
                        let prev_status = issue.status;
                        let mut revived = issue.clone();
                        revived.status = IssueStatus::Backlog;
                        revived.closed_at = None;
                        revived.canceled = None;
                        revived.delivered = None;
                        revived.queued_at = None;
                        revived.reviewed_at = None;
                        let assignee = effective_assignee(&revived);
                        self.state.put_issues(&[revived]).await?;
                        if prev_status != IssueStatus::Backlog {
                            let at = self.ctx.now();
                            self.record_status_activity(&issue.id, prev_status, IssueStatus::Backlog, ActorRef::self_user(), at)
                                .await;
                            self.emit_event(IssueEvent::StatusChanged {
                                issue_id: issue.id.clone(),
                                issue_number: issue.number,
                                from: prev_status,
                                to: IssueStatus::Backlog,
                                assignee,
                                at,
                            });
                        }
                    }
                    Move::Track | Move::Complete | Move::Cancel | Move::Drop => {}
                }
                (issue, mv)
            };

            match mv {
                Move::Start => {
                    self.send_for_issue_async(&issue.id, None, RunTriggerKind::Issue).await?;
                }
                Move::Round | Move::Reopen => {
                    let round_words = words.unwrap_or_else(|| default_words(&issue));
                    self.send_for_issue_async(&issue.id, Some(round_words), RunTriggerKind::Comment).await?;
                }
                Move::Track => {
                    if let Some(s) = self.on_board(&issue).await {
                        self.execution.dismiss_session(&s.id, None).await?;
                    }
                    let _work = self.work.lock().await;
                    let mut tracked = self.stored(&issue.id).await?;
                    let prev_status = tracked.status;
                    tracked.status = to;
                    tracked.queued_at = None;
                    tracked.closed_at = None;
                    tracked.delivered = None;
                    tracked.canceled = None;
                    tracked.reviewed_at = (to == IssueStatus::InReview).then(|| self.ctx.now());
                    let assignee = effective_assignee(&tracked);
                    self.state.put_issues(&[tracked]).await?;
                    if prev_status != to {
                        let at = self.ctx.now();
                        self.record_status_activity(&issue.id, prev_status, to, ActorRef::self_user(), at).await;
                        self.emit_event(IssueEvent::StatusChanged {
                            issue_id: issue.id.clone(),
                            issue_number: issue.number,
                            from: prev_status,
                            to,
                            assignee,
                            at,
                        });
                    }
                }
                Move::Complete => {
                    self.complete_for_issue_async(&issue, delivery_receipt).await?;
                    drop(issue_guard);
                    self.refresh_queue_unlocked().await;
                }
                Move::Cancel | Move::Drop => {
                    self.close_issue_for_locked_parent_async(&issue, IssueCanceled::Dismissed).await?;
                    drop(issue_guard);
                    self.refresh_queue_unlocked().await;
                }
                Move::Unqueue | Move::Revive => {}
            }
            Ok(mv)
        })
    }

    /// Settles `reference` after its tracked pull request transitions to `merged` or `closed`.
    pub async fn settle_pull(&self, reference: &str, state: PullRequestState) -> Result<Option<Issue>> {
        let Some(initial) = self.issue(reference).await? else {
            return Ok(None);
        };
        let issue_guard = self.issue_lock(&initial.id).await;
        self.state.refresh_issue(&initial.id).await;
        let Some(updated) = self.issue(&initial.id).await? else {
            return Ok(None);
        };
        if state == PullRequestState::Open || !vibevalley_core::pr::finishes_with_pull_request(&updated) {
            return Ok(Some(updated));
        }
        if let Some(s) = self.on_board(&updated).await {
            let close = (state == PullRequestState::Merged).then_some(SessionClose::Completed);
            self.execution.dismiss_session(&s.id, close).await?;
        }
        let change = match state {
            PullRequestState::Merged => {
                let receipt = updated.delivery_receipt.clone().or_else(|| {
                    updated.pull_request.as_ref().map(|pr| DeliveryReceipt::PullRequest {
                        url: pr.url.clone(),
                        number: Some(pr.number),
                        branch: None,
                        summary: None,
                    })
                });
                IssueChange::Delivered(Landing::PullRequest, receipt)
            }
            PullRequestState::Closed => IssueChange::Canceled(IssueCanceled::Dismissed),
            PullRequestState::Open => unreachable!(),
        };
        let done = {
            let _work = self.work.lock().await;
            self.change_async(&updated.id, change).await?
        };
        drop(issue_guard);
        self.refresh_queue_unlocked().await;
        Ok(Some(done))
    }

    /// Accepted: closes the issue with its polymorphic [`DeliveryReceipt`] (caller holds
    /// `issue_lock` for `issue.id` and refreshes queue afterwards).
    fn complete_for_issue_async<'a>(
        &'a self,
        issue: &'a Issue,
        incoming_receipt: Option<DeliveryReceipt>,
    ) -> std::pin::Pin<Box<dyn std::future::Future<Output = Result<()>> + Send + 'a>> {
        Box::pin(async move {
            if let Some(r) = &issue.refining {
                self.execution.dismiss_session(&r.session, None).await?;
            }
            let session = self.on_board(issue).await;
            if let Some(s) = &session
                && s.phase.is_working()
                && let Err(err) = self.execution.abort_turn(&s.id).await
            {
                tracing::warn!(issue_id = %issue.id, session_id = %s.id, error = %err, "issue.board failed to abort active turn before completing issue");
            }
            let receipt = incoming_receipt.or_else(|| issue.delivery_receipt.clone());
            if !issue.was_sent() && receipt.is_none() {
                return self.finish_delivery(issue, Landing::None, None).await;
            }
            let has_pr_receipt = matches!(receipt, Some(DeliveryReceipt::PullRequest { .. }));
            if issue.was_sent() && issue.deliver == Deliverable::PullRequest && issue.pull_request.is_none() && !has_pr_receipt {
                return Err(BoardError::Other(vibevalley_i18n::t("server.issue.deliveryNeedsPr", &[])));
            }
            let pr_merged = issue.pull_request.as_ref().is_some_and(|pr| pr.state == PullRequestState::Merged);
            let landing = match receipt.as_ref() {
                Some(DeliveryReceipt::PullRequest { .. }) => {
                    if pr_merged {
                        Landing::PullRequest
                    } else {
                        Landing::Submitted
                    }
                }
                Some(DeliveryReceipt::Commit { .. }) => Landing::Merged,
                Some(DeliveryReceipt::Note { .. } | DeliveryReceipt::Answer { .. }) => Landing::None,
                None => {
                    if pr_merged {
                        Landing::PullRequest
                    } else if issue.deliver == Deliverable::PullRequest {
                        Landing::Submitted
                    } else if issue.deliver == Deliverable::Branch {
                        Landing::Kept
                    } else {
                        Landing::None
                    }
                }
            };
            self.finish_delivery(issue, landing, receipt).await
        })
    }

    async fn finish_delivery(&self, issue: &Issue, landing: Landing, receipt: Option<DeliveryReceipt>) -> Result<()> {
        if let Some(s) = self.on_board(issue).await {
            self.execution.dismiss_session(&s.id, Some(SessionClose::Completed)).await?;
        }
        let _work = self.work.lock().await;
        self.change_async(&issue.id, IssueChange::Delivered(landing, receipt)).await?;
        Ok(())
    }

    fn close_issue_for_locked_parent_async<'a>(&'a self, issue: &'a Issue, why: IssueCanceled) -> vibevalley_agent::durable::BoxFuture<'a, Result<()>> {
        Box::pin(async move {
            let children: Vec<Issue> = self
                .issues()
                .await?
                .into_iter()
                .filter(|t| t.parent.as_ref() == Some(&issue.id) && !t.status.is_closed())
                .collect();
            for child in children {
                let _child_guard = self.issue_lock(&child.id).await;
                self.close_issue_for_locked_parent_async(&child, why).await?;
            }
            if let Some(r) = &issue.refining {
                self.execution.dismiss_session(&r.session, None).await?;
            }
            if let Some(s) = self.on_board(issue).await {
                self.execution.dismiss_session(&s.id, None).await?;
            }
            let _work = self.work.lock().await;
            self.change_async(&issue.id, IssueChange::Canceled(why)).await?;
            Ok(())
        })
    }
}
