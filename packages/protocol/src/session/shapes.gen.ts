// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import type { AgentRole, IssueId, Outcome, Retry, SessionId, Spent } from "../common/shapes.gen";
import type { MachinePlatform, MachineStatus } from "../machine/shapes.gen";
import type { Missing } from "../setting/shapes.gen";

export const SessionActionValues = ["run_command", "read_file", "edit_file", "search", "web", "mcp", "wait", "other", "thinking", "speaking_text", "none"] as const;
export type SessionAction = (typeof SessionActionValues)[number];

/**
 * Canonical session lifecycle phase tag (`Phase::_tag` / `PhaseView::_tag`).
 */
export const PhaseKindValues = ["working", "resting", "done", "failed", "closed"] as const;
/**
 * Canonical session lifecycle phase tag (`Phase::_tag` / `PhaseView::_tag`).
 */
export type PhaseKind = (typeof PhaseKindValues)[number];

/**
 * Semantic surface tone token for a [`PhaseKind`], shared across desktop and mobile UI.
 */
export const PhaseToneValues = ["water", "wheat", "leaf", "berry", "muted"] as const;
/**
 * Semantic surface tone token for a [`PhaseKind`], shared across desktop and mobile UI.
 */
export type PhaseTone = (typeof PhaseToneValues)[number];

/**
 * Canonical display metadata for one [`PhaseKind`]: semantic tone, default icon, and i18n key.
 */
export type PhaseSpec = { kind: PhaseKind, tone: PhaseTone, icon: string, i18nKey: string, };

export const PHASE_TONES: Readonly<Record<PhaseKind, PhaseTone>> = {
  "working": "water",
  "resting": "wheat",
  "done": "leaf",
  "failed": "berry",
  "closed": "muted",
};

export const PHASE_SPECS: Readonly<Record<PhaseKind, PhaseSpec>> = {
  "working": { kind: "working", tone: "water", icon: "bolt", i18nKey: "web.session.hub.status.working" },
  "resting": { kind: "resting", tone: "wheat", icon: "wait", i18nKey: "web.session.hub.status.resting" },
  "done": { kind: "done", tone: "leaf", icon: "check", i18nKey: "web.session.hub.status.done" },
  "failed": { kind: "failed", tone: "berry", icon: "cross", i18nKey: "web.session.hub.status.failed" },
  "closed": { kind: "closed", tone: "muted", icon: "wait", i18nKey: "web.session.hub.status.closed" },
};

export const SessionControllerValues = ["user", "issueBoard", "channel", "daemon"] as const;
export type SessionController = (typeof SessionControllerValues)[number];

export const SessionModeValues = ["interactive", "execute", "draft", "review", "collaborate", "daemon"] as const;
export type SessionMode = (typeof SessionModeValues)[number];

export type SessionSubject = { "kind": "issue", id: IssueId, } | { "kind": "channel", id: string, } | { "kind": "workspace", repo: string, } | { "kind": "orchestrator", agentId: string, };

export type ExecutionPolicy = { "kind": "directCwd", repo?: string, permissionMode: SessionPermissionMode, } | { "kind": "sandboxDir" };

export type ContextRef = { "kind": "channel", id: string, };

export type Doing = { action: SessionAction, label: string, };

/**
 * A Doing as the frame tells it: its action in the user's words.
 */
export type DoingView = { action: SessionAction, label: string, actionText: string, };

export type PhaseWorking = { "_tag": "working", since: number, quietSince?: number, retry?: Retry, doing: Doing, };

export type PhaseWorkingView = { "_tag": "working", since: number, quietSince?: number, retry?: Retry, doing: DoingView, };

export type PhaseDone = { "_tag": "done", };

export type PhaseFailed = { "_tag": "failed", };

export type PhaseResting = { "_tag": "resting", };

export const SessionCloseValues = ["merged", "completed", "dismissed", "lost"] as const;
export type SessionClose = (typeof SessionCloseValues)[number];

export type PhaseClosed = { "_tag": "closed", at: number, closed: SessionClose, };

/**
 * Told apart by `_tag`.
 */
export type Phase = PhaseWorking | PhaseDone | PhaseFailed | PhaseResting | PhaseClosed;

export type PhaseView = PhaseWorkingView | PhaseDone | PhaseFailed | PhaseResting | PhaseClosed;

/**
 * What an answer issue concludes, as its helper hands it back.
 */
