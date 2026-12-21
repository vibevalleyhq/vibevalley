package server

import (
	"context"
	"encoding/json"
	"fmt"

	"vibevalley.dev/vibevalley/internal/protocol"
	debugproto "vibevalley.dev/vibevalley/internal/protocol/debug"
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

type endpointBinding struct {
	callJSON   func(context.Context, gateway.CallerContext, json.RawMessage) (json.RawMessage, *protocol.ApiError)
	callDirect func(context.Context, gateway.CallerContext, any) (any, *protocol.ApiError, bool)
}

// BindOut registers a pure no-input endpoint handler locked to d's compile-time Resp type.
func BindOut[Resp any](r *Router, d protocol.Descriptor[protocol.NoInput, Resp], fn func(context.Context) Resp) {
	r.handlers[d.ID()] = endpointBinding{
		callJSON: func(ctx context.Context, _ gateway.CallerContext, _ json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			return gateway.EncodeResult(fn(ctx))
		},
		callDirect: func(ctx context.Context, _ gateway.CallerContext, _ any) (any, *protocol.ApiError, bool) {
			return fn(ctx), nil, true
		},
	}
}

// BindOutErr registers a fallible no-input endpoint handler locked to d's compile-time Resp type.
func BindOutErr[Resp any](r *Router, d protocol.Descriptor[protocol.NoInput, Resp], fn func(context.Context) (Resp, *protocol.ApiError)) {
	r.handlers[d.ID()] = endpointBinding{
		callJSON: func(ctx context.Context, _ gateway.CallerContext, _ json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			return encodePair(fn(ctx))
		},
		callDirect: func(ctx context.Context, _ gateway.CallerContext, _ any) (any, *protocol.ApiError, bool) {
			res, err := fn(ctx)
			return res, err, true
		},
	}
}

// BindVoidErr registers a fallible no-input void endpoint handler locked to NoInput/NoOutput.
func BindVoidErr(r *Router, d protocol.Descriptor[protocol.NoInput, protocol.NoOutput], fn func(context.Context) *protocol.ApiError) {
	r.handlers[d.ID()] = endpointBinding{
		callJSON: func(ctx context.Context, _ gateway.CallerContext, _ json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			return nil, fn(ctx)
		},
		callDirect: func(ctx context.Context, _ gateway.CallerContext, _ any) (any, *protocol.ApiError, bool) {
			return nil, fn(ctx), true
		},
	}
}

func bindWithInput[Req, Resp any](
	r *Router,
	id protocol.EndpointId,
	hasOut bool,
	fn func(context.Context, gateway.CallerContext, Req) (Resp, *protocol.ApiError),
) {
	r.handlers[id] = endpointBinding{
		callJSON: func(ctx context.Context, caller gateway.CallerContext, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			req, err := gateway.DecodeInput[Req](payload)
			if err != nil {
				return nil, err
			}
			out, apiErr := fn(ctx, caller, req)
			if !hasOut {
				return nil, apiErr
			}
			return encodePair(out, apiErr)
		},
		callDirect: func(ctx context.Context, caller gateway.CallerContext, raw any) (any, *protocol.ApiError, bool) {
			req, ok := directArg[Req](raw)
			if !ok {
				return nil, nil, false
			}
			out, apiErr := fn(ctx, caller, req)
			if !hasOut {
				return nil, apiErr, true
			}
			return out, apiErr, true
		},
	}
}

// BindPure registers a pure typed input->output endpoint handler locked to d's Req and Resp types.
func BindPure[Req, Resp any](r *Router, d protocol.Descriptor[Req, Resp], fn func(context.Context, Req) Resp) {
	bindWithInput(r, d.ID(), true, func(ctx context.Context, _ gateway.CallerContext, req Req) (Resp, *protocol.ApiError) {
		return fn(ctx, req), nil
	})
}

// Bind registers a fallible typed input->output endpoint handler locked to d's Req and Resp types.
func Bind[Req, Resp any](r *Router, d protocol.Descriptor[Req, Resp], fn func(context.Context, Req) (Resp, *protocol.ApiError)) {
	bindWithInput(r, d.ID(), true, func(ctx context.Context, _ gateway.CallerContext, req Req) (Resp, *protocol.ApiError) {
		return fn(ctx, req)
	})
}

// BindInVoid registers a fallible typed input->void endpoint handler locked to d's Req type and NoOutput.
func BindInVoid[Req any](r *Router, d protocol.Descriptor[Req, protocol.NoOutput], fn func(context.Context, Req) *protocol.ApiError) {
	bindWithInput(r, d.ID(), false, func(ctx context.Context, _ gateway.CallerContext, req Req) (protocol.NoOutput, *protocol.ApiError) {
		return protocol.NoOutput{}, fn(ctx, req)
	})
}

// BindCallerOut registers a caller-aware no-input endpoint handler locked to d's Resp type.
func BindCallerOut[Resp any](r *Router, d protocol.Descriptor[protocol.NoInput, Resp], fn func(context.Context, gateway.CallerContext) (Resp, *protocol.ApiError)) {
	r.handlers[d.ID()] = endpointBinding{
		callJSON: func(ctx context.Context, caller gateway.CallerContext, _ json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			return encodePair(fn(ctx, caller))
		},
		callDirect: func(ctx context.Context, caller gateway.CallerContext, _ any) (any, *protocol.ApiError, bool) {
			res, err := fn(ctx, caller)
			return res, err, true
		},
	}
}

// BindCaller registers a caller-aware typed input->output endpoint handler locked to d's Req and Resp types.
func BindCaller[Req, Resp any](r *Router, d protocol.Descriptor[Req, Resp], fn func(context.Context, gateway.CallerContext, Req) (Resp, *protocol.ApiError)) {
	bindWithInput(r, d.ID(), true, fn)
}

// BindCallerVoid registers a caller-aware typed input->void endpoint handler locked to d's Req type and NoOutput.
func BindCallerVoid[Req any](r *Router, d protocol.Descriptor[Req, protocol.NoOutput], fn func(context.Context, gateway.CallerContext, Req) *protocol.ApiError) {
	bindWithInput(r, d.ID(), false, func(ctx context.Context, caller gateway.CallerContext, req Req) (protocol.NoOutput, *protocol.ApiError) {
		return protocol.NoOutput{}, fn(ctx, caller, req)
	})
}

func (r *Router) registerEndpoints() {
	r.handlers = make([]endpointBinding, len(protocol.AllEndpointIds))

	// ── Agent / Skill / Runtime / Memory / Machine ───────────────────────────
	BindOut(r, protocol.OpAgentList, r.d.agent.List)
	BindPure(r, protocol.OpAgentValidate, r.d.agent.Validate)
	Bind(r, protocol.OpAgentCreate, r.d.agent.Create)
	Bind(r, protocol.OpAgentUpdate, r.d.agent.Update)
	BindInVoid(r, protocol.OpAgentDelete, func(ctx context.Context, req protocol.AgentDeleteInput) *protocol.ApiError {
		return r.d.agent.Delete(ctx, req.Id)
	})
	BindOut(r, protocol.OpAgentTemplateList, r.d.agent.TemplateList)
	Bind(r, protocol.OpAgentTemplateInstall, r.d.agent.TemplateInstall)
	BindOut(r, protocol.OpSkillList, r.d.agent.SkillList)
	Bind(r, protocol.OpSkillCreate, r.d.agent.SkillCreate)
	Bind(r, protocol.OpSkillUpdate, r.d.agent.SkillUpdate)
	BindInVoid(r, protocol.OpSkillDelete, func(ctx context.Context, req protocol.SkillDeleteInput) *protocol.ApiError {
		return r.d.agent.SkillDelete(ctx, req.Id)
	})
	BindOut(r, protocol.OpRuntimeList, r.d.agent.RuntimeList)
	Bind(r, protocol.OpRuntimeRefresh, func(ctx context.Context, req protocol.RuntimeRefreshInput) (protocol.RuntimeInfo, *protocol.ApiError) {
		return r.d.agent.RuntimeRefresh(ctx, req.Id)
	})
	Bind(r, protocol.OpRuntimeInstall, func(ctx context.Context, req protocol.RuntimeLifecycleInput) (protocol.RuntimeInstallResult, *protocol.ApiError) {
		return r.d.agent.RuntimeInstall(ctx, req.Id)
	})
	Bind(r, protocol.OpRuntimeUpgrade, func(ctx context.Context, req protocol.RuntimeLifecycleInput) (protocol.RuntimeUpgradeResult, *protocol.ApiError) {
		return r.d.agent.RuntimeUpgrade(ctx, req.Id)
	})
	Bind(r, protocol.OpRuntimeAuthLogin, r.d.agent.RuntimeAuthLogin)
	Bind(r, protocol.OpRuntimeAuthLogout, func(ctx context.Context, req protocol.RuntimeLifecycleInput) (protocol.RuntimeAuthLogoutResult, *protocol.ApiError) {
		return r.d.agent.RuntimeAuthLogout(ctx, req.Id)
	})
	Bind(r, protocol.OpRuntimeSettingUpdate, r.d.agent.RuntimeSettingUpdate)
	BindPure(r, protocol.OpRuntimeMcpList, r.d.agent.McpList)
	Bind(r, protocol.OpRuntimeMcpInstall, r.d.agent.McpInstall)
	Bind(r, protocol.OpRuntimeMcpUninstall, r.d.agent.McpUninstall)
	Bind(r, protocol.OpRuntimeMcpServerList, r.d.agent.McpServerList)
	Bind(r, protocol.OpRuntimeMcpServerSave, r.d.agent.McpServerSave)
	Bind(r, protocol.OpRuntimeMcpServerToggle, r.d.agent.McpServerToggle)
	Bind(r, protocol.OpRuntimeMcpServerRemove, r.d.agent.McpServerRemove)
	Bind(r, protocol.OpMemoryList, r.d.agent.MemoryList)
	Bind(r, protocol.OpMemoryRecall, r.d.agent.MemoryRecall)
	Bind(r, protocol.OpMemoryCreate, r.d.agent.MemoryCreate)
	Bind(r, protocol.OpMemorySearch, r.d.agent.MemorySearch)
	BindInVoid(r, protocol.OpMemoryDelete, r.d.agent.MemoryDelete)
	Bind(r, protocol.OpMemoryPreviewDelete, r.d.agent.MemoryPreviewDelete)
	BindOut(r, protocol.OpMachineList, r.d.agent.MachineList)
	Bind(r, protocol.OpMachineExec, r.d.agent.MachineExec)

	// ── Repo / GitHub / Project ──────────────────────────────────────────────
	BindOut(r, protocol.OpGithubGet, func(context.Context) protocol.GitHubStatus { return r.d.repo.GitHubGet() })
	BindOut(r, protocol.OpGithubRefresh, r.d.repo.GitHubRefresh)
	BindOut(r, protocol.OpRepoList, r.d.repo.List)
	BindPure(r, protocol.OpRepoValidate, func(_ context.Context, req protocol.NewRepo) protocol.Validation {
		return r.d.repo.Validate(req)
	})
	Bind(r, protocol.OpRepoCreate, r.d.repo.Create)
	Bind(r, protocol.OpRepoMount, r.d.repo.Mount)
	BindInVoid(r, protocol.OpRepoUnmount, func(ctx context.Context, req protocol.RepoUnmountInput) *protocol.ApiError {
		return r.d.repo.Unmount(ctx, req.Id)
	})
	Bind(r, protocol.OpRepoTemplateList, func(ctx context.Context, req protocol.RepoTemplateListInput) (protocol.RepoTemplates, *protocol.ApiError) {
		return r.d.repo.Templates(ctx, req.Id)
	})
	BindOut(r, protocol.OpProjectList, r.d.project.List)
	Bind(r, protocol.OpProjectCreate, r.d.project.Create)
	Bind(r, protocol.OpProjectUpdate, r.d.project.Update)
	BindInVoid(r, protocol.OpProjectDelete, func(ctx context.Context, req protocol.ProjectDeleteInput) *protocol.ApiError {
		return r.d.project.Delete(ctx, req.Id)
	})
	Bind(r, protocol.OpComputerKillSwitch, r.d.computer.KillSwitch)

	// ── Sessions ─────────────────────────────────────────────────────────────
	BindInVoid(r, protocol.OpSessionStop, func(ctx context.Context, req protocol.SessionStopInput) *protocol.ApiError {
		return r.d.agent.SessionStop(ctx, req.Id)
	})
	BindPure(r, protocol.OpSessionList, r.d.agent.SessionList)
	Bind(r, protocol.OpSessionGet, func(ctx context.Context, req protocol.SessionGetInput) (protocol.Session, *protocol.ApiError) {
		return r.d.agent.SessionGet(ctx, req.Id)
	})
	Bind(r, protocol.OpSessionEventList, r.d.agent.SessionEventList)
	Bind(r, protocol.OpSessionOpenWorkspace, r.d.agent.SessionOpenWorkspace)
	BindInVoid(r, protocol.OpSessionCloseWorkspace, func(ctx context.Context, req protocol.SessionCloseWorkspaceInput) *protocol.ApiError {
		return r.d.agent.SessionCloseWorkspace(ctx, req.Id)
	})
	Bind(r, protocol.OpSessionSend, func(ctx context.Context, req protocol.SessionSendInput) (protocol.Session, *protocol.ApiError) {
		if err := r.d.agent.SessionSend(ctx, req); err != nil {
			return protocol.Session{}, err
		}
		return r.d.agent.SessionGet(ctx, req.Id)
	})
	BindInVoid(r, protocol.OpSessionRespondPermission, r.d.agent.SessionRespondPermission)
	BindInVoid(r, protocol.OpSessionRespondInteraction, r.d.agent.SessionRespondInteraction)
	Bind(r, protocol.OpSessionSetConfig, func(ctx context.Context, req protocol.SessionSetConfigInput) (protocol.SessionWorkspace, *protocol.ApiError) {
		return r.d.agent.SessionSetConfigWorkspace(ctx, req)
	})
	Bind(r, protocol.OpSessionChildTranscript, r.d.agent.SessionChildTranscript)
	Bind(r, protocol.OpSessionCompact, func(ctx context.Context, req protocol.SessionCompactInput) (protocol.SessionCompactResult, *protocol.ApiError) {
		return r.d.agent.SessionCompact(ctx, req.Id)
	})
	Bind(r, protocol.OpSessionEvalCreate, r.d.agent.SessionEvalCreate)
	BindPure(r, protocol.OpSessionApprovalList, r.d.agent.SessionApprovalList)
	BindInVoid(r, protocol.OpSessionApprovalResolve, r.d.agent.SessionApprovalResolve)
	Bind(r, protocol.OpSessionCrew, r.d.agent.SessionCrew)
	Bind(r, protocol.OpSessionCrewSend, r.d.agent.SessionCrewSend)
	Bind(r, protocol.OpSessionCrewStop, r.d.agent.SessionCrewStop)

	// ── Issues ───────────────────────────────────────────────────────────────
	Bind(r, protocol.OpIssueCommentList, func(ctx context.Context, req protocol.IssueCommentListInput) ([]protocol.IssueComment, *protocol.ApiError) {
		return r.d.issue.CommentList(ctx, req.Id)
	})
	Bind(r, protocol.OpIssueCommentCreate, r.d.issue.CommentCreate)
	BindInVoid(r, protocol.OpIssueCommentDelete, func(ctx context.Context, req protocol.IssueCommentDeleteInput) *protocol.ApiError {
		return r.d.issue.CommentDelete(ctx, req.Id, req.CommentId)
	})
	Bind(r, protocol.OpIssueDiffGet, func(ctx context.Context, req protocol.IssueDiffGetInput) (protocol.Changes, *protocol.ApiError) {
		return r.d.issue.Diff(ctx, req.Id)
	})
	BindOut(r, protocol.OpIssueHistoryList, r.d.issue.HistoryList)
	BindPure(r, protocol.OpIssueList, r.d.issue.List)
	Bind(r, protocol.OpIssueReview, r.d.issue.Review)
	Bind(r, protocol.OpIssueGet, func(ctx context.Context, req protocol.IssueGetInput) (protocol.Issue, *protocol.ApiError) {
		return r.d.issue.Get(ctx, req.Id)
	})
	Bind(r, protocol.OpIssueTimelineGet, func(ctx context.Context, req protocol.IssueTimelineGetInput) (protocol.IssueTimeline, *protocol.ApiError) {
		return r.d.issue.Timeline(ctx, req.Id)
	})
	Bind(r, protocol.OpIssueCreate, r.d.issue.Create)
	Bind(r, protocol.OpIssueUpdate, r.d.issue.Update)
	BindInVoid(r, protocol.OpIssueDelete, func(ctx context.Context, req protocol.IssueDeleteInput) *protocol.ApiError {
		return r.d.issue.Delete(ctx, req.Id)
	})
	Bind(r, protocol.OpIssuePreviewDelete, func(ctx context.Context, req protocol.IssueDeleteInput) (protocol.Preview, *protocol.ApiError) {
		return r.d.issue.PreviewDelete(ctx, req.Id)
	})
	Bind(r, protocol.OpIssueStatusUpdate, r.d.issue.UpdateStatus)
	Bind(r, protocol.OpIssueStatusPreviewUpdate, r.d.issue.PreviewStatusUpdate)
	BindPure(r, protocol.OpIssueRetroGet, func(ctx context.Context, req protocol.IssueRetroGetInput) protocol.IssueRetroReport {
		win := protocol.RetroWindowDays7
		if req.Window != nil {
			win = *req.Window
		}
		return r.d.issue.Retro(ctx, win)
	})
	BindPure(r, protocol.OpIssueDigestGet, func(ctx context.Context, _ protocol.IssueDigestGetInput) protocol.MorningDigest {
		return r.d.issue.Digest(ctx)
	})
	BindOut(r, protocol.OpIssueTriageList, r.d.issue.TriageList)
	Bind(r, protocol.OpIssueTriageSuggest, r.d.issue.TriageSuggest)
	Bind(r, protocol.OpIssueTriageConfirm, func(ctx context.Context, req protocol.BacklogTriageConfirmInput) (protocol.AppliedIssue, *protocol.ApiError) {
		return r.d.issue.TriageConfirm(ctx, req.Id)
	})
	BindInVoid(r, protocol.OpIssueTriageDismiss, func(ctx context.Context, req protocol.BacklogTriageDismissInput) *protocol.ApiError {
		return r.d.issue.TriageDismiss(ctx, req.Id)
	})

	// ── Crons / Channels / Connectors ────────────────────────────────────────
	Bind(r, protocol.OpCronCreate, r.d.cron.Create)
	BindOut(r, protocol.OpCronList, r.d.cron.List)
	BindInVoid(r, protocol.OpCronUpdate, r.d.cron.Update)
	BindInVoid(r, protocol.OpCronDelete, func(ctx context.Context, req protocol.CronDeleteInput) *protocol.ApiError {
		return r.d.cron.Delete(ctx, req.Id)
	})
	BindInVoid(r, protocol.OpChannelMessageSend, func(ctx context.Context, req protocol.SayRequest) *protocol.ApiError {
		_, err := r.d.channel.Send(ctx, req)
		return err
	})
	Bind(r, protocol.OpChannelCreate, r.d.channel.Create)
	BindInVoid(r, protocol.OpChannelUpdate, r.d.channel.Update)
	Bind(r, protocol.OpChannelMessageList, r.d.channel.MessageList)
	BindInVoid(r, protocol.OpChannelMarkRead, r.d.channel.MarkRead)
	Bind(r, protocol.OpChannelMessageUpdate, r.d.channel.MessageUpdate)
	BindInVoid(r, protocol.OpChannelMessageDelete, func(ctx context.Context, req protocol.ChannelMessageDeleteInput) *protocol.ApiError {
		return r.d.channel.MessageDelete(ctx, req.Id)
	})
	BindPure(r, protocol.OpChannelMessageSearch, r.d.channel.MessageSearch)
	Bind(r, protocol.OpChannelReactionSet, r.d.channel.ReactionSet)
	Bind(r, protocol.OpChannelPinSet, r.d.channel.PinSet)
	Bind(r, protocol.OpChannelPinList, func(ctx context.Context, req protocol.ChannelPinListInput) ([]protocol.ChatMessage, *protocol.ApiError) {
		return r.d.channel.PinList(ctx, req.Id)
	})
	Bind(r, protocol.OpChannelThreadCreate, r.d.channel.ThreadCreate)
	BindInVoid(r, protocol.OpChannelArchiveSet, r.d.channel.ArchiveSet)
	BindInVoid(r, protocol.OpChannelDelete, func(ctx context.Context, req protocol.ChannelPinListInput) *protocol.ApiError {
		return r.d.channel.Delete(ctx, req.Id)
	})
	Bind(r, protocol.OpChannelPreviewDelete, func(ctx context.Context, req protocol.ChannelPinListInput) (protocol.Preview, *protocol.ApiError) {
		return r.d.channel.PreviewDelete(ctx, req.Id)
	})
	Bind(r, protocol.OpChannelDirectCreate, r.d.channel.DirectCreate)
	BindInVoid(r, protocol.OpChannelNotifySet, r.d.channel.NotifySet)
	BindInVoid(r, protocol.OpChannelMarkUnread, r.d.channel.MarkUnread)
	BindOut(r, protocol.OpChannelList, r.d.channel.List)
	BindOut(r, protocol.OpChannelUnreadList, r.d.channel.UnreadList)
	BindInVoid(r, protocol.OpChannelMemberAdd, r.d.channel.MemberAdd)
	BindInVoid(r, protocol.OpChannelMemberRemove, r.d.channel.MemberRemove)
	Bind(r, protocol.OpConnectorLogin, r.d.connector.Login)
	Bind(r, protocol.OpConnectorVerify, r.d.connector.Verify)
	Bind(r, protocol.OpConnectorLogout, r.d.connector.Logout)
	Bind(r, protocol.OpConnectorChannelSet, r.d.connector.SetChannel)
	Bind(r, protocol.OpConnectorOutboxClear, r.d.connector.ClearOutbox)

	// ── Media / Library / Attachments / Voice ────────────────────────────────
	Bind(r, protocol.OpMediaDialogueCreate, r.d.media.DialogueCreate)
	Bind(r, protocol.OpMediaVoiceDesignCreate, r.d.media.VoiceDesignCreate)
	Bind(r, protocol.OpMediaCloneCreate, r.d.media.CloneCreate)
	Bind(r, protocol.OpMediaTranscriptionCreate, r.d.media.TranscriptionCreate)
	Bind(r, protocol.OpMediaAudioResume, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
		return r.d.media.AudioResume(ctx, req.Id)
	})
	Bind(r, protocol.OpMediaAudioPreviewCleanup, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.Preview, *protocol.ApiError) {
		return r.d.media.AudioPreviewCleanup(ctx, req.Id)
	})
	Bind(r, protocol.OpMediaAudioCleanup, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
		return r.d.media.AudioCleanup(ctx, req.Id)
	})
	Bind(r, protocol.OpMediaInputCreate, r.d.media.InputCreate)
	Bind(r, protocol.OpMediaInputAdopt, func(ctx context.Context, req protocol.MediaInputAdoptInput) (protocol.MediaInput, *protocol.ApiError) {
		return r.d.media.InputAdopt(ctx, req.Attachment)
	})
	BindOut(r, protocol.OpMediaInputList, r.d.media.InputList)
	BindInVoid(r, protocol.OpMediaInputDelete, func(ctx context.Context, req protocol.MediaJobRequest) *protocol.ApiError {
		return r.d.media.InputDelete(ctx, req.Id)
	})
	BindCaller(r, protocol.OpMediaImageCreate, func(ctx context.Context, caller gateway.CallerContext, req protocol.MediaImageRequest) (protocol.MediaImageJob, *protocol.ApiError) {
		return r.d.media.ImageCreateWithSource(ctx, req, r.mediaSourceFromCaller(ctx, caller))
	})
	Bind(r, protocol.OpMediaUnderstandingCreate, r.d.media.UnderstandingCreate)
	Bind(r, protocol.OpMediaUnderstandingAuthorize, r.d.media.UnderstandingAuthorize)
	Bind(r, protocol.OpMediaUnderstandingStart, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
		return r.d.media.UnderstandingStart(ctx, req.Id)
	})
	BindCaller(r, protocol.OpMediaSpeechCreate, func(ctx context.Context, caller gateway.CallerContext, req protocol.MediaSpeechRequest) (protocol.MediaSpeechJob, *protocol.ApiError) {
		return r.d.media.SpeechCreateWithSource(ctx, req, r.mediaSourceFromCaller(ctx, caller))
	})
	Bind(r, protocol.OpMediaSpeechResume, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaSpeechJob, *protocol.ApiError) {
		return r.d.media.SpeechResume(ctx, req.Id)
	})
	Bind(r, protocol.OpMediaUnderstandingCleanup, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
		return r.d.media.UnderstandingCleanup(ctx, req.Id)
	})
	Bind(r, protocol.OpMediaJobGet, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaJob, *protocol.ApiError) {
		return r.d.media.JobGet(ctx, req.Id)
	})
	Bind(r, protocol.OpMediaJobCancel, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaJob, *protocol.ApiError) {
		return r.d.media.JobCancel(ctx, req.Id)
	})
	Bind(r, protocol.OpMediaJobPreviewRelease, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.Preview, *protocol.ApiError) {
		return r.d.media.JobPreviewRelease(ctx, req.Id)
	})
	Bind(r, protocol.OpMediaJobRelease, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaJob, *protocol.ApiError) {
		return r.d.media.JobRelease(ctx, req.Id)
	})
	Bind(r, protocol.OpMediaJobDownload, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaJob, *protocol.ApiError) {
		return r.d.media.JobDownload(ctx, req.Id)
	})
	BindOut(r, protocol.OpMediaJobList, r.d.media.JobList)
	Bind(r, protocol.OpLibraryItemList, r.d.media.LibraryList)
	Bind(r, protocol.OpLibraryItemAdd, r.d.media.LibraryAdd)
	BindInVoid(r, protocol.OpLibraryItemDelete, func(ctx context.Context, req protocol.LibraryItemDeleteInput) *protocol.ApiError {
		return r.d.media.LibraryDelete(ctx, req.Id)
	})
	Bind(r, protocol.OpAttachmentCreate, r.d.media.AttachmentCreate)
	Bind(r, protocol.OpAttachmentImportPath, r.d.media.AttachmentImportPath)
	BindOutErr(r, protocol.OpVoiceMossVerify, r.d.voice.VerifyMoss)
	Bind(r, protocol.OpVoiceCallStart, r.d.voice.StartCall)
	Bind(r, protocol.OpVoiceCallStop, r.d.voice.StopCall)
	Bind(r, protocol.OpVoiceCallMute, r.d.voice.MuteCall)
	Bind(r, protocol.OpVoiceCallSay, r.d.voice.SayCall)
	BindOut(r, protocol.OpVoiceCallState, func(_ context.Context) protocol.VoiceCallStatus {
		return r.d.voice.CallStatus()
	})

	// ── Notes & Entity Links ─────────────────────────────────────────────────
	Bind(r, protocol.OpNoteList, r.d.note.List)
	Bind(r, protocol.OpNoteGet, func(ctx context.Context, req protocol.NoteGetInput) (protocol.Note, *protocol.ApiError) {
		return r.d.note.Get(ctx, req.ID)
	})
	Bind(r, protocol.OpNoteContentGet, r.d.note.ContentGet)
	Bind(r, protocol.OpNoteCreate, r.d.note.Create)
	Bind(r, protocol.OpNoteVersionCreate, r.d.note.VersionCreate)
	Bind(r, protocol.OpNoteUpdate, r.d.note.Update)
	BindInVoid(r, protocol.OpNoteDelete, func(ctx context.Context, req protocol.NoteDeleteInput) *protocol.ApiError {
		return r.d.note.Delete(ctx, req.ID)
	})
	Bind(r, protocol.OpNoteTreeMove, r.d.note.TreeMove)
	Bind(r, protocol.OpNoteLinkList, r.d.note.EntityLinkList)
	Bind(r, protocol.OpNoteDocView, r.d.note.DocView)
	Bind(r, protocol.OpNoteDocAppendBlock, r.d.note.DocAppendBlock)
	Bind(r, protocol.OpNoteDocApplyOps, r.d.note.DocApplyOps)
	Bind(r, protocol.OpNoteCanvasApplyTemplate, r.d.note.CanvasApplyTemplate)
	Bind(r, protocol.OpNoteBaseView, r.d.note.BaseView)
	Bind(r, protocol.OpNoteAnnotationUpsert, r.d.note.AnnotationUpsert)
	BindOut(r, protocol.OpNoteTypeList, r.d.note.TypeList)
	Bind(r, protocol.OpNoteTypeRead, r.d.note.TypeRead)
	Bind(r, protocol.OpNoteFileList, r.d.note.FileList)
	Bind(r, protocol.OpNoteFileGet, r.d.note.FileGet)
	Bind(r, protocol.OpNoteFileWrite, r.d.note.FileWrite)
	Bind(r, protocol.OpNoteFileDelete, r.d.note.FileDelete)
	Bind(r, protocol.OpNoteSuggestionList, func(ctx context.Context, req protocol.NoteSuggestionListInput) ([]protocol.Suggestion, *protocol.ApiError) {
		return r.d.note.SuggestionList(ctx, req.ID)
	})
	Bind(r, protocol.OpNoteSuggestionCreate, r.d.note.SuggestionCreate)
	Bind(r, protocol.OpNoteSuggestionAccept, r.d.note.SuggestionAccept)
	Bind(r, protocol.OpNoteSuggestionReject, r.d.note.SuggestionReject)
	Bind(r, protocol.OpNoteCommentList, r.d.note.CommentList)
	Bind(r, protocol.OpNoteCommentCreate, r.d.note.CommentCreate)
	Bind(r, protocol.OpNoteCommentReply, r.d.note.CommentReply)
	Bind(r, protocol.OpNoteCommentResolve, r.d.note.CommentResolve)
	BindInVoid(r, protocol.OpNoteCommentDelete, r.d.note.CommentDelete)
	Bind(r, protocol.OpNotePresenceList, r.d.note.PresenceList)
	BindInVoid(r, protocol.OpNotePresenceUpdate, r.d.note.PresenceUpdate)
	Bind(r, protocol.OpNoteHistoryList, r.d.note.HistoryList)
	Bind(r, protocol.OpNoteHistoryPreview, r.d.note.HistoryPreview)
	Bind(r, protocol.OpNoteHistoryRestore, r.d.note.HistoryRestore)
	Bind(r, protocol.OpNoteHistoryFork, r.d.note.HistoryFork)
	Bind(r, protocol.OpNoteHistoryUndoOrigin, r.d.note.HistoryUndoOrigin)
	Bind(r, protocol.OpNoteHistoryCompact, r.d.note.HistoryCompact)
	Bind(r, protocol.OpNoteCoverSet, r.d.note.CoverSet)
	Bind(r, protocol.OpNoteAssetImport, r.d.note.AssetImport)
	Bind(r, protocol.OpNoteExportHtml, r.d.note.ExportHtml)
	Bind(r, protocol.OpNoteEmbedUnfurl, r.d.note.EmbedUnfurl)

	// ── Provider / Setting / Health / Debug / Remote / Game / Auth / User ───
	BindOut(r, protocol.OpProviderGet, func(context.Context) protocol.ProviderStatus { return r.d.provider.Get() })
	Bind(r, protocol.OpProviderUpdate, r.d.coord.UpdateProvider)
	Bind(r, protocol.OpProviderVerify, r.d.coord.VerifyProvider)
	Bind(r, protocol.OpProviderVoiceList, r.d.provider.ListVoices)
	BindOut(r, protocol.OpSettingGet, func(context.Context) protocol.SettingsStatus { return r.d.setting.Get() })
	BindPure(r, protocol.OpSettingValidate, func(_ context.Context, req protocol.SettingsUpdate) protocol.Validation {
		return r.d.setting.Validate(req)
	})
	Bind(r, protocol.OpSettingUpdate, r.d.coord.UpdateSettings)
	BindOut(r, protocol.OpServerHealthGet, func(context.Context) protocol.Health {
		return protocol.Health{Ok: true, Version: r.d.store.Version}
	})
	BindOutErr(r, debugproto.OpDebugSnapshot, r.d.debug.Snapshot)
	BindOutErr(r, debugproto.OpDebugTrajectoryList, r.d.debug.TrajectoryList)
	Bind(r, debugproto.OpDebugTrajectoryGet, r.d.debug.TrajectoryGet)
	Bind(r, debugproto.OpDebugTrajectoryExport, r.d.debug.TrajectoryExport)
	Bind(r, debugproto.OpDebugOverrideSet, func(_ context.Context, req debugproto.DebugOverrideConfig) (debugproto.DebugOverrideConfig, *protocol.ApiError) {
		return r.d.debug.OverrideSet(req)
	})
	BindOutErr(r, debugproto.OpDebugBundleExport, r.d.debug.BundleExport)
	BindOut(r, protocol.OpRemoteStatus, r.d.remote.Status)
	BindCaller(r, protocol.OpRemoteEnable, r.d.remote.Enable)
	BindCallerOut(r, protocol.OpRemoteDisable, r.d.remote.Disable)
	BindCallerOut(r, protocol.OpRemotePairCreate, r.d.remote.CreatePairCode)
	BindCaller(r, protocol.OpRemotePairExchange, r.d.remote.ExchangePairCode)
	BindCallerVoid(r, protocol.OpRemoteDeviceRevoke, r.d.remote.RevokeDevice)
	BindCallerOut(r, protocol.OpRemoteDeviceRotate, r.d.remote.RotateDeviceToken)
	BindCaller(r, protocol.OpRemoteMediaSign, r.d.remote.SignMedia)
	BindCallerOut(r, protocol.OpRemoteWhoami, r.remoteWhoamiWithUser)
	BindOut(r, protocol.OpGameShopList, func(context.Context) protocol.FarmShopView { return r.d.game.ShopList() })
	Bind(r, protocol.OpGameShopBuy, r.d.game.ShopBuy)
	BindOutErr(r, protocol.OpAuthStatus, r.d.user.AuthStatus)
	Bind(r, protocol.OpAuthBootstrap, r.d.user.Bootstrap)
	Bind(r, protocol.OpAuthLogin, r.d.user.Login)
	Bind(r, protocol.OpAuthRegister, r.d.user.Register)
	BindVoidErr(r, protocol.OpAuthLogout, r.d.user.Logout)
	BindInVoid(r, protocol.OpAuthPasswordChange, r.d.user.ChangePassword)
	BindOutErr(r, protocol.OpAuthTokenList, r.d.user.TokenList)
	Bind(r, protocol.OpAuthTokenCreate, r.d.user.TokenCreate)
	BindInVoid(r, protocol.OpAuthTokenRevoke, func(ctx context.Context, req protocol.UserTokenRevokeRequest) *protocol.ApiError {
		return r.d.user.TokenRevoke(ctx, req.Id)
	})
	BindOutErr(r, protocol.OpUserMe, r.d.user.Me)
	BindOutErr(r, protocol.OpUserList, r.d.user.List)
	Bind(r, protocol.OpUserCreate, r.d.user.Create)
	Bind(r, protocol.OpUserUpdate, r.d.user.Update)
	Bind(r, protocol.OpUserProfileUpdate, r.d.user.UpdateProfile)
	Bind(r, protocol.OpUserInviteCreate, r.d.user.InviteCreate)
	BindOutErr(r, protocol.OpUserInviteList, r.d.user.InviteList)
	BindInVoid(r, protocol.OpUserInviteRevoke, func(ctx context.Context, req protocol.UserInviteRevokeRequest) *protocol.ApiError {
		return r.d.user.InviteRevoke(ctx, req.Code)
	})

	for _, id := range protocol.AllEndpointIds {
		if r.handlers[id].callJSON == nil {
			panic(fmt.Sprintf("server: router missing handler binding for %s (%d)", id.Op(), id))
		}
	}
}
