// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import type { Attachment } from "../attachment/shapes.gen";
import type { ActorKind, IssueId, NoteId, Outcome, SessionId, Spent } from "../common/shapes.gen";
import type { ComparePair } from "../note/shapes.gen";
import type { Conflict, RepoHealth, ReviewRevision } from "../repo/shapes.gen";
import type { IssueAnswer, PhaseRestingOnly, Session, SessionEvent } from "../session/shapes.gen";
import type { Missing } from "../setting/shapes.gen";

/**
 * Lightweight typed owner/actor reference on issues (`user` or `agent`).
 */
export type ActorRef = { "kind": "user", id: string, } | { "kind": "agent", id: string, };

/**
 * Non-blocking relation kind between issues (maintained bidirectionally).
 */
export const IssueRelationKindValues = ["duplicate", "related"] as const;
/**
 * Non-blocking relation kind between issues (maintained bidirectionally).
 */
export type IssueRelationKind = (typeof IssueRelationKindValues)[number];

/**
 * Non-blocking link from one issue to another (`duplicate` or `related`).
 */
export type IssueRelation = { kind: IssueRelationKind, issue: IssueId, };

export const LandingValues = ["merged", "pull_request", "submitted", "kept", "none"] as const;
export type Landing = (typeof LandingValues)[number];

/**
 * Polymorphic delivery proof recorded by an autonomous agent or user.
 */
export type DeliveryReceipt = { "kind": "pull_request", url: string, number?: number, branch?: string, summary?: string, } | { "kind": "commit", sha: string, branch?: string, summary?: string, } | { "kind": "note", noteId: NoteId, title?: string, summary?: string, } | { "kind": "answer", summary: string, };

export const IssueCanceledValues = ["dismissed", "lost"] as const;
export type IssueCanceled = (typeof IssueCanceledValues)[number];

export const PriorityValues = ["urgent", "high", "medium", "low"] as const;
export type Priority = (typeof PriorityValues)[number];

export const IssueStatusValues = ["backlog", "todo", "in_progress", "in_review", "done", "canceled"] as const;
export type IssueStatus = (typeof IssueStatusValues)[number];

/**
 * Semantic surface tone token for an [`IssueStatus`], shared across desktop and mobile UI.
 */
export const IssueStatusToneValues = ["faint", "muted", "water", "wheat", "leaf"] as const;
/**
 * Semantic surface tone token for an [`IssueStatus`], shared across desktop and mobile UI.
 */
export type IssueStatusTone = (typeof IssueStatusToneValues)[number];

/**
 * Canonical metadata for one [`IssueStatus`]: closed state, triage rank, and semantic tone.
 */
export type IssueStatusSpec = { status: IssueStatus, closed: boolean,
/**
 * Display priority rank (0 = active work first, 5 = canceled last).
 */
order: number, tone: IssueStatusTone, };

export const ISSUE_CLOSED_STATUSES = ["done", "canceled"] as const;

export const ISSUE_STATUS_ORDER = ["in_progress", "in_review", "todo", "backlog", "done", "canceled"] as const;

export const ISSUE_STATUS_TONES: Readonly<Record<IssueStatus, IssueStatusTone>> = {
  "backlog": "faint",
  "todo": "muted",
  "in_progress": "water",
  "in_review": "wheat",
  "done": "leaf",
  "canceled": "faint",
};

export const ISSUE_STATUS_SPECS: Readonly<Record<IssueStatus, IssueStatusSpec>> = {
  "backlog": { status: "backlog", closed: false, order: 3, tone: "faint" },
  "todo": { status: "todo", closed: false, order: 2, tone: "muted" },
  "in_progress": { status: "in_progress", closed: false, order: 0, tone: "water" },
  "in_review": { status: "in_review", closed: false, order: 1, tone: "wheat" },
  "done": { status: "done", closed: true, order: 4, tone: "leaf" },
  "canceled": { status: "canceled", closed: true, order: 5, tone: "faint" },
};