export type IssueAnswer = { conclusion: string, evidence: Array<string>, unsure: Array<string>, next: Array<string>, };

export type LastRun = { needsReconciliation?: boolean, outcome: Outcome, summary: string, at: number, spent?: Spent,
/**
 * The conclusion it handed back in the block an answer issue asks for, when one could be read.
 */
answer?: IssueAnswer, fix?: Missing, };

export const ToolConnectionStatusValues = ["unknown", "starting", "ready", "failed", "cancelled"] as const;
export type ToolConnectionStatus = (typeof ToolConnectionStatusValues)[number];

export type ToolConnection = { server: string, status: ToolConnectionStatus, reason?: string, };

export const SubagentStatusValues = ["pendingInit", "running", "interrupted", "completed", "errored", "shutdown", "notFound"] as const;
export type SubagentStatus = (typeof SubagentStatusValues)[number];

export const SubagentStepStatusValues = ["pending", "inProgress", "completed"] as const;
export type SubagentStepStatus = (typeof SubagentStepStatusValues)[number];

export type SubagentStep = { step: string, status: SubagentStepStatus, };

export type SubagentThread = { threadId: string, agentName?: string, parentThreadId?: string, turnId?: string, steps?: Array<SubagentStep>, task?: string, status?: SubagentStatus, lastActivity?: string, lastAction?: ToolAction, updatedAt: number, };

export type SubagentWait = { threadId: string, callId: string, targets: Array<string>, };

export type SessionSubagents = { run: string, rootThreadId: string, disconnectedAt?: number, threads: Array<SubagentThread>, waits: Array<SubagentWait>, };

export type FactSessionSubagentsChanged = { "type": "sessionSubagentsChanged", at: number, id: SessionId, subagents?: SessionSubagents, };

export type Session = { id: SessionId, controller: SessionController, role?: AgentRole, subject?: SessionSubject, mode?: SessionMode, name: string, profile?: string, runtime: string, brief: string, cwd?: string, policy: ExecutionPolicy, bindings: Array<ContextRef>, hiredAt: number, runs: number, lastRun?: LastRun, spent?: Spent, subagents?: SessionSubagents, toolConnections?: Array<ToolConnection>, telemetry?: SessionTelemetry,
/**
 * The machine it works on; none for an agent hosted in the server's process.
 */
machine?: string, phase: Phase, };

/**
 * reduce never sees these: the words are the frame's (projection/frame.ts).
 */
export type SessionView = { id: SessionId, controller: SessionController, role?: AgentRole, subject?: SessionSubject, mode?: SessionMode, name: string, profile?: string, runtime: string, brief: string, cwd?: string, policy: ExecutionPolicy, bindings: Array<ContextRef>, hiredAt: number, runs: number, lastRun?: LastRun, spent?: Spent, subagents?: SessionSubagents, toolConnections?: Array<ToolConnection>, telemetry?: SessionTelemetry, machine?: string, phase: PhaseView, phaseText: string,
/**
 * The issue it executes, if any.
 */
issue?: IssueId,
/**
 * The channel it is bound to, if any.
 */
channel?: string,
/**
 * The repository it works in, if any.
 */
repo?: string,
/**
 * The orchestrator a place keeps (a daemon in the orchestrator role).
 */
orchestrator?: boolean,
/**
 * A session the user started on their own, bound to nothing.
 */
freeUser?: boolean, };

export const SessionEventTypeValues = ["run/start", "user/message", "memory/recalled", "assistant/thinking", "assistant/message", "tool/call", "tool/result", "permission/request", "permission/resolved", "interaction/request", "interaction/resolved", "llm/retry", "llm/usage", "run/error", "run/end", "context/compacted", "hook/notice"] as const;
export type SessionEventType = (typeof SessionEventTypeValues)[number];

/**
 * Tagged payload of a [`SessionEvent`], carrying only the fields that belong to each event kind.
 */
