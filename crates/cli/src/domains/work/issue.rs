//! `issue list|show|watch|create|edit|status|comment|review|diff|timeline|delete`.

use std::collections::HashMap;
use std::time::Duration;

use clap::{ArgGroup, Subcommand};
use vibevalley_kit::core::{RetryPolicy, sleep_cancelable};
use vibevalley_kit::sync::CancellationToken;
use vibevalley_note::acceptance::{AcceptanceRow, acceptance_rows};
use vibevalley_note::base::BaseDocument;
use vibevalley_protocol::{
    AcceptancePreset, ActWords, ActorRef, AppliedIssue, BacklogTriageConfirmInput, BacklogTriageDismissInput, BaseSheet, BaseViewRequest, BoardSlice, Changes,
    DeliveryReceipt, EvidenceSide, Issue, IssueAction, IssueComment, IssueCommentCreateInput, IssueCommentDeleteInput, IssueCommentListInput, IssueDeleteInput,
    IssueDiffGetInput, IssueDigestGetInput, IssueEvidenceInput, IssueFilter, IssueGetInput, IssueRelation, IssueRelationKind, IssueRequest, IssueReviewInput,
    IssueStageKind, IssueStatus, IssueStatusUpdateInput, IssueTimelineGetInput, IssueUpdateInput, IssueWatch, JsNumber, MorningDigest, Priority,
    ReviewRevision, ops,
};

use super::repo::health_status_str;
use crate::client::{Client, Done, Failure, decode_failure, exit};
use crate::output::{call_op, issue_ref, line, list_op, list_op_empty, minute_of, mutate_msg, mutate_op, out, read_text_input, subcommand_group, url_segment};

subcommand_group!(IssueCmd => IssueActionCmd);

