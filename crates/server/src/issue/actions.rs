//! Workflow actions, previews, and endpoint handlers on [`Board`].

use std::path::PathBuf;

use v_core::core::OptionStrExt;
use v_core::core::time::Clock;
use vibevalley_core::Move;
use vibevalley_core::brief::{findings_of, milestones_of, resume_words};
use vibevalley_core::i18n::t;
use vibevalley_core::rules::short_title;
use vibevalley_protocol::{
    ActWords, ActorKind, ApiError, AppliedIssue, BacklogTriageConfirmInput, BacklogTriageDismissInput, BacklogTriageSuggestInput, BacklogTriageSuggestion,
    BizCode, Caller, Changes, Channel, DeliveryReceipt, Issue, IssueAction, IssueDigestGetInput, IssueFilter, IssueHistory, IssueRefineInput, IssueRequest,
    IssueReviewInput, IssueSplitInput, IssueStageKind, IssueStatus, IssueStatusUpdateInput, IssueTimeline, IssueUpdate, IssueUpdateInput, MorningDigest, Next,
    Preview, RepoHealth, Run, Session, StuckReason,
};

use super::board::{Board, NewIssue};
use super::edit;
use super::family::ChildDraft;
use super::store::BoardError;
use crate::context::error::{ApiResultExt, LookIn, internal, refused, refused_t};

fn look_in_issues() -> Next {
    Next {
        say: t("server.lookIn.issue", &[]),
        run: Some(vec!["issue".into(), "list".into()]),
    }
}

/// Maps a [`BoardError`] into an endpoint refusal.
impl From<BoardError> for ApiError {
    fn from(e: BoardError) -> Self {
        api(e)
    }
}

impl v_core::core::fault::Reportable for BoardError {
    fn error_class(&self) -> v_core::core::fault::ErrorClass {
        use v_core::core::fault::ErrorClass;
        match self {
            Self::NoIssue(_) => ErrorClass::NotFound,
            Self::Refused(_) | Self::WordsRequired | Self::NoRoom(_) | Self::Other(_) => ErrorClass::Conflict,
            Self::Busy(_) => ErrorClass::Unavailable,
            Self::Store(err) => err.error_class(),
            Self::Durable(_) | Self::Agent(_) => ErrorClass::Internal,
            Self::Api(api) => ErrorClass::from_http_status(api.biz_code.meta().status),
        }
    }
}

pub(super) fn api(e: BoardError) -> ApiError {
    match e {
        BoardError::NoIssue(r) => ApiError::new(BizCode::IssueNotFound, t("server.issue.issueRef", &[("ref", r.into())])).with_next(vec![look_in_issues()]),
        BoardError::Refused(r) => refused(BizCode::IssueRefused, r.text()),
        BoardError::WordsRequired => refused_t(BizCode::IssueRefused, "server.issue.roundNeedsWords", &[]),
        BoardError::Store(e) => internal(e),
        BoardError::Durable(e) => internal(e),
        BoardError::Agent(e) => internal(e),
        BoardError::NoRoom(msg) => refused(BizCode::IssueRefused, format!("no room: {msg}")),
        BoardError::Busy(path) => refused(
            BizCode::ServiceUnavailable,
            format!("another VibeValley process holds the board ({})", path.display()),
        ),
        BoardError::Other(msg) => refused(BizCode::IssueRefused, msg),
        BoardError::Api(e) => e,
    }
}

