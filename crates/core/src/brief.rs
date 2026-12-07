//! Words the issue module says to a session and about an issue (`split_brief`,
//! `findings_of`, `cure_words`, `resume_words`, `milestones_of`, `failed_text`).

use crate::i18n::t;
use vibevalley_protocol::*;

use crate::rules::{closed_text, plain_text, short_title};

/// `splitBrief`: the first line with words is the title, the rest the
/// description; a first line too long for a title is cut and kept whole in
/// the description.
fn split_brief(brief: &str) -> (String, String) {
    let text = brief.replace("\r\n", "\n");
    let lines: Vec<&str> = text.split('\n').collect();
    let Some(i) = lines.iter().position(|l| !l.trim().is_empty()) else {
        return (String::new(), String::new());
    };
    let first = lines[i].trim();
    let title = short_title(first);
    if title != first {
        return (title, lines[i..].join("\n").trim().to_string());
    }
    (first.to_string(), lines[i + 1..].join("\n").trim().to_string())
}

/// `issueWords`: title and description as stored; None when there is no
/// title.
pub fn issue_words(title: &str, description: &str) -> Option<(String, String)> {
    let (title, rest) = split_brief(title);
    if title.is_empty() {
        return None;
    }
    let mut description = description.trim().to_string();
    if !rest.is_empty() {
        description = format!("{rest}\n\n{description}").trim().to_string();
    }
    Some((title, description))
}

/// `findingsOf`: one finding a non-blank line.
pub fn findings_of(text: &str) -> Vec<String> {
    text.split('\n').map(str::trim).filter(|l| !l.is_empty()).map(String::from).collect()
}

pub fn resume_words() -> String {
    t("server.issue.brief.resume", &[])
}

/// `cureWords`: the same brief however often it is told.
pub fn cure_words(brief: &str) -> String {
    let head = t("server.issue.brief.cureHead", &[]);
    let tail = t("server.issue.brief.cureTail", &[]);
    let mut original = brief;
    if let Some(rest) = original.strip_prefix(head.as_str()) {
        original = rest;
    }
    if let Some(rest) = original.strip_suffix(tail.as_str()) {
        original = rest;
    }
    t("server.issue.brief.cure", &[("brief", original.to_string().into())])
}

/// `failedText`: the open findings, numbered, and the user's words.
pub fn failed_text(findings: &[Finding], text: &str) -> String {
    let mut out = t("server.issue.brief.failedHead", &[]);
    for (n, f) in findings.iter().filter(|f| !f.resolved).enumerate() {
        out.push_str(&format!("\n{}. {}", n + 1, f.text));
    }
    if !text.is_empty() {
        out.push_str("\n\n");
        out.push_str(text);
    }
    out + &t("server.issue.brief.failedEnd", &[])
}

fn start_words(trigger: &RunTrigger, first: bool) -> String {
    match trigger.kind {
        RunTriggerKind::Refine => t("server.issue.timeline.refine", &[]),
        RunTriggerKind::Comment => t("server.issue.timeline.told", &[]),
        RunTriggerKind::Issue if first => t("server.issue.timeline.start", &[]),
        RunTriggerKind::Issue => t("server.issue.timeline.restart", &[]),
        RunTriggerKind::Cron => t("server.issue.timeline.cron", &[("missed", trigger.missed.unwrap_or(false).into())]),
        RunTriggerKind::Runtime => t("server.issue.timeline.runtime", &[]),
    }
}

fn format_date_ymd(at: i64) -> String {
    jiff::Timestamp::from_millisecond(at)
        .map(|ts| ts.to_zoned_datetime(jiff::tz::TimeZone::system()).strftime("%Y-%m-%d").to_string())
        .unwrap_or_else(|_| at.to_string())
}

fn actor_display(actor: &ActorRef, agent_name: &impl Fn(&str) -> Option<String>) -> Option<String> {
    match actor {
        ActorRef::User { .. } => Some(t("server.issue.timeline.actorUser", &[])),
        ActorRef::Agent { id } => Some(agent_name(id).unwrap_or_else(|| id.clone())),
    }
}

