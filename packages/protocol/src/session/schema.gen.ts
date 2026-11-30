// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "../codec";
import { Outcome, SessionId, Spent } from "../common/schema.gen";
import * as T from "./shapes.gen";

export const SessionAction = z.enum(T.SessionActionValues) satisfies Codec<T.SessionAction>;
export const SessionController = z.enum(T.SessionControllerValues) satisfies Codec<T.SessionController>;
export const SessionClose = z.enum(T.SessionCloseValues) satisfies Codec<T.SessionClose>;
export const ToolConnectionStatus = z.enum(T.ToolConnectionStatusValues) satisfies Codec<T.ToolConnectionStatus>;
export const SubagentStatus = z.enum(T.SubagentStatusValues) satisfies Codec<T.SubagentStatus>;
export const SubagentStepStatus = z.enum(T.SubagentStepStatusValues) satisfies Codec<T.SubagentStepStatus>;
export const SessionEventType = z.enum(T.SessionEventTypeValues) satisfies Codec<T.SessionEventType>;
export const ToolAction = z.enum(T.ToolActionValues) satisfies Codec<T.ToolAction>;
export const SessionPermissionMode = z.enum(T.SessionPermissionModeValues) satisfies Codec<T.SessionPermissionMode>;
export const SessionPermissionDecision = z.enum(T.SessionPermissionDecisionValues) satisfies Codec<T.SessionPermissionDecision>;
export const RunTriggerKind = z.enum(T.RunTriggerKindValues) satisfies Codec<T.RunTriggerKind>;
export const TrajectoryWaterfallLane = z.enum(T.TrajectoryWaterfallLaneValues) satisfies Codec<T.TrajectoryWaterfallLane>;
export const TodoStepStatus = z.enum(T.TodoStepStatusValues) satisfies Codec<T.TodoStepStatus>;
export const BoardTextTokenKind = z.enum(T.BoardTextTokenKindValues) satisfies Codec<T.BoardTextTokenKind>;
export const SessionSwarmRole = z.enum(T.SessionSwarmRoleValues) satisfies Codec<T.SessionSwarmRole>;
export const SessionSwarmMemberState = z.enum(T.SessionSwarmMemberStateValues) satisfies Codec<T.SessionSwarmMemberState>;

export const Doing = z.object({
  action: SessionAction,
  label: z.string(),
}) satisfies Codec<T.Doing>;

export const DoingView = z.object({
  action: SessionAction,
  label: z.string(),
  actionText: z.string(),
}) satisfies Codec<T.DoingView>;

export const IssueAnswer = z.object({
  conclusion: z.string(),
  evidence: z.array(z.string()),
  unsure: z.array(z.string()),
  next: z.array(z.string()),
}) satisfies Codec<T.IssueAnswer>;

export const LastRun = z.object({
  needsReconciliation: z.exactOptional(z.boolean()),
  outcome: Outcome,
  summary: z.string(),
  at: z.number(),
  spent: z.exactOptional(Spent),
  answer: z.exactOptional(IssueAnswer),
}) satisfies Codec<T.LastRun>;

export const ToolConnection = z.object({
  server: z.string(),
  status: ToolConnectionStatus,
  reason: z.exactOptional(z.string()),
}) satisfies Codec<T.ToolConnection>;

export const SubagentStep = z.object({
  step: z.string(),
  status: SubagentStepStatus,
}) satisfies Codec<T.SubagentStep>;

export const SubagentThread = z.object({
  threadId: z.string(),
  agentName: z.exactOptional(z.string()),
  parentThreadId: z.exactOptional(z.string()),
  turnId: z.exactOptional(z.string()),
  steps: z.exactOptional(z.array(SubagentStep)),
  task: z.exactOptional(z.string()),
  status: z.exactOptional(SubagentStatus),
  lastActivity: z.exactOptional(z.string()),
  lastAction: z.exactOptional(ToolAction),
  updatedAt: z.number(),
}) satisfies Codec<T.SubagentThread>;