/// `nextSteps`: what the user can do with the issue, as words and commands.
pub fn next_steps(item: &Issue) -> Vec<Next> {
    let n = item.number.to_string();
    let session = item.latest_session_id().map(String::as_str);
    let mut out: Vec<Next> = item
        .stage
        .acts
        .iter()
        .filter_map(|a| {
            let label = t(&format!("shared.act.{}", a.act().as_str()), &[]);
            let (run, words) = vibevalley_core::rules::act_command(item, a, session)?;
            if words == ActWords::Required {
                let tail = if matches!(a, IssueAction::Move { .. }) {
                    vec!["--comment", "…"]
                } else {
                    vec!["…"]
                };
                let command = run.iter().map(String::as_str).chain(tail).collect::<Vec<_>>().join(" ");
                return Some(Next {
                    say: t("server.issue.move.withWords", &[("say", label.into()), ("command", command.into())]),
                    run: None,
                });
            }
            Some(Next { say: label, run: Some(run) })
        })
        .collect();
    let pressed: Vec<IssueStatus> = item
        .stage
        .acts
        .iter()
        .filter_map(|a| match a {
            IssueAction::Move { status, .. } => Some(*status),
            _ => None,
        })
        .collect();
    for vibevalley_protocol::IssueMoveOption { to, does } in vibevalley_core::status_moves(item).into_iter().filter(|m| !pressed.contains(&m.to)) {
        let say = t(
            "server.issue.move.moveTo",
            &[("status", t(&format!("shared.status.{}", to.as_str()), &[]).into())],
        );
        let run = vec!["issue".to_string(), "status".into(), n.clone(), to.as_str().into()];
        out.push(if does == Move::Round {
            let command = run.iter().map(String::as_str).chain(["--comment", "…"]).collect::<Vec<_>>().join(" ");
            Next {
                say: t("server.issue.move.roundWithText", &[("say", say.into()), ("command", command.into())]),
                run: None,
            }
        } else {
            Next { say, run: Some(run) }
        });
    }
    out
}

/// A move settled before anything changes (`settledMove`).
struct Settled {
    mv: Move,
    to: IssueStatus,
    said: String,
}

fn settle(item: &Issue, to: IssueStatus, text: &str, receipt: Option<&DeliveryReceipt>) -> Result<Settled, ApiError> {
    let mv = vibevalley_core::status_move(item, to).map_err(|r| ApiError::new(BizCode::IssueRefused, r.text()).with_next(next_steps(item)))?;
    let said = text.trim().to_string();
    if mv == Move::Round && said.is_empty() && item.stage.state != IssueStageKind::Stuck {
        return Err(refused_t(BizCode::IssueRefused, "server.issue.roundNeedsWords", &[]));
    }
    if mv == Move::Round && said.is_empty() && item.stage.stuck == Some(StuckReason::Quiet) {
        return Err(refused_t(BizCode::IssueRefused, "server.issue.roundNeedsWords", &[]));
    }
    let has_pr_receipt = matches!(receipt.or(item.delivery_receipt.as_ref()), Some(DeliveryReceipt::PullRequest { .. }));
    if mv == Move::Complete
        && item.was_sent()
        && item.deliver == vibevalley_protocol::Deliverable::PullRequest
        && item.pull_request.is_none()
        && !has_pr_receipt
    {
        return Err(refused_t(BizCode::IssueRefused, "server.issue.deliveryNeedsPr", &[]));
    }
    Ok(Settled { mv, to, said })
}

async fn helper_name(board: &Board, item: &Issue) -> String {
    match item.latest_session_id() {
        Some(s) => board.session(s).await.map(|s| s.name).unwrap_or_else(|| t("server.issue.helper", &[])),
        None => t("server.issue.helper", &[]),
    }
}

/// `movesWords`: a settled move in words, one step a line.
async fn moves_words(board: &Board, item: &Issue, s: &Settled) -> Result<Vec<String>, ApiError> {
    let execution = board.execution();
    let name = match s.mv {
        // `readyOf`: what starting it would refuse, its preview refuses.
        Move::Start => {
            let assigned = item.assigned_agent();
            let id = assigned.trimmed_non_empty();
            let pick = || {
                vec![
                    LookIn::Agent.next(),
                    Next {
                        say: t("server.issue.pickHint", &[("n", item.number.into())]),
                        run: None,
                    },
                ]
            };
            if let Some(id) = id {
                if let Some(profile) = execution.profile_info(id) {
                    if profile.is_external {
                        let track = Settled {
                            mv: Move::Track,
                            to: s.to,
                            said: s.said.clone(),
                        };
                        return Ok(move_lines(board, item, &track, None).await);
                    }
                    Some(profile.name)
                } else {
                    // Driver without profile registry (e.g. standalone RuntimeDriver) checks via `check_agent`.
                    execution
                        .check_agent(id)
                        .map_err(|_| refused_t(BizCode::IssueRefused, "server.issue.profileGone", &[("id", id.into())]).with_next(pick()))?;
                    None
                }
            } else {
                // Standalone RuntimeDriver allows empty assignee preview only when it accepts; otherwise refuse.
                return Err(refused_t(BizCode::IssueRefused, "server.issue.noAssignee", &[]).with_next(pick()));
            }
        }
        _ => None,
    };
    Ok(move_lines(board, item, s, name).await)
}

