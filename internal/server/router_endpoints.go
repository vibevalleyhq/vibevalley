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

func bindOut[Out any](r *Router, id protocol.EndpointId, fn func(context.Context) Out) {
	r.handlers[id] = endpointBinding{
		callJSON: func(ctx context.Context, _ gateway.CallerContext, _ json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			return gateway.EncodeResult(fn(ctx))
		},
		callDirect: func(ctx context.Context, _ gateway.CallerContext, _ any) (any, *protocol.ApiError, bool) {
			return fn(ctx), nil, true
		},
	}
}

func bindOutErr[Out any](r *Router, id protocol.EndpointId, fn func(context.Context) (Out, *protocol.ApiError)) {
	r.handlers[id] = endpointBinding{
		callJSON: func(ctx context.Context, _ gateway.CallerContext, _ json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			return encodePair(fn(ctx))
		},
		callDirect: func(ctx context.Context, _ gateway.CallerContext, _ any) (any, *protocol.ApiError, bool) {
			res, err := fn(ctx)
			return res, err, true
		},
	}
}

func bindVoidErr(r *Router, id protocol.EndpointId, fn func(context.Context) *protocol.ApiError) {
	r.handlers[id] = endpointBinding{
		callJSON: func(ctx context.Context, _ gateway.CallerContext, _ json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			return nil, fn(ctx)
		},
		callDirect: func(ctx context.Context, _ gateway.CallerContext, _ any) (any, *protocol.ApiError, bool) {
			return nil, fn(ctx), true
		},
	}
}

func bindInOut[In, Out any](r *Router, id protocol.EndpointId, fn func(context.Context, In) Out) {
	r.handlers[id] = endpointBinding{
		callJSON: func(ctx context.Context, _ gateway.CallerContext, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			req, err := gateway.DecodeInput[In](payload)
			if err != nil {
				return nil, err
			}
			return gateway.EncodeResult(fn(ctx, req))
		},
		callDirect: func(ctx context.Context, _ gateway.CallerContext, raw any) (any, *protocol.ApiError, bool) {
			req, ok := directArg[In](raw)
			if !ok {
				return nil, nil, false
			}
			return fn(ctx, req), nil, true
		},
	}
}

func bindInOutErr[In, Out any](r *Router, id protocol.EndpointId, fn func(context.Context, In) (Out, *protocol.ApiError)) {
	r.handlers[id] = endpointBinding{
		callJSON: func(ctx context.Context, _ gateway.CallerContext, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			req, err := gateway.DecodeInput[In](payload)
			if err != nil {
				return nil, err
			}
			return encodePair(fn(ctx, req))
		},
		callDirect: func(ctx context.Context, _ gateway.CallerContext, raw any) (any, *protocol.ApiError, bool) {
			req, ok := directArg[In](raw)
			if !ok {
				return nil, nil, false
			}
			res, err := fn(ctx, req)
			return res, err, true
		},
	}
}

func bindInVoidErr[In any](r *Router, id protocol.EndpointId, fn func(context.Context, In) *protocol.ApiError) {
	r.handlers[id] = endpointBinding{
		callJSON: func(ctx context.Context, _ gateway.CallerContext, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			req, err := gateway.DecodeInput[In](payload)
			if err != nil {
				return nil, err
			}
			return nil, fn(ctx, req)
		},
		callDirect: func(ctx context.Context, _ gateway.CallerContext, raw any) (any, *protocol.ApiError, bool) {
			req, ok := directArg[In](raw)
			if !ok {
				return nil, nil, false
			}
			return nil, fn(ctx, req), true
		},
	}
}

func bindCallerOutErr[Out any](r *Router, id protocol.EndpointId, fn func(context.Context, gateway.CallerContext) (Out, *protocol.ApiError)) {
	r.handlers[id] = endpointBinding{
		callJSON: func(ctx context.Context, caller gateway.CallerContext, _ json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			return encodePair(fn(ctx, caller))
		},
		callDirect: func(ctx context.Context, caller gateway.CallerContext, _ any) (any, *protocol.ApiError, bool) {
			res, err := fn(ctx, caller)
			return res, err, true
		},
	}
}

func bindCallerInOutErr[In, Out any](r *Router, id protocol.EndpointId, fn func(context.Context, gateway.CallerContext, In) (Out, *protocol.ApiError)) {
	r.handlers[id] = endpointBinding{
		callJSON: func(ctx context.Context, caller gateway.CallerContext, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			req, err := gateway.DecodeInput[In](payload)
			if err != nil {
				return nil, err
			}
			return encodePair(fn(ctx, caller, req))
		},
		callDirect: func(ctx context.Context, caller gateway.CallerContext, raw any) (any, *protocol.ApiError, bool) {
			req, ok := directArg[In](raw)
			if !ok {
				return nil, nil, false
			}
			res, err := fn(ctx, caller, req)
			return res, err, true
		},
	}
}

func bindCallerInVoidErr[In any](r *Router, id protocol.EndpointId, fn func(context.Context, gateway.CallerContext, In) *protocol.ApiError) {
	r.handlers[id] = endpointBinding{
		callJSON: func(ctx context.Context, caller gateway.CallerContext, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
			req, err := gateway.DecodeInput[In](payload)
			if err != nil {
				return nil, err
			}
			return nil, fn(ctx, caller, req)
		},
		callDirect: func(ctx context.Context, caller gateway.CallerContext, raw any) (any, *protocol.ApiError, bool) {
			req, ok := directArg[In](raw)
			if !ok {
				return nil, nil, false
			}
			return nil, fn(ctx, caller, req), true
		},
	}
}