export const SubagentWait = z.object({
  threadId: z.string(),
  callId: z.string(),
  targets: z.array(z.string()),
}) satisfies Codec<T.SubagentWait>;

export const SessionSubagents = z.object({
  run: z.string(),
  rootThreadId: z.string(),
  disconnectedAt: z.exactOptional(z.number()),
  threads: z.array(SubagentThread),
  waits: z.array(SubagentWait),
}) satisfies Codec<T.SessionSubagents>;

export const EventTokens = z.object({
  input: z.number(),
  cacheRead: z.number(),
  output: z.number(),
  cacheWrite: z.exactOptional(z.number()),
  reasoning: z.exactOptional(z.number()),
  contextUsed: z.exactOptional(z.number()),
  contextWindow: z.exactOptional(z.number()),
}) satisfies Codec<T.EventTokens>;

export const SessionTelemetry = z.object({
  inputTokens: z.number(),
  cacheReadTokens: z.number(),
  outputTokens: z.number(),
  cacheWriteTokens: z.exactOptional(z.number()),
  reasoningTokens: z.exactOptional(z.number()),
  contextUsed: z.exactOptional(z.number()),
  contextWindow: z.exactOptional(z.number()),
  llmRetries: z.number(),
  runErrors: z.number(),
}) satisfies Codec<T.SessionTelemetry>;