async fn move_lines(board: &Board, item: &Issue, s: &Settled, name: Option<String>) -> Vec<String> {
    let n = format!("#{}", item.number);
    let helper = helper_name(board, item).await;
    let agent = || name.clone().unwrap_or_else(|| item.assigned_agent().unwrap_or("claude").to_string());
    match s.mv {
        Move::Start => {
            let full = board.no_room(item).await;
            if !full.is_empty() {
                return vec![
                    t("server.issue.does.sendTo", &[("n", n.into()), ("agent", agent().into())]),
                    t("server.issue.does.noRoom", &[("full", full.into())]),
                ];
            }
            vec![match &item.repo {
                Some(repo) => t(
                    "server.issue.does.startIn",
                    &[("n", n.into()), ("agent", agent().into()), ("repo", repo.clone().into())],
                ),
                None => t("server.issue.does.start", &[("n", n.into()), ("agent", agent().into())]),
            }]
        }
        Move::Unqueue => vec![t("server.issue.does.unqueue", &[("n", n.into())])],
        Move::Round => {
            if s.said.is_empty() {
                let key = match item.stage.stuck {
                    Some(StuckReason::Conflict) => "server.issue.does.resolve",
                    Some(StuckReason::Interrupted) => "server.issue.does.resume",
                    _ => "server.issue.does.cure",
                };
                return vec![t(key, &[("helper", helper.into()), ("words", resume_words().into())])];
            }
            if item.stage.state == IssueStageKind::Reviewing {
                return vec![t(
                    "server.issue.does.reject",
                    &[
                        ("n", item.number.into()),
                        ("findings", findings_of(&s.said).len().into()),
                        ("helper", helper.into()),
                    ],
                )];
            }
            vec![t("server.issue.does.round", &[("helper", helper.into()), ("said", s.said.clone().into())])]
        }
        Move::Reopen => {
            let mut out = vec![t("server.issue.does.reopen", &[("n", n.into())])];
            if !s.said.is_empty() {
                out.push(t("server.issue.does.thisTime", &[("said", s.said.clone().into())]));
            }
            out
        }
        Move::Revive => vec![t("server.issue.does.revive", &[("n", n.into())])],
        Move::Track => vec![t(
            "server.issue.move.moveTo",
            &[("status", t(&format!("shared.status.{}", s.to.as_str()), &[]).into())],
        )],
        Move::Complete => {
            if !item.was_sent() && board.on_board(item).await.is_none() {
                return vec![t("server.issue.does.completeNone", &[("n", n.into())])];
            }
            vec![
                t("server.issue.does.completeNone", &[("n", n.into())]),
                t("server.issue.does.helperLeaves", &[("helper", helper.into())]),
            ]
        }
        Move::Cancel => vec![
            t("server.issue.does.cancel", &[("n", n.into())]),
            t("server.issue.does.cancelLeaves", &[("helper", helper.into())]),
        ],
        Move::Drop => {
            let mut out = vec![t("server.issue.does.drop", &[("n", n.into())])];
            if let Some(r) = &item.refining {
                out.push(t("server.issue.does.drafterLeaves", &[("name", r.name.clone().into())]));
            }
            out
        }
    }
}

fn resolve_agent(board: &Board, agent: &str) -> String {
    let agent = agent.trim();
    if agent.is_empty() {
        return String::new();
    }
    board.execution().resolve_agent_key(agent)
}