export type SessionEventKind = { "type": "run/start", text: string, } | { "type": "user/message", text: string,
/**
 * Attachment ids of the images pasted into the message.
 */
attachments?: Array<string>,
/**
 * The key the client sent it with (`SessionSendInput.send_key`), so the client can tell its own echo apart.
 */
sendKey?: string, } | { "type": "memory/recalled", text: string, } | { "type": "assistant/thinking", text: string, } | { "type": "assistant/message", text: string, } | { "type": "tool/call", text: string, action?: ToolAction, actionText?: string, tool?: string, input?: string,
/**
 * Folded from the matching `tool/result` step by trajectory/watch projection.
 */
output?: string,
/**
 * Folded from the matching `tool/result` step by trajectory/watch projection.
 */
ok?: boolean,
/**
 * Folded from the matching `tool/result` step by trajectory/watch projection.
 */
attachments?: Array<string>, connection?: ToolConnection, } | { "type": "tool/result", call?: number, text: string, output?: string, ok?: boolean,
/**
 * Attachment ids of the images returned by the tool.
 */
attachments?: Array<string>, } | { "type": "permission/request", text: string, tool?: string, input?: string, permission?: SessionPermissionRequest, } | { "type": "permission/resolved", text: string, ok?: boolean, permission?: SessionPermissionRequest, } | { "type": "interaction/request", text: string, interaction?: SessionInteractionRequest, } | { "type": "interaction/resolved", text: string, ok?: boolean, interactionResolution?: SessionInteractionResolution, } | { "type": "llm/retry", text: string, } | { "type": "llm/usage", text: string, tokens?: EventTokens, } | { "type": "run/error", text: string, connection?: ToolConnection,
/**
 * Settings fix target when this step reports a known configuration gap (such as a missing API key).
 */
fix?: Missing, } | { "type": "run/end",
/**
 * Structured run outcome (`done`, `failed`, `interrupted`, etc.) instead of encoding failure in `text`.
 */
outcome?: Outcome, text: string, } | { "type": "context/compacted", text: string, tokens?: EventTokens, } | { "type": "hook/notice", text: string, tool?: string, ok?: boolean, };

export const ToolActionValues = ["run_command", "read_file", "edit_file", "search", "web", "mcp", "wait", "other"] as const;
export type ToolAction = (typeof ToolActionValues)[number];

export type EventTokens = { input: number, cacheRead: number, output: number, cacheWrite?: number, reasoning?: number, contextUsed?: number, contextWindow?: number,
/**
 * What the turn cost, in millionths of a US dollar, when the runtime says.
 */
costMicros?: number, };

/**
 * Aggregated token usage, context saturation, and retry/error counts for a session.
 */
export type SessionTelemetry = { inputTokens: number, cacheReadTokens: number, outputTokens: number, cacheWriteTokens?: number, reasoningTokens?: number, contextUsed?: number, contextWindow?: number, llmRetries: number, runErrors: number, };

export const SessionPermissionModeValues = ["ask", "acceptEdits", "bypass", "readOnly", "plan"] as const;
export type SessionPermissionMode = (typeof SessionPermissionModeValues)[number];

export const SessionPermissionDecisionValues = ["allowOnce", "allowAlways", "deny"] as const;
export type SessionPermissionDecision = (typeof SessionPermissionDecisionValues)[number];

export type SessionPermissionRequest = { requestId: string, tool: string, summary: string, input?: string,
/**
 * A proposed plan (Markdown): allowing approves it and leaves plan mode,
 * denying with a message keeps planning. Never allowed automatically.
 */
plan?: string, };

export type SessionInteractionOption = { id: string, label: string, description?: string, warning?: string, };

export type SessionInteractionRequest = { requestId: string, question: string, options: Array<SessionInteractionOption>, allowCustom: boolean,
/**
 * A short label for the question ("Color").
 */
header?: string,
/**
 * Answered with several `optionIds`.
 */
multiSelect?: boolean, };

/**
 * A command the session takes as `/name` (the runtime's built-ins, skills and custom commands).
 */
export type SessionSlashCommand = { name: string, description?: string, argumentHint?: string, };

export type SessionInteractionResolution = { requestId: string, accepted: boolean, choice?: string, };

