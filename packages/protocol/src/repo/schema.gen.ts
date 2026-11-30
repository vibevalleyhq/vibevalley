// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import * as T from "./shapes.gen";

export const GitHubAuthMode = z.enum(T.GitHubAuthModeValues) satisfies Codec<T.GitHubAuthMode>;
export const RepoHealthStatus = z.enum(T.RepoHealthStatusValues) satisfies Codec<T.RepoHealthStatus>;
export const RepoHealthReason = z.enum(T.RepoHealthReasonValues) satisfies Codec<T.RepoHealthReason>;
export const PublishPlatform = z.enum(T.PublishPlatformValues) satisfies Codec<T.PublishPlatform>;
export const BranchCheck = z.enum(T.BranchCheckValues) satisfies Codec<T.BranchCheck>;
export const BranchPublicationState = z.enum(T.BranchPublicationStateValues) satisfies Codec<T.BranchPublicationState>;

export const GitHubStatus = z.object({
  installed: z.boolean(),
  version: z.exactOptional(z.string()),
  loggedIn: z.boolean(),
  account: z.exactOptional(z.string()),
  authMode: GitHubAuthMode,
  reason: z.string(),
  checkedAt: z.number(),
}) satisfies Codec<T.GitHubStatus>;

export const DayCount = z.object({
  day: z.string(),
  commits: z.number(),
}) satisfies Codec<T.DayCount>;

export const Author = z.object({
  name: z.string(),
  commits: z.number(),
}) satisfies Codec<T.Author>;

export const RepoActivity = z.object({
  repo: z.string(),
  at: z.number(),
  days: z.array(DayCount),
  authors: z.array(Author),
  total: z.number(),
  first: z.exactOptional(z.number()),
  last: z.exactOptional(z.number()),
}) satisfies Codec<T.RepoActivity>;

export const LanguageCount = z.object({
  name: z.string(),
  files: z.number(),
  code: z.number(),
  comments: z.number(),
  blanks: z.number(),
}) satisfies Codec<T.LanguageCount>;

export const RepoLanguages = z.object({
  repo: z.string(),
  at: z.number(),
  languages: z.array(LanguageCount),
}) satisfies Codec<T.RepoLanguages>;

export const RepoStack = z.object({
  name: z.string(),
  label: z.string(),
  test: z.exactOptional(z.string()),
  lint: z.exactOptional(z.string()),
  build: z.exactOptional(z.string()),
}) satisfies Codec<T.RepoStack>;

export const TemplateBlank = z.object({
  start: z.number(),
  end: z.number(),
}) satisfies Codec<T.TemplateBlank>;

export const IssueTemplate = z.object({
  id: z.string(),
  title: z.string(),
  done: z.string(),
  text: z.string(),
  blank: z.exactOptional(TemplateBlank),
}) satisfies Codec<T.IssueTemplate>;

export const TemplateKind = z.object({
  id: z.string(),
  name: z.string(),
  icon: z.string(),
  templates: z.array(IssueTemplate),
}) satisfies Codec<T.TemplateKind>;

export const RepoTemplates = z.object({
  repo: z.string(),
  stack: RepoStack,
  recent: z.array(z.string()),
  kinds: z.array(TemplateKind),
}) satisfies Codec<T.RepoTemplates>;

export const PullRequestCapability = z.object({
  available: z.boolean(),
  reason: z.string(),
}) satisfies Codec<T.PullRequestCapability>;

export const RepoHealth = z.object({
  repo: z.string(),
  status: RepoHealthStatus,
  reasons: z.array(RepoHealthReason),
  openIssues: z.number(),
  inProgressIssues: z.number(),
  inReviewIssues: z.number(),
  blockedIssues: z.number(),
  stuckIssues: z.number(),
  askingIssues: z.number(),
  failedChecks: z.number(),
  overdueIssues: z.number(),
  lastCommitAt: z.exactOptional(z.number()),
  evaluatedAt: z.number(),
}) satisfies Codec<T.RepoHealth>;

export const NewRepo = z.object({
  name: z.string(),
  github: z.exactOptional(z.string()),
}) satisfies Codec<T.NewRepo>;

export const MountRepo = z.object({
  path: z.string(),
  name: z.exactOptional(z.string()),
  initGit: z.exactOptional(z.boolean()),
}) satisfies Codec<T.MountRepo>;

export const RepoUnmountInput = z.object({
  id: z.string(),
}) satisfies Codec<T.RepoUnmountInput>;

export const Commit = z.object({
  hash: z.string(),
  subject: z.string(),
  at: z.number(),
}) satisfies Codec<T.Commit>;

export const UncommittedItem = z.object({
  path: z.string(),
  status: z.string(),
}) satisfies Codec<T.UncommittedItem>;

export const SubmitBranch = z.object({
  cwd: z.string(),
  branch: z.string(),
  sha: z.string(),
  base: z.string(),
  title: z.string(),
  body: z.string(),
  dryRun: z.exactOptional(z.boolean()),
}) satisfies Codec<T.SubmitBranch>;

export const BranchPublication = z.object({
  platform: PublishPlatform,
  repository: z.string(),
  branch: z.string(),
  sha: z.string(),
  base: z.string(),
  check: BranchCheck,
  pushed: z.boolean(),
  url: z.exactOptional(z.string()),
  number: z.exactOptional(z.number()),
  reused: z.exactOptional(z.boolean()),
  state: z.exactOptional(BranchPublicationState),
}) satisfies Codec<T.BranchPublication>;

export const Repo = z.object({
  path: z.string(),
  commits: z.number(),
}) satisfies Codec<T.Repo>;

export const Conflict = z.object({
  base: z.string(),
  files: z.array(z.string()),
}) satisfies Codec<T.Conflict>;

export const ChangedFile = z.object({
  path: z.string(),
  status: z.string(),
  added: z.number(),
  removed: z.number(),
  patch: z.exactOptional(z.string()),
}) satisfies Codec<T.ChangedFile>;

export const ReviewRevision = z.object({
  baseCommit: z.string(),
  tree: z.string(),
}) satisfies Codec<T.ReviewRevision>;

export const Changes = z.object({
  revision: z.exactOptional(ReviewRevision),
  sinceReview: z.exactOptional(z.array(ChangedFile)),
  repo: z.string(),
  base: z.string(),
  branch: z.exactOptional(z.string()),
  commits: z.array(Commit),
  files: z.array(ChangedFile),
  uncommitted: z.array(UncommittedItem),
  conflicts: z.array(z.string()),
  behind: z.number(),
}) satisfies Codec<T.Changes>;

export const RepoLanguageListInput = z.object({
  id: z.string(),
}) satisfies Codec<T.RepoLanguageListInput>;

export const RepoTemplateListInput = z.object({
  id: z.string(),
}) satisfies Codec<T.RepoTemplateListInput>;

export const RepoActivityGetInput = z.object({
  id: z.string(),
}) satisfies Codec<T.RepoActivityGetInput>;

export const RepoSummary = z.object({
  name: z.string(),
  path: z.string(),
  git: z.boolean(),
  external: z.boolean(),
  last: z.exactOptional(z.number()),
  maxSessions: z.number(),
  pullRequest: PullRequestCapability,
  health: z.exactOptional(RepoHealth),
}) satisfies Codec<T.RepoSummary>;