fn edit_rewords(edit: &IssueUpdate) -> bool {
    edit.title.is_some()
        || edit.description.is_some()
        || edit.repo.is_some()
        || edit.agent.is_some()
        || edit.machine_id.is_some()
        || edit.priority.is_some()
        || edit.acceptance.is_some()
        || edit.before.is_some()
}

/// `withEdit`: the issue as a move would see it once the edit is saved.
fn apply_preview_edit(item: &mut Issue, edit: &IssueUpdate) {
    if let Some(v) = &edit.title {
        item.title = v.clone();
    }
    if let Some(v) = &edit.description {
        item.description = v.clone();
    }
    if let Some(v) = &edit.repo {
        item.repo = Some(v.clone()).filter(|r| !r.is_empty());
    }
    if let Some(v) = &edit.machine_id {
        let trimmed = v.trim();
        item.machine_id = (!trimmed.is_empty()).then(|| trimmed.to_string());
    }
    if let Some(v) = edit.priority {
        item.priority = v;
    }
    if let Some(v) = edit.deliver {
        item.deliver = v;
    }
    if let Some(v) = edit.delivery_receipt.clone() {
        item.delivery_receipt = Some(v);
    }
    if let Some(ids) = &edit.attachments {
        item.attachments = ids
            .iter()
            .map(|id| {
                item.attachments
                    .iter()
                    .find(|a| &a.id == id)
                    .cloned()
                    .unwrap_or_else(|| vibevalley_protocol::Attachment {
                        id: id.clone(),
                        name: id.clone(),
                        r#type: String::new(),
                        size: 0,
                        width: None,
                        height: None,
                    })
            })
            .collect();
    }
    if let Some(p) = &edit.parent {
        let trimmed = p.trim();
        item.parent = (!trimmed.is_empty()).then(|| trimmed.to_string());
    }
    if let Some(blocked_by) = &edit.blocked_by {
        item.blocked_by = blocked_by.iter().map(|b| b.trim().to_string()).filter(|b| !b.is_empty()).collect();
    }
    if let Some(relations) = &edit.relations {
        item.relations = relations.clone();
    }
    if let Some(tags) = &edit.tags {
        item.tags = super::board::clean_tags(tags);
    }
    if let Some(start_at) = edit.start_at {
        item.start_at = super::board::normalize_timestamp(Some(start_at));
    }
    if let Some(due_at) = edit.due_at {
        item.due_at = super::board::normalize_timestamp(Some(due_at));
    }
    if let Some(owner) = edit.owner.clone() {
        item.owner = super::board::normalize_owner(Some(owner));
    }
}

impl Board {
    /// Lists issues filtered and sorted using `self.ctx().clock`.
    pub async fn list(&self, filter: &IssueFilter) -> Result<Vec<Issue>, ApiError> {
        self.issue_list_endpoint(filter, self.ctx().clock.as_ref()).await
    }

    /// Looks up an issue by id, number, or `#number`, returning `IssueNotFound` on miss.
    pub async fn get(&self, reference: &str) -> Result<Issue, ApiError> {
        self.issue(reference).await?.ok_or_else(|| api(BoardError::NoIssue(reference.to_string())))
    }

    /// Returns the diff for `reference`, optionally computing changes since `since_tree`.
    pub async fn diff(&self, reference: &str, since_tree: Option<&str>) -> Result<Changes, ApiError> {
        let item = self.get(reference).await?;
        self.changes_of(&item, since_tree).await
    }

    /// Creates an issue from an [`IssueRequest`] (used by tools and `issue.create`).
    pub async fn create_from_request(&self, req: &IssueRequest) -> Result<Issue, ApiError> {
        self.create_from_request_with_mandate(req, None).await
    }