export type SessionEvent = { seq: number,
/**
 * Increases when this step's streaming text or input changes; independent of transport delivery order.
 */
revision: number, time: number, run?: string, under?: number, threadId?: string, } & ({ "type": "run/start", text: string, } | { "type": "user/message", text: string,
/**
 * Attachment ids of the images pasted into the message.
 */
attachments?: Array<string>,
/**
 * The key the client sent it with (`SessionSendInput.send_key`), so the client can tell its own echo apart.
 */
sendKey?: string, } | { "type": "memory/recalled", text: string, } | { "type": "assistant/thinking", text: string, } | { "type": "assistant/message", text: string, } | { "type": "tool/call", text: string, action?: ToolAction, actionText?: string, tool?: string, input?: string,
/**
 * Folded from the matching `tool/result` step by trajectory/watch projection.
 */
output?: string,
/**
 * Folded from the matching `tool/result` step by trajectory/watch projection.
 */
ok?: boolean,
/**
 * Folded from the matching `tool/result` step by trajectory/watch projection.
 */
attachments?: Array<string>, connection?: ToolConnection, } | { "type": "tool/result", call?: number, text: string, output?: string, ok?: boolean,
/**
 * Attachment ids of the images returned by the tool.
 */
attachments?: Array<string>, } | { "type": "permission/request", text: string, tool?: string, input?: string, permission?: SessionPermissionRequest, } | { "type": "permission/resolved", text: string, ok?: boolean, permission?: SessionPermissionRequest, } | { "type": "interaction/request", text: string, interaction?: SessionInteractionRequest, } | { "type": "interaction/resolved", text: string, ok?: boolean, interactionResolution?: SessionInteractionResolution, } | { "type": "llm/retry", text: string, } | { "type": "llm/usage", text: string, tokens?: EventTokens, } | { "type": "run/error", text: string, connection?: ToolConnection,
/**
 * Settings fix target when this step reports a known configuration gap (such as a missing API key).
 */
fix?: Missing, } | { "type": "run/end",
/**
 * Structured run outcome (`done`, `failed`, `interrupted`, etc.) instead of encoding failure in `text`.
 */
outcome?: Outcome, text: string, } | { "type": "context/compacted", text: string, tokens?: EventTokens, } | { "type": "hook/notice", text: string, tool?: string, ok?: boolean, });

export const RunTriggerKindValues = ["issue", "comment", "cron", "refine", "runtime"] as const;
export type RunTriggerKind = (typeof RunTriggerKindValues)[number];

export type RunTrigger = { kind: RunTriggerKind, message?: string,
/**
 * Where the input was said and its reply belongs.
 */
channel?: string, cron?: string, missed?: boolean, };

export type Run = {
/**
 * The external worker disconnected before acknowledging its changes.
 */
needsReconciliation?: boolean, id: string, session: SessionId, subagents?: SessionSubagents, triggeredBy: RunTrigger, heard: Array<string>, startedAt: number, endedAt?: number, outcome?: Outcome, summary: string, spent?: Spent,
/**
 * Settings fix target when this run failed because of a known configuration gap.
 */
fix?: Missing, };

export type FactSessionPhaseChanged = { "type": "sessionPhaseChanged", at: number, id: SessionId, phase: Phase, channel?: string, spent?: Spent, brief?: string, };

export type FactSessionChanged = { "type": "sessionChanged", at: number, session: Session, };

export type FactSessionLeft = { "type": "sessionLeft", at: number, id: SessionId, closed?: SessionClose, merged?: number, };

export type FactSessionToolChanged = { "type": "sessionToolChanged", at: number, id: SessionId, connection: ToolConnection, };

export type FactSessionToolsReset = { "type": "sessionToolsReset", at: number, id: SessionId, };

/**
 * A computer the farm's helpers work on. Today the one this server runs on; others join from the command line.
 */
export type Machine = { id: string, name: string,
/**
 * The server's own machine: its helpers run in the server's process.
 */
here: boolean,
/**
 * Reachable now: the server can hire helpers on it.
 */
online: boolean, joinedAt: number, platform?: MachinePlatform, status?: MachineStatus, ephemeral?: boolean, runtimes?: Array<string>, };

export type FactMachineChanged = { "type": "machineChanged", at: number, machine: Machine, };

export type FactMachineRemoved = { "type": "machineRemoved", at: number, id: string, };

/**
 * `PhaseResting` where nothing else is taken: its `_tag` written.
 */
export type PhaseRestingOnly = PhaseResting;

export type SessionStopInput = { id: string, };

export type SessionListInput = { profile?: string, controller?: SessionController, limit?: number, };

export type SessionGetInput = { id: string, };

export type SessionEventListInput = { id: string, run?: string, beforeSeq?: number, afterSeq?: number, limit?: number,
/**
 * When set (and `run`/`after_seq` are unset), returns all events covering the most recent `recent_runs`
 * distinct turns (bounded by `limit`, default 1000) without slicing a turn in half.
 */
recentRuns?: number, };