#[derive(Debug, Subcommand)]
pub enum IssueActionCmd {
    /// List issues with optional filters
    #[command(after_help = "Examples:\n  vibevalley issue list\n  vibevalley issue list --wants-user\n  vibevalley issue list --status in_review --json")]
    List {
        /// Filter by status
        #[arg(long, value_enum)]
        status: Option<IssueStatus>,
        /// Filter by repository name
        #[arg(long)]
        repo: Option<String>,
        /// Filter by title/description substring
        #[arg(long)]
        text: Option<String>,
        /// Only show issues waiting on user action
        #[arg(long)]
        wants_user: bool,
        /// Include closed (done/canceled) issues
        #[arg(long)]
        closed: bool,
        /// Maximum number of issues to print
        #[arg(long, default_value_t = 20)]
        limit: i64,
    },
    /// Show an issue's details, acceptance table, questions, and next actions
    #[command(after_help = "Examples:\n  vibevalley issue show 12\n  vibevalley issue show 12 --watch --timeout 600")]
    Show {
        /// Issue number or id (e.g. 12 or #12)
        issue: String,
        /// Wait until the issue needs user action or settles before printing
        #[arg(long)]
        watch: bool,
        /// Maximum seconds to wait with --watch
        #[arg(long)]
        timeout: Option<i64>,
    },
    /// Stream live issue state and worker trajectory events (use --json for JSONL)
    #[command(after_help = "Examples:\n  vibevalley issue watch 12\n  vibevalley issue watch 12 --json --follow")]
    Watch {
        /// Issue number or id
        issue: String,
        /// Keep streaming after the issue settles
        #[arg(long)]
        follow: bool,
    },
    /// Create a new issue
    #[command(after_help = "Examples:\n  vibevalley issue create Fix login redirect --repo web --priority high")]
    Create {
        /// Issue title
        #[arg(required = true, num_args = 1..)]
        title: Vec<String>,
        /// Description text, '-' for stdin, or '@file'
        #[arg(long)]
        description: Option<String>,
        /// Existing NoteId to bind zero-copy as this issue's collaborative body note
        #[arg(long)]
        body_note: Option<String>,
        /// Repository name
        #[arg(long)]
        repo: Option<String>,
        /// Assigned agent profile id
        #[arg(long)]
        agent: Option<String>,
        /// Final owner ('self', 'user:<id>', or 'agent:<id>')
        #[arg(long)]
        owner: Option<String>,
        /// Priority level
        #[arg(long, value_enum)]
        priority: Option<Priority>,
        /// A standard for the acceptance table, one row each (repeatable)
        #[arg(long)]
        standard: Vec<String>,
        /// Start the acceptance table as a UI review (before/after compare, module, severity)
        #[arg(long)]
        ui_review: bool,
        /// Blocker issue number or id (repeatable)
        #[arg(long)]
        blocked_by: Vec<String>,
        /// Related issue number or id (repeatable, non-blocking)
        #[arg(long)]
        related: Vec<String>,
        /// Duplicate issue number or id (repeatable, non-blocking)
        #[arg(long)]
        duplicate: Vec<String>,
        /// Uploaded attachment id (repeatable)
        #[arg(long)]
        attach: Vec<String>,
        /// Idempotency key
        #[arg(long)]
        key: Option<String>,
    },
    /// Edit an existing issue
    #[command(after_help = "Examples:\n  vibevalley issue edit 12 --priority high --title 'New title'")]
    Edit {
        /// Issue number or id
        issue: String,
        /// New title
        #[arg(long)]
        title: Option<String>,
        /// New description text, '-' for stdin, or '@file'
        #[arg(long)]
        description: Option<String>,
        /// New repository name
        #[arg(long)]
        repo: Option<String>,
        /// New assigned agent profile id
        #[arg(long)]
        agent: Option<String>,
        /// New final owner ('self', 'user:<id>', 'agent:<id>', or '' to clear)
        #[arg(long)]
        owner: Option<String>,
        /// New priority level
        #[arg(long, value_enum)]
        priority: Option<Priority>,
        /// Replace the acceptance table's standards before dispatch (repeatable)
        #[arg(long)]
        standard: Vec<String>,
        /// Replace blocker issue numbers or ids (repeatable)
        #[arg(long)]
        blocked_by: Vec<String>,
        /// Clear all blockers
        #[arg(long, conflicts_with = "blocked_by")]
        clear_blocked_by: bool,
        /// Replace related issue links (repeatable, non-blocking)
        #[arg(long)]
        related: Vec<String>,
        /// Replace duplicate issue links (repeatable, non-blocking)
        #[arg(long)]
        duplicate: Vec<String>,
        /// Clear all non-blocking relations
        #[arg(long, conflicts_with_all = ["related", "duplicate"])]
        clear_relations: bool,
        /// Replace attachments with uploaded attachment ids (repeatable)
        #[arg(long)]
        attach: Vec<String>,
    },
    /// Transition an issue to a new status
    #[command(after_help = "Examples:\n  vibevalley issue status 12 todo\n  vibevalley issue status 12 done --dry-run")]
    Status {
        /// Issue number or id
        issue: String,
        /// Target status
        #[arg(value_enum)]
        status: IssueStatus,
        /// Optional comment attached to the transition
        #[arg(long)]
        comment: Option<String>,
    },
    /// Post, list, or delete standalone comments on an issue
    #[command(
        args_conflicts_with_subcommands = true,
        subcommand_negates_reqs = true,
        after_help = "Examples:\n  vibevalley issue comment 12 Use port 8790\n  vibevalley issue comment list 12\n  vibevalley issue comment delete 12 ic_01..."
    )]
    Comment {
        #[command(subcommand)]
        action: Option<IssueCommentCmd>,
        /// Issue number or id (shorthand for posting a comment)
        #[arg(required = true)]
        issue: Option<String>,
        /// Comment body (shorthand for posting a comment)
        #[arg(required_unless_present = "attach", num_args = 1..)]
        words: Vec<String>,
        /// Uploaded attachment id to attach to the comment (repeatable)
        #[arg(long)]
        attach: Vec<String>,
        /// Optional idempotency key for comment creation
        #[arg(long)]
        key: Option<String>,
    },
    /// Record a review verdict (--pass or --fail) on an issue
    #[command(
        group = ArgGroup::new("verdict").required(true).multiple(false),
        after_help = "Examples:\n  vibevalley issue review 12 --pass\n  vibevalley issue review 12 --fail --finding 'Missing test'"
    )]
    Review {
        /// Issue number or id
        issue: String,
        /// Mark the review as passed
        #[arg(long, group = "verdict")]
        pass: bool,
        /// Mark the review as failed
        #[arg(long, group = "verdict")]
        fail: bool,
        /// Review finding (repeatable)
        #[arg(long)]
        finding: Vec<String>,
        /// Optional review comment
        #[arg(long)]
        comment: Option<String>,
        /// Base commit SHA for reviewed revision (requires --tree and --pass)
        #[arg(long, requires = "tree", requires = "pass")]
        base_commit: Option<String>,
        /// Tree SHA for reviewed revision (requires --base-commit and --pass)
        #[arg(long, requires = "base_commit", requires = "pass")]
        tree: Option<String>,
    },
    /// Show commits and changed files for an issue
    #[command(after_help = "Examples:\n  vibevalley issue diff 12")]
    Diff {
        /// Issue number or id
        issue: String,
        /// Optional tree SHA to diff against
        #[arg(long)]
        since_tree: Option<String>,
    },
    /// Show an issue's milestone timeline and token spend
    #[command(after_help = "Examples:\n  vibevalley issue timeline 12")]
    Timeline {
        /// Issue number or id
        issue: String,
    },
    /// Attach a screenshot to an acceptance row as the before or after of a compare pair
    #[command(
        after_help = "Examples:\n  vibevalley issue evidence 12 r1 before /tmp/vv-vdp/issues.png --label 浅色\n  vibevalley issue evidence 12 r1 after --attachment att_19 --label 深色"
    )]
    Evidence {
        /// Issue number or id
        issue: String,
        /// Acceptance row id (e.g. r1)
        row: String,
        /// Which side of the pair
        #[arg(value_enum)]
        side: EvidenceSide,
        /// Local image path, such as a VDP screenshot
        #[arg(required_unless_present = "attachment", conflicts_with = "attachment")]
        path: Option<std::path::PathBuf>,
        /// Uploaded attachment id instead of a path
        #[arg(long)]
        attachment: Option<String>,
        /// The pair's group, e.g. 浅色, 深色, 窄屏
        #[arg(long)]
        label: Option<String>,
    },
    /// Delete an issue
    #[command(after_help = "Examples:\n  vibevalley issue delete 12 --dry-run")]
    Delete {
        /// Issue number or id
        issue: String,
    },
    /// Show the three-part morning digest (progress, repo health, confirmable triage)
    Digest {
        /// Window in hours (default 24, max 168)
        #[arg(long)]
        hours: Option<i64>,
    },
    /// Inspect or confirm/dismiss pending backlog triage suggestions
    Triage {
        #[command(subcommand)]
        action: TriageCmd,
    },
}