    /// Creates an issue from an [`IssueRequest`] with an explicit/inferred caller mandate.
    pub async fn create_from_request_with_mandate(&self, req: &IssueRequest, mandate: Option<vibevalley_protocol::IssueMandate>) -> Result<Issue, ApiError> {
        let raw_agent = req.agent.as_deref().unwrap_or("");
        let agent = resolve_agent(self, raw_agent);
        let on_duty = self.execution().profile_info(&agent).is_some_and(|p| p.is_orchestrator);
        let new = NewIssue {
            title: req.title.clone(),
            description: req.description.clone().unwrap_or_default(),
            acceptance: req.acceptance.clone().unwrap_or_default(),
            acceptance_preset: req.acceptance_preset.unwrap_or_default(),
            repo: req.repo.trimmed_non_empty().map(PathBuf::from),
            agent,
            machine_id: req.machine_id.clone(),
            // An issue for the orchestrator asks for an answer; any other a change.
            deliver: req.deliver.unwrap_or(if on_duty {
                vibevalley_protocol::Deliverable::Answer
            } else {
                vibevalley_protocol::Deliverable::Change
            }),
            priority: req.priority.unwrap_or_default(),
            parent: req.parent.clone(),
            blocked_by: req.blocked_by.clone().unwrap_or_default(),
            constraints: req.constraints.clone(),
            cron: None,
            auto_submit_pr: req.auto_submit_pr == Some(true),
            mandate,
            attachments: req.attachments.clone().unwrap_or_default(),
            tags: req.tags.clone().unwrap_or_default(),
            start_at: req.start_at,
            due_at: req.due_at,
            owner: req.owner.clone(),
            relations: req.relations.clone().unwrap_or_default(),
            body_note_id: req.body_note_id.clone(),
        };
        Ok(self.create(new).await?)
    }

    /// Updates an issue from an [`IssueUpdateInput`] (used by tools and `issue.update`).
    pub async fn update_from_input(&self, input: IssueUpdateInput) -> Result<Issue, ApiError> {
        let upd = IssueUpdate {
            title: input.title,
            description: input.description,
            repo: input.repo,
            agent: input.agent.map(|a| resolve_agent(self, &a)),
            machine_id: input.machine_id,
            priority: input.priority,
            acceptance: input.acceptance,
            deliver: input.deliver,
            delivery_receipt: input.delivery_receipt,
            before: input.before,
            attachments: input.attachments,
            parent: input.parent,
            blocked_by: input.blocked_by,
            tags: input.tags,
            start_at: input.start_at,
            due_at: input.due_at,
            owner: input.owner,
            relations: input.relations,
        };
        let id = self.get(&input.id).await?.id;
        Ok(self.edit(&id, &upd).await?)
    }