/** Whether `status` closes an issue (`IssueStatus::is_closed`). */
export const isClosedIssueStatus = (status: IssueStatus): boolean => ISSUE_STATUS_SPECS[status].closed;

/**
 * A named set of issue statuses that issue lists filter by, the same on desktop, phone, CLI and agents; both clients
 * offer every scope, in this order. `Active` is what an unfiltered `issue.list` returns: every status that is not closed.
 */
export const IssueScopeValues = ["all", "active", "backlog", "review", "closed"] as const;
/**
 * A named set of issue statuses that issue lists filter by, the same on desktop, phone, CLI and agents; both clients
 * offer every scope, in this order. `Active` is what an unfiltered `issue.list` returns: every status that is not closed.
 */
export type IssueScope = (typeof IssueScopeValues)[number];

export const ISSUE_SCOPE_STATUSES: Readonly<Record<IssueScope, readonly IssueStatus[]>> = {
  "all": ["backlog", "todo", "in_progress", "in_review", "done", "canceled"],
  "active": ["backlog", "todo", "in_progress", "in_review"],
  "backlog": ["backlog"],
  "review": ["in_review"],
  "closed": ["done", "canceled"],
};

/**
 * How a person or agent names one issue: its id (`i12`), its number (`12`), or `#12`.
 * [`IssueRef::parse`] is the one reading of such a reference; an issue matches when its id or its number does.
 */
export type IssueRef = {
/**
 * The reference without surrounding space and leading `#`, compared with issue ids as is.
 */
id: string,
/**
 * Set when `id` is a plain decimal issue number (`12`, not `012`, `i12` or `issue-12`).
 */
number?: number, };

/**
 * What moving an issue to another status does. The server decides it (`vibevalley_core::status_move`); the UI only
 * asks for words where the move needs them and sends the status. For sent issues, `in_progress` and `in_review`
 * belong to the session; unsent issues can also be tracked across them with `Track`.
 */
export const IssueMoveValues = ["start", "unqueue", "round", "reopen", "revive", "track", "complete", "cancel", "drop"] as const;
/**
 * What moving an issue to another status does. The server decides it (`vibevalley_core::status_move`); the UI only
 * asks for words where the move needs them and sends the status. For sent issues, `in_progress` and `in_review`
 * belong to the session; unsent issues can also be tracked across them with `Track`.
 */
export type IssueMove = (typeof IssueMoveValues)[number];

/**
 * A status the issue may move to, and what that move does.
 */
export type IssueMoveOption = { to: IssueStatus, does: IssueMove, };

export const IssueLaneValues = ["backlog", "todo", "in_progress", "in_review", "done", "canceled"] as const;
export type IssueLane = (typeof IssueLaneValues)[number];

export const IssueCardKindValues = ["todo", "issue", "family", "orchestrator"] as const;
export type IssueCardKind = (typeof IssueCardKindValues)[number];

export const IssuePromptKindValues = ["asking", "review_after_failed_check", "reviewed", "handed_back", "stuck_conflict", "stuck_failed", "stuck_interrupted", "stuck_quiet", "stuck_unknown", "canceled_reopenable"] as const;
export type IssuePromptKind = (typeof IssuePromptKindValues)[number];

export type BoardLaneCounts = { backlog: number, todo: number, inProgress: number, inReview: number, done: number, canceled: number, };

export type BoardCardPreview = { attachmentId?: string, url?: string, isCompare: boolean, };

export type IssueScheduleSpan = { startMs: number, endMs: number, durationDays: number, hasExplicitStart: boolean, hasExplicitDue: boolean, rolledUp: boolean, overdue: boolean, };

export type BoardScheduleEntry = { issueId: IssueId, span: IssueScheduleSpan, depth: number, isParent: boolean, childCount: number, };