export const SessionPermissionRequest = z.object({
  requestId: z.string(),
  tool: z.string(),
  summary: z.string(),
  input: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionPermissionRequest>;

export const SessionInteractionOption = z.object({
  id: z.string(),
  label: z.string(),
  description: z.exactOptional(z.string()),
  warning: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionInteractionOption>;

export const SessionInteractionRequest = z.object({
  requestId: z.string(),
  question: z.string(),
  options: z.array(SessionInteractionOption),
  allowCustom: z.boolean(),
}) satisfies Codec<T.SessionInteractionRequest>;

export const SessionInteractionResolution = z.object({
  requestId: z.string(),
  accepted: z.boolean(),
  choice: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionInteractionResolution>;

export const SessionEvent = z.object({
  seq: z.number(),
  revision: z.number(),
  time: z.number(),
  type: SessionEventType,
  run: z.exactOptional(z.string()),
  call: z.exactOptional(z.number()),
  under: z.exactOptional(z.number()),
  threadId: z.exactOptional(z.string()),
  text: z.string(),
  action: z.exactOptional(ToolAction),
  actionText: z.exactOptional(z.string()),
  tool: z.exactOptional(z.string()),
  input: z.exactOptional(z.string()),
  output: z.exactOptional(z.string()),
  ok: z.exactOptional(z.boolean()),
  tokens: z.exactOptional(EventTokens),
  connection: z.exactOptional(ToolConnection),
  permission: z.exactOptional(SessionPermissionRequest),
  interaction: z.exactOptional(SessionInteractionRequest),
  interactionResolution: z.exactOptional(SessionInteractionResolution),
}) satisfies Codec<T.SessionEvent>;

export const RunTrigger = z.object({
  kind: RunTriggerKind,
  message: z.exactOptional(z.string()),
  channel: z.exactOptional(z.string()),
  cron: z.exactOptional(z.string()),
  missed: z.exactOptional(z.boolean()),
}) satisfies Codec<T.RunTrigger>;

export const Run = z.object({
  needsReconciliation: z.exactOptional(z.boolean()),
  id: z.string(),
  session: SessionId,
  subagents: z.exactOptional(SessionSubagents),
  triggeredBy: RunTrigger,
  heard: z.array(z.string()),
  startedAt: z.number(),
  endedAt: z.exactOptional(z.number()),
  outcome: z.exactOptional(Outcome),
  summary: z.string(),
  spent: z.exactOptional(Spent),
}) satisfies Codec<T.Run>;

export const SessionStopInput = z.object({
  id: z.string(),
}) satisfies Codec<T.SessionStopInput>;

export const SessionListInput = z.object({
  profile: z.exactOptional(z.string()),
  controller: z.exactOptional(SessionController),
}) satisfies Codec<T.SessionListInput>;

export const SessionGetInput = z.object({
  id: z.string(),
}) satisfies Codec<T.SessionGetInput>;

export const SessionEventListInput = z.object({
  id: z.string(),
  run: z.exactOptional(z.string()),
  beforeSeq: z.exactOptional(z.number()),
  afterSeq: z.exactOptional(z.number()),
  limit: z.exactOptional(z.number()),
}) satisfies Codec<T.SessionEventListInput>;

export const TrajectoryRunView = z.object({
  run: z.exactOptional(z.string()),
  asked: z.exactOptional(SessionEvent),
  steps: z.array(SessionEvent),
}) satisfies Codec<T.TrajectoryRunView>;

export const TrajectoryLaneSpan = z.object({
  lane: TrajectoryWaterfallLane,
  start: z.number(),
  end: z.number(),
  seq: z.number(),
}) satisfies Codec<T.TrajectoryLaneSpan>;

export const TrajectoryWaterfall = z.object({
  runs: z.array(z.tuple([z.number(), z.number()])),
  spans: z.array(TrajectoryLaneSpan),
}) satisfies Codec<T.TrajectoryWaterfall>;

export const TrajectorySummary = z.object({
  runs: z.number(),
  steps: z.number(),
  modelMs: z.number(),
  toolMs: z.number(),
  input: z.number(),
  cacheRead: z.number(),
  output: z.number(),
}) satisfies Codec<T.TrajectorySummary>;

export const TrajectoryStepDuration = z.object({
  seq: z.number(),
  durationMs: z.number(),
}) satisfies Codec<T.TrajectoryStepDuration>;

export const TrajectoryStepMeta = z.object({
  seq: z.number(),
  durationMs: z.number(),
  readableInput: z.exactOptional(z.string()),
  collapsedSummary: z.exactOptional(z.string()),
}) satisfies Codec<T.TrajectoryStepMeta>;

export const SessionTrajectoryProjection = z.object({
  shown: z.array(SessionEvent),
  runs: z.array(TrajectoryRunView),
  waterfall: TrajectoryWaterfall,
  summary: TrajectorySummary,
  stepDurations: z.array(TrajectoryStepDuration),
  stepMeta: z.array(TrajectoryStepMeta),
  telemetry: SessionTelemetry,
}) satisfies Codec<T.SessionTrajectoryProjection>;

export const ActivityStep = z.object({
  step: SessionEvent,
  durationMs: z.exactOptional(z.number()),
}) satisfies Codec<T.ActivityStep>;

export const ActivityEditedFile = z.object({
  path: z.string(),
  line: z.exactOptional(z.number()),
  canDiff: z.boolean(),
}) satisfies Codec<T.ActivityEditedFile>;

export const ActivityCommandPreview = z.object({
  seq: z.number(),
  command: z.string(),
  running: z.boolean(),
  failed: z.boolean(),
}) satisfies Codec<T.ActivityCommandPreview>;

export const TodoStep = z.object({
  title: z.string(),
  status: TodoStepStatus,
}) satisfies Codec<T.TodoStep>;

export const TodoChecklist = z.object({
  seq: z.number(),
  steps: z.array(TodoStep),
  doneCount: z.number(),
  inProgressCount: z.number(),
  failedCount: z.number(),
  totalCount: z.number(),
  activeStep: z.exactOptional(TodoStep),
}) satisfies Codec<T.TodoChecklist>;

export const ActivitySummary = z.object({
  totalSteps: z.number(),
  thinkingCount: z.number(),
  readCount: z.number(),
  searchCount: z.number(),
  editCount: z.number(),
  commandCount: z.number(),
  otherToolCount: z.number(),
  totalTools: z.number(),
  runningCount: z.number(),
  failedCount: z.number(),
  startedAt: z.number(),
  durationMs: z.number(),
  editedFiles: z.array(ActivityEditedFile),
  latestCommand: z.exactOptional(ActivityCommandPreview),
}) satisfies Codec<T.ActivitySummary>;

export const ToolTarget = z.object({
  path: z.string(),
  line: z.exactOptional(z.number()),
  canDiff: z.boolean(),
}) satisfies Codec<T.ToolTarget>;

export const ToolDetails = z.object({
  headline: z.string(),
  formattedInput: z.string(),
  outputLines: z.number(),
}) satisfies Codec<T.ToolDetails>;

export const ChatToolStepProjection = z.object({
  seq: z.number(),
  target: z.exactOptional(ToolTarget),
  details: ToolDetails,
  todo: z.exactOptional(TodoChecklist),
}) satisfies Codec<T.ChatToolStepProjection>;

export const ChatTelemetry = z.object({
  cachedRead: z.number(),
  uncachedInput: z.number(),
  totalInput: z.number(),
  output: z.number(),
  reasoning: z.number(),
  contextUsed: z.number(),
  contextWindow: z.number(),
  contextPct: z.number(),
  cacheHitPct: z.number(),
  turns: z.number(),
  toolCount: z.number(),
  hasData: z.boolean(),
}) satisfies Codec<T.ChatTelemetry>;

export const BoardTextToken = z.object({
  kind: BoardTextTokenKind,
  value: z.string(),
}) satisfies Codec<T.BoardTextToken>;

export const SessionEventPage = z.object({
  events: z.array(SessionEvent),
  hasMore: z.boolean(),
  oldestSeq: z.exactOptional(z.number()),
  newestSeq: z.exactOptional(z.number()),
  trajectory: z.exactOptional(SessionTrajectoryProjection),
}) satisfies Codec<T.SessionEventPage>;

export const SessionContextFile = z.object({
  path: z.string(),
  startLine: z.exactOptional(z.number()),
  endLine: z.exactOptional(z.number()),
}) satisfies Codec<T.SessionContextFile>;

export const SessionOpenWorkspaceInput = z.object({
  sessionId: z.exactOptional(z.string()),
  runtime: z.string(),
  cwd: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  model: z.exactOptional(z.string()),
  effort: z.exactOptional(z.string()),
  permissionMode: z.exactOptional(SessionPermissionMode),
  title: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionOpenWorkspaceInput>;

export const SessionCloseWorkspaceInput = z.object({
  id: z.string(),
}) satisfies Codec<T.SessionCloseWorkspaceInput>;

export const SessionSendInput = z.object({
  id: z.string(),
  text: z.string(),
  attachments: z.exactOptional(z.array(z.string())),
  contextFiles: z.exactOptional(z.array(SessionContextFile)),
}) satisfies Codec<T.SessionSendInput>;

export const SessionRespondPermissionInput = z.object({
  id: z.string(),
  requestId: z.string(),
  decision: SessionPermissionDecision,
  message: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionRespondPermissionInput>;

export const SessionRespondInteractionInput = z.object({
  id: z.string(),
  requestId: z.string(),
  optionId: z.exactOptional(z.string()),
  text: z.exactOptional(z.string()),
  cancelled: z.exactOptional(z.boolean()),
}) satisfies Codec<T.SessionRespondInteractionInput>;

export const SessionSetConfigInput = z.object({
  id: z.string(),
  model: z.exactOptional(z.string()),
  effort: z.exactOptional(z.string()),
  permissionMode: z.exactOptional(SessionPermissionMode),
}) satisfies Codec<T.SessionSetConfigInput>;

export const SessionSwarmMember = z.object({
  name: z.string(),
  conversationId: z.string(),
  role: SessionSwarmRole,
  state: SessionSwarmMemberState,
  wakeMode: z.exactOptional(z.string()),
  waitSince: z.exactOptional(z.number()),
  model: z.exactOptional(z.string()),
  workspaceMode: z.exactOptional(z.string()),
  task: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionSwarmMember>;

export const SessionSwarmThread = z.object({
  id: z.string(),
  title: z.string(),
  goal: z.exactOptional(z.string()),
  members: z.array(z.string()),
}) satisfies Codec<T.SessionSwarmThread>;

export const SessionSwarmMessage = z.object({
  seq: z.number(),
  agent: z.string(),
  text: z.string(),
  time: z.string(),
  kind: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionSwarmMessage>;

export const SessionChildToolCall = z.object({
  name: z.string(),
  args: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionChildToolCall>;

export const SessionChildStep = z.object({
  stepIndex: z.number(),
  source: z.string(),
  kind: z.string(),
  status: z.exactOptional(z.string()),
  createdAt: z.exactOptional(z.string()),
  model: z.exactOptional(z.string()),
  thinking: z.exactOptional(z.string()),
  content: z.exactOptional(z.string()),
  error: z.exactOptional(z.string()),
  toolCalls: z.array(SessionChildToolCall),
  inputTokens: z.exactOptional(z.number()),
  cacheReadTokens: z.exactOptional(z.number()),
  outputTokens: z.exactOptional(z.number()),
}) satisfies Codec<T.SessionChildStep>;

export const SessionChildTranscriptInput = z.object({
  id: z.string(),
  conversationId: z.string(),
  limit: z.exactOptional(z.number()),
}) satisfies Codec<T.SessionChildTranscriptInput>;

export const SessionChildTranscript = z.object({
  conversationId: z.string(),
  steps: z.array(SessionChildStep),
}) satisfies Codec<T.SessionChildTranscript>;

export const SessionCompactInput = z.object({
  id: z.string(),
}) satisfies Codec<T.SessionCompactInput>;

export const SessionCompactResult = z.object({
  id: z.string(),
  compacted: z.boolean(),
  summary: z.exactOptional(z.string()),
  reason: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionCompactResult>;

export const SessionRunCodeInput = z.object({
  id: z.string(),
  script: z.string(),
  seed: z.exactOptional(z.number()),
  timeoutMs: z.exactOptional(z.number()),
  maxSteps: z.exactOptional(z.number()),
}) satisfies Codec<T.SessionRunCodeInput>;

export const SessionRunCodeResult = z.object({
  id: z.string(),
  taskId: z.string(),
  outputJson: z.string(),
  executedSteps: z.number(),
  replayedCalls: z.number(),
  replayedSleeps: z.number(),
  virtualNowMs: z.number(),
}) satisfies Codec<T.SessionRunCodeResult>;

export const SessionEvalRequest = z.object({
  id: z.exactOptional(z.string()),
  on: z.number(),
  want: z.string(),
}) satisfies Codec<T.SessionEvalRequest>;

export const SessionEval = z.object({
  id: z.string(),
  file: z.string(),
}) satisfies Codec<T.SessionEval>;

export const SessionApprovalListInput = z.object({
  id: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionApprovalListInput>;

export const SessionApproval = z.object({
  id: z.string(),
  taskId: z.string(),
  toolCallId: z.string(),
  toolName: z.string(),
  argumentsJson: z.string(),
  reason: z.string(),
  requestedAtMs: z.number(),
}) satisfies Codec<T.SessionApproval>;

export const SessionApprovalResolveInput = z.object({
  id: z.string(),
  taskId: z.string(),
  toolCallId: z.string(),
  approved: z.boolean(),
  reason: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionApprovalResolveInput>;

export const SessionWatchPayload = z.object({
  id: z.string(),
  afterSeq: z.exactOptional(z.number()),
}) satisfies Codec<T.SessionWatchPayload>;
