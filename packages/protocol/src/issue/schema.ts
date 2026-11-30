import { z } from "zod";

import { Attachment } from "../attachment/schema";
import type { Codec } from "../codec";
import { IssueId, NoteId, Outcome, SessionId } from "../common/schema";
import { Conflict, RepoHealth, ReviewRevision } from "../repo/schema";
import { IssueAnswer, Session } from "../session/schema";
import {
  ActWords,
  BacklogTriageConfirmInput,
  BacklogTriageDismissInput,
  BacklogTriageSuggestInput,
  BacklogTriageSuggestion,
  BoardCardPreview,
  BoardIssueSummary,
  BoardLaneCounts,
  BoardSchedule,
  BoardScheduleEntry,
  CommentRequest,
  CriterionCheck,
  Deliverable,
  DigestIssueRef,
  DigestProgressSummary,
  Finding,
  HumanPause,
  IssueAct,
  IssueCanceled,
  IssueConstraints,
  IssueDigestGetInput,
  IssueFilter,
  IssueLane,
  IssueMoveOption,
  IssuePromptKind,
  IssueRefining,
  IssueRelation,
  IssueRelationKind,
  IssueScheduleSpan,
  IssueSplitRequest,
  IssueStageKind,
  IssueStatus,
  IssueTimeline,
  Landing,
  MandateStrength,
  Priority,
  PullRequest,
  Question,
  StuckReason,
  TriagePatch,
} from "./schema.gen";
import * as T from "./shapes.gen";

export {
  BacklogTriageConfirmInput,
  BacklogTriageDismissInput,
  BacklogTriageSuggestInput,
  BacklogTriageSuggestion,
  BoardCardPreview,
  BoardIssueSummary,
  BoardLaneCounts,
  BoardSchedule,
  BoardScheduleEntry,
  CommentRequest,
  CriterionCheck,
  DigestIssueRef,
  DigestProgressSummary,
  Finding,
  IssueConstraints,
  IssueDigestGetInput,
  IssueFilter,
  IssueLane,
  IssuePromptKind,
  IssueRelation,
  IssueRelationKind,
  IssueScheduleSpan,
  IssueSplitRequest,
  IssueStageKind,
  IssueStatus,
  IssueTimeline,
  Question,
  TriagePatch,
};

export const ActorRef = z.discriminatedUnion("kind", [
  z.object({ kind: z.literal("user"), id: z.string() }),
  z.object({ kind: z.literal("agent"), id: z.string() }),
]) satisfies Codec<T.ActorRef>;

export const DeliveryReceipt = z.discriminatedUnion("kind", [
  z.object({
    kind: z.literal("pull_request"),
    url: z.string(),
    number: z.exactOptional(z.number()),
    branch: z.exactOptional(z.string()),
    summary: z.exactOptional(z.string()),
  }),
  z.object({
    kind: z.literal("commit"),
    sha: z.string(),
    branch: z.exactOptional(z.string()),
    summary: z.exactOptional(z.string()),
  }),
  z.object({
    kind: z.literal("note"),
    noteId: NoteId,
    title: z.exactOptional(z.string()),
    summary: z.exactOptional(z.string()),
  }),
  z.object({
    kind: z.literal("answer"),
    summary: z.string(),
  }),
]) satisfies Codec<T.DeliveryReceipt>;

export const BoardSummary = z.object({
  laneCounts: BoardLaneCounts,
  runningSlots: z.number(),
  maxRunning: z.number(),
  byIssue: z.record(z.string(), BoardIssueSummary),
  schedule: z.exactOptional(BoardSchedule),
}) satisfies Codec<T.BoardSummary>;

const IssueAction = z.discriminatedUnion("does", [
  z.object({ act: IssueAct, does: z.literal("move"), status: IssueStatus, words: ActWords }),
  z.object({ act: IssueAct, does: z.literal("say") }),
  z.object({ act: IssueAct, does: z.literal("stop") }),
]) satisfies Codec<T.IssueAction>;

const IssueStage = z.object({
  state: IssueStageKind,
  since: z.exactOptional(z.number()),
  stuck: z.exactOptional(StuckReason),
  lead: z.exactOptional(IssueAct),
  acts: z.array(IssueAction),
}) satisfies Codec<T.IssueStage>;

const Assignment = z.object({
  id: z.string(),
  issue: IssueId,
  agent: z.string(),
  assignedAt: z.number(),
  endedAt: z.exactOptional(z.number()),
  executions: z.array(
    z.discriminatedUnion("kind", [
      z.object({ kind: z.literal("worker"), session: SessionId, startedAt: z.number() }),
      z.object({ kind: z.literal("orchestrator"), session: z.string(), startedAt: z.number() }),
    ]),
  ),
}) satisfies Codec<T.Assignment>;

const IssueMandate = z.object({
  originTriggerId: z.exactOptional(z.string()),
  strength: MandateStrength,
  maxBotReviewRounds: z.number().int(),
  autoSubmitPr: z.boolean(),
  pause: z.exactOptional(HumanPause),
}) satisfies Codec<T.IssueMandate>;