export type BoardSchedule = { todayDayMs: number, scheduled: Array<BoardScheduleEntry>, unscheduledIds: Array<IssueId>, };

export type BoardIssueSummary = { lane: IssueLane, cardKind: IssueCardKind, familyDone: number, familyTotal: number, preview?: BoardCardPreview, schedule?: IssueScheduleSpan, };

export type BoardSummary = { laneCounts: BoardLaneCounts, runningSlots: number, maxRunning: number, byIssue: { [key in string]: BoardIssueSummary }, schedule: BoardSchedule,
/**
 * Every tag the issues use, most used first, then most recently used: what tag pickers suggest.
 */
tags: Array<string>, };

export const PullRequestStateValues = ["open", "merged", "closed"] as const;
export type PullRequestState = (typeof PullRequestStateValues)[number];

export type PullRequest = { url: string, number: number, state: PullRequestState, };

/**
 * What a GitHub link on an issue points at.
 */
export const GitHubRefKindValues = ["pull_request", "issue"] as const;
/**
 * What a GitHub link on an issue points at.
 */
export type GitHubRefKind = (typeof GitHubRefKindValues)[number];

/**
 * Where a GitHub card shows: one GitHub reports, so a pull request is a draft before it is open.
 */
export const GitHubRefStateValues = ["draft", "open", "merged", "completed", "closed"] as const;
/**
 * Where a GitHub card shows: one GitHub reports, so a pull request is a draft before it is open.
 */
export type GitHubRefState = (typeof GitHubRefStateValues)[number];

/**
 * Why the issue carries the link: its own delivery, or a mention in its body.
 */
export const GitHubRefOriginValues = ["delivery", "mention"] as const;
/**
 * Why the issue carries the link: its own delivery, or a mention in its body.
 */
export type GitHubRefOrigin = (typeof GitHubRefOriginValues)[number];

export type GitHubChecks = { passed: number, failed: number, pending: number, };

/**
 * A GitHub pull request or issue as a card. `repo` and `number` always come from the link; the rest is
 * what GitHub answered and stays absent when `gh` is missing, signed out or offline.
 */
export type GitHubRef = { kind: GitHubRefKind, origin: GitHubRefOrigin, url: string,
/**
 * `owner/name`.
 */
repo: string, number: number, title?: string, state?: GitHubRefState, author?: string,
/**
 * Pull requests only: the branch it brings in, and the one it goes into.
 */
head?: string, base?: string, additions?: number, deletions?: number, checks?: GitHubChecks, labels?: Array<string>, };

export type Finding = { id: string, text: string, at: number, resolved: boolean, };

export type IssueRefining = { session: SessionId, name: string, };

export type Question = { question: string, options: Array<string>, };

/**
 * The verdict in an acceptance table row's 结果 column.
 */
export const AcceptanceResultValues = ["pending", "pass", "fail", "na"] as const;
/**
 * The verdict in an acceptance table row's 结果 column.
 */
export type AcceptanceResult = (typeof AcceptanceResultValues)[number];

/**
 * A worker's verdict on one acceptance table row, keyed by the row id from the dispatch brief.
 */
export type AcceptanceCheck = { row: string, result: AcceptanceResult, proof: string,
/**
 * Before/after shots for the row's 对比 column; each replaces the pair with the same label.
 */
compare?: Array<ComparePair>, };

/**
 * How far an issue's acceptance table is: counts of rows by 结果, over the rows that are standards or findings.
 */
export type AcceptanceProgress = { passed: number, failed: number, pending: number, notApplicable: number, total: number, };

/**
 * Which columns an acceptance table starts with.
 */
export const AcceptancePresetValues = ["general", "ui_review"] as const;
/**
 * Which columns an acceptance table starts with.
 */
export type AcceptancePreset = (typeof AcceptancePresetValues)[number];

/**
 * Which side of a before/after pair a piece of evidence fills.
 */