fn format_activity_payload(payload: &IssueActivityPayload, agent_name: &impl Fn(&str) -> Option<String>, issue_label: &impl Fn(&str) -> String) -> String {
    let sep = t("shared.join.separator", &[]);
    match payload {
        IssueActivityPayload::StatusChanged { from, to } => t(
            "server.issue.timeline.statusChanged",
            &[
                ("from", t(&format!("shared.status.{}", from.as_str()), &[]).into()),
                ("to", t(&format!("shared.status.{}", to.as_str()), &[]).into()),
            ],
        ),
        IssueActivityPayload::StartAtChanged { from, to } => match (from, to) {
            (Some(f), Some(next)) => t(
                "server.issue.timeline.startAtChanged",
                &[("from", format_date_ymd(*f).into()), ("to", format_date_ymd(*next).into())],
            ),
            (None, Some(next)) => t("server.issue.timeline.startAtSet", &[("to", format_date_ymd(*next).into())]),
            (_, None) => t("server.issue.timeline.startAtCleared", &[]),
        },
        IssueActivityPayload::DueAtChanged { from, to } => match (from, to) {
            (Some(f), Some(next)) => t(
                "server.issue.timeline.dueAtChanged",
                &[("from", format_date_ymd(*f).into()), ("to", format_date_ymd(*next).into())],
            ),
            (None, Some(next)) => t("server.issue.timeline.dueAtSet", &[("to", format_date_ymd(*next).into())]),
            (_, None) => t("server.issue.timeline.dueAtCleared", &[]),
        },
        IssueActivityPayload::AssigneeChanged { to, .. } => match to {
            Some(a) => t(
                "server.issue.timeline.assigneeSet",
                &[("to", agent_name(a).unwrap_or_else(|| a.clone()).into())],
            ),
            None => t("server.issue.timeline.assigneeCleared", &[]),
        },
        IssueActivityPayload::OwnerChanged { to, .. } => match to {
            Some(o) => {
                let label = actor_display(o, agent_name).unwrap_or_default();
                t("server.issue.timeline.ownerSet", &[("to", label.into())])
            }
            None => t("server.issue.timeline.ownerCleared", &[]),
        },
        IssueActivityPayload::PriorityChanged { from, to } => t(
            "server.issue.timeline.priorityChanged",
            &[
                ("from", t(&format!("shared.priority.{}", from.as_str()), &[]).into()),
                ("to", t(&format!("shared.priority.{}", to.as_str()), &[]).into()),
            ],
        ),
        IssueActivityPayload::TagsChanged { added, removed } => {
            let a = added.join(&sep);
            let r = removed.join(&sep);
            match (added.is_empty(), removed.is_empty()) {
                (false, false) => t("server.issue.timeline.tagsChanged", &[("added", a.into()), ("removed", r.into())]),
                (false, true) => t("server.issue.timeline.tagsAdded", &[("added", a.into())]),
                (true, false) => t("server.issue.timeline.tagsRemoved", &[("removed", r.into())]),
                (true, true) => String::new(),
            }
        }
        IssueActivityPayload::ParentChanged { to, .. } => match to {
            Some(p) => t("server.issue.timeline.parentSet", &[("to", issue_label(p).into())]),
            None => t("server.issue.timeline.parentCleared", &[]),
        },
        IssueActivityPayload::DependenciesChanged { added, removed } => {
            let a = added.iter().map(|id| issue_label(id)).collect::<Vec<_>>().join(&sep);
            let r = removed.iter().map(|id| issue_label(id)).collect::<Vec<_>>().join(&sep);
            match (added.is_empty(), removed.is_empty()) {
                (false, false) => t("server.issue.timeline.dependenciesChanged", &[("added", a.into()), ("removed", r.into())]),
                (false, true) => t("server.issue.timeline.dependenciesAdded", &[("added", a.into())]),
                (true, false) => t("server.issue.timeline.dependenciesRemoved", &[("removed", r.into())]),
                (true, true) => String::new(),
            }
        }
        IssueActivityPayload::RelationsChanged { added, removed } => {
            let a = added.iter().map(|rel| issue_label(rel.issue.as_str())).collect::<Vec<_>>().join(&sep);
            let r = removed.iter().map(|rel| issue_label(rel.issue.as_str())).collect::<Vec<_>>().join(&sep);
            match (added.is_empty(), removed.is_empty()) {
                (false, false) => t("server.issue.timeline.relationsChanged", &[("added", a.into()), ("removed", r.into())]),
                (false, true) => t("server.issue.timeline.relationsAdded", &[("added", a.into())]),
                (true, false) => t("server.issue.timeline.relationsRemoved", &[("removed", r.into())]),
                (true, true) => String::new(),
            }
        }
        IssueActivityPayload::TitleChanged { to, .. } => t("server.issue.timeline.titleChanged", &[("to", short_title(to).into())]),
        IssueActivityPayload::RepoChanged { to, .. } => match to {
            Some(r) => t("server.issue.timeline.repoSet", &[("to", r.clone().into())]),
            None => t("server.issue.timeline.repoCleared", &[]),
        },
        IssueActivityPayload::MentionDispatched { target, mode, .. } => {
            let label = actor_display(target, agent_name).unwrap_or_default();
            let key = match mode.as_str() {
                "primary" => "server.issue.timeline.mentionDispatchedPrimary",
                "collaborator" => "server.issue.timeline.mentionDispatchedCollaborator",
                _ => "server.issue.timeline.mentionDispatchedWake",
            };
            t(key, &[("target", label.into())])
        }
    }
}