#[derive(Debug, Subcommand)]
pub enum TriageCmd {
    /// List pending backlog triage suggestions
    List,
    /// Explicitly confirm and apply a pending triage suggestion
    Confirm { id: String },
    /// Dismiss a pending triage suggestion without modifying the issue
    Dismiss { id: String },
}

#[derive(Debug, Subcommand)]
pub enum IssueCommentCmd {
    /// List standalone comments attached to an issue
    List {
        /// Issue number or id
        issue: String,
        /// Maximum number of comments to return
        #[arg(long)]
        limit: Option<i64>,
        /// Only return comments created before this timestamp (ms)
        #[arg(long)]
        before: Option<i64>,
    },
    /// Delete a standalone comment from an issue
    Delete {
        /// Issue number or id
        issue: String,
        /// Comment id (e.g. ic_...)
        comment_id: String,
    },
}

fn comment_line(comment: &IssueComment) -> String {
    let author = format_owner(Some(&comment.author));
    let at = minute_of(comment.created_at);
    let att_suffix = if comment.attachments.is_empty() {
        String::new()
    } else {
        format!(" [{} attachment(s)]", comment.attachments.len())
    };
    line(&[&comment.id, &at, &author, &format!("{}{att_suffix}", comment.body)])
}

fn summary_line(number: i64, status: IssueStatus, title: &str, agent: Option<&str>, repo: Option<&str>) -> String {
    let agent = agent.map(|a| format!("@{a}")).unwrap_or_default();
    let repo = repo.map(|r| format!("[{r}]")).unwrap_or_default();
    line(&[&format!("#{number}"), status.as_str(), title, &agent, &repo])
}

fn issue_line(issue: &Issue) -> String {
    let agent = issue.assignments.last().map(|a| a.agent.as_str());
    summary_line(issue.number, issue.status, &issue.title, agent, issue.repo.as_deref())
}

fn applied_line(applied: &AppliedIssue) -> String {
    let agent = applied.assignments.last().map(|a| a.agent.as_str());
    summary_line(applied.number, applied.status, &applied.title, agent, applied.repo.as_deref())
}

fn doable(issue: &Issue) -> Vec<String> {
    let session = issue.latest_session_id().map(String::as_str);
    issue
        .stage
        .acts
        .iter()
        .filter_map(|act| {
            let (mut run, words) = vibevalley_core::rules::act_command(issue, act, session)?;
            if words == ActWords::Required {
                if matches!(act, IssueAction::Move { .. }) {
                    run.extend(["--comment".into(), "…".into()]);
                } else {
                    run.push("…".into());
                }
            }
            Some(run.join(" "))
        })
        .collect()
}

fn format_owner(owner: Option<&ActorRef>) -> String {
    match owner {
        Some(ActorRef::User { id }) => format!("user:{id}"),
        Some(ActorRef::Agent { id }) => format!("agent:{id}"),
        None => String::new(),
    }
}

fn parse_actor_ref(raw: &str) -> Result<ActorRef, Failure> {
    let invalid = |msg: String| Failure::new(exit::OTHER, "InvalidOwner", msg);
    match raw.trim() {
        "" => Ok(ActorRef::User { id: String::new() }),
        "self" => Ok(ActorRef::self_user()),
        s => match s.split_once(':') {
            Some(("user", id)) => Ok(ActorRef::User { id: id.trim().to_string() }),
            Some(("agent", id)) => Ok(ActorRef::Agent { id: id.trim().to_string() }),
            Some((other, _)) => Err(invalid(format!("invalid owner kind '{other}': expected 'user:<id>', 'agent:<id>', or 'self'"))),
            None => Err(invalid(format!("invalid owner '{s}': expected 'user:<id>', 'agent:<id>', or 'self'"))),
        },
    }
}

fn push_trimmed(parts: &mut Vec<String>, val: Option<&str>, fmt: impl FnOnce(&str) -> String) {
    if let Some(s) = val.filter(|s| !s.trim().is_empty()) {
        parts.push(fmt(s));
    }
}

fn format_delivery_receipt(receipt: &DeliveryReceipt) -> String {
    match receipt {
        DeliveryReceipt::PullRequest { url, number, branch, summary } => {
            let mut parts = vec!["pull_request".to_string()];
            if let Some(n) = number {
                parts.push(format!("#{n}"));
            }
            push_trimmed(&mut parts, branch.as_deref(), |b| format!("({b})"));
            parts.push(url.clone());
            push_trimmed(&mut parts, summary.as_deref(), |s| format!("- {s}"));
            parts.join(" ")
        }
        DeliveryReceipt::Commit { sha, branch, summary } => {
            let mut parts = vec!["commit".to_string(), sha[..sha.len().min(7)].to_string()];
            push_trimmed(&mut parts, branch.as_deref(), |b| format!("({b})"));
            push_trimmed(&mut parts, summary.as_deref(), |s| format!("- {s}"));
            parts.join(" ")
        }
        DeliveryReceipt::Note { note_id, title, summary } => {
            let mut parts = vec!["note".to_string(), note_id.clone()];
            push_trimmed(&mut parts, title.as_deref(), str::to_string);
            push_trimmed(&mut parts, summary.as_deref(), |s| format!("- {s}"));
            parts.join(" ")
        }
        DeliveryReceipt::Answer { summary } => format!("answer: {summary}"),
    }
}

