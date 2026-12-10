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
)

var AllEndpointIds = []EndpointId{
	EndpointAgentList,
	EndpointAgentValidate,
	EndpointAgentCreate,
	EndpointAgentUpdate,
	EndpointAgentRegister,
	EndpointAgentDelete,
	EndpointAgentPreviewDelete,
	EndpointAgentTemplateList,
	EndpointAgentTemplateInstall,
	EndpointAgentTemplateUpdate,
	EndpointAgentTemplateAdd,
	EndpointAgentTemplateDelete,
	EndpointSkillList,
	EndpointSkillCreate,
	EndpointSkillUpdate,
	EndpointSkillDelete,
	EndpointRuntimeList,
	EndpointRuntimeRefresh,
	EndpointRuntimeSettingUpdate,
	EndpointRuntimeMcpList,
	EndpointRuntimeMcpInstall,
	EndpointRuntimeMcpUninstall,
	EndpointRuntimeMcpServerList,
	EndpointRuntimeMcpServerSave,
	EndpointRuntimeMcpServerToggle,
	EndpointRuntimeMcpServerRemove,
	EndpointMemoryList,
	EndpointMemoryRecall,
	EndpointMemoryCreate,
	EndpointMemorySearch,
	EndpointMemoryDelete,
	EndpointMemoryPreviewDelete,
	EndpointRepoPrSubmit,
	EndpointGithubGet,
	EndpointGithubRefresh,
	EndpointRepoList,
	EndpointRepoValidate,
	EndpointRepoCreate,
	EndpointRepoMount,
	EndpointRepoUnmount,
	EndpointRepoLanguageList,
	EndpointRepoTemplateList,
	EndpointRepoActivityGet,
	EndpointSessionStop,
	EndpointSessionList,
	EndpointSessionGet,
	EndpointSessionEventList,
	EndpointSessionOpenWorkspace,
	EndpointSessionCloseWorkspace,
	EndpointSessionSend,
	EndpointSessionRespondPermission,
	EndpointSessionRespondInteraction,
	EndpointSessionSetConfig,
	EndpointSessionChildTranscript,
	EndpointSessionCompact,
	EndpointSessionRunCode,
	EndpointSessionEvalCreate,
	EndpointSessionApprovalList,
	EndpointSessionApprovalResolve,
	EndpointIssueConversationGet,
	EndpointIssueGithubList,
	EndpointIssueCommentList,
	EndpointIssueCommentCreate,
	EndpointIssueCommentDelete,
	EndpointIssueDiffGet,
	EndpointIssueHistoryList,
	EndpointIssueList,
	EndpointIssueReview,
	EndpointIssueSplit,
	EndpointIssueGet,
	EndpointIssueRunList,
	EndpointIssueTimelineGet,
	EndpointIssueCreate,
	EndpointIssueUpdate,
	EndpointIssueEvidenceAttach,
	EndpointIssueDelete,
	EndpointIssuePreviewDelete,
	EndpointIssueStatusUpdate,
	EndpointIssueStatusPreviewUpdate,
	EndpointIssueRefine,
	EndpointIssueRetroGet,
	EndpointIssueDigestGet,
	EndpointIssueTriageList,
	EndpointIssueTriageSuggest,
	EndpointIssueTriageConfirm,
	EndpointIssueTriageDismiss,
	EndpointCronCreate,
	EndpointCronList,
	EndpointCronUpdate,
	EndpointCronDelete,
	EndpointCronPreviewDelete,
	EndpointChannelMessageSend,
	EndpointChannelCreate,
	EndpointChannelUpdate,
	EndpointChannelMessageList,
	EndpointChannelMarkRead,
	EndpointChannelMessageUpdate,
	EndpointChannelMessageDelete,
	EndpointChannelMessagePreviewDelete,
	EndpointChannelMessageSearch,
	EndpointChannelReactionSet,
	EndpointChannelPinSet,
	EndpointChannelPinList,
	EndpointChannelThreadCreate,
	EndpointChannelArchiveSet,
	EndpointChannelDelete,
	EndpointChannelPreviewDelete,
	EndpointChannelDirectCreate,
	EndpointChannelNotifySet,
	EndpointChannelMarkUnread,
	EndpointChannelList,
	EndpointChannelUnreadList,
	EndpointConnectorLogin,
	EndpointConnectorVerify,
	EndpointConnectorLogout,
	EndpointConnectorChannelSet,
	EndpointConnectorOutboxClear,
	EndpointMediaDialogueCreate,
	EndpointMediaVoiceDesignCreate,
	EndpointMediaCloneCreate,
	EndpointMediaTranscriptionCreate,
	EndpointMediaAudioResume,
	EndpointMediaAudioPreviewCleanup,
	EndpointMediaAudioCleanup,
	EndpointMediaInputCreate,
	EndpointMediaInputAdopt,
	EndpointMediaInputList,
	EndpointMediaInputDelete,
	EndpointMediaInputPreviewDelete,
	EndpointMediaImageCreate,
	EndpointMediaUnderstandingCreate,
	EndpointMediaUnderstandingAuthorize,
	EndpointMediaUnderstandingStart,
	EndpointMediaSpeechCreate,
	EndpointMediaSpeechResume,
	EndpointMediaUnderstandingCleanup,
	EndpointMediaJobGet,
	EndpointMediaJobCancel,
	EndpointMediaJobPreviewRelease,
	EndpointMediaJobRelease,
	EndpointMediaJobDownload,
	EndpointMediaJobList,
	EndpointLibraryItemList,
	EndpointLibraryItemAdd,
	EndpointLibraryItemDelete,
	EndpointLibraryItemPreviewDelete,
	EndpointVoiceMossVerify,
	EndpointNoteList,
	EndpointNoteGet,
	EndpointNoteContentGet,
	EndpointNoteCreate,
	EndpointNoteVersionCreate,
	EndpointNoteUpdate,
	EndpointNoteDelete,
	EndpointNotePreviewDelete,
	EndpointNoteTreeMove,
	EndpointNoteLinkList,
	EndpointEntityLinkList,
	EndpointEntityLinkUpsert,
	EndpointEntityLinkDelete,
	EndpointNoteDocView,
	EndpointNoteDocAppendBlock,
	EndpointNoteDocApplyOps,
	EndpointNoteCanvasAllocateFrame,
	EndpointNoteCanvasDrawFlowchart,
	EndpointNoteCanvasAddSticky,
	EndpointNoteCanvasPinImage,
	EndpointNoteCanvasApplyTemplate,
	EndpointNoteCanvasMeetingWrapUp,
	EndpointNoteCanvasPatch,
	EndpointNoteBaseView,
	EndpointNoteBaseUpsertRow,
	EndpointNoteBaseCreate,
	EndpointNoteBaseColumnMutate,
	EndpointNoteBaseViewMutate,
	EndpointNoteBaseRowMutate,
	EndpointNoteBaseRunAgentColumn,
	EndpointNoteAnnotationUpsert,
	EndpointNoteAnnotationDelete,
	EndpointNoteBaseSyncReview,
	EndpointNoteTypeList,
	EndpointNoteTypeRead,
	EndpointNoteFileList,
	EndpointNoteFileGet,
	EndpointNoteFileWrite,
	EndpointNoteFileDelete,
	EndpointNoteSuggestionList,
	EndpointNoteSuggestionCreate,
	EndpointNoteSuggestionAccept,
	EndpointNoteSuggestionReject,
	EndpointNotePresenceUpdate,
	EndpointNoteHistoryList,
	EndpointNoteHistoryPreview,
	EndpointNoteHistoryRestore,
	EndpointNoteHistoryFork,
	EndpointNoteHistoryUndoOrigin,
	EndpointNoteHistoryCompact,
	EndpointNoteCollabExport,
	EndpointNoteCollabImport,
	EndpointNoteCoverSet,
	EndpointNoteAssetImport,
	EndpointNoteExportHtml,
	EndpointNoteEmbedUnfurl,
	EndpointProviderGet,
	EndpointProviderUpdate,
	EndpointProviderVerify,
	EndpointProviderVoiceList,
	EndpointSettingGet,
	EndpointSettingValidate,
	EndpointSettingUpdate,
	EndpointAttachmentCreate,
	EndpointAttachmentImportPath,
	EndpointServerHealthGet,
	EndpointDebugSnapshot,
	EndpointDebugTimelineList,
	EndpointDebugTimelineClear,
	EndpointDebugTrajectoryList,
	EndpointDebugTrajectoryGet,
	EndpointDebugTrajectoryExport,
	EndpointDebugOverrideSet,
	EndpointDebugBundleExport,
	EndpointRemoteStatus,
	EndpointRemoteEnable,
	EndpointRemoteDisable,
	EndpointRemotePairCreate,
	EndpointRemotePairExchange,
	EndpointRemoteDeviceRevoke,
	EndpointRemoteDeviceRotate,
	EndpointRemoteMediaSign,
	EndpointRemoteWhoami,
	EndpointMachineList,
	EndpointGameShopList,
	EndpointGameShopBuy,
	EndpointAuthStatus,
	EndpointAuthBootstrap,
	EndpointAuthLogin,
	EndpointAuthRegister,
	EndpointAuthLogout,
	EndpointAuthPasswordChange,
	EndpointAuthTokenList,
	EndpointAuthTokenCreate,
	EndpointAuthTokenRevoke,
	EndpointUserMe,
	EndpointUserList,
	EndpointUserCreate,
	EndpointUserUpdate,
	EndpointUserProfileUpdate,
	EndpointUserInviteCreate,
	EndpointUserInviteList,
	EndpointUserInviteRevoke,
	EndpointChannelMemberAdd,
	EndpointChannelMemberRemove,
	EndpointProjectList,
	EndpointProjectCreate,
	EndpointProjectUpdate,
	EndpointProjectDelete,
}

