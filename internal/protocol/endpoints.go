package protocol

import (
	"encoding/json"
	"fmt"
	"sync"
)

// EndpointId is the sequential identifier assigned by Define / DefineExternal for
// every endpoint in Endpoints (including LocalOnly native endpoints).
type EndpointId int

var (
	AllEndpointIds   []EndpointId
	Endpoints        []Endpoint
	endpointChecksMu sync.RWMutex
	endpointChecks   []func(op string, raw json.RawMessage) error
	endpointIdByOp   = make(map[string]EndpointId, 256)
)

func registerEndpoint(spec Endpoint, check func(op string, raw json.RawMessage) error) EndpointId {
	if spec.Op == "" {
		panic("protocol: Define called with empty Endpoint.Op")
	}
	if endpointIdByOp == nil {
		endpointIdByOp = make(map[string]EndpointId, 256)
	}
	if _, dup := endpointIdByOp[spec.Op]; dup {
		panic(fmt.Sprintf("protocol: duplicate endpoint op %q", spec.Op))
	}
	id := EndpointId(len(Endpoints))
	AllEndpointIds = append(AllEndpointIds, id)
	Endpoints = append(Endpoints, spec)
	endpointChecksMu.Lock()
	endpointChecks = append(endpointChecks, check)
	endpointChecksMu.Unlock()
	endpointIdByOp[spec.Op] = id
	return id
}

func bindExternalEndpoint(id EndpointId, noInput, noOutput bool, check func(op string, raw json.RawMessage) error) Endpoint {
	if id < 0 || int(id) >= len(Endpoints) {
		panic(fmt.Sprintf("protocol: BindExternal out-of-range EndpointId %d", id))
	}
	endpointChecksMu.Lock()
	Endpoints[id].NoInput = noInput
	Endpoints[id].NoOutput = noOutput
	endpointChecks[id] = check
	spec := Endpoints[id]
	endpointChecksMu.Unlock()
	return spec
}