export type TrajectoryRunView = { run?: string, asked?: SessionEvent, steps: Array<SessionEvent>,
/**
 * This run's own footer numbers (`runs` is 1); idle waits between turns are not model or tool time.
 */
summary: TrajectorySummary, };

export const TrajectoryWaterfallLaneValues = ["asked", "model", "tool"] as const;
export type TrajectoryWaterfallLane = (typeof TrajectoryWaterfallLaneValues)[number];

export type TrajectoryLaneSpan = { lane: TrajectoryWaterfallLane, start: number, end: number, seq: number, };

/**
 * One run on the waterfall: its time range and its share of the track's width.
 */
export type TrajectoryWaterfallRun = { start: number, end: number,
/**
 * Fraction of the track (all shares sum to 1); extreme duration ratios are damped so short runs stay legible.
 */
share: number, };

export type TrajectoryWaterfall = { runs: Array<TrajectoryWaterfallRun>, spans: Array<TrajectoryLaneSpan>, };

export type TrajectorySummary = { runs: number, steps: number, modelMs: number, toolMs: number, input: number, cacheRead: number, output: number, };

export type TrajectoryStepDuration = { seq: number, durationMs: number, };

export type TrajectoryStepMeta = { seq: number, durationMs: number, readableInput?: string, collapsedSummary?: string, toolName?: string, argSummary?: string, resultSummary?: string, target?: ToolTarget, };

export type SessionTrajectoryProjection = { shown: Array<SessionEvent>, runs: Array<TrajectoryRunView>, waterfall: TrajectoryWaterfall, summary: TrajectorySummary, stepDurations: Array<TrajectoryStepDuration>, stepMeta: Array<TrajectoryStepMeta>, telemetry: SessionTelemetry, };

export type ActivityStep = { step: SessionEvent, durationMs?: number, };

export type ActivityEditedFile = { path: string, line?: number, canDiff: boolean, };

export type ActivityCommandPreview = { seq: number, command: string, running: boolean, failed: boolean, };

export const TodoStepStatusValues = ["pending", "in_progress", "done", "skipped", "failed"] as const;
export type TodoStepStatus = (typeof TodoStepStatusValues)[number];

export type TodoStep = { title: string, status: TodoStepStatus, };

export type TodoChecklist = { seq: number, steps: Array<TodoStep>, doneCount: number, inProgressCount: number, failedCount: number, totalCount: number, activeStep?: TodoStep, };

export type ActivitySummary = { totalSteps: number, thinkingCount: number, readCount: number, searchCount: number, editCount: number, commandCount: number, otherToolCount: number, totalTools: number, runningCount: number, failedCount: number, startedAt: number, durationMs: number, editedFiles: Array<ActivityEditedFile>, latestCommand?: ActivityCommandPreview, };

export type ChatFeedItem = { "kind": "step", key: string, step: SessionEvent, durationMs?: number, trailing: boolean, } | { "kind": "activity", key: string, steps: Array<ActivityStep>, summary: ActivitySummary, trailing: boolean, } | { "kind": "subagent", key: string, task: SessionEvent,
/**
 * From the call until the first step after the group.
 */
durationMs?: number, steps: Array<ActivityStep>, summary: ActivitySummary, trailing: boolean, };

export type ToolTarget = { path: string, line?: number, canDiff: boolean, };

export type ToolDetails = { headline: string, formattedInput: string, outputLines: number, };

/**
 * An ANSI colour a command wrote, by its SGR number (30–37 and the bright 90–97).
 */
export const TerminalColorValues = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white", "brightBlack", "brightRed", "brightGreen", "brightYellow", "brightBlue", "brightMagenta", "brightCyan", "brightWhite"] as const;
/**
 * An ANSI colour a command wrote, by its SGR number (30–37 and the bright 90–97).
 */
export type TerminalColor = (typeof TerminalColorValues)[number];

/**
 * A run of command output in one style; escape sequences are already read.
 */
export type TerminalSpan = { text: string, color?: TerminalColor, bold: boolean, dim: boolean, };

/**
 * One line of command output.
 */
export type TerminalLine = { spans: Array<TerminalSpan>, };

/**
 * One input field of a tool call as words, for calls the chat has no richer shape for.
 */
export type ToolField = { key: string, value: string, };

