use vibevalley_note::acceptance::AcceptanceRow;
use vibevalley_protocol::{ActorRef, Issue, IssueRelation, JsNumber, StuckReason};

use super::super::store::{BoardConfig, BoardError, Result, find_issue};
use crate::storage::Storage;

pub(in crate::issue) fn effective_assignee(issue: &Issue) -> Option<ActorRef> {
    if let Some(active) = issue.assignments.iter().rev().find(|a| a.ended_at.is_none()) {
        return Some(ActorRef::Agent { id: active.agent.clone() });
    }
    issue.owner.clone()
}

pub(in crate::issue) fn resolve_blocked_by(all_issues: &[Issue], self_id: Option<&str>, refs: &[String]) -> Result<Vec<String>> {
    let mut out = Vec::new();
    for raw in refs {
        let trimmed = raw.trim();
        if trimmed.is_empty() {
            continue;
        }
        let target = find_issue(all_issues, trimmed).ok_or_else(|| BoardError::NoIssue(trimmed.to_string()))?;
        if self_id == Some(target.id.as_str()) {
            return Err(BoardError::Other("an issue cannot be blocked by itself".into()));
        }
        if !out.contains(&target.id) {
            out.push(target.id.clone());
        }
    }
    Ok(out)
}

pub(in crate::issue) fn resolve_relations(all_issues: &[Issue], self_id: Option<&str>, refs: &[IssueRelation]) -> Result<Vec<IssueRelation>> {
    let mut out = Vec::new();
    for raw in refs {
        let trimmed = raw.issue.trim();
        if trimmed.is_empty() {
            continue;
        }
        let target = find_issue(all_issues, trimmed).ok_or_else(|| BoardError::NoIssue(trimmed.to_string()))?;
        if self_id == Some(target.id.as_str()) {
            return Err(BoardError::Other("an issue cannot relate to itself".into()));
        }
        let candidate = IssueRelation {
            kind: raw.kind,
            issue: target.id.clone(),
        };
        if !out.contains(&candidate) {
            out.push(candidate);
        }
    }
    Ok(out)
}

pub(in crate::issue) fn clean_tags(tags: &[String]) -> Vec<String> {
    let mut out = Vec::new();
    for raw in tags {
        let tag = raw.trim();
        if !tag.is_empty() && !out.iter().any(|existing: &String| existing == tag) {
            out.push(tag.to_string());
        }
    }
    out
}

pub(in crate::issue) fn normalize_timestamp(value: Option<JsNumber>) -> Option<JsNumber> {
    value.and_then(|v| {
        let raw = v.get();
        (raw.is_finite() && raw > 0.0).then(|| JsNumber::from(raw.round() as i64))
    })
}

pub(in crate::issue) fn normalize_owner(owner: Option<ActorRef>) -> Option<ActorRef> {
    owner.and_then(|o| match o {
        ActorRef::User { id } => {
            let trimmed = id.trim();
            (!trimmed.is_empty()).then(|| ActorRef::User { id: trimmed.to_string() })
        }
        ActorRef::Agent { id } => {
            let trimmed = id.trim();
            (!trimmed.is_empty()).then(|| ActorRef::Agent { id: trimmed.to_string() })
        }
    })
}

pub(in crate::issue) fn normalize_owner_with_port(port: &dyn super::super::execution_port::IssueExecutionPort, owner: Option<ActorRef>) -> Option<ActorRef> {
    normalize_owner(owner).and_then(|o| match o {
        ActorRef::User { .. } => Some(o),
        ActorRef::Agent { id } => {
            let resolved = port.resolve_agent_key(&id);
            let trimmed = resolved.trim();
            (!trimmed.is_empty()).then(|| ActorRef::Agent { id: trimmed.to_string() })
        }
    })
}

/// Default config values (`space_limit == MAX_RUNNING` and `per_repo == 3`) are treated as
/// unbounded so issues can start concurrently without artificial 6-slot blocking; explicit
/// overrides (such as tests configuring `space_limit = 1` or `per_repo = 1`) are still honored.
pub(in crate::issue) fn effective_limits(config: &BoardConfig) -> (usize, usize) {
    let space = if config.space_limit == vibevalley_protocol::MAX_RUNNING {
        0
    } else {
        config.space_limit
    };
    let per_repo = if config.space_limit == vibevalley_protocol::MAX_RUNNING && config.per_repo == 3 {
        0
    } else {
        config.per_repo
    };
    (space, per_repo)
}

pub(super) fn combine_words(mut parts: Vec<String>, extra: Option<String>) -> Option<String> {
    if let Some(w) = extra {
        let trimmed = w.trim();
        if !trimmed.is_empty() && parts.last().map(|p| p.trim()) != Some(trimmed) {
            parts.push(w);
        }
    }
    let filtered: Vec<String> = parts.into_iter().filter(|s| !s.trim().is_empty()).collect();
    (!filtered.is_empty()).then(|| filtered.join("\n\n"))
}

pub(in crate::issue) fn default_words(issue: &Issue) -> String {
    match issue.stage.stuck {
        Some(StuckReason::Conflict) => {
            let base = issue.conflict.as_ref().map(|c| c.base.as_str()).unwrap_or("the base branch");
            format!(
                "Your branch conflicts with {base}. Merge {base} into your branch, resolve the conflicts, run the \
                 tests and commit."
            )
        }
        Some(StuckReason::Failed) => "The last round failed. Find out why, fix it and try again.".into(),
        Some(StuckReason::Interrupted) => "You were interrupted. Check `git status` and `git log`, then carry on.".into(),
        _ => "Carry on.".into(),
    }
}

pub(in crate::issue) fn attachments_brief(issue: &Issue, storage: Option<&Storage>) -> String {
    if issue.attachments.is_empty() {
        return String::new();
    }
    let mut lines = vec!["Attachments:".to_string()];
    for a in &issue.attachments {
        let path = storage.map(|s| format!(" — {}", s.path_of(&a.id).display())).unwrap_or_default();
        lines.push(format!("- {} ({}, {} bytes){path}", a.name, a.r#type, a.size));
    }
    lines.join("\n")
}

/// What the agent is told to do.
pub(in crate::issue) fn brief(issue: &Issue, acceptance: &[AcceptanceRow], words: Option<&str>, storage: Option<&Storage>) -> String {
    let brief = vibevalley_core::prompts::issue_brief(&issue.title, &issue.description, acceptance, issue.deliver);
    let attachments = attachments_brief(issue, storage);
    let constraints = vibevalley_core::work_constraints(issue.constraints.as_ref(), &[]);
    let brief = [brief, attachments, constraints]
        .into_iter()
        .filter(|s| !s.is_empty())
        .collect::<Vec<_>>()
        .join("\n\n");
    match words.map(str::trim).filter(|w| !w.is_empty()) {
        Some(words) => format!("{words}{}", vibevalley_i18n::t("server.issue.brief.original", &[("brief", brief.into())])),
        None => brief,
    }
}