// Single-point typed RPC endpoint registry. Declaration order determines
// sequential EndpointId (0..N-1), Endpoints, AllEndpointIds, and the contract
// fingerprint. Adding a new RPC endpoint requires only one Define[Req, Resp] line.
// Typed descriptors for external debug.* ops live in internal/protocol/debug via BindExternal.
var (
	OpAgentList                   = Define[NoInput, []Agent](Endpoint{Op: "agent.list", Module: "agent", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Result: "Vec<Agent>"})
	OpAgentValidate               = Define[AgentValidateRequest, []AgentValidation](Endpoint{Op: "agent.validate", Doc: " The issues of each profile as it would be dispatched now; a draft not saved yet too.", Module: "agent", Can: []Caller{CallerUser, CallerRemote}, Input: "AgentValidateRequest", Result: "Vec<AgentValidation>"})
	OpAgentCreate                 = Define[Agent, Agent](Endpoint{Op: "agent.create", Doc: " Create allocates an identity; callers with an existing identity use save.", Module: "agent", Can: []Caller{CallerUser}, Input: "Agent", Result: "Agent"})
	OpAgentUpdate                 = Define[Agent, Agent](Endpoint{Op: "agent.update", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "Agent", Result: "Agent"})
	OpAgentDelete                 = Define[AgentDeleteInput, NoOutput](Endpoint{Op: "agent.delete", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "AgentDeleteInput"})
	OpAgentTemplateList           = Define[NoInput, []AgentTemplate](Endpoint{Op: "agent.template.list", Doc: " The templates a profile can be installed from: the built-in ones, then those added on this machine.", Module: "agent", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<AgentTemplate>"})
	OpAgentTemplateInstall        = Define[AgentTemplateInstallInput, Agent](Endpoint{Op: "agent.template.install", Doc: " A new profile from a template; installing one again makes another.", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "AgentTemplateInstallInput", Result: "Agent"})
	OpSkillList                   = Define[NoInput, []Skill](Endpoint{Op: "skill.list", Module: "agent", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<Skill>"})
	OpSkillCreate                 = Define[Skill, Skill](Endpoint{Op: "skill.create", Doc: " Create allocates an identity; callers with an existing identity use save.", Module: "agent", Can: []Caller{CallerUser}, Input: "Skill", Result: "Skill"})
	OpSkillUpdate                 = Define[Skill, Skill](Endpoint{Op: "skill.update", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "Skill", Result: "Skill"})
	OpSkillDelete                 = Define[SkillDeleteInput, NoOutput](Endpoint{Op: "skill.delete", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "SkillDeleteInput"})
	OpRuntimeList                 = Define[NoInput, []RuntimeInfo](Endpoint{Op: "runtime.list", Module: "runtime", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<RuntimeInfo>"})
	OpRuntimeRefresh              = Define[RuntimeRefreshInput, RuntimeInfo](Endpoint{Op: "runtime.refresh", Module: "runtime", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "RuntimeRefreshInput", Result: "RuntimeInfo"})
	OpRuntimeSettingUpdate        = Define[RuntimeSettingUpdateInput, RuntimeInfo](Endpoint{Op: "runtime.setting.update", Module: "runtime", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "RuntimeSettingUpdateInput", Result: "RuntimeInfo"})
	OpRuntimeMcpList              = Define[McpListInput, McpListResult](Endpoint{Op: "runtime.mcp.list", Module: "runtime", Can: []Caller{CallerUser, CallerRemote}, Input: "McpListInput", Result: "McpListResult"})
	OpRuntimeMcpInstall           = Define[McpInstallInput, McpListResult](Endpoint{Op: "runtime.mcp.install", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser}, Input: "McpInstallInput", Result: "McpListResult"})
	OpRuntimeMcpUninstall         = Define[McpUninstallInput, McpListResult](Endpoint{Op: "runtime.mcp.uninstall", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser}, Input: "McpUninstallInput", Result: "McpListResult"})
	OpRuntimeMcpServerList        = Define[McpServerListInput, McpServerListResult](Endpoint{Op: "runtime.mcpServer.list", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser, CallerRemote}, Input: "McpServerListInput", Result: "McpServerListResult"})
	OpRuntimeMcpServerSave        = Define[McpServerSaveInput, McpServerListResult](Endpoint{Op: "runtime.mcpServer.save", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser}, Input: "McpServerSaveInput", Result: "McpServerListResult"})
	OpRuntimeMcpServerToggle      = Define[McpServerToggleInput, McpServerListResult](Endpoint{Op: "runtime.mcpServer.toggle", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser}, Input: "McpServerToggleInput", Result: "McpServerListResult"})
	OpRuntimeMcpServerRemove      = Define[McpServerRemoveInput, McpServerListResult](Endpoint{Op: "runtime.mcpServer.remove", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser}, Input: "McpServerRemoveInput", Result: "McpServerListResult"})
	OpMemoryList                  = Define[MemoryListInput, MemoryList](Endpoint{Op: "memory.list", Doc: " An agent's memories from the database and its configured sources.", Module: "memory", About: []string{"agent"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "MemoryListInput", Result: "MemoryList"})
	OpMemoryRecall                = Define[MemoryRecallInput, RecallPreview](Endpoint{Op: "memory.recall", Doc: " What the agent would recall for this repo and input.", Module: "memory", About: []string{"agent"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "MemoryRecallInput", Result: "RecallPreview"})
	OpMemoryCreate                = Define[MemoryCreateInput, Memory](Endpoint{Op: "memory.create", Module: "memory", About: []string{"agent"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "MemoryCreateInput", Result: "Memory"})
	OpMemorySearch                = Define[MemorySearchInput, MemorySearch](Endpoint{Op: "memory.search", Doc: " Memories whose words match, from every source the agent has; none named is every profile's.", Module: "memory", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "MemorySearchInput", Result: "MemorySearch"})
	OpMemoryDelete                = Define[MemoryDeleteInput, NoOutput](Endpoint{Op: "memory.delete", Module: "memory", About: []string{"agent", "memory"}, Can: []Caller{CallerUser, CallerRemote}, DryRun: "memory.previewDelete", Input: "MemoryDeleteInput"})
	OpMemoryPreviewDelete         = Define[MemoryDeleteInput, Preview](Endpoint{Op: "memory.previewDelete", Doc: " What delete would do, refused as it would be; nothing changes.", Module: "memory", About: []string{"agent", "memory"}, Can: []Caller{CallerUser, CallerRemote}, Input: "MemoryDeleteInput", Result: "Preview"})
	OpGithubGet                   = Define[NoInput, GitHubStatus](Endpoint{Op: "github.get", Module: "repo", Can: []Caller{CallerUser, CallerRemote}, Result: "GitHubStatus"})
	OpGithubRefresh               = Define[NoInput, GitHubStatus](Endpoint{Op: "github.refresh", Module: "repo", Can: []Caller{CallerUser, CallerRemote}, Result: "GitHubStatus"})
	OpRepoList                    = Define[NoInput, []RepoSummary](Endpoint{Op: "repo.list", Module: "repo", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Result: "Vec<RepoSummary>"})
	OpRepoValidate                = Define[NewRepo, Validation](Endpoint{Op: "repo.validate", Doc: " The first thing Create would refuse in this repo, without making it.", Module: "repo", Can: []Caller{CallerUser, CallerRemote}, Input: "NewRepo", Result: "Validation"})
	OpRepoCreate                  = Define[NewRepo, RepoSummary](Endpoint{Op: "repo.create", Module: "repo", Can: []Caller{CallerUser, CallerRemote}, Input: "NewRepo", Result: "RepoSummary"})
	OpRepoMount                   = Define[MountRepo, RepoSummary](Endpoint{Op: "repo.mount", Module: "repo", Can: []Caller{CallerUser}, Input: "MountRepo", Result: "RepoSummary"})
	OpRepoUnmount                 = Define[RepoUnmountInput, NoOutput](Endpoint{Op: "repo.unmount", Module: "repo", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "RepoUnmountInput"})
	OpRepoTemplateList            = Define[RepoTemplateListInput, RepoTemplates](Endpoint{Op: "repo.template.list", Module: "repo", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "RepoTemplateListInput", Result: "RepoTemplates"})
	OpSessionStop                 = Define[SessionStopInput, NoOutput](Endpoint{Op: "session.stop", Doc: " Stops a session's turn; it stays, and a comment starts the next.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "SessionStopInput"})
	OpSessionList                 = Define[SessionListInput, []Session](Endpoint{Op: "session.list", Module: "session", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "SessionListInput", Result: "Vec<Session>"})
	OpSessionGet                  = Define[SessionGetInput, Session](Endpoint{Op: "session.get", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "SessionGetInput", Result: "Session"})
	OpSessionEventList            = Define[SessionEventListInput, SessionEventPage](Endpoint{Op: "session.event.list", Doc: " Its log, oldest first. `run` narrows to one run; cursor fields page history.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "SessionEventListInput", Result: "SessionEventPage"})
	OpSessionOpenWorkspace        = Define[SessionOpenWorkspaceInput, SessionWorkspace](Endpoint{Op: "session.openWorkspace", Module: "session", Can: []Caller{CallerUser, CallerRemote}, Input: "SessionOpenWorkspaceInput", Result: "SessionWorkspace"})
	OpSessionCloseWorkspace       = Define[SessionCloseWorkspaceInput, NoOutput](Endpoint{Op: "session.closeWorkspace", Doc: " Closes a direct workspace chat session, aborting any running turn without touching the project directory.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionCloseWorkspaceInput"})
	OpSessionSend                 = Define[SessionSendInput, Session](Endpoint{Op: "session.send", Doc: " Starts a turn when idle; steers the current turn when working.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionSendInput", Result: "Session"})
	OpSessionRespondPermission    = Define[SessionRespondPermissionInput, NoOutput](Endpoint{Op: "session.respondPermission", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionRespondPermissionInput"})
	OpSessionRespondInteraction   = Define[SessionRespondInteractionInput, NoOutput](Endpoint{Op: "session.respondInteraction", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionRespondInteractionInput"})
	OpSessionSetConfig            = Define[SessionSetConfigInput, SessionWorkspace](Endpoint{Op: "session.setConfig", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionSetConfigInput", Result: "SessionWorkspace"})
	OpSessionChildTranscript      = Define[SessionChildTranscriptInput, SessionChildTranscript](Endpoint{Op: "session.childTranscript", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionChildTranscriptInput", Result: "SessionChildTranscript"})
	OpSessionCompact              = Define[SessionCompactInput, SessionCompactResult](Endpoint{Op: "session.compact", Doc: " Manually triggers context compaction for a durable or runtime session.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionCompactInput", Result: "SessionCompactResult"})
	OpSessionEvalCreate           = Define[SessionEvalRequest, SessionEval](Endpoint{Op: "session.eval.create", Doc: " Saves the turn begun at a step of a session's log as an eval case with expected behavior.", Module: "session", Can: []Caller{CallerUser, CallerRemote}, Input: "SessionEvalRequest", Result: "SessionEval"})
	OpSessionApprovalList         = Define[SessionApprovalListInput, []SessionApproval](Endpoint{Op: "session.approval.list", Doc: " Lists pending durable tool approvals for a session.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "SessionApprovalListInput", Result: "Vec<SessionApproval>"})
	OpSessionApprovalResolve      = Define[SessionApprovalResolveInput, NoOutput](Endpoint{Op: "session.approval.resolve", Doc: " Approves or rejects a pending durable tool approval for a session.", Module: "session", About: []string{"id", "taskId", "toolCallId"}, Can: []Caller{CallerUser}, Input: "SessionApprovalResolveInput"})
	OpIssueCommentList            = Define[IssueCommentListInput, []IssueComment](Endpoint{Op: "issue.comment.list", Doc: " Lists standalone comments attached directly to an issue, oldest first.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "IssueCommentListInput", Result: "Vec<IssueComment>"})
	OpIssueCommentCreate          = Define[IssueCommentCreateInput, Applied](Endpoint{Op: "issue.comment.create", Doc: " To the issue's newest session, as the user: a comment is on the issue, not on one step. A closed issue is refused: reopen it.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "IssueCommentCreateInput", Result: "Applied"})
	OpIssueCommentDelete          = Define[IssueCommentDeleteInput, NoOutput](Endpoint{Op: "issue.comment.delete", Doc: " Deletes a standalone comment belonging to an issue.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "IssueCommentDeleteInput"})
	OpIssueDiffGet                = Define[IssueDiffGetInput, Changes](Endpoint{Op: "issue.diff.get", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "IssueDiffGetInput", Result: "Changes"})
	OpIssueHistoryList            = Define[NoInput, []IssueHistory](Endpoint{Op: "issue.history.list", Doc: " One joined read of issues and their real sessions, including explicit missing records.", Module: "issue", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<IssueHistory>"})
	OpIssueList                   = Define[IssueFilter, []Issue](Endpoint{Op: "issue.list", Doc: " The open issues by default, the newest first; the filter narrows them.", Module: "issue", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "IssueFilter", Result: "Vec<Issue>"})
	OpIssueReview                 = Define[IssueReviewInput, Issue](Endpoint{Op: "issue.review", Doc: " A verdict on what was handed back; a pass only makes it ready, completing it is issue.status.update to done.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "IssueReviewInput", Result: "Issue"})
	OpIssueGet                    = Define[IssueGetInput, Issue](Endpoint{Op: "issue.get", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "IssueGetInput", Result: "Issue"})
	OpIssueTimelineGet            = Define[IssueTimelineGetInput, IssueTimeline](Endpoint{Op: "issue.timeline.get", Doc: " The issue's milestones, newest first, and what all its runs cost.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "IssueTimelineGetInput", Result: "IssueTimeline"})
	OpIssueCreate                 = Define[IssueRequest, AppliedIssue](Endpoint{Op: "issue.create", Module: "issue", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "IssueRequest", Result: "AppliedIssue"})
	OpIssueUpdate                 = Define[IssueUpdateInput, AppliedIssue](Endpoint{Op: "issue.update", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "IssueUpdateInput", Result: "AppliedIssue"})
	OpIssueDelete                 = Define[IssueDeleteInput, NoOutput](Endpoint{Op: "issue.delete", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, DryRun: "issue.previewDelete", Input: "IssueDeleteInput"})
	OpIssuePreviewDelete          = Define[IssueDeleteInput, Preview](Endpoint{Op: "issue.previewDelete", Doc: " What issue.delete would do, refused as it would be; nothing changes.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "IssueDeleteInput", Result: "Preview"})
	OpIssueStatusUpdate           = Define[IssueStatusUpdateInput, AppliedIssue](Endpoint{Op: "issue.status.update", Doc: " Moving an issue is what it does, by where it stands: todo sends it out (or waits for room), or back from review is another round (the words are the findings.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, DryRun: "issue.status.previewUpdate", Input: "IssueStatusUpdateInput", Result: "AppliedIssue"})
	OpIssueStatusPreviewUpdate    = Define[IssueStatusUpdateInput, Preview](Endpoint{Op: "issue.status.previewUpdate", Doc: " What issue.status.update would do with the same body, refused as it would be; nothing changes.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "IssueStatusUpdateInput", Result: "Preview"})
	OpIssueRetroGet               = Define[IssueRetroGetInput, IssueRetroReport](Endpoint{Op: "issue.retro.get", Doc: " Deterministic issue cycle-time and retro analytics for a time window.", Module: "issue", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "IssueRetroGetInput", Result: "IssueRetroReport"})
	OpIssueDigestGet              = Define[IssueDigestGetInput, MorningDigest](Endpoint{Op: "issue.digest.get", Doc: " Three-part morning digest combining overnight progress, repo health, and confirmable backlog triage.", Module: "issue", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "IssueDigestGetInput", Result: "MorningDigest"})
	OpIssueTriageList             = Define[NoInput, []BacklogTriageSuggestion](Endpoint{Op: "issue.triage.list", Doc: " Pending backlog triage suggestions awaiting explicit user confirmation.", Module: "issue", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Result: "Vec<BacklogTriageSuggestion>"})
	OpIssueTriageSuggest          = Define[BacklogTriageSuggestInput, BacklogTriageSuggestion](Endpoint{Op: "issue.triage.suggest", Doc: " Proposes a non-destructive triage suggestion for a backlog issue without overwriting its fields.", Module: "issue", About: []string{"issueId"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "BacklogTriageSuggestInput", Result: "BacklogTriageSuggestion"})
	OpIssueTriageConfirm          = Define[BacklogTriageConfirmInput, AppliedIssue](Endpoint{Op: "issue.triage.confirm", Doc: " Applies a pending backlog triage suggestion after explicit user click/confirmation.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "BacklogTriageConfirmInput", Result: "AppliedIssue"})
	OpIssueTriageDismiss          = Define[BacklogTriageDismissInput, NoOutput](Endpoint{Op: "issue.triage.dismiss", Doc: " Dismisses a pending backlog triage suggestion without modifying the issue.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "BacklogTriageDismissInput"})
	OpCronCreate                  = Define[CronRequest, Cron](Endpoint{Op: "cron.create", Module: "cron", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "CronRequest", Result: "Cron"})
	OpCronList                    = Define[NoInput, []Cron](Endpoint{Op: "cron.list", Module: "cron", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Result: "Vec<Cron>"})
	OpCronUpdate                  = Define[CronUpdateInput, NoOutput](Endpoint{Op: "cron.update", Doc: " Only what the body gives changes.", Module: "cron", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "CronUpdateInput"})
	OpCronDelete                  = Define[CronDeleteInput, NoOutput](Endpoint{Op: "cron.delete", Module: "cron", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "CronDeleteInput"})
	OpChannelMessageSend          = Define[SayRequest, NoOutput](Endpoint{Op: "channel.message.send", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "SayRequest"})
	OpChannelCreate               = Define[ChannelRequest, string](Endpoint{Op: "channel.create", Module: "channel", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "ChannelRequest", Result: "String"})
	OpChannelUpdate               = Define[ChannelUpdateInput, NoOutput](Endpoint{Op: "channel.update", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "ChannelUpdateInput"})
	OpChannelMessageList          = Define[ChannelMessageListInput, []ChatMessage](Endpoint{Op: "channel.message.list", Doc: " Lists messages in a channel, oldest first.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "ChannelMessageListInput", Result: "Vec<ChatMessage>"})
	OpChannelMarkRead             = Define[ChannelMarkReadInput, NoOutput](Endpoint{Op: "channel.markRead", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelMarkReadInput"})
	OpChannelMessageUpdate        = Define[MessageEdit, ChatMessage](Endpoint{Op: "channel.message.update", Doc: " The user's own words, changed; nobody is told again.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "MessageEdit", Result: "ChatMessage"})
	OpChannelMessageDelete        = Define[ChannelMessageDeleteInput, NoOutput](Endpoint{Op: "channel.message.delete", Doc: " Any message: its words go, its number stays, and what it still had to hand is dropped.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelMessageDeleteInput"})
	OpChannelMessageSearch        = Define[MessageSearch, []MessageHit](Endpoint{Op: "channel.message.search", Module: "channel", Can: []Caller{CallerUser, CallerRemote}, Input: "MessageSearch", Result: "Vec<MessageHit>"})
	OpChannelReactionSet          = Define[ReactionSet, ChatMessage](Endpoint{Op: "channel.reaction.set", Doc: " The user's reaction on or off; as it already is, nothing changes.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ReactionSet", Result: "ChatMessage"})
	OpChannelPinSet               = Define[ChannelPinSetInput, ChatMessage](Endpoint{Op: "channel.pin.set", Doc: " The message pinned or not; as it already is, nothing changes.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelPinSetInput", Result: "ChatMessage"})
	OpChannelPinList              = Define[ChannelPinListInput, []ChatMessage](Endpoint{Op: "channel.pin.list", Doc: " A channel's pinned messages, newest pinned first.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelPinListInput", Result: "Vec<ChatMessage>"})
	OpChannelThreadCreate         = Define[ChannelThreadCreateInput, string](Endpoint{Op: "channel.thread.create", Doc: " The thread under a message, made if it has none: its id. requestKey: as IssueRequest's.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelThreadCreateInput", Result: "String"})
	OpChannelArchiveSet           = Define[OnSet, NoOutput](Endpoint{Op: "channel.archive.set", Doc: " Out of the sidebar and the thread lists (on), or back. its messages and address stay.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "OnSet"})
	OpChannelDelete               = Define[ChannelDeleteInput, NoOutput](Endpoint{Op: "channel.delete", Doc: " A channel nothing points at any more, with its threads and messages.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, DryRun: "channel.previewDelete", Input: "ChannelDeleteInput"})
	OpChannelPreviewDelete        = Define[ChannelDeleteInput, Preview](Endpoint{Op: "channel.previewDelete", Doc: " What channel.delete would do, refused as it would be; nothing changes.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelDeleteInput", Result: "Preview"})
	OpChannelDirectCreate         = Define[ChannelDirectCreateInput, string](Endpoint{Op: "channel.direct.create", Doc: " The user's direct channel with a bot (or another participant), made if there is none: its id.", Module: "channel", About: []string{"agent"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelDirectCreateInput", Result: "String"})
	OpChannelNotifySet            = Define[NotifyRequest, NoOutput](Endpoint{Op: "channel.notify.set", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NotifyRequest"})
	OpChannelMarkUnread           = Define[ChannelMarkUnreadInput, NoOutput](Endpoint{Op: "channel.markUnread", Doc: " The user's read moved back to just before this message.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelMarkUnreadInput"})
	OpChannelList                 = Define[NoInput, []Channel](Endpoint{Op: "channel.list", Doc: " Every channel and direct channel, the default first.", Module: "channel", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Result: "Vec<Channel>"})
	OpChannelUnreadList           = Define[NoInput, []ChannelUnread](Endpoint{Op: "channel.unread.list", Doc: " The places the caller has not read all of, the newest first.", Module: "channel", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Result: "Vec<ChannelUnread>"})
	OpConnectorLogin              = Define[ConnectorLoginInput, ConnectorStatus](Endpoint{Op: "connector.login", Module: "connector", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "ConnectorLoginInput", Result: "ConnectorStatus"})
	OpConnectorVerify             = Define[ConnectorVerifyInput, ConnectorStatus](Endpoint{Op: "connector.verify", Module: "connector", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "ConnectorVerifyInput", Result: "ConnectorStatus"})
	OpConnectorLogout             = Define[ConnectorLogoutInput, ConnectorStatus](Endpoint{Op: "connector.logout", Module: "connector", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "ConnectorLogoutInput", Result: "ConnectorStatus"})
	OpConnectorChannelSet         = Define[ConnectorChannelSetInput, ConnectorStatus](Endpoint{Op: "connector.channel.set", Module: "connector", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "ConnectorChannelSetInput", Result: "ConnectorStatus"})
	OpConnectorOutboxClear        = Define[ConnectorOutboxClearInput, ConnectorOutboxClearResult](Endpoint{Op: "connector.outbox.clear", Module: "connector", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "ConnectorOutboxClearInput", Result: "ConnectorOutboxClearResult"})
	OpMediaDialogueCreate         = Define[MediaSpeakersRequest, MediaAudioJob](Endpoint{Op: "media.dialogue.create", Module: "media", Can: []Caller{CallerUser, CallerBot}, Input: "MediaSpeakersRequest", Result: "MediaAudioJob"})
	OpMediaVoiceDesignCreate      = Define[MediaVoiceDesignRequest, MediaAudioJob](Endpoint{Op: "media.voiceDesign.create", Module: "media", Can: []Caller{CallerUser, CallerBot}, Input: "MediaVoiceDesignRequest", Result: "MediaAudioJob"})
	OpMediaCloneCreate            = Define[MediaCloneRequest, MediaAudioJob](Endpoint{Op: "media.clone.create", Module: "media", Can: []Caller{CallerUser}, Input: "MediaCloneRequest", Result: "MediaAudioJob"})
	OpMediaTranscriptionCreate    = Define[MediaTranscriptionRequest, MediaAudioJob](Endpoint{Op: "media.transcription.create", Module: "media", Can: []Caller{CallerUser}, Input: "MediaTranscriptionRequest", Result: "MediaAudioJob"})
	OpMediaAudioResume            = Define[MediaJobRequest, MediaAudioJob](Endpoint{Op: "media.audio.resume", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "MediaAudioJob"})
	OpMediaAudioPreviewCleanup    = Define[MediaJobRequest, Preview](Endpoint{Op: "media.audio.previewCleanup", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "Preview"})
	OpMediaAudioCleanup           = Define[MediaJobRequest, MediaAudioJob](Endpoint{Op: "media.audio.cleanup", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, DryRun: "media.audio.previewCleanup", Input: "MediaJobRequest", Result: "MediaAudioJob"})
	OpMediaInputCreate            = Define[MediaInputRequest, MediaInput](Endpoint{Op: "media.input.create", Module: "media", Can: []Caller{CallerUser}, Input: "MediaInputRequest", Result: "MediaInput"})
	OpMediaInputAdopt             = Define[MediaInputAdoptInput, MediaInput](Endpoint{Op: "media.input.adopt", Doc: " A kept attachment (a library item) taken as an input, checked as an upload is.", Module: "media", Can: []Caller{CallerUser}, Input: "MediaInputAdoptInput", Result: "MediaInput"})
	OpMediaInputList              = Define[NoInput, []MediaInput](Endpoint{Op: "media.input.list", Module: "media", Can: []Caller{CallerUser}, Result: "Vec<MediaInput>"})
	OpMediaInputDelete            = Define[MediaJobRequest, NoOutput](Endpoint{Op: "media.input.delete", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest"})
	OpMediaImageCreate            = Define[MediaImageRequest, MediaImageJob](Endpoint{Op: "media.image.create", Module: "media", Can: []Caller{CallerUser, CallerBot}, Input: "MediaImageRequest", Result: "MediaImageJob"})
	OpMediaUnderstandingCreate    = Define[MediaUnderstandingRequest, MediaUnderstandingJob](Endpoint{Op: "media.understanding.create", Module: "media", Can: []Caller{CallerUser}, Input: "MediaUnderstandingRequest", Result: "MediaUnderstandingJob"})
	OpMediaUnderstandingAuthorize = Define[MediaUnderstandingAuthorizationRequest, MediaUnderstandingJob](Endpoint{Op: "media.understanding.authorize", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaUnderstandingAuthorizationRequest", Result: "MediaUnderstandingJob"})
	OpMediaUnderstandingStart     = Define[MediaJobRequest, MediaUnderstandingJob](Endpoint{Op: "media.understanding.start", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser, CallerBot}, Input: "MediaJobRequest", Result: "MediaUnderstandingJob"})
	OpMediaSpeechCreate           = Define[MediaSpeechRequest, MediaSpeechJob](Endpoint{Op: "media.speech.create", Module: "media", Can: []Caller{CallerUser, CallerBot}, Input: "MediaSpeechRequest", Result: "MediaSpeechJob"})
	OpMediaSpeechResume           = Define[MediaJobRequest, MediaSpeechJob](Endpoint{Op: "media.speech.resume", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "MediaSpeechJob"})
	OpMediaUnderstandingCleanup   = Define[MediaJobRequest, MediaUnderstandingJob](Endpoint{Op: "media.understanding.cleanup", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "MediaUnderstandingJob"})
	OpMediaJobGet                 = Define[MediaJobRequest, MediaJob](Endpoint{Op: "media.job.get", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser, CallerBot}, Input: "MediaJobRequest", Result: "MediaJob"})
	OpMediaJobCancel              = Define[MediaJobRequest, MediaJob](Endpoint{Op: "media.job.cancel", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser, CallerBot}, Input: "MediaJobRequest", Result: "MediaJob"})
	OpMediaJobPreviewRelease      = Define[MediaJobRequest, Preview](Endpoint{Op: "media.job.previewRelease", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "Preview"})
	OpMediaJobRelease             = Define[MediaJobRequest, MediaJob](Endpoint{Op: "media.job.release", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, DryRun: "media.job.previewRelease", Input: "MediaJobRequest", Result: "MediaJob"})
	OpMediaJobDownload            = Define[MediaJobRequest, MediaJob](Endpoint{Op: "media.job.download", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser, CallerBot}, Input: "MediaJobRequest", Result: "MediaJob"})
	OpMediaJobList                = Define[NoInput, []MediaJob](Endpoint{Op: "media.job.list", Module: "media", Can: []Caller{CallerUser, CallerBot}, Result: "Vec<MediaJob>"})
	OpLibraryItemList             = Define[LibraryListRequest, LibraryItems](Endpoint{Op: "library.item.list", Doc: " Newest first.", Module: "media", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "LibraryListRequest", Result: "LibraryItems"})
	OpLibraryItemAdd              = Define[LibraryAddRequest, LibraryItem](Endpoint{Op: "library.item.add", Module: "media", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "LibraryAddRequest", Result: "LibraryItem"})
	OpLibraryItemDelete           = Define[LibraryItemDeleteInput, NoOutput](Endpoint{Op: "library.item.delete", Doc: " Only the item goes: a message that has the file still opens it.", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "LibraryItemDeleteInput"})
	OpVoiceMossVerify             = Define[NoInput, Validation](Endpoint{Op: "voice.moss.verify", Doc: " Whether MOSS Live takes the key: a session is attached and closed again, nothing is said.", Module: "voice", Can: []Caller{CallerUser}, Result: "Validation"})
	OpNoteList                    = Define[NoteListRequest, []Note](Endpoint{Op: "note.list", Doc: " Notes filtered by channel, issue, noteType, or parentId, newest first.", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteListRequest", Result: "Vec<Note>"})
	OpNoteGet                     = Define[NoteGetInput, Note](Endpoint{Op: "note.get", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteGetInput", Result: "Note"})
	OpNoteContentGet              = Define[NoteReadRequest, NoteContent](Endpoint{Op: "note.content.get", Doc: " Reads the note's primary entry file content (optionally at a historical immutable snapshot version).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteReadRequest", Result: "NoteContent"})
	OpNoteCreate                  = Define[NoteRequest, Note](Endpoint{Op: "note.create", Doc: " Creates a new directory-backed note seeded with starter files for its `noteType`.", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteRequest", Result: "Note"})
	OpNoteVersionCreate           = Define[NoteVersionRequest, Note](Endpoint{Op: "note.version.create", Doc: " Cuts a new immutable directory snapshot version over the latest state.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteVersionRequest", Result: "Note"})
	OpNoteUpdate                  = Define[NoteUpdateRequest, Note](Endpoint{Op: "note.update", Doc: " Updates a note's title, parent, sort order, or linked issue.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteUpdateRequest", Result: "Note"})
	OpNoteDelete                  = Define[NoteDeleteInput, NoOutput](Endpoint{Op: "note.delete", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteDeleteInput"})
	OpNoteTreeMove                = Define[NoteTreeMoveRequest, Note](Endpoint{Op: "note.tree.move", Doc: " Moves a note within the page tree hierarchy (enforcing cycle protection).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteTreeMoveRequest", Result: "Note"})
	OpNoteLinkList                = Define[EntityLinkListRequest, EntityLinkListResult](Endpoint{Op: "note.link.list", Doc: " Lists outgoing `[[note:...]]`/`[[issue:...]]` links and backlinks for an entity.", Module: "note", About: []string{"entityId"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "EntityLinkListRequest", Result: "EntityLinkListResult"})
	OpNoteDocView                 = Define[NoteDocViewRequest, DocView](Endpoint{Op: "note.doc.view", Doc: " Projects a `doc` note's blocks, slide count, word count, and extracted links.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteDocViewRequest", Result: "DocView"})
	OpNoteDocAppendBlock          = Define[NoteDocAppendBlockRequest, DocView](Endpoint{Op: "note.doc.appendBlock", Doc: " Appends a DocBlock to a `doc` note cleanly via Loro CRDT.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteDocAppendBlockRequest", Result: "DocView"})
	OpNoteDocApplyOps             = Define[NoteDocApplyOpsRequest, DocView](Endpoint{Op: "note.doc.applyOps", Doc: " Applies incremental `DocMutationOp`s to a `doc` note cleanly via Loro CRDT.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteDocApplyOpsRequest", Result: "DocView"})
	OpNoteCanvasApplyTemplate     = Define[NoteCanvasApplyTemplateRequest, NoteCanvasApplyTemplateResult](Endpoint{Op: "note.canvas.applyTemplate", Doc: " Applies a curated 4-zone meeting template (`apply`) or reorganizes existing board elements into it (`organize`).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteCanvasApplyTemplateRequest", Result: "NoteCanvasApplyTemplateResult"})
	OpNoteBaseView                = Define[BaseViewRequest, BaseViewSnapshot](Endpoint{Op: "note.base.view", Doc: " Projects a filtered, sorted, grouped, and summarized Multi-Dimensional Base sheet.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "BaseViewRequest", Result: "BaseViewSnapshot"})
	OpNoteAnnotationUpsert        = Define[NoteAnnotationUpsertRequest, NoteAnnotationMutationResult](Endpoint{Op: "note.annotation.upsert", Doc: " Upserts a non-destructive `MediaAnnotation` on a `doc` media/compare block or `media` note and optionally syncs its linked `base` row.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteAnnotationUpsertRequest", Result: "NoteAnnotationMutationResult"})
	OpNoteTypeList                = Define[NoInput, []NoteTypeInfo](Endpoint{Op: "note.type.list", Doc: " All 4 consolidated note primitives (`doc`, `base`, `canvas`, `media`).", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Result: "Vec<NoteTypeInfo>"})
	OpNoteTypeRead                = Define[NoteTypeReadRequest, NoteTypeGuide](Endpoint{Op: "note.type.read", Doc: " A note primitive's SKILL.md guide or one of its named reference chapters.", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteTypeReadRequest", Result: "NoteTypeGuide"})
	OpNoteFileList                = Define[NoteFileListRequest, NoteFileListResult](Endpoint{Op: "note.file.list", Doc: " Lists files (`manifest.json`, `structure/*`, `asset/*`) inside a note directory.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteFileListRequest", Result: "NoteFileListResult"})
	OpNoteFileGet                 = Define[NoteFileGetRequest, NoteFileContent](Endpoint{Op: "note.file.get", Doc: " Reads one file by relative path inside a note directory (or historical version snapshot).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteFileGetRequest", Result: "NoteFileContent"})
	OpNoteFileWrite               = Define[NoteFileWriteRequest, NoteFileWriteResult](Endpoint{Op: "note.file.write", Doc: " Atomically writes one or more files into `structure/` or `asset/` with origin attribution and collab sync.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteFileWriteRequest", Result: "NoteFileWriteResult"})
	OpNoteFileDelete              = Define[NoteFileDeleteRequest, NoteFileDeleteResult](Endpoint{Op: "note.file.delete", Doc: " Deletes a relative path under `structure/` or `asset/` with origin attribution and collab sync.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteFileDeleteRequest", Result: "NoteFileDeleteResult"})
	OpNoteSuggestionList          = Define[NoteSuggestionListInput, []Suggestion](Endpoint{Op: "note.suggestion.list", Doc: " The open and resolved suggestions on a note, oldest first.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteSuggestionListInput", Result: "Vec<Suggestion>"})
	OpNoteSuggestionCreate        = Define[NoteSuggestionCreateInput, Suggestion](Endpoint{Op: "note.suggestion.create", Doc: " A proposed edit to a file or structured target inside a note directory.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteSuggestionCreateInput", Result: "Suggestion"})
	OpNoteSuggestionAccept        = Define[NoteSuggestionAcceptInput, Suggestion](Endpoint{Op: "note.suggestion.accept", Doc: " Accepts a pending suggestion and applies it to the note directory and collab state.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteSuggestionAcceptInput", Result: "Suggestion"})
	OpNoteSuggestionReject        = Define[NoteSuggestionAcceptInput, Suggestion](Endpoint{Op: "note.suggestion.reject", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteSuggestionAcceptInput", Result: "Suggestion"})
	OpNotePresenceUpdate          = Define[NotePresenceUpdateRequest, NoOutput](Endpoint{Op: "note.presence.update", Doc: " Ephemeral live presence update (cursor, selection, highlight, viewport); never persisted to SQLite.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NotePresenceUpdateRequest"})
	OpNoteHistoryList             = Define[NoteHistoryListRequest, []NoteHistoryEntry](Endpoint{Op: "note.history.list", Doc: " Collaborative commit history timeline, newest first.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryListRequest", Result: "Vec<NoteHistoryEntry>"})
	OpNoteHistoryPreview          = Define[NoteHistoryPreviewRequest, NoteHistoryPreviewResult](Endpoint{Op: "note.history.preview", Doc: " Read-only snapshot projection at the requested Loro frontiers.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryPreviewRequest", Result: "NoteHistoryPreviewResult"})
	OpNoteHistoryRestore          = Define[NoteHistoryRestoreRequest, Note](Endpoint{Op: "note.history.restore", Doc: " Restore a note to the snapshot at the requested Loro frontiers as a new commit.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryRestoreRequest", Result: "Note"})
	OpNoteHistoryFork             = Define[NoteHistoryForkRequest, Note](Endpoint{Op: "note.history.fork", Doc: " Fork a new note starting from the snapshot at the requested Loro frontiers.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryForkRequest", Result: "Note"})
	OpNoteHistoryUndoOrigin       = Define[NoteHistoryUndoOriginRequest, Note](Endpoint{Op: "note.history.undoOrigin", Doc: " Selectively undo commits matching one origin while preserving concurrent edits from other actors.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryUndoOriginRequest", Result: "Note"})
	OpNoteHistoryCompact          = Define[NoteHistoryCompactRequest, Note](Endpoint{Op: "note.history.compact", Doc: " Compact old operation history into a shallow snapshot while keeping current state intact.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryCompactRequest", Result: "Note"})
	OpNoteCoverSet                = Define[NoteCoverSetRequest, *NoteCover](Endpoint{Op: "note.cover.set", Doc: " Saves or clears a note cover image (`asset/cover.<hash>.<ext>` or derived capture).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteCoverSetRequest", Result: "Option<NoteCover>"})
	OpNoteAssetImport             = Define[NoteAssetImportRequest, NoteAssetImportResult](Endpoint{Op: "note.asset.import", Doc: " Imports an image into `asset/` from local path, attachment, media job, or safe URL.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteAssetImportRequest", Result: "NoteAssetImportResult"})
	OpNoteExportHtml              = Define[NoteExportHtmlRequest, NoteExportHtmlResult](Endpoint{Op: "note.export.html", Doc: " Exports a `doc` note to one self-contained, print-ready HTML file; printing it from a browser makes the PDF.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteExportHtmlRequest", Result: "NoteExportHtmlResult"})
	OpNoteEmbedUnfurl             = Define[NoteEmbedUnfurlRequest, EmbedMeta](Endpoint{Op: "note.embed.unfurl", Doc: " Unfurls external URL metadata (YouTube, Bilibili, Twitter/X, GitHub, Figma, Web).", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteEmbedUnfurlRequest", Result: "EmbedMeta"})
	OpProviderGet                 = Define[NoInput, ProviderStatus](Endpoint{Op: "provider.get", Module: "provider", Can: []Caller{CallerUser}, Result: "ProviderStatus"})
	OpProviderUpdate              = Define[ProviderUpdate, ProviderStatus](Endpoint{Op: "provider.update", Module: "provider", Can: []Caller{CallerUser}, Input: "ProviderUpdate", Result: "ProviderStatus"})
	OpProviderVerify              = Define[ProviderVerifyRequest, ProviderStatus](Endpoint{Op: "provider.verify", Module: "provider", Can: []Caller{CallerUser}, Input: "ProviderVerifyRequest", Result: "ProviderStatus"})
	OpProviderVoiceList           = Define[ProviderVoiceRequest, ProviderVoiceListing](Endpoint{Op: "provider.voice.list", Module: "provider", About: []string{"provider"}, Can: []Caller{CallerUser}, Input: "ProviderVoiceRequest", Result: "ProviderVoiceListing"})
	OpSettingGet                  = Define[NoInput, SettingsStatus](Endpoint{Op: "setting.get", Module: "setting", Can: []Caller{CallerUser, CallerRemote}, Result: "SettingsStatus"})
	OpSettingValidate             = Define[SettingsUpdate, Validation](Endpoint{Op: "setting.validate", Doc: " The first thing Save would refuse in these settings, without saving them.", Module: "setting", Can: []Caller{CallerUser, CallerRemote}, Input: "SettingsUpdate", Result: "Validation"})
	OpSettingUpdate               = Define[SettingsUpdate, SettingsStatus](Endpoint{Op: "setting.update", Module: "setting", Can: []Caller{CallerUser}, Input: "SettingsUpdate", Result: "SettingsStatus"})
	OpAttachmentCreate            = Define[AttachmentUpload, Attachment](Endpoint{Op: "attachment.create", Doc: " Kept once by its bytes: the same file again is the same attachment.", Module: "attachment", Can: []Caller{CallerUser, CallerRemote}, Input: "AttachmentUpload", Result: "Attachment"})
	OpAttachmentImportPath        = Define[AttachmentImportPathInput, Attachment](Endpoint{Op: "attachment.importPath", Doc: " Local regular file imported directly into CAS without base64 framing (`Caller::User` only).", Module: "attachment", Can: []Caller{CallerUser}, Input: "AttachmentImportPathInput", Result: "Attachment"})
	OpServerHealthGet             = Define[NoInput, Health](Endpoint{Op: "server.health.get", Module: "core", Can: []Caller{CallerUser, CallerRemote}, Result: "Health"})
	OpDebugSnapshot               = DefineExternal(Endpoint{Op: "debug.snapshot", Module: "debug", Can: []Caller{CallerUser}, Result: "DebugSnapshot"})
	OpDebugTrajectoryList         = DefineExternal(Endpoint{Op: "debug.trajectory.list", Module: "debug", Can: []Caller{CallerUser}, Result: "Vec<DebugTrajectorySummary>"})
	OpDebugTrajectoryGet          = DefineExternal(Endpoint{Op: "debug.trajectory.get", Module: "debug", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "DebugTrajectoryGetRequest", Result: "DebugTrajectoryDetail"})
	OpDebugTrajectoryExport       = DefineExternal(Endpoint{Op: "debug.trajectory.export", Module: "debug", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "DebugTrajectoryExportRequest", Result: "DebugTrajectoryExportResult"})
	OpDebugOverrideSet            = DefineExternal(Endpoint{Op: "debug.override.set", Module: "debug", Can: []Caller{CallerUser}, Input: "DebugOverrideConfig", Result: "DebugOverrideConfig"})
	OpDebugBundleExport           = DefineExternal(Endpoint{Op: "debug.bundle.export", Module: "debug", Can: []Caller{CallerUser}, Result: "DebugBundleResult"})
	OpRemoteStatus                = Define[NoInput, RemoteStatus](Endpoint{Op: "remote.status", Module: "remote", Can: []Caller{CallerUser}, Result: "RemoteStatus"})
	OpRemoteEnable                = Define[RemoteEnableRequest, RemoteStatus](Endpoint{Op: "remote.enable", Module: "remote", Can: []Caller{CallerUser}, Input: "RemoteEnableRequest", Result: "RemoteStatus"})
	OpRemoteDisable               = Define[NoInput, RemoteStatus](Endpoint{Op: "remote.disable", Module: "remote", Can: []Caller{CallerUser}, Result: "RemoteStatus"})
	OpRemotePairCreate            = Define[NoInput, RemotePairCode](Endpoint{Op: "remote.pair.create", Module: "remote", Can: []Caller{CallerUser}, Result: "RemotePairCode"})
	OpRemotePairExchange          = Define[RemotePairExchangeRequest, RemotePairExchangeResult](Endpoint{Op: "remote.pair.exchange", Module: "remote", Can: []Caller{CallerUser, CallerRemote}, Input: "RemotePairExchangeRequest", Result: "RemotePairExchangeResult"})
	OpRemoteDeviceRevoke          = Define[RemoteDeviceRevokeRequest, NoOutput](Endpoint{Op: "remote.device.revoke", Module: "remote", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "RemoteDeviceRevokeRequest"})
	OpRemoteDeviceRotate          = Define[NoInput, RemoteDeviceRotateResult](Endpoint{Op: "remote.device.rotate", Module: "remote", Can: []Caller{CallerRemote}, Result: "RemoteDeviceRotateResult"})
	OpRemoteMediaSign             = Define[RemoteMediaSignRequest, RemoteMediaSignResult](Endpoint{Op: "remote.media.sign", Module: "remote", Can: []Caller{CallerUser, CallerRemote}, Input: "RemoteMediaSignRequest", Result: "RemoteMediaSignResult"})
	OpRemoteWhoami                = Define[NoInput, RemoteWhoami](Endpoint{Op: "remote.whoami", Module: "remote", Can: []Caller{CallerUser, CallerRemote}, Result: "RemoteWhoami"})
	OpMachineList                 = Define[NoInput, []Machine](Endpoint{Op: "machine.list", Module: "machine", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<Machine>"})
	OpGameShopList                = Define[NoInput, FarmShopView](Endpoint{Op: "game.shop.list", Module: "game", Can: []Caller{CallerUser, CallerRemote}, Result: "FarmShopView"})
	OpGameShopBuy                 = Define[ShopPurchaseRequest, FarmShopView](Endpoint{Op: "game.shop.buy", Module: "game", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ShopPurchaseRequest", Result: "FarmShopView"})
	OpAuthStatus                  = Define[NoInput, AuthStatus](Endpoint{Op: "auth.status", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Result: "AuthStatus"})
	OpAuthBootstrap               = Define[AuthBootstrapRequest, AuthLoginResult](Endpoint{Op: "auth.bootstrap", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Input: "AuthBootstrapRequest", Result: "AuthLoginResult"})
	OpAuthLogin                   = Define[AuthLoginRequest, AuthLoginResult](Endpoint{Op: "auth.login", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Input: "AuthLoginRequest", Result: "AuthLoginResult"})
	OpAuthRegister                = Define[AuthRegisterRequest, AuthLoginResult](Endpoint{Op: "auth.register", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Input: "AuthRegisterRequest", Result: "AuthLoginResult"})
	OpAuthLogout                  = Define[NoInput, NoOutput](Endpoint{Op: "auth.logout", Module: "auth", Can: []Caller{CallerUser, CallerRemote}})
	OpAuthPasswordChange          = Define[AuthPasswordChangeRequest, NoOutput](Endpoint{Op: "auth.password.change", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Input: "AuthPasswordChangeRequest"})
	OpAuthTokenList               = Define[NoInput, []UserTokenSummary](Endpoint{Op: "auth.token.list", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<UserTokenSummary>"})
	OpAuthTokenCreate             = Define[UserTokenCreateRequest, UserTokenCreateResult](Endpoint{Op: "auth.token.create", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Input: "UserTokenCreateRequest", Result: "UserTokenCreateResult"})
	OpAuthTokenRevoke             = Define[UserTokenRevokeRequest, NoOutput](Endpoint{Op: "auth.token.revoke", Module: "auth", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "UserTokenRevokeRequest"})
	OpUserMe                      = Define[NoInput, UserSummary](Endpoint{Op: "user.me", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Result: "UserSummary"})
	OpUserList                    = Define[NoInput, []UserSummary](Endpoint{Op: "user.list", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<UserSummary>"})
	OpUserCreate                  = Define[UserCreateRequest, UserSummary](Endpoint{Op: "user.create", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Input: "UserCreateRequest", Result: "UserSummary"})
	OpUserUpdate                  = Define[UserUpdateRequest, UserSummary](Endpoint{Op: "user.update", Module: "user", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "UserUpdateRequest", Result: "UserSummary"})
	OpUserProfileUpdate           = Define[UserProfileUpdateRequest, UserSummary](Endpoint{Op: "user.profile.update", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Input: "UserProfileUpdateRequest", Result: "UserSummary"})
	OpUserInviteCreate            = Define[UserInviteCreateRequest, UserInviteSummary](Endpoint{Op: "user.invite.create", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Input: "UserInviteCreateRequest", Result: "UserInviteSummary"})
	OpUserInviteList              = Define[NoInput, []UserInviteSummary](Endpoint{Op: "user.invite.list", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<UserInviteSummary>"})
	OpUserInviteRevoke            = Define[UserInviteRevokeRequest, NoOutput](Endpoint{Op: "user.invite.revoke", Module: "user", About: []string{"code"}, Can: []Caller{CallerUser, CallerRemote}, Input: "UserInviteRevokeRequest"})
	OpChannelMemberAdd            = Define[ChannelMemberRequest, NoOutput](Endpoint{Op: "channel.member.add", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelMemberRequest"})
	OpChannelMemberRemove         = Define[ChannelMemberRequest, NoOutput](Endpoint{Op: "channel.member.remove", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelMemberRequest"})
	OpProjectList                 = Define[NoInput, []Project](Endpoint{Op: "project.list", Module: "project", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Result: "Vec<Project>"})
	OpProjectCreate               = Define[ProjectCreateInput, Project](Endpoint{Op: "project.create", Module: "project", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "ProjectCreateInput", Result: "Project"})
	OpProjectUpdate               = Define[ProjectUpdateInput, Project](Endpoint{Op: "project.update", Module: "project", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "ProjectUpdateInput", Result: "Project"})
	OpProjectDelete               = Define[ProjectDeleteInput, NoOutput](Endpoint{Op: "project.delete", Module: "project", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ProjectDeleteInput"})
	OpNoteCommentList             = Define[NoteCommentListInput, []NoteCommentThread](Endpoint{Op: "note.comment.list", Doc: " Lists all inline CRDT-anchored text comment threads and replies on a note, oldest first.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteCommentListInput", Result: "Vec<NoteCommentThread>"})
	OpNoteCommentCreate           = Define[NoteCommentCreateInput, NoteCommentThread](Endpoint{Op: "note.comment.create", Doc: " Creates an inline text comment thread anchored to a block rune span via persistent CRDT cursors.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteCommentCreateInput", Result: "NoteCommentThread"})
	OpNoteCommentReply            = Define[NoteCommentReplyInput, NoteCommentThread](Endpoint{Op: "note.comment.reply", Doc: " Appends a reply to an existing inline note comment thread.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteCommentReplyInput", Result: "NoteCommentThread"})
	OpNoteCommentResolve          = Define[NoteCommentResolveInput, NoteCommentThread](Endpoint{Op: "note.comment.resolve", Doc: " Marks an inline note comment thread resolved or reopens it.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NoteCommentResolveInput", Result: "NoteCommentThread"})
	OpNoteCommentDelete           = Define[NoteCommentDeleteInput, NoOutput](Endpoint{Op: "note.comment.delete", Doc: " Deletes an inline note comment thread and its replies.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteCommentDeleteInput"})
	OpNotePresenceList            = Define[NotePresenceFollowRequest, []NotePresence](Endpoint{Op: "note.presence.list", Doc: " Returns all active non-expired live presence peers on a note.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerBot}, Input: "NotePresenceFollowRequest", Result: "Vec<NotePresence>"})
	OpComputerKillSwitch          = Define[ComputerKillSwitchInput, ComputerTakeoverStatus](Endpoint{Op: "computer.killSwitch", Doc: " Human-only desktop takeover emergency stop ('trip') and explicit recovery ('reset').", Module: "computer", Can: []Caller{CallerUser}, Input: "ComputerKillSwitchInput", Result: "ComputerTakeoverStatus"})
	OpVoiceCallStart              = Define[VoiceCallStartInput, VoiceCallStatus](Endpoint{Op: "voice.call.start", Doc: " Starts a full-duplex MOSS-Live-1.1 voice call coupled with Vivian Browser/Computer Use delegation.", Module: "voice", Can: []Caller{CallerUser}, Input: "VoiceCallStartInput", Result: "VoiceCallStatus"})
	OpVoiceCallStop               = Define[VoiceCallStopInput, VoiceCallStatus](Endpoint{Op: "voice.call.stop", Doc: " Terminates the active MOSS-Live-1.1 voice call and cancels any in-flight delegated action.", Module: "voice", Can: []Caller{CallerUser}, Input: "VoiceCallStopInput", Result: "VoiceCallStatus"})
	OpVoiceCallMute               = Define[VoiceCallMuteInput, VoiceCallStatus](Endpoint{Op: "voice.call.mute", Doc: " Toggles microphone mute on the active MOSS-Live-1.1 voice call.", Module: "voice", Can: []Caller{CallerUser}, Input: "VoiceCallMuteInput", Result: "VoiceCallStatus"})
	OpVoiceCallSay                = Define[VoiceCallSayInput, VoiceCallStatus](Endpoint{Op: "voice.call.say", Doc: " Injects typed user text into the active MOSS-Live-1.1 voice call.", Module: "voice", Can: []Caller{CallerUser}, Input: "VoiceCallSayInput", Result: "VoiceCallStatus"})
	OpVoiceCallState              = Define[NoInput, VoiceCallStatus](Endpoint{Op: "voice.call.state", Doc: " Returns the current MOSS-Live-1.1 voice call state snapshot.", Module: "voice", Can: []Caller{CallerUser, CallerRemote, CallerBot}, Result: "VoiceCallStatus"})
	OpRuntimeInstall              = Define[RuntimeLifecycleInput, RuntimeInstallResult](Endpoint{Op: "runtime.install", Module: "runtime", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "RuntimeLifecycleInput", Result: "RuntimeInstallResult"})
	OpRuntimeUpgrade              = Define[RuntimeLifecycleInput, RuntimeUpgradeResult](Endpoint{Op: "runtime.upgrade", Module: "runtime", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "RuntimeLifecycleInput", Result: "RuntimeUpgradeResult"})
	OpRuntimeAuthLogin            = Define[RuntimeAuthLoginInput, RuntimeAuthLoginResult](Endpoint{Op: "runtime.auth.login", Module: "runtime", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "RuntimeAuthLoginInput", Result: "RuntimeAuthLoginResult"})
	OpRuntimeAuthLogout           = Define[RuntimeLifecycleInput, RuntimeAuthLogoutResult](Endpoint{Op: "runtime.auth.logout", Module: "runtime", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "RuntimeLifecycleInput", Result: "RuntimeAuthLogoutResult"})
	OpSessionCrew                 = Define[SessionCrewInput, SessionCrewSnapshot](Endpoint{Op: "session.crew", Doc: " Live heterogeneous OAR Crew roster for a parent session.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionCrewInput", Result: "SessionCrewSnapshot"})
	OpSessionCrewSend             = Define[SessionCrewSendInput, SessionCrewSendResult](Endpoint{Op: "session.crew.send", Doc: " Sends a mid-turn steer, follow-up, or queued message to a spawned OAR Crew subagent.", Module: "session", About: []string{"id", "memberId"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionCrewSendInput", Result: "SessionCrewSendResult"})
	OpSessionCrewStop             = Define[SessionCrewStopInput, SessionCrewStopResult](Endpoint{Op: "session.crew.stop", Doc: " Interrupts or closes a spawned OAR Crew subagent without halting sibling workers.", Module: "session", About: []string{"id", "memberId"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionCrewStopInput", Result: "SessionCrewStopResult"})
	OpMachineExec                 = Define[MachineExecInput, MachineExecResult](Endpoint{Op: "machine.exec", Module: "machine", Can: []Caller{CallerUser}, Input: "MachineExecInput", Result: "MachineExecResult"})
	OpSessionArchiveSet           = Define[OnSet, NoOutput](Endpoint{Op: "session.archive.set", Doc: " Moves a conversation session to the archived list (on) or restores it (off) while preserving its history.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "OnSet"})

	// Local-only native endpoints (unique sequential EndpointIds; blocked over HTTP and excluded from HTTP/MCP schemas).
	OpNativeMediaInputFile       = Define[MediaInputFileInput, AttachmentFile](Endpoint{Op: "media.input.file", Module: "media", Can: []Caller{CallerUser}, Input: "MediaInputFileInput", Result: "AttachmentFile", LocalOnly: true})
	OpNativeMediaInputUploadFile = Define[MediaInputUploadFileInput, MediaInput](Endpoint{Op: "media.input.uploadFile", Module: "media", Can: []Caller{CallerUser}, Input: "MediaInputUploadFileInput", Result: "MediaInput", LocalOnly: true})
	OpNativeAttachmentFile       = Define[AttachmentFileInput, AttachmentFile](Endpoint{Op: "attachment.file", Doc: "A kept attachment's file: its absolute path and media type.", Module: "attachment", Can: []Caller{CallerUser, CallerRemote}, Input: "AttachmentFileInput", Result: "AttachmentFile", LocalOnly: true})
)

func EndpointIdFromOp(op string) (EndpointId, bool) {
	id, ok := endpointIdByOp[op]
	return id, ok
}

func (id EndpointId) Op() string {
	if id >= 0 && int(id) < len(Endpoints) {
		return Endpoints[id].Op
	}
	return ""
}

func (id EndpointId) Spec() Endpoint {
	return Endpoints[id]
}

// EndpointByOp looks up an endpoint spec in the unified Endpoints registry.
func EndpointByOp(op string) (Endpoint, bool) {
	if id, ok := EndpointIdFromOp(op); ok {
		return id.Spec(), true
	}
	return Endpoint{}, false
}

// CheckResult decodes raw JSON as this endpoint's typed result.
func (id EndpointId) CheckResult(raw json.RawMessage) error {
	op := id.Op()
	endpointChecksMu.RLock()
	var fn func(op string, raw json.RawMessage) error
	if id >= 0 && int(id) < len(endpointChecks) {
		fn = endpointChecks[id]
	}
	endpointChecksMu.RUnlock()
	if fn != nil {
		return fn(op, raw)
	}
	return &RelayDecodeError{Kind: RelayDecodeErrorUnknownOp, What: op}
}