func (r *Router) registerEndpoints() {
	r.handlers = make([]endpointBinding, len(protocol.AllEndpointIds))

	// ── Agent / Skill / Runtime / Memory / Machine ───────────────────────────
	bindOut(r, protocol.EndpointAgentList, r.d.agent.List)
	bindInOut(r, protocol.EndpointAgentValidate, r.d.agent.Validate)
	bindInOutErr(r, protocol.EndpointAgentCreate, r.d.agent.Create)
	bindInOutErr(r, protocol.EndpointAgentUpdate, r.d.agent.Update)
	bindInOutErr(r, protocol.EndpointAgentRegister, r.d.agent.Register)
	bindInVoidErr(r, protocol.EndpointAgentDelete, func(ctx context.Context, req protocol.AgentDeleteInput) *protocol.ApiError {
		return r.d.agent.Delete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointAgentPreviewDelete, func(ctx context.Context, req protocol.AgentDeleteInput) (protocol.Preview, *protocol.ApiError) {
		return r.d.agent.PreviewDelete(ctx, req.Id)
	})
	bindOut(r, protocol.EndpointAgentTemplateList, r.d.agent.TemplateList)
	bindInOutErr(r, protocol.EndpointAgentTemplateInstall, r.d.agent.TemplateInstall)
	bindInOutErr(r, protocol.EndpointAgentTemplateUpdate, r.d.agent.TemplateUpdate)
	bindInOutErr(r, protocol.EndpointAgentTemplateAdd, r.d.agent.TemplateAdd)
	bindInVoidErr(r, protocol.EndpointAgentTemplateDelete, func(ctx context.Context, req protocol.AgentDeleteInput) *protocol.ApiError {
		return r.d.agent.TemplateDelete(ctx, req.Id)
	})
	bindOut(r, protocol.EndpointSkillList, r.d.agent.SkillList)
	bindInOutErr(r, protocol.EndpointSkillCreate, r.d.agent.SkillCreate)
	bindInOutErr(r, protocol.EndpointSkillUpdate, r.d.agent.SkillUpdate)
	bindInVoidErr(r, protocol.EndpointSkillDelete, func(ctx context.Context, req protocol.SkillDeleteInput) *protocol.ApiError {
		return r.d.agent.SkillDelete(ctx, req.Id)
	})
	bindOut(r, protocol.EndpointRuntimeList, r.d.agent.RuntimeList)
	bindInOutErr(r, protocol.EndpointRuntimeRefresh, func(ctx context.Context, req protocol.RuntimeRefreshInput) (protocol.RuntimeInfo, *protocol.ApiError) {
		return r.d.agent.RuntimeRefresh(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointRuntimeSettingUpdate, r.d.agent.RuntimeSettingUpdate)
	bindInOut(r, protocol.EndpointRuntimeMcpList, r.d.agent.McpList)
	bindInOutErr(r, protocol.EndpointRuntimeMcpInstall, r.d.agent.McpInstall)
	bindInOutErr(r, protocol.EndpointRuntimeMcpUninstall, r.d.agent.McpUninstall)
	bindInOutErr(r, protocol.EndpointRuntimeMcpServerList, r.d.agent.McpServerList)
	bindInOutErr(r, protocol.EndpointRuntimeMcpServerSave, r.d.agent.McpServerSave)
	bindInOutErr(r, protocol.EndpointRuntimeMcpServerToggle, r.d.agent.McpServerToggle)
	bindInOutErr(r, protocol.EndpointRuntimeMcpServerRemove, r.d.agent.McpServerRemove)
	bindInOutErr(r, protocol.EndpointMemoryList, r.d.agent.MemoryList)
	bindInOutErr(r, protocol.EndpointMemoryRecall, r.d.agent.MemoryRecall)
	bindInOutErr(r, protocol.EndpointMemoryCreate, r.d.agent.MemoryCreate)
	bindInOutErr(r, protocol.EndpointMemorySearch, r.d.agent.MemorySearch)
	bindInVoidErr(r, protocol.EndpointMemoryDelete, r.d.agent.MemoryDelete)
	bindInOutErr(r, protocol.EndpointMemoryPreviewDelete, r.d.agent.MemoryPreviewDelete)
	bindOut(r, protocol.EndpointMachineList, r.d.agent.MachineList)

	// ── Repo / GitHub / Project ──────────────────────────────────────────────
	bindInOutErr(r, protocol.EndpointRepoPrSubmit, r.d.repo.SubmitPR)
	bindOut(r, protocol.EndpointGithubGet, func(context.Context) protocol.GitHubStatus { return r.d.repo.GitHubGet() })
	bindOut(r, protocol.EndpointGithubRefresh, r.d.repo.GitHubRefresh)
	bindOut(r, protocol.EndpointRepoList, r.d.repo.List)
	bindInOut(r, protocol.EndpointRepoValidate, func(_ context.Context, req protocol.NewRepo) protocol.Validation {
		return r.d.repo.Validate(req)
	})
	bindInOutErr(r, protocol.EndpointRepoCreate, r.d.repo.Create)
	bindInOutErr(r, protocol.EndpointRepoMount, r.d.repo.Mount)
	bindInVoidErr(r, protocol.EndpointRepoUnmount, func(ctx context.Context, req protocol.RepoUnmountInput) *protocol.ApiError {
		return r.d.repo.Unmount(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointRepoLanguageList, func(ctx context.Context, req protocol.RepoLanguageListInput) (protocol.RepoLanguages, *protocol.ApiError) {
		return r.d.repo.Languages(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointRepoTemplateList, func(ctx context.Context, req protocol.RepoTemplateListInput) (protocol.RepoTemplates, *protocol.ApiError) {
		return r.d.repo.Templates(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointRepoActivityGet, func(ctx context.Context, req protocol.RepoActivityGetInput) (protocol.RepoActivity, *protocol.ApiError) {
		return r.d.repo.Activity(ctx, req.Id)
	})
	bindOut(r, protocol.EndpointProjectList, r.d.project.List)
	bindInOutErr(r, protocol.EndpointProjectCreate, r.d.project.Create)
	bindInOutErr(r, protocol.EndpointProjectUpdate, r.d.project.Update)
	bindInVoidErr(r, protocol.EndpointProjectDelete, func(ctx context.Context, req protocol.ProjectDeleteInput) *protocol.ApiError {
		return r.d.project.Delete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointComputerKillSwitch, r.d.computer.KillSwitch)

	// ── Sessions ─────────────────────────────────────────────────────────────
	bindInVoidErr(r, protocol.EndpointSessionStop, func(ctx context.Context, req protocol.SessionStopInput) *protocol.ApiError {
		return r.d.agent.SessionStop(ctx, req.Id)
	})
	bindInOut(r, protocol.EndpointSessionList, r.d.agent.SessionList)
	bindInOutErr(r, protocol.EndpointSessionGet, func(ctx context.Context, req protocol.SessionGetInput) (protocol.Session, *protocol.ApiError) {
		return r.d.agent.SessionGet(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointSessionEventList, r.d.agent.SessionEventList)
	bindInOutErr(r, protocol.EndpointSessionOpenWorkspace, r.d.agent.SessionOpenWorkspace)
	bindInVoidErr(r, protocol.EndpointSessionCloseWorkspace, func(ctx context.Context, req protocol.SessionCloseWorkspaceInput) *protocol.ApiError {
		return r.d.agent.SessionCloseWorkspace(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointSessionSend, func(ctx context.Context, req protocol.SessionSendInput) (protocol.Session, *protocol.ApiError) {
		if err := r.d.agent.SessionSend(ctx, req); err != nil {
			return protocol.Session{}, err
		}
		return r.d.agent.SessionGet(ctx, req.Id)
	})
	bindInVoidErr(r, protocol.EndpointSessionRespondPermission, r.d.agent.SessionRespondPermission)
	bindInVoidErr(r, protocol.EndpointSessionRespondInteraction, r.d.agent.SessionRespondInteraction)
	bindInOutErr(r, protocol.EndpointSessionSetConfig, func(ctx context.Context, req protocol.SessionSetConfigInput) (protocol.SessionWorkspace, *protocol.ApiError) {
		if err := r.d.agent.SessionSetConfig(ctx, req); err != nil {
			return protocol.SessionWorkspace{}, err
		}
		s, err := r.d.agent.SessionGet(ctx, req.Id)
		if err != nil {
			return protocol.SessionWorkspace{}, err
		}
		return protocol.SessionWorkspace{Id: s.Id, Session: s, Model: req.Model, Effort: req.Effort}, nil
	})
	bindInOutErr(r, protocol.EndpointSessionChildTranscript, r.d.agent.SessionChildTranscript)
	bindInOutErr(r, protocol.EndpointSessionCompact, func(ctx context.Context, req protocol.SessionCompactInput) (protocol.SessionCompactResult, *protocol.ApiError) {
		return r.d.agent.SessionCompact(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointSessionRunCode, r.d.agent.SessionRunCode)
	bindInOutErr(r, protocol.EndpointSessionEvalCreate, r.d.agent.SessionEvalCreate)
	bindInOut(r, protocol.EndpointSessionApprovalList, r.d.agent.SessionApprovalList)
	bindInVoidErr(r, protocol.EndpointSessionApprovalResolve, r.d.agent.SessionApprovalResolve)

	// ── Issues ───────────────────────────────────────────────────────────────
	bindInOutErr(r, protocol.EndpointIssueConversationGet, func(ctx context.Context, req protocol.IssueConversationGetInput) (*string, *protocol.ApiError) {
		if _, err := r.d.issue.Get(ctx, req.Id); err != nil {
			return nil, err
		}
		return nil, nil
	})
	bindInOutErr(r, protocol.EndpointIssueGithubList, func(ctx context.Context, req protocol.IssueGithubListInput) ([]protocol.GitHubRef, *protocol.ApiError) {
		if _, err := r.d.issue.Get(ctx, req.Id); err != nil {
			return nil, err
		}
		return []protocol.GitHubRef{}, nil
	})
	bindInOutErr(r, protocol.EndpointIssueCommentList, func(ctx context.Context, req protocol.IssueCommentListInput) ([]protocol.IssueComment, *protocol.ApiError) {
		return r.d.issue.CommentList(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointIssueCommentCreate, r.d.issue.CommentCreate)
	bindInVoidErr(r, protocol.EndpointIssueCommentDelete, func(ctx context.Context, req protocol.IssueCommentDeleteInput) *protocol.ApiError {
		return r.d.issue.CommentDelete(ctx, req.Id, req.CommentId)
	})
	bindInOutErr(r, protocol.EndpointIssueDiffGet, func(ctx context.Context, req protocol.IssueDiffGetInput) (protocol.Changes, *protocol.ApiError) {
		return r.d.issue.Diff(ctx, req.Id)
	})
	bindOut(r, protocol.EndpointIssueHistoryList, r.d.issue.HistoryList)
	bindInOut(r, protocol.EndpointIssueList, r.d.issue.List)
	bindInOutErr(r, protocol.EndpointIssueReview, r.d.issue.Review)
	bindInOutErr(r, protocol.EndpointIssueSplit, r.d.issue.Split)
	bindInOutErr(r, protocol.EndpointIssueGet, func(ctx context.Context, req protocol.IssueGetInput) (protocol.Issue, *protocol.ApiError) {
		return r.d.issue.Get(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointIssueRunList, func(ctx context.Context, req protocol.IssueRunListInput) ([]protocol.Run, *protocol.ApiError) {
		if _, err := r.d.issue.Get(ctx, req.Id); err != nil {
			return nil, err
		}
		return []protocol.Run{}, nil
	})
	bindInOutErr(r, protocol.EndpointIssueTimelineGet, func(ctx context.Context, req protocol.IssueTimelineGetInput) (protocol.IssueTimeline, *protocol.ApiError) {
		return r.d.issue.Timeline(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointIssueCreate, r.d.issue.Create)
	bindInOutErr(r, protocol.EndpointIssueUpdate, r.d.issue.Update)
	bindInOutErr(r, protocol.EndpointIssueEvidenceAttach, func(ctx context.Context, req protocol.IssueEvidenceInput) ([]protocol.ComparePair, *protocol.ApiError) {
		if _, err := r.d.issue.Get(ctx, req.Id); err != nil {
			return nil, err
		}
		return []protocol.ComparePair{}, nil
	})
	bindInVoidErr(r, protocol.EndpointIssueDelete, func(ctx context.Context, req protocol.IssueDeleteInput) *protocol.ApiError {
		return r.d.issue.Delete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointIssuePreviewDelete, func(ctx context.Context, req protocol.IssueDeleteInput) (protocol.Preview, *protocol.ApiError) {
		return r.d.issue.PreviewDelete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointIssueStatusUpdate, r.d.issue.UpdateStatus)
	bindInOutErr(r, protocol.EndpointIssueStatusPreviewUpdate, r.d.issue.PreviewStatusUpdate)
	bindInOutErr(r, protocol.EndpointIssueRefine, r.d.issue.Refine)
	bindInOut(r, protocol.EndpointIssueRetroGet, func(ctx context.Context, req protocol.IssueRetroGetInput) protocol.IssueRetroReport {
		win := protocol.RetroWindowDays7
		if req.Window != nil {
			win = *req.Window
		}
		return r.d.issue.Retro(ctx, win)
	})
	bindOut(r, protocol.EndpointIssueDigestGet, r.d.issue.Digest)
	bindOut(r, protocol.EndpointIssueTriageList, r.d.issue.TriageList)
	bindInOutErr(r, protocol.EndpointIssueTriageSuggest, r.d.issue.TriageSuggest)
	bindInOutErr(r, protocol.EndpointIssueTriageConfirm, func(ctx context.Context, req protocol.BacklogTriageConfirmInput) (protocol.AppliedIssue, *protocol.ApiError) {
		return r.d.issue.TriageConfirm(ctx, req.Id)
	})
	bindInVoidErr(r, protocol.EndpointIssueTriageDismiss, func(ctx context.Context, req protocol.BacklogTriageDismissInput) *protocol.ApiError {
		return r.d.issue.TriageDismiss(ctx, req.Id)
	})

	// ── Crons / Channels / Connectors ────────────────────────────────────────
	bindInOutErr(r, protocol.EndpointCronCreate, r.d.cron.Create)
	bindOut(r, protocol.EndpointCronList, r.d.cron.List)
	bindInVoidErr(r, protocol.EndpointCronUpdate, r.d.cron.Update)
	bindInVoidErr(r, protocol.EndpointCronDelete, func(ctx context.Context, req protocol.CronDeleteInput) *protocol.ApiError {
		return r.d.cron.Delete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointCronPreviewDelete, func(ctx context.Context, req protocol.CronDeleteInput) (protocol.Preview, *protocol.ApiError) {
		return r.d.cron.PreviewDelete(ctx, req.Id)
	})
	bindInVoidErr(r, protocol.EndpointChannelMessageSend, func(ctx context.Context, req protocol.SayRequest) *protocol.ApiError {
		_, err := r.d.channel.Send(ctx, req)
		return err
	})
	bindInOutErr(r, protocol.EndpointChannelCreate, r.d.channel.Create)
	bindInVoidErr(r, protocol.EndpointChannelUpdate, r.d.channel.Update)
	bindInOutErr(r, protocol.EndpointChannelMessageList, r.d.channel.MessageList)
	bindInVoidErr(r, protocol.EndpointChannelMarkRead, r.d.channel.MarkRead)
	bindInOutErr(r, protocol.EndpointChannelMessageUpdate, r.d.channel.MessageUpdate)
	bindInVoidErr(r, protocol.EndpointChannelMessageDelete, func(ctx context.Context, req protocol.ChannelMessageDeleteInput) *protocol.ApiError {
		return r.d.channel.MessageDelete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointChannelMessagePreviewDelete, func(ctx context.Context, req protocol.ChannelMessageDeleteInput) (protocol.Preview, *protocol.ApiError) {
		return r.d.channel.MessagePreviewDelete(ctx, req.Id)
	})
	bindInOut(r, protocol.EndpointChannelMessageSearch, r.d.channel.MessageSearch)
	bindInOutErr(r, protocol.EndpointChannelReactionSet, r.d.channel.ReactionSet)
	bindInOutErr(r, protocol.EndpointChannelPinSet, r.d.channel.PinSet)
	bindInOutErr(r, protocol.EndpointChannelPinList, func(ctx context.Context, req protocol.ChannelPinListInput) ([]protocol.ChatMessage, *protocol.ApiError) {
		return r.d.channel.PinList(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointChannelThreadCreate, r.d.channel.ThreadCreate)
	bindInVoidErr(r, protocol.EndpointChannelArchiveSet, r.d.channel.ArchiveSet)
	bindInVoidErr(r, protocol.EndpointChannelDelete, func(ctx context.Context, req protocol.ChannelPinListInput) *protocol.ApiError {
		return r.d.channel.Delete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointChannelPreviewDelete, func(ctx context.Context, req protocol.ChannelPinListInput) (protocol.Preview, *protocol.ApiError) {
		return r.d.channel.PreviewDelete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointChannelDirectCreate, r.d.channel.DirectCreate)
	bindInVoidErr(r, protocol.EndpointChannelNotifySet, r.d.channel.NotifySet)
	bindInVoidErr(r, protocol.EndpointChannelMarkUnread, r.d.channel.MarkUnread)
	bindOut(r, protocol.EndpointChannelList, r.d.channel.List)
	bindOut(r, protocol.EndpointChannelUnreadList, r.d.channel.UnreadList)
	bindInVoidErr(r, protocol.EndpointChannelMemberAdd, r.d.channel.MemberAdd)
	bindInVoidErr(r, protocol.EndpointChannelMemberRemove, r.d.channel.MemberRemove)
	bindInOutErr(r, protocol.EndpointConnectorLogin, r.d.connector.Login)
	bindInOutErr(r, protocol.EndpointConnectorVerify, r.d.connector.Verify)
	bindInOutErr(r, protocol.EndpointConnectorLogout, r.d.connector.Logout)
	bindInOutErr(r, protocol.EndpointConnectorChannelSet, r.d.connector.SetChannel)
	bindInOutErr(r, protocol.EndpointConnectorOutboxClear, r.d.connector.ClearOutbox)

	// ── Media / Library / Attachments / Voice ────────────────────────────────
	bindInOutErr(r, protocol.EndpointMediaDialogueCreate, r.d.media.DialogueCreate)
	bindInOutErr(r, protocol.EndpointMediaVoiceDesignCreate, r.d.media.VoiceDesignCreate)
	bindInOutErr(r, protocol.EndpointMediaCloneCreate, r.d.media.CloneCreate)
	bindInOutErr(r, protocol.EndpointMediaTranscriptionCreate, r.d.media.TranscriptionCreate)
	bindInOutErr(r, protocol.EndpointMediaAudioResume, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
		return r.d.media.AudioResume(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaAudioPreviewCleanup, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.Preview, *protocol.ApiError) {
		return r.d.media.AudioPreviewCleanup(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaAudioCleanup, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
		return r.d.media.AudioCleanup(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaInputCreate, r.d.media.InputCreate)
	bindInOutErr(r, protocol.EndpointMediaInputAdopt, func(ctx context.Context, req protocol.MediaInputAdoptInput) (protocol.MediaInput, *protocol.ApiError) {
		return r.d.media.InputAdopt(ctx, req.Attachment)
	})
	bindOut(r, protocol.EndpointMediaInputList, r.d.media.InputList)
	bindInVoidErr(r, protocol.EndpointMediaInputDelete, func(ctx context.Context, req protocol.MediaJobRequest) *protocol.ApiError {
		return r.d.media.InputDelete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaInputPreviewDelete, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.Preview, *protocol.ApiError) {
		return r.d.media.InputPreviewDelete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaImageCreate, r.d.media.ImageCreate)
	bindInOutErr(r, protocol.EndpointMediaUnderstandingCreate, r.d.media.UnderstandingCreate)
	bindInOutErr(r, protocol.EndpointMediaUnderstandingAuthorize, r.d.media.UnderstandingAuthorize)
	bindInOutErr(r, protocol.EndpointMediaUnderstandingStart, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
		return r.d.media.UnderstandingStart(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaSpeechCreate, r.d.media.SpeechCreate)
	bindInOutErr(r, protocol.EndpointMediaSpeechResume, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaSpeechJob, *protocol.ApiError) {
		return r.d.media.SpeechResume(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaUnderstandingCleanup, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
		return r.d.media.UnderstandingCleanup(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaJobGet, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaJob, *protocol.ApiError) {
		return r.d.media.JobGet(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaJobCancel, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaJob, *protocol.ApiError) {
		return r.d.media.JobCancel(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaJobPreviewRelease, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.Preview, *protocol.ApiError) {
		return r.d.media.JobPreviewRelease(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaJobRelease, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaJob, *protocol.ApiError) {
		return r.d.media.JobRelease(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointMediaJobDownload, func(ctx context.Context, req protocol.MediaJobRequest) (protocol.MediaJob, *protocol.ApiError) {
		return r.d.media.JobDownload(ctx, req.Id)
	})
	bindOut(r, protocol.EndpointMediaJobList, r.d.media.JobList)
	bindInOut(r, protocol.EndpointLibraryItemList, func(ctx context.Context, req protocol.LibraryListRequest) protocol.LibraryItems {
		return protocol.LibraryItems(r.d.media.LibraryList(ctx, req))
	})
	bindInOutErr(r, protocol.EndpointLibraryItemAdd, r.d.media.LibraryAdd)
	bindInVoidErr(r, protocol.EndpointLibraryItemDelete, func(ctx context.Context, req protocol.LibraryItemDeleteInput) *protocol.ApiError {
		return r.d.media.LibraryDelete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointLibraryItemPreviewDelete, func(ctx context.Context, req protocol.LibraryItemDeleteInput) (protocol.Preview, *protocol.ApiError) {
		return r.d.media.LibraryPreviewDelete(ctx, req.Id)
	})
	bindInOutErr(r, protocol.EndpointAttachmentCreate, r.d.media.AttachmentCreate)
	bindInOutErr(r, protocol.EndpointAttachmentImportPath, r.d.media.AttachmentImportPath)
	bindOutErr(r, protocol.EndpointVoiceMossVerify, r.d.voice.VerifyMoss)

	// ── Notes & Entity Links ─────────────────────────────────────────────────
	bindInOutErr(r, protocol.EndpointNoteList, r.d.note.List)
	bindInOutErr(r, protocol.EndpointNoteGet, func(ctx context.Context, req protocol.NoteGetInput) (protocol.Note, *protocol.ApiError) {
		return r.d.note.Get(ctx, req.ID)
	})
	bindInOutErr(r, protocol.EndpointNoteContentGet, r.d.note.ContentGet)
	bindInOutErr(r, protocol.EndpointNoteCreate, r.d.note.Create)
	bindInOutErr(r, protocol.EndpointNoteVersionCreate, r.d.note.VersionCreate)
	bindInOutErr(r, protocol.EndpointNoteUpdate, r.d.note.Update)
	bindInVoidErr(r, protocol.EndpointNoteDelete, func(ctx context.Context, req protocol.NoteDeleteInput) *protocol.ApiError {
		return r.d.note.Delete(ctx, req.ID)
	})
	bindInOutErr(r, protocol.EndpointNotePreviewDelete, func(ctx context.Context, req protocol.NoteDeleteInput) (protocol.Preview, *protocol.ApiError) {
		return r.d.note.PreviewDelete(ctx, req.ID)
	})
	bindInOutErr(r, protocol.EndpointNoteTreeMove, r.d.note.TreeMove)
	bindInOutErr(r, protocol.EndpointNoteLinkList, r.d.note.LinkList)
	bindInOutErr(r, protocol.EndpointEntityLinkList, r.d.note.EntityLinkList)
	bindInOutErr(r, protocol.EndpointEntityLinkUpsert, r.d.note.EntityLinkUpsert)
	bindInVoidErr(r, protocol.EndpointEntityLinkDelete, r.d.note.EntityLinkDelete)
	bindInOutErr(r, protocol.EndpointNoteDocView, r.d.note.DocView)
	bindInOutErr(r, protocol.EndpointNoteDocAppendBlock, r.d.note.DocAppendBlock)
	bindInOutErr(r, protocol.EndpointNoteDocApplyOps, r.d.note.DocApplyOps)
	bindInOutErr(r, protocol.EndpointNoteCanvasAllocateFrame, r.d.note.CanvasAllocateFrame)
	bindInOutErr(r, protocol.EndpointNoteCanvasDrawFlowchart, r.d.note.CanvasDrawFlowchart)
	bindInOutErr(r, protocol.EndpointNoteCanvasAddSticky, r.d.note.CanvasAddSticky)
	bindInOutErr(r, protocol.EndpointNoteCanvasPinImage, r.d.note.CanvasPinImage)
	bindInOutErr(r, protocol.EndpointNoteCanvasApplyTemplate, r.d.note.CanvasApplyTemplate)
	bindInOutErr(r, protocol.EndpointNoteCanvasMeetingWrapUp, r.d.note.CanvasMeetingWrapUp)
	bindInOutErr(r, protocol.EndpointNoteCanvasPatch, r.d.note.CanvasPatch)
	bindInOutErr(r, protocol.EndpointNoteBaseView, r.d.note.BaseView)
	bindInOutErr(r, protocol.EndpointNoteBaseUpsertRow, r.d.note.BaseUpsertRow)
	bindInOutErr(r, protocol.EndpointNoteBaseCreate, r.d.note.BaseCreate)
	bindInOutErr(r, protocol.EndpointNoteBaseColumnMutate, r.d.note.BaseColumnMutate)
	bindInOutErr(r, protocol.EndpointNoteBaseViewMutate, r.d.note.BaseViewMutate)
	bindInOutErr(r, protocol.EndpointNoteBaseRowMutate, r.d.note.BaseRowMutate)
	bindInOutErr(r, protocol.EndpointNoteBaseRunAgentColumn, r.d.note.BaseRunAgentColumn)
	bindInOutErr(r, protocol.EndpointNoteAnnotationUpsert, r.d.note.AnnotationUpsert)
	bindInOutErr(r, protocol.EndpointNoteAnnotationDelete, r.d.note.AnnotationDelete)
	bindInOutErr(r, protocol.EndpointNoteBaseSyncReview, r.d.note.BaseSyncReview)
	bindOut(r, protocol.EndpointNoteTypeList, r.d.note.TypeList)
	bindInOutErr(r, protocol.EndpointNoteTypeRead, r.d.note.TypeRead)
	bindInOutErr(r, protocol.EndpointNoteFileList, r.d.note.FileList)
	bindInOutErr(r, protocol.EndpointNoteFileGet, r.d.note.FileGet)
	bindInOutErr(r, protocol.EndpointNoteFileWrite, r.d.note.FileWrite)
	bindInOutErr(r, protocol.EndpointNoteFileDelete, r.d.note.FileDelete)
	bindInOutErr(r, protocol.EndpointNoteSuggestionList, func(ctx context.Context, req protocol.NoteSuggestionListInput) ([]protocol.Suggestion, *protocol.ApiError) {
		return r.d.note.SuggestionList(ctx, req.ID)
	})
	bindInOutErr(r, protocol.EndpointNoteSuggestionCreate, r.d.note.SuggestionCreate)
	bindInOutErr(r, protocol.EndpointNoteSuggestionAccept, r.d.note.SuggestionAccept)
	bindInOutErr(r, protocol.EndpointNoteSuggestionReject, r.d.note.SuggestionReject)
	bindInOutErr(r, protocol.EndpointNoteCommentList, r.d.note.CommentList)
	bindInOutErr(r, protocol.EndpointNoteCommentCreate, r.d.note.CommentCreate)
	bindInOutErr(r, protocol.EndpointNoteCommentReply, r.d.note.CommentReply)
	bindInOutErr(r, protocol.EndpointNoteCommentResolve, r.d.note.CommentResolve)
	bindInVoidErr(r, protocol.EndpointNoteCommentDelete, r.d.note.CommentDelete)
	bindInOutErr(r, protocol.EndpointNotePresenceList, r.d.note.PresenceList)
	bindInVoidErr(r, protocol.EndpointNotePresenceUpdate, r.d.note.PresenceUpdate)
	bindInOutErr(r, protocol.EndpointNoteHistoryList, r.d.note.HistoryList)
	bindInOutErr(r, protocol.EndpointNoteHistoryPreview, r.d.note.HistoryPreview)
	bindInOutErr(r, protocol.EndpointNoteHistoryRestore, r.d.note.HistoryRestore)
	bindInOutErr(r, protocol.EndpointNoteHistoryFork, r.d.note.HistoryFork)
	bindInOutErr(r, protocol.EndpointNoteHistoryUndoOrigin, r.d.note.HistoryUndoOrigin)
	bindInOutErr(r, protocol.EndpointNoteHistoryCompact, r.d.note.HistoryCompact)
	bindInOutErr(r, protocol.EndpointNoteCollabExport, r.d.note.CollabExport)
	bindInOutErr(r, protocol.EndpointNoteCollabImport, r.d.note.CollabImport)
	bindInOutErr(r, protocol.EndpointNoteCoverSet, r.d.note.CoverSet)
	bindInOutErr(r, protocol.EndpointNoteAssetImport, r.d.note.AssetImport)
	bindInOutErr(r, protocol.EndpointNoteExportHtml, r.d.note.ExportHtml)
	bindInOutErr(r, protocol.EndpointNoteEmbedUnfurl, r.d.note.EmbedUnfurl)

	// ── Provider / Setting / Health / Debug / Remote / Game / Auth / User ───
	bindOut(r, protocol.EndpointProviderGet, func(context.Context) protocol.ProviderStatus { return r.d.provider.Get() })
	bindInOutErr(r, protocol.EndpointProviderUpdate, func(_ context.Context, req protocol.ProviderUpdate) (protocol.ProviderStatus, *protocol.ApiError) {
		return r.d.provider.Update(req)
	})
	bindInOutErr(r, protocol.EndpointProviderVerify, r.d.provider.Verify)
	bindInOutErr(r, protocol.EndpointProviderVoiceList, r.d.provider.ListVoices)
	bindOut(r, protocol.EndpointSettingGet, func(context.Context) protocol.SettingsStatus { return r.d.setting.Get() })
	bindInOut(r, protocol.EndpointSettingValidate, func(_ context.Context, req protocol.SettingsUpdate) protocol.Validation {
		return r.d.setting.Validate(req)
	})
	bindInOutErr(r, protocol.EndpointSettingUpdate, func(ctx context.Context, req protocol.SettingsUpdate) (protocol.SettingsStatus, *protocol.ApiError) {
		res, apiErr := r.d.setting.Update(req)
		if apiErr == nil && req.ConnectorOutbox != nil && req.ConnectorOutbox.AutoDropExcess && r.d.connector != nil {
			r.d.connector.EnforceOutboxPolicyAll(ctx)
		}
		return res, apiErr
	})
	bindOut(r, protocol.EndpointServerHealthGet, func(context.Context) protocol.Health {
		return protocol.Health{Ok: true, Version: r.d.store.Version}
	})
	bindOutErr(r, protocol.EndpointDebugSnapshot, r.d.debug.Snapshot)
	bindInOutErr(r, protocol.EndpointDebugTimelineList, func(_ context.Context, req debugproto.DebugTimelineQuery) (debugproto.DebugTimelinePage, *protocol.ApiError) {
		return r.d.debug.TimelineList(req)
	})
	bindVoidErr(r, protocol.EndpointDebugTimelineClear, func(context.Context) *protocol.ApiError {
		return r.d.debug.TimelineClear()
	})
	bindOutErr(r, protocol.EndpointDebugTrajectoryList, r.d.debug.TrajectoryList)
	bindInOutErr(r, protocol.EndpointDebugTrajectoryGet, r.d.debug.TrajectoryGet)
	bindInOutErr(r, protocol.EndpointDebugTrajectoryExport, r.d.debug.TrajectoryExport)
	bindInOutErr(r, protocol.EndpointDebugOverrideSet, func(_ context.Context, req debugproto.DebugOverrideConfig) (debugproto.DebugOverrideConfig, *protocol.ApiError) {
		return r.d.debug.OverrideSet(req)
	})
	bindOutErr(r, protocol.EndpointDebugBundleExport, r.d.debug.BundleExport)
	bindOut(r, protocol.EndpointRemoteStatus, r.d.remote.Status)
	bindCallerInOutErr(r, protocol.EndpointRemoteEnable, r.d.remote.Enable)
	bindCallerOutErr(r, protocol.EndpointRemoteDisable, r.d.remote.Disable)
	bindCallerOutErr(r, protocol.EndpointRemotePairCreate, r.d.remote.CreatePairCode)
	bindCallerInOutErr(r, protocol.EndpointRemotePairExchange, r.d.remote.ExchangePairCode)
	bindCallerInVoidErr(r, protocol.EndpointRemoteDeviceRevoke, r.d.remote.RevokeDevice)
	bindCallerOutErr(r, protocol.EndpointRemoteDeviceRotate, r.d.remote.RotateDeviceToken)
	bindCallerInOutErr(r, protocol.EndpointRemoteMediaSign, r.d.remote.SignMedia)
	bindCallerOutErr(r, protocol.EndpointRemoteWhoami, r.remoteWhoamiWithUser)
	bindOut(r, protocol.EndpointGameShopList, func(context.Context) protocol.FarmShopView { return r.d.game.ShopList() })
	bindInOutErr(r, protocol.EndpointGameShopBuy, r.d.game.ShopBuy)
	bindOutErr(r, protocol.EndpointAuthStatus, r.d.user.AuthStatus)
	bindInOutErr(r, protocol.EndpointAuthBootstrap, r.d.user.Bootstrap)
	bindInOutErr(r, protocol.EndpointAuthLogin, r.d.user.Login)
	bindInOutErr(r, protocol.EndpointAuthRegister, r.d.user.Register)
	bindVoidErr(r, protocol.EndpointAuthLogout, r.d.user.Logout)
	bindInVoidErr(r, protocol.EndpointAuthPasswordChange, r.d.user.ChangePassword)
	bindOutErr(r, protocol.EndpointAuthTokenList, r.d.user.TokenList)
	bindInOutErr(r, protocol.EndpointAuthTokenCreate, r.d.user.TokenCreate)
	bindInVoidErr(r, protocol.EndpointAuthTokenRevoke, func(ctx context.Context, req protocol.UserTokenRevokeRequest) *protocol.ApiError {
		return r.d.user.TokenRevoke(ctx, req.Id)
	})
	bindOutErr(r, protocol.EndpointUserMe, r.d.user.Me)
	bindOutErr(r, protocol.EndpointUserList, r.d.user.List)
	bindInOutErr(r, protocol.EndpointUserCreate, r.d.user.Create)
	bindInOutErr(r, protocol.EndpointUserUpdate, r.d.user.Update)
	bindInOutErr(r, protocol.EndpointUserProfileUpdate, r.d.user.UpdateProfile)
	bindInOutErr(r, protocol.EndpointUserInviteCreate, r.d.user.InviteCreate)
	bindOutErr(r, protocol.EndpointUserInviteList, r.d.user.InviteList)
	bindInVoidErr(r, protocol.EndpointUserInviteRevoke, func(ctx context.Context, req protocol.UserInviteRevokeRequest) *protocol.ApiError {
		return r.d.user.InviteRevoke(ctx, req.Code)
	})

	for _, id := range protocol.AllEndpointIds {
		if r.handlers[id].callJSON == nil {
			panic(fmt.Sprintf("server: router missing handler binding for %s (%d)", id.Op(), id))
		}
	}
}