/**
 * What a tool call does, read from its input (and output): the chat's tool cards and permission cards show this
 * instead of raw JSON.
 */
export type ToolPreview = { "kind": "edit", path: string, patch: string, added: number, removed: number,
/**
 * Rows a unified diff view needs for the patch (the longer side of each hunk plus its header).
 */
rows: number,
/**
 * The whole file was written (`Write`).
 */
created: boolean, } | { "kind": "command", command: string, cwd?: string, description?: string,
/**
 * Started in the background; `shell` is the id later calls read it by.
 */
background: boolean, shell?: string, exitCode?: number, output: Array<TerminalLine>,
/**
 * Earlier lines left out of `output`.
 */
hiddenLines: number, } | { "kind": "subagent", description?: string, prompt: string, agent?: string, } | { "kind": "read", path: string, line?: number, } | { "kind": "fields", fields: Array<ToolField>, } | { "kind": "plan", plan: string, outcome: PlanOutcome,
/**
 * What the user asked to change when they kept planning.
 */
feedback?: string, } | { "kind": "web", url?: string, query?: string, excerpt?: string, } | { "kind": "mcp", server: string, tool: string, fields: Array<ToolField>, };

export const PlanOutcomeValues = ["waiting", "approved", "keptPlanning"] as const;
export type PlanOutcome = (typeof PlanOutcomeValues)[number];

export type ChatToolStepProjection = { seq: number, target?: ToolTarget, details: ToolDetails, todo?: TodoChecklist,
/**
 * Edits, commands and subagent calls in their own shape; other calls have none.
 */
preview?: ToolPreview, };

export type ChatTelemetry = { cachedRead: number, uncachedInput: number, totalInput: number, output: number, reasoning: number, contextUsed: number, contextWindow: number, contextPct: number, cacheHitPct: number, turns: number, toolCount: number, hasData: boolean,
/**
 * The session's reported cost so far, in millionths of a US dollar (0 when no turn reported one).
 */
costMicros?: number,
/**
 * The last turn that reported a cost.
 */
lastTurnCostMicros?: number, };

export const BoardTextTokenKindValues = ["text", "mention", "seq", "tag"] as const;
export type BoardTextTokenKind = (typeof BoardTextTokenKindValues)[number];

export type BoardTextToken = { kind: BoardTextTokenKind, value: string, };

export type ChatSessionProjection = { visibleSteps: Array<SessionEvent>, feedItems: Array<ChatFeedItem>, latestTodos?: TodoChecklist, telemetry: ChatTelemetry, toolEntries: Array<ChatToolStepProjection>, };

/**
 * The visible steps from `from` on, replacing those the projection had there.
 */
export type ChatStepSplice = { from: number, steps: Array<SessionEvent>, };

/**
 * The feed items from `from` on, replacing those the projection had there.
 */
export type ChatFeedSplice = { from: number, items: Array<ChatFeedItem>, };

/**
 * The tool entries from `from` on, replacing those the projection had there.
 */
export type ChatToolSplice = { from: number, entries: Array<ChatToolStepProjection>, };

/**
 * How one event changed a watcher's [`ChatSessionProjection`]: each list keeps its items before `from` and takes the
 * rest from the splice. Applying every delta to the `History` snapshot gives exactly the projection of the same events.
 */
export type ChatProjectionDelta = { visible: ChatStepSplice, feed: ChatFeedSplice, tools: ChatToolSplice, latestTodos?: TodoChecklist, telemetry: ChatTelemetry, };

export type SessionEventPage = { events: Array<SessionEvent>, hasMore: boolean, oldestSeq?: number, newestSeq?: number,
/**
 * The server's projection of `events`: what the trajectory views draw (they never fold events themselves).
 */
trajectory: SessionTrajectoryProjection, };

export type SessionContextFile = { path: string, startLine?: number, endLine?: number, };

export type SessionOpenWorkspaceInput = { sessionId?: string, runtime: string, profile?: string, cwd?: string, repo?: string, model?: string, effort?: string, permissionMode?: SessionPermissionMode, title?: string, };

export type SessionCloseWorkspaceInput = { id: string, };

export type SessionWorkspace = { id: SessionId, session: Session, title?: string, model?: string, effort?: string, permissionMode: SessionPermissionMode, };

