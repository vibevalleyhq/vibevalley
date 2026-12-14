package protocol

import (
	"encoding/json"
	"fmt"
)

// EndpointId is the compile-time exhaustive identifier for every endpoint in Endpoints.
type EndpointId int

const (
	EndpointAgentList EndpointId = iota
	EndpointAgentValidate
	EndpointAgentCreate
	EndpointAgentUpdate
	EndpointAgentRegister
	EndpointAgentDelete
	EndpointAgentPreviewDelete
	EndpointAgentTemplateList
	EndpointAgentTemplateInstall
	EndpointAgentTemplateUpdate
	EndpointAgentTemplateAdd
	EndpointAgentTemplateDelete
	EndpointSkillList
	EndpointSkillCreate
	EndpointSkillUpdate
	EndpointSkillDelete
	EndpointRuntimeList
	EndpointRuntimeRefresh
	EndpointRuntimeSettingUpdate
	EndpointRuntimeMcpList
	EndpointRuntimeMcpInstall
	EndpointRuntimeMcpUninstall
	EndpointRuntimeMcpServerList
	EndpointRuntimeMcpServerSave
	EndpointRuntimeMcpServerToggle
	EndpointRuntimeMcpServerRemove
	EndpointMemoryList
	EndpointMemoryRecall
	EndpointMemoryCreate
	EndpointMemorySearch
	EndpointMemoryDelete
	EndpointMemoryPreviewDelete
	EndpointRepoPrSubmit
	EndpointGithubGet
	EndpointGithubRefresh
	EndpointRepoList
	EndpointRepoValidate
	EndpointRepoCreate
	EndpointRepoMount
	EndpointRepoUnmount
	EndpointRepoLanguageList
	EndpointRepoTemplateList
	EndpointRepoActivityGet
	EndpointSessionStop
	EndpointSessionList
	EndpointSessionGet
	EndpointSessionEventList
	EndpointSessionOpenWorkspace
	EndpointSessionCloseWorkspace
	EndpointSessionSend
	EndpointSessionRespondPermission
	EndpointSessionRespondInteraction
	EndpointSessionSetConfig
	EndpointSessionChildTranscript
	EndpointSessionCompact
	EndpointSessionRunCode
	EndpointSessionEvalCreate
	EndpointSessionApprovalList
	EndpointSessionApprovalResolve
	EndpointIssueConversationGet
	EndpointIssueGithubList
	EndpointIssueCommentList
	EndpointIssueCommentCreate
	EndpointIssueCommentDelete
	EndpointIssueDiffGet
	EndpointIssueHistoryList
	EndpointIssueList
	EndpointIssueReview
	EndpointIssueSplit
	EndpointIssueGet
	EndpointIssueRunList
	EndpointIssueTimelineGet
	EndpointIssueCreate
	EndpointIssueUpdate
	EndpointIssueEvidenceAttach
	EndpointIssueDelete
	EndpointIssuePreviewDelete
	EndpointIssueStatusUpdate
	EndpointIssueStatusPreviewUpdate
	EndpointIssueRefine
	EndpointIssueRetroGet
	EndpointIssueDigestGet
	EndpointIssueTriageList
	EndpointIssueTriageSuggest
	EndpointIssueTriageConfirm
	EndpointIssueTriageDismiss
	EndpointCronCreate
	EndpointCronList
	EndpointCronUpdate
	EndpointCronDelete
	EndpointCronPreviewDelete
	EndpointChannelMessageSend
	EndpointChannelCreate
	EndpointChannelUpdate
	EndpointChannelMessageList
	EndpointChannelMarkRead
	EndpointChannelMessageUpdate
	EndpointChannelMessageDelete
	EndpointChannelMessagePreviewDelete
	EndpointChannelMessageSearch
	EndpointChannelReactionSet
	EndpointChannelPinSet
	EndpointChannelPinList
	EndpointChannelThreadCreate
	EndpointChannelArchiveSet
	EndpointChannelDelete
	EndpointChannelPreviewDelete
	EndpointChannelDirectCreate
	EndpointChannelNotifySet
	EndpointChannelMarkUnread
	EndpointChannelList
	EndpointChannelUnreadList
	EndpointConnectorLogin
	EndpointConnectorVerify
	EndpointConnectorLogout
	EndpointConnectorChannelSet
	EndpointConnectorOutboxClear
	EndpointMediaDialogueCreate
	EndpointMediaVoiceDesignCreate
	EndpointMediaCloneCreate
	EndpointMediaTranscriptionCreate
	EndpointMediaAudioResume
	EndpointMediaAudioPreviewCleanup
	EndpointMediaAudioCleanup
	EndpointMediaInputCreate
	EndpointMediaInputAdopt
	EndpointMediaInputList
	EndpointMediaInputDelete
	EndpointMediaInputPreviewDelete
	EndpointMediaImageCreate
	EndpointMediaUnderstandingCreate
	EndpointMediaUnderstandingAuthorize
	EndpointMediaUnderstandingStart
	EndpointMediaSpeechCreate
	EndpointMediaSpeechResume
	EndpointMediaUnderstandingCleanup
	EndpointMediaJobGet
	EndpointMediaJobCancel
	EndpointMediaJobPreviewRelease
	EndpointMediaJobRelease
	EndpointMediaJobDownload
	EndpointMediaJobList
	EndpointLibraryItemList
	EndpointLibraryItemAdd
	EndpointLibraryItemDelete
	EndpointLibraryItemPreviewDelete
	EndpointVoiceMossVerify
	EndpointNoteList
	EndpointNoteGet
	EndpointNoteContentGet
	EndpointNoteCreate
	EndpointNoteVersionCreate
	EndpointNoteUpdate
	EndpointNoteDelete
	EndpointNotePreviewDelete
	EndpointNoteTreeMove
	EndpointNoteLinkList
	EndpointEntityLinkList
	EndpointEntityLinkUpsert
	EndpointEntityLinkDelete
	EndpointNoteDocView
	EndpointNoteDocAppendBlock
	EndpointNoteDocApplyOps
	EndpointNoteCanvasAllocateFrame
	EndpointNoteCanvasDrawFlowchart
	EndpointNoteCanvasAddSticky
	EndpointNoteCanvasPinImage
	EndpointNoteCanvasApplyTemplate
	EndpointNoteCanvasMeetingWrapUp
	EndpointNoteCanvasPatch
	EndpointNoteBaseView
	EndpointNoteBaseUpsertRow
	EndpointNoteBaseCreate
	EndpointNoteBaseColumnMutate
	EndpointNoteBaseViewMutate
	EndpointNoteBaseRowMutate
	EndpointNoteBaseRunAgentColumn
	EndpointNoteAnnotationUpsert
	EndpointNoteAnnotationDelete
	EndpointNoteBaseSyncReview
	EndpointNoteTypeList
	EndpointNoteTypeRead
	EndpointNoteFileList
	EndpointNoteFileGet
	EndpointNoteFileWrite
	EndpointNoteFileDelete
	EndpointNoteSuggestionList
	EndpointNoteSuggestionCreate
	EndpointNoteSuggestionAccept
	EndpointNoteSuggestionReject
	EndpointNotePresenceUpdate
	EndpointNoteHistoryList
	EndpointNoteHistoryPreview
	EndpointNoteHistoryRestore
	EndpointNoteHistoryFork
	EndpointNoteHistoryUndoOrigin
	EndpointNoteHistoryCompact
	EndpointNoteCollabExport
	EndpointNoteCollabImport
	EndpointNoteCoverSet
	EndpointNoteAssetImport
	EndpointNoteExportHtml
	EndpointNoteEmbedUnfurl
	EndpointProviderGet
	EndpointProviderUpdate
	EndpointProviderVerify
	EndpointProviderVoiceList
	EndpointSettingGet
	EndpointSettingValidate
	EndpointSettingUpdate
	EndpointAttachmentCreate
	EndpointAttachmentImportPath
	EndpointServerHealthGet
	EndpointDebugSnapshot
	EndpointDebugTimelineList
	EndpointDebugTimelineClear
	EndpointDebugTrajectoryList
	EndpointDebugTrajectoryGet
	EndpointDebugTrajectoryExport
	EndpointDebugOverrideSet
	EndpointDebugBundleExport
	EndpointRemoteStatus
	EndpointRemoteEnable
	EndpointRemoteDisable
	EndpointRemotePairCreate
	EndpointRemotePairExchange
	EndpointRemoteDeviceRevoke
	EndpointRemoteDeviceRotate
	EndpointRemoteMediaSign
	EndpointRemoteWhoami
	EndpointMachineList
	EndpointGameShopList
	EndpointGameShopBuy
	EndpointAuthStatus
	EndpointAuthBootstrap
	EndpointAuthLogin
	EndpointAuthRegister
	EndpointAuthLogout
	EndpointAuthPasswordChange
	EndpointAuthTokenList
	EndpointAuthTokenCreate
	EndpointAuthTokenRevoke
	EndpointUserMe
	EndpointUserList
	EndpointUserCreate
	EndpointUserUpdate
	EndpointUserProfileUpdate
	EndpointUserInviteCreate
	EndpointUserInviteList
	EndpointUserInviteRevoke
	EndpointChannelMemberAdd
	EndpointChannelMemberRemove
	EndpointProjectList
	EndpointProjectCreate
	EndpointProjectUpdate
	EndpointProjectDelete
	EndpointNoteCommentList
	EndpointNoteCommentCreate
	EndpointNoteCommentReply
	EndpointNoteCommentResolve
	EndpointNoteCommentDelete
	EndpointNotePresenceList
	EndpointComputerKillSwitch
	EndpointVoiceCallStart
	EndpointVoiceCallStop
	EndpointVoiceCallMute
	EndpointVoiceCallSay
	EndpointVoiceCallState
)