var Endpoints = []Endpoint{
	{Op: "agent.list", Module: "agent", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<Agent>"},
	{Op: "agent.validate", Doc: " The issues of each profile as it would be dispatched now; a draft not saved yet too.", Module: "agent", Can: []Caller{CallerUser, CallerRemote}, Input: "AgentValidateRequest", Result: "Vec<AgentValidation>"},
	{Op: "agent.create", Doc: " Create allocates an identity; callers with an existing identity use save.", Module: "agent", Can: []Caller{CallerUser}, Input: "Agent", Result: "Agent"},
	{Op: "agent.update", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "Agent", Result: "Agent"},
	{Op: "agent.register", Doc: " Idempotently register or update an external coding agent teammate with a W-XX code.", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "AgentRegisterInput", Result: "Agent"},
	{Op: "agent.delete", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, DryRun: "agent.previewDelete", Input: "AgentDeleteInput"},
	{Op: "agent.previewDelete", Doc: " What delete would do, refused as it would be; nothing changes.", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "AgentDeleteInput", Result: "Preview"},
	{Op: "agent.template.list", Doc: " The templates a profile can be installed from: the built-in ones, then those added on this machine.", Module: "agent", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<AgentTemplate>"},
	{Op: "agent.template.install", Doc: " A new profile from a template; installing one again makes another.", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "AgentTemplateInstallInput", Result: "Agent"},
	{Op: "agent.template.update", Doc: " A profile made again from its template's version now.", Module: "agent", About: []string{"agent"}, Can: []Caller{CallerUser}, Input: "AgentTemplateUpdateInput", Result: "Agent"},
	{Op: "agent.template.add", Doc: " A template folder on this machine copied in beside the built-in ones; nothing is installed.", Module: "agent", About: []string{"path"}, Can: []Caller{CallerUser}, Input: "AgentTemplateAddInput", Result: "AgentTemplate"},
	{Op: "agent.template.delete", Doc: " An added template gone; the profiles installed from it stay.", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "AgentDeleteInput"},
	{Op: "skill.list", Module: "agent", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<Skill>"},
	{Op: "skill.create", Doc: " Create allocates an identity; callers with an existing identity use save.", Module: "agent", Can: []Caller{CallerUser}, Input: "Skill", Result: "Skill"},
	{Op: "skill.update", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "Skill", Result: "Skill"},
	{Op: "skill.delete", Module: "agent", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "SkillDeleteInput"},
	{Op: "runtime.list", Module: "runtime", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<RuntimeInfo>"},
	{Op: "runtime.refresh", Module: "runtime", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "RuntimeRefreshInput", Result: "RuntimeInfo"},
	{Op: "runtime.setting.update", Module: "runtime", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "RuntimeSettingUpdateInput", Result: "RuntimeInfo"},
	{Op: "runtime.mcp.list", Module: "runtime", Can: []Caller{CallerUser, CallerRemote}, Input: "McpListInput", Result: "McpListResult"},
	{Op: "runtime.mcp.install", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser}, Input: "McpInstallInput", Result: "McpHostInfo"},
	{Op: "runtime.mcp.uninstall", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser}, Input: "McpUninstallInput", Result: "McpHostInfo"},
	{Op: "runtime.mcpServer.list", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser, CallerRemote}, Input: "McpServerListInput", Result: "McpServerListResult"},
	{Op: "runtime.mcpServer.save", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser}, Input: "McpServerSaveInput", Result: "McpServerListResult"},
	{Op: "runtime.mcpServer.toggle", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser}, Input: "McpServerToggleInput", Result: "McpServerListResult"},
	{Op: "runtime.mcpServer.remove", Module: "runtime", About: []string{"host"}, Can: []Caller{CallerUser}, Input: "McpServerRemoveInput", Result: "McpServerListResult"},
	{Op: "memory.list", Doc: " An agent's memories from the database and its configured sources.", Module: "memory", About: []string{"agent"}, Can: []Caller{CallerUser, CallerRemote}, Input: "MemoryListInput", Result: "MemoryList"},
	{Op: "memory.recall", Doc: " What the agent would recall for this repo and input.", Module: "memory", About: []string{"agent"}, Can: []Caller{CallerUser, CallerRemote}, Input: "MemoryRecallInput", Result: "RecallPreview"},
	{Op: "memory.create", Module: "memory", About: []string{"agent"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "MemoryCreateInput", Result: "Memory"},
	{Op: "memory.search", Doc: " Memories whose words match, from every source the agent has; none named is every profile's.", Module: "memory", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "MemorySearchInput", Result: "MemorySearch"},
	{Op: "memory.delete", Module: "memory", About: []string{"agent", "memory"}, Can: []Caller{CallerUser, CallerRemote}, DryRun: "memory.previewDelete", Input: "MemoryDeleteInput"},
	{Op: "memory.previewDelete", Doc: " What delete would do, refused as it would be; nothing changes.", Module: "memory", About: []string{"agent", "memory"}, Can: []Caller{CallerUser, CallerRemote}, Input: "MemoryDeleteInput", Result: "Preview"},
	{Op: "repo.pr.submit", Module: "repo", Can: []Caller{CallerUser}, Input: "SubmitBranch", Result: "BranchPublication"},
	{Op: "github.get", Module: "repo", Can: []Caller{CallerUser, CallerRemote}, Result: "GitHubStatus"},
	{Op: "github.refresh", Module: "repo", Can: []Caller{CallerUser, CallerRemote}, Result: "GitHubStatus"},
	{Op: "repo.list", Module: "repo", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Result: "Vec<RepoSummary>"},
	{Op: "repo.validate", Doc: " The first thing Create would refuse in this repo, without making it.", Module: "repo", Can: []Caller{CallerUser, CallerRemote}, Input: "NewRepo", Result: "Validation"},
	{Op: "repo.create", Module: "repo", Can: []Caller{CallerUser, CallerRemote}, Input: "NewRepo", Result: "RepoSummary"},
	{Op: "repo.mount", Module: "repo", Can: []Caller{CallerUser}, Input: "MountRepo", Result: "RepoSummary"},
	{Op: "repo.unmount", Module: "repo", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "RepoUnmountInput"},
	{Op: "repo.language.list", Module: "repo", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "RepoLanguageListInput", Result: "RepoLanguages"},
	{Op: "repo.template.list", Module: "repo", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "RepoTemplateListInput", Result: "RepoTemplates"},
	{Op: "repo.activity.get", Module: "repo", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "RepoActivityGetInput", Result: "RepoActivity"},
	{Op: "session.stop", Doc: " Stops a session's turn; it stays, and a comment starts the next.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "SessionStopInput"},
	{Op: "session.list", Module: "session", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "SessionListInput", Result: "Vec<Session>"},
	{Op: "session.get", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionGetInput", Result: "Session"},
	{Op: "session.event.list", Doc: " Its log, oldest first. `run` narrows to one run; cursor fields page history.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionEventListInput", Result: "SessionEventPage"},
	{Op: "session.openWorkspace", Module: "session", Can: []Caller{CallerUser, CallerRemote}, Input: "SessionOpenWorkspaceInput", Result: "SessionWorkspace"},
	{Op: "session.closeWorkspace", Doc: " Closes a direct workspace chat session, aborting any running turn without touching the project directory.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionCloseWorkspaceInput"},
	{Op: "session.send", Doc: " Starts a turn when idle; steers the current turn when working.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionSendInput", Result: "Session"},
	{Op: "session.respondPermission", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionRespondPermissionInput"},
	{Op: "session.respondInteraction", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionRespondInteractionInput"},
	{Op: "session.setConfig", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionSetConfigInput", Result: "SessionWorkspace"},
	{Op: "session.childTranscript", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionChildTranscriptInput", Result: "SessionChildTranscript"},
	{Op: "session.compact", Doc: " Manually triggers context compaction for a durable or runtime session.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionCompactInput", Result: "SessionCompactResult"},
	{Op: "session.runCode", Doc: " Executes a durable CodeMode JavaScript script in the session's tool context.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "SessionRunCodeInput", Result: "SessionRunCodeResult"},
	{Op: "session.eval.create", Doc: " Saves the turn begun at a step of a session's log as an eval case with expected behavior.", Module: "session", Can: []Caller{CallerUser, CallerRemote}, Input: "SessionEvalRequest", Result: "SessionEval"},
	{Op: "session.approval.list", Doc: " Lists pending durable tool approvals for a session.", Module: "session", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "SessionApprovalListInput", Result: "Vec<SessionApproval>"},
	{Op: "session.approval.resolve", Doc: " Approves or rejects a pending durable tool approval for a session.", Module: "session", About: []string{"id", "taskId", "toolCallId"}, Can: []Caller{CallerUser}, Input: "SessionApprovalResolveInput"},
	{Op: "issue.conversation.get", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "IssueConversationGetInput", Result: "Option<String>"},
	{Op: "issue.github.list", Doc: " The GitHub pull requests and issues an issue delivered or mentions, as cards; fields GitHub could not answer stay empty.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "IssueGithubListInput", Result: "Vec<GitHubRef>"},
	{Op: "issue.comment.list", Doc: " Lists standalone comments attached directly to an issue, oldest first.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "IssueCommentListInput", Result: "Vec<IssueComment>"},
	{Op: "issue.comment.create", Doc: " To the issue's newest session, as the user: a comment is on the issue, not on one step. A closed issue is refused: reopen it.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueCommentCreateInput", Result: "Applied"},
	{Op: "issue.comment.delete", Doc: " Deletes a standalone comment belonging to an issue.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueCommentDeleteInput"},
	{Op: "issue.diff.get", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueDiffGetInput", Result: "Changes"},
	{Op: "issue.history.list", Doc: " One joined read of issues and their real sessions, including explicit missing records.", Module: "issue", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<IssueHistory>"},
	{Op: "issue.list", Doc: " The open issues by default, the newest first; the filter narrows them.", Module: "issue", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueFilter", Result: "Vec<Issue>"},
	{Op: "issue.review", Doc: " A verdict on what was handed back; a pass only makes it ready, completing it is issue.status.update to done.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueReviewInput", Result: "Issue"},
	{Op: "issue.split", Doc: " The issue becomes a parent issue and the split's issues its children, started at once.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerSession}, Input: "IssueSplitInput", Result: "String"},
	{Op: "issue.get", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueGetInput", Result: "Issue"},
	{Op: "issue.run.list", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "IssueRunListInput", Result: "Vec<Run>"},
	{Op: "issue.timeline.get", Doc: " The issue's milestones, newest first, and what all its runs cost.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "IssueTimelineGetInput", Result: "IssueTimeline"},
	{Op: "issue.create", Module: "issue", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueRequest", Result: "AppliedIssue"},
	{Op: "issue.update", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueUpdateInput", Result: "AppliedIssue"},
	{Op: "issue.evidence.attach", Doc: " An image on the before or after side of a compare pair in one acceptance table row; returns the row's pairs.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "IssueEvidenceInput", Result: "Vec<ComparePair>"},
	{Op: "issue.delete", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, DryRun: "issue.previewDelete", Input: "IssueDeleteInput"},
	{Op: "issue.previewDelete", Doc: " What issue.delete would do, refused as it would be; nothing changes.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "IssueDeleteInput", Result: "Preview"},
	{Op: "issue.status.update", Doc: " Moving an issue is what it does, by where it stands: todo sends it out (or waits for room), or back from review is another round (the words are the findings.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, DryRun: "issue.status.previewUpdate", Input: "IssueStatusUpdateInput", Result: "AppliedIssue"},
	{Op: "issue.status.previewUpdate", Doc: " What issue.status.update would do with the same body, refused as it would be; nothing changes.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueStatusUpdateInput", Result: "Preview"},
	{Op: "issue.refine", Doc: " A session reads the code and writes the backlog issue to the issue's format (title, description, acceptance standards), then leaves.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueRefineInput", Result: "Issue"},
	{Op: "issue.retro.get", Doc: " Deterministic issue cycle-time and retro analytics for a time window.", Module: "issue", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueRetroGetInput", Result: "IssueRetroReport"},
	{Op: "issue.digest.get", Doc: " Three-part morning digest combining overnight progress, repo health, and confirmable backlog triage.", Module: "issue", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "IssueDigestGetInput", Result: "MorningDigest"},
	{Op: "issue.triage.list", Doc: " Pending backlog triage suggestions awaiting explicit user confirmation.", Module: "issue", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Result: "Vec<BacklogTriageSuggestion>"},
	{Op: "issue.triage.suggest", Doc: " Proposes a non-destructive triage suggestion for a backlog issue without overwriting its fields.", Module: "issue", About: []string{"issueId"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "BacklogTriageSuggestInput", Result: "BacklogTriageSuggestion"},
	{Op: "issue.triage.confirm", Doc: " Applies a pending backlog triage suggestion after explicit user click/confirmation.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "BacklogTriageConfirmInput", Result: "AppliedIssue"},
	{Op: "issue.triage.dismiss", Doc: " Dismisses a pending backlog triage suggestion without modifying the issue.", Module: "issue", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "BacklogTriageDismissInput"},
	{Op: "cron.create", Module: "cron", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "CronRequest", Result: "Cron"},
	{Op: "cron.list", Module: "cron", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Result: "Vec<Cron>"},
	{Op: "cron.update", Doc: " Only what the body gives changes.", Module: "cron", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "CronUpdateInput"},
	{Op: "cron.delete", Module: "cron", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, DryRun: "cron.previewDelete", Input: "CronDeleteInput"},
	{Op: "cron.previewDelete", Doc: " What delete would do, refused as it would be; nothing changes.", Module: "cron", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "CronDeleteInput", Result: "Preview"},
	{Op: "channel.message.send", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerSession}, Input: "SayRequest"},
	{Op: "channel.create", Module: "channel", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "ChannelRequest", Result: "String"},
	{Op: "channel.update", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "ChannelUpdateInput"},
	{Op: "channel.message.list", Doc: " What deleteTask would do, refused as it would be; nothing changes.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "ChannelMessageListInput", Result: "Vec<ChatMessage>"},
	{Op: "channel.markRead", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelMarkReadInput"},
	{Op: "channel.message.update", Doc: " The user's own words, changed; nobody is told again.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "MessageEdit", Result: "ChatMessage"},
	{Op: "channel.message.delete", Doc: " Any message: its words go, its number stays, and what it still had to hand is dropped.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, DryRun: "channel.message.previewDelete", Input: "ChannelMessageDeleteInput"},
	{Op: "channel.message.previewDelete", Doc: " What channel.message.delete would do, refused as it would be; nothing changes.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelMessageDeleteInput", Result: "Preview"},
	{Op: "channel.message.search", Module: "channel", Can: []Caller{CallerUser, CallerRemote}, Input: "MessageSearch", Result: "Vec<MessageHit>"},
	{Op: "channel.reaction.set", Doc: " The user's reaction on or off; as it already is, nothing changes.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ReactionSet", Result: "ChatMessage"},
	{Op: "channel.pin.set", Doc: " The message pinned or not; as it already is, nothing changes.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelPinSetInput", Result: "ChatMessage"},
	{Op: "channel.pin.list", Doc: " A channel's pinned messages, newest pinned first.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelPinListInput", Result: "Vec<ChatMessage>"},
	{Op: "channel.thread.create", Doc: " The thread under a message, made if it has none: its id. requestKey: as IssueRequest's.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelThreadCreateInput", Result: "String"},
	{Op: "channel.archive.set", Doc: " Out of the sidebar and the thread lists (on), or back. its messages and address stay.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "OnSet"},
	{Op: "channel.delete", Doc: " A channel nothing points at any more, with its threads and messages.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, DryRun: "channel.previewDelete", Input: "ChannelPinListInput"},
	{Op: "channel.previewDelete", Doc: " What channel.delete would do, refused as it would be; nothing changes.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelPinListInput", Result: "Preview"},
	{Op: "channel.direct.create", Doc: " The user's direct channel with a helper profile (or another participant), made if there is none: its id.", Module: "channel", About: []string{"agent"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelDirectCreateInput", Result: "String"},
	{Op: "channel.notify.set", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NotifyRequest"},
	{Op: "channel.markUnread", Doc: " The user's read moved back to just before this message.", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelMarkUnreadInput"},
	{Op: "channel.list", Doc: " Every channel and direct channel, the default first.", Module: "channel", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Result: "Vec<Channel>"},
	{Op: "channel.unread.list", Doc: " The places the caller has not read all of, the newest first.", Module: "channel", Can: []Caller{CallerUser, CallerRemote, CallerSession}, Result: "Vec<ChannelUnread>"},
	{Op: "connector.login", Module: "connector", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "ConnectorLoginInput", Result: "ConnectorStatus"},
	{Op: "connector.verify", Module: "connector", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "ConnectorVerifyInput", Result: "ConnectorStatus"},
	{Op: "connector.logout", Module: "connector", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "ConnectorLogoutInput", Result: "ConnectorStatus"},
	{Op: "connector.channel.set", Module: "connector", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "ConnectorChannelSetInput", Result: "ConnectorStatus"},
	{Op: "connector.outbox.clear", Module: "connector", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "ConnectorOutboxClearInput", Result: "ConnectorOutboxClearResult"},
	{Op: "media.dialogue.create", Module: "media", Can: []Caller{CallerUser, CallerOrchestrator}, Input: "MediaSpeakersRequest", Result: "MediaAudioJob"},
	{Op: "media.voiceDesign.create", Module: "media", Can: []Caller{CallerUser, CallerOrchestrator}, Input: "MediaVoiceDesignRequest", Result: "MediaAudioJob"},
	{Op: "media.clone.create", Module: "media", Can: []Caller{CallerUser}, Input: "MediaCloneRequest", Result: "MediaAudioJob"},
	{Op: "media.transcription.create", Module: "media", Can: []Caller{CallerUser}, Input: "MediaTranscriptionRequest", Result: "MediaAudioJob"},
	{Op: "media.audio.resume", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "MediaAudioJob"},
	{Op: "media.audio.previewCleanup", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "Preview"},
	{Op: "media.audio.cleanup", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, DryRun: "media.audio.previewCleanup", Input: "MediaJobRequest", Result: "MediaAudioJob"},
	{Op: "media.input.create", Module: "media", Can: []Caller{CallerUser}, Input: "MediaInputRequest", Result: "MediaInput"},
	{Op: "media.input.adopt", Doc: " A kept attachment (a library item) taken as an input, checked as an upload is.", Module: "media", Can: []Caller{CallerUser}, Input: "MediaInputAdoptInput", Result: "MediaInput"},
	{Op: "media.input.list", Module: "media", Can: []Caller{CallerUser}, Result: "Vec<MediaInput>"},
	{Op: "media.input.delete", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, DryRun: "media.input.previewDelete", Input: "MediaJobRequest"},
	{Op: "media.input.previewDelete", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "Preview"},
	{Op: "media.image.create", Module: "media", Can: []Caller{CallerUser, CallerOrchestrator, CallerSession}, Input: "MediaImageRequest", Result: "MediaImageJob"},
	{Op: "media.understanding.create", Module: "media", Can: []Caller{CallerUser}, Input: "MediaUnderstandingRequest", Result: "MediaUnderstandingJob"},
	{Op: "media.understanding.authorize", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaUnderstandingAuthorizationRequest", Result: "MediaUnderstandingJob"},
	{Op: "media.understanding.start", Module: "media", About: []string{"id"}, Can: []Caller{CallerOrchestrator}, Input: "MediaJobRequest", Result: "MediaUnderstandingJob"},
	{Op: "media.speech.create", Module: "media", Can: []Caller{CallerUser, CallerOrchestrator}, Input: "MediaSpeechRequest", Result: "MediaSpeechJob"},
	{Op: "media.speech.resume", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "MediaSpeechJob"},
	{Op: "media.understanding.cleanup", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "MediaUnderstandingJob"},
	{Op: "media.job.get", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser, CallerOrchestrator, CallerSession}, Input: "MediaJobRequest", Result: "MediaJob"},
	{Op: "media.job.cancel", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser, CallerOrchestrator, CallerSession}, Input: "MediaJobRequest", Result: "MediaJob"},
	{Op: "media.job.previewRelease", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "MediaJobRequest", Result: "Preview"},
	{Op: "media.job.release", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser}, DryRun: "media.job.previewRelease", Input: "MediaJobRequest", Result: "MediaJob"},
	{Op: "media.job.download", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser, CallerOrchestrator, CallerSession}, Input: "MediaJobRequest", Result: "MediaJob"},
	{Op: "media.job.list", Module: "media", Can: []Caller{CallerUser, CallerOrchestrator, CallerSession}, Result: "Vec<MediaJob>"},
	{Op: "library.item.list", Doc: " Newest first.", Module: "media", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "LibraryListRequest", Result: "LibraryItems"},
	{Op: "library.item.add", Module: "media", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "LibraryAddRequest", Result: "LibraryItem"},
	{Op: "library.item.delete", Doc: " Only the item goes: a message that has the file still opens it.", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, DryRun: "library.item.previewDelete", Input: "LibraryItemDeleteInput"},
	{Op: "library.item.previewDelete", Module: "media", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "LibraryItemDeleteInput", Result: "Preview"},
	{Op: "voice.moss.verify", Doc: " Whether MOSS Live takes the key: a session is attached and closed again, nothing is said.", Module: "voice", Can: []Caller{CallerUser}, Result: "Validation"},
	{Op: "note.list", Doc: " Notes filtered by channel, issue, noteType, or parentId, newest first.", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteListRequest", Result: "Vec<Note>"},
	{Op: "note.get", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteGetInput", Result: "Note"},
	{Op: "note.content.get", Doc: " Reads the note's primary entry file content (optionally at a historical immutable snapshot version).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteReadRequest", Result: "NoteContent"},
	{Op: "note.create", Doc: " Creates a new directory-backed note seeded with starter files for its `noteType`.", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteRequest", Result: "Note"},
	{Op: "note.version.create", Doc: " Cuts a new immutable directory snapshot version over the latest state.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteVersionRequest", Result: "Note"},
	{Op: "note.update", Doc: " Updates a note's title, parent, sort order, or linked issue.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteUpdateRequest", Result: "Note"},
	{Op: "note.delete", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, DryRun: "note.previewDelete", Input: "NoteDeleteInput"},
	{Op: "note.previewDelete", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteDeleteInput", Result: "Preview"},
	{Op: "note.tree.move", Doc: " Moves a note within the page tree hierarchy (enforcing cycle protection).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteTreeMoveRequest", Result: "Note"},
	{Op: "note.link.list", Doc: " Lists outgoing `[[note:...]]`/`[[issue:...]]` links and backlinks for an entity.", Module: "note", About: []string{"entityId"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "EntityLinkListRequest", Result: "EntityLinkListResult"},
	{Op: "entity.link.list", Doc: " Lists outgoing and incoming canonical `entity_link` edges for any entity.", Module: "note", About: []string{"entityId"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "EntityLinkListRequest", Result: "EntityLinkListResult"},
	{Op: "entity.link.upsert", Doc: " Explicitly creates or updates a canonical cross-system link edge.", Module: "note", About: []string{"source", "target"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "EntityLinkUpsertRequest", Result: "EntityLink"},
	{Op: "entity.link.delete", Doc: " Deletes a cross-system link edge (normalizing symmetric kinds automatically).", Module: "note", About: []string{"source", "target"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "EntityLinkDeleteRequest"},
	{Op: "note.doc.view", Doc: " Projects a `doc` note's blocks, slide count, word count, and extracted links.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteDocViewRequest", Result: "DocView"},
	{Op: "note.doc.appendBlock", Doc: " Appends a DocBlock to a `doc` note cleanly via Loro CRDT.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteDocAppendBlockRequest", Result: "DocView"},
	{Op: "note.doc.applyOps", Doc: " Applies incremental `DocMutationOp`s to a `doc` note cleanly via Loro CRDT.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteDocApplyOpsRequest", Result: "DocView"},
	{Op: "note.canvas.allocateFrame", Doc: " Allocates a non-overlapping Frame (`container`) region on a `canvas` whiteboard and broadcasts live agent presence.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCanvasAllocateFrameRequest", Result: "NoteCanvasFrameResult"},
	{Op: "note.canvas.drawFlowchart", Doc: " Draws an auto-laid-out flowchart (nodes + labeled arrows) inside a target Frame in one atomic CRDT commit.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCanvasDrawFlowchartRequest", Result: "NoteCanvasMutationResult"},
	{Op: "note.canvas.addSticky", Doc: " Posts a categorized sticky note (`topic`, `decision`, `risk`, `todo`) into a Frame or next to a target element.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCanvasAddStickyRequest", Result: "NoteCanvasMutationResult"},
	{Op: "note.canvas.pinImage", Doc: " Pins a generated or local image card into a Frame or next to a target element on a `canvas` whiteboard.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCanvasPinImageRequest", Result: "NoteCanvasMutationResult"},
	{Op: "note.canvas.applyTemplate", Doc: " Applies a curated 4-zone meeting template (`apply`) or reorganizes existing board elements into it (`organize`).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCanvasApplyTemplateRequest", Result: "NoteCanvasApplyTemplateResult"},
	{Op: "note.canvas.meetingWrapUp", Doc: " Archives a collaborative whiteboard into a structured meeting minutes Doc and optionally batch-creates Issues from `todo` stickies.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCanvasMeetingWrapUpRequest", Result: "NoteCanvasMeetingWrapUpResult"},
	{Op: "note.canvas.patch", Doc: " Applies element-level Loro CRDT patches (upsert/delete elements or update meta) to a `canvas` whiteboard without clobbering concurrent peers.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCanvasPatchRequest", Result: "NoteCanvasMutationResult"},
	{Op: "note.base.view", Doc: " Projects a filtered, sorted, grouped, and summarized Multi-Dimensional Base sheet.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "BaseViewRequest", Result: "BaseViewSnapshot"},
	{Op: "note.base.upsertRow", Doc: " Inserts or updates a row in a `base` note sheet.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "BaseUpsertRowRequest", Result: "BaseViewSnapshot"},
	{Op: "note.base.create", Doc: " Creates a Base note with template, decoration, sheets, and backing row pages.", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "BaseCreateRequest", Result: "BaseCreateResult"},
	{Op: "note.base.mutateColumn", Doc: " Mutates Base sheet columns and schema constraints atomically.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "BaseColumnMutateRequest", Result: "BaseViewSnapshot"},
	{Op: "note.base.mutateView", Doc: " Mutates Base sheet views, filters, sorts, gallery config, or decoration.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "BaseViewMutateRequest", Result: "BaseViewSnapshot"},
	{Op: "note.base.mutateRow", Doc: " Mutates Base rows (upsert, delete, reorder) with schema validation and Row=Page lifecycle.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "BaseRowMutateRequest", Result: "BaseViewSnapshot"},
	{Op: "note.base.runAgentColumn", Doc: " Runs an Agent Action column across selected or pending rows of a `base` note sheet.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "BaseRunAgentColumnRequest", Result: "BaseRunAgentColumnResult"},
	{Op: "note.annotation.upsert", Doc: " Upserts a non-destructive `MediaAnnotation` on a `doc` media/compare block or `media` note and optionally syncs its linked `base` row.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteAnnotationUpsertRequest", Result: "NoteAnnotationMutationResult"},
	{Op: "note.annotation.delete", Doc: " Deletes a non-destructive `MediaAnnotation` from a `doc` media/compare block or `media` note.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteAnnotationDeleteRequest", Result: "NoteAnnotationMutationResult"},
	{Op: "note.base.syncReview", Doc: " Bidirectionally syncs `MediaAnnotation` pins in a `doc` note with an embedded `base` review checklist (creating one when absent).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteReviewSyncRequest", Result: "NoteReviewSyncResult"},
	{Op: "note.type.list", Doc: " All 4 consolidated note primitives (`doc`, `base`, `canvas`, `media`).", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Result: "Vec<NoteTypeInfo>"},
	{Op: "note.type.read", Doc: " A note primitive's SKILL.md guide or one of its named reference chapters.", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteTypeReadRequest", Result: "NoteTypeGuide"},
	{Op: "note.file.list", Doc: " Lists files (`manifest.json`, `structure/*`, `asset/*`) inside a note directory.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteFileListRequest", Result: "NoteFileListResult"},
	{Op: "note.file.get", Doc: " Reads one file by relative path inside a note directory (or historical version snapshot).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteFileGetRequest", Result: "NoteFileContent"},
	{Op: "note.file.write", Doc: " Atomically writes one or more files into `structure/` or `asset/` with origin attribution and collab sync.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteFileWriteRequest", Result: "NoteFileWriteResult"},
	{Op: "note.file.delete", Doc: " Deletes a relative path under `structure/` or `asset/` with origin attribution and collab sync.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteFileDeleteRequest", Result: "NoteFileDeleteResult"},
	{Op: "note.suggestion.list", Doc: " The open and resolved suggestions on a note, oldest first.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteSuggestionListInput", Result: "Vec<Suggestion>"},
	{Op: "note.suggestion.create", Doc: " A proposed edit to a file or structured target inside a note directory.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteSuggestionCreateInput", Result: "Suggestion"},
	{Op: "note.suggestion.accept", Doc: " Accepts a pending suggestion and applies it to the note directory and collab state.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteSuggestionAcceptInput", Result: "Suggestion"},
	{Op: "note.suggestion.reject", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteSuggestionAcceptInput", Result: "Suggestion"},
	{Op: "note.presence.update", Doc: " Ephemeral live presence update (cursor, selection, highlight, viewport); never persisted to SQLite.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NotePresenceUpdateRequest"},
	{Op: "note.history.list", Doc: " Collaborative commit history timeline, newest first.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryListRequest", Result: "Vec<NoteHistoryEntry>"},
	{Op: "note.history.preview", Doc: " Read-only snapshot projection at the requested Loro frontiers.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryPreviewRequest", Result: "NoteHistoryPreviewResult"},
	{Op: "note.history.restore", Doc: " Restore a note to the snapshot at the requested Loro frontiers as a new commit.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryRestoreRequest", Result: "Note"},
	{Op: "note.history.fork", Doc: " Fork a new note starting from the snapshot at the requested Loro frontiers.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryForkRequest", Result: "Note"},
	{Op: "note.history.undoOrigin", Doc: " Selectively undo commits matching one origin while preserving concurrent edits from other actors.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryUndoOriginRequest", Result: "Note"},
	{Op: "note.history.compact", Doc: " Compact old operation history into a shallow snapshot while keeping current state intact.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteHistoryCompactRequest", Result: "Note"},
	{Op: "note.collab.export", Doc: " Export incremental Loro CRDT updates (or full snapshot) relative to a client VersionVector.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCollabExportRequest", Result: "NoteCollabExportResult"},
	{Op: "note.collab.import", Doc: " Import incremental Loro CRDT updates (or snapshot) into a note and optionally return missing server updates.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "NoteCollabImportRequest", Result: "NoteCollabImportResult"},
	{Op: "note.cover.set", Doc: " Saves or clears a note cover image (`asset/cover.<hash>.<ext>` or derived capture).", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteCoverSetRequest", Result: "Option<NoteCover>"},
	{Op: "note.asset.import", Doc: " Imports an image into `asset/` from local path, attachment, media job, or safe URL.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteAssetImportRequest", Result: "NoteAssetImportResult"},
	{Op: "note.export.html", Doc: " Exports a `doc` note to one self-contained, print-ready HTML file; printing it from a browser makes the PDF.", Module: "note", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteExportHtmlRequest", Result: "NoteExportHtmlResult"},
	{Op: "note.embed.unfurl", Doc: " Unfurls external URL metadata (YouTube, Bilibili, Twitter/X, GitHub, Figma, Web).", Module: "note", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator, CallerSession}, Input: "NoteEmbedUnfurlRequest", Result: "EmbedMeta"},
	{Op: "provider.get", Module: "provider", Can: []Caller{CallerUser}, Result: "ProviderStatus"},
	{Op: "provider.update", Module: "provider", Can: []Caller{CallerUser}, Input: "ProviderUpdate", Result: "ProviderStatus"},
	{Op: "provider.verify", Module: "provider", Can: []Caller{CallerUser}, Input: "ProviderVerifyRequest", Result: "ProviderStatus"},
	{Op: "provider.voice.list", Module: "provider", About: []string{"connection"}, Can: []Caller{CallerUser}, Input: "ProviderVoiceRequest", Result: "ProviderVoiceListing"},
	{Op: "setting.get", Module: "setting", Can: []Caller{CallerUser, CallerRemote}, Result: "SettingsStatus"},
	{Op: "setting.validate", Doc: " The first thing Save would refuse in these settings, without saving them.", Module: "setting", Can: []Caller{CallerUser, CallerRemote}, Input: "SettingsUpdate", Result: "Validation"},
	{Op: "setting.update", Module: "setting", Can: []Caller{CallerUser}, Input: "SettingsUpdate", Result: "SettingsStatus"},
	{Op: "attachment.create", Doc: " Kept once by its bytes: the same file again is the same attachment.", Module: "attachment", Can: []Caller{CallerUser, CallerRemote}, Input: "AttachmentUpload", Result: "Attachment"},
	{Op: "attachment.importPath", Doc: " Local regular file imported directly into CAS without base64 framing (`Caller::User` only).", Module: "attachment", Can: []Caller{CallerUser}, Input: "AttachmentImportPathInput", Result: "Attachment"},
	{Op: "server.health.get", Module: "core", Can: []Caller{CallerUser, CallerRemote}, Result: "Health"},
	{Op: "debug.snapshot", Module: "debug", Can: []Caller{CallerUser}, Result: "DebugSnapshot"},
	{Op: "debug.timeline.list", Module: "debug", Can: []Caller{CallerUser}, Input: "DebugTimelineQuery", Result: "DebugTimelinePage"},
	{Op: "debug.timeline.clear", Module: "debug", Can: []Caller{CallerUser}},
	{Op: "debug.trajectory.list", Module: "debug", Can: []Caller{CallerUser}, Result: "Vec<DebugTrajectorySummary>"},
	{Op: "debug.trajectory.get", Module: "debug", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "DebugTrajectoryGetRequest", Result: "DebugTrajectoryDetail"},
	{Op: "debug.trajectory.export", Module: "debug", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "DebugTrajectoryExportRequest", Result: "DebugTrajectoryExportResult"},
	{Op: "debug.override.set", Module: "debug", Can: []Caller{CallerUser}, Input: "DebugOverrideConfig", Result: "DebugOverrideConfig"},
	{Op: "debug.bundle.export", Module: "debug", Can: []Caller{CallerUser}, Result: "DebugBundleResult"},
	{Op: "remote.status", Module: "remote", Can: []Caller{CallerUser}, Result: "RemoteStatus"},
	{Op: "remote.enable", Module: "remote", Can: []Caller{CallerUser}, Input: "RemoteEnableRequest", Result: "RemoteStatus"},
	{Op: "remote.disable", Module: "remote", Can: []Caller{CallerUser}, Result: "RemoteStatus"},
	{Op: "remote.pair.create", Module: "remote", Can: []Caller{CallerUser}, Result: "RemotePairCode"},
	{Op: "remote.pair.exchange", Module: "remote", Can: []Caller{CallerUser, CallerRemote}, Input: "RemotePairExchangeRequest", Result: "RemotePairExchangeResult"},
	{Op: "remote.device.revoke", Module: "remote", About: []string{"id"}, Can: []Caller{CallerUser}, Input: "RemoteDeviceRevokeRequest"},
	{Op: "remote.device.rotate", Module: "remote", Can: []Caller{CallerRemote}, Result: "RemoteDeviceRotateResult"},
	{Op: "remote.media.sign", Module: "remote", Can: []Caller{CallerUser, CallerRemote}, Input: "RemoteMediaSignRequest", Result: "RemoteMediaSignResult"},
	{Op: "remote.whoami", Module: "remote", Can: []Caller{CallerUser, CallerRemote}, Result: "RemoteWhoami"},
	{Op: "machine.list", Module: "machine", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<MachineInfo>"},
	{Op: "game.shop.list", Module: "game", Can: []Caller{CallerUser, CallerRemote}, Result: "FarmShopView"},
	{Op: "game.shop.buy", Module: "game", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ShopPurchaseRequest", Result: "FarmShopView"},
	{Op: "auth.status", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Result: "AuthStatus"},
	{Op: "auth.bootstrap", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Input: "AuthBootstrapRequest", Result: "AuthLoginResult"},
	{Op: "auth.login", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Input: "AuthLoginRequest", Result: "AuthLoginResult"},
	{Op: "auth.register", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Input: "AuthRegisterRequest", Result: "AuthLoginResult"},
	{Op: "auth.logout", Module: "auth", Can: []Caller{CallerUser, CallerRemote}},
	{Op: "auth.password.change", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Input: "AuthPasswordChangeRequest"},
	{Op: "auth.token.list", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<UserTokenSummary>"},
	{Op: "auth.token.create", Module: "auth", Can: []Caller{CallerUser, CallerRemote}, Input: "UserTokenCreateRequest", Result: "UserTokenCreateResult"},
	{Op: "auth.token.revoke", Module: "auth", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "UserTokenRevokeRequest"},
	{Op: "user.me", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Result: "UserSummary"},
	{Op: "user.list", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<UserSummary>"},
	{Op: "user.create", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Input: "UserCreateRequest", Result: "UserSummary"},
	{Op: "user.update", Module: "user", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "UserUpdateRequest", Result: "UserSummary"},
	{Op: "user.profile.update", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Input: "UserProfileUpdateRequest", Result: "UserSummary"},
	{Op: "user.invite.create", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Input: "UserInviteCreateRequest", Result: "UserInviteSummary"},
	{Op: "user.invite.list", Module: "user", Can: []Caller{CallerUser, CallerRemote}, Result: "Vec<UserInviteSummary>"},
	{Op: "user.invite.revoke", Module: "user", About: []string{"code"}, Can: []Caller{CallerUser, CallerRemote}, Input: "UserInviteRevokeRequest"},
	{Op: "channel.member.add", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelMemberRequest"},
	{Op: "channel.member.remove", Module: "channel", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ChannelMemberRequest"},
	{Op: "project.list", Module: "project", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Result: "Vec<Project>"},
	{Op: "project.create", Module: "project", Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "ProjectCreateInput", Result: "Project"},
	{Op: "project.update", Module: "project", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote, CallerOrchestrator}, Input: "ProjectUpdateInput", Result: "Project"},
	{Op: "project.delete", Module: "project", About: []string{"id"}, Can: []Caller{CallerUser, CallerRemote}, Input: "ProjectDeleteInput"},
}

var endpointIdByOp = map[string]EndpointId{
	"agent.list":                    EndpointAgentList,
	"agent.validate":                EndpointAgentValidate,
	"agent.create":                  EndpointAgentCreate,
	"agent.update":                  EndpointAgentUpdate,
	"agent.register":                EndpointAgentRegister,
	"agent.delete":                  EndpointAgentDelete,
	"agent.previewDelete":           EndpointAgentPreviewDelete,
	"agent.template.list":           EndpointAgentTemplateList,
	"agent.template.install":        EndpointAgentTemplateInstall,
	"agent.template.update":         EndpointAgentTemplateUpdate,
	"agent.template.add":            EndpointAgentTemplateAdd,
	"agent.template.delete":         EndpointAgentTemplateDelete,
	"skill.list":                    EndpointSkillList,
	"skill.create":                  EndpointSkillCreate,
	"skill.update":                  EndpointSkillUpdate,
	"skill.delete":                  EndpointSkillDelete,
	"runtime.list":                  EndpointRuntimeList,
	"runtime.refresh":               EndpointRuntimeRefresh,
	"runtime.setting.update":        EndpointRuntimeSettingUpdate,
	"runtime.mcp.list":              EndpointRuntimeMcpList,
	"runtime.mcp.install":           EndpointRuntimeMcpInstall,
	"runtime.mcp.uninstall":         EndpointRuntimeMcpUninstall,
	"runtime.mcpServer.list":        EndpointRuntimeMcpServerList,
	"runtime.mcpServer.save":        EndpointRuntimeMcpServerSave,
	"runtime.mcpServer.toggle":      EndpointRuntimeMcpServerToggle,
	"runtime.mcpServer.remove":      EndpointRuntimeMcpServerRemove,
	"memory.list":                   EndpointMemoryList,
	"memory.recall":                 EndpointMemoryRecall,
	"memory.create":                 EndpointMemoryCreate,
	"memory.search":                 EndpointMemorySearch,
	"memory.delete":                 EndpointMemoryDelete,
	"memory.previewDelete":          EndpointMemoryPreviewDelete,
	"repo.pr.submit":                EndpointRepoPrSubmit,
	"github.get":                    EndpointGithubGet,
	"github.refresh":                EndpointGithubRefresh,
	"repo.list":                     EndpointRepoList,
	"repo.validate":                 EndpointRepoValidate,
	"repo.create":                   EndpointRepoCreate,
	"repo.mount":                    EndpointRepoMount,
	"repo.unmount":                  EndpointRepoUnmount,
	"repo.language.list":            EndpointRepoLanguageList,
	"repo.template.list":            EndpointRepoTemplateList,
	"repo.activity.get":             EndpointRepoActivityGet,
	"session.stop":                  EndpointSessionStop,
	"session.list":                  EndpointSessionList,
	"session.get":                   EndpointSessionGet,
	"session.event.list":            EndpointSessionEventList,
	"session.openWorkspace":         EndpointSessionOpenWorkspace,
	"session.closeWorkspace":        EndpointSessionCloseWorkspace,
	"session.send":                  EndpointSessionSend,
	"session.respondPermission":     EndpointSessionRespondPermission,
	"session.respondInteraction":    EndpointSessionRespondInteraction,
	"session.setConfig":             EndpointSessionSetConfig,
	"session.childTranscript":       EndpointSessionChildTranscript,
	"session.compact":               EndpointSessionCompact,
	"session.runCode":               EndpointSessionRunCode,
	"session.eval.create":           EndpointSessionEvalCreate,
	"session.approval.list":         EndpointSessionApprovalList,
	"session.approval.resolve":      EndpointSessionApprovalResolve,
	"issue.conversation.get":        EndpointIssueConversationGet,
	"issue.github.list":             EndpointIssueGithubList,
	"issue.comment.list":            EndpointIssueCommentList,
	"issue.comment.create":          EndpointIssueCommentCreate,
	"issue.comment.delete":          EndpointIssueCommentDelete,
	"issue.diff.get":                EndpointIssueDiffGet,
	"issue.history.list":            EndpointIssueHistoryList,
	"issue.list":                    EndpointIssueList,
	"issue.review":                  EndpointIssueReview,
	"issue.split":                   EndpointIssueSplit,
	"issue.get":                     EndpointIssueGet,
	"issue.run.list":                EndpointIssueRunList,
	"issue.timeline.get":            EndpointIssueTimelineGet,
	"issue.create":                  EndpointIssueCreate,
	"issue.update":                  EndpointIssueUpdate,
	"issue.evidence.attach":         EndpointIssueEvidenceAttach,
	"issue.delete":                  EndpointIssueDelete,
	"issue.previewDelete":           EndpointIssuePreviewDelete,
	"issue.status.update":           EndpointIssueStatusUpdate,
	"issue.status.previewUpdate":    EndpointIssueStatusPreviewUpdate,
	"issue.refine":                  EndpointIssueRefine,
	"issue.retro.get":               EndpointIssueRetroGet,
	"issue.digest.get":              EndpointIssueDigestGet,
	"issue.triage.list":             EndpointIssueTriageList,
	"issue.triage.suggest":          EndpointIssueTriageSuggest,
	"issue.triage.confirm":          EndpointIssueTriageConfirm,
	"issue.triage.dismiss":          EndpointIssueTriageDismiss,
	"cron.create":                   EndpointCronCreate,
	"cron.list":                     EndpointCronList,
	"cron.update":                   EndpointCronUpdate,
	"cron.delete":                   EndpointCronDelete,
	"cron.previewDelete":            EndpointCronPreviewDelete,
	"channel.message.send":          EndpointChannelMessageSend,
	"channel.create":                EndpointChannelCreate,
	"channel.update":                EndpointChannelUpdate,
	"channel.message.list":          EndpointChannelMessageList,
	"channel.markRead":              EndpointChannelMarkRead,
	"channel.message.update":        EndpointChannelMessageUpdate,
	"channel.message.delete":        EndpointChannelMessageDelete,
	"channel.message.previewDelete": EndpointChannelMessagePreviewDelete,
	"channel.message.search":        EndpointChannelMessageSearch,
	"channel.reaction.set":          EndpointChannelReactionSet,
	"channel.pin.set":               EndpointChannelPinSet,
	"channel.pin.list":              EndpointChannelPinList,
	"channel.thread.create":         EndpointChannelThreadCreate,
	"channel.archive.set":           EndpointChannelArchiveSet,
	"channel.delete":                EndpointChannelDelete,
	"channel.previewDelete":         EndpointChannelPreviewDelete,
	"channel.direct.create":         EndpointChannelDirectCreate,
	"channel.notify.set":            EndpointChannelNotifySet,
	"channel.markUnread":            EndpointChannelMarkUnread,
	"channel.list":                  EndpointChannelList,
	"channel.unread.list":           EndpointChannelUnreadList,
	"connector.login":               EndpointConnectorLogin,
	"connector.verify":              EndpointConnectorVerify,
	"connector.logout":              EndpointConnectorLogout,
	"connector.channel.set":         EndpointConnectorChannelSet,
	"connector.outbox.clear":        EndpointConnectorOutboxClear,
	"media.dialogue.create":         EndpointMediaDialogueCreate,
	"media.voiceDesign.create":      EndpointMediaVoiceDesignCreate,
	"media.clone.create":            EndpointMediaCloneCreate,
	"media.transcription.create":    EndpointMediaTranscriptionCreate,
	"media.audio.resume":            EndpointMediaAudioResume,
	"media.audio.previewCleanup":    EndpointMediaAudioPreviewCleanup,
	"media.audio.cleanup":           EndpointMediaAudioCleanup,
	"media.input.create":            EndpointMediaInputCreate,
	"media.input.adopt":             EndpointMediaInputAdopt,
	"media.input.list":              EndpointMediaInputList,
	"media.input.delete":            EndpointMediaInputDelete,
	"media.input.previewDelete":     EndpointMediaInputPreviewDelete,
	"media.image.create":            EndpointMediaImageCreate,
	"media.understanding.create":    EndpointMediaUnderstandingCreate,
	"media.understanding.authorize": EndpointMediaUnderstandingAuthorize,
	"media.understanding.start":     EndpointMediaUnderstandingStart,
	"media.speech.create":           EndpointMediaSpeechCreate,
	"media.speech.resume":           EndpointMediaSpeechResume,
	"media.understanding.cleanup":   EndpointMediaUnderstandingCleanup,
	"media.job.get":                 EndpointMediaJobGet,
	"media.job.cancel":              EndpointMediaJobCancel,
	"media.job.previewRelease":      EndpointMediaJobPreviewRelease,
	"media.job.release":             EndpointMediaJobRelease,
	"media.job.download":            EndpointMediaJobDownload,
	"media.job.list":                EndpointMediaJobList,
	"library.item.list":             EndpointLibraryItemList,
	"library.item.add":              EndpointLibraryItemAdd,
	"library.item.delete":           EndpointLibraryItemDelete,
	"library.item.previewDelete":    EndpointLibraryItemPreviewDelete,
	"voice.moss.verify":             EndpointVoiceMossVerify,
	"note.list":                     EndpointNoteList,
	"note.get":                      EndpointNoteGet,
	"note.content.get":              EndpointNoteContentGet,
	"note.create":                   EndpointNoteCreate,
	"note.version.create":           EndpointNoteVersionCreate,
	"note.update":                   EndpointNoteUpdate,
	"note.delete":                   EndpointNoteDelete,
	"note.previewDelete":            EndpointNotePreviewDelete,
	"note.tree.move":                EndpointNoteTreeMove,
	"note.link.list":                EndpointNoteLinkList,
	"entity.link.list":              EndpointEntityLinkList,
	"entity.link.upsert":            EndpointEntityLinkUpsert,
	"entity.link.delete":            EndpointEntityLinkDelete,
	"note.doc.view":                 EndpointNoteDocView,
	"note.doc.appendBlock":          EndpointNoteDocAppendBlock,
	"note.doc.applyOps":             EndpointNoteDocApplyOps,
	"note.canvas.allocateFrame":     EndpointNoteCanvasAllocateFrame,
	"note.canvas.drawFlowchart":     EndpointNoteCanvasDrawFlowchart,
	"note.canvas.addSticky":         EndpointNoteCanvasAddSticky,
	"note.canvas.pinImage":          EndpointNoteCanvasPinImage,
	"note.canvas.applyTemplate":     EndpointNoteCanvasApplyTemplate,
	"note.canvas.meetingWrapUp":     EndpointNoteCanvasMeetingWrapUp,
	"note.canvas.patch":             EndpointNoteCanvasPatch,
	"note.base.view":                EndpointNoteBaseView,
	"note.base.upsertRow":           EndpointNoteBaseUpsertRow,
	"note.base.create":              EndpointNoteBaseCreate,
	"note.base.mutateColumn":        EndpointNoteBaseColumnMutate,
	"note.base.mutateView":          EndpointNoteBaseViewMutate,
	"note.base.mutateRow":           EndpointNoteBaseRowMutate,
	"note.base.runAgentColumn":      EndpointNoteBaseRunAgentColumn,
	"note.annotation.upsert":        EndpointNoteAnnotationUpsert,
	"note.annotation.delete":        EndpointNoteAnnotationDelete,
	"note.base.syncReview":          EndpointNoteBaseSyncReview,
	"note.type.list":                EndpointNoteTypeList,
	"note.type.read":                EndpointNoteTypeRead,
	"note.file.list":                EndpointNoteFileList,
	"note.file.get":                 EndpointNoteFileGet,
	"note.file.write":               EndpointNoteFileWrite,
	"note.file.delete":              EndpointNoteFileDelete,
	"note.suggestion.list":          EndpointNoteSuggestionList,
	"note.suggestion.create":        EndpointNoteSuggestionCreate,
	"note.suggestion.accept":        EndpointNoteSuggestionAccept,
	"note.suggestion.reject":        EndpointNoteSuggestionReject,
	"note.presence.update":          EndpointNotePresenceUpdate,
	"note.history.list":             EndpointNoteHistoryList,
	"note.history.preview":          EndpointNoteHistoryPreview,
	"note.history.restore":          EndpointNoteHistoryRestore,
	"note.history.fork":             EndpointNoteHistoryFork,
	"note.history.undoOrigin":       EndpointNoteHistoryUndoOrigin,
	"note.history.compact":          EndpointNoteHistoryCompact,
	"note.collab.export":            EndpointNoteCollabExport,
	"note.collab.import":            EndpointNoteCollabImport,
	"note.cover.set":                EndpointNoteCoverSet,
	"note.asset.import":             EndpointNoteAssetImport,
	"note.export.html":              EndpointNoteExportHtml,
	"note.embed.unfurl":             EndpointNoteEmbedUnfurl,
	"provider.get":                  EndpointProviderGet,
	"provider.update":               EndpointProviderUpdate,
	"provider.verify":               EndpointProviderVerify,
	"provider.voice.list":           EndpointProviderVoiceList,
	"setting.get":                   EndpointSettingGet,
	"setting.validate":              EndpointSettingValidate,
	"setting.update":                EndpointSettingUpdate,
	"attachment.create":             EndpointAttachmentCreate,
	"attachment.importPath":         EndpointAttachmentImportPath,
	"server.health.get":             EndpointServerHealthGet,
	"debug.snapshot":                EndpointDebugSnapshot,
	"debug.timeline.list":           EndpointDebugTimelineList,
	"debug.timeline.clear":          EndpointDebugTimelineClear,
	"debug.trajectory.list":         EndpointDebugTrajectoryList,
	"debug.trajectory.get":          EndpointDebugTrajectoryGet,
	"debug.trajectory.export":       EndpointDebugTrajectoryExport,
	"debug.override.set":            EndpointDebugOverrideSet,
	"debug.bundle.export":           EndpointDebugBundleExport,
	"remote.status":                 EndpointRemoteStatus,
	"remote.enable":                 EndpointRemoteEnable,
	"remote.disable":                EndpointRemoteDisable,
	"remote.pair.create":            EndpointRemotePairCreate,
	"remote.pair.exchange":          EndpointRemotePairExchange,
	"remote.device.revoke":          EndpointRemoteDeviceRevoke,
	"remote.device.rotate":          EndpointRemoteDeviceRotate,
	"remote.media.sign":             EndpointRemoteMediaSign,
	"remote.whoami":                 EndpointRemoteWhoami,
	"machine.list":                  EndpointMachineList,
	"game.shop.list":                EndpointGameShopList,
	"game.shop.buy":                 EndpointGameShopBuy,
	"auth.status":                   EndpointAuthStatus,
	"auth.bootstrap":                EndpointAuthBootstrap,
	"auth.login":                    EndpointAuthLogin,
	"auth.register":                 EndpointAuthRegister,
	"auth.logout":                   EndpointAuthLogout,
	"auth.password.change":          EndpointAuthPasswordChange,
	"auth.token.list":               EndpointAuthTokenList,
	"auth.token.create":             EndpointAuthTokenCreate,
	"auth.token.revoke":             EndpointAuthTokenRevoke,
	"user.me":                       EndpointUserMe,
	"user.list":                     EndpointUserList,
	"user.create":                   EndpointUserCreate,
	"user.update":                   EndpointUserUpdate,
	"user.profile.update":           EndpointUserProfileUpdate,
	"user.invite.create":            EndpointUserInviteCreate,
	"user.invite.list":              EndpointUserInviteList,
	"user.invite.revoke":            EndpointUserInviteRevoke,
	"channel.member.add":            EndpointChannelMemberAdd,
	"channel.member.remove":         EndpointChannelMemberRemove,
	"project.list":                  EndpointProjectList,
	"project.create":                EndpointProjectCreate,
	"project.update":                EndpointProjectUpdate,
	"project.delete":                EndpointProjectDelete,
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
	switch id {
	case EndpointAgentList:
		return decodeRelayPayload[[]Agent](op, raw)
	case EndpointAgentValidate:
		return decodeRelayPayload[[]AgentValidation](op, raw)
	case EndpointAgentCreate:
		return decodeRelayPayload[Agent](op, raw)
	case EndpointAgentUpdate:
		return decodeRelayPayload[Agent](op, raw)
	case EndpointAgentRegister:
		return decodeRelayPayload[Agent](op, raw)
	case EndpointAgentDelete:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointAgentPreviewDelete:
		return decodeRelayPayload[Preview](op, raw)
	case EndpointAgentTemplateList:
		return decodeRelayPayload[[]AgentTemplate](op, raw)
	case EndpointAgentTemplateInstall:
		return decodeRelayPayload[Agent](op, raw)
	case EndpointAgentTemplateUpdate:
		return decodeRelayPayload[Agent](op, raw)
	case EndpointAgentTemplateAdd:
		return decodeRelayPayload[AgentTemplate](op, raw)
	case EndpointAgentTemplateDelete:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointSkillList:
		return decodeRelayPayload[[]Skill](op, raw)
	case EndpointSkillCreate:
		return decodeRelayPayload[Skill](op, raw)
	case EndpointSkillUpdate:
		return decodeRelayPayload[Skill](op, raw)
	case EndpointSkillDelete:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointRuntimeList:
		return decodeRelayPayload[[]RuntimeInfo](op, raw)
	case EndpointRuntimeRefresh:
		return decodeRelayPayload[RuntimeInfo](op, raw)
	case EndpointRuntimeSettingUpdate:
		return decodeRelayPayload[RuntimeInfo](op, raw)
	case EndpointRuntimeMcpList:
		return decodeRelayPayload[McpListResult](op, raw)
	case EndpointRuntimeMcpInstall:
		return decodeRelayPayload[McpHostInfo](op, raw)
	case EndpointRuntimeMcpUninstall:
		return decodeRelayPayload[McpHostInfo](op, raw)
	case EndpointRuntimeMcpServerList:
		return decodeRelayPayload[McpServerListResult](op, raw)
	case EndpointRuntimeMcpServerSave:
		return decodeRelayPayload[McpServerListResult](op, raw)
	case EndpointRuntimeMcpServerToggle:
		return decodeRelayPayload[McpServerListResult](op, raw)
	case EndpointRuntimeMcpServerRemove:
		return decodeRelayPayload[McpServerListResult](op, raw)
	case EndpointMemoryList:
		return decodeRelayPayload[MemoryList](op, raw)
	case EndpointMemoryRecall:
		return decodeRelayPayload[RecallPreview](op, raw)
	case EndpointMemoryCreate:
		return decodeRelayPayload[Memory](op, raw)
	case EndpointMemorySearch:
		return decodeRelayPayload[MemorySearch](op, raw)
	case EndpointMemoryDelete:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointMemoryPreviewDelete:
		return decodeRelayPayload[Preview](op, raw)
	case EndpointRepoPrSubmit:
		return decodeRelayPayload[BranchPublication](op, raw)
	case EndpointGithubGet, EndpointGithubRefresh:
		return decodeRelayPayload[GitHubStatus](op, raw)
	case EndpointRepoList:
		return decodeRelayPayload[[]RepoSummary](op, raw)
	case EndpointRepoValidate:
		return decodeRelayPayload[Validation](op, raw)
	case EndpointRepoCreate, EndpointRepoMount:
		return decodeRelayPayload[RepoSummary](op, raw)
	case EndpointRepoUnmount, EndpointProjectDelete:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointRepoLanguageList:
		return decodeRelayPayload[RepoLanguages](op, raw)
	case EndpointRepoTemplateList:
		return decodeRelayPayload[RepoTemplates](op, raw)
	case EndpointRepoActivityGet:
		return decodeRelayPayload[RepoActivity](op, raw)
	case EndpointProjectList:
		return decodeRelayPayload[[]Project](op, raw)
	case EndpointProjectCreate, EndpointProjectUpdate:
		return decodeRelayPayload[Project](op, raw)
	case EndpointSessionStop:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointSessionList:
		return decodeRelayPayload[[]Session](op, raw)
	case EndpointSessionGet:
		return decodeRelayPayload[Session](op, raw)
	case EndpointSessionEventList:
		return decodeRelayPayload[SessionEventPage](op, raw)
	case EndpointSessionOpenWorkspace:
		return decodeRelayPayload[SessionWorkspace](op, raw)
	case EndpointSessionCloseWorkspace:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointSessionSend:
		return decodeRelayPayload[Session](op, raw)
	case EndpointSessionRespondPermission:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointSessionRespondInteraction:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointSessionSetConfig:
		return decodeRelayPayload[SessionWorkspace](op, raw)
	case EndpointSessionChildTranscript:
		return decodeRelayPayload[SessionChildTranscript](op, raw)
	case EndpointSessionCompact:
		return decodeRelayPayload[SessionCompactResult](op, raw)
	case EndpointSessionRunCode:
		return decodeRelayPayload[SessionRunCodeResult](op, raw)
	case EndpointSessionEvalCreate:
		return decodeRelayPayload[SessionEval](op, raw)
	case EndpointSessionApprovalList:
		return decodeRelayPayload[[]SessionApproval](op, raw)
	case EndpointSessionApprovalResolve:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointIssueConversationGet:
		return decodeRelayPayload[*string](op, raw)
	case EndpointIssueGithubList:
		return decodeRelayPayload[[]GitHubRef](op, raw)
	case EndpointIssueCommentList:
		return decodeRelayPayload[[]IssueComment](op, raw)
	case EndpointIssueCommentCreate:
		return decodeRelayPayload[Applied](op, raw)
	case EndpointIssueCommentDelete:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointIssueDiffGet:
		return decodeRelayPayload[Changes](op, raw)
	case EndpointIssueHistoryList:
		return decodeRelayPayload[[]IssueHistory](op, raw)
	case EndpointIssueList:
		return decodeRelayPayload[[]Issue](op, raw)
	case EndpointIssueReview:
		return decodeRelayPayload[Issue](op, raw)
	case EndpointIssueSplit:
		return decodeRelayPayload[string](op, raw)
	case EndpointIssueGet:
		return decodeRelayPayload[Issue](op, raw)
	case EndpointIssueRunList:
		return decodeRelayPayload[[]Run](op, raw)
	case EndpointIssueTimelineGet:
		return decodeRelayPayload[IssueTimeline](op, raw)
	case EndpointIssueCreate:
		return decodeRelayPayload[AppliedIssue](op, raw)
	case EndpointIssueUpdate:
		return decodeRelayPayload[AppliedIssue](op, raw)
	case EndpointIssueEvidenceAttach:
		return decodeRelayPayload[[]ComparePair](op, raw)
	case EndpointIssueDelete:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointIssuePreviewDelete:
		return decodeRelayPayload[Preview](op, raw)
	case EndpointIssueStatusUpdate:
		return decodeRelayPayload[AppliedIssue](op, raw)
	case EndpointIssueStatusPreviewUpdate:
		return decodeRelayPayload[Preview](op, raw)
	case EndpointIssueRefine:
		return decodeRelayPayload[Issue](op, raw)
	case EndpointIssueRetroGet:
		return decodeRelayPayload[IssueRetroReport](op, raw)
	case EndpointIssueDigestGet:
		return decodeRelayPayload[MorningDigest](op, raw)
	case EndpointIssueTriageList:
		return decodeRelayPayload[[]BacklogTriageSuggestion](op, raw)
	case EndpointIssueTriageSuggest:
		return decodeRelayPayload[BacklogTriageSuggestion](op, raw)
	case EndpointIssueTriageConfirm:
		return decodeRelayPayload[AppliedIssue](op, raw)
	case EndpointIssueTriageDismiss:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointCronCreate:
		return decodeRelayPayload[Cron](op, raw)
	case EndpointCronList:
		return decodeRelayPayload[[]Cron](op, raw)
	case EndpointCronUpdate:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointCronDelete:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointCronPreviewDelete:
		return decodeRelayPayload[Preview](op, raw)
	case EndpointChannelMessageSend:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointChannelCreate:
		return decodeRelayPayload[string](op, raw)
	case EndpointChannelUpdate:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointChannelMessageList:
		return decodeRelayPayload[[]ChatMessage](op, raw)
	case EndpointChannelMarkRead:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointChannelMessageUpdate:
		return decodeRelayPayload[ChatMessage](op, raw)
	case EndpointChannelMessageDelete:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointChannelMessagePreviewDelete:
		return decodeRelayPayload[Preview](op, raw)
	case EndpointChannelMessageSearch:
		return decodeRelayPayload[[]MessageHit](op, raw)
	case EndpointChannelReactionSet:
		return decodeRelayPayload[ChatMessage](op, raw)
	case EndpointChannelPinSet:
		return decodeRelayPayload[ChatMessage](op, raw)
	case EndpointChannelPinList:
		return decodeRelayPayload[[]ChatMessage](op, raw)
	case EndpointChannelThreadCreate:
		return decodeRelayPayload[string](op, raw)
	case EndpointChannelArchiveSet:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointChannelDelete:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointChannelPreviewDelete:
		return decodeRelayPayload[Preview](op, raw)
	case EndpointChannelDirectCreate:
		return decodeRelayPayload[string](op, raw)
	case EndpointChannelNotifySet:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointChannelMarkUnread:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointChannelList:
		return decodeRelayPayload[[]Channel](op, raw)
	case EndpointChannelUnreadList:
		return decodeRelayPayload[[]ChannelUnread](op, raw)
	case EndpointConnectorLogin:
		return decodeRelayPayload[ConnectorStatus](op, raw)
	case EndpointConnectorVerify:
		return decodeRelayPayload[ConnectorStatus](op, raw)
	case EndpointConnectorLogout:
		return decodeRelayPayload[ConnectorStatus](op, raw)
	case EndpointConnectorChannelSet:
		return decodeRelayPayload[ConnectorStatus](op, raw)
	case EndpointConnectorOutboxClear:
		return decodeRelayPayload[ConnectorOutboxClearResult](op, raw)
	case EndpointMediaDialogueCreate:
		return decodeRelayPayload[MediaAudioJob](op, raw)
	case EndpointMediaVoiceDesignCreate:
		return decodeRelayPayload[MediaAudioJob](op, raw)
	case EndpointMediaCloneCreate:
		return decodeRelayPayload[MediaAudioJob](op, raw)
	case EndpointMediaTranscriptionCreate:
		return decodeRelayPayload[MediaAudioJob](op, raw)
	case EndpointMediaAudioResume:
		return decodeRelayPayload[MediaAudioJob](op, raw)
	case EndpointMediaAudioPreviewCleanup:
		return decodeRelayPayload[Preview](op, raw)
	case EndpointMediaAudioCleanup:
		return decodeRelayPayload[MediaAudioJob](op, raw)
	case EndpointMediaInputCreate:
		return decodeRelayPayload[MediaInput](op, raw)
	case EndpointMediaInputAdopt:
		return decodeRelayPayload[MediaInput](op, raw)
	case EndpointMediaInputList:
		return decodeRelayPayload[[]MediaInput](op, raw)
	case EndpointMediaInputDelete:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointMediaInputPreviewDelete:
		return decodeRelayPayload[Preview](op, raw)
	case EndpointMediaImageCreate:
		return decodeRelayPayload[MediaImageJob](op, raw)
	case EndpointMediaUnderstandingCreate:
		return decodeRelayPayload[MediaUnderstandingJob](op, raw)
	case EndpointMediaUnderstandingAuthorize:
		return decodeRelayPayload[MediaUnderstandingJob](op, raw)
	case EndpointMediaUnderstandingStart:
		return decodeRelayPayload[MediaUnderstandingJob](op, raw)
	case EndpointMediaSpeechCreate:
		return decodeRelayPayload[MediaSpeechJob](op, raw)
	case EndpointMediaSpeechResume:
		return decodeRelayPayload[MediaSpeechJob](op, raw)
	case EndpointMediaUnderstandingCleanup:
		return decodeRelayPayload[MediaUnderstandingJob](op, raw)
	case EndpointMediaJobGet:
		return decodeRelayPayload[MediaJob](op, raw)
	case EndpointMediaJobCancel:
		return decodeRelayPayload[MediaJob](op, raw)
	case EndpointMediaJobPreviewRelease:
		return decodeRelayPayload[Preview](op, raw)
	case EndpointMediaJobRelease:
		return decodeRelayPayload[MediaJob](op, raw)
	case EndpointMediaJobDownload:
		return decodeRelayPayload[MediaJob](op, raw)
	case EndpointMediaJobList:
		return decodeRelayPayload[[]MediaJob](op, raw)
	case EndpointLibraryItemList:
		return decodeRelayPayload[LibraryItems](op, raw)
	case EndpointLibraryItemAdd:
		return decodeRelayPayload[LibraryItem](op, raw)
	case EndpointLibraryItemDelete:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointLibraryItemPreviewDelete:
		return decodeRelayPayload[Preview](op, raw)
	case EndpointVoiceMossVerify:
		return decodeRelayPayload[Validation](op, raw)
	case EndpointNoteList:
		return decodeRelayPayload[[]Note](op, raw)
	case EndpointNoteGet:
		return decodeRelayPayload[Note](op, raw)
	case EndpointNoteContentGet:
		return decodeRelayPayload[NoteContent](op, raw)
	case EndpointNoteCreate:
		return decodeRelayPayload[Note](op, raw)
	case EndpointNoteVersionCreate:
		return decodeRelayPayload[Note](op, raw)
	case EndpointNoteUpdate:
		return decodeRelayPayload[Note](op, raw)
	case EndpointNoteDelete:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointNotePreviewDelete:
		return decodeRelayPayload[Preview](op, raw)
	case EndpointNoteTreeMove:
		return decodeRelayPayload[Note](op, raw)
	case EndpointNoteLinkList:
		return decodeRelayPayload[EntityLinkListResult](op, raw)
	case EndpointEntityLinkList:
		return decodeRelayPayload[EntityLinkListResult](op, raw)
	case EndpointEntityLinkUpsert:
		return decodeRelayPayload[EntityLink](op, raw)
	case EndpointEntityLinkDelete:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointNoteDocView:
		return decodeRelayPayload[DocView](op, raw)
	case EndpointNoteDocAppendBlock:
		return decodeRelayPayload[DocView](op, raw)
	case EndpointNoteDocApplyOps:
		return decodeRelayPayload[DocView](op, raw)
	case EndpointNoteCanvasAllocateFrame:
		return decodeRelayPayload[NoteCanvasFrameResult](op, raw)
	case EndpointNoteCanvasDrawFlowchart:
		return decodeRelayPayload[NoteCanvasMutationResult](op, raw)
	case EndpointNoteCanvasAddSticky:
		return decodeRelayPayload[NoteCanvasMutationResult](op, raw)
	case EndpointNoteCanvasPinImage:
		return decodeRelayPayload[NoteCanvasMutationResult](op, raw)
	case EndpointNoteCanvasApplyTemplate:
		return decodeRelayPayload[NoteCanvasApplyTemplateResult](op, raw)
	case EndpointNoteCanvasMeetingWrapUp:
		return decodeRelayPayload[NoteCanvasMeetingWrapUpResult](op, raw)
	case EndpointNoteCanvasPatch:
		return decodeRelayPayload[NoteCanvasMutationResult](op, raw)
	case EndpointNoteBaseView:
		return decodeRelayPayload[BaseViewSnapshot](op, raw)
	case EndpointNoteBaseUpsertRow:
		return decodeRelayPayload[BaseViewSnapshot](op, raw)
	case EndpointNoteBaseCreate:
		return decodeRelayPayload[BaseCreateResult](op, raw)
	case EndpointNoteBaseColumnMutate:
		return decodeRelayPayload[BaseViewSnapshot](op, raw)
	case EndpointNoteBaseViewMutate:
		return decodeRelayPayload[BaseViewSnapshot](op, raw)
	case EndpointNoteBaseRowMutate:
		return decodeRelayPayload[BaseViewSnapshot](op, raw)
	case EndpointNoteBaseRunAgentColumn:
		return decodeRelayPayload[BaseRunAgentColumnResult](op, raw)
	case EndpointNoteAnnotationUpsert:
		return decodeRelayPayload[NoteAnnotationMutationResult](op, raw)
	case EndpointNoteAnnotationDelete:
		return decodeRelayPayload[NoteAnnotationMutationResult](op, raw)
	case EndpointNoteBaseSyncReview:
		return decodeRelayPayload[NoteReviewSyncResult](op, raw)
	case EndpointNoteTypeList:
		return decodeRelayPayload[[]NoteTypeInfo](op, raw)
	case EndpointNoteTypeRead:
		return decodeRelayPayload[NoteTypeGuide](op, raw)
	case EndpointNoteFileList:
		return decodeRelayPayload[NoteFileListResult](op, raw)
	case EndpointNoteFileGet:
		return decodeRelayPayload[NoteFileContent](op, raw)
	case EndpointNoteFileWrite:
		return decodeRelayPayload[NoteFileWriteResult](op, raw)
	case EndpointNoteFileDelete:
		return decodeRelayPayload[NoteFileDeleteResult](op, raw)
	case EndpointNoteSuggestionList:
		return decodeRelayPayload[[]Suggestion](op, raw)
	case EndpointNoteSuggestionCreate:
		return decodeRelayPayload[Suggestion](op, raw)
	case EndpointNoteSuggestionAccept:
		return decodeRelayPayload[Suggestion](op, raw)
	case EndpointNoteSuggestionReject:
		return decodeRelayPayload[Suggestion](op, raw)
	case EndpointNotePresenceUpdate:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointNoteHistoryList:
		return decodeRelayPayload[[]NoteHistoryEntry](op, raw)
	case EndpointNoteHistoryPreview:
		return decodeRelayPayload[NoteHistoryPreviewResult](op, raw)
	case EndpointNoteHistoryRestore:
		return decodeRelayPayload[Note](op, raw)
	case EndpointNoteHistoryFork:
		return decodeRelayPayload[Note](op, raw)
	case EndpointNoteHistoryUndoOrigin:
		return decodeRelayPayload[Note](op, raw)
	case EndpointNoteHistoryCompact:
		return decodeRelayPayload[Note](op, raw)
	case EndpointNoteCollabExport:
		return decodeRelayPayload[NoteCollabExportResult](op, raw)
	case EndpointNoteCollabImport:
		return decodeRelayPayload[NoteCollabImportResult](op, raw)
	case EndpointNoteCoverSet:
		return decodeRelayPayload[*NoteCover](op, raw)
	case EndpointNoteAssetImport:
		return decodeRelayPayload[NoteAssetImportResult](op, raw)
	case EndpointNoteExportHtml:
		return decodeRelayPayload[NoteExportHtmlResult](op, raw)
	case EndpointNoteEmbedUnfurl:
		return decodeRelayPayload[EmbedMeta](op, raw)
	case EndpointProviderGet:
		return decodeRelayPayload[ProviderStatus](op, raw)
	case EndpointProviderUpdate:
		return decodeRelayPayload[ProviderStatus](op, raw)
	case EndpointProviderVerify:
		return decodeRelayPayload[ProviderStatus](op, raw)
	case EndpointProviderVoiceList:
		return decodeRelayPayload[ProviderVoiceListing](op, raw)
	case EndpointSettingGet:
		return decodeRelayPayload[SettingsStatus](op, raw)
	case EndpointSettingValidate:
		return decodeRelayPayload[Validation](op, raw)
	case EndpointSettingUpdate:
		return decodeRelayPayload[SettingsStatus](op, raw)
	case EndpointAttachmentCreate:
		return decodeRelayPayload[Attachment](op, raw)
	case EndpointAttachmentImportPath:
		return decodeRelayPayload[Attachment](op, raw)
	case EndpointServerHealthGet:
		return decodeRelayPayload[Health](op, raw)
	case EndpointDebugSnapshot:
		return decodeRelayPayload[DebugSnapshot](op, raw)
	case EndpointDebugTimelineList:
		return decodeRelayPayload[DebugTimelinePage](op, raw)
	case EndpointDebugTimelineClear:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointDebugTrajectoryList:
		return decodeRelayPayload[[]DebugTrajectorySummary](op, raw)
	case EndpointDebugTrajectoryGet:
		return decodeRelayPayload[DebugTrajectoryDetail](op, raw)
	case EndpointDebugTrajectoryExport:
		return decodeRelayPayload[DebugTrajectoryExportResult](op, raw)
	case EndpointDebugOverrideSet:
		return decodeRelayPayload[DebugOverrideConfig](op, raw)
	case EndpointDebugBundleExport:
		return decodeRelayPayload[DebugBundleResult](op, raw)
	case EndpointRemoteStatus:
		return decodeRelayPayload[RemoteStatus](op, raw)
	case EndpointRemoteEnable:
		return decodeRelayPayload[RemoteStatus](op, raw)
	case EndpointRemoteDisable:
		return decodeRelayPayload[RemoteStatus](op, raw)
	case EndpointRemotePairCreate:
		return decodeRelayPayload[RemotePairCode](op, raw)
	case EndpointRemotePairExchange:
		return decodeRelayPayload[RemotePairExchangeResult](op, raw)
	case EndpointRemoteDeviceRevoke:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointRemoteDeviceRotate:
		return decodeRelayPayload[RemoteDeviceRotateResult](op, raw)
	case EndpointRemoteMediaSign:
		return decodeRelayPayload[RemoteMediaSignResult](op, raw)
	case EndpointRemoteWhoami:
		return decodeRelayPayload[RemoteWhoami](op, raw)
	case EndpointMachineList:
		return decodeRelayPayload[[]MachineInfo](op, raw)
	case EndpointGameShopList:
		return decodeRelayPayload[FarmShopView](op, raw)
	case EndpointGameShopBuy:
		return decodeRelayPayload[FarmShopView](op, raw)
	case EndpointAuthStatus:
		return decodeRelayPayload[AuthStatus](op, raw)
	case EndpointAuthBootstrap, EndpointAuthLogin, EndpointAuthRegister:
		return decodeRelayPayload[AuthLoginResult](op, raw)
	case EndpointAuthLogout, EndpointAuthPasswordChange, EndpointAuthTokenRevoke, EndpointUserInviteRevoke, EndpointChannelMemberAdd, EndpointChannelMemberRemove:
		if isNullJSON(raw) {
			return nil
		}
		return &RelayDecodeError{Kind: RelayDecodeErrorInvalidPayload, What: op, Cause: fmt.Errorf("expected null for void result")}
	case EndpointAuthTokenList:
		return decodeRelayPayload[[]UserTokenSummary](op, raw)
	case EndpointAuthTokenCreate:
		return decodeRelayPayload[UserTokenCreateResult](op, raw)
	case EndpointUserMe, EndpointUserCreate, EndpointUserUpdate, EndpointUserProfileUpdate:
		return decodeRelayPayload[UserSummary](op, raw)
	case EndpointUserList:
		return decodeRelayPayload[[]UserSummary](op, raw)
	case EndpointUserInviteCreate:
		return decodeRelayPayload[UserInviteSummary](op, raw)
	case EndpointUserInviteList:
		return decodeRelayPayload[[]UserInviteSummary](op, raw)
	default:
		return &RelayDecodeError{Kind: RelayDecodeErrorUnknownOp, What: op}
	}
}