/// Computes structured property/status change records between two snapshots of the same issue.
pub fn diff_issue_activities(was: &Issue, now: &Issue, actor: ActorRef, at: i64, mut next_id: impl FnMut() -> String) -> Vec<IssueActivityRecord> {
    let mut payloads = Vec::new();
    if was.status != now.status {
        payloads.push(IssueActivityPayload::StatusChanged {
            from: was.status,
            to: now.status,
        });
    }
    if was.start_at != now.start_at {
        payloads.push(IssueActivityPayload::StartAtChanged {
            from: was.start_at.map(|n| n.0 as i64),
            to: now.start_at.map(|n| n.0 as i64),
        });
    }
    if was.due_at != now.due_at {
        payloads.push(IssueActivityPayload::DueAtChanged {
            from: was.due_at.map(|n| n.0 as i64),
            to: now.due_at.map(|n| n.0 as i64),
        });
    }
    let was_assignee = was.assigned_agent().map(str::to_owned);
    let now_assignee = now.assigned_agent().map(str::to_owned);
    if was_assignee != now_assignee {
        payloads.push(IssueActivityPayload::AssigneeChanged {
            from: was_assignee,
            to: now_assignee,
        });
    }
    if was.owner != now.owner {
        payloads.push(IssueActivityPayload::OwnerChanged {
            from: was.owner.clone(),
            to: now.owner.clone(),
        });
    }
    if was.priority != now.priority {
        payloads.push(IssueActivityPayload::PriorityChanged {
            from: was.priority,
            to: now.priority,
        });
    }
    let added_tags: Vec<String> = now.tags.iter().filter(|tag| !was.tags.contains(tag)).cloned().collect();
    let removed_tags: Vec<String> = was.tags.iter().filter(|tag| !now.tags.contains(tag)).cloned().collect();
    if !added_tags.is_empty() || !removed_tags.is_empty() {
        payloads.push(IssueActivityPayload::TagsChanged {
            added: added_tags,
            removed: removed_tags,
        });
    }
    if was.parent != now.parent {
        payloads.push(IssueActivityPayload::ParentChanged {
            from: was.parent.clone(),
            to: now.parent.clone(),
        });
    }
    let added_deps: Vec<String> = now.blocked_by.iter().filter(|d| !was.blocked_by.contains(d)).cloned().collect();
    let removed_deps: Vec<String> = was.blocked_by.iter().filter(|d| !now.blocked_by.contains(d)).cloned().collect();
    if !added_deps.is_empty() || !removed_deps.is_empty() {
        payloads.push(IssueActivityPayload::DependenciesChanged {
            added: added_deps,
            removed: removed_deps,
        });
    }
    let added_rels: Vec<IssueRelation> = now.relations.iter().filter(|r| !was.relations.contains(r)).cloned().collect();
    let removed_rels: Vec<IssueRelation> = was.relations.iter().filter(|r| !now.relations.contains(r)).cloned().collect();
    if !added_rels.is_empty() || !removed_rels.is_empty() {
        payloads.push(IssueActivityPayload::RelationsChanged {
            added: added_rels,
            removed: removed_rels,
        });
    }
    if was.title != now.title {
        payloads.push(IssueActivityPayload::TitleChanged {
            from: was.title.clone(),
            to: now.title.clone(),
        });
    }
    if was.repo != now.repo {
        payloads.push(IssueActivityPayload::RepoChanged {
            from: was.repo.clone(),
            to: now.repo.clone(),
        });
    }
    payloads
        .into_iter()
        .map(|payload| IssueActivityRecord {
            id: next_id(),
            issue_id: now.id.clone(),
            actor: actor.clone(),
            payload,
            created_at: at,
        })
        .collect()
}