const issueFields = {
  constraints: z.exactOptional(IssueConstraints),
  id: IssueId,
  number: z.number(),
  title: z.string(),
  description: z.string(),
  mandate: IssueMandate,
  conflict: z.exactOptional(Conflict),
  repo: z.exactOptional(z.string()),
  machineId: z.exactOptional(z.string()),
  assignments: z.array(Assignment),
  priority: Priority,
  rank: z.exactOptional(z.number()),
  createdAt: z.number(),
  queuedAt: z.exactOptional(z.number()),
  closedAt: z.exactOptional(z.number()),
  delivered: z.exactOptional(Landing),
  canceled: z.exactOptional(IssueCanceled),
  parent: z.exactOptional(IssueId),
  blockedBy: z.array(IssueId),
  cron: z.exactOptional(z.string()),
  status: IssueStatus,
  moves: z.array(IssueMoveOption),
  pullRequest: z.exactOptional(PullRequest),
  deliver: Deliverable,
  reviewedAt: z.exactOptional(z.number()),
  deliveryEvidence: z.exactOptional(
    z.object({
      reviews: z.array(z.object({ at: z.number(), revision: ReviewRevision })),
      check: z.exactOptional(
        z.object({
          targetBranch: z.string(),
          targetCommit: z.string(),
          sourceTree: z.string(),
          candidateCommit: z.string(),
          candidateTree: z.string(),
          status: z.enum(T.ProjectCheckStatusValues),
          command: z.exactOptional(z.string()),
          output: z.exactOptional(z.string()),
        }),
      ),
      mergedCommit: z.exactOptional(z.string()),
    }),
  ),
  deliveryReceipt: z.exactOptional(DeliveryReceipt),
  findings: z.array(Finding),
  questions: z.array(Question),
  criteria: z.array(z.string()),
  checks: z.array(CriterionCheck),
  refining: z.exactOptional(IssueRefining),
  lastRun: z.exactOptional(
    z.object({
      startedAt: z.number(),
      endedAt: z.exactOptional(z.number()),
      outcome: z.exactOptional(Outcome),
    }),
  ),
  answer: z.exactOptional(IssueAnswer),
  stage: IssueStage,
  attachments: z.exactOptional(z.array(Attachment)),
  tags: z.exactOptional(z.array(z.string())),
  startAt: z.exactOptional(z.number()),
  dueAt: z.exactOptional(z.number()),
  owner: z.exactOptional(ActorRef),
  relations: z.exactOptional(z.array(IssueRelation)),
  projects: z.exactOptional(z.array(z.string())),
  bodyNoteId: NoteId,
};

export const Issue = z.object(issueFields) satisfies Codec<T.Issue>;

export const AppliedIssue = z.object({ ...issueFields, seq: z.number() }) satisfies Codec<T.AppliedIssue>;

export const IssueUpdate = z.object({
  title: z.exactOptional(z.string()),
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  machineId: z.exactOptional(z.string()),
  priority: z.exactOptional(Priority),
  criteria: z.exactOptional(z.array(z.string())),
  deliver: z.exactOptional(Deliverable),
  before: z.exactOptional(z.string()),
  attachments: z.exactOptional(z.array(z.string())),
  parent: z.exactOptional(z.string()),
  blockedBy: z.exactOptional(z.array(z.string())),
  tags: z.exactOptional(z.array(z.string())),
  startAt: z.exactOptional(z.number()),
  dueAt: z.exactOptional(z.number()),
  owner: z.exactOptional(ActorRef),
  relations: z.exactOptional(z.array(IssueRelation)),
  deliveryReceipt: z.exactOptional(DeliveryReceipt),
}) satisfies Codec<T.IssueUpdate>;

export const IssueHistory = z.object({
  issue: Issue,
  sessions: z.array(Session),
  missingSessions: z.array(SessionId),
}) satisfies Codec<T.IssueHistory>;

export const IssueRefineRequest = z.object({
  text: z.exactOptional(z.string()),
  edit: z.exactOptional(IssueUpdate),
}) satisfies Codec<T.IssueRefineRequest>;

export const IssueRequest = z.object({
  constraints: z.exactOptional(IssueConstraints),
  title: z.string(),
  parent: z.exactOptional(IssueId),
  blockedBy: z.exactOptional(z.array(IssueId)),
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  machineId: z.exactOptional(z.string()),
  priority: z.exactOptional(Priority),
  deliver: z.exactOptional(Deliverable),
  autoSubmitPr: z.exactOptional(z.boolean()),
  criteria: z.exactOptional(z.array(z.string())),
  attachments: z.exactOptional(z.array(z.string())),
  tags: z.exactOptional(z.array(z.string())),
  startAt: z.exactOptional(z.number()),
  dueAt: z.exactOptional(z.number()),
  owner: z.exactOptional(ActorRef),
  relations: z.exactOptional(z.array(IssueRelation)),
  bodyNoteId: z.exactOptional(NoteId),
  requestKey: z.exactOptional(z.string()),
}) satisfies Codec<T.IssueRequest>;

export const IssueReviewRequest = z.object({
  revision: z.exactOptional(ReviewRevision),
  pass: z.boolean(),
  findings: z.exactOptional(z.array(z.string())),
  text: z.exactOptional(z.string()),
}) satisfies Codec<T.IssueReviewRequest>;

export const IssueStatusRequest = z.object({
  revision: z.exactOptional(ReviewRevision),
  status: IssueStatus,
  text: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  edit: z.exactOptional(IssueUpdate),
  deliveryReceipt: z.exactOptional(DeliveryReceipt),
  requestKey: z.exactOptional(z.string()),
}) satisfies Codec<T.IssueStatusRequest>;

export const MorningDigest = z.object({
  generatedAt: z.number(),
  windowStart: z.number(),
  windowEnd: z.number(),
  progress: DigestProgressSummary,
  repoHealth: z.array(RepoHealth),
  triage: z.array(BacklogTriageSuggestion),
}) satisfies Codec<T.MorningDigest>;
