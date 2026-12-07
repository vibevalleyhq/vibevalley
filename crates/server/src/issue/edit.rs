//! What the user changes on an issue besides moving it: its fields
//! (`issue.update`), deleting it, and the verdict on what was handed back
//! (`issue.review`).

use vibevalley_core::brief::{failed_text, issue_words};
use vibevalley_core::i18n::t;
use vibevalley_protocol::{Assignment, Finding, Issue, IssueStatus, IssueUpdate, ReviewRevision};

use super::board::Board;
use super::store::{BoardError, IssueChange, Result};

const RANK_STEP: i64 = 1024;
const RANK_BOUND: i64 = 2_000_000_000;

fn refused(key: &str, params: vibevalley_core::i18n::Params) -> BoardError {
    BoardError::Other(t(key, params))
}

impl Board {
    /// The title, the priority, `deliver`, and `attachments` may change while
    /// the issue is open; the rest is what the helper was asked, so only before
    /// it is sent. An empty `agent` leaves it unassigned; `before` places it on
    /// the board before that issue ("" last).
    pub fn edit<'a>(&'a self, reference: &'a str, upd: &'a IssueUpdate) -> std::pin::Pin<Box<dyn std::future::Future<Output = Result<Issue>> + Send + 'a>> {
        Box::pin(async move {
            let _work = self.work.lock().await;
            let was = self.stored(reference).await?;
            let while_open = upd.description.is_none()
                && upd.repo.is_none()
                && upd.agent.is_none()
                && upd.machine_id.is_none()
                && upd.acceptance.is_none()
                && upd.before.is_none();
            if while_open {
                if was.status.is_closed() {
                    return Err(refused("server.issue.closed", &[]));
                }
            } else if was.executions().next().is_some() {
                return Err(refused("server.issue.started", &[]));
            } else if upd.attachments.is_some() && was.status.is_closed() {
                return Err(refused("server.issue.closed", &[]));
            }
            let (title, description) = issue_words(
                upd.title.as_deref().unwrap_or(&was.title),
                upd.description.as_deref().unwrap_or(&was.description),
            )
            .ok_or_else(|| refused("server.issue.noTitle", &[]))?;
            let repo = match upd.repo.as_deref().map(str::trim) {
                None => was.repo.clone(),
                Some("") => None,
                Some(hint) => {
                    let norm = self.normalize_repo_hint(hint).await;
                    (!norm.is_empty()).then_some(norm)
                }
            };
            if let Some(agent) = upd.agent.as_deref().map(str::trim).filter(|a| !a.is_empty()) {
                self.execution.check_agent(agent)?;
            }
            let at = self.ctx.now();
            let mut issue = was.clone();
            issue.title = title;
            issue.description = description;
            issue.repo = repo;
            if let Some(p) = upd.priority {
                issue.priority = p;
            }
            if let Some(d) = upd.deliver {
                issue.deliver = d;
            }
            if let Some(receipt) = upd.delivery_receipt.clone() {
                issue.delivery_receipt = Some(receipt);
            }
            if let Some(agent) = upd.agent.as_deref().map(str::trim) {
                assign(&mut issue, agent, at);
            }
            if let Some(machine) = upd.machine_id.as_deref().map(str::trim) {
                issue.machine_id = (!machine.is_empty()).then(|| machine.to_string());
            }
            if let Some(ids) = &upd.attachments {
                issue.attachments = self.resolve_attachments(ids).await?;
            }
            let touch_dag = upd.parent.is_some() || upd.blocked_by.is_some();
            let touch_relations = upd.relations.is_some();
            let all_issues = if touch_dag || touch_relations { Some(self.issues().await?) } else { None };
            if let Some(raw_parent) = upd.parent.as_deref().map(str::trim) {
                if raw_parent.is_empty() {
                    issue.parent = None;
                } else {
                    let all_issues = all_issues.as_deref().expect("loaded above");
                    let target = super::types::find_issue(all_issues, raw_parent).ok_or_else(|| BoardError::NoIssue(raw_parent.to_string()))?;
                    if target.id == was.id {
                        return Err(BoardError::Other("an issue cannot be its own parent".into()));
                    }
                    let mut cursor = Some(target.id.as_str());
                    let mut visited = std::collections::HashSet::new();
                    while let Some(curr) = cursor {
                        if curr == was.id {
                            return Err(BoardError::Other("cannot set a descendant issue as parent (cycle)".into()));
                        }
                        if !visited.insert(curr) {
                            break;
                        }
                        cursor = all_issues.iter().find(|i| i.id == curr).and_then(|i| i.parent.as_deref());
                    }
                    issue.parent = Some(target.id.clone());
                }
            }
            if let Some(raw_blockers) = &upd.blocked_by {
                let all_issues = all_issues.as_deref().expect("loaded above");
                issue.blocked_by = super::board::resolve_blocked_by(all_issues, Some(&was.id), raw_blockers)?;
            }
            let resolved_relations = if let Some(raw_relations) = &upd.relations {
                let all_issues = all_issues.as_deref().expect("loaded above");
                let resolved = super::board::resolve_relations(all_issues, Some(&was.id), raw_relations)?;
                issue.relations = resolved.clone();
                Some(resolved)
            } else {
                None
            };
            if touch_dag && let Some(all_issues) = &all_issues {
                let graph: Vec<(String, Option<String>, Vec<String>)> = all_issues
                    .iter()
                    .map(|t| {
                        if t.id == was.id {
                            (t.id.clone(), issue.parent.clone(), issue.blocked_by.clone())
                        } else {
                            (t.id.clone(), t.parent.clone(), t.blocked_by.clone())
                        }
                    })
                    .collect();
                let problems = vibevalley_core::dependency_problems(&graph);
                if !problems.is_empty() {
                    return Err(BoardError::Other(format!("the dependencies do not form a DAG: {problems:?}")));
                }
            }
            if let Some(tags) = &upd.tags {
                issue.tags = super::board::clean_tags(tags);
            }
            if let Some(start_at) = upd.start_at {
                issue.start_at = super::board::normalize_timestamp(Some(start_at));
            }
            if let Some(due_at) = upd.due_at {
                issue.due_at = super::board::normalize_timestamp(Some(due_at));
            }
            if let Some(owner) = upd.owner.clone() {
                issue.owner = super::board::normalize_owner_with_port(self.execution.as_ref(), Some(owner));
            }
            let updated_id = was.id.clone();
            let updated_desc = issue.description.clone();
            let next_repo = issue.repo.clone();
            let update_repo = upd.repo.is_some();
            let mut edited = vec![issue];
            if let Some(before) = &upd.before {
                for placed in self.placed(&was.id, before).await? {
                    if let Some(earlier) = edited.iter_mut().find(|m| m.id == placed.id) {
                        earlier.rank = placed.rank;
                    } else {
                        edited.push(placed);
                    }
                }
            }
            if upd.description.is_some() || upd.title.is_some() {
                let body_md = if upd.description.is_some() || updated_desc != was.description {
                    updated_desc.clone()
                } else {
                    self.read_body_note_markdown(&edited[0]).await
                };
                if let Err(err) = self
                    .write_body_note_markdown(&was.body_note_id, &edited[0].title, &body_md, was.acceptance_note_id.as_deref(), at)
                    .await
                {
                    tracing::warn!(issue_id = %updated_id, error = %err, "issue.edit failed to write body note");
                }
            }
            self.state.put_issues(&edited).await?;
            let new_assignee = if edited[0].assigned_agent() != was.assigned_agent() {
                edited[0]
                    .assigned_agent()
                    .filter(|a| !a.trim().is_empty())
                    .map(|id| vibevalley_protocol::ActorRef::Agent { id: id.to_string() })
            } else if edited[0].owner != was.owner {
                edited[0].owner.clone()
            } else {
                None
            };
            if let Some(assignee) = new_assignee {
                let ev = crate::context::OutboxEvent::IssueAssigned(crate::context::OutboxIssueAssigned {
                    issue_id: edited[0].id.clone(),
                    issue_number: edited[0].number,
                    assignee,
                    at,
                });
                if let Err(err) = self.ctx.outbox.enqueue_event(&ev).await {
                    tracing::warn!(issue_id = %updated_id, error = %err, "issue.edit failed to enqueue IssueAssigned outbox event");
                }
            }
            self.record_issue_activities(&was, &edited[0], vibevalley_protocol::ActorRef::self_user(), at)
                .await;
            if let Some(standards) = &upd.acceptance {
                self.replace_acceptance_standards(&was, &vibevalley_core::refine::kept(standards), at).await?;
            }
            if let Some(relations) = resolved_relations {
                self.ctx.service.link.replace_issue_relations(&updated_id, &relations, "user:self", at).await?;
            }
            if update_repo {
                let link_svc = &self.ctx.service.link;
                let iid = updated_id.clone();
                self.ctx
                    .service
                    .tx()
                    .once(|tx| async move {
                        link_svc
                            .sync_primary_project_in_tx(
                                tx.conn(),
                                &vibevalley_protocol::EntityRef::Issue { id: iid },
                                next_repo.as_deref(),
                                "user:self",
                                at,
                            )
                            .await
                    })
                    .await?;
            }
            let should_refresh_queue = upd.blocked_by.is_some() && was.status == IssueStatus::Todo && was.queued_at.is_some();
            drop(_work);
            if should_refresh_queue {
                self.refresh_queue_unlocked().await;
            }
            if upd.description.is_some() {
                let links = vibevalley_note::links::extract_markdown_links(&updated_desc);
                if let Err(err) = self
                    .ctx
                    .service
                    .link
                    .replace_parsed_links(&vibevalley_protocol::EntityRef::Issue { id: updated_id.clone() }, &links, "user:self", at)
                    .await
                {
                    tracing::warn!(issue_id = %updated_id, error = %err, "issue.edit failed to sync markdown entity links");
                }
            }
            self.stored(&was.id).await
        })
    }

    /// The unsent issues reranked so `id` stands before `before` ("" or
    /// unknown: last). Only those whose rank changes.
    async fn placed(&self, id: &str, before: &str) -> Result<Vec<Issue>> {
        let mut unsent: Vec<Issue> = self.issues().await?.into_iter().filter(|i| i.executions().next().is_none()).collect();
        unsent.sort_by(vibevalley_core::issue_order);
        let Some(from) = unsent.iter().position(|i| i.id == id) else {
            return Ok(vec![]);
        };
        let moving = unsent.remove(from);
        let at = unsent.iter().position(|i| i.id == before).unwrap_or(unsent.len());
        if at == from {
            return Ok(vec![]);
        }
        let prev = at.checked_sub(1).map(|p| unsent[p].rank.unwrap_or(0));
        let next = unsent.get(at).map(|n| n.rank.unwrap_or(0));
        let single = match (prev, next) {
            (None, Some(n)) if n - RANK_STEP >= -RANK_BOUND => Some(n - RANK_STEP),
            (Some(p), None) if p + RANK_STEP <= RANK_BOUND => Some(p + RANK_STEP),
            (Some(p), Some(n)) if n - p >= 2 => Some((p + n) / 2),
            _ => None,
        };
        if let Some(rank) = single {
            return Ok(vec![Issue { rank: Some(rank), ..moving }]);
        }
        unsent.insert(at, moving);
        Ok(unsent
            .into_iter()
            .enumerate()
            .filter_map(|(i, mut issue)| {
                let target = (i as i64 + 1) * RANK_STEP;
                (issue.rank.unwrap_or(0) != target).then(|| {
                    issue.rank = Some(target);
                    issue
                })
            })
            .collect())
    }

    /// Deletes an issue never sent: a draft being written goes home.
    pub async fn remove(&self, reference: &str) -> Result<()> {
        let _work = self.work.lock().await;
        let issue = self.stored(reference).await?;
        if issue.executions().next().is_some() {
            return Err(refused("server.issue.started", &[]));
        }
        if let Some(r) = &issue.refining {
            self.execution.dismiss_session(&r.session, None).await?;
        }
        let _ = self.ctx.service.link.delete_for_entity(vibevalley_protocol::EntityKind::Issue, &issue.id).await;
        let _ = self.ctx.service.issue.delete_comments_for_issue(&issue.id).await;
        let _ = self.ctx.service.issue.delete_activities_for_issue(&issue.id).await;
        self.state.remove_issue(&issue.id).await?;
        if let Some(acceptance) = &issue.acceptance_note_id {
            self.cleanup_acceptance_note(acceptance).await;
        }
        self.cleanup_orphan_body_note(&issue.body_note_id).await;
        Ok(())
    }

    /// The verdict on what was handed back: a pass marks it reviewed (the
    /// user completes it by moving it to done); a fail records the findings
    /// and sends them to the session for another round.
    pub fn review<'a>(
        &'a self,
        reference: &'a str,
        pass: bool,
        findings: &'a [String],
        text: &'a str,
        seen: Option<&'a ReviewRevision>,
    ) -> std::pin::Pin<Box<dyn std::future::Future<Output = Result<Issue>> + Send + 'a>> {
        Box::pin(async move {
            let _work = if pass { Some(self.work.lock().await) } else { None };
            let issue = self.stored(reference).await?;
            if issue.status != IssueStatus::InReview {
                return Err(refused("server.issue.nothingToAccept", &[]));
            }
            if pass {
                return self.change(&issue.id, IssueChange::Reviewed(seen.cloned())).await;
            }
            let fresh = vibevalley_core::refine::kept(findings);
            let text = text.trim();
            if fresh.is_empty() && text.is_empty() {
                return Err(refused("server.issue.failNeedsFindings", &[]));
            }
            let at = self.ctx.now();
            let mut all = issue.findings.clone();
            for f in fresh {
                all.push(Finding {
                    id: format!("f{}", self.state.next("finding", 0).await?),
                    text: f,
                    at,
                    resolved: false,
                });
            }
            let words = failed_text(&all, text);
            self.change(&issue.id, IssueChange::Failed { findings: all }).await?;
            self.tell(&issue.id, &words).await?;
            self.stored(&issue.id).await
        })
    }
}

