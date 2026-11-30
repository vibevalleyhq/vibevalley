// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import { ActorKind, IssueId, Outcome, SessionId, Spent } from "../common/schema.gen";
import * as T from "./shapes.gen";

export const IssueRelationKind = z.enum(T.IssueRelationKindValues) satisfies Codec<T.IssueRelationKind>;
export const Landing = z.enum(T.LandingValues) satisfies Codec<T.Landing>;
export const IssueCanceled = z.enum(T.IssueCanceledValues) satisfies Codec<T.IssueCanceled>;
export const Priority = z.enum(T.PriorityValues) satisfies Codec<T.Priority>;
export const IssueStatus = z.enum(T.IssueStatusValues) satisfies Codec<T.IssueStatus>;
export const IssueStatusTone = z.enum(T.IssueStatusToneValues) satisfies Codec<T.IssueStatusTone>;
export const IssueMove = z.enum(T.IssueMoveValues) satisfies Codec<T.IssueMove>;
export const IssueLane = z.enum(T.IssueLaneValues) satisfies Codec<T.IssueLane>;
export const IssueCardKind = z.enum(T.IssueCardKindValues) satisfies Codec<T.IssueCardKind>;
export const IssuePromptKind = z.enum(T.IssuePromptKindValues) satisfies Codec<T.IssuePromptKind>;
export const PullRequestState = z.enum(T.PullRequestStateValues) satisfies Codec<T.PullRequestState>;
export const CheckResult = z.enum(T.CheckResultValues) satisfies Codec<T.CheckResult>;
export const IssueStageKind = z.enum(T.IssueStageKindValues) satisfies Codec<T.IssueStageKind>;
export const StuckReason = z.enum(T.StuckReasonValues) satisfies Codec<T.StuckReason>;
export const IssueAct = z.enum(T.IssueActValues) satisfies Codec<T.IssueAct>;
export const ActWords = z.enum(T.ActWordsValues) satisfies Codec<T.ActWords>;
export const MilestoneKind = z.enum(T.MilestoneKindValues) satisfies Codec<T.MilestoneKind>;
export const Deliverable = z.enum(T.DeliverableValues) satisfies Codec<T.Deliverable>;
export const MandateStrength = z.enum(T.MandateStrengthValues) satisfies Codec<T.MandateStrength>;
export const ProjectCheckStatus = z.enum(T.ProjectCheckStatusValues) satisfies Codec<T.ProjectCheckStatus>;
export const HumanPauseSource = z.enum(T.HumanPauseSourceValues) satisfies Codec<T.HumanPauseSource>;
export const ResumeCondition = z.enum(T.ResumeConditionValues) satisfies Codec<T.ResumeCondition>;
export const IssueReportMemoryScope = z.enum(T.IssueReportMemoryScopeValues) satisfies Codec<T.IssueReportMemoryScope>;

export const IssueRelation = z.object({
  kind: IssueRelationKind,
  issue: IssueId,
}) satisfies Codec<T.IssueRelation>;

export const IssueStatusSpec = z.object({
  status: IssueStatus,
  closed: z.boolean(),
  order: z.number(),
  tone: IssueStatusTone,
}) satisfies Codec<T.IssueStatusSpec>;

export const IssueMoveOption = z.object({
  to: IssueStatus,
  does: IssueMove,
}) satisfies Codec<T.IssueMoveOption>;

export const BoardLaneCounts = z.object({
  backlog: z.number(),
  todo: z.number(),
  inProgress: z.number(),
  inReview: z.number(),
  done: z.number(),
  canceled: z.number(),
}) satisfies Codec<T.BoardLaneCounts>;

export const BoardCardPreview = z.object({
  attachmentId: z.exactOptional(z.string()),
  url: z.exactOptional(z.string()),
  isCompare: z.boolean(),
}) satisfies Codec<T.BoardCardPreview>;

export const IssueScheduleSpan = z.object({
  startMs: z.number(),
  endMs: z.number(),
  durationDays: z.number(),
  hasExplicitStart: z.boolean(),
  hasExplicitDue: z.boolean(),
  rolledUp: z.boolean(),
  overdue: z.boolean(),
}) satisfies Codec<T.IssueScheduleSpan>;

