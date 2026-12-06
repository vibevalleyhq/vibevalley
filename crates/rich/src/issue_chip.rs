//! The issues Markdown `#12` references draw as chips: status dot, number and short title, the full title and status on
//! hover. The host hands the board's issues to [`set_directory`] (`VvCore.setIssueDirectory`); renderers read them back
//! by number and redraw when the returned revision changes.

use std::collections::HashMap;
use std::sync::atomic::{AtomicU32, Ordering};
use std::sync::{LazyLock, RwLock};

use vibevalley_protocol::{Issue, IssueStatus};

/// Characters of a title a chip shows before it trails off.
pub const SHORT_TITLE_CHARS: usize = 18;

/// What a `#N` chip shows for one issue.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct IssueChip {
    pub status: IssueStatus,
    pub title: String,
}

impl IssueChip {
    /// The title cut to [`SHORT_TITLE_CHARS`], with an ellipsis when it was longer.
    pub fn short_title(&self) -> String {
        let trimmed = self.title.trim();
        if trimmed.chars().count() <= SHORT_TITLE_CHARS {
            return trimmed.to_string();
        }
        let cut: String = trimmed.chars().take(SHORT_TITLE_CHARS).collect();
        format!("{}…", cut.trim_end())
    }
}

static DIRECTORY: LazyLock<RwLock<HashMap<u32, IssueChip>>> = LazyLock::new(|| RwLock::new(HashMap::new()));
static REVISION: AtomicU32 = AtomicU32::new(0);

/// Replaces the issues chips are drawn from; returns the new revision (unchanged when nothing changed).
pub fn set_directory(issues: &[Issue]) -> u32 {
    let next: HashMap<u32, IssueChip> = issues
        .iter()
        .filter_map(|issue| {
            u32::try_from(issue.number).ok().map(|n| {
                (
                    n,
                    IssueChip {
                        status: issue.status,
                        title: issue.title.clone(),
                    },
                )
            })
        })
        .collect();
    let mut dir = DIRECTORY.write().unwrap_or_else(|p| p.into_inner());
    if *dir == next {
        return REVISION.load(Ordering::Acquire);
    }
    *dir = next;
    REVISION.fetch_add(1, Ordering::AcqRel) + 1
}

/// Current directory revision; increments only when the chip map changes.
pub fn revision() -> u32 {
    REVISION.load(Ordering::Acquire)
}

/// The chip for issue `number`, if the directory has it.
pub fn chip(number: u32) -> Option<IssueChip> {
    DIRECTORY.read().unwrap_or_else(|p| p.into_inner()).get(&number).cloned()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_long_title_trails_off_and_a_short_one_stays_whole() {
        let long = IssueChip {
            status: IssueStatus::Todo,
            title: "网关 OAuth2 PKCE 令牌轮换与多租户隔离".into(),
        };
        assert_eq!(long.short_title(), "网关 OAuth2 PKCE 令牌轮…");
        let short = IssueChip {
            status: IssueStatus::Done,
            title: " Fix login ".into(),
        };
        assert_eq!(short.short_title(), "Fix login");
    }

    #[test]
    fn the_directory_answers_by_number_and_its_revision_moves_only_on_change() {
        let issue: Issue = serde_json::from_value(serde_json::json!({
            "id": "i7", "number": 7, "title": "Fix login timeout", "description": "", "status": "in_progress",
            "mandate": { "strength": "explicit", "maxBotReviewRounds": 0, "autoSubmitPr": false },
            "moves": [], "priority": "medium", "deliver": "change", "criteria": [], "checks": [], "questions": [], "findings": [],
            "assignments": [], "blockedBy": [], "createdAt": 0, "stage": { "state": "working", "acts": [] }, "bodyNoteId": "note_i7", "seq": 1
        }))
        .expect("an issue");
        let first = set_directory(std::slice::from_ref(&issue));
        assert_eq!(set_directory(std::slice::from_ref(&issue)), first);
        assert_eq!(
            chip(7),
            Some(IssueChip {
                status: IssueStatus::InProgress,
                title: "Fix login timeout".into()
            })
        );
        assert_eq!(chip(8), None);
        assert!(set_directory(&[]) > first);
        assert_eq!(chip(7), None);
    }
}
