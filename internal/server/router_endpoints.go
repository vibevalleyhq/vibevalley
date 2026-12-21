package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	debugproto "vibevalley.dev/vibevalley/internal/protocol/debug"
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

type endpointBinding struct {
	callJSON   func(context.Context, gateway.CallerContext, json.RawMessage) (json.RawMessage, *protocol.ApiError)
	callDirect func(context.Context, gateway.CallerContext, any) (any, *protocol.ApiError, bool)
}

func bindEndpoint[Req, Resp any](
	r *Router,
	d protocol.Descriptor[Req, Resp],
	fn func(context.Context, gateway.CallerContext, Req) (Resp, *protocol.ApiError),
) {
	id := d.ID()
	spec := d.Spec()
	noIn := spec.NoInput
	noOut := spec.NoOutput

	binding := endpointBinding{
		callJSON: func(ctx context.Context, caller gateway.CallerContext, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			var req Req
			if !noIn {
				var err *protocol.ApiError
				req, err = gateway.DecodeInput[Req](payload)
				if err != nil {
					return nil, err
				}
			}
			out, apiErr := fn(ctx, caller, req)
			if noOut {
				return nil, apiErr
			}
			return encodePair(out, apiErr)
		},
	}

	if isDirectEndpoint(id) {
		binding.callDirect = func(ctx context.Context, caller gateway.CallerContext, raw any) (any, *protocol.ApiError, bool) {
			var req Req
			if !noIn {
				var ok bool
				req, ok = directArg[Req](raw)
				if !ok {
					return nil, nil, false
				}
			}
			out, apiErr := fn(ctx, caller, req)
			if noOut {
				return nil, apiErr, true
			}
			return out, apiErr, true
		}
	}

	r.handlers[id] = binding
}

// Bind registers a typed input->output endpoint handler locked to d's Req and Resp types.
func Bind[Req, Resp any](r *Router, d protocol.Descriptor[Req, Resp], fn func(context.Context, Req) (Resp, *protocol.ApiError)) {
	bindEndpoint(r, d, func(ctx context.Context, _ gateway.CallerContext, req Req) (Resp, *protocol.ApiError) {
		return fn(ctx, req)
	})
}

// BindOut registers a no-input endpoint handler locked to d's compile-time Resp type.
func BindOut[Resp any](r *Router, d protocol.Descriptor[protocol.NoInput, Resp], fn func(context.Context) (Resp, *protocol.ApiError)) {
	bindEndpoint(r, d, func(ctx context.Context, _ gateway.CallerContext, _ protocol.NoInput) (Resp, *protocol.ApiError) {
		return fn(ctx)
	})
}

// BindVoid registers a void endpoint handler locked to d's Req type and NoOutput.
func BindVoid[Req any](r *Router, d protocol.Descriptor[Req, protocol.NoOutput], fn func(context.Context, Req) *protocol.ApiError) {
	bindEndpoint(r, d, func(ctx context.Context, _ gateway.CallerContext, req Req) (protocol.NoOutput, *protocol.ApiError) {
		return protocol.NoOutput{}, fn(ctx, req)
	})
}

// BindCaller registers a caller-aware typed endpoint handler locked to d's Req and Resp types.
func BindCaller[Req, Resp any](r *Router, d protocol.Descriptor[Req, Resp], fn func(context.Context, gateway.CallerContext, Req) (Resp, *protocol.ApiError)) {
	bindEndpoint(r, d, fn)
}

func infallible[Resp any](fn func(context.Context) Resp) func(context.Context) (Resp, *protocol.ApiError) {
	return func(ctx context.Context) (Resp, *protocol.ApiError) {
		return fn(ctx), nil
	}
}

func infallibleIn[Req, Resp any](fn func(context.Context, Req) Resp) func(context.Context, Req) (Resp, *protocol.ApiError) {
	return func(ctx context.Context, req Req) (Resp, *protocol.ApiError) {
		return fn(ctx, req), nil
	}
}