export const EvidenceSideValues = ["before", "after"] as const;
/**
 * Which side of a before/after pair a piece of evidence fills.
 */
export type EvidenceSide = (typeof EvidenceSideValues)[number];

/**
 * Puts an image on one side of a compare pair in an acceptance table row. Exactly one source is given.
 */
export type IssueEvidenceInput = {
/**
 * Issue id, number or `#n`.
 */
id: string, row: string, side: EvidenceSide,
/**
 * The pair's group, such as 浅色 or 深色; omitted means the row's first pair, or 默认 when it has none.
 */
label?: string,
/**
 * A local image file, such as a VDP screenshot.
 */
sourcePath?: string,
/**
 * An uploaded attachment, such as a screenshot pasted into the issue thread.
 */
attachmentId?: string, };

export const IssueStageKindValues = ["draft", "queued", "working", "asking", "reviewing", "stuck", "done", "canceled"] as const;
export type IssueStageKind = (typeof IssueStageKindValues)[number];

export const StuckReasonValues = ["failed", "conflict", "interrupted", "quiet"] as const;
export type StuckReason = (typeof StuckReasonValues)[number];

export const IssueActValues = ["start", "answer", "reject", "complete", "acknowledge", "resolve", "resume", "cure", "tell", "stop", "close", "reopen"] as const;
export type IssueAct = (typeof IssueActValues)[number];

export const ActWordsValues = ["none", "optional", "required"] as const;
export type ActWords = (typeof ActWordsValues)[number];

/**
 * `move` dispatches `issue.status.update`, `say` dispatches `issue.comment.create`, `stop` dispatches `session.stop`.
 */
export type IssueAction = { "does": "move", act: IssueAct, status: IssueStatus, words: ActWords, } | { "does": "say", act: IssueAct, } | { "does": "stop", act: IssueAct, };

export type IssueStage = { state: IssueStageKind, since?: number, stuck?: StuckReason,
/**
 * Primary action highlighted for the user, if any.
 */
lead?: IssueAct, acts: Array<IssueAction>,
/**
 * What the user is asked for at this stage, if anything.
 */
prompt?: IssuePromptKind, };

export const MilestoneKindValues = ["opened", "refined", "started", "reported", "asked", "failed", "stopped", "rejected", "accepted", "closed", "status_changed", "dates_changed", "assignee_changed", "owner_changed", "priority_changed", "tags_changed", "parent_changed", "dependencies_changed", "relations_changed", "title_changed", "repo_changed", "mention_dispatched"] as const;
export type MilestoneKind = (typeof MilestoneKindValues)[number];

export type Milestone = { at: number, kind: MilestoneKind,
/**
 * Session name; absent for user or system milestones.
 */
who?: string, text: string,
/**
 * Plain-text summary from the run that produced this milestone, if any.
 */
said?: string,
/**
 * Run id that produced this milestone, if any.
 */
run?: string,
/**
 * Settings fix target propagated from a failed run, when actionable.
 */
fix?: Missing, };

export type IssueTimeline = { milestones: Array<Milestone>, spent?: Spent, };

/**
 * Lightweight descriptor of one entry in a merged issue activity stream, passed to Rust's milestone folder
 * (`vibevalley_core::brief::fold_activity`) so heavy message/run payloads never cross the native bridge.
 */
export type ActivityFoldEntry = { key: string, at: number,
/**
 * Calendar day bucket (e.g. local `YYYY-M-D`) used to insert day headers and break folds across days.
 */
dayKey: string, isMessage: boolean, milestoneKind?: MilestoneKind, hasSaid: boolean, attachRunSteps: boolean, };

/**
 * One display row emitted by Rust's issue activity folder (`vibevalley_core::brief::fold_activity`).
 * Indices refer back to the input `ActivityFoldEntry` slice.
 */
