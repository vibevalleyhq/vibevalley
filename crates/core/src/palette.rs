//! Command palette entity search and ranking (issues, notes, and agent runs).
//!
//! Moves per-keystroke full-collection filtering, Chinese pinyin matching, and multi-key sorting
//! off the JS UI thread into pure Rust.

use std::collections::HashMap;

use vibevalley_protocol::{ExecutionPolicy, Issue, Note, NoteType, Phase, PhaseView, Session, SessionView};

/// Ranked palette matches across issues, notes, and runs for a single query.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct PaletteRanking {
    /// Indices into the input `issues` slice, best first.
    pub issue_indices: Vec<u32>,
    /// Indices into the input `notes` slice, best first.
    pub note_indices: Vec<u32>,
    /// Session IDs across merged `sessions` + `live_sessions`, best first.
    pub run_ids: Vec<String>,
}

fn matches_all_words<'a>(words: &[&str], fields: impl IntoIterator<Item = &'a str>, spelled: &impl Fn(&str, &str) -> bool) -> bool {
    if words.is_empty() {
        return true;
    }
    let present: Vec<&str> = fields.into_iter().filter(|f| !f.is_empty()).collect();
    words.iter().all(|w| present.iter().any(|field| spelled(field, w)))
}

fn note_type_key(nt: NoteType) -> &'static str {
    match nt {
        NoteType::Doc => "doc",
        NoteType::Base => "base",
        NoteType::Canvas => "canvas",
        NoteType::Media => "media",
    }
}

fn note_type_localized(nt: NoteType) -> &'static str {
    match nt {
        NoteType::Doc => "块文档",
        NoteType::Base => "多维库",
        NoteType::Canvas => "自由画布",
        NoteType::Media => "媒体记录",
    }
}

fn policy_repo(policy: &ExecutionPolicy) -> Option<&str> {
    match policy {
        ExecutionPolicy::DirectCwd { repo, .. } => repo.as_deref(),
        ExecutionPolicy::SandboxDir => None,
    }
}

fn single_line_first(raw: &str) -> &str {
    raw.lines().map(str::trim).find(|l| !l.is_empty()).unwrap_or("")
}

struct MergedRun<'a> {
    id: &'a str,
    name: &'a str,
    profile: Option<&'a str>,
    runtime: &'a str,
    repo: Option<&'a str>,
    brief: &'a str,
    working: bool,
    activity_at: i64,
}

fn session_activity(phase: &Phase, last_run_at: Option<i64>, hired_at: i64) -> (bool, i64) {
    match phase {
        Phase::Working(w) => (true, w.since),
        Phase::Closed(c) => (false, c.at),
        Phase::Resting(_) | Phase::Done(_) | Phase::Failed(_) => (false, last_run_at.unwrap_or(hired_at)),
    }
}

fn session_view_activity(phase: &PhaseView, last_run_at: Option<i64>, hired_at: i64) -> (bool, i64) {
    match phase {
        PhaseView::Working(w) => (true, w.since),
        PhaseView::Closed(c) => (false, c.at),
        PhaseView::Resting(_) | PhaseView::Done(_) | PhaseView::Failed(_) => (false, last_run_at.unwrap_or(hired_at)),
    }
}