/// `milestonesOf`: chronological oldest-first milestones combining issue lifecycle, runs, and persisted activities.
pub fn milestones_of(
    issue: &Issue,
    runs: &[Run],
    activities: &[IssueActivityRecord],
    session_name: impl Fn(&str) -> Option<String>,
    agent_name: impl Fn(&str) -> Option<String>,
    issue_label: impl Fn(&str) -> String,
) -> IssueTimeline {
    let mut out = vec![Milestone {
        at: issue.created_at,
        kind: MilestoneKind::Opened,
        who: None,
        text: t("server.issue.timeline.opened", &[]),
        said: None,
        run: None,
        fix: None,
    }];
    let last_done = runs.iter().rposition(|r| r.ended_at.is_some());
    for (i, r) in runs.iter().enumerate() {
        let who = session_name(&r.session);
        let draft = r.triggered_by.kind == RunTriggerKind::Refine;
        let first = !runs[..i].iter().any(|x| x.triggered_by.kind != RunTriggerKind::Refine);
        out.push(Milestone {
            at: r.started_at,
            kind: MilestoneKind::Started,
            who: who.clone(),
            text: start_words(&r.triggered_by, first),
            said: None,
            run: Some(r.id.clone()),
            fix: None,
        });
        let (Some(ended), Some(outcome)) = (r.ended_at, r.outcome) else { continue };
        let summary_said = Some(plain_text(&r.summary)).filter(|s| !s.is_empty());
        let (kind, text, said, fix) = match outcome {
            Outcome::Completed if Some(i) == last_done && !issue.questions.is_empty() => {
                let questions: Vec<&str> = issue.questions.iter().map(|q| q.question.as_str()).collect();
                (
                    MilestoneKind::Asked,
                    t("server.issue.timeline.asked", &[("questions", questions.join(" / ").into())]),
                    None,
                    None,
                )
            }
            Outcome::Completed if draft => (MilestoneKind::Refined, t("server.issue.timeline.refined", &[]), summary_said, None),
            Outcome::Completed => (MilestoneKind::Reported, t("server.issue.timeline.reported", &[]), summary_said, None),
            Outcome::Failed => (MilestoneKind::Failed, t("shared.outcome.failed", &[]), summary_said, r.fix),
            Outcome::Interrupted => (MilestoneKind::Stopped, t("shared.outcome.interrupted", &[]), summary_said, r.fix),
        };
        out.push(Milestone {
            at: ended,
            kind,
            who,
            text,
            said,
            run: Some(r.id.clone()),
            fix,
        });
    }
    let mut sent_back: Vec<(i64, Vec<String>)> = Vec::new();
    for f in &issue.findings {
        match sent_back.iter_mut().find(|(at, _)| *at == f.at) {
            Some((_, lines)) => lines.push(f.text.clone()),
            None => sent_back.push((f.at, vec![f.text.clone()])),
        }
    }
    let separator = t("server.issue.timeline.rejectedSeparator", &[]);
    for (at, lines) in sent_back {
        out.push(Milestone {
            at,
            kind: MilestoneKind::Rejected,
            who: None,
            text: t("server.issue.timeline.rejected", &[("lines", lines.join(&separator).into())]),
            said: None,
            run: None,
            fix: None,
        });
    }
    if let Some(at) = issue.reviewed_at {
        out.push(Milestone {
            at,
            kind: MilestoneKind::Accepted,
            who: None,
            text: t("server.issue.timeline.accepted", &[]),
            said: None,
            run: None,
            fix: None,
        });
    }
    let mut has_closed_activity_at_close = false;
    for act in activities {
        if let IssueActivityPayload::StatusChanged { to, .. } = &act.payload
            && to.is_closed()
            && issue.closed_at == Some(act.created_at)
        {
            has_closed_activity_at_close = true;
            out.push(Milestone {
                at: act.created_at,
                kind: MilestoneKind::Closed,
                who: actor_display(&act.actor, &agent_name),
                text: closed_text(issue),
                said: None,
                run: None,
                fix: None,
            });
            continue;
        }
        let text = format_activity_payload(&act.payload, &agent_name, &issue_label);
        if text.is_empty() {
            continue;
        }
        out.push(Milestone {
            at: act.created_at,
            kind: act.payload.milestone_kind(),
            who: actor_display(&act.actor, &agent_name),
            text,
            said: None,
            run: None,
            fix: None,
        });
    }
    if let Some(at) = issue.closed_at
        && !has_closed_activity_at_close
    {
        out.push(Milestone {
            at,
            kind: MilestoneKind::Closed,
            who: None,
            text: closed_text(issue),
            said: None,
            run: None,
            fix: None,
        });
    }
    // Oldest first; at the same moment, preserve earlier story step first.
    let mut indexed: Vec<(usize, Milestone)> = out.into_iter().enumerate().collect();
    indexed.sort_by(|a, b| a.1.at.cmp(&b.1.at).then(a.0.cmp(&b.0)));
    let spent = runs.iter().filter_map(|r| r.spent.as_ref()).fold(None::<Spent>, |sum, s| {
        let cny = match (s.cny, sum.as_ref().and_then(|x| x.cny)) {
            (None, before) => before,
            (Some(c), before) => Some(JsNumber(before.map(|b| b.0).unwrap_or(0.0) + c.0)),
        };
        Some(Spent {
            tokens: sum.map(|x| x.tokens).unwrap_or(0) + s.tokens,
            cny,
        })
    });
    IssueTimeline {
        milestones: indexed.into_iter().map(|(_, m)| m).collect(),
        spent,
    }
}

/// Minimum number of consecutive quiet milestones on the same day before collapsing into a fold row.
pub const QUIET_MILESTONE_FOLD_MIN: usize = 3;