export type ActivityFoldRow = { "kind": "day", key: string, at: number, } | { "kind": "item", key: string, index: number, quiet: boolean, } | { "kind": "fold", key: string, indices: Array<number>, };

export const DeliverableValues = ["change", "branch", "answer", "pull_request"] as const;
export type Deliverable = (typeof DeliverableValues)[number];

export type Execution = { "kind": "worker", session: SessionId, startedAt: number, } | { "kind": "orchestrator", session: string, startedAt: number, };

/**
 * Retained across execution contexts and ended only by reassignment or unassignment.
 */
export type Assignment = { id: string, issue: IssueId, agent: string, assignedAt: number, endedAt?: number, executions: Array<Execution>, };

export const MandateStrengthValues = ["explicit", "inferred"] as const;
export type MandateStrength = (typeof MandateStrengthValues)[number];

export type CodeReview = { at: number, revision: ReviewRevision, };

export const ProjectCheckStatusValues = ["passed", "failed", "not_configured"] as const;
export type ProjectCheckStatus = (typeof ProjectCheckStatusValues)[number];

export type ProjectCheckReceipt = { targetBranch: string, targetCommit: string, sourceTree: string, candidateCommit: string, candidateTree: string, status: ProjectCheckStatus, command?: string, output?: string, };

export type DeliveryEvidence = { reviews: Array<CodeReview>, check?: ProjectCheckReceipt, mergedCommit?: string, };

export const HumanPauseSourceValues = ["user_stop", "user_chat"] as const;
export type HumanPauseSource = (typeof HumanPauseSourceValues)[number];

export const ResumeConditionValues = ["explicit_user_resume"] as const;
export type ResumeCondition = (typeof ResumeConditionValues)[number];

export type HumanPause = { source: HumanPauseSource, clearCondition: ResumeCondition, pausedAt: number, sessionId?: string, note?: string, };

export type IssueMandate = { originTriggerId?: string, strength: MandateStrength, maxBotReviewRounds: number, autoSubmitPr: boolean, pause?: HumanPause, };

export const IssueReportMemoryScopeValues = ["repo", "all"] as const;
export type IssueReportMemoryScope = (typeof IssueReportMemoryScopeValues)[number];

export type IssueReportMemory = { text: string, scope: IssueReportMemoryScope, };

export type IssueReport = { summary: string, questions: Array<Question>, checks: Array<AcceptanceCheck>, remember: Array<IssueReportMemory>, prSubmit: boolean, answer?: IssueAnswer, deliveryReceipt?: DeliveryReceipt, };

export type IssueConstraints = { check?: string, scope: Array<string>, acceptance: boolean, };

export type IssueLastRun = { startedAt: number, endedAt?: number, outcome?: Outcome, };

export type Issue = { constraints?: IssueConstraints, id: IssueId, number: number, title: string, description: string, mandate: IssueMandate, conflict?: Conflict, repo?: string,
/**
 * Target execution host id when pinned to a specific machine; omitted lets the control plane route.
 */
machineId?: string, assignments: Array<Assignment>,
/**
 * The open assignment's agent: `assignments` read for clients.
 */
assignedAgent?: string,
/**
 * The worker sessions that executed it, oldest first: `assignments` read for clients.
 */
sessions?: Array<SessionId>, priority: Priority, rank?: number, createdAt: number, queuedAt?: number, closedAt?: number, delivered?: Landing, canceled?: IssueCanceled, parent?: IssueId, blockedBy: Array<IssueId>, cron?: string, status: IssueStatus, moves: Array<IssueMoveOption>, pullRequest?: PullRequest, deliver: Deliverable, reviewedAt?: number, deliveryEvidence?: DeliveryEvidence, deliveryReceipt?: DeliveryReceipt, findings: Array<Finding>, questions: Array<Question>, refining?: IssueRefining,
/**
 * Tracks runs executed without a worker session (e.g. in-process orchestrator); active while `endedAt` is absent.
 */
lastRun?: IssueLastRun, answer?: IssueAnswer, stage: IssueStage, attachments?: Array<Attachment>, tags?: Array<string>, startAt?: number, dueAt?: number, owner?: ActorRef, relations?: Array<IssueRelation>, projects?: Array<string>, bodyNoteId: NoteId,
/**
 * The issue's acceptance table (`NoteType::Base`, a child of the body note) that its body embeds.
 */
acceptanceNoteId?: NoteId,
/**
 * The acceptance table's tally, kept in step with every write to the table.
 */
acceptance?: AcceptanceProgress, };