/// Filters and ranks issues, notes, and runs for the workspace command palette.
pub fn rank_palette_entities(
    issues: &[Issue],
    notes: &[Note],
    sessions: &[Session],
    live_sessions: &[SessionView],
    query: &str,
    max: usize,
    spelled: impl Fn(&str, &str) -> bool,
) -> PaletteRanking {
    let q_lower = query.trim().to_lowercase();
    if q_lower.is_empty() || max == 0 {
        return PaletteRanking::default();
    }
    let words: Vec<&str> = q_lower.split_whitespace().collect();

    // 1. Issues: exact `#N`/`N` first, open before closed, highest number first.
    let mut issue_indices: Vec<u32> = (0..issues.len() as u32)
        .filter(|&idx| {
            let issue = &issues[idx as usize];
            let num_str = issue.number.to_string();
            let hash_num = format!("#{num_str}");
            let mut fields: Vec<&str> = Vec::with_capacity(7 + issue.tags.len());
            fields.push(&hash_num);
            fields.push(&num_str);
            fields.push(&issue.title);
            fields.push(&issue.id);
            if let Some(repo) = issue.repo.as_deref() {
                fields.push(repo);
            }
            fields.push(issue.status.as_str());
            fields.push(issue.stage.state.as_str());
            for tag in &issue.tags {
                fields.push(tag.as_str());
            }
            matches_all_words(&words, fields, &spelled)
        })
        .collect();
    issue_indices.sort_by(|&a, &b| {
        let (ia, ib) = (&issues[a as usize], &issues[b as usize]);
        let exact = |n: i64| -> u8 {
            let s = n.to_string();
            u8::from(!(q_lower == s || q_lower.strip_prefix('#') == Some(s.as_str())))
        };
        exact(ia.number)
            .cmp(&exact(ib.number))
            .then_with(|| u8::from(ia.status.is_closed()).cmp(&u8::from(ib.status.is_closed())))
            .then_with(|| ib.number.cmp(&ia.number))
    });
    issue_indices.truncate(max);

    // 2. Notes: title hit first, newest `updated` first.
    let mut note_indices: Vec<u32> = (0..notes.len() as u32)
        .filter(|&idx| {
            let note = &notes[idx as usize];
            let fields = [
                note.title.as_str(),
                note_type_key(note.note_type),
                note_type_localized(note.note_type),
                note.by_name.as_str(),
                note.id.as_str(),
            ];
            matches_all_words(&words, fields, &spelled)
        })
        .collect();
    note_indices.sort_by(|&a, &b| {
        let (na, nb) = (&notes[a as usize], &notes[b as usize]);
        let title_rank = |title: &str| u8::from(!spelled(title, &q_lower));
        title_rank(&na.title).cmp(&title_rank(&nb.title)).then_with(|| nb.updated.cmp(&na.updated))
    });
    note_indices.truncate(max);

    // 3. Runs: merge `sessions` with `live_sessions` (live wins on same id), working first, newest activity first.
    let mut issue_by_session: HashMap<&str, &Issue> = HashMap::new();
    for issue in issues {
        for sid in &issue.sessions {
            issue_by_session.insert(sid.as_str(), issue);
        }
    }
    let mut merged: HashMap<&str, MergedRun<'_>> = HashMap::with_capacity(sessions.len() + live_sessions.len());
    for s in sessions {
        let (working, activity_at) = session_activity(&s.phase, s.last_run.as_ref().map(|r| r.at), s.hired_at);
        merged.insert(
            s.id.as_str(),
            MergedRun {
                id: s.id.as_str(),
                name: s.name.as_str(),
                profile: s.profile.as_deref(),
                runtime: s.runtime.as_str(),
                repo: policy_repo(&s.policy),
                brief: single_line_first(&s.brief),
                working,
                activity_at,
            },
        );
    }
    for s in live_sessions {
        let (working, activity_at) = session_view_activity(&s.phase, s.last_run.as_ref().map(|r| r.at), s.hired_at);
        merged.insert(
            s.id.as_str(),
            MergedRun {
                id: s.id.as_str(),
                name: s.name.as_str(),
                profile: s.profile.as_deref(),
                runtime: s.runtime.as_str(),
                repo: policy_repo(&s.policy),
                brief: single_line_first(&s.brief),
                working,
                activity_at,
            },
        );
    }

    let mut matched_runs: Vec<MergedRun<'_>> = merged
        .into_values()
        .filter(|r| {
            let linked = issue_by_session.get(r.id).copied();
            let linked_num = linked.map(|i| format!("#{}", i.number));
            let mut fields: Vec<&str> = Vec::with_capacity(8);
            fields.push(r.id);
            fields.push(r.name);
            if let Some(p) = r.profile {
                fields.push(p);
            }
            fields.push(r.runtime);
            if let Some(repo) = r.repo {
                fields.push(repo);
            }
            fields.push(r.brief);
            if let Some(ref num) = linked_num {
                fields.push(num.as_str());
            }
            if let Some(i) = linked {
                fields.push(i.title.as_str());
            }
            matches_all_words(&words, fields, &spelled)
        })
        .collect();
    matched_runs.sort_by(|a, b| {
        u8::from(!a.working)
            .cmp(&u8::from(!b.working))
            .then_with(|| b.activity_at.cmp(&a.activity_at))
            .then_with(|| a.id.cmp(b.id))
    });
    matched_runs.truncate(max);

    PaletteRanking {
        issue_indices,
        note_indices,
        run_ids: matched_runs.into_iter().map(|r| r.id.to_owned()).collect(),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;
    use vibevalley_protocol::{IssueStatus, PhaseResting, SessionController, SessionPermissionMode};

    fn dummy_issue(id: &str, number: i64, title: &str, status: IssueStatus) -> Issue {
        serde_json::from_value(json!({
            "id": id,
            "number": number,
            "title": title,
            "description": "",
            "mandate": vibevalley_protocol::IssueMandate::explicit("t1", false),
            "repo": "vibevalley",
            "assignments": [],
            "blockedBy": [],
            "status": status,
            "priority": "medium",
            "moves": [],
            "deliver": "pull_request",
            "findings": [],
            "questions": [],
            "stage": { "state": "queued", "acts": [] },
            "tags": [],
            "bodyNoteId": "n_body",
            "createdAt": 0,
            "rank": 0,
        }))
        .expect("valid test Issue")
    }

    fn dummy_note(id: &str, title: &str, updated: i64) -> Note {
        Note {
            id: id.into(),
            title: title.into(),
            note_type: NoteType::Doc,
            parent_id: None,
            sort_order: 0,
            in_tree: None,
            by: "u1".into(),
            by_name: "Alice".into(),
            version: 1,
            seq: 1,
            versions: Vec::new(),
            at: updated,
            updated,
            cover: None,
            preview: None,
        }
    }

    #[test]
    fn ranks_exact_issue_number_open_first_and_title_hit_notes() {
        let issues = vec![
            dummy_issue("i1", 12, "Old closed #12", IssueStatus::Done),
            dummy_issue("i2", 120, "Open #120 mention", IssueStatus::Backlog),
            dummy_issue("i3", 42, "Open #42", IssueStatus::InProgress),
        ];
        let notes = vec![dummy_note("n1", "Meeting 12", 100), dummy_note("n2", "Unrelated", 500)];
        let sessions = vec![Session {
            id: "s1".into(),
            controller: SessionController::User,
            role: None,
            subject: None,
            mode: Some(vibevalley_protocol::SessionMode::Interactive),
            name: "Fix #12".into(),
            profile: Some("claude".into()),
            runtime: "claude".into(),
            brief: "Investigate 12".into(),
            cwd: None,
            policy: ExecutionPolicy::DirectCwd {
                repo: Some("vibevalley".into()),
                permission_mode: SessionPermissionMode::default(),
            },
            bindings: Vec::new(),
            hired_at: 100,
            runs: 1,
            last_run: None,
            spent: None,
            subagents: None,
            tool_connections: None,
            telemetry: None,
            machine: None,
            phase: Phase::Resting(PhaseResting {}),
        }];

        let res = rank_palette_entities(&issues, &notes, &sessions, &[], "12", 12, |text, q| text.to_lowercase().contains(q));
        assert_eq!(res.issue_indices, vec![0, 1]);
        assert_eq!(res.note_indices, vec![0]);
        assert_eq!(res.run_ids, vec!["s1"]);
    }
}