/// Routine progress milestones and property updates render as one quiet line and fold when consecutive.
pub fn is_quiet_milestone_kind(kind: MilestoneKind) -> bool {
    match kind {
        MilestoneKind::Opened
        | MilestoneKind::Refined
        | MilestoneKind::Started
        | MilestoneKind::Accepted
        | MilestoneKind::Closed
        | MilestoneKind::Stopped
        | MilestoneKind::StatusChanged
        | MilestoneKind::DatesChanged
        | MilestoneKind::AssigneeChanged
        | MilestoneKind::OwnerChanged
        | MilestoneKind::PriorityChanged
        | MilestoneKind::TagsChanged
        | MilestoneKind::ParentChanged
        | MilestoneKind::DependenciesChanged
        | MilestoneKind::RelationsChanged
        | MilestoneKind::TitleChanged
        | MilestoneKind::RepoChanged
        | MilestoneKind::MentionDispatched => true,
        MilestoneKind::Reported | MilestoneKind::Asked | MilestoneKind::Failed | MilestoneKind::Rejected => false,
    }
}

/// Whether one activity entry qualifies as a foldable quiet milestone.
pub fn is_quiet_activity_entry(entry: &ActivityFoldEntry) -> bool {
    !entry.is_message && entry.milestone_kind.is_some_and(is_quiet_milestone_kind) && !entry.has_said && !entry.attach_run_steps
}

/// Groups merged issue activity entries by `day_key`, filters to messages when `comments_only` is set, and collapses
/// runs of `QUIET_MILESTONE_FOLD_MIN` (3+) consecutive quiet milestones unless their fold key is in `expanded`.
pub fn fold_activity(entries: &[ActivityFoldEntry], comments_only: bool, expanded: &[String]) -> Vec<ActivityFoldRow> {
    let mut rows: Vec<ActivityFoldRow> = Vec::new();
    let mut day: Option<&str> = None;
    let mut run: Vec<(u32, &ActivityFoldEntry)> = Vec::new();

    let flush = |run: &mut Vec<(u32, &ActivityFoldEntry)>, rows: &mut Vec<ActivityFoldRow>| {
        if run.is_empty() {
            return;
        }
        let fold_key = format!("fold:{}", run[0].1.key);
        if run.len() >= QUIET_MILESTONE_FOLD_MIN && !expanded.iter().any(|k| k == &fold_key) {
            rows.push(ActivityFoldRow::Fold {
                key: fold_key,
                indices: run.iter().map(|(idx, _)| *idx).collect(),
            });
        } else {
            for (idx, entry) in run.iter() {
                rows.push(ActivityFoldRow::Item {
                    key: entry.key.clone(),
                    index: *idx,
                    quiet: true,
                });
            }
        }
        run.clear();
    };

    for (raw_idx, entry) in entries.iter().enumerate() {
        if comments_only && !entry.is_message {
            continue;
        }
        let Ok(index) = u32::try_from(raw_idx) else {
            break;
        };
        if day != Some(entry.day_key.as_str()) {
            flush(&mut run, &mut rows);
            day = Some(entry.day_key.as_str());
            rows.push(ActivityFoldRow::Day {
                key: format!("day:{}", entry.day_key),
                at: entry.at,
            });
        }
        if is_quiet_activity_entry(entry) {
            run.push((index, entry));
            continue;
        }
        flush(&mut run, &mut rows);
        rows.push(ActivityFoldRow::Item {
            key: entry.key.clone(),
            index,
            quiet: false,
        });
    }
    flush(&mut run, &mut rows);
    rows
}

#[cfg(test)]
mod tests {
    use super::*;

    fn make_run(id: &str, trigger: RunTriggerKind, started_at: i64, ended_at: Option<i64>, outcome: Option<Outcome>, summary: &str) -> Run {
        Run {
            needs_reconciliation: false,
            id: id.to_string(),
            session: "s1".into(),
            subagents: None,
            triggered_by: RunTrigger {
                kind: trigger,
                message: None,
                channel: None,
                cron: None,
                missed: None,
            },
            heard: vec![],
            started_at,
            ended_at,
            outcome,
            summary: summary.to_string(),
            spent: None,
            fix: None,
        }
    }