/**
 * Includes the Core fold `seq` that applied the mutation so clients can await state convergence.
 */
export type AppliedIssue = { constraints?: IssueConstraints, id: IssueId, number: number, title: string, description: string, mandate: IssueMandate, conflict?: Conflict, repo?: string,
/**
 * Target execution host id when pinned to a specific machine; omitted lets the control plane route.
 */
machineId?: string, assignments: Array<Assignment>,
/**
 * The open assignment's agent: `assignments` read for clients.
 */
assignedAgent?: string,
/**
 * The worker sessions that executed it, oldest first: `assignments` read for clients.
 */
sessions?: Array<SessionId>, priority: Priority, rank?: number, createdAt: number, queuedAt?: number, closedAt?: number, delivered?: Landing, canceled?: IssueCanceled, parent?: IssueId, blockedBy: Array<IssueId>, cron?: string, status: IssueStatus, moves: Array<IssueMoveOption>, pullRequest?: PullRequest, deliver: Deliverable, reviewedAt?: number, deliveryEvidence?: DeliveryEvidence, deliveryReceipt?: DeliveryReceipt, findings: Array<Finding>, questions: Array<Question>, refining?: IssueRefining, lastRun?: IssueLastRun, answer?: IssueAnswer, stage: IssueStage, attachments?: Array<Attachment>, tags?: Array<string>, startAt?: number, dueAt?: number, owner?: ActorRef, relations?: Array<IssueRelation>, projects?: Array<string>, bodyNoteId: NoteId, acceptanceNoteId?: NoteId, acceptance?: AcceptanceProgress, seq: number, };

export type IssueUpdate = { title?: string, description?: string, repo?: string, agent?: string, machineId?: string, priority?: Priority,
/**
 * Replaces the acceptance table's 标准 rows; valid only before dispatch.
 */
acceptance?: Array<string>, deliver?: Deliverable,
/**
 * Board placement before this issue id; "" places it last. Valid only before dispatch.
 */
before?: string, attachments?: Array<string>,
/**
 * Parent issue id or number; "" clears the parent.
 */
parent?: string,
/**
 * Blocker issue ids or numbers; `[]` clears all blockers.
 */
blockedBy?: Array<string>, tags?: Array<string>,
/**
 * Start date timestamp (ms); 0 or negative clears it.
 */
startAt?: number,
/**
 * Target due timestamp (ms); 0 or negative clears it.
 */
dueAt?: number,
/**
 * Final owner (`user` or `agent`); empty `id` clears it.
 */
owner?: ActorRef,
/**
 * Non-blocking links (`duplicate` / `related`) maintained bidirectionally; `[]` clears all relations.
 */
relations?: Array<IssueRelation>,
/**
 * Polymorphic delivery receipt recorded by an agent or user.
 */
deliveryReceipt?: DeliveryReceipt, };

export type IssueHistory = { issue: Issue,
/**
 * The board's per-issue projection, also for closed issues the board slice no longer keeps.
 */
summary: BoardIssueSummary, sessions: Array<Session>, missingSessions: Array<SessionId>, };

export type IssueRefineRequest = { text?: string,
/**
 * Unsaved field edits applied atomically before refining starts.
 */
edit?: IssueUpdate, };

