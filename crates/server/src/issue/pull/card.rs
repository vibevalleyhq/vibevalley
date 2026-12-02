//! `issue.github.list`: the GitHub pull requests and issues an issue delivered or mentions, filled in by `gh`.

use serde::Deserialize;
use vibevalley_core::github::{github_state_of, issue_github_refs};
use vibevalley_protocol::{ApiError, GitHubChecks, GitHubRef, GitHubRefKind};

use super::publish::HostRunner;
use super::service::Pull;
use super::snapshot::{FAILED_CHECKS, RawCheck};

/// Cards past this are shown as their links only, so one busy issue cannot fan out into many `gh` calls.
const FILLED_CARDS: usize = 8;

#[derive(Deserialize)]
struct RawAuthor {
    #[serde(default)]
    login: String,
}

#[derive(Deserialize)]
struct RawLabel {
    #[serde(default)]
    name: String,
}

/// `gh pr view --json …` and `gh issue view --json …`; the pull-request-only fields stay empty for an issue.
#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct RawView {
    #[serde(default)]
    title: String,
    #[serde(default)]
    state: String,
    #[serde(default)]
    is_draft: bool,
    #[serde(default)]
    state_reason: Option<String>,
    author: Option<RawAuthor>,
    #[serde(default)]
    head_ref_name: Option<String>,
    #[serde(default)]
    base_ref_name: Option<String>,
    additions: Option<i64>,
    deletions: Option<i64>,
    #[serde(default)]
    status_check_rollup: Vec<RawCheck>,
    #[serde(default)]
    labels: Vec<RawLabel>,
}

fn checks_of(rollup: &[RawCheck]) -> Option<GitHubChecks> {
    if rollup.is_empty() {
        return None;
    }
    let mut checks = GitHubChecks::default();
    for c in rollup {
        let verdict = c.conclusion.as_deref().or(c.state.as_deref()).unwrap_or("").to_ascii_uppercase();
        match verdict.as_str() {
            "SUCCESS" | "NEUTRAL" | "SKIPPED" => checks.passed += 1,
            v if FAILED_CHECKS.contains(&v) => checks.failed += 1,
            _ => checks.pending += 1,
        }
    }
    Some(checks)
}

/// The card with what GitHub says filled in; `None` when `gh` is missing, signed out or the call fails.
async fn fill_async(gh: &HostRunner, card: &GitHubRef) -> Option<GitHubRef> {
    let number = card.number.to_string();
    let args: Vec<String> = match card.kind {
        GitHubRefKind::PullRequest => [
            "pr",
            "view",
            &number,
            "-R",
            &card.repo,
            "--json",
            "title,state,isDraft,author,headRefName,baseRefName,additions,deletions,statusCheckRollup,labels",
        ]
        .map(String::from)
        .to_vec(),
        GitHubRefKind::Issue => ["issue", "view", &number, "-R", &card.repo, "--json", "title,state,stateReason,author,labels"]
            .map(String::from)
            .to_vec(),
    };
    let answer = gh.run_async(args).await;
    if !answer.ok {
        return None;
    }
    let raw: RawView = serde_json::from_str(&answer.out).ok()?;
    let labels: Vec<String> = raw.labels.into_iter().map(|l| l.name).filter(|n| !n.is_empty()).collect();
    Some(GitHubRef {
        title: Some(raw.title).filter(|t| !t.is_empty()),
        state: github_state_of(card.kind, &raw.state, raw.is_draft, raw.state_reason.as_deref()),
        author: raw.author.map(|a| a.login).filter(|l| !l.is_empty()),
        head: raw.head_ref_name.filter(|h| !h.is_empty()),
        base: raw.base_ref_name.filter(|b| !b.is_empty()),
        additions: raw.additions,
        deletions: raw.deletions,
        checks: checks_of(&raw.status_check_rollup),
        labels: (!labels.is_empty()).then_some(labels),
        ..card.clone()
    })
}

impl Pull {
    /// `issue.github.list`.
    pub async fn issue_github_async(&self, id: &str) -> Result<Vec<GitHubRef>, ApiError> {
        let Some(board) = &self.board else {
            return Ok(vec![]);
        };
        let issue = board.get_async(id).await?;
        let body = board.read_body_note_markdown_async(&issue).await;
        let cards = issue_github_refs(&issue, &body);
        let filled: Vec<_> = cards
            .iter()
            .take(FILLED_CARDS)
            .cloned()
            .map(|card| async move {
                // A failed answer is not cached: the next open asks GitHub again.
                let fetched = self
                    .cards
                    .get_or_load(card.url.clone(), || async { fill_async(&self.gh, &card).await.ok_or(()) })
                    .await;
                match fetched {
                    Ok(f) => GitHubRef { origin: card.origin, ..f },
                    Err(()) => card,
                }
            })
            .collect();
        use vibevalley_kit::stream::StreamExt as _;
        let mut out: Vec<GitHubRef> = vibevalley_kit::stream::iter(filled).buffered(4).collect().await;
        out.extend(cards.into_iter().skip(FILLED_CARDS));
        Ok(out)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn check(conclusion: Option<&str>, state: Option<&str>) -> RawCheck {
        serde_json::from_value(serde_json::json!({ "conclusion": conclusion, "state": state })).unwrap()
    }

    #[test]
    fn checks_count_passed_failed_and_pending() {
        let rollup = [
            check(Some("SUCCESS"), None),
            check(Some("FAILURE"), None),
            check(None, Some("PENDING")),
            check(Some("SKIPPED"), None),
        ];
        assert_eq!(
            checks_of(&rollup),
            Some(GitHubChecks {
                passed: 2,
                failed: 1,
                pending: 1
            })
        );
        assert_eq!(checks_of(&[]), None);
    }

    #[test]
    fn gh_pr_view_fills_the_card() {
        let raw: RawView = serde_json::from_str(
            r#"{"title":"Rotate tokens","state":"OPEN","isDraft":true,"author":{"login":"octo"},"headRefName":"feat/rotate","baseRefName":"main","additions":12,"deletions":3,"statusCheckRollup":[],"labels":[{"name":"security"}]}"#,
        )
        .unwrap();
        assert_eq!(raw.title, "Rotate tokens");
        assert_eq!(
            github_state_of(GitHubRefKind::PullRequest, &raw.state, raw.is_draft, None),
            Some(vibevalley_protocol::GitHubRefState::Draft)
        );
        assert_eq!(raw.labels[0].name, "security");
    }
}