export const BoardScheduleEntry = z.object({
  issueId: IssueId,
  span: IssueScheduleSpan,
  depth: z.number(),
  isParent: z.boolean(),
  childCount: z.number(),
}) satisfies Codec<T.BoardScheduleEntry>;

export const BoardSchedule = z.object({
  todayDayMs: z.number(),
  scheduled: z.array(BoardScheduleEntry),
  unscheduledIds: z.array(IssueId),
}) satisfies Codec<T.BoardSchedule>;

export const BoardIssueSummary = z.object({
  lane: IssueLane,
  cardKind: IssueCardKind,
  familyDone: z.number(),
  familyTotal: z.number(),
  prompt: z.exactOptional(IssuePromptKind),
  preview: z.exactOptional(BoardCardPreview),
  schedule: z.exactOptional(IssueScheduleSpan),
}) satisfies Codec<T.BoardIssueSummary>;

export const PullRequest = z.object({
  url: z.string(),
  number: z.number(),
  state: PullRequestState,
}) satisfies Codec<T.PullRequest>;

export const Finding = z.object({
  id: z.string(),
  text: z.string(),
  at: z.number(),
  resolved: z.boolean(),
}) satisfies Codec<T.Finding>;

export const IssueRefining = z.object({
  session: SessionId,
  name: z.string(),
}) satisfies Codec<T.IssueRefining>;

export const Question = z.object({
  question: z.string(),
  options: z.array(z.string()),
}) satisfies Codec<T.Question>;

export const CriterionCheck = z.object({
  criterion: z.number(),
  result: CheckResult,
  proof: z.string(),
}) satisfies Codec<T.CriterionCheck>;

export const Milestone = z.object({
  at: z.number(),
  kind: MilestoneKind,
  who: z.exactOptional(z.string()),
  text: z.string(),
  said: z.exactOptional(z.string()),
  run: z.exactOptional(z.string()),
}) satisfies Codec<T.Milestone>;

export const IssueTimeline = z.object({
  milestones: z.array(Milestone),
  spent: z.exactOptional(Spent),
}) satisfies Codec<T.IssueTimeline>;

export const ProjectCheckReceipt = z.object({
  targetBranch: z.string(),
  targetCommit: z.string(),
  sourceTree: z.string(),
  candidateCommit: z.string(),
  candidateTree: z.string(),
  status: ProjectCheckStatus,
  command: z.exactOptional(z.string()),
  output: z.exactOptional(z.string()),
}) satisfies Codec<T.ProjectCheckReceipt>;

export const HumanPause = z.object({
  source: HumanPauseSource,
  clearCondition: ResumeCondition,
  pausedAt: z.number(),
  sessionId: z.exactOptional(z.string()),
  note: z.exactOptional(z.string()),
}) satisfies Codec<T.HumanPause>;

export const IssueMandate = z.object({
  originTriggerId: z.exactOptional(z.string()),
  strength: MandateStrength,
  maxBotReviewRounds: z.number(),
  autoSubmitPr: z.boolean(),
  pause: z.exactOptional(HumanPause),
}) satisfies Codec<T.IssueMandate>;

export const IssueReportMemory = z.object({
  text: z.string(),
  scope: IssueReportMemoryScope,
}) satisfies Codec<T.IssueReportMemory>;

export const IssueConstraints = z.object({
  check: z.exactOptional(z.string()),
  scope: z.array(z.string()),
  acceptance: z.boolean(),
}) satisfies Codec<T.IssueConstraints>;

export const IssueLastRun = z.object({
  startedAt: z.number(),
  endedAt: z.exactOptional(z.number()),
  outcome: z.exactOptional(Outcome),
}) satisfies Codec<T.IssueLastRun>;

export const CommentRequest = z.object({
  text: z.string(),
  sendKey: z.exactOptional(z.string()),
}) satisfies Codec<T.CommentRequest>;

export const IssueFilter = z.object({
  status: z.exactOptional(IssueStatus),
  text: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  limit: z.exactOptional(z.number()),
  closed: z.exactOptional(z.boolean()),
  wantsUser: z.exactOptional(z.boolean()),
}) satisfies Codec<T.IssueFilter>;