export type IssueRequest = { constraints?: IssueConstraints, title: string, parent?: IssueId, blockedBy?: Array<IssueId>, description?: string, repo?: string, agent?: string, machineId?: string, priority?: Priority, deliver?: Deliverable, autoSubmitPr?: boolean,
/**
 * The acceptance table's first 标准 rows, one per standard.
 */
acceptance?: Array<string>, acceptancePreset?: AcceptancePreset, attachments?: Array<string>, tags?: Array<string>, startAt?: number, dueAt?: number, owner?: ActorRef, relations?: Array<IssueRelation>, bodyNoteId?: NoteId,
/**
 * Idempotency key deduplicating retries after a lost response.
 */
requestKey?: string, };

export type CommentRequest = { text: string, sendKey?: string, };

export type IssueReviewRequest = { revision?: ReviewRevision, pass: boolean, findings?: Array<string>, text?: string, };

export type IssueFilter = {
/**
 * Includes closed issues when set to `done` or `canceled`.
 */
status?: IssueStatus, text?: string, repo?: string,
/**
 * Keeps issues carrying this tag.
 */
tag?: string, limit?: number, closed?: boolean,
/**
 * Filters to issues waiting on the user, ordered longest-waiting first.
 */
wantsUser?: boolean, };

export type IssueChildDraft = { id: string, title?: string, brief: string, needs?: Array<string>,
/**
 * Profile id or name; "" lets the server assign one.
 */
agent?: string, check?: string, scope?: Array<string>, acceptance?: boolean, };

export type IssueSplitRequest = { title?: string, tasks: Array<IssueChildDraft>, };

export type IssueStatusRequest = { revision?: ReviewRevision, status: IssueStatus,
/**
 * Follow-up instructions or review findings when moving back to `todo`.
 */
text?: string, agent?: string,
/**
 * Unsaved field edits applied atomically before the status transition.
 */
edit?: IssueUpdate,
/**
 * Optional polymorphic delivery proof recorded when moving an issue to `done`.
 */
deliveryReceipt?: DeliveryReceipt,
/**
 * Idempotency key deduplicating retries after a lost response.
 */
requestKey?: string, };

export type FactSessionReported = { "type": "sessionReported", at: number, id: SessionId, run?: string, outcome: Outcome,
/**
 * Set when a turn rests waiting on external feedback without handing off to the user.
 */
phase?: PhaseRestingOnly, summary: string, runs: number, spent?: Spent, questions: Array<Question>, answer?: IssueAnswer, };

export type FactIssueChanged = { "type": "issueChanged", at: number, issue: Issue, };

export type FactIssueRemoved = { "type": "issueRemoved", at: number, id: IssueId, };

export type IssueWatch = { "kind": "history", session: SessionId, events: Array<SessionEvent>, } | { "kind": "state", issue: Issue, sessions: Array<Session>, sessionIds: Array<SessionId>, settled: boolean, omittedSessions: number, } | { "kind": "event", session: SessionId, event: SessionEvent, } | { "kind": "gap", session: SessionId, before?: number, } | { "kind": "missing", issue: IssueId, };

export type IssueConversationGetInput = { id: string, };

export type IssueGithubListInput = { id: string, };

/**
 * A standalone comment owned directly by an [`Issue`] (independent of `channel`).
 */
export type IssueComment = { id: string, issueId: IssueId, author: ActorRef, body: string, mentions: Array<ActorRef>, attachments: Array<Attachment>, sendKey?: string, createdAt: number, updatedAt?: number, };

export type IssueCommentListInput = { id: string, limit?: number, before?: number, };

export type IssueCommentCreateInput = { id: string, text: string, sendKey?: string, attachments?: Array<string>, };

export type IssueCommentDeleteInput = { id: string, commentId: string, };

export type IssueDiffGetInput = { id: string, sinceTree?: string, };

export type IssueReviewInput = { revision?: ReviewRevision, id: string, pass: boolean, findings?: Array<string>, text?: string, };