/// The issue's current assignment ends and `agent` (none when empty) takes
/// it on, unless it is the one it has.
pub(super) fn assign(issue: &mut Issue, agent: &str, at: i64) {
    let current = issue.assignments.iter().rposition(|a| a.ended_at.is_none());
    if current.is_some_and(|c| issue.assignments[c].agent == agent) || (current.is_none() && agent.is_empty()) {
        return;
    }
    if let Some(c) = current {
        issue.assignments[c].ended_at = Some(at);
    }
    if !agent.is_empty() {
        let n = issue.assignments.len() + 1;
        issue.assignments.push(Assignment {
            id: format!("{}-a{n}", issue.id),
            issue: issue.id.clone(),
            agent: agent.to_string(),
            assigned_at: at,
            ended_at: None,
            executions: vec![],
        });
    }
}

impl Board {
    pub fn hand_over_and_move<'a>(
        &'a self,
        reference: &'a str,
        agent: &'a str,
        words: Option<&'a str>,
        findings: &'a [String],
    ) -> std::pin::Pin<Box<dyn std::future::Future<Output = Result<vibevalley_core::Move>> + Send + 'a>> {
        Box::pin(async move {
            let _work = self.work.lock().await;
            let issue = self.stored(reference).await?;
            let agent = agent.trim();
            self.execution.check_agent(agent)?;
            let words = words.map(str::trim).filter(|w| !w.is_empty()).map(String::from);
            let mv = if matches!(issue.status, IssueStatus::Backlog | IssueStatus::Todo) {
                vibevalley_core::Move::Start
            } else {
                vibevalley_core::status_move(&issue, IssueStatus::Todo).map_err(BoardError::Refused)?
            };
            let mut send_words = match mv {
                vibevalley_core::Move::Start => words,
                vibevalley_core::Move::Round | vibevalley_core::Move::Reopen => {
                    let required = mv == vibevalley_core::Move::Reopen || issue.stage.state == vibevalley_protocol::IssueStageKind::Reviewing;
                    match words {
                        Some(w) => Some(w),
                        None if required => return Err(BoardError::WordsRequired),
                        None => Some(super::board::default_words(&issue)),
                    }
                }
                _ => {
                    return Err(refused("server.issue.handOverOnTodo", &[]));
                }
            };
            if mv == vibevalley_core::Move::Round && issue.stage.state == vibevalley_protocol::IssueStageKind::Reviewing {
                let fresh = vibevalley_core::refine::kept(findings);
                let text = send_words.as_deref().unwrap_or("");
                if fresh.is_empty() && text.is_empty() {
                    return Err(refused("server.issue.failNeedsFindings", &[]));
                }
                let at = self.ctx.now();
                let mut all = issue.findings.clone();
                for f in fresh {
                    all.push(Finding {
                        id: format!("f{}", self.state.next("finding", 0).await?),
                        text: f,
                        at,
                        resolved: false,
                    });
                }
                send_words = Some(failed_text(&all, if findings.is_empty() { text } else { "" }));
                self.change(&issue.id, IssueChange::Failed { findings: all }).await?;
            }
            if let Some(s) = self.on_board(&issue).await {
                self.execution.dismiss_session(&s.id, None).await?;
            }
            self.change(&issue.id, IssueChange::Assigned(agent.to_string())).await?;
            if issue.mandate.is_paused() {
                self.change(&issue.id, IssueChange::Resumed).await?;
            }
            let kind = if mv == vibevalley_core::Move::Start {
                self.change(&issue.id, IssueChange::Queued).await?;
                vibevalley_protocol::RunTriggerKind::Issue
            } else {
                self.change(&issue.id, IssueChange::Reopened).await?;
                vibevalley_protocol::RunTriggerKind::Comment
            };
            self.send(&issue.id, send_words, kind).await?;
            self.refresh_queue_locked().await;
            Ok(mv)
        })
    }

    /// Upgrades an issue's mandate (e.g. from `Inferred` to `Explicit` when a user explicitly starts it).
    pub async fn set_mandate(&self, id: &str, mandate: vibevalley_protocol::IssueMandate) -> Result<Issue> {
        let _work = self.work.lock().await;
        self.change(id, IssueChange::Mandate(mandate)).await
    }

    /// Why one more session cannot start on `issue` now (`noRoom`), or ""
    /// when there is room. Its own session does not count against it.
    pub async fn no_room(&self, issue: &Issue) -> String {
        let except = issue.latest_session_id().cloned().unwrap_or_default();
        let repo = issue.repo.clone().unwrap_or_default();
        let config = self.config();
        let (space_limit, per_repo) = super::board::effective_limits(config);
        let sessions = self.sessions().await.unwrap_or_default();
        let room = vibevalley_core::rules::room_left(&sessions, &repo, space_limit, per_repo, &except);
        if room.farm == 0 {
            return t("server.session.noRoom.farm", &[("max", space_limit.into())]);
        }
        if room.repo == Some(0) {
            return t(
                "server.session.noRoom.repo",
                &[("repo", repo.into()), ("on", room.in_repo.into()), ("max", per_repo.into())],
            );
        }
        String::new()
    }
}