func (r *Router) registerEndpoints() {
	r.handlers = make([]endpointBinding, len(protocol.AllEndpointIds))

	// ── Agent / Skill / Runtime / Memory / Machine ───────────────────────────
	BindOut(r, protocol.OpAgentList, infallible(r.d.agent.List))
	Bind(r, protocol.OpAgentValidate, infallibleIn(r.d.agent.Validate))
	Bind(r, protocol.OpAgentCreate, func(ctx context.Context, req protocol.Agent) (protocol.Agent, *protocol.ApiError) {
		ag, err := r.d.agent.Create(ctx, req)
		if err == nil && ag.Enabled && r.d.channel != nil {
			r.d.channel.SeedDefaultChannelAgents(ctx, []protocol.Agent{ag})
		}
		return ag, err
	})
	Bind(r, protocol.OpAgentUpdate, func(ctx context.Context, req protocol.Agent) (protocol.Agent, *protocol.ApiError) {
		ag, err := r.d.agent.Update(ctx, req)
		if err == nil && ag.Enabled && r.d.channel != nil {
			r.d.channel.SeedDefaultChannelAgents(ctx, []protocol.Agent{ag})
		}
		return ag, err
	})
	BindVoid(r, protocol.OpAgentDelete, func(ctx context.Context, req protocol.AgentDeleteInput) *protocol.ApiError {
		err := r.d.agent.Delete(ctx, req.Id)
		if err == nil && r.d.channel != nil {
			r.d.channel.RemoveDeletedAgent(ctx, req.Id)
		}
		return err
	})
	BindOut(r, protocol.OpAgentTemplateList, infallible(r.d.agent.TemplateList))
	Bind(r, protocol.OpAgentTemplateInstall, func(ctx context.Context, req protocol.AgentTemplateInstallInput) (protocol.Agent, *protocol.ApiError) {
		ag, err := r.d.agent.TemplateInstall(ctx, req)
		if err == nil && ag.Enabled && r.d.channel != nil {
			r.d.channel.SeedDefaultChannelAgents(ctx, []protocol.Agent{ag})
		}
		return ag, err
	})
	BindOut(r, protocol.OpSkillList, infallible(r.d.agent.SkillList))
	Bind(r, protocol.OpSkillCreate, r.d.agent.SkillCreate)
	Bind(r, protocol.OpSkillUpdate, r.d.agent.SkillUpdate)
	BindVoid(r, protocol.OpSkillDelete, func(ctx context.Context, req protocol.SkillDeleteInput) *protocol.ApiError {
		return r.d.agent.SkillDelete(ctx, req.Id)
	})
	BindOut(r, protocol.OpRuntimeList, infallible(r.d.agent.RuntimeList))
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
	Bind(r, protocol.OpRuntimeMcpList, infallibleIn(r.d.agent.McpList))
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
	BindVoid(r, protocol.OpMemoryDelete, r.d.agent.MemoryDelete)
	Bind(r, protocol.OpMemoryPreviewDelete, r.d.agent.MemoryPreviewDelete)
	BindOut(r, protocol.OpMachineList, infallible(r.d.agent.MachineList))
	Bind(r, protocol.OpMachineExec, r.d.agent.MachineExec)

	// ── Repo / GitHub / Project ──────────────────────────────────────────────
	BindOut(r, protocol.OpGithubGet, func(context.Context) (protocol.GitHubStatus, *protocol.ApiError) {
		return r.d.repo.GitHubGet(), nil
	})
	BindOut(r, protocol.OpGithubRefresh, infallible(r.d.repo.GitHubRefresh))
	BindOut(r, protocol.OpRepoList, infallible(r.d.repo.List))
	Bind(r, protocol.OpRepoValidate, func(_ context.Context, req protocol.NewRepo) (protocol.Validation, *protocol.ApiError) {
		return r.d.repo.Validate(req), nil
	})
	Bind(r, protocol.OpRepoCreate, r.d.repo.Create)
	Bind(r, protocol.OpRepoMount, r.d.repo.Mount)
	BindVoid(r, protocol.OpRepoUnmount, func(ctx context.Context, req protocol.RepoUnmountInput) *protocol.ApiError {
		return r.d.repo.Unmount(ctx, req.Id)
	})
	Bind(r, protocol.OpRepoTemplateList, func(ctx context.Context, req protocol.RepoTemplateListInput) (protocol.RepoTemplates, *protocol.ApiError) {
		return r.d.repo.Templates(ctx, req.Id)
	})
	BindOut(r, protocol.OpProjectList, infallible(r.d.project.List))
	Bind(r, protocol.OpProjectCreate, r.d.project.Create)
	Bind(r, protocol.OpProjectUpdate, r.d.project.Update)
	BindVoid(r, protocol.OpProjectDelete, func(ctx context.Context, req protocol.ProjectDeleteInput) *protocol.ApiError {
		return r.d.project.Delete(ctx, req.Id)
	})
	Bind(r, protocol.OpComputerKillSwitch, r.d.computer.KillSwitch)

	// ── Sessions ─────────────────────────────────────────────────────────────
	BindVoid(r, protocol.OpSessionStop, func(ctx context.Context, req protocol.SessionStopInput) *protocol.ApiError {
		return r.d.agent.SessionStop(ctx, req.Id)
	})
	Bind(r, protocol.OpSessionList, infallibleIn(r.d.agent.SessionList))
	Bind(r, protocol.OpSessionGet, func(ctx context.Context, req protocol.SessionGetInput) (protocol.Session, *protocol.ApiError) {
		return r.d.agent.SessionGet(ctx, req.Id)
	})
	Bind(r, protocol.OpSessionEventList, r.d.agent.SessionEventList)
	Bind(r, protocol.OpSessionOpenWorkspace, r.d.agent.SessionOpenWorkspace)
	BindVoid(r, protocol.OpSessionCloseWorkspace, func(ctx context.Context, req protocol.SessionCloseWorkspaceInput) *protocol.ApiError {
		return r.d.agent.SessionCloseWorkspace(ctx, req.Id)
	})
	BindVoid(r, protocol.OpSessionArchiveSet, r.d.agent.SessionArchiveSet)
	Bind(r, protocol.OpSessionSend, func(ctx context.Context, req protocol.SessionSendInput) (protocol.Session, *protocol.ApiError) {
		if err := r.d.agent.SessionSend(ctx, req); err != nil {
			return protocol.Session{}, err
		}
		return r.d.agent.SessionGet(ctx, req.Id)
	})
	BindVoid(r, protocol.OpSessionRespondPermission, r.d.agent.SessionRespondPermission)
	BindVoid(r, protocol.OpSessionRespondInteraction, r.d.agent.SessionRespondInteraction)
	Bind(r, protocol.OpSessionSetConfig, func(ctx context.Context, req protocol.SessionSetConfigInput) (protocol.SessionWorkspace, *protocol.ApiError) {
		return r.d.agent.SessionSetConfigWorkspace(ctx, req)
	})
	Bind(r, protocol.OpSessionChildTranscript, r.d.agent.SessionChildTranscript)
	Bind(r, protocol.OpSessionCompact, func(ctx context.Context, req protocol.SessionCompactInput) (protocol.SessionCompactResult, *protocol.ApiError) {
		return r.d.agent.SessionCompact(ctx, req.Id)
	})
	Bind(r, protocol.OpSessionEvalCreate, r.d.agent.SessionEvalCreate)
	Bind(r, protocol.OpSessionApprovalList, infallibleIn(r.d.agent.SessionApprovalList))
	BindVoid(r, protocol.OpSessionApprovalResolve, r.d.agent.SessionApprovalResolve)
	Bind(r, protocol.OpSessionCrew, r.d.agent.SessionCrew)
	Bind(r, protocol.OpSessionCrewSend, r.d.agent.SessionCrewSend)
	Bind(r, protocol.OpSessionCrewStop, r.d.agent.SessionCrewStop)

	// ── Issues ───────────────────────────────────────────────────────────────
	Bind(r, protocol.OpIssueCommentList, func(ctx context.Context, req protocol.IssueCommentListInput) ([]protocol.IssueComment, *protocol.ApiError) {
		return r.d.issue.CommentList(ctx, req.Id)
	})
	Bind(r, protocol.OpIssueCommentCreate, r.d.issue.CommentCreate)
	BindVoid(r, protocol.OpIssueCommentDelete, func(ctx context.Context, req protocol.IssueCommentDeleteInput) *protocol.ApiError {
		return r.d.issue.CommentDelete(ctx, req.Id, req.CommentId)
	})
	Bind(r, protocol.OpIssueDiffGet, func(ctx context.Context, req protocol.IssueDiffGetInput) (protocol.Changes, *protocol.ApiError) {
		return r.d.issue.Diff(ctx, req.Id)
	})
	BindOut(r, protocol.OpIssueHistoryList, infallible(r.d.issue.HistoryList))
	Bind(r, protocol.OpIssueList, infallibleIn(r.d.issue.List))
	Bind(r, protocol.OpIssueReview, r.d.issue.Review)
	Bind(r, protocol.OpIssueGet, func(ctx context.Context, req protocol.IssueGetInput) (protocol.Issue, *protocol.ApiError) {
		return r.d.issue.Get(ctx, req.Id)
	})
	Bind(r, protocol.OpIssueTimelineGet, func(ctx context.Context, req protocol.IssueTimelineGetInput) (protocol.IssueTimeline, *protocol.ApiError) {
		return r.d.issue.Timeline(ctx, req.Id)
	})
	Bind(r, protocol.OpIssueCreate, r.d.issue.Create)
	Bind(r, protocol.OpIssueUpdate, r.d.issue.Update)
	BindVoid(r, protocol.OpIssueDelete, func(ctx context.Context, req protocol.IssueDeleteInput) *protocol.ApiError {
		return r.d.issue.Delete(ctx, req.Id)
	})
	Bind(r, protocol.OpIssuePreviewDelete, func(ctx context.Context, req protocol.IssueDeleteInput) (protocol.Preview, *protocol.ApiError) {
		return r.d.issue.PreviewDelete(ctx, req.Id)
	})
	Bind(r, protocol.OpIssueStatusUpdate, r.d.issue.UpdateStatus)
	Bind(r, protocol.OpIssueStatusPreviewUpdate, r.d.issue.PreviewStatusUpdate)
	Bind(r, protocol.OpIssueRetroGet, func(ctx context.Context, req protocol.IssueRetroGetInput) (protocol.IssueRetroReport, *protocol.ApiError) {
		win := protocol.RetroWindowDays7
		if req.Window != nil {
			win = *req.Window
		}
		return r.d.issue.Retro(ctx, win), nil
	})
	Bind(r, protocol.OpIssueDigestGet, func(ctx context.Context, _ protocol.IssueDigestGetInput) (protocol.MorningDigest, *protocol.ApiError) {
		return r.d.issue.Digest(ctx), nil
	})
	BindOut(r, protocol.OpIssueTriageList, infallible(r.d.issue.TriageList))
	Bind(r, protocol.OpIssueTriageSuggest, r.d.issue.TriageSuggest)
	Bind(r, protocol.OpIssueTriageConfirm, func(ctx context.Context, req protocol.BacklogTriageConfirmInput) (protocol.AppliedIssue, *protocol.ApiError) {
		return r.d.issue.TriageConfirm(ctx, req.Id)
	})
	BindVoid(r, protocol.OpIssueTriageDismiss, func(ctx context.Context, req protocol.BacklogTriageDismissInput) *protocol.ApiError {
		return r.d.issue.TriageDismiss(ctx, req.Id)
	})

	// ── Crons / Channels / Connectors ────────────────────────────────────────
	Bind(r, protocol.OpCronCreate, r.d.cron.Create)
	BindOut(r, protocol.OpCronList, infallible(r.d.cron.List))
	BindVoid(r, protocol.OpCronUpdate, r.d.cron.Update)
	BindVoid(r, protocol.OpCronDelete, func(ctx context.Context, req protocol.CronDeleteInput) *protocol.ApiError {
		return r.d.cron.Delete(ctx, req.Id)
	})
	BindVoid(r, protocol.OpChannelMessageSend, func(ctx context.Context, req protocol.SayRequest) *protocol.ApiError {
		_, err := r.d.channel.Send(ctx, req)
		return err
	})
	Bind(r, protocol.OpChannelCreate, r.d.channel.Create)
	BindVoid(r, protocol.OpChannelUpdate, r.d.channel.Update)
	Bind(r, protocol.OpChannelMessageList, r.d.channel.MessageList)
	BindVoid(r, protocol.OpChannelMarkRead, r.d.channel.MarkRead)
	Bind(r, protocol.OpChannelMessageUpdate, r.d.channel.MessageUpdate)
	BindVoid(r, protocol.OpChannelMessageDelete, func(ctx context.Context, req protocol.ChannelMessageDeleteInput) *protocol.ApiError {
		return r.d.channel.MessageDelete(ctx, req.Id)
	})
	Bind(r, protocol.OpChannelMessageSearch, infallibleIn(r.d.channel.MessageSearch))
	Bind(r, protocol.OpChannelReactionSet, r.d.channel.ReactionSet)
	Bind(r, protocol.OpChannelPinSet, r.d.channel.PinSet)
	Bind(r, protocol.OpChannelPinList, func(ctx context.Context, req protocol.ChannelPinListInput) ([]protocol.ChatMessage, *protocol.ApiError) {
		return r.d.channel.PinList(ctx, req.Id)
	})
	Bind(r, protocol.OpChannelThreadCreate, r.d.channel.ThreadCreate)
	BindVoid(r, protocol.OpChannelArchiveSet, r.d.channel.ArchiveSet)
	BindVoid(r, protocol.OpChannelDelete, func(ctx context.Context, req protocol.ChannelPinListInput) *protocol.ApiError {
		return r.d.channel.Delete(ctx, req.Id)
	})
	Bind(r, protocol.OpChannelPreviewDelete, func(ctx context.Context, req protocol.ChannelPinListInput) (protocol.Preview, *protocol.ApiError) {
		return r.d.channel.PreviewDelete(ctx, req.Id)
	})
	Bind(r, protocol.OpChannelDirectCreate, r.d.channel.DirectCreate)
	BindVoid(r, protocol.OpChannelNotifySet, r.d.channel.NotifySet)
	BindVoid(r, protocol.OpChannelMarkUnread, r.d.channel.MarkUnread)
	BindOut(r, protocol.OpChannelList, infallible(r.d.channel.List))
	BindOut(r, protocol.OpChannelUnreadList, infallible(r.d.channel.UnreadList))
	BindVoid(r, protocol.OpChannelMemberAdd, r.d.channel.MemberAdd)
	BindVoid(r, protocol.OpChannelMemberRemove, r.d.channel.MemberRemove)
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
	BindOut(r, protocol.OpMediaInputList, infallible(r.d.media.InputList))
	BindVoid(r, protocol.OpMediaInputDelete, func(ctx context.Context, req protocol.MediaJobRequest) *protocol.ApiError {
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
	BindOut(r, protocol.OpMediaJobList, infallible(r.d.media.JobList))
	Bind(r, protocol.OpLibraryItemList, r.d.media.LibraryList)
	Bind(r, protocol.OpLibraryItemAdd, r.d.media.LibraryAdd)
	BindVoid(r, protocol.OpLibraryItemDelete, func(ctx context.Context, req protocol.LibraryItemDeleteInput) *protocol.ApiError {
		return r.d.media.LibraryDelete(ctx, req.Id)
	})
	Bind(r, protocol.OpAttachmentCreate, r.d.media.AttachmentCreate)
	Bind(r, protocol.OpAttachmentImportPath, r.d.media.AttachmentImportPath)
	BindOut(r, protocol.OpVoiceMossVerify, r.d.voice.VerifyMoss)
	Bind(r, protocol.OpVoiceCallStart, r.d.voice.StartCall)
	Bind(r, protocol.OpVoiceCallStop, r.d.voice.StopCall)
	Bind(r, protocol.OpVoiceCallMute, r.d.voice.MuteCall)
	Bind(r, protocol.OpVoiceCallSay, r.d.voice.SayCall)
	BindOut(r, protocol.OpVoiceCallState, func(context.Context) (protocol.VoiceCallStatus, *protocol.ApiError) {
		return r.d.voice.CallStatus(), nil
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
	BindVoid(r, protocol.OpNoteDelete, func(ctx context.Context, req protocol.NoteDeleteInput) *protocol.ApiError {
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
	BindOut(r, protocol.OpNoteTypeList, infallible(r.d.note.TypeList))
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
	BindVoid(r, protocol.OpNoteCommentDelete, r.d.note.CommentDelete)
	Bind(r, protocol.OpNotePresenceList, r.d.note.PresenceList)
	BindVoid(r, protocol.OpNotePresenceUpdate, r.d.note.PresenceUpdate)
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
	BindOut(r, protocol.OpProviderGet, func(context.Context) (protocol.ProviderStatus, *protocol.ApiError) {
		return r.d.provider.Get(), nil
	})
	Bind(r, protocol.OpProviderUpdate, r.d.orch.UpdateProvider)
	Bind(r, protocol.OpProviderVerify, r.d.orch.VerifyProvider)
	Bind(r, protocol.OpProviderVoiceList, r.d.provider.ListVoices)
	BindOut(r, protocol.OpSettingGet, func(context.Context) (protocol.SettingsStatus, *protocol.ApiError) {
		return r.d.setting.Get(), nil
	})
	Bind(r, protocol.OpSettingValidate, func(_ context.Context, req protocol.SettingsUpdate) (protocol.Validation, *protocol.ApiError) {
		return r.d.setting.Validate(req), nil
	})
	Bind(r, protocol.OpSettingUpdate, r.d.orch.UpdateSettings)
	BindOut(r, protocol.OpServerHealthGet, func(context.Context) (protocol.Health, *protocol.ApiError) {
		return protocol.Health{Ok: true, Version: r.d.store.Version}, nil
	})
	BindOut(r, debugproto.OpDebugSnapshot, r.d.debug.Snapshot)
	BindOut(r, debugproto.OpDebugTrajectoryList, r.d.debug.TrajectoryList)
	Bind(r, debugproto.OpDebugTrajectoryGet, r.d.debug.TrajectoryGet)
	Bind(r, debugproto.OpDebugTrajectoryExport, r.d.debug.TrajectoryExport)
	Bind(r, debugproto.OpDebugOverrideSet, func(_ context.Context, req debugproto.DebugOverrideConfig) (debugproto.DebugOverrideConfig, *protocol.ApiError) {
		return r.d.debug.OverrideSet(req)
	})
	BindOut(r, debugproto.OpDebugBundleExport, r.d.debug.BundleExport)
	BindOut(r, protocol.OpRemoteStatus, infallible(r.d.remote.Status))
	BindCaller(r, protocol.OpRemoteEnable, r.d.remote.Enable)
	BindCaller(r, protocol.OpRemoteDisable, func(ctx context.Context, caller gateway.CallerContext, _ protocol.NoInput) (protocol.RemoteStatus, *protocol.ApiError) {
		return r.d.remote.Disable(ctx, caller)
	})
	BindCaller(r, protocol.OpRemotePairCreate, func(ctx context.Context, caller gateway.CallerContext, _ protocol.NoInput) (protocol.RemotePairCode, *protocol.ApiError) {
		return r.d.remote.CreatePairCode(ctx, caller)
	})
	BindCaller(r, protocol.OpRemotePairExchange, r.d.remote.ExchangePairCode)
	BindCaller(r, protocol.OpRemoteDeviceRevoke, func(ctx context.Context, caller gateway.CallerContext, req protocol.RemoteDeviceRevokeRequest) (protocol.NoOutput, *protocol.ApiError) {
		return protocol.NoOutput{}, r.d.remote.RevokeDevice(ctx, caller, req)
	})
	BindCaller(r, protocol.OpRemoteDeviceRotate, func(ctx context.Context, caller gateway.CallerContext, _ protocol.NoInput) (protocol.RemoteDeviceRotateResult, *protocol.ApiError) {
		return r.d.remote.RotateDeviceToken(ctx, caller)
	})
	BindCaller(r, protocol.OpRemoteMediaSign, r.d.remote.SignMedia)
	BindCaller(r, protocol.OpRemoteWhoami, func(ctx context.Context, caller gateway.CallerContext, _ protocol.NoInput) (protocol.RemoteWhoami, *protocol.ApiError) {
		return r.remoteWhoamiWithUser(ctx, caller)
	})
	BindOut(r, protocol.OpGameShopList, func(context.Context) (protocol.FarmShopView, *protocol.ApiError) {
		return r.d.game.ShopList(), nil
	})
	Bind(r, protocol.OpGameShopBuy, r.d.game.ShopBuy)
	BindOut(r, protocol.OpAuthStatus, r.d.user.AuthStatus)
	Bind(r, protocol.OpAuthBootstrap, r.d.user.Bootstrap)
	Bind(r, protocol.OpAuthLogin, r.d.user.Login)
	Bind(r, protocol.OpAuthRegister, r.d.user.Register)
	BindVoid(r, protocol.OpAuthLogout, func(ctx context.Context, _ protocol.NoInput) *protocol.ApiError {
		return r.d.user.Logout(ctx)
	})
	BindVoid(r, protocol.OpAuthPasswordChange, r.d.user.ChangePassword)
	BindOut(r, protocol.OpAuthTokenList, r.d.user.TokenList)
	Bind(r, protocol.OpAuthTokenCreate, r.d.user.TokenCreate)
	BindVoid(r, protocol.OpAuthTokenRevoke, func(ctx context.Context, req protocol.UserTokenRevokeRequest) *protocol.ApiError {
		return r.d.user.TokenRevoke(ctx, req.Id)
	})
	BindOut(r, protocol.OpUserMe, r.d.user.Me)
	BindOut(r, protocol.OpUserList, r.d.user.List)
	Bind(r, protocol.OpUserCreate, r.d.user.Create)
	Bind(r, protocol.OpUserUpdate, r.d.user.Update)
	Bind(r, protocol.OpUserProfileUpdate, r.d.user.UpdateProfile)
	Bind(r, protocol.OpUserInviteCreate, r.d.user.InviteCreate)
	BindOut(r, protocol.OpUserInviteList, r.d.user.InviteList)
	BindVoid(r, protocol.OpUserInviteRevoke, func(ctx context.Context, req protocol.UserInviteRevokeRequest) *protocol.ApiError {
		return r.d.user.InviteRevoke(ctx, req.Code)
	})

	// ── LocalOnly Native File Endpoints ──────────────────────────────────────
	Bind(r, protocol.OpNativeAttachmentFile, func(ctx context.Context, req protocol.AttachmentFileInput) (protocol.AttachmentFile, *protocol.ApiError) {
		mf, err := r.d.media.OpenAttachment(ctx, req.Id)
		if err != nil {
			return protocol.AttachmentFile{}, err
		}
		return protocol.AttachmentFile{
			Path: filepath.Join(env.HomeSubdirAttachments.PathUnder(r.d.store.Home), "attachments", req.Id),
			Type: mf.ContentType,
			Name: req.Id,
		}, nil
	})
	Bind(r, protocol.OpNativeMediaInputFile, func(ctx context.Context, req protocol.MediaInputFileInput) (protocol.AttachmentFile, *protocol.ApiError) {
		mf, err := r.d.media.OpenMediaInput(ctx, req.Id)
		if err != nil {
			return protocol.AttachmentFile{}, err
		}
		return protocol.AttachmentFile{
			Path: r.d.media.MediaInputLocalPath(req.Id),
			Type: mf.ContentType,
			Name: req.Id,
		}, nil
	})
	Bind(r, protocol.OpNativeMediaInputUploadFile, func(ctx context.Context, req protocol.MediaInputUploadFileInput) (protocol.MediaInput, *protocol.ApiError) {
		if strings.TrimSpace(req.Path) == "" {
			return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "path is required")
		}
		f, openErr := os.Open(req.Path)
		if openErr != nil {
			return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeNotFound, openErr.Error())
		}
		defer f.Close()
		raw, apiErr := r.d.media.UploadMediaInput(ctx, req.Id, "application/octet-stream", f)
		if apiErr != nil {
			return protocol.MediaInput{}, apiErr
		}
		var out protocol.MediaInput
		if err := json.Unmarshal(raw, &out); err != nil {
			return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		return out, nil
	})

	for _, id := range protocol.AllEndpointIds {
		if r.handlers[id].callJSON == nil {
			panic(fmt.Sprintf("server: router missing handler binding for %s (%d)", id.Op(), id))
		}
	}
}