export type IssueSplitInput = { id: string, title?: string, tasks: Array<IssueChildDraft>, };

export type IssueGetInput = { id: string, };

export type IssueRunListInput = { id: string, };

export type IssueTimelineGetInput = { id: string, };

export type IssueUpdateInput = { id: string, title?: string, description?: string, repo?: string, agent?: string, machineId?: string, priority?: Priority,
/**
 * Replaces the acceptance table's 标准 rows; valid only before dispatch.
 */
acceptance?: Array<string>, deliver?: Deliverable, before?: string, attachments?: Array<string>,
/**
 * Parent issue id or number; "" clears the parent.
 */
parent?: string,
/**
 * Blocker issue ids or numbers; `[]` clears all blockers.
 */
blockedBy?: Array<string>, tags?: Array<string>,
/**
 * Start date timestamp (ms); 0 or negative clears it.
 */
startAt?: number,
/**
 * Target due timestamp (ms); 0 or negative clears it.
 */
dueAt?: number,
/**
 * Final owner (`user` or `agent`); empty `id` clears it.
 */
owner?: ActorRef,
/**
 * Non-blocking links (`duplicate` / `related`) maintained bidirectionally; `[]` clears all relations.
 */
relations?: Array<IssueRelation>,
/**
 * Polymorphic delivery receipt recorded by an agent or user.
 */
deliveryReceipt?: DeliveryReceipt, };

export type IssueDeleteInput = { id: string, };

export type IssueStatusUpdateInput = { revision?: ReviewRevision, id: string, status: IssueStatus, text?: string, agent?: string, edit?: IssueUpdate, deliveryReceipt?: DeliveryReceipt, requestKey?: string, };

export type IssueRefineInput = { id: string, text?: string, edit?: IssueUpdate, };

/**
 * Partial field updates proposed for a backlog issue, applied only after explicit user confirmation.
 */
export type TriagePatch = { priority?: Priority, repo?: string, agent?: string, tags?: Array<string>, status?: IssueStatus, relations?: Array<IssueRelation>, dueAt?: number, };

/**
 * Confirmable triage recommendation for a backlog issue (never auto-overwrites issue fields).
 */
export type BacklogTriageSuggestion = { id: string, issueId: IssueId, issueNumber: number, issueTitle: string, reason: string, summary: string, source: ActorKind, patch: TriagePatch, createdAt: number, };

export type DigestIssueRef = { id: IssueId, number: number, title: string, detail: string, stuck?: StuckReason, };

export type DigestProgressSummary = { asking: Array<DigestIssueRef>, reviewing: Array<DigestIssueRef>, stuck: Array<DigestIssueRef>, working: Array<DigestIssueRef>, completedRecent: Array<DigestIssueRef>, runsTotal: number, runsCompleted: number, runsFailed: number, runsInterrupted: number, tokensSpent: number, };

/**
 * Three-part morning digest: (1) overnight progress, (2) repo health, (3) confirmable backlog triage.
 */
export type MorningDigest = { generatedAt: number, windowStart: number, windowEnd: number, progress: DigestProgressSummary, repoHealth: Array<RepoHealth>, triage: Array<BacklogTriageSuggestion>, };

export type IssueDigestGetInput = { windowHours?: number, };

export type BacklogTriageSuggestInput = { issueId: string, reason: string, summary?: string, patch: TriagePatch, };

export type BacklogTriageConfirmInput = { id: string, };

export type BacklogTriageDismissInput = { id: string, };

/** Whether a stage questions the user for something: the page leads with it, the board flags it (`IssueStageKind::wants_user`). */
export const ISSUE_STAGE_WANTS_USER: Readonly<Record<IssueStageKind, boolean>> = {
  "draft": false,
  "queued": false,
  "working": false,
  "asking": true,
  "reviewing": true,
  "stuck": true,
  "done": false,
  "canceled": false,
};