export type SessionSendInput = { id: string, text: string, attachments?: Array<string>, contextFiles?: Array<SessionContextFile>,
/**
 * Chosen by the client for this message; the `user/message` step it records carries it back.
 */
sendKey?: string, };

export type SessionRespondPermissionInput = { id: string, requestId: string, decision: SessionPermissionDecision, message?: string, };

export type SessionRespondInteractionInput = { id: string, requestId: string, optionId?: string,
/**
 * The options picked on a `multiSelect` question.
 */
optionIds?: Array<string>, text?: string, cancelled?: boolean, };

export type SessionSetConfigInput = { id: string, model?: string, effort?: string, permissionMode?: SessionPermissionMode, };

export const SessionSwarmRoleValues = ["coordinator", "worker"] as const;
export type SessionSwarmRole = (typeof SessionSwarmRoleValues)[number];

export const SessionSwarmMemberStateValues = ["working", "waiting", "stopped", "killed"] as const;
export type SessionSwarmMemberState = (typeof SessionSwarmMemberStateValues)[number];

export type SessionSwarmMember = { name: string, conversationId: string, role: SessionSwarmRole, state: SessionSwarmMemberState, wakeMode?: string, waitSince?: number, model?: string, workspaceMode?: string, workspace?: string, diffAdded?: number, diffRemoved?: number, task?: string, };

export type SessionSwarmThread = { id: string, title: string, goal?: string, members: Array<string>, };

export type SessionSwarmOverview = { goalTitle?: string, goalLine?: string, threads: Array<SessionSwarmThread>, tasks: { [key in string]: string }, };

export type SessionSwarmMessage = { seq: number, agent: string, text: string, time: string, kind?: string, };

export type SessionSwarmState = { swarmId: string, title?: string, workingCount: number, activeCount: number, members: Array<SessionSwarmMember>, overview?: SessionSwarmOverview, messages: Array<SessionSwarmMessage>, totalMessages: number, };

export type SessionChildToolCall = { name: string, args?: string, };

export type SessionChildStep = { stepIndex: number, source: string, kind: string, status?: string, createdAt?: string, model?: string, thinking?: string, content?: string, error?: string, toolCalls: Array<SessionChildToolCall>, inputTokens?: number, cacheReadTokens?: number, outputTokens?: number, };

export type SessionChildTranscriptInput = { id: string, conversationId: string, limit?: number, };

export type SessionChildTranscript = { conversationId: string, steps: Array<SessionChildStep>, };

/**
 * Request to manually compact conversation context for a session.
 */
export type SessionCompactInput = { id: string, };

/**
 * Result of manually compacting conversation context for a session.
 */
export type SessionCompactResult = { id: string, compacted: boolean, summary?: string, reason?: string, };

/**
 * Request to execute a durable CodeMode JavaScript task within a session's context.
 */
export type SessionRunCodeInput = { id: string, script: string, seed?: number, timeoutMs?: number, maxSteps?: number, };

/**
 * Result of a durable CodeMode script execution.
 */
export type SessionRunCodeResult = { id: string, taskId: string, outputJson: string, executedSteps: number, replayedCalls: number, replayedSleeps: number, virtualNowMs: number, };

export type SessionEvalRequest = {
/**
 * Target session or daemon profile id; defaults to the built-in daemon assistant when omitted.
 */
id?: string, on: number, want: string, };

export type SessionEval = { id: string, file: string, };

export type SessionApprovalListInput = { id?: string, };

export type SessionApproval = { id: string, taskId: string, toolCallId: string, toolName: string, argumentsJson: string, reason: string, requestedAtMs: number, };

export type SessionApprovalResolveInput = { id: string, taskId: string, toolCallId: string, approved: boolean, reason?: string, };

export type SessionWatchPayload = { id: string, afterSeq?: number, };

export type SessionWatchEvent = { "kind": "state", session: Session, title?: string, model?: string, effort?: string, permissionMode: SessionPermissionMode, pendingPermissions: Array<SessionPermissionRequest>, pendingInteractions: Array<SessionInteractionRequest>, tokens?: EventTokens, swarm?: SessionSwarmState,
/**
 * The slash commands the live runtime takes; empty when it lists none.
 */
commands?: Array<SessionSlashCommand>, } | { "kind": "history", session: SessionId, projection: ChatSessionProjection, } | { "kind": "event", session: SessionId, event: SessionEvent, delta: ChatProjectionDelta, } | { "kind": "missing", session: SessionId, };