    #[test]
    fn brief_helpers_split_cure_and_format_findings() {
        assert_eq!(issue_words("  \n ", "ignored"), None);
        let (title, desc) = issue_words("Short title\nExtra line", "Body").unwrap();
        assert_eq!(title, "Short title");
        assert_eq!(desc, "Extra line\n\nBody");

        let long_first = "word ".repeat(30);
        let (cut_title, full_desc) = issue_words(&long_first, "More").unwrap();
        assert!(cut_title.ends_with('…'));
        assert!(full_desc.contains("More") && full_desc.contains("word"));

        assert_eq!(findings_of("  one \n\n two  "), vec!["one", "two"]);
        assert_eq!(cure_words(&cure_words("test failed")), cure_words("test failed"));
        let failed = failed_text(
            &[
                Finding {
                    id: "f1".into(),
                    at: 1,
                    text: "fix A".into(),
                    resolved: false,
                },
                Finding {
                    id: "f2".into(),
                    at: 2,
                    text: "already ok".into(),
                    resolved: true,
                },
            ],
            "please verify",
        );
        assert!(failed.contains("1. fix A") && !failed.contains("already ok") && failed.contains("please verify"));
    }

    #[test]
    fn milestones_emit_chronological_oldest_first_with_run_and_separated_said() {
        let mut issue = Issue::new("i1", 1, "Fix auth", 100);
        issue.findings = vec![Finding {
            id: "f1".into(),
            at: 250,
            text: "Add edge test".into(),
            resolved: true,
        }];
        issue.reviewed_at = Some(400);
        issue.closed_at = Some(400);
        issue.status = IssueStatus::Done;
        issue.delivered = Some(Landing::Merged);

        let mut r1 = make_run("r1", RunTriggerKind::Refine, 110, Some(150), Some(Outcome::Completed), "**Drafted** scope");
        r1.spent = Some(Spent {
            tokens: 100,
            cny: Some(JsNumber(0.10)),
        });
        let mut r2 = make_run("r2", RunTriggerKind::Issue, 200, Some(240), Some(Outcome::Completed), "Fixed `auth.rs`");
        r2.spent = Some(Spent {
            tokens: 250,
            cny: Some(JsNumber(0.25)),
        });
        let r3 = make_run("r3", RunTriggerKind::Comment, 300, Some(350), Some(Outcome::Failed), "Test **failed**");
        let r4 = make_run("r4", RunTriggerKind::Runtime, 360, None, None, "");

        let tl = milestones_of(&issue, &[r1, r2, r3, r4], &[], |_| Some("helper".into()), |_| None, |id| id.to_owned());
        let kinds: Vec<MilestoneKind> = tl.milestones.iter().map(|m| m.kind).collect();
        assert_eq!(
            kinds,
            vec![
                MilestoneKind::Opened,
                MilestoneKind::Started,
                MilestoneKind::Refined,
                MilestoneKind::Started,
                MilestoneKind::Reported,
                MilestoneKind::Rejected,
                MilestoneKind::Started,
                MilestoneKind::Failed,
                MilestoneKind::Started,
                MilestoneKind::Accepted,
                MilestoneKind::Closed,
            ]
        );
        assert!(tl.milestones.windows(2).all(|w| w[0].at <= w[1].at));
        assert_eq!(tl.milestones[0].run, None);
        assert_eq!(tl.milestones[1].run.as_deref(), Some("r1"));
        assert_eq!(tl.milestones[2].run.as_deref(), Some("r1"));
        assert_eq!(tl.milestones[2].said.as_deref(), Some("Drafted scope"));
        assert!(!tl.milestones[2].text.contains("Drafted scope"));
        assert_eq!(tl.milestones[4].said.as_deref(), Some("Fixed auth.rs"));
        assert_eq!(tl.milestones[6].kind, MilestoneKind::Started);
        assert_eq!(tl.milestones[6].run.as_deref(), Some("r3"));
        assert_eq!(tl.milestones[7].kind, MilestoneKind::Failed);
        assert_eq!(tl.milestones[7].said.as_deref(), Some("Test failed"));
        assert_eq!(tl.milestones[8].kind, MilestoneKind::Started);
        assert_eq!(tl.milestones[8].run.as_deref(), Some("r4"));
        assert_eq!(tl.milestones[9].run, None);
        assert_eq!(tl.milestones[10].run, None);

        let spent = tl.spent.expect("spent should sum across runs");
        assert_eq!(spent.tokens, 350);
        assert!((spent.cny.unwrap().0 - 0.35).abs() < 1e-6);
    }

    #[test]
    fn milestones_asking_omits_said_and_same_timestamp_keeps_story_order() {
        let mut issue = Issue::new("i2", 2, "Pick port", 100);
        issue.questions = vec![Question {
            question: "Which port?".into(),
            options: vec!["8080".into(), "8790".into()],
        }];
        let r1 = make_run(
            "r1",
            RunTriggerKind::Issue,
            100,
            Some(100),
            Some(Outcome::Completed),
            "Ask the user: Which port?",
        );
        let tl = milestones_of(&issue, &[r1], &[], |_| None, |_| None, |id| id.to_owned());
        let kinds: Vec<MilestoneKind> = tl.milestones.iter().map(|m| m.kind).collect();
        assert_eq!(kinds, vec![MilestoneKind::Opened, MilestoneKind::Started, MilestoneKind::Asked]);
        assert_eq!(tl.milestones[2].said, None);
        assert_eq!(tl.milestones[2].run.as_deref(), Some("r1"));
        assert!(tl.milestones[2].text.contains("Which port?"));
    }