type endpointDef struct {
	spec  Endpoint
	check func(op string, raw json.RawMessage) error
}

func epOut[T any](spec Endpoint) endpointDef {
	return endpointDef{spec: spec, check: decodeRelayPayload[T]}
}

func epVoid(spec Endpoint) endpointDef {
	return endpointDef{
		spec: spec,
		check: func(op string, raw json.RawMessage) error {
			if isNullJSON(raw) {
				return nil
			}
			return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
		},
	}
}

func epExternal(spec Endpoint) endpointDef {
	return endpointDef{spec: spec}
}

var endpointDefs = [...]endpointDef{
	EndpointAgentList:                   epOut[[]Agent](Endpoint{Op: "agent.list", Module: "agent", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<Agent>"}),
	EndpointAgentValidate:               epOut[[]AgentValidation](Endpoint{Op: "agent.validate", Doc: " The issues of each profile as it would be dispatched now; a draft not saved yet too.", Module: "agent", Can: []Caller{CallerUser, CallerRemote}, Input: "AgentValidateRequest", Result: "Vec<AgentValidation>"}),
	EndpointAgentCreate:                 epOut[Agent](Endpoint{Op: "agent.create", Doc: " Create allocates an identity; callers with an existing identity use save.", Module: "agent", Can: []Caller{CallerUser}, Input: "Agent", Result: "Agent"}),
	EndpointAgentUpdate:                 epOut[Agent](Endpoint{Op: "agent.update", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "Agent", Result: "Agent"}),
	EndpointAgentRegister:               epOut[Agent](Endpoint{Op: "agent.register", Doc: " Idempotently register or update an external coding agent teammate with a W-XX code.", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "AgentRegisterInput", Result: "Agent"}),
	EndpointAgentDelete:                 epVoid(Endpoint{Op: "agent.delete", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, DryRun: "agent.previewDelete", Input: "AgentDeleteInput"}),
	EndpointAgentPreviewDelete:          epOut[Preview](Endpoint{Op: "agent.previewDelete", Doc: " What delete would do, refused as it would be; nothing changes.", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "AgentDeleteInput", Result: "Preview"}),
	EndpointAgentTemplateList:           epOut[[]AgentTemplate](Endpoint{Op: "agent.template.list", Doc: " The templates a profile can be installed from: the built-in ones, then those added on this machine.", Module: "agent", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<AgentTemplate>"}),
	EndpointAgentTemplateInstall:        epOut[Agent](Endpoint{Op: "agent.template.install", Doc: " A new profile from a template; installing one again makes another.", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "AgentTemplateInstallInput", Result: "Agent"}),
	EndpointAgentTemplateUpdate:         epOut[Agent](Endpoint{Op: "agent.template.update", Doc: " A profile made again from its template's version now.", Module: "agent", About: []string{"agent"}, Can: []Caller{CallerUser}, Input: "AgentTemplateUpdateInput", Result: "Agent"}),
	EndpointAgentTemplateAdd:            epOut[AgentTemplate](Endpoint{Op: "agent.template.add", Doc: " A template folder on this machine copied in beside the built-in ones; nothing is installed.", Module: "agent", About: []string{"path"}, Can: []Caller{CallerUser}, Input: "AgentTemplateAddInput", Result: "AgentTemplate"}),
	EndpointAgentTemplateDelete:         epVoid(Endpoint{Op: "agent.template.delete", Doc: " An added template gone; the profiles installed from it stay.", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "AgentDeleteInput"}),
	EndpointSkillList:                   epOut[[]Skill](Endpoint{Op: "skill.list", Module: "agent", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<Skill>"}),
	EndpointSkillCreate:                 epOut[Skill](Endpoint{Op: "skill.create", Doc: " Create allocates an identity; callers with an existing identity use save.", Module: "agent", Can: []Caller{CallerUser}, Input: "Skill", Result: "Skill"}),
	EndpointSkillUpdate:                 epOut[Skill](Endpoint{Op: "skill.update", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "Skill", Result: "Skill"}),
	EndpointSkillDelete:                 epVoid(Endpoint{Op: "skill.delete", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "SkillDeleteInput"}),
	EndpointRuntimeList:                 epOut[[]RuntimeInfo](Endpoint{Op: "runtime.list", Module: "runtime", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<RuntimeInfo>"}),
	EndpointRuntimeRefresh:              epOut[RuntimeInfo](Endpoint{Op: "runtime.refresh", Module: "runtime", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "RuntimeRefreshInput", Result: "RuntimeInfo"}),
	EndpointRuntimeSettingUpdate:        epOut[RuntimeInfo](Endpoint{Op: "runtime.setting.update", Module: "runtime", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "RuntimeSettingUpdateInput", Result: "RuntimeInfo"}),
	EndpointRuntimeMcpList:              epOut[McpListResult](Endpoint{Op: "runtime.mcp.list", Module: "runtime", Can: []Caller{CallerUser, CallerRemote}, Input: "McpListInput", Result: "McpListResult"}),
	EndpointRuntimeMcpInstall:           epOut[McpHostInfo](Endpoint{Op: "runtime.mcp.install", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser}, Input: "McpInstallInput", Result: "McpHostInfo"}),
	EndpointRuntimeMcpUninstall:         epOut[McpHostInfo](Endpoint{Op: "runtime.mcp.uninstall", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser}, Input: "McpUninstallInput", Result: "McpHostInfo"}),
	EndpointRuntimeMcpServerList:        epOut[McpServerListResult](Endpoint{Op: "runtime.mcpServer.list", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser, CallerRemote}, Input: "McpServerListInput", Result: "McpServerListResult"}),
	EndpointRuntimeMcpServerSave:        epOut[McpServerListResult](Endpoint{Op: "runtime.mcpServer.save", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser}, Input: "McpServerSaveInput", Result: "McpServerListResult"}),
	EndpointRuntimeMcpServerToggle:      epOut[McpServerListResult](Endpoint{Op: "runtime.mcpServer.toggle", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser}, Input: "McpServerToggleInput", Result: "McpServerListResult"}),
	EndpointRuntimeMcpServerRemove:      epOut[McpServerListResult](Endpoint{Op: "runtime.mcpServer.remove", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser}, Input: "McpServerRemoveInput", Result: "McpServerListResult"}),
	EndpointMemoryList:                  epOut[MemoryList](Endpoint{Op: "memory.list", Doc: " An agent's memories from the database and its configured sources.", Module: "memory", About: []string{"agent"}, Can: []Caller{CallerUser, CallerRemote}, Input: "MemoryListInput", Result: "MemoryList"}),
	EndpointMemoryRecall:                epOut[RecallPreview](Endpoint{Op: "memory.recall", Doc: " What the agent would recall for this repo and input.", Module: "memory", About: []string{"agent"}, Can: []Caller{CallerUser, CallerRemote}, Input: "MemoryRecallInput", Result: "RecallPreview"}),
	EndpointMemoryCreate:                epOut[Memory](Endpoint{Op: "memory.create", Module: "memory", About: []string{"agent"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "MemoryCreateInput", Result: "Memory"}),
	EndpointMemorySearch:                epOut[MemorySearch](Endpoint{Op: "memory.search", Doc: " Memories whose words match, from every source the agent has; none named is every profile's.", Module: "memory", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "MemorySearchInput", Result: "MemorySearch"}),
	EndpointMemoryDelete:                epVoid(Endpoint{Op: "memory.delete", Module: "memory", About: []string{"agent", "memory"}, Can: []Caller{CallerUser, CallerRemote}, DryRun: "memory.previewDelete", Input: "MemoryDeleteInput"}),
	EndpointMemoryPreviewDelete:         epOut[Preview](Endpoint{Op: "memory.previewDelete", Doc: " What delete would do, refused as it would be; nothing changes.", Module: "memory", About: []string{"agent", "memory"}, Can: []Caller{CallerUser, CallerRemote}, Input: "MemoryDeleteInput", Result: "Preview"}),
	EndpointRepoPrSubmit:                epOut[BranchPublication](Endpoint{Op: "repo.pr.submit", Module: "repo", Can: []Caller{CallerUser}, Input: "SubmitBranch", Result: "BranchPublication"}),
	EndpointGithubGet:                   epOut[GitHubStatus](Endpoint{Op: "github.get", Module: "repo", Can: []Caller{CallerUser, CallerRemote}, Result: "GitHubStatus"}),
	EndpointGithubRefresh:               epOut[GitHubStatus](Endpoint{Op: "github.refresh", Module: "repo", Can: []Caller{CallerUser, CallerRemote}, Result: "GitHubStatus"}),
	EndpointRepoList:                    epOut[[]RepoSummary](Endpoint{Op: "repo.list", Module: "repo", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Result: "Vec<RepoSummary>"}),
	EndpointRepoValidate:                epOut[Validation](Endpoint{Op: "repo.validate", Doc: " The first thing Create would refuse in this repo, without making it.", Module: "repo", Can: []Caller{CallerUser, CallerRemote}, Input: "NewRepo", Result: "Validation"}),
	EndpointRepoCreate:                  epOut[RepoSummary](Endpoint{Op: "repo.create", Module: "repo", Can: []Caller{CallerUser, CallerRemote}, Input: "NewRepo", Result: "RepoSummary"}),
	EndpointRepoMount:                   epOut[RepoSummary](Endpoint{Op: "repo.mount", Module: "repo", Can: []Caller{CallerUser}, Input: "MountRepo", Result: "RepoSummary"}),
	EndpointRepoUnmount:                 epVoid(Endpoint{Op: "repo.unmount", Module: "repo", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "RepoUnmountInput"}),
	EndpointRepoLanguageList:            epOut[RepoLanguages](Endpoint{Op: "repo.language.list", Module: "repo", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "RepoLanguageListInput", Result: "RepoLanguages"}),
	EndpointRepoTemplateList:            epOut[RepoTemplates](Endpoint{Op: "repo.template.list", Module: "repo", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "RepoTemplateListInput", Result: "RepoTemplates"}),
	EndpointRepoActivityGet:             epOut[RepoActivity](Endpoint{Op: "repo.activity.get", Module: "repo", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "RepoActivityGetInput", Result: "RepoActivity"}),
	EndpointSessionStop:                 epVoid(Endpoint{Op: "session.stop", Doc: " Stops a session's turn; it stays, and a comment starts the next.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "SessionStopInput"}),
	EndpointSessionList:                 epOut[[]Session](Endpoint{Op: "session.list", Module: "session", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "SessionListInput", Result: "Vec<Session>"}),
	EndpointSessionGet:                  epOut[Session](Endpoint{Op: "session.get", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionGetInput", Result: "Session"}),
	EndpointSessionEventList:            epOut[SessionEventPage](Endpoint{Op: "session.event.list", Doc: " Its log, oldest first. `run` narrows to one run; cursor fields page history.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionEventListInput", Result: "SessionEventPage"}),
	EndpointSessionOpenWorkspace:        epOut[SessionWorkspace](Endpoint{Op: "session.openWorkspace", Module: "session", Can: []Caller{CallerUser, CallerRemote}, Input: "SessionOpenWorkspaceInput", Result: "SessionWorkspace"}),
	EndpointSessionCloseWorkspace:       epVoid(Endpoint{Op: "session.closeWorkspace", Doc: " Closes a direct workspace chat session, aborting any running turn without touching the project directory.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionCloseWorkspaceInput"}),
	EndpointSessionSend:                 epOut[Session](Endpoint{Op: "session.send", Doc: " Starts a turn when idle; steers the current turn when working.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionSendInput", Result: "Session"}),
	EndpointSessionRespondPermission:    epVoid(Endpoint{Op: "session.respondPermission", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionRespondPermissionInput"}),
	EndpointSessionRespondInteraction:   epVoid(Endpoint{Op: "session.respondInteraction", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionRespondInteractionInput"}),
	EndpointSessionSetConfig:            epOut[SessionWorkspace](Endpoint{Op: "session.setConfig", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionSetConfigInput", Result: "SessionWorkspace"}),
	EndpointSessionChildTranscript:      epOut[SessionChildTranscript](Endpoint{Op: "session.childTranscript", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionChildTranscriptInput", Result: "SessionChildTranscript"}),
	EndpointSessionCompact:              epOut[SessionCompactResult](Endpoint{Op: "session.compact", Doc: " Manually triggers context compaction for a durable or runtime session.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionCompactInput", Result: "SessionCompactResult"}),
	EndpointSessionRunCode:              epOut[SessionRunCodeResult](Endpoint{Op: "session.runCode", Doc: " Executes a durable CodeMode JavaScript script in the session's tool context.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionRunCodeInput", Result: "SessionRunCodeResult"}),
	EndpointSessionEvalCreate:           epOut[SessionEval](Endpoint{Op: "session.eval.create", Doc: " Saves the turn begun at a step of a session's log as an eval case with expected behavior.", Module: "session", Can: []Caller{CallerUser, CallerRemote}, Input: "SessionEvalRequest", Result: "SessionEval"}),
	EndpointSessionApprovalList:         epOut[[]SessionApproval](Endpoint{Op: "session.approval.list", Doc: " Lists pending durable tool approvals for a session.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "SessionApprovalListInput", Result: "Vec<SessionApproval>"}),
	EndpointSessionApprovalResolve:      epVoid(Endpoint{Op: "session.approval.resolve", Doc: " Approves or rejects a pending durable tool approval for a session.", Module: "session", About: []string{"id", "taskId", "toolCallId"}, Can: []Caller{CallerUser}, Input: "SessionApprovalResolveInput"}),
	EndpointIssueConversationGet:        epOut[*string](Endpoint{Op: "issue.conversation.get", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "IssueConversationGetInput", Result: "Option<String>"}),
	EndpointIssueGithubList:             epOut[[]GitHubRef](Endpoint{Op: "issue.github.list", Doc: " The GitHub pull requests and issues an issue delivered or mentions, as cards; fields GitHub could not answer stay empty.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "IssueGithubListInput", Result: "Vec<GitHubRef>"}),
	EndpointIssueCommentList:            epOut[[]IssueComment](Endpoint{Op: "issue.comment.list", Doc: " Lists standalone comments attached directly to an issue, oldest first.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "IssueCommentListInput", Result: "Vec<IssueComment>"}),
	EndpointIssueCommentCreate:          epOut[Applied](Endpoint{Op: "issue.comment.create", Doc: " To the issue's newest session, as the user: a comment is on the issue, not on one step. A closed issue is refused: reopen it.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueCommentCreateInput", Result: "Applied"}),
	EndpointIssueCommentDelete:          epVoid(Endpoint{Op: "issue.comment.delete", Doc: " Deletes a standalone comment belonging to an issue.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueCommentDeleteInput"}),
	EndpointIssueDiffGet:                epOut[Changes](Endpoint{Op: "issue.diff.get", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueDiffGetInput", Result: "Changes"}),
	EndpointIssueHistoryList:            epOut[[]IssueHistory](Endpoint{Op: "issue.history.list", Doc: " One joined read of issues and their real sessions, including explicit missing records.", Module: "issue", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<IssueHistory>"}),
	EndpointIssueList:                   epOut[[]Issue](Endpoint{Op: "issue.list", Doc: " The open issues by default, the newest first; the filter narrows them.", Module: "issue", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueFilter", Result: "Vec<Issue>"}),
	EndpointIssueReview:                 epOut[Issue](Endpoint{Op: "issue.review", Doc: " A verdict on what was handed back; a pass only makes it ready, completing it is issue.status.update to done.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueReviewInput", Result: "Issue"}),
	EndpointIssueSplit:                  epOut[string](Endpoint{Op: "issue.split", Doc: " The issue becomes a parent issue and the split's issues its children, started at once.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerSession}, Input: "IssueSplitInput", Result: "String"}),
	EndpointIssueGet:                    epOut[Issue](Endpoint{Op: "issue.get", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueGetInput", Result: "Issue"}),
	EndpointIssueRunList:                epOut[[]Run](Endpoint{Op: "issue.run.list", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "IssueRunListInput", Result: "Vec<Run>"}),
	EndpointIssueTimelineGet:            epOut[IssueTimeline](Endpoint{Op: "issue.timeline.get", Doc: " The issue's milestones, newest first, and what all its runs cost.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "IssueTimelineGetInput", Result: "IssueTimeline"}),
	EndpointIssueCreate:                 epOut[AppliedIssue](Endpoint{Op: "issue.create", Module: "issue", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueRequest", Result: "AppliedIssue"}),
	EndpointIssueUpdate:                 epOut[AppliedIssue](Endpoint{Op: "issue.update", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueUpdateInput", Result: "AppliedIssue"}),
	EndpointIssueEvidenceAttach:         epOut[[]ComparePair](Endpoint{Op: "issue.evidence.attach", Doc: " An image on the before or after side of a compare pair in one acceptance table row; returns the row's pairs.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "IssueEvidenceInput", Result: "Vec<ComparePair>"}),
	EndpointIssueDelete:                 epVoid(Endpoint{Op: "issue.delete", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, DryRun: "issue.previewDelete", Input: "IssueDeleteInput"}),
	EndpointIssuePreviewDelete:          epOut[Preview](Endpoint{Op: "issue.previewDelete", Doc: " What issue.delete would do, refused as it would be; nothing changes.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "IssueDeleteInput", Result: "Preview"}),
	EndpointIssueStatusUpdate:           epOut[AppliedIssue](Endpoint{Op: "issue.status.update", Doc: " Moving an issue is what it does, by where it stands: todo sends it out (or waits for room), or back from review is another round (the words are the findings.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, DryRun: "issue.status.previewUpdate", Input: "IssueStatusUpdateInput", Result: "AppliedIssue"}),
	EndpointIssueStatusPreviewUpdate:    epOut[Preview](Endpoint{Op: "issue.status.previewUpdate", Doc: " What issue.status.update would do with the same body, refused as it would be; nothing changes.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueStatusUpdateInput", Result: "Preview"}),
	EndpointIssueRefine:                 epOut[Issue](Endpoint{Op: "issue.refine", Doc: " A session reads the code and writes the backlog issue to the issue's format (title, description, acceptance standards), then leaves.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueRefineInput", Result: "Issue"}),
	EndpointIssueRetroGet:               epOut[IssueRetroReport](Endpoint{Op: "issue.retro.get", Doc: " Deterministic issue cycle-time and retro analytics for a time window.", Module: "issue", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueRetroGetInput", Result: "IssueRetroReport"}),
	EndpointIssueDigestGet:              epOut[MorningDigest](Endpoint{Op: "issue.digest.get", Doc: " Three-part morning digest combining overnight progress, repo health, and confirmable backlog triage.", Module: "issue", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueDigestGetInput", Result: "MorningDigest"}),
	EndpointIssueTriageList:             epOut[[]BacklogTriageSuggestion](Endpoint{Op: "issue.triage.list", Doc: " Pending backlog triage suggestions awaiting explicit user confirmation.", Module: "issue", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Result: "Vec<BacklogTriageSuggestion>"}),
	EndpointIssueTriageSuggest:          epOut[BacklogTriageSuggestion](Endpoint{Op: "issue.triage.suggest", Doc: " Proposes a non-destructive triage suggestion for a backlog issue without overwriting its fields.", Module: "issue", About: []string{"issueId"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "BacklogTriageSuggestInput", Result: "BacklogTriageSuggestion"}),
	EndpointIssueTriageConfirm:          epOut[AppliedIssue](Endpoint{Op: "issue.triage.confirm", Doc: " Applies a pending backlog triage suggestion after explicit user click/confirmation.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "BacklogTriageConfirmInput", Result: "AppliedIssue"}),
	EndpointIssueTriageDismiss:          epVoid(Endpoint{Op: "issue.triage.dismiss", Doc: " Dismisses a pending backlog triage suggestion without modifying the issue.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "BacklogTriageDismissInput"}),
	EndpointCronCreate:                  epOut[Cron](Endpoint{Op: "cron.create", Module: "cron", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "CronRequest", Result: "Cron"}),
	EndpointCronList:                    epOut[[]Cron](Endpoint{Op: "cron.list", Module: "cron", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Result: "Vec<Cron>"}),
	EndpointCronUpdate:                  epVoid(Endpoint{Op: "cron.update", Doc: " Only what the body gives changes.", Module: "cron", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "CronUpdateInput"}),
	EndpointCronDelete:                  epVoid(Endpoint{Op: "cron.delete", Module: "cron", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, DryRun: "cron.previewDelete", Input: "CronDeleteInput"}),
	EndpointCronPreviewDelete:           epOut[Preview](Endpoint{Op: "cron.previewDelete", Doc: " What delete would do, refused as it would be; nothing changes.", Module: "cron", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "CronDeleteInput", Result: "Preview"}),
	EndpointChannelMessageSend:          epVoid(Endpoint{Op: "channel.message.send", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerSession}, Input: "SayRequest"}),
	EndpointChannelCreate:               epOut[string](Endpoint{Op: "channel.create", Module: "channel", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "ChannelRequest", Result: "String"}),
	EndpointChannelUpdate:               epVoid(Endpoint{Op: "channel.update", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "ChannelUpdateInput"}),
	EndpointChannelMessageList:          epOut[[]ChatMessage](Endpoint{Op: "channel.message.list", Doc: " What deleteTask would do, refused as it would be; nothing changes.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "ChannelMessageListInput", Result: "Vec<ChatMessage>"}),
	EndpointChannelMarkRead:             epVoid(Endpoint{Op: "channel.markRead", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelMarkReadInput"}),
	EndpointChannelMessageUpdate:        epOut[ChatMessage](Endpoint{Op: "channel.message.update", Doc: " The user's own words, changed; nobody is told again.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "MessageEdit", Result: "ChatMessage"}),
	EndpointChannelMessageDelete:        epVoid(Endpoint{Op: "channel.message.delete", Doc: " Any message: its words go, its number stays, and what it still had to hand is dropped.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, DryRun: "channel.message.previewDelete", Input: "ChannelMessageDeleteInput"}),
	EndpointChannelMessagePreviewDelete: epOut[Preview](Endpoint{Op: "channel.message.previewDelete", Doc: " What channel.message.delete would do, refused as it would be; nothing changes.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelMessageDeleteInput", Result: "Preview"}),
	EndpointChannelMessageSearch:        epOut[[]MessageHit](Endpoint{Op: "channel.message.search", Module: "channel", Can: []Caller{CallerUser, CallerRemote}, Input: "MessageSearch", Result: "Vec<MessageHit>"}),
	EndpointChannelReactionSet:          epOut[ChatMessage](Endpoint{Op: "channel.reaction.set", Doc: " The user's reaction on or off; as it already is, nothing changes.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ReactionSet", Result: "ChatMessage"}),
	EndpointChannelPinSet:               epOut[ChatMessage](Endpoint{Op: "channel.pin.set", Doc: " The message pinned or not; as it already is, nothing changes.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelPinSetInput", Result: "ChatMessage"}),
	EndpointChannelPinList:              epOut[[]ChatMessage](Endpoint{Op: "channel.pin.list", Doc: " A channel's pinned messages, newest pinned first.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelPinListInput", Result: "Vec<ChatMessage>"}),
	EndpointChannelThreadCreate:         epOut[string](Endpoint{Op: "channel.thread.create", Doc: " The thread under a message, made if it has none: its id. requestKey: as IssueRequest's.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelThreadCreateInput", Result: "String"}),
	EndpointChannelArchiveSet:           epVoid(Endpoint{Op: "channel.archive.set", Doc: " Out of the sidebar and the thread lists (on), or back. its messages and address stay.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "OnSet"}),
	EndpointChannelDelete:               epVoid(Endpoint{Op: "channel.delete", Doc: " A channel nothing points at any more, with its threads and messages.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, DryRun: "channel.previewDelete", Input: "ChannelPinListInput"}),
	EndpointChannelPreviewDelete:        epOut[Preview](Endpoint{Op: "channel.previewDelete", Doc: " What channel.delete would do, refused as it would be; nothing changes.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelPinListInput", Result: "Preview"}),
	EndpointChannelDirectCreate:         epOut[string](Endpoint{Op: "channel.direct.create", Doc: " The user's direct channel with a helper profile (or another participant), made if there is none: its id.", Module: "channel", About: []string{"agent"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelDirectCreateInput", Result: "String"}),
	EndpointChannelNotifySet:            epVoid(Endpoint{Op: "channel.notify.set", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NotifyRequest"}),
	EndpointChannelMarkUnread:           epVoid(Endpoint{Op: "channel.markUnread", Doc: " The user's read moved back to just before this message.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelMarkUnreadInput"}),
	EndpointChannelList:                 epOut[[]Channel](Endpoint{Op: "channel.list", Doc: " Every channel and direct channel, the default first.", Module: "channel", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Result: "Vec<Channel>"}),
	EndpointChannelUnreadList:           epOut[[]ChannelUnread](Endpoint{Op: "channel.unread.list", Doc: " The places the caller has not read all of, the newest first.", Module: "channel", Can: []Caller{CallerUser, CallerRemote, CallerSession}, Result: "Vec<ChannelUnread>"}),
	EndpointConnectorLogin:              epOut[ConnectorStatus](Endpoint{Op: "connector.login", Module: "connector", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "ConnectorLoginInput", Result: "ConnectorStatus"}),
	EndpointConnectorVerify:             epOut[ConnectorStatus](Endpoint{Op: "connector.verify", Module: "connector", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "ConnectorVerifyInput", Result: "ConnectorStatus"}),
	EndpointConnectorLogout:             epOut[ConnectorStatus](Endpoint{Op: "connector.logout", Module: "connector", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "ConnectorLogoutInput", Result: "ConnectorStatus"}),
	EndpointConnectorChannelSet:         epOut[ConnectorStatus](Endpoint{Op: "connector.channel.set", Module: "connector", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "ConnectorChannelSetInput", Result: "ConnectorStatus"}),
	EndpointConnectorOutboxClear:        epOut[ConnectorOutboxClearResult](Endpoint{Op: "connector.outbox.clear", Module: "connector", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "ConnectorOutboxClearInput", Result: "ConnectorOutboxClearResult"}),
	EndpointMediaDialogueCreate:         epOut[MediaAudioJob](Endpoint{Op: "media.dialogue.create", Module: "media", Can: []Caller{CallerUser, CallerOrchestrator}, Input: "MediaSpeakersRequest", Result: "MediaAudioJob"}),
	EndpointMediaVoiceDesignCreate:      epOut[MediaAudioJob](Endpoint{Op: "media.voiceDesign.create", Module: "media", Can: []Caller{CallerUser, CallerOrchestrator}, Input: "MediaVoiceDesignRequest", Result: "MediaAudioJob"}),
	EndpointMediaCloneCreate:            epOut[MediaAudioJob](Endpoint{Op: "media.clone.create", Module: "media", Can: []Caller{CallerUser}, Input: "MediaCloneRequest", Result: "MediaAudioJob"}),
	EndpointMediaTranscriptionCreate:    epOut[MediaAudioJob](Endpoint{Op: "media.transcription.create", Module: "media", Can: []Caller{CallerUser}, Input: "MediaTranscriptionRequest", Result: "MediaAudioJob"}),
	EndpointMediaAudioResume:            epOut[MediaAudioJob](Endpoint{Op: "media.audio.resume", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "MediaAudioJob"}),
	EndpointMediaAudioPreviewCleanup:    epOut[Preview](Endpoint{Op: "media.audio.previewCleanup", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "Preview"}),
	EndpointMediaAudioCleanup:           epOut[MediaAudioJob](Endpoint{Op: "media.audio.cleanup", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, DryRun: "media.audio.previewCleanup", Input: "MediaJobRequest", Result: "MediaAudioJob"}),
	EndpointMediaInputCreate:            epOut[MediaInput](Endpoint{Op: "media.input.create", Module: "media", Can: []Caller{CallerUser}, Input: "MediaInputRequest", Result: "MediaInput"}),
	EndpointMediaInputAdopt:             epOut[MediaInput](Endpoint{Op: "media.input.adopt", Doc: " A kept attachment (a library item) taken as an input, checked as an upload is.", Module: "media", Can: []Caller{CallerUser}, Input: "MediaInputAdoptInput", Result: "MediaInput"}),
	EndpointMediaInputList:              epOut[[]MediaInput](Endpoint{Op: "media.input.list", Module: "media", Can: []Caller{CallerUser}, Result: "Vec<MediaInput>"}),
	EndpointMediaInputDelete:            epVoid(Endpoint{Op: "media.input.delete", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, DryRun: "media.input.previewDelete", Input: "MediaJobRequest"}),
	EndpointMediaInputPreviewDelete:     epOut[Preview](Endpoint{Op: "media.input.previewDelete", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "Preview"}),
	EndpointMediaImageCreate:            epOut[MediaImageJob](Endpoint{Op: "media.image.create", Module: "media", Can: []Caller{CallerUser, CallerOrchestrator, CallerSession}, Input: "MediaImageRequest", Result: "MediaImageJob"}),
	EndpointMediaUnderstandingCreate:    epOut[MediaUnderstandingJob](Endpoint{Op: "media.understanding.create", Module: "media", Can: []Caller{CallerUser}, Input: "MediaUnderstandingRequest", Result: "MediaUnderstandingJob"}),
	EndpointMediaUnderstandingAuthorize: epOut[MediaUnderstandingJob](Endpoint{Op: "media.understanding.authorize", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaUnderstandingAuthorizationRequest", Result: "MediaUnderstandingJob"}),
	EndpointMediaUnderstandingStart:     epOut[MediaUnderstandingJob](Endpoint{Op: "media.understanding.start", Module: "media", About: []string{"id"}, Can: []Caller{CallerOrchestrator}, Input: "MediaJobRequest", Result: "MediaUnderstandingJob"}),
	EndpointMediaSpeechCreate:           epOut[MediaSpeechJob](Endpoint{Op: "media.speech.create", Module: "media", Can: []Caller{CallerUser, CallerOrchestrator}, Input: "MediaSpeechRequest", Result: "MediaSpeechJob"}),
	EndpointMediaSpeechResume:           epOut[MediaSpeechJob](Endpoint{Op: "media.speech.resume", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "MediaSpeechJob"}),
	EndpointMediaUnderstandingCleanup:   epOut[MediaUnderstandingJob](Endpoint{Op: "media.understanding.cleanup", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "MediaUnderstandingJob"}),
	EndpointMediaJobGet:                 epOut[MediaJob](Endpoint{Op: "media.job.get", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser, CallerOrchestrator, CallerSession}, Input: "MediaJobRequest", Result: "MediaJob"}),
	EndpointMediaJobCancel:              epOut[MediaJob](Endpoint{Op: "media.job.cancel", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser, CallerOrchestrator, CallerSession}, Input: "MediaJobRequest", Result: "MediaJob"}),
	EndpointMediaJobPreviewRelease:      epOut[Preview](Endpoint{Op: "media.job.previewRelease", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "Preview"}),
	EndpointMediaJobRelease:             epOut[MediaJob](Endpoint{Op: "media.job.release", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, DryRun: "media.job.previewRelease", Input: "MediaJobRequest", Result: "MediaJob"}),
	EndpointMediaJobDownload:            epOut[MediaJob](Endpoint{Op: "media.job.download", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser, CallerOrchestrator, CallerSession}, Input: "MediaJobRequest", Result: "MediaJob"}),
	EndpointMediaJobList:                epOut[[]MediaJob](Endpoint{Op: "media.job.list", Module: "media", Can: []Caller{CallerUser, CallerOrchestrator, CallerSession}, Result: "Vec<MediaJob>"}),
	EndpointLibraryItemList:             epOut[LibraryItems](Endpoint{Op: "library.item.list", Doc: " Newest first.", Module: "media", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "LibraryListRequest", Result: "LibraryItems"}),
	EndpointLibraryItemAdd:              epOut[LibraryItem](Endpoint{Op: "library.item.add", Module: "media", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "LibraryAddRequest", Result: "LibraryItem"}),
	EndpointLibraryItemDelete:           epVoid(Endpoint{Op: "library.item.delete", Doc: " Only the item goes: a message that has the file still opens it.", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, DryRun: "library.item.previewDelete", Input: "LibraryItemDeleteInput"}),
	EndpointLibraryItemPreviewDelete:    epOut[Preview](Endpoint{Op: "library.item.previewDelete", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "LibraryItemDeleteInput", Result: "Preview"}),
	EndpointVoiceMossVerify:             epOut[Validation](Endpoint{Op: "voice.moss.verify", Doc: " Whether MOSS Live takes the key: a session is attached and closed again, nothing is said.", Module: "voice", Can: []Caller{CallerUser}, Result: "Validation"}),
	EndpointNoteList:                    epOut[[]Note](Endpoint{Op: "note.list", Doc: " Notes filtered by channel, issue, noteType, or parentId, newest first.", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteListRequest", Result: "Vec<Note>"}),
	EndpointNoteGet:                     epOut[Note](Endpoint{Op: "note.get", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteGetInput", Result: "Note"}),
	EndpointNoteContentGet:              epOut[NoteContent](Endpoint{Op: "note.content.get", Doc: " Reads the note's primary entry file content (optionally at a historical immutable snapshot version).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteReadRequest", Result: "NoteContent"}),
	EndpointNoteCreate:                  epOut[Note](Endpoint{Op: "note.create", Doc: " Creates a new directory-backed note seeded with starter files for its `noteType`.", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteRequest", Result: "Note"}),
	EndpointNoteVersionCreate:           epOut[Note](Endpoint{Op: "note.version.create", Doc: " Cuts a new immutable directory snapshot version over the latest state.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteVersionRequest", Result: "Note"}),
	EndpointNoteUpdate:                  epOut[Note](Endpoint{Op: "note.update", Doc: " Updates a note's title, parent, sort order, or linked issue.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteUpdateRequest", Result: "Note"}),
	EndpointNoteDelete:                  epVoid(Endpoint{Op: "note.delete", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, DryRun: "note.previewDelete", Input: "NoteDeleteInput"}),
	EndpointNotePreviewDelete:           epOut[Preview](Endpoint{Op: "note.previewDelete", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteDeleteInput", Result: "Preview"}),
	EndpointNoteTreeMove:                epOut[Note](Endpoint{Op: "note.tree.move", Doc: " Moves a note within the page tree hierarchy (enforcing cycle protection).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteTreeMoveRequest", Result: "Note"}),
	EndpointNoteLinkList:                epOut[EntityLinkListResult](Endpoint{Op: "note.link.list", Doc: " Lists outgoing `[[note:...]]`/`[[issue:...]]` links and backlinks for an entity.", Module: "note", About: []string{"entityId"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "EntityLinkListRequest", Result: "EntityLinkListResult"}),
	EndpointEntityLinkList:              epOut[EntityLinkListResult](Endpoint{Op: "entity.link.list", Doc: " Lists outgoing and incoming canonical `entity_link` edges for any entity.", Module: "note", About: []string{"entityId"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "EntityLinkListRequest", Result: "EntityLinkListResult"}),
	EndpointEntityLinkUpsert:            epOut[EntityLink](Endpoint{Op: "entity.link.upsert", Doc: " Explicitly creates or updates a canonical cross-system link edge.", Module: "note", About: []string{"source", "target"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "EntityLinkUpsertRequest", Result: "EntityLink"}),
	EndpointEntityLinkDelete:            epVoid(Endpoint{Op: "entity.link.delete", Doc: " Deletes a cross-system link edge (normalizing symmetric kinds automatically).", Module: "note", About: []string{"source", "target"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "EntityLinkDeleteRequest"}),
	EndpointNoteDocView:                 epOut[DocView](Endpoint{Op: "note.doc.view", Doc: " Projects a `doc` note's blocks, slide count, word count, and extracted links.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteDocViewRequest", Result: "DocView"}),
	EndpointNoteDocAppendBlock:          epOut[DocView](Endpoint{Op: "note.doc.appendBlock", Doc: " Appends a DocBlock to a `doc` note cleanly via Loro CRDT.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteDocAppendBlockRequest", Result: "DocView"}),
	EndpointNoteDocApplyOps:             epOut[DocView](Endpoint{Op: "note.doc.applyOps", Doc: " Applies incremental `DocMutationOp`s to a `doc` note cleanly via Loro CRDT.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteDocApplyOpsRequest", Result: "DocView"}),
	EndpointNoteCanvasAllocateFrame:     epOut[NoteCanvasFrameResult](Endpoint{Op: "note.canvas.allocateFrame", Doc: " Allocates a non-overlapping Frame (`container`) region on a `canvas` whiteboard and broadcasts live agent presence.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCanvasAllocateFrameRequest", Result: "NoteCanvasFrameResult"}),
	EndpointNoteCanvasDrawFlowchart:     epOut[NoteCanvasMutationResult](Endpoint{Op: "note.canvas.drawFlowchart", Doc: " Draws an auto-laid-out flowchart (nodes + labeled arrows) inside a target Frame in one atomic CRDT commit.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCanvasDrawFlowchartRequest", Result: "NoteCanvasMutationResult"}),
	EndpointNoteCanvasAddSticky:         epOut[NoteCanvasMutationResult](Endpoint{Op: "note.canvas.addSticky", Doc: " Posts a categorized sticky note (`topic`, `decision`, `risk`, `todo`) into a Frame or next to a target element.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCanvasAddStickyRequest", Result: "NoteCanvasMutationResult"}),
	EndpointNoteCanvasPinImage:          epOut[NoteCanvasMutationResult](Endpoint{Op: "note.canvas.pinImage", Doc: " Pins a generated or local image card into a Frame or next to a target element on a `canvas` whiteboard.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCanvasPinImageRequest", Result: "NoteCanvasMutationResult"}),
	EndpointNoteCanvasApplyTemplate:     epOut[NoteCanvasApplyTemplateResult](Endpoint{Op: "note.canvas.applyTemplate", Doc: " Applies a curated 4-zone meeting template (`apply`) or reorganizes existing board elements into it (`organize`).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCanvasApplyTemplateRequest", Result: "NoteCanvasApplyTemplateResult"}),
	EndpointNoteCanvasMeetingWrapUp:     epOut[NoteCanvasMeetingWrapUpResult](Endpoint{Op: "note.canvas.meetingWrapUp", Doc: " Archives a collaborative whiteboard into a structured meeting minutes Doc and optionally batch-creates Issues from `todo` stickies.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCanvasMeetingWrapUpRequest", Result: "NoteCanvasMeetingWrapUpResult"}),
	EndpointNoteCanvasPatch:             epOut[NoteCanvasMutationResult](Endpoint{Op: "note.canvas.patch", Doc: " Applies element-level Loro CRDT patches (upsert/delete elements or update meta) to a `canvas` whiteboard without clobbering concurrent peers.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCanvasPatchRequest", Result: "NoteCanvasMutationResult"}),
	EndpointNoteBaseView:                epOut[BaseViewSnapshot](Endpoint{Op: "note.base.view", Doc: " Projects a filtered, sorted, grouped, and summarized Multi-Dimensional Base sheet.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "BaseViewRequest", Result: "BaseViewSnapshot"}),
	EndpointNoteBaseUpsertRow:           epOut[BaseViewSnapshot](Endpoint{Op: "note.base.upsertRow", Doc: " Inserts or updates a row in a `base` note sheet.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "BaseUpsertRowRequest", Result: "BaseViewSnapshot"}),
	EndpointNoteBaseCreate:              epOut[BaseCreateResult](Endpoint{Op: "note.base.create", Doc: " Creates a Base note with template, decoration, sheets, and backing row pages.", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "BaseCreateRequest", Result: "BaseCreateResult"}),
	EndpointNoteBaseColumnMutate:        epOut[BaseViewSnapshot](Endpoint{Op: "note.base.mutateColumn", Doc: " Mutates Base sheet columns and schema constraints atomically.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "BaseColumnMutateRequest", Result: "BaseViewSnapshot"}),
	EndpointNoteBaseViewMutate:          epOut[BaseViewSnapshot](Endpoint{Op: "note.base.mutateView", Doc: " Mutates Base sheet views, filters, sorts, gallery config, or decoration.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "BaseViewMutateRequest", Result: "BaseViewSnapshot"}),
	EndpointNoteBaseRowMutate:           epOut[BaseViewSnapshot](Endpoint{Op: "note.base.mutateRow", Doc: " Mutates Base rows (upsert, delete, reorder) with schema validation and Row=Page lifecycle.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "BaseRowMutateRequest", Result: "BaseViewSnapshot"}),
	EndpointNoteBaseRunAgentColumn:      epOut[BaseRunAgentColumnResult](Endpoint{Op: "note.base.runAgentColumn", Doc: " Runs an Agent Action column across selected or pending rows of a `base` note sheet.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "BaseRunAgentColumnRequest", Result: "BaseRunAgentColumnResult"}),
	EndpointNoteAnnotationUpsert:        epOut[NoteAnnotationMutationResult](Endpoint{Op: "note.annotation.upsert", Doc: " Upserts a non-destructive `MediaAnnotation` on a `doc` media/compare block or `media` note and optionally syncs its linked `base` row.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteAnnotationUpsertRequest", Result: "NoteAnnotationMutationResult"}),
	EndpointNoteAnnotationDelete:        epOut[NoteAnnotationMutationResult](Endpoint{Op: "note.annotation.delete", Doc: " Deletes a non-destructive `MediaAnnotation` from a `doc` media/compare block or `media` note.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteAnnotationDeleteRequest", Result: "NoteAnnotationMutationResult"}),
	EndpointNoteBaseSyncReview:          epOut[NoteReviewSyncResult](Endpoint{Op: "note.base.syncReview", Doc: " Bidirectionally syncs `MediaAnnotation` pins in a `doc` note with an embedded `base` review checklist (creating one when absent).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteReviewSyncRequest", Result: "NoteReviewSyncResult"}),
	EndpointNoteTypeList:                epOut[[]NoteTypeInfo](Endpoint{Op: "note.type.list", Doc: " All 4 consolidated note primitives (`doc`, `base`, `canvas`, `media`).", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Result: "Vec<NoteTypeInfo>"}),
	EndpointNoteTypeRead:                epOut[NoteTypeGuide](Endpoint{Op: "note.type.read", Doc: " A note primitive's SKILL.md guide or one of its named reference chapters.", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteTypeReadRequest", Result: "NoteTypeGuide"}),
	EndpointNoteFileList:                epOut[NoteFileListResult](Endpoint{Op: "note.file.list", Doc: " Lists files (`manifest.json`, `structure/*`, `asset/*`) inside a note directory.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteFileListRequest", Result: "NoteFileListResult"}),
	EndpointNoteFileGet:                 epOut[NoteFileContent](Endpoint{Op: "note.file.get", Doc: " Reads one file by relative path inside a note directory (or historical version snapshot).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteFileGetRequest", Result: "NoteFileContent"}),
	EndpointNoteFileWrite:               epOut[NoteFileWriteResult](Endpoint{Op: "note.file.write", Doc: " Atomically writes one or more files into `structure/` or `asset/` with origin attribution and collab sync.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteFileWriteRequest", Result: "NoteFileWriteResult"}),
	EndpointNoteFileDelete:              epOut[NoteFileDeleteResult](Endpoint{Op: "note.file.delete", Doc: " Deletes a relative path under `structure/` or `asset/` with origin attribution and collab sync.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteFileDeleteRequest", Result: "NoteFileDeleteResult"}),
	EndpointNoteSuggestionList:          epOut[[]Suggestion](Endpoint{Op: "note.suggestion.list", Doc: " The open and resolved suggestions on a note, oldest first.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteSuggestionListInput", Result: "Vec<Suggestion>"}),
	EndpointNoteSuggestionCreate:        epOut[Suggestion](Endpoint{Op: "note.suggestion.create", Doc: " A proposed edit to a file or structured target inside a note directory.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteSuggestionCreateInput", Result: "Suggestion"}),
	EndpointNoteSuggestionAccept:        epOut[Suggestion](Endpoint{Op: "note.suggestion.accept", Doc: " Accepts a pending suggestion and applies it to the note directory and collab state.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteSuggestionAcceptInput", Result: "Suggestion"}),
	EndpointNoteSuggestionReject:        epOut[Suggestion](Endpoint{Op: "note.suggestion.reject", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteSuggestionAcceptInput", Result: "Suggestion"}),
	EndpointNotePresenceUpdate:          epVoid(Endpoint{Op: "note.presence.update", Doc: " Ephemeral live presence update (cursor, selection, highlight, viewport); never persisted to SQLite.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NotePresenceUpdateRequest"}),
	EndpointNoteHistoryList:             epOut[[]NoteHistoryEntry](Endpoint{Op: "note.history.list", Doc: " Collaborative commit history timeline, newest first.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryListRequest", Result: "Vec<NoteHistoryEntry>"}),
	EndpointNoteHistoryPreview:          epOut[NoteHistoryPreviewResult](Endpoint{Op: "note.history.preview", Doc: " Read-only snapshot projection at the requested Loro frontiers.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryPreviewRequest", Result: "NoteHistoryPreviewResult"}),
	EndpointNoteHistoryRestore:          epOut[Note](Endpoint{Op: "note.history.restore", Doc: " Restore a note to the snapshot at the requested Loro frontiers as a new commit.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryRestoreRequest", Result: "Note"}),
	EndpointNoteHistoryFork:             epOut[Note](Endpoint{Op: "note.history.fork", Doc: " Fork a new note starting from the snapshot at the requested Loro frontiers.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryForkRequest", Result: "Note"}),
	EndpointNoteHistoryUndoOrigin:       epOut[Note](Endpoint{Op: "note.history.undoOrigin", Doc: " Selectively undo commits matching one origin while preserving concurrent edits from other actors.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryUndoOriginRequest", Result: "Note"}),
	EndpointNoteHistoryCompact:          epOut[Note](Endpoint{Op: "note.history.compact", Doc: " Compact old operation history into a shallow snapshot while keeping current state intact.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryCompactRequest", Result: "Note"}),
	EndpointNoteCollabExport:            epOut[NoteCollabExportResult](Endpoint{Op: "note.collab.export", Doc: " Export incremental Loro CRDT updates (or full snapshot) relative to a client VersionVector.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCollabExportRequest", Result: "NoteCollabExportResult"}),
	EndpointNoteCollabImport:            epOut[NoteCollabImportResult](Endpoint{Op: "note.collab.import", Doc: " Import incremental Loro CRDT updates (or snapshot) into a note and optionally return missing server updates.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteCollabImportRequest", Result: "NoteCollabImportResult"}),
	EndpointNoteCoverSet:                epOut[*NoteCover](Endpoint{Op: "note.cover.set", Doc: " Saves or clears a note cover image (`asset/cover.<hash>.<ext>` or derived capture).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCoverSetRequest", Result: "Option<NoteCover>"}),
	EndpointNoteAssetImport:             epOut[NoteAssetImportResult](Endpoint{Op: "note.asset.import", Doc: " Imports an image into `asset/` from local path, attachment, media job, or safe URL.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteAssetImportRequest", Result: "NoteAssetImportResult"}),
	EndpointNoteExportHtml:              epOut[NoteExportHtmlResult](Endpoint{Op: "note.export.html", Doc: " Exports a `doc` note to one self-contained, print-ready HTML file; printing it from a browser makes the PDF.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteExportHtmlRequest", Result: "NoteExportHtmlResult"}),
	EndpointNoteEmbedUnfurl:             epOut[EmbedMeta](Endpoint{Op: "note.embed.unfurl", Doc: " Unfurls external URL metadata (YouTube, Bilibili, Twitter/X, GitHub, Figma, Web).", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteEmbedUnfurlRequest", Result: "EmbedMeta"}),
	EndpointProviderGet:                 epOut[ProviderStatus](Endpoint{Op: "provider.get", Module: "provider", Can: []Caller{CallerUser}, Result: "ProviderStatus"}),
	EndpointProviderUpdate:              epOut[ProviderStatus](Endpoint{Op: "provider.update", Module: "provider", Can: []Caller{CallerUser}, Input: "ProviderUpdate", Result: "ProviderStatus"}),
	EndpointProviderVerify:              epOut[ProviderStatus](Endpoint{Op: "provider.verify", Module: "provider", Can: []Caller{CallerUser}, Input: "ProviderVerifyRequest", Result: "ProviderStatus"}),
	EndpointProviderVoiceList:           epOut[ProviderVoiceListing](Endpoint{Op: "provider.voice.list", Module: "provider", About: []string{"connection"}, Can: []Caller{CallerUser}, Input: "ProviderVoiceRequest", Result: "ProviderVoiceListing"}),
	EndpointSettingGet:                  epOut[SettingsStatus](Endpoint{Op: "setting.get", Module: "setting", Can: []Caller{CallerUser, CallerRemote}, Result: "SettingsStatus"}),
	EndpointSettingValidate:             epOut[Validation](Endpoint{Op: "setting.validate", Doc: " The first thing Save would refuse in these settings, without saving them.", Module: "setting", Can: []Caller{CallerUser, CallerRemote}, Input: "SettingsUpdate", Result: "Validation"}),
	EndpointSettingUpdate:               epOut[SettingsStatus](Endpoint{Op: "setting.update", Module: "setting", Can: []Caller{CallerUser}, Input: "SettingsUpdate", Result: "SettingsStatus"}),
	EndpointAttachmentCreate:            epOut[Attachment](Endpoint{Op: "attachment.create", Doc: " Kept once by its bytes: the same file again is the same attachment.", Module: "attachment", Can: []Caller{CallerUser, CallerRemote}, Input: "AttachmentUpload", Result: "Attachment"}),
	EndpointAttachmentImportPath:        epOut[Attachment](Endpoint{Op: "attachment.importPath", Doc: " Local regular file imported directly into CAS without base64 framing (`Caller::User` only).", Module: "attachment", Can: []Caller{CallerUser}, Input: "AttachmentImportPathInput", Result: "Attachment"}),
	EndpointServerHealthGet:             epOut[Health](Endpoint{Op: "server.health.get", Module: "core", Can: []Caller{CallerUser, CallerRemote}, Result: "Health"}),
	EndpointDebugSnapshot:               epExternal(Endpoint{Op: "debug.snapshot", Module: "debug", Can: []Caller{CallerUser}, Result: "DebugSnapshot"}),
	EndpointDebugTimelineList:           epExternal(Endpoint{Op: "debug.timeline.list", Module: "debug", Can: []Caller{CallerUser}, Input: "DebugTimelineQuery", Result: "DebugTimelinePage"}),
	EndpointDebugTimelineClear:          epVoid(Endpoint{Op: "debug.timeline.clear", Module: "debug", Can: []Caller{CallerUser}}),
	EndpointDebugTrajectoryList:         epExternal(Endpoint{Op: "debug.trajectory.list", Module: "debug", Can: []Caller{CallerUser}, Result: "Vec<DebugTrajectorySummary>"}),
	EndpointDebugTrajectoryGet:          epExternal(Endpoint{Op: "debug.trajectory.get", Module: "debug", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "DebugTrajectoryGetRequest", Result: "DebugTrajectoryDetail"}),
	EndpointDebugTrajectoryExport:       epExternal(Endpoint{Op: "debug.trajectory.export", Module: "debug", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "DebugTrajectoryExportRequest", Result: "DebugTrajectoryExportResult"}),
	EndpointDebugOverrideSet:            epExternal(Endpoint{Op: "debug.override.set", Module: "debug", Can: []Caller{CallerUser}, Input: "DebugOverrideConfig", Result: "DebugOverrideConfig"}),
	EndpointDebugBundleExport:           epExternal(Endpoint{Op: "debug.bundle.export", Module: "debug", Can: []Caller{CallerUser}, Result: "DebugBundleResult"}),
	EndpointRemoteStatus:                epOut[RemoteStatus](Endpoint{Op: "remote.status", Module: "remote", Can: []Caller{CallerUser}, Result: "RemoteStatus"}),
	EndpointRemoteEnable:                epOut[RemoteStatus](Endpoint{Op: "remote.enable", Module: "remote", Can: []Caller{CallerUser}, Input: "RemoteEnableRequest", Result: "RemoteStatus"}),
	EndpointRemoteDisable:               epOut[RemoteStatus](Endpoint{Op: "remote.disable", Module: "remote", Can: []Caller{CallerUser}, Result: "RemoteStatus"}),
	EndpointRemotePairCreate:            epOut[RemotePairCode](Endpoint{Op: "remote.pair.create", Module: "remote", Can: []Caller{CallerUser}, Result: "RemotePairCode"}),
	EndpointRemotePairExchange:          epOut[RemotePairExchangeResult](Endpoint{Op: "remote.pair.exchange", Module: "remote", Can: []Caller{CallerUser, CallerRemote}, Input: "RemotePairExchangeRequest", Result: "RemotePairExchangeResult"}),
	EndpointRemoteDeviceRevoke:          epVoid(Endpoint{Op: "remote.device.revoke", Module: "remote", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "RemoteDeviceRevokeRequest"}),
	EndpointRemoteDeviceRotate:          epOut[RemoteDeviceRotateResult](Endpoint{Op: "remote.device.rotate", Module: "remote", Can: []Caller{CallerRemote}, Result: "RemoteDeviceRotateResult"}),
	EndpointRemoteMediaSign:             epOut[RemoteMediaSignResult](Endpoint{Op: "remote.media.sign", Module: "remote", Can: []Caller{CallerUser, CallerRemote}, Input: "RemoteMediaSignRequest", Result: "RemoteMediaSignResult"}),
	EndpointRemoteWhoami:                epOut[RemoteWhoami](Endpoint{Op: "remote.whoami", Module: "remote", Can: []Caller{CallerUser, CallerRemote}, Result: "RemoteWhoami"}),
	EndpointMachineList:                 epOut[[]MachineInfo](Endpoint{Op: "machine.list", Module: "machine", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<MachineInfo>"}),
	EndpointGameShopList:                epOut[FarmShopView](Endpoint{Op: "game.shop.list", Module: "game", Can: []Caller{CallerUser, CallerRemote}, Result: "FarmShopView"}),
	EndpointGameShopBuy:                 epOut[FarmShopView](Endpoint{Op: "game.shop.buy", Module: "game", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ShopPurchaseRequest", Result: "FarmShopView"}),
	EndpointAuthStatus:                  epOut[AuthStatus](Endpoint{Op: "auth.status", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Result: "AuthStatus"}),
	EndpointAuthBootstrap:               epOut[AuthLoginResult](Endpoint{Op: "auth.bootstrap", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Input: "AuthBootstrapRequest", Result: "AuthLoginResult"}),
	EndpointAuthLogin:                   epOut[AuthLoginResult](Endpoint{Op: "auth.login", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Input: "AuthLoginRequest", Result: "AuthLoginResult"}),
	EndpointAuthRegister:                epOut[AuthLoginResult](Endpoint{Op: "auth.register", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Input: "AuthRegisterRequest", Result: "AuthLoginResult"}),
	EndpointAuthLogout:                  epVoid(Endpoint{Op: "auth.logout", Module: "auth", Can: []Caller{CallerUser, CallerRemote}}),
	EndpointAuthPasswordChange:          epVoid(Endpoint{Op: "auth.password.change", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Input: "AuthPasswordChangeRequest"}),
	EndpointAuthTokenList:               epOut[[]UserTokenSummary](Endpoint{Op: "auth.token.list", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<UserTokenSummary>"}),
	EndpointAuthTokenCreate:             epOut[UserTokenCreateResult](Endpoint{Op: "auth.token.create", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Input: "UserTokenCreateRequest", Result: "UserTokenCreateResult"}),
	EndpointAuthTokenRevoke:             epVoid(Endpoint{Op: "auth.token.revoke", Module: "auth", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "UserTokenRevokeRequest"}),
	EndpointUserMe:                      epOut[UserSummary](Endpoint{Op: "user.me", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Result: "UserSummary"}),
	EndpointUserList:                    epOut[[]UserSummary](Endpoint{Op: "user.list", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<UserSummary>"}),
	EndpointUserCreate:                  epOut[UserSummary](Endpoint{Op: "user.create", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Input: "UserCreateRequest", Result: "UserSummary"}),
	EndpointUserUpdate:                  epOut[UserSummary](Endpoint{Op: "user.update", Module: "user", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "UserUpdateRequest", Result: "UserSummary"}),
	EndpointUserProfileUpdate:           epOut[UserSummary](Endpoint{Op: "user.profile.update", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Input: "UserProfileUpdateRequest", Result: "UserSummary"}),
	EndpointUserInviteCreate:            epOut[UserInviteSummary](Endpoint{Op: "user.invite.create", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Input: "UserInviteCreateRequest", Result: "UserInviteSummary"}),
	EndpointUserInviteList:              epOut[[]UserInviteSummary](Endpoint{Op: "user.invite.list", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<UserInviteSummary>"}),
	EndpointUserInviteRevoke:            epVoid(Endpoint{Op: "user.invite.revoke", Module: "user", About: []string{"code"}, Can: []Caller{CallerUser, CallerRemote}, Input: "UserInviteRevokeRequest"}),
	EndpointChannelMemberAdd:            epVoid(Endpoint{Op: "channel.member.add", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelMemberRequest"}),
	EndpointChannelMemberRemove:         epVoid(Endpoint{Op: "channel.member.remove", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelMemberRequest"}),
	EndpointProjectList:                 epOut[[]Project](Endpoint{Op: "project.list", Module: "project", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Result: "Vec<Project>"}),
	EndpointProjectCreate:               epOut[Project](Endpoint{Op: "project.create", Module: "project", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "ProjectCreateInput", Result: "Project"}),
	EndpointProjectUpdate:               epOut[Project](Endpoint{Op: "project.update", Module: "project", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "ProjectUpdateInput", Result: "Project"}),
	EndpointProjectDelete:               epVoid(Endpoint{Op: "project.delete", Module: "project", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ProjectDeleteInput"}),
	EndpointNoteCommentList:             epOut[[]NoteCommentThread](Endpoint{Op: "note.comment.list", Doc: " Lists all inline CRDT-anchored text comment threads and replies on a note, oldest first.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCommentListInput", Result: "Vec<NoteCommentThread>"}),
	EndpointNoteCommentCreate:           epOut[NoteCommentThread](Endpoint{Op: "note.comment.create", Doc: " Creates an inline text comment thread anchored to a block rune span via persistent CRDT cursors.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCommentCreateInput", Result: "NoteCommentThread"}),
	EndpointNoteCommentReply:            epOut[NoteCommentThread](Endpoint{Op: "note.comment.reply", Doc: " Appends a reply to an existing inline note comment thread.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCommentReplyInput", Result: "NoteCommentThread"}),
	EndpointNoteCommentResolve:          epOut[NoteCommentThread](Endpoint{Op: "note.comment.resolve", Doc: " Marks an inline note comment thread resolved or reopens it.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCommentResolveInput", Result: "NoteCommentThread"}),
	EndpointNoteCommentDelete:           epVoid(Endpoint{Op: "note.comment.delete", Doc: " Deletes an inline note comment thread and its replies.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteCommentDeleteInput"}),
	EndpointNotePresenceList:            epOut[[]NotePresence](Endpoint{Op: "note.presence.list", Doc: " Returns all active non-expired live presence peers on a note.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NotePresenceFollowRequest", Result: "Vec<NotePresence>"}),
	EndpointComputerKillSwitch:          epOut[ComputerTakeoverStatus](Endpoint{Op: "computer.killSwitch", Doc: " Human-only desktop takeover emergency stop ('trip') and explicit recovery ('reset').", Module: "computer", Can: []Caller{CallerUser}, Input: "ComputerKillSwitchInput", Result: "ComputerTakeoverStatus"}),
	EndpointVoiceCallStart:              epOut[VoiceCallStatus](Endpoint{Op: "voice.call.start", Doc: " Starts a full-duplex MOSS-Live-1.1 voice call coupled with Vivian Browser/Computer Use delegation.", Module: "voice", Can: []Caller{CallerUser}, Input: "VoiceCallStartInput", Result: "VoiceCallStatus"}),
	EndpointVoiceCallStop:               epOut[VoiceCallStatus](Endpoint{Op: "voice.call.stop", Doc: " Terminates the active MOSS-Live-1.1 voice call and cancels any in-flight delegated action.", Module: "voice", Can: []Caller{CallerUser}, Input: "VoiceCallStopInput", Result: "VoiceCallStatus"}),
	EndpointVoiceCallMute:               epOut[VoiceCallStatus](Endpoint{Op: "voice.call.mute", Doc: " Toggles microphone mute on the active MOSS-Live-1.1 voice call.", Module: "voice", Can: []Caller{CallerUser}, Input: "VoiceCallMuteInput", Result: "VoiceCallStatus"}),
	EndpointVoiceCallSay:                epOut[VoiceCallStatus](Endpoint{Op: "voice.call.say", Doc: " Injects typed user text into the active MOSS-Live-1.1 voice call.", Module: "voice", Can: []Caller{CallerUser}, Input: "VoiceCallSayInput", Result: "VoiceCallStatus"}),
	EndpointVoiceCallState:              epOut[VoiceCallStatus](Endpoint{Op: "voice.call.state", Doc: " Returns the current MOSS-Live-1.1 voice call state snapshot.", Module: "voice", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Result: "VoiceCallStatus"}),
}

var (
	AllEndpointIds = make([]EndpointId, len(endpointDefs))
	Endpoints      = make([]Endpoint, len(endpointDefs))
	endpointIdByOp = make(map[string]EndpointId, len(endpointDefs))
)

func init() {
	for i, def := range endpointDefs {
		id := EndpointId(i)
		if def.spec.Op == "" {
			panic(fmt.Sprintf("protocol: missing Endpoint spec for EndpointId(%d)", i))
		}
		if _, dup := endpointIdByOp[def.spec.Op]; dup {
			panic(fmt.Sprintf("protocol: duplicate endpoint op %q", def.spec.Op))
		}
		AllEndpointIds[i] = id
		Endpoints[i] = def.spec
		endpointIdByOp[def.spec.Op] = id
	}
}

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

// EndpointByOp looks up an endpoint spec in Endpoints or NativeEndpoints.
func EndpointByOp(op string) (Endpoint, bool) {
	if id, ok := EndpointIdFromOp(op); ok {
		return id.Spec(), true
	}
	if id, ok := NativeEndpointIdFromOp(op); ok {
		return id.Spec(), true
	}
	return Endpoint{}, false
}

// CheckResult decodes raw JSON as this endpoint's typed result.
func (id EndpointId) CheckResult(raw json.RawMessage) error {
	op := id.Op()
	if fn := lookupResultChecker(id); fn != nil {
		return fn(op, raw)
	}
	if id >= 0 && int(id) < len(endpointDefs) && endpointDefs[id].check != nil {
		return endpointDefs[id].check(op, raw)
	}
	return &RelayDecodeError{Kind: RelayDecodeErrorUnknownOp, What: op}
}