export const IssueChildDraft = z.object({
  id: z.string(),
  title: z.exactOptional(z.string()),
  brief: z.string(),
  needs: z.exactOptional(z.array(z.string())),
  agent: z.exactOptional(z.string()),
  check: z.exactOptional(z.string()),
  scope: z.exactOptional(z.array(z.string())),
  acceptance: z.exactOptional(z.boolean()),
}) satisfies Codec<T.IssueChildDraft>;

export const IssueSplitRequest = z.object({
  title: z.exactOptional(z.string()),
  tasks: z.array(IssueChildDraft),
}) satisfies Codec<T.IssueSplitRequest>;

export const IssueConversationGetInput = z.object({
  id: z.string(),
}) satisfies Codec<T.IssueConversationGetInput>;

export const IssueCommentCreateInput = z.object({
  id: z.string(),
  text: z.string(),
  sendKey: z.exactOptional(z.string()),
}) satisfies Codec<T.IssueCommentCreateInput>;

export const IssueDiffGetInput = z.object({
  id: z.string(),
  sinceTree: z.exactOptional(z.string()),
}) satisfies Codec<T.IssueDiffGetInput>;

export const IssueSplitInput = z.object({
  id: z.string(),
  title: z.exactOptional(z.string()),
  tasks: z.array(IssueChildDraft),
}) satisfies Codec<T.IssueSplitInput>;

export const IssueGetInput = z.object({
  id: z.string(),
}) satisfies Codec<T.IssueGetInput>;

export const IssueRunListInput = z.object({
  id: z.string(),
}) satisfies Codec<T.IssueRunListInput>;

export const IssueTimelineGetInput = z.object({
  id: z.string(),
}) satisfies Codec<T.IssueTimelineGetInput>;

export const IssueDeleteInput = z.object({
  id: z.string(),
}) satisfies Codec<T.IssueDeleteInput>;

export const TriagePatch = z.object({
  priority: z.exactOptional(Priority),
  repo: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  tags: z.exactOptional(z.array(z.string())),
  status: z.exactOptional(IssueStatus),
  relations: z.exactOptional(z.array(IssueRelation)),
  dueAt: z.exactOptional(z.number()),
}) satisfies Codec<T.TriagePatch>;

export const BacklogTriageSuggestion = z.object({
  id: z.string(),
  issueId: IssueId,
  issueNumber: z.number(),
  issueTitle: z.string(),
  reason: z.string(),
  summary: z.string(),
  source: ActorKind,
  patch: TriagePatch,
  createdAt: z.number(),
}) satisfies Codec<T.BacklogTriageSuggestion>;

export const DigestIssueRef = z.object({
  id: IssueId,
  number: z.number(),
  title: z.string(),
  detail: z.string(),
  stuck: z.exactOptional(StuckReason),
}) satisfies Codec<T.DigestIssueRef>;

export const DigestProgressSummary = z.object({
  asking: z.array(DigestIssueRef),
  reviewing: z.array(DigestIssueRef),
  stuck: z.array(DigestIssueRef),
  working: z.array(DigestIssueRef),
  completedRecent: z.array(DigestIssueRef),
  runsTotal: z.number(),
  runsCompleted: z.number(),
  runsFailed: z.number(),
  runsInterrupted: z.number(),
  tokensSpent: z.number(),
}) satisfies Codec<T.DigestProgressSummary>;

export const IssueDigestGetInput = z.object({
  windowHours: z.exactOptional(z.number()),
}) satisfies Codec<T.IssueDigestGetInput>;

export const BacklogTriageSuggestInput = z.object({
  issueId: z.string(),
  reason: z.string(),
  summary: z.exactOptional(z.string()),
  patch: TriagePatch,
}) satisfies Codec<T.BacklogTriageSuggestInput>;

export const BacklogTriageConfirmInput = z.object({
  id: z.string(),
}) satisfies Codec<T.BacklogTriageConfirmInput>;

export const BacklogTriageDismissInput = z.object({
  id: z.string(),
}) satisfies Codec<T.BacklogTriageDismissInput>;