    fn make_fold_milestone(key: &str, at: i64, day_key: &str, kind: MilestoneKind, has_said: bool, attach_run_steps: bool) -> ActivityFoldEntry {
        ActivityFoldEntry {
            key: key.to_owned(),
            at,
            day_key: day_key.to_owned(),
            is_message: false,
            milestone_kind: Some(kind),
            has_said,
            attach_run_steps,
        }
    }

    fn make_fold_message(key: &str, at: i64, day_key: &str) -> ActivityFoldEntry {
        ActivityFoldEntry {
            key: key.to_owned(),
            at,
            day_key: day_key.to_owned(),
            is_message: true,
            milestone_kind: None,
            has_said: false,
            attach_run_steps: false,
        }
    }

    #[test]
    fn fold_activity_adds_day_headers_folds_quiet_runs_and_filters_comments() {
        let entries = vec![
            make_fold_milestone("ms:opened:0", 1_000, "2026-11-26", MilestoneKind::Opened, false, false),
            make_fold_milestone("ms:started:0", 2_000, "2026-11-26", MilestoneKind::Started, false, false),
            make_fold_milestone("ms:accepted:0", 3_000, "2026-11-26", MilestoneKind::Accepted, false, false),
            make_fold_milestone("ms:asked:0", 4_000, "2026-11-26", MilestoneKind::Asked, false, false),
            make_fold_milestone("ms:closed:0", 100_000, "2026-11-27", MilestoneKind::Closed, false, false),
            make_fold_message("msg:m1", 101_000, "2026-11-27"),
        ];

        let rows = fold_activity(&entries, false, &[]);
        assert_eq!(
            rows,
            vec![
                ActivityFoldRow::Day {
                    key: "day:2026-11-26".to_owned(),
                    at: 1_000,
                },
                ActivityFoldRow::Fold {
                    key: "fold:ms:opened:0".to_owned(),
                    indices: vec![0, 1, 2],
                },
                ActivityFoldRow::Item {
                    key: "ms:asked:0".to_owned(),
                    index: 3,
                    quiet: false,
                },
                ActivityFoldRow::Day {
                    key: "day:2026-11-27".to_owned(),
                    at: 100_000,
                },
                ActivityFoldRow::Item {
                    key: "ms:closed:0".to_owned(),
                    index: 4,
                    quiet: true,
                },
                ActivityFoldRow::Item {
                    key: "msg:m1".to_owned(),
                    index: 5,
                    quiet: false,
                },
            ]
        );

        let expanded = fold_activity(&entries, false, &["fold:ms:opened:0".to_owned()]);
        let quiet_count = expanded.iter().filter(|r| matches!(r, ActivityFoldRow::Item { quiet: true, .. })).count();
        assert_eq!(quiet_count, 4);

        let comments = fold_activity(&entries, true, &[]);
        assert_eq!(
            comments,
            vec![
                ActivityFoldRow::Day {
                    key: "day:2026-11-27".to_owned(),
                    at: 101_000,
                },
                ActivityFoldRow::Item {
                    key: "msg:m1".to_owned(),
                    index: 5,
                    quiet: false,
                },
            ]
        );
    }