    /// Moves an issue according to [`IssueStatusUpdateInput`] (used by tools and `issue.status.update`).
    pub fn status_from_input<'a>(
        &'a self,
        input: &'a IssueStatusUpdateInput,
    ) -> std::pin::Pin<Box<dyn std::future::Future<Output = Result<Issue, ApiError>> + Send + 'a>> {
        Box::pin(async move {
            let mut item = self.get(&input.id).await?;
            Self::verify_approval(&item, input.status, input.revision.as_ref())?;
            if let Some(mut edit) = input.edit.clone() {
                edit.agent = edit.agent.map(|a| resolve_agent(self, &a));
                item = self.edit(&item.id, &edit).await?;
            }
            if let Some(raw_agent) = &input.agent {
                let agent = resolve_agent(self, raw_agent);
                if !agent.is_empty() && item.assigned_agent() != Some(agent.as_str()) {
                    if input.status != IssueStatus::Todo {
                        return Err(refused_t(BizCode::IssueRefused, "server.issue.handOverOnTodo", &[]));
                    }
                    if item.was_sent() {
                        let raw_text = input.text.as_deref().unwrap_or("");
                        let said = if item.status == IssueStatus::Todo {
                            raw_text.trim().to_string()
                        } else {
                            settle(&item, input.status, raw_text, input.delivery_receipt.as_ref())?.said
                        };
                        let words = (!said.is_empty()).then_some(said.as_str());
                        let findings = if item.stage.state == IssueStageKind::Reviewing && !said.is_empty() {
                            findings_of(&said)
                        } else {
                            vec![]
                        };
                        self.hand_over_and_move(&item.id, &agent, words, &findings).await?;
                        return self.get(&item.id).await;
                    }
                    let edit = IssueUpdate {
                        agent: Some(agent),
                        ..Default::default()
                    };
                    item = self.edit(&item.id, &edit).await?;
                }
            }
            let settled = settle(&item, input.status, input.text.as_deref().unwrap_or(""), input.delivery_receipt.as_ref())?;
            if input.status == IssueStatus::Todo && item.mandate.strength == vibevalley_protocol::MandateStrength::Inferred {
                let mut upgraded = vibevalley_protocol::IssueMandate::explicit("user", item.mandate.auto_submit_pr);
                upgraded.max_bot_review_rounds = item.mandate.max_bot_review_rounds;
                self.set_mandate(&item.id, upgraded).await?;
            }
            let words = (!settled.said.is_empty()).then_some(settled.said.as_str());
            if settled.mv == Move::Round && words.is_some() && item.stage.state == IssueStageKind::Reviewing {
                self.review(&item.id, false, &findings_of(&settled.said), "", None).await?;
            } else {
                self.move_with_receipt(&item.id, input.status, words, input.revision.as_ref(), input.delivery_receipt.clone())
                    .await?;
            }
            self.get(&item.id).await
        })
    }

    /// `issue.review`: records the verdict on what was handed back.
    pub async fn review_from_input(&self, input: IssueReviewInput) -> Result<Issue, ApiError> {
        let item = self.get(&input.id).await?;
        if item.status != IssueStatus::InReview {
            return Err(refused_t(BizCode::IssueRefused, "server.issue.nothingToAccept", &[]).with_next(next_steps(&item)));
        }
        Ok(self
            .review(
                &item.id,
                input.pass,
                &input.findings.unwrap_or_default(),
                input.text.as_deref().unwrap_or(""),
                input.revision.as_ref(),
            )
            .await?)
    }

    /// `issue.comment.create`: sends words to the issue's helper directly without channel routing.
    pub async fn comment(&self, id: &str, text: &str) -> Result<(), ApiError> {
        let item = self.get(id).await?;
        if item.status.is_closed() {
            return Err(refused_t(BizCode::IssueRefused, "server.issue.closedReopen", &[]));
        }
        Ok(self.tell(&item.id, text).await?)
    }

    /// `issue.refine`: starts a drafting session for an issue in backlog with optional pre-loaded discussion text.
    pub async fn refine_with_discussion(&self, input: &IssueRefineInput, discussion: &str) -> Result<Issue, ApiError> {
        let mut item = self.get(&input.id).await?;
        if let Some(edit) = &input.edit {
            item = self.edit(&item.id, edit).await?;
        }
        if item.status != IssueStatus::Backlog {
            return Err(refused_t(BizCode::IssueRefused, "server.issue.refinement.onlyBacklog", &[]).with_next(next_steps(&item)));
        }
        if let Some(r) = &item.refining {
            return Err(refused_t(
                BizCode::IssueRefused,
                "server.issue.refinement.drafting",
                &[("name", r.name.clone().into())],
            ));
        }
        let said = input.text.as_deref().unwrap_or("").trim().to_string();
        self.refine_with(&item.id, &said, discussion).await?;
        self.get(&item.id).await
    }

    /// `issue.refine`: starts a drafting session for an issue in backlog without channel discussion.
    pub async fn refine(&self, input: &IssueRefineInput) -> Result<Issue, ApiError> {
        self.refine_with_discussion(input, "").await
    }

    pub(crate) async fn changes_of(&self, item: &Issue, _since_tree: Option<&str>) -> Result<Changes, ApiError> {
        let dir = if let Some(s) = self.on_board(item).await
            && let Some(cwd) = s.cwd.as_deref().filter(|c| !c.is_empty())
        {
            PathBuf::from(cwd)
        } else {
            self.resolve_issue_cwd(item, true)
                .await
                .ok_or_else(|| refused_t(BizCode::IssueRefused, "server.issue.notStarted", &[]))?
        };
        let repo_label = item.repo.clone().unwrap_or_else(|| dir.to_string_lossy().into_owned());
        let Some(repos) = self.repos() else {
            return Err(refused_t(BizCode::IssueRefused, "server.issue.notStarted", &[]));
        };
        repos.diff_dir(&repo_label, &dir).await
    }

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
