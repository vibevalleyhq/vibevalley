//! Workflow actions, previews, and endpoint handlers on [`Board`].

use std::path::PathBuf;

use v_core::core::OptionStrExt;
use vibevalley_core::Move;
use vibevalley_core::brief::{findings_of, resume_words};
use vibevalley_core::i18n::t;
use vibevalley_protocol::{
    ActWords, ApiError, BizCode, Changes, DeliveryReceipt, Issue, IssueAction, IssueFilter, IssueRefineInput, IssueRequest, IssueReviewInput, IssueStageKind,
    IssueStatus, IssueStatusUpdateInput, IssueUpdate, IssueUpdateInput, Next, StuckReason,
};

use super::board::{Board, NewIssue};
use super::store::BoardError;
use crate::context::error::{LookIn, internal, refused, refused_t};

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
pub(super) struct Settled {
    pub(super) mv: Move,
    pub(super) to: IssueStatus,
    pub(super) said: String,
}

pub(super) fn settle(item: &Issue, to: IssueStatus, text: &str, receipt: Option<&DeliveryReceipt>) -> Result<Settled, ApiError> {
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
pub(super) async fn moves_words(board: &Board, item: &Issue, s: &Settled) -> Result<Vec<String>, ApiError> {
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

pub(super) async fn move_lines(board: &Board, item: &Issue, s: &Settled, name: Option<String>) -> Vec<String> {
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

pub(super) fn resolve_agent(board: &Board, agent: &str) -> String {
    let agent = agent.trim();
    if agent.is_empty() {
        return String::new();
    }
    board.execution().resolve_agent_key(agent)
}

pub(super) fn edit_rewords(edit: &IssueUpdate) -> bool {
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
pub(super) fn apply_preview_edit(item: &mut Issue, edit: &IssueUpdate) {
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
}