/// The rows of the issue's acceptance table, read through `note.base.view`; none when it has no table.
async fn acceptance_of(client: &Client, issue: &Issue) -> Result<Vec<AcceptanceRow>, Failure> {
    let Some(note_id) = issue.acceptance_note_id.clone() else {
        return Ok(Vec::new());
    };
    let view = client
        .ask::<ops::NoteBaseView>(&BaseViewRequest {
            query: None,
            id: note_id,
            sheet_id: None,
            view_id: Some("v_table".into()),
        })
        .await?;
    let doc = BaseDocument {
        version: 1,
        sheets: vec![BaseSheet {
            id: view.active_sheet_id,
            name: String::new(),
            columns: view.columns,
            rows: view.rows,
            views: Vec::new(),
            decoration: None,
        }],
    };
    Ok(acceptance_rows(&doc))
}

fn issue_text(issue: &Issue, acceptance: &[AcceptanceRow], comments: &[IssueComment]) -> String {
    let agent = issue.assignments.last().map(|a| format!("@{}", a.agent)).unwrap_or_default();
    let repo = issue.repo.as_ref().map(|r| format!("[{r}]")).unwrap_or_default();
    let owner = format_owner(issue.owner.as_ref());
    let stage = match &issue.stage.stuck {
        Some(stuck) => format!("{} ({})", issue.stage.state.as_str(), stuck.as_str()),
        None => issue.stage.state.as_str().to_string(),
    };
    let mut lines = vec![
        format!("#{}  {}", issue.number, issue.title),
        line(&[issue.status.as_str(), issue.priority.as_str(), &repo, &agent]),
        format!("stage: {stage}"),
    ];
    if !owner.is_empty() {
        lines.push(format!("owner: {owner}"));
    }
    if let Some(receipt) = &issue.delivery_receipt {
        lines.push(format!("delivery: {}", format_delivery_receipt(receipt)));
    }
    if !issue.blocked_by.is_empty() {
        lines.push(format!("blocked_by: {}", issue.blocked_by.join(", ")));
    }
    if !issue.relations.is_empty() {
        let formatted: Vec<String> = issue
            .relations
            .iter()
            .map(|r| {
                format!(
                    "{}:{}",
                    if matches!(r.kind, IssueRelationKind::Duplicate) {
                        "duplicate"
                    } else {
                        "related"
                    },
                    r.issue
                )
            })
            .collect();
        lines.push(format!("relations: {}", formatted.join(", ")));
    }
    if !issue.description.trim().is_empty() {
        lines.extend([String::new(), issue.description.trim().to_string()]);
    }
    if let Some(p) = issue.acceptance {
        lines.extend([
            String::new(),
            format!(
                "acceptance: {}/{} passed, {} failed, {} pending, {} n/a",
                p.passed, p.total, p.failed, p.pending, p.not_applicable
            ),
        ]);
        lines.extend(acceptance.iter().map(|r| {
            let proof = if r.proof.is_empty() { String::new() } else { format!("  — {}", r.proof) };
            format!("  {}  {}  {}{proof}", r.id, r.result.as_str(), r.standard)
        }));
    }
    if !issue.attachments.is_empty() {
        lines.extend([String::new(), "attachments:".into()]);
        lines.extend(issue.attachments.iter().map(|a| format!("  {}  {} ({}, {}B)", a.id, a.name, a.r#type, a.size)));
    }
    if !issue.questions.is_empty() {
        lines.extend([String::new(), "questions:".into()]);
        lines.extend(issue.questions.iter().map(|q| {
            let options = if q.options.is_empty() {
                String::new()
            } else {
                format!("  ({})", q.options.join(" | "))
            };
            format!("  ? {}{options}", q.question)
        }));
    }
    if !comments.is_empty() {
        lines.extend([String::new(), format!("comments ({}):", comments.len())]);
        lines.extend(comments.iter().map(|c| format!("  {}", comment_line(c))));
    }
    let can = doable(issue);
    if !can.is_empty() {
        lines.extend([String::new(), "next:".into()]);
        lines.extend(can.iter().map(|c| format!("  vibevalley {c}")));
    }
    lines.join("\n")
}

fn changes_text(changes: &Changes) -> String {
    let mut lines: Vec<String> = changes
        .commits
        .iter()
        .map(|c| format!("{}  {}", &c.hash[..c.hash.len().min(7)], c.subject))
        .collect();
    lines.extend(
        changes
            .files
            .iter()
            .map(|f| format!("  {}  {}  +{} -{}", f.status.as_str(), f.path, f.added, f.removed)),
    );
    if !changes.conflicts.is_empty() {
        lines.push(format!("conflicts: {}", changes.conflicts.join(", ")));
    }
    if lines.is_empty() { "no changes".into() } else { lines.join("\n") }
}

fn load_description(raw: Option<String>) -> Result<Option<String>, Failure> {
    raw.map(|value| Ok(read_text_input(&value)?).map(|s| (!s.is_empty()).then_some(s)))
        .transpose()
        .map(Option::flatten)
}

fn build_relations(related: Vec<String>, duplicate: Vec<String>) -> Vec<IssueRelation> {
    related
        .into_iter()
        .map(|r| IssueRelation {
            kind: IssueRelationKind::Related,
            issue: issue_ref(&r),
        })
        .chain(duplicate.into_iter().map(|d| IssueRelation {
            kind: IssueRelationKind::Duplicate,
            issue: issue_ref(&d),
        }))
        .collect()
}

pub async fn run(client: &Client, cmd: IssueCmd) -> Done {
    match cmd.action {
        IssueActionCmd::List {
            status,
            repo,
            text,
            wants_user,
            closed,
            limit,
        } => {
            let limit = limit.max(1);
            let filter = IssueFilter {
                tag: None,
                limit: Some(limit + 1),
                status,
                repo,
                text,
                wants_user: wants_user.then_some(true),
                closed: closed.then_some(true),
            };
            let issues = client.ask::<ops::IssueList>(&filter).await?;
            let shown: Vec<Issue> = issues.iter().take(limit as usize).cloned().collect();
            client.output.show(&shown, |list| {
                let mut lines: Vec<String> = list.iter().map(issue_line).collect();
                if issues.len() as i64 > limit {
                    lines.push(format!("more available: pass --limit {}", limit * 2));
                }
                if lines.is_empty() { "no issues".into() } else { lines.join("\n") }
            });
            Ok(())
        }
        IssueActionCmd::Show { issue, watch, timeout } => {
            let mut found = client.ask::<ops::IssueGet>(&IssueGetInput { id: issue_ref(&issue) }).await?;
            if watch {
                wait_for_issue(client, &found, timeout).await?;
                found = client.ask::<ops::IssueGet>(&IssueGetInput { id: found.id }).await?;
            }
            let acceptance = acceptance_of(client, &found).await?;
            let comments = if client.output.json {
                Vec::new()
            } else {
                client
                    .ask::<ops::IssueCommentList>(&IssueCommentListInput {
                        id: found.id.clone(),
                        limit: Some(JsNumber::from(50_i64)),
                        before: None,
                    })
                    .await
                    .unwrap_or_default()
            };
            client.output.show(&found, |i| issue_text(i, &acceptance, &comments));
            Ok(())
        }
        IssueActionCmd::Watch { issue, follow } => {
            let found = client.ask::<ops::IssueGet>(&IssueGetInput { id: issue_ref(&issue) }).await?;
            observe(client, &found.id, follow).await
        }
        IssueActionCmd::Create {
            title,
            description,
            body_note,
            repo,
            agent,
            owner,
            priority,
            standard,
            ui_review,
            blocked_by,
            related,
            duplicate,
            attach,
            key,
        } => {
            let rels = build_relations(related, duplicate);
            let request = IssueRequest {
                title: title.join(" "),
                description: load_description(description)?,
                body_note_id: body_note,
                repo,
                agent,
                owner: owner.as_deref().map(parse_actor_ref).transpose()?,
                priority,
                acceptance: (!standard.is_empty()).then_some(standard),
                acceptance_preset: ui_review.then_some(AcceptancePreset::UiReview),
                blocked_by: (!blocked_by.is_empty()).then(|| blocked_by.into_iter().map(|b| issue_ref(&b)).collect()),
                relations: (!rels.is_empty()).then_some(rels),
                attachments: (!attach.is_empty()).then_some(attach),
                request_key: key,
                ..Default::default()
            };
            mutate_op::<ops::IssueCreate>(client, "issue create", &request, applied_line).await
        }
        IssueActionCmd::Edit {
            issue,
            title,
            description,
            repo,
            agent,
            owner,
            priority,
            standard,
            blocked_by,
            clear_blocked_by,
            related,
            duplicate,
            clear_relations,
            attach,
        } => {
            let blocked_by = if clear_blocked_by {
                Some(Vec::new())
            } else {
                (!blocked_by.is_empty()).then(|| blocked_by.into_iter().map(|b| issue_ref(&b)).collect())
            };
            let relations = if clear_relations {
                Some(Vec::new())
            } else if !related.is_empty() || !duplicate.is_empty() {
                Some(build_relations(related, duplicate))
            } else {
                None
            };
            let request = IssueUpdateInput {
                id: issue_ref(&issue),
                title,
                description: load_description(description)?,
                repo,
                agent,
                owner: owner.as_deref().map(parse_actor_ref).transpose()?,
                priority,
                acceptance: (!standard.is_empty()).then_some(standard),
                blocked_by,
                relations,
                attachments: (!attach.is_empty()).then_some(attach),
                ..Default::default()
            };
            mutate_op::<ops::IssueUpdate>(client, "issue edit", &request, applied_line).await
        }
        IssueActionCmd::Status { issue, status, comment } => {
            let request = IssueStatusUpdateInput {
                revision: None,
                id: issue_ref(&issue),
                status,
                text: comment,
                agent: None,
                edit: None,
                delivery_receipt: None,
                request_key: None,
            };
            mutate_op::<ops::IssueStatusUpdate>(client, "issue status", &request, applied_line).await
        }
        IssueActionCmd::Comment {
            action: Some(IssueCommentCmd::List { issue, limit, before }),
            ..
        } => {
            let req = IssueCommentListInput {
                id: issue_ref(&issue),
                limit: limit.map(|n| JsNumber::from(n.max(1))),
                before,
            };
            list_op::<ops::IssueCommentList, _>(client, &req, "no comments", comment_line).await
        }
        IssueActionCmd::Comment {
            action: Some(IssueCommentCmd::Delete { issue, comment_id }),
            ..
        } => {
            let id = issue_ref(&issue);
            let msg = format!("deleted comment {comment_id} on #{id}");
            let req = IssueCommentDeleteInput { id, comment_id };
            mutate_msg::<ops::IssueCommentDelete>(client, "issue comment delete", &req, msg).await
        }
        IssueActionCmd::Comment {
            action: None,
            issue,
            words,
            attach,
            key,
        } => {
            let issue = issue.ok_or_else(|| Failure::new(exit::OTHER, "InvalidInput", "missing issue reference"))?;
            let text = words.join(" ");
            if text.trim().is_empty() && attach.is_empty() {
                return Err(Failure::new(exit::OTHER, "InvalidInput", "comment body or --attach is required"));
            }
            let id = issue_ref(&issue);
            let msg = format!("commented on #{id}");
            let req = IssueCommentCreateInput {
                id,
                text,
                send_key: key,
                attachments: (!attach.is_empty()).then_some(attach),
            };
            mutate_msg::<ops::IssueCommentCreate>(client, "issue comment", &req, msg).await
        }
        IssueActionCmd::Review {
            issue,
            pass,
            fail: _,
            finding,
            comment,
            base_commit,
            tree,
        } => {
            let req = IssueReviewInput {
                revision: base_commit.zip(tree).map(|(base_commit, tree)| ReviewRevision { base_commit, tree }),
                id: issue_ref(&issue),
                pass,
                findings: (!finding.is_empty()).then_some(finding),
                text: comment,
            };
            mutate_op::<ops::IssueReview>(client, "issue review", &req, issue_line).await
        }
        IssueActionCmd::Diff { issue, since_tree } => {
            let req = IssueDiffGetInput {
                id: issue_ref(&issue),
                since_tree,
            };
            call_op::<ops::IssueDiffGet>(client, &req, changes_text).await
        }
        IssueActionCmd::Evidence {
            issue,
            row,
            side,
            path,
            attachment,
            label,
        } => {
            let req = IssueEvidenceInput {
                id: issue_ref(&issue),
                row,
                side,
                label,
                source_path: path.map(|p| std::path::absolute(&p).unwrap_or(p).to_string_lossy().into_owned()),
                attachment_id: attachment,
            };
            list_op::<ops::IssueEvidenceAttach, _>(client, &req, "", |p| {
                line(&[&p.label, p.before.as_deref().unwrap_or("-"), if p.after.is_empty() { "-" } else { &p.after }])
            })
            .await
        }
        IssueActionCmd::Timeline { issue } => {
            call_op::<ops::IssueTimelineGet>(client, &IssueTimelineGetInput { id: issue_ref(&issue) }, |tl| {
                let mut lines: Vec<String> = tl
                    .milestones
                    .iter()
                    .map(|m| {
                        let detail = match &m.said {
                            Some(said) if !said.is_empty() => format!("{}: {said}", m.text),
                            _ => m.text.clone(),
                        };
                        line(&[
                            &minute_of(m.at),
                            m.kind.as_str(),
                            m.who.as_deref().unwrap_or_default(),
                            m.run.as_deref().unwrap_or_default(),
                            &detail,
                        ])
                    })
                    .collect();
                if let Some(spent) = &tl.spent {
                    let cny = spent.cny.map(|c| format!("{:.2}", c.0)).unwrap_or_else(|| "-".into());
                    lines.push(format!("spent: {} tokens (¥{cny})", spent.tokens));
                }
                lines.join("\n")
            })
            .await
        }
        IssueActionCmd::Delete { issue } => {
            let id = issue_ref(&issue);
            let msg = format!("deleted #{id}");
            mutate_msg::<ops::IssueDelete>(client, "issue delete", &IssueDeleteInput { id }, msg).await
        }
        IssueActionCmd::Digest { hours } => call_op::<ops::IssueDigestGet>(client, &IssueDigestGetInput { window_hours: hours }, digest_text).await,
        IssueActionCmd::Triage { action } => match action {
            TriageCmd::List => {
                list_op_empty::<ops::IssueTriageList, _>(client, "no triage suggestions", |s| {
                    line(&[&s.id, &format!("#{}", s.issue_number), &s.summary, &s.reason])
                })
                .await
            }
            TriageCmd::Confirm { id } => {
                mutate_op::<ops::IssueTriageConfirm>(client, "issue triage confirm", &BacklogTriageConfirmInput { id }, applied_line).await
            }
            TriageCmd::Dismiss { id } => {
                let msg = format!("dismissed {id}");
                mutate_msg::<ops::IssueTriageDismiss>(client, "issue triage dismiss", &BacklogTriageDismissInput { id }, msg).await
            }
        },
    }
}

fn digest_text(digest: &MorningDigest) -> String {
    let p = &digest.progress;
    let mut lines = vec![
        format!(
            "progress: asking={} reviewing={} stuck={} working={} done={} runs={}",
            p.asking.len(),
            p.reviewing.len(),
            p.stuck.len(),
            p.working.len(),
            p.completed_recent.len(),
            p.runs_total
        ),
        "repo_health:".into(),
    ];
    lines.extend(digest.repo_health.iter().map(|h| {
        format!(
            "  {}  {}  open={} blocked={} stuck={}",
            h.repo,
            health_status_str(h.status),
            h.open_issues,
            h.blocked_issues,
            h.stuck_issues
        )
    }));
    lines.push(format!("triage ({}):", digest.triage.len()));
    lines.extend(
        digest
            .triage
            .iter()
            .map(|s| format!("  {}  #{}  {}  ({})", s.id, s.issue_number, s.summary, s.reason)),
    );
    lines.join("\n")
}

async fn wait_for_issue(client: &Client, issue: &Issue, timeout: Option<i64>) -> Done {
    let mut last: Option<(IssueStatus, IssueStageKind)> = None;
    let res = client
        .sse("/api/v1/slice/board", timeout.map(|s| Duration::from_secs(s.max(0) as u64)), async |data| {
            let slice: BoardSlice = serde_json::from_str(data).map_err(decode_failure)?;
            let Some(now) = slice.issues.into_iter().find(|i| i.id == issue.id) else {
                return Err(Failure::new(exit::MISSING, "Missing", format!("issue #{} was removed", issue.number)));
            };
            let state = (now.status, now.stage.state);
            if last == Some(state) {
                return Ok(true);
            }
            last = Some(state);
            eprintln!(
                "{}",
                serde_json::json!({ "issue": issue.number, "status": now.status, "stage": now.stage.state })
            );
            let settled = matches!(now.status, IssueStatus::InReview | IssueStatus::Done | IssueStatus::Canceled);
            Ok(!(settled || now.stage.state.wants_user()))
        })
        .await;
    match res {
        Err(f) if f.tag == "Timeout" => Err(Failure::new(
            exit::OTHER,
            "Timeout",
            format!("timed out waiting for #{} after {}s", issue.number, timeout.unwrap_or(0)),
        )),
        other => other,
    }
}

const OBSERVE_RETRY: RetryPolicy = RetryPolicy::new(0, Duration::from_secs(1), Duration::from_secs(8));

async fn observe(client: &Client, id: &str, follow: bool) -> Done {
    let mut seen: HashMap<String, HashMap<i64, i64>> = HashMap::new();
    let mut previous = String::new();
    let mut gaps: HashMap<String, String> = HashMap::new();
    let mut unreachable_attempts: usize = 0;
    let path = format!("/api/v1/issue/watch/{}", url_segment(id));
    loop {
        let mut received_event = false;
        let res = client
            .sse(&path, None, async |data| {
                received_event = true;
                let row: IssueWatch = serde_json::from_str(data).map_err(|e| Failure::new(exit::OTHER, "WatchProtocol", e.to_string()))?;
                let rows = match row {
                    IssueWatch::History { session, events } => events
                        .into_iter()
                        .map(|event| IssueWatch::Event {
                            session: session.clone(),
                            event,
                        })
                        .collect(),
                    other => vec![other],
                };
                for row in rows {
                    let fresh = match &row {
                        IssueWatch::Event { session, event } => {
                            let revisions = seen.entry(session.clone()).or_default();
                            let newer = revisions.get(&event.seq).is_none_or(|r| *r < event.revision);
                            if newer {
                                revisions.insert(event.seq, event.revision);
                            }
                            newer
                        }
                        IssueWatch::Gap { session, .. } => {
                            let printed = serde_json::to_string(&row).unwrap_or_default();
                            gaps.insert(session.clone(), printed.clone()).as_ref() != Some(&printed)
                        }
                        IssueWatch::State { session_ids, .. } => {
                            seen.retain(|s, _| session_ids.contains(s));
                            gaps.retain(|s, _| session_ids.contains(s));
                            let printed = serde_json::to_string(&row).unwrap_or_default();
                            std::mem::replace(&mut previous, printed.clone()) != printed
                        }
                        IssueWatch::Missing { .. } | IssueWatch::History { .. } => true,
                    };
                    if !fresh {
                        continue;
                    }
                    if client.output.json {
                        let mut value = serde_json::to_value(&row).unwrap_or_default();
                        value["version"] = 1.into();
                        out(&value.to_string());
                    } else {
                        out(&watch_text(&row));
                    }
                    match &row {
                        IssueWatch::Missing { .. } => return Ok(false),
                        IssueWatch::State { settled: true, .. } if !follow => return Ok(false),
                        _ => {}
                    }
                }
                Ok(true)
            })
            .await;
        if received_event {
            unreachable_attempts = 0;
        }
        match res {
            Ok(()) => return Ok(()),
            Err(f) if f.tag == "Unreachable" => {
                let delay = OBSERVE_RETRY.delay_for(unreachable_attempts, None);
                unreachable_attempts = unreachable_attempts.saturating_add(1);
                let cancel = CancellationToken::new();
                let interrupted = tokio::select! {
                    biased;
                    _ = tokio::signal::ctrl_c() => {
                        cancel.cancel();
                        true
                    }
                    cont = sleep_cancelable(delay, &cancel) => !cont,
                };
                if interrupted {
                    return Ok(());
                }
            }
            Err(f) => return Err(f),
        }
    }
}

fn watch_text(row: &IssueWatch) -> String {
    match row {
        IssueWatch::Event { session, event } => {
            let mut parts = vec![
                session.clone(),
                format!("{}.{}", event.seq, event.revision),
                event.event_type().as_str().to_string(),
            ];
            for p in [event.action_text(), Some(event.text()), event.input(), event.output()] {
                if let Some(p) = p.filter(|p| !p.is_empty()) {
                    parts.push(p.to_string());
                }
            }
            if let Some(ok) = event.ok() {
                parts.push(ok.to_string());
            }
            parts.join(" ")
        }
        IssueWatch::Gap { session, before: None } => format!("gap: {session} trajectory unavailable"),
        IssueWatch::Gap { session, before: Some(b) } => format!("gap: {session} events omitted before seq {b}"),
        IssueWatch::Missing { issue } => format!("missing: {issue}"),
        IssueWatch::State {
            issue,
            sessions,
            omitted_sessions,
            ..
        } => {
            let state = serde_json::json!({
                "stage": issue.stage,
                "pullRequest": issue.pull_request,
                "delivered": issue.delivered,
                "questions": issue.questions,
                "sessions": sessions.iter().map(|s| serde_json::json!({ "id": s.id, "phase": s.phase, "toolConnections": s.tool_connections })).collect::<Vec<_>>(),
                "omittedSessions": omitted_sessions,
            });
            format!("#{} {}\n{state}", issue.number, issue.stage.state.as_str())
        }
        IssueWatch::History { .. } => String::new(),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test(start_paused = true)]
    async fn observe_retry_backoff_caps_and_cancels_on_virtual_clock() {
        assert_eq!(OBSERVE_RETRY.delay_for(0, None), Duration::from_secs(1));
        assert_eq!(OBSERVE_RETRY.delay_for(1, None), Duration::from_secs(2));
        assert_eq!(OBSERVE_RETRY.delay_for(2, None), Duration::from_secs(4));
        assert_eq!(OBSERVE_RETRY.delay_for(3, None), Duration::from_secs(8));
        assert_eq!(OBSERVE_RETRY.delay_for(20, None), Duration::from_secs(8));

        let wall = std::time::Instant::now();
        let t0 = tokio::time::Instant::now();
        let cancel = CancellationToken::new();
        let child = cancel.child_token();
        let task = vibevalley_kit::task::spawn(async move { sleep_cancelable(OBSERVE_RETRY.delay_for(3, None), &child).await });
        tokio::task::yield_now().await;
        tokio::time::advance(Duration::from_secs(7)).await;
        tokio::task::yield_now().await;
        assert!(!task.is_finished());

        tokio::time::advance(Duration::from_secs(1)).await;
        assert!(task.await.unwrap());
        assert_eq!(t0.elapsed(), Duration::from_secs(8));

        let c2 = cancel.child_token();
        let task2 = vibevalley_kit::task::spawn(async move { sleep_cancelable(OBSERVE_RETRY.delay_for(2, None), &c2).await });
        tokio::task::yield_now().await;
        cancel.cancel();
        assert!(!task2.await.unwrap());
        assert!(wall.elapsed() < Duration::from_secs(1));
    }

    #[test]
    fn issue_comment_subcommands_preserve_shorthand_and_format_comments() {
        use clap::Parser;

        #[derive(Debug, Parser)]
        struct TestCli {
            #[command(subcommand)]
            action: IssueActionCmd,
        }

        // 1. Backwards-compatible shorthand: `issue comment 12 Use port 8790 --attach att_1 --key k1`
        let post = TestCli::try_parse_from(["issue", "comment", "12", "Use", "port", "8790", "--attach", "att_1", "--key", "k1"]).unwrap();
        match post.action {
            IssueActionCmd::Comment {
                action: None,
                issue,
                words,
                attach,
                key,
            } => {
                assert_eq!(issue.as_deref(), Some("12"));
                assert_eq!(words, vec!["Use", "port", "8790"]);
                assert_eq!(attach, vec!["att_1"]);
                assert_eq!(key.as_deref(), Some("k1"));
            }
            other => panic!("expected shorthand Comment, got {other:?}"),
        }

        // 2. `issue comment list 12 --limit 10 --before 5000`
        let list = TestCli::try_parse_from(["issue", "comment", "list", "12", "--limit", "10", "--before", "5000"]).unwrap();
        match list.action {
            IssueActionCmd::Comment {
                action: Some(IssueCommentCmd::List { issue, limit, before }),
                ..
            } => {
                assert_eq!(issue, "12");
                assert_eq!(limit, Some(10));
                assert_eq!(before, Some(5000));
            }
            other => panic!("expected Comment::List, got {other:?}"),
        }

        // 3. `issue comment delete 12 ic_123`
        let del = TestCli::try_parse_from(["issue", "comment", "delete", "12", "ic_123"]).unwrap();
        match del.action {
            IssueActionCmd::Comment {
                action: Some(IssueCommentCmd::Delete { issue, comment_id }),
                ..
            } => {
                assert_eq!(issue, "12");
                assert_eq!(comment_id, "ic_123");
            }
            other => panic!("expected Comment::Delete, got {other:?}"),
        }

        // 4. Comment formatting & inclusion in `issue_text`
        let comment = IssueComment {
            id: "ic_1".into(),
            issue_id: "i12".into(),
            author: ActorRef::self_user(),
            body: "Ship it".into(),
            attachments: vec![],
            send_key: None,
            created_at: 1_700_000_000_000,
            updated_at: None,
        };
        let rendered = comment_line(&comment);
        assert!(
            rendered.contains("ic_1") && rendered.contains("user:self") && rendered.contains("Ship it"),
            "{rendered}"
        );

        let issue = Issue::new("i12", 12, "Test issue", 1_700_000_000_000);
        let detail = issue_text(&issue, &[], &[comment]);
        assert!(detail.contains("comments (1):") && detail.contains("Ship it"), "{detail}");
    }
}
