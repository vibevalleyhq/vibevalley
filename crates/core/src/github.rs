//! GitHub links on an issue, pure parts only: which pull requests and issues it delivered or mentions.

use vibevalley_protocol::*;

/// The card a GitHub pull request or issue URL names, with nothing GitHub has to answer filled in.
/// `None` for anything that is not `github.com/<owner>/<name>/(pull|issues)/<n>`.
pub fn github_ref_of(url: &str, origin: GitHubRefOrigin) -> Option<GitHubRef> {
    let rest = url
        .trim()
        .trim_start_matches("https://")
        .trim_start_matches("http://")
        .trim_start_matches("www.");
    let path = rest.strip_prefix("github.com/")?;
    let mut parts = path.split(['/', '?', '#']);
    let (owner, name, kind, number) = (parts.next()?, parts.next()?, parts.next()?, parts.next()?);
    if owner.is_empty() || name.is_empty() {
        return None;
    }
    let kind = match kind {
        "pull" | "pulls" => GitHubRefKind::PullRequest,
        "issues" => GitHubRefKind::Issue,
        _ => return None,
    };
    let number: i64 = number.parse().ok().filter(|n| *n > 0)?;
    let repo = format!("{owner}/{}", name.trim_end_matches(".git"));
    let segment = match kind {
        GitHubRefKind::PullRequest => "pull",
        GitHubRefKind::Issue => "issues",
    };
    Some(GitHubRef {
        kind,
        origin,
        url: format!("https://github.com/{repo}/{segment}/{number}"),
        repo,
        number,
        title: None,
        state: None,
        author: None,
        head: None,
        base: None,
        additions: None,
        deletions: None,
        checks: None,
        labels: None,
    })
}

/// Every GitHub pull request and issue URL in `text`, in the order they appear.
pub fn github_refs_in(text: &str) -> Vec<GitHubRef> {
    const HOST: &str = "github.com/";
    let mut out = Vec::new();
    let mut from = 0;
    while let Some(at) = text[from..].find(HOST) {
        let start = from + at;
        let end = text[start..]
            .find(|c: char| c.is_whitespace() || matches!(c, ')' | ']' | '>' | '<' | '"' | '\'' | '`' | ',' | '，' | '。' | '）'))
            .map_or(text.len(), |n| start + n);
        if let Some(r) = github_ref_of(&text[start..end], GitHubRefOrigin::Mention) {
            out.push(r);
        }
        from = end.max(start + HOST.len());
    }
    out
}

/// The GitHub cards an issue carries: what it delivered first (its pull request and delivery receipt),
/// then what its description and body mention, each pull request or issue once.
pub fn issue_github_refs(issue: &Issue, body_markdown: &str) -> Vec<GitHubRef> {
    let receipt_url = match &issue.delivery_receipt {
        Some(DeliveryReceipt::PullRequest { url, .. }) => Some(url.as_str()),
        _ => None,
    };
    let delivered = issue
        .pull_request
        .as_ref()
        .map(|pr| pr.url.as_str())
        .into_iter()
        .chain(receipt_url)
        .filter_map(|url| github_ref_of(url, GitHubRefOrigin::Delivery));
    let mentioned = github_refs_in(&issue.description).into_iter().chain(github_refs_in(body_markdown));
    let mut out: Vec<GitHubRef> = Vec::new();
    for r in delivered.chain(mentioned) {
        let same = |o: &GitHubRef| o.kind == r.kind && o.number == r.number && o.repo.eq_ignore_ascii_case(&r.repo);
        if !out.iter().any(same) {
            out.push(r);
        }
    }
    out
}

/// What GitHub's own words for a pull request's or issue's state mean on the card
/// (`gh pr view` / `gh issue view` `state`, `isDraft`, `stateReason`).
pub fn github_state_of(kind: GitHubRefKind, state: &str, draft: bool, reason: Option<&str>) -> Option<GitHubRefState> {
    Some(match (kind, state.to_ascii_uppercase().as_str()) {
        (GitHubRefKind::PullRequest, "OPEN") if draft => GitHubRefState::Draft,
        (_, "OPEN") => GitHubRefState::Open,
        (GitHubRefKind::PullRequest, "MERGED") => GitHubRefState::Merged,
        (GitHubRefKind::Issue, "CLOSED") if reason.is_some_and(|r| r.eq_ignore_ascii_case("COMPLETED")) => GitHubRefState::Completed,
        (_, "CLOSED") => GitHubRefState::Closed,
        _ => return None,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reads_pull_and_issue_urls_and_skips_others() {
        let pr = github_ref_of("https://github.com/acme/demo/pull/12/files?x=1", GitHubRefOrigin::Delivery).unwrap();
        assert_eq!((pr.kind, pr.repo.as_str(), pr.number), (GitHubRefKind::PullRequest, "acme/demo", 12));
        assert_eq!(pr.url, "https://github.com/acme/demo/pull/12");
        let issue = github_ref_of("github.com/acme/demo/issues/7#issuecomment-1", GitHubRefOrigin::Mention).unwrap();
        assert_eq!((issue.kind, issue.number), (GitHubRefKind::Issue, 7));
        assert!(github_ref_of("https://github.com/acme/demo/tree/main", GitHubRefOrigin::Mention).is_none());
        assert!(github_ref_of("https://gitlab.com/acme/demo/-/merge_requests/3", GitHubRefOrigin::Mention).is_none());
        assert!(github_ref_of("https://github.com/acme/demo/pull/0", GitHubRefOrigin::Mention).is_none());
    }

    #[test]
    fn finds_links_inside_markdown_and_chinese_punctuation() {
        let text = "见 [PR](https://github.com/acme/demo/pull/3)，以及 https://github.com/acme/demo/issues/9。";
        let refs = github_refs_in(text);
        assert_eq!(refs.iter().map(|r| r.number).collect::<Vec<_>>(), vec![3, 9]);
    }

    #[test]
    fn delivery_comes_first_and_each_link_once() {
        let mut issue = Issue::new("i1", 1, "t", 0);
        issue.pull_request = Some(PullRequest {
            url: "https://github.com/acme/demo/pull/3".into(),
            number: 3,
            state: PullRequestState::Open,
        });
        issue.description = "fixes https://github.com/acme/demo/issues/9 and https://github.com/Acme/demo/pull/3".into();
        let refs = issue_github_refs(&issue, "again https://github.com/acme/demo/issues/9");
        assert_eq!(
            refs.iter().map(|r| (r.kind, r.number, r.origin)).collect::<Vec<_>>(),
            vec![
                (GitHubRefKind::PullRequest, 3, GitHubRefOrigin::Delivery),
                (GitHubRefKind::Issue, 9, GitHubRefOrigin::Mention)
            ]
        );
    }

    #[test]
    fn states_follow_github() {
        use GitHubRefKind::*;
        assert_eq!(github_state_of(PullRequest, "OPEN", true, None), Some(GitHubRefState::Draft));
        assert_eq!(github_state_of(PullRequest, "MERGED", false, None), Some(GitHubRefState::Merged));
        assert_eq!(github_state_of(Issue, "CLOSED", false, Some("COMPLETED")), Some(GitHubRefState::Completed));
        assert_eq!(github_state_of(Issue, "CLOSED", false, Some("NOT_PLANNED")), Some(GitHubRefState::Closed));
        assert_eq!(github_state_of(Issue, "weird", false, None), None);
    }
}
