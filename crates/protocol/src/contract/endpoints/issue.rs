macro_rules! endpoints {
    ($cb:path $(, $($extra:tt)*)?) => {
        $cb! {
            $($($extra)*)?
            default_module: "issue",
            IssueConversationGet "issue.conversation.get" (IssueConversationGetInput) -> (Option<String>) { about: ["id"], can: [User, Remote] },
            /// The GitHub pull requests and issues an issue delivered or mentions, as cards; fields GitHub could not answer stay empty.
            IssueGithubList "issue.github.list" (IssueGithubListInput) -> (Vec<GitHubRef>) { about: ["id"], can: [User, Remote] },
            /// Lists standalone comments attached directly to an issue, oldest first.
            IssueCommentList "issue.comment.list" (IssueCommentListInput) -> (Vec<IssueComment>) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            /// To the issue's newest session, as the user: a comment is on the issue, not on one step. A closed issue is refused: reopen it.
            IssueCommentCreate "issue.comment.create" (IssueCommentCreateInput) -> (Applied) { about: ["id"], can: [User, Remote, Orchestrator] },
            /// Deletes a standalone comment belonging to an issue.
            IssueCommentDelete "issue.comment.delete" (IssueCommentDeleteInput) -> () { about: ["id"], can: [User, Remote, Orchestrator] },
            IssueDiffGet "issue.diff.get" (IssueDiffGetInput) -> (Changes) { about: ["id"], can: [User, Remote, Orchestrator] },
            /// One joined read of issues and their real sessions, including explicit missing records.
            IssueHistoryList "issue.history.list" () -> (Vec<IssueHistory>) { can: [User, Remote] },
            /// The open issues by default, the newest first; the filter narrows them.
            IssueList "issue.list" (IssueFilter) -> (Vec<Issue>) { can: [User, Remote, Orchestrator] },
            /// A verdict on what was handed back; a pass only makes it ready, completing it is issue.status.update to done.
            IssueReview "issue.review" (IssueReviewInput) -> (Issue) { about: ["id"], can: [User, Remote, Orchestrator] },
            /// The issue becomes a parent issue and the split's issues its children, started at once.
            IssueSplit "issue.split" (IssueSplitInput) -> (String) { about: ["id"], can: [User, Remote, Session] },
            IssueGet "issue.get" (IssueGetInput) -> (Issue) { about: ["id"], can: [User, Remote, Orchestrator] },
            IssueRunList "issue.run.list" (IssueRunListInput) -> (Vec<Run>) { about: ["id"], can: [User, Remote] },
            /// The issue's milestones, newest first, and what all its runs cost.
            IssueTimelineGet "issue.timeline.get" (IssueTimelineGetInput) -> (IssueTimeline) { about: ["id"], can: [User, Remote] },
            IssueCreate "issue.create" (IssueRequest) -> (AppliedIssue) { can: [User, Remote, Orchestrator] },
            IssueUpdate "issue.update" (IssueUpdateInput) -> (AppliedIssue) { about: ["id"], can: [User, Remote, Orchestrator] },
            /// An image on the before or after side of a compare pair in one acceptance table row; returns the row's pairs.
            IssueEvidenceAttach "issue.evidence.attach" (IssueEvidenceInput) -> (Vec<ComparePair>) { about: ["id"], can: [User, Remote, Orchestrator, Session] },
            IssueDelete "issue.delete" (IssueDeleteInput) -> () { about: ["id"], can: [User, Remote], dry_run: "issue.previewDelete" },
            /// What issue.delete would do, refused as it would be; nothing changes.
            IssuePreviewDelete "issue.previewDelete" (IssueDeleteInput) -> (Preview) { about: ["id"], can: [User, Remote] },
            /// Moving an issue is what it does, by where it stands: todo sends it out (or waits for room), or back from review is another round (the words are the findings.
            IssueStatusUpdate "issue.status.update" (IssueStatusUpdateInput) -> (AppliedIssue) { about: ["id"], can: [User, Remote, Orchestrator], dry_run: "issue.status.previewUpdate" },
            /// What issue.status.update would do with the same body, refused as it would be; nothing changes.
            IssueStatusPreviewUpdate "issue.status.previewUpdate" (IssueStatusUpdateInput) -> (Preview) { about: ["id"], can: [User, Remote, Orchestrator] },
            /// A session reads the code and writes the backlog issue to the issue's format (title, description, acceptance standards), then leaves.
            IssueRefine "issue.refine" (IssueRefineInput) -> (Issue) { about: ["id"], can: [User, Remote, Orchestrator] },
            /// Deterministic issue cycle-time and retro analytics for a time window.
            IssueRetroGet "issue.retro.get" (IssueRetroGetInput) -> (IssueRetroReport) { can: [User, Remote, Orchestrator] },
            /// Three-part morning digest combining overnight progress, repo health, and confirmable backlog triage.
            IssueDigestGet "issue.digest.get" (IssueDigestGetInput) -> (MorningDigest) { can: [User, Remote, Orchestrator] },
            /// Pending backlog triage suggestions awaiting explicit user confirmation.
            IssueTriageList "issue.triage.list" () -> (Vec<BacklogTriageSuggestion>) { can: [User, Remote, Orchestrator] },
            /// Proposes a non-destructive triage suggestion for a backlog issue without overwriting its fields.
            IssueTriageSuggest "issue.triage.suggest" (BacklogTriageSuggestInput) -> (BacklogTriageSuggestion) { about: ["issueId"], can: [User, Remote, Orchestrator] },
            /// Applies a pending backlog triage suggestion after explicit user click/confirmation.
            IssueTriageConfirm "issue.triage.confirm" (BacklogTriageConfirmInput) -> (AppliedIssue) { about: ["id"], can: [User, Remote] },
            /// Dismisses a pending backlog triage suggestion without modifying the issue.
            IssueTriageDismiss "issue.triage.dismiss" (BacklogTriageDismissInput) -> () { about: ["id"], can: [User, Remote] },
        }
    };
}
pub(super) use endpoints;

endpoints!(crate::wire::define_endpoint_module);