    #[test]
    fn fold_activity_respects_quiet_thresholds_said_run_steps_and_day_breaks() {
        for kind in [
            MilestoneKind::Opened,
            MilestoneKind::Refined,
            MilestoneKind::Started,
            MilestoneKind::Accepted,
            MilestoneKind::Closed,
            MilestoneKind::Stopped,
            MilestoneKind::StatusChanged,
            MilestoneKind::DatesChanged,
            MilestoneKind::AssigneeChanged,
            MilestoneKind::OwnerChanged,
            MilestoneKind::PriorityChanged,
            MilestoneKind::TagsChanged,
            MilestoneKind::ParentChanged,
            MilestoneKind::DependenciesChanged,
            MilestoneKind::RelationsChanged,
            MilestoneKind::TitleChanged,
            MilestoneKind::RepoChanged,
            MilestoneKind::MentionDispatched,
        ] {
            assert!(is_quiet_milestone_kind(kind), "{kind:?} should be quiet");
        }
        for kind in [MilestoneKind::Reported, MilestoneKind::Asked, MilestoneKind::Failed, MilestoneKind::Rejected] {
            assert!(!is_quiet_milestone_kind(kind), "{kind:?} should not be quiet");
        }

        // Two quiet milestones do not fold; a quiet kind with `has_said` or `attach_run_steps` breaks the run.
        let entries = vec![
            make_fold_milestone("ms:1", 10, "2026-11-26", MilestoneKind::Opened, false, false),
            make_fold_milestone("ms:2", 20, "2026-11-26", MilestoneKind::Refined, false, false),
            make_fold_milestone("ms:3", 30, "2026-11-26", MilestoneKind::Started, true, false),
            make_fold_milestone("ms:4", 40, "2026-11-26", MilestoneKind::Stopped, false, true),
            make_fold_milestone("ms:5", 50, "2026-11-26", MilestoneKind::Accepted, false, false),
            make_fold_milestone("ms:6", 60, "2026-11-27", MilestoneKind::Closed, false, false),
            make_fold_milestone("ms:7", 70, "2026-11-27", MilestoneKind::Stopped, false, false),
        ];
        let rows = fold_activity(&entries, false, &[]);
        assert!(rows.iter().all(|r| !matches!(r, ActivityFoldRow::Fold { .. })));
        assert!(matches!(rows[1], ActivityFoldRow::Item { index: 0, quiet: true, .. }));
        assert!(matches!(rows[2], ActivityFoldRow::Item { index: 1, quiet: true, .. }));
        assert!(matches!(rows[3], ActivityFoldRow::Item { index: 2, quiet: false, .. }));
        assert!(matches!(rows[4], ActivityFoldRow::Item { index: 3, quiet: false, .. }));
        assert!(matches!(rows[5], ActivityFoldRow::Item { index: 4, quiet: true, .. }));
        assert!(matches!(rows[6], ActivityFoldRow::Day { at: 60, .. }));
    }

    #[test]
    fn diff_and_project_issue_activities_into_milestones() {
        let was = Issue::new("i10", 10, "Old title", 1_000);
        let mut now = was.clone();
        now.status = IssueStatus::Todo;
        now.start_at = Some(JsNumber(1_760_000_000_000.0));
        now.due_at = Some(JsNumber(1_760_500_000_000.0));
        now.priority = Priority::High;
        now.tags = vec!["backend".into(), "urgent".into()];
        now.parent = Some("i2".into());
        now.blocked_by = vec!["i3".into()];
        now.relations = vec![IssueRelation {
            kind: IssueRelationKind::Related,
            issue: "i4".into(),
        }];
        now.assignments.push(Assignment {
            id: "i10-a1".into(),
            issue: "i10".into(),
            agent: "coder".into(),
            assigned_at: 2_000,
            ended_at: None,
            executions: vec![],
        });
        now.owner = Some(ActorRef::Agent { id: "lead".into() });
        now.title = "New title".into();
        now.repo = Some("vibevalley".into());

        let mut seq = 0;
        let activities = diff_issue_activities(&was, &now, ActorRef::self_user(), 2_000, || {
            seq += 1;
            format!("act_{seq}")
        });
        assert_eq!(activities.len(), 12);

        let tl = milestones_of(
            &now,
            &[],
            &activities,
            |_| None,
            |id| match id {
                "coder" => Some("Coder".into()),
                "lead" => Some("Lead".into()),
                _ => None,
            },
            |id| format!("#{}", id.trim_start_matches('i')),
        );
        // Opened + 12 property/status activities
        assert_eq!(tl.milestones.len(), 13);
        assert_eq!(tl.milestones[0].kind, MilestoneKind::Opened);
        let kinds: Vec<MilestoneKind> = tl.milestones[1..].iter().map(|m| m.kind).collect();
        assert_eq!(
            kinds,
            vec![
                MilestoneKind::StatusChanged,
                MilestoneKind::DatesChanged,
                MilestoneKind::DatesChanged,
                MilestoneKind::AssigneeChanged,
                MilestoneKind::OwnerChanged,
                MilestoneKind::PriorityChanged,
                MilestoneKind::TagsChanged,
                MilestoneKind::ParentChanged,
                MilestoneKind::DependenciesChanged,
                MilestoneKind::RelationsChanged,
                MilestoneKind::TitleChanged,
                MilestoneKind::RepoChanged,
            ]
        );
        assert!(tl.milestones.iter().any(|m| m.kind == MilestoneKind::ParentChanged && m.text.contains("#2")));
        assert!(
            tl.milestones
                .iter()
                .any(|m| m.kind == MilestoneKind::DependenciesChanged && m.text.contains("#3"))
        );
        assert!(tl.milestones.iter().any(|m| m.kind == MilestoneKind::RelationsChanged && m.text.contains("#4")));
        assert!(
            tl.milestones
                .iter()
                .any(|m| m.kind == MilestoneKind::AssigneeChanged && m.text.contains("Coder"))
        );
        assert!(tl.milestones.iter().any(|m| m.kind == MilestoneKind::OwnerChanged && m.text.contains("Lead")));
    }
}
