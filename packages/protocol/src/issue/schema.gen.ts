// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const IssueRelationKind = z.enum(T.IssueRelationKindValues) satisfies Codec<T.IssueRelationKind>;
export const Landing = z.enum(T.LandingValues) satisfies Codec<T.Landing>;
export const IssueCanceled = z.enum(T.IssueCanceledValues) satisfies Codec<T.IssueCanceled>;
export const Priority = z.enum(T.PriorityValues) satisfies Codec<T.Priority>;
export const IssueStatus = z.enum(T.IssueStatusValues) satisfies Codec<T.IssueStatus>;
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
