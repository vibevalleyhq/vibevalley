package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/domains"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

type routerDeps struct {
	store     *domains.Store
	meta      *gateway.GatewayMeta
	setting   *domains.SettingService
	provider  *domains.ProviderService
	repo      *domains.RepoService
	issue     *domains.IssueService
	channel   *domains.ChannelService
	connector *domains.ConnectorService
	cron      *domains.CronService
	voice     *domains.VoiceWorkflow
	game      *domains.GameService
	debug     *domains.DebugService
	agent     *domains.AgentService
	note      *domains.NoteService
	media     *domains.MediaService
	remote    *gateway.RemoteManager
	orch      *Orchestration
}

// Router implements gateway.Server with exhaustive dispatch across all
// 232 protocol.EndpointId ops, 3 NativeEndpointId ops, and 7 SubscriptionId streams.
type Router struct {
	d      routerDeps
	subMu  sync.Mutex
	subSeq uint64
	subCan map[uint64]context.CancelFunc
}

func newRouter(d routerDeps) *Router {
	return &Router{
		d:      d,
		subCan: make(map[uint64]context.CancelFunc),
	}
}

// Feed returns the lock-free 6-slice StateFeed.
func (r *Router) Feed() *feed.StateFeed {
	return r.d.store.Feed
}

// Call executes an RPC op through gateway.RunRPC (trace ID, observer, fault gate, RBAC, dispatch).
func (r *Router) Call(ctx context.Context, caller gateway.CallerContext, op string, payload json.RawMessage) protocol.Envelope {
	return gateway.RunRPC(ctx, r.d.meta, caller, op, payload, r.dispatchEndpoint, r.dispatchNative)
}

// CloseSubscriptions cancels all active streaming subscriptions.
func (r *Router) CloseSubscriptions() {
	r.subMu.Lock()
	cancels := r.subCan
	r.subCan = make(map[uint64]context.CancelFunc)
	r.subMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

type subFilterPayload struct {
	ID        string `json:"id"`
	NoteID    string `json:"noteId"`
	ChannelID string `json:"channelId"`
	SessionID string `json:"sessionId"`
	IssueID   string `json:"issueId"`
}

func (f subFilterPayload) entityID() string {
	for _, v := range []string{f.ID, f.NoteID, f.ChannelID, f.SessionID, f.IssueID} {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// Subscribe opens a streaming subscription for any of the 7 protocol.SubscriptionIds.
func (r *Router) Subscribe(ctx context.Context, caller gateway.CallerContext, name string, payload json.RawMessage) (<-chan gateway.LiveEvent, func(), *protocol.ApiError) {
	id, ok := protocol.SubscriptionIdFromName(name)
	if !ok {
		return nil, nil, protocol.NewApiError(protocol.BizCodeRouteNotFound, "unknown subscription "+name)
	}
	spec := id.Spec()
	if denied := gateway.CheckSubscribe(caller, name, spec.Can); denied != nil {
		return nil, nil, denied.ApiErr()
	}

	var filter subFilterPayload
	if len(payload) > 0 {
		_ = json.Unmarshal(payload, &filter)
	}
	targetID := filter.entityID()

	subCtx, rawCancel := context.WithCancel(ctx)
	r.subMu.Lock()
	r.subSeq++
	subID := r.subSeq
	if r.subCan == nil {
		r.subCan = make(map[uint64]context.CancelFunc)
	}
	cancel := func() {
		rawCancel()
		r.subMu.Lock()
		delete(r.subCan, subID)
		r.subMu.Unlock()
	}
	r.subCan[subID] = rawCancel
	r.subMu.Unlock()

	ch := make(chan gateway.LiveEvent, 16)

	// Note subscriptions listen to real NoteService change notifications instead of SliceKindCollab.
	if id == protocol.SubscriptionNoteFollow || id == protocol.SubscriptionNoteSuggestionFollow || id == protocol.SubscriptionNotePresenceFollow {
		noteCh, unsubNotes := r.d.note.SubscribeChanges()
		r.d.store.Tasks.Go("sub."+name, func(taskCtx context.Context) {
			defer close(ch)
			defer unsubNotes()
			defer cancel()

			emitNote := func(changedID string) bool {
				if targetID != "" && changedID != "*" && changedID != targetID {
					return true
				}
				var data json.RawMessage
				if targetID != "" {
					if n, apiErr := r.d.note.Get(taskCtx, targetID); apiErr == nil {
						data, _ = json.Marshal(n)
					}
				}
				if len(data) == 0 {
					data, _ = json.Marshal(struct {
						NoteID string `json:"noteId"`
						Event  string `json:"event"`
					}{NoteID: changedID, Event: name})
				}
				select {
				case ch <- gateway.LiveEvent{Event: name, Data: data}:
					return true
				case <-subCtx.Done():
					return false
				case <-taskCtx.Done():
					return false
				}
			}

			if !emitNote(targetID) {
				return
			}
			for {
				select {
				case <-subCtx.Done():
					return
				case <-taskCtx.Done():
					return
				case changedID, open := <-noteCh:
					if !open {
						return
					}
					if !emitNote(changedID) {
						return
					}
				}
			}
		})
		return ch, cancel, nil
	}

	var sliceKind protocol.SliceKind
	switch id {
	case protocol.SubscriptionChannelFollow, protocol.SubscriptionChannelReports:
		sliceKind = protocol.SliceKindCollab
	case protocol.SubscriptionSessionWatch:
		sliceKind = protocol.SliceKindSessions
	case protocol.SubscriptionIssueWatch:
		sliceKind = protocol.SliceKindBoard
	}

	buildFilteredPayload := func() (int64, json.RawMessage, bool) {
		raw, ok := r.d.store.Feed.SnapshotRaw(sliceKind)
		if !ok {
			return 0, nil, false
		}
		if targetID == "" {
			return raw.Seq, json.RawMessage(raw.JSON), true
		}
		switch id {
		case protocol.SubscriptionIssueWatch:
			snap := r.d.store.Feed.Board().Load()
			if snap == nil {
				return 0, nil, false
			}
			for _, iss := range snap.Data.Issues {
				if string(iss.Id) == targetID {
					b, _ := json.Marshal(iss)
					return snap.Seq, b, true
				}
			}
			return snap.Seq, nil, false
		case protocol.SubscriptionSessionWatch:
			snap := r.d.store.Feed.Sessions().Load()
			if snap == nil {
				return 0, nil, false
			}
			for _, sv := range snap.Data.Sessions {
				if sv.Id == targetID {
					b, _ := json.Marshal(sv)
					return snap.Seq, b, true
				}
			}
			return snap.Seq, nil, false
		case protocol.SubscriptionChannelFollow, protocol.SubscriptionChannelReports:
			snap := r.d.store.Feed.Collab().Load()
			if snap == nil || snap.Data.Chat == nil {
				return 0, nil, false
			}
			for _, chItem := range snap.Data.Chat.Channels {
				if chItem.Id == targetID {
					b, _ := json.Marshal(chItem)
					return snap.Seq, b, true
				}
			}
			return snap.Seq, nil, false
		default:
			return raw.Seq, json.RawMessage(raw.JSON), true
		}
	}

	wake, unsub, _ := r.d.store.Feed.SubscribeKind(sliceKind)
	r.d.store.Tasks.Go("sub."+name, func(taskCtx context.Context) {
		defer close(ch)
		defer unsub()
		defer cancel()

		var lastSeq int64 = -1
		emitIfChanged := func() bool {
			seq, data, ok := buildFilteredPayload()
			if !ok || seq <= lastSeq || len(data) == 0 {
				return true
			}
			lastSeq = seq
			select {
			case ch <- gateway.LiveEvent{Event: name, Data: data}:
				return true
			case <-subCtx.Done():
				return false
			case <-taskCtx.Done():
				return false
			}
		}

		if !emitIfChanged() {
			return
		}
		for {
			select {
			case <-subCtx.Done():
				return
			case <-taskCtx.Done():
				return
			case _, open := <-wake:
				if !open {
					return
				}
				if !emitIfChanged() {
					return
				}
			}
		}
	})
	return ch, cancel, nil
}

func (r *Router) dispatchNative(ctx context.Context, _ gateway.CallerContext, id protocol.NativeEndpointId, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
	switch id {
	case protocol.NativeEndpointAttachmentFile:
		req, err := gateway.DecodeInput[protocol.AttachmentFileInput](payload)
		if err != nil {
			return nil, err
		}
		mf, err := r.d.media.OpenAttachment(ctx, req.Id)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(protocol.AttachmentFile{
			Path: filepath.Join(env.HomeSubdirAttachments.PathUnder(r.d.store.Home), "attachments", req.Id),
			Type: mf.ContentType,
			Name: req.Id,
		})
	case protocol.NativeEndpointMediaInputFile:
		req, err := gateway.DecodeInput[protocol.MediaInputFileInput](payload)
		if err != nil {
			return nil, err
		}
		mf, err := r.d.media.OpenMediaInput(ctx, req.Id)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(protocol.AttachmentFile{
			Path: r.d.media.MediaInputLocalPath(req.Id),
			Type: mf.ContentType,
			Name: req.Id,
		})
	case protocol.NativeEndpointMediaInputUploadFile:
		req, err := gateway.DecodeInput[protocol.MediaInputUploadFileInput](payload)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.Path) == "" {
			return nil, protocol.NewApiError(protocol.BizCodeInvalidInput, "path is required")
		}
		f, openErr := os.Open(req.Path)
		if openErr != nil {
			return nil, protocol.NewApiError(protocol.BizCodeNotFound, openErr.Error())
		}
		defer f.Close()
		return r.d.media.UploadMediaInput(ctx, req.Id, "application/octet-stream", f)
	default:
		return nil, protocol.NewApiError(protocol.BizCodeRouteNotFound, "unknown native endpoint")
	}
}

func (r *Router) dispatchEndpoint(ctx context.Context, caller gateway.CallerContext, id protocol.EndpointId, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
	switch id {
	// ── Agent / Skill / Runtime / Memory / Machine ───────────────────────────
	case protocol.EndpointAgentList:
		return gateway.EncodeResult(r.d.agent.List(ctx))
	case protocol.EndpointAgentValidate:
		req, err := gateway.DecodeInput[protocol.AgentValidateRequest](payload)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(r.d.agent.Validate(ctx, req))
	case protocol.EndpointAgentCreate:
		req, err := gateway.DecodeInput[protocol.Agent](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.Create(ctx, req))
	case protocol.EndpointAgentUpdate:
		req, err := gateway.DecodeInput[protocol.Agent](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.Update(ctx, req))
	case protocol.EndpointAgentRegister:
		req, err := gateway.DecodeInput[protocol.AgentRegisterInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.Register(ctx, req))
	case protocol.EndpointAgentDelete:
		req, err := gateway.DecodeInput[protocol.AgentDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.agent.Delete(ctx, req.Id)
	case protocol.EndpointAgentPreviewDelete:
		req, err := gateway.DecodeInput[protocol.AgentDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.PreviewDelete(ctx, req.Id))
	case protocol.EndpointAgentTemplateList:
		return gateway.EncodeResult(r.d.agent.TemplateList(ctx))
	case protocol.EndpointAgentTemplateInstall:
		req, err := gateway.DecodeInput[protocol.AgentTemplateInstallInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.TemplateInstall(ctx, req))
	case protocol.EndpointAgentTemplateUpdate:
		req, err := gateway.DecodeInput[protocol.AgentTemplateUpdateInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.TemplateUpdate(ctx, req))
	case protocol.EndpointAgentTemplateAdd:
		req, err := gateway.DecodeInput[protocol.AgentTemplateAddInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.TemplateAdd(ctx, req))
	case protocol.EndpointAgentTemplateDelete:
		req, err := gateway.DecodeInput[protocol.AgentDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.agent.TemplateDelete(ctx, req.Id)
	case protocol.EndpointSkillList:
		return gateway.EncodeResult(r.d.agent.SkillList(ctx))
	case protocol.EndpointSkillCreate:
		req, err := gateway.DecodeInput[protocol.Skill](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.SkillCreate(ctx, req))
	case protocol.EndpointSkillUpdate:
		req, err := gateway.DecodeInput[protocol.Skill](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.SkillUpdate(ctx, req))
	case protocol.EndpointSkillDelete:
		req, err := gateway.DecodeInput[protocol.SkillDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.agent.SkillDelete(ctx, req.Id)
	case protocol.EndpointRuntimeList:
		return gateway.EncodeResult(r.d.agent.RuntimeList(ctx))
	case protocol.EndpointRuntimeRefresh:
		req, err := gateway.DecodeInput[protocol.RuntimeRefreshInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.RuntimeRefresh(ctx, req.Id))
	case protocol.EndpointRuntimeSettingUpdate:
		req, err := gateway.DecodeInput[protocol.RuntimeSettingUpdateInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.RuntimeSettingUpdate(ctx, req))
	case protocol.EndpointRuntimeMcpList:
		req, err := gateway.DecodeInput[protocol.McpListInput](payload)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(r.d.agent.McpList(ctx, req))
	case protocol.EndpointRuntimeMcpInstall:
		req, err := gateway.DecodeInput[protocol.McpInstallInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.McpInstall(ctx, req))
	case protocol.EndpointRuntimeMcpUninstall:
		req, err := gateway.DecodeInput[protocol.McpUninstallInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.McpUninstall(ctx, req))
	case protocol.EndpointRuntimeMcpServerList:
		req, err := gateway.DecodeInput[protocol.McpServerListInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.McpServerList(ctx, req))
	case protocol.EndpointRuntimeMcpServerSave:
		req, err := gateway.DecodeInput[protocol.McpServerSaveInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.McpServerSave(ctx, req))
	case protocol.EndpointRuntimeMcpServerToggle:
		req, err := gateway.DecodeInput[protocol.McpServerToggleInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.McpServerToggle(ctx, req))
	case protocol.EndpointRuntimeMcpServerRemove:
		req, err := gateway.DecodeInput[protocol.McpServerRemoveInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.McpServerRemove(ctx, req))
	case protocol.EndpointMemoryList:
		req, err := gateway.DecodeInput[protocol.MemoryListInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.MemoryList(ctx, req))
	case protocol.EndpointMemoryRecall:
		req, err := gateway.DecodeInput[protocol.MemoryRecallInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.MemoryRecall(ctx, req))
	case protocol.EndpointMemoryCreate:
		req, err := gateway.DecodeInput[protocol.MemoryCreateInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.MemoryCreate(ctx, req))
	case protocol.EndpointMemorySearch:
		req, err := gateway.DecodeInput[protocol.MemorySearchInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.MemorySearch(ctx, req))
	case protocol.EndpointMemoryDelete:
		req, err := gateway.DecodeInput[protocol.MemoryDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.agent.MemoryDelete(ctx, req)
	case protocol.EndpointMemoryPreviewDelete:
		req, err := gateway.DecodeInput[protocol.MemoryDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.MemoryPreviewDelete(ctx, req))
	case protocol.EndpointMachineList:
		return gateway.EncodeResult(r.d.agent.MachineList(ctx))

	// ── Repo / GitHub ────────────────────────────────────────────────────────
	case protocol.EndpointRepoPrSubmit:
		req, err := gateway.DecodeInput[protocol.SubmitBranch](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.repo.SubmitPR(ctx, req))
	case protocol.EndpointGithubGet:
		return gateway.EncodeResult(r.d.repo.GitHubGet())
	case protocol.EndpointGithubRefresh:
		return gateway.EncodeResult(r.d.repo.GitHubRefresh(ctx))
	case protocol.EndpointRepoList:
		return gateway.EncodeResult(r.d.repo.List(ctx))
	case protocol.EndpointRepoValidate:
		req, err := gateway.DecodeInput[protocol.NewRepo](payload)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(r.d.repo.Validate(req))
	case protocol.EndpointRepoCreate:
		req, err := gateway.DecodeInput[protocol.NewRepo](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.repo.Create(ctx, req))
	case protocol.EndpointRepoMount:
		req, err := gateway.DecodeInput[protocol.MountRepo](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.repo.Mount(ctx, req))
	case protocol.EndpointRepoUnmount:
		req, err := gateway.DecodeInput[protocol.RepoUnmountInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.repo.Unmount(ctx, req.Id)
	case protocol.EndpointRepoLanguageList:
		req, err := gateway.DecodeInput[protocol.RepoLanguageListInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.repo.Languages(ctx, req.Id))
	case protocol.EndpointRepoTemplateList:
		req, err := gateway.DecodeInput[protocol.RepoTemplateListInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.repo.Templates(ctx, req.Id))
	case protocol.EndpointRepoActivityGet:
		req, err := gateway.DecodeInput[protocol.RepoActivityGetInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.repo.Activity(ctx, req.Id))

	// ── Sessions ─────────────────────────────────────────────────────────────
	case protocol.EndpointSessionStop:
		req, err := gateway.DecodeInput[protocol.SessionStopInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.agent.SessionStop(ctx, req.Id)
	case protocol.EndpointSessionList:
		req, err := gateway.DecodeInput[protocol.SessionListInput](payload)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(r.d.agent.SessionList(ctx, req))
	case protocol.EndpointSessionGet:
		req, err := gateway.DecodeInput[protocol.SessionGetInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.SessionGet(ctx, req.Id))
	case protocol.EndpointSessionEventList:
		req, err := gateway.DecodeInput[protocol.SessionEventListInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.SessionEventList(ctx, req))
	case protocol.EndpointSessionOpenWorkspace:
		req, err := gateway.DecodeInput[protocol.SessionOpenWorkspaceInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.SessionOpenWorkspace(ctx, req))
	case protocol.EndpointSessionCloseWorkspace:
		req, err := gateway.DecodeInput[protocol.SessionCloseWorkspaceInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.agent.SessionCloseWorkspace(ctx, req.Id)
	case protocol.EndpointSessionSend:
		req, err := gateway.DecodeInput[protocol.SessionSendInput](payload)
		if err != nil {
			return nil, err
		}
		if err := r.d.agent.SessionSend(ctx, req); err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.SessionGet(ctx, req.Id))
	case protocol.EndpointSessionRespondPermission:
		req, err := gateway.DecodeInput[protocol.SessionRespondPermissionInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.agent.SessionRespondPermission(ctx, req)
	case protocol.EndpointSessionRespondInteraction:
		req, err := gateway.DecodeInput[protocol.SessionRespondInteractionInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.agent.SessionRespondInteraction(ctx, req)
	case protocol.EndpointSessionSetConfig:
		req, err := gateway.DecodeInput[protocol.SessionSetConfigInput](payload)
		if err != nil {
			return nil, err
		}
		if err := r.d.agent.SessionSetConfig(ctx, req); err != nil {
			return nil, err
		}
		s, err := r.d.agent.SessionGet(ctx, req.Id)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(protocol.SessionWorkspace{
			Id:      s.Id,
			Session: s,
			Model:   req.Model,
			Effort:  req.Effort,
		})
	case protocol.EndpointSessionChildTranscript:
		req, err := gateway.DecodeInput[protocol.SessionChildTranscriptInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.SessionChildTranscript(ctx, req))
	case protocol.EndpointSessionCompact:
		req, err := gateway.DecodeInput[protocol.SessionCompactInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.SessionCompact(ctx, req.Id))
	case protocol.EndpointSessionRunCode:
		req, err := gateway.DecodeInput[protocol.SessionRunCodeInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.SessionRunCode(ctx, req))
	case protocol.EndpointSessionEvalCreate:
		req, err := gateway.DecodeInput[protocol.SessionEvalRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.agent.SessionEvalCreate(ctx, req))
	case protocol.EndpointSessionApprovalList:
		req, err := gateway.DecodeInput[protocol.SessionApprovalListInput](payload)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(r.d.agent.SessionApprovalList(ctx, req))
	case protocol.EndpointSessionApprovalResolve:
		req, err := gateway.DecodeInput[protocol.SessionApprovalResolveInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.agent.SessionApprovalResolve(ctx, req)

	// ── Issues ───────────────────────────────────────────────────────────────
	case protocol.EndpointIssueConversationGet:
		req, err := gateway.DecodeInput[protocol.IssueConversationGetInput](payload)
		if err != nil {
			return nil, err
		}
		if _, err := r.d.issue.Get(ctx, req.Id); err != nil {
			return nil, err
		}
		return gateway.EncodeResult((*string)(nil))
	case protocol.EndpointIssueGithubList:
		req, err := gateway.DecodeInput[protocol.IssueGithubListInput](payload)
		if err != nil {
			return nil, err
		}
		if _, err := r.d.issue.Get(ctx, req.Id); err != nil {
			return nil, err
		}
		return gateway.EncodeResult([]protocol.GitHubRef{})
	case protocol.EndpointIssueCommentList:
		req, err := gateway.DecodeInput[protocol.IssueCommentListInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.issue.CommentList(ctx, req.Id))
	case protocol.EndpointIssueCommentCreate:
		req, err := gateway.DecodeInput[protocol.IssueCommentCreateInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.issue.CommentCreate(ctx, req))
	case protocol.EndpointIssueCommentDelete:
		req, err := gateway.DecodeInput[protocol.IssueCommentDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.issue.CommentDelete(ctx, req.Id, req.CommentId)
	case protocol.EndpointIssueDiffGet:
		req, err := gateway.DecodeInput[protocol.IssueDiffGetInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.issue.Diff(ctx, req.Id))
	case protocol.EndpointIssueHistoryList:
		return gateway.EncodeResult(r.d.issue.HistoryList(ctx))
	case protocol.EndpointIssueList:
		req, err := gateway.DecodeInput[protocol.IssueFilter](payload)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(r.d.issue.List(ctx, req))
	case protocol.EndpointIssueReview:
		req, err := gateway.DecodeInput[protocol.IssueReviewInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.issue.Review(ctx, req))
	case protocol.EndpointIssueSplit:
		req, err := gateway.DecodeInput[protocol.IssueSplitInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.issue.Split(ctx, req))
	case protocol.EndpointIssueGet:
		req, err := gateway.DecodeInput[protocol.IssueGetInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.issue.Get(ctx, req.Id))
	case protocol.EndpointIssueRunList:
		req, err := gateway.DecodeInput[protocol.IssueRunListInput](payload)
		if err != nil {
			return nil, err
		}
		if _, err := r.d.issue.Get(ctx, req.Id); err != nil {
			return nil, err
		}
		return gateway.EncodeResult([]protocol.Run{})
	case protocol.EndpointIssueTimelineGet:
		req, err := gateway.DecodeInput[protocol.IssueTimelineGetInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.issue.Timeline(ctx, req.Id))
	case protocol.EndpointIssueCreate:
		req, err := gateway.DecodeInput[protocol.IssueRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.issue.Create(ctx, req))
	case protocol.EndpointIssueUpdate:
		req, err := gateway.DecodeInput[protocol.IssueUpdateInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.issue.Update(ctx, req))
	case protocol.EndpointIssueEvidenceAttach:
		req, err := gateway.DecodeInput[protocol.IssueEvidenceInput](payload)
		if err != nil {
			return nil, err
		}
		if _, err := r.d.issue.Get(ctx, req.Id); err != nil {
			return nil, err
		}
		return gateway.EncodeResult([]protocol.ComparePair{})
	case protocol.EndpointIssueDelete:
		req, err := gateway.DecodeInput[protocol.IssueDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.issue.Delete(ctx, req.Id)
	case protocol.EndpointIssuePreviewDelete:
		req, err := gateway.DecodeInput[protocol.IssueDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.issue.PreviewDelete(ctx, req.Id))
	case protocol.EndpointIssueStatusUpdate:
		req, err := gateway.DecodeInput[protocol.IssueStatusUpdateInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.issue.UpdateStatus(ctx, req))
	case protocol.EndpointIssueStatusPreviewUpdate:
		req, err := gateway.DecodeInput[protocol.IssueStatusUpdateInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.issue.PreviewStatusUpdate(ctx, req))
	case protocol.EndpointIssueRefine:
		req, err := gateway.DecodeInput[protocol.IssueRefineInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.issue.Refine(ctx, req))
	case protocol.EndpointIssueRetroGet:
		req, err := gateway.DecodeInput[protocol.IssueRetroGetInput](payload)
		if err != nil {
			return nil, err
		}
		win := protocol.RetroWindowDays7
		if req.Window != nil {
			win = *req.Window
		}
		return gateway.EncodeResult(r.d.issue.Retro(ctx, win))
	case protocol.EndpointIssueDigestGet:
		return gateway.EncodeResult(r.d.issue.Digest(ctx))
	case protocol.EndpointIssueTriageList:
		return gateway.EncodeResult(r.d.issue.TriageList(ctx))
	case protocol.EndpointIssueTriageSuggest:
		req, err := gateway.DecodeInput[protocol.BacklogTriageSuggestInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.issue.TriageSuggest(ctx, req))
	case protocol.EndpointIssueTriageConfirm:
		req, err := gateway.DecodeInput[protocol.BacklogTriageConfirmInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.issue.TriageConfirm(ctx, req.Id))
	case protocol.EndpointIssueTriageDismiss:
		req, err := gateway.DecodeInput[protocol.BacklogTriageDismissInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.issue.TriageDismiss(ctx, req.Id)

	// ── Crons ────────────────────────────────────────────────────────────────
	case protocol.EndpointCronCreate:
		req, err := gateway.DecodeInput[protocol.CronRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.cron.Create(ctx, req))
	case protocol.EndpointCronList:
		return gateway.EncodeResult(r.d.cron.List(ctx))
	case protocol.EndpointCronUpdate:
		req, err := gateway.DecodeInput[protocol.CronUpdateInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.cron.Update(ctx, req)
	case protocol.EndpointCronDelete:
		req, err := gateway.DecodeInput[protocol.CronDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.cron.Delete(ctx, req.Id)
	case protocol.EndpointCronPreviewDelete:
		req, err := gateway.DecodeInput[protocol.CronDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.cron.PreviewDelete(ctx, req.Id))

	// ── Channels ─────────────────────────────────────────────────────────────
	case protocol.EndpointChannelMessageSend:
		req, err := gateway.DecodeInput[protocol.SayRequest](payload)
		if err != nil {
			return nil, err
		}
		_, err = r.d.channel.Send(ctx, req)
		return nil, err
	case protocol.EndpointChannelCreate:
		req, err := gateway.DecodeInput[protocol.ChannelRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.channel.Create(ctx, req))
	case protocol.EndpointChannelUpdate:
		req, err := gateway.DecodeInput[protocol.ChannelUpdateInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.channel.Update(ctx, req)
	case protocol.EndpointChannelMessageList:
		req, err := gateway.DecodeInput[protocol.ChannelMessageListInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.channel.MessageList(ctx, req))
	case protocol.EndpointChannelMarkRead:
		req, err := gateway.DecodeInput[protocol.ChannelMarkReadInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.channel.MarkRead(ctx, req)
	case protocol.EndpointChannelMessageUpdate:
		req, err := gateway.DecodeInput[protocol.MessageEdit](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.channel.MessageUpdate(ctx, req))
	case protocol.EndpointChannelMessageDelete:
		req, err := gateway.DecodeInput[protocol.ChannelMessageDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.channel.MessageDelete(ctx, req.Id)
	case protocol.EndpointChannelMessagePreviewDelete:
		req, err := gateway.DecodeInput[protocol.ChannelMessageDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.channel.MessagePreviewDelete(ctx, req.Id))
	case protocol.EndpointChannelMessageSearch:
		req, err := gateway.DecodeInput[protocol.MessageSearch](payload)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(r.d.channel.MessageSearch(ctx, req))
	case protocol.EndpointChannelReactionSet:
		req, err := gateway.DecodeInput[protocol.ReactionSet](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.channel.ReactionSet(ctx, req))
	case protocol.EndpointChannelPinSet:
		req, err := gateway.DecodeInput[protocol.ChannelPinSetInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.channel.PinSet(ctx, req))
	case protocol.EndpointChannelPinList:
		req, err := gateway.DecodeInput[protocol.ChannelPinListInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.channel.PinList(ctx, req.Id))
	case protocol.EndpointChannelThreadCreate:
		req, err := gateway.DecodeInput[protocol.ChannelThreadCreateInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.channel.ThreadCreate(ctx, req))
	case protocol.EndpointChannelArchiveSet:
		req, err := gateway.DecodeInput[protocol.OnSet](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.channel.ArchiveSet(ctx, req)
	case protocol.EndpointChannelDelete:
		req, err := gateway.DecodeInput[protocol.ChannelPinListInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.channel.Delete(ctx, req.Id)
	case protocol.EndpointChannelPreviewDelete:
		req, err := gateway.DecodeInput[protocol.ChannelPinListInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.channel.PreviewDelete(ctx, req.Id))
	case protocol.EndpointChannelDirectCreate:
		req, err := gateway.DecodeInput[protocol.ChannelDirectCreateInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.channel.DirectCreate(ctx, req))
	case protocol.EndpointChannelNotifySet:
		req, err := gateway.DecodeInput[protocol.NotifyRequest](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.channel.NotifySet(ctx, req)
	case protocol.EndpointChannelMarkUnread:
		req, err := gateway.DecodeInput[protocol.ChannelMarkUnreadInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.channel.MarkUnread(ctx, req)
	case protocol.EndpointChannelList:
		return gateway.EncodeResult(r.d.channel.List(ctx))
	case protocol.EndpointChannelUnreadList:
		return gateway.EncodeResult(r.d.channel.UnreadList(ctx))

	// ── Connectors ───────────────────────────────────────────────────────────
	case protocol.EndpointConnectorLogin:
		req, err := gateway.DecodeInput[protocol.ConnectorLoginInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.connector.Login(ctx, req))
	case protocol.EndpointConnectorVerify:
		req, err := gateway.DecodeInput[protocol.ConnectorVerifyInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.connector.Verify(ctx, req))
	case protocol.EndpointConnectorLogout:
		req, err := gateway.DecodeInput[protocol.ConnectorLogoutInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.connector.Logout(ctx, req))
	case protocol.EndpointConnectorChannelSet:
		req, err := gateway.DecodeInput[protocol.ConnectorChannelSetInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.connector.SetChannel(ctx, req))

	// ── Media / Library / Attachments / Voice ────────────────────────────────
	case protocol.EndpointMediaDialogueCreate:
		req, err := gateway.DecodeInput[protocol.MediaSpeakersRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.DialogueCreate(ctx, req))
	case protocol.EndpointMediaVoiceDesignCreate:
		req, err := gateway.DecodeInput[protocol.MediaVoiceDesignRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.VoiceDesignCreate(ctx, req))
	case protocol.EndpointMediaCloneCreate:
		req, err := gateway.DecodeInput[protocol.MediaCloneRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.CloneCreate(ctx, req))
	case protocol.EndpointMediaTranscriptionCreate:
		req, err := gateway.DecodeInput[protocol.MediaTranscriptionRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.TranscriptionCreate(ctx, req))
	case protocol.EndpointMediaAudioResume:
		req, err := gateway.DecodeInput[protocol.MediaJobRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.AudioResume(ctx, req.Id))
	case protocol.EndpointMediaAudioPreviewCleanup:
		req, err := gateway.DecodeInput[protocol.MediaJobRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.AudioPreviewCleanup(ctx, req.Id))
	case protocol.EndpointMediaAudioCleanup:
		req, err := gateway.DecodeInput[protocol.MediaJobRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.AudioCleanup(ctx, req.Id))
	case protocol.EndpointMediaInputCreate:
		req, err := gateway.DecodeInput[protocol.MediaInputRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.InputCreate(ctx, req))
	case protocol.EndpointMediaInputAdopt:
		req, err := gateway.DecodeInput[protocol.MediaInputAdoptInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.InputAdopt(ctx, req.Attachment))
	case protocol.EndpointMediaInputList:
		return gateway.EncodeResult(r.d.media.InputList(ctx))
	case protocol.EndpointMediaInputDelete:
		req, err := gateway.DecodeInput[protocol.MediaJobRequest](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.media.InputDelete(ctx, req.Id)
	case protocol.EndpointMediaInputPreviewDelete:
		req, err := gateway.DecodeInput[protocol.MediaJobRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.InputPreviewDelete(ctx, req.Id))
	case protocol.EndpointMediaImageCreate:
		req, err := gateway.DecodeInput[protocol.MediaImageRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.ImageCreate(ctx, req))
	case protocol.EndpointMediaUnderstandingCreate:
		req, err := gateway.DecodeInput[protocol.MediaUnderstandingRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.UnderstandingCreate(ctx, req))
	case protocol.EndpointMediaUnderstandingAuthorize:
		req, err := gateway.DecodeInput[protocol.MediaUnderstandingAuthorizationRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.UnderstandingAuthorize(ctx, req))
	case protocol.EndpointMediaUnderstandingStart:
		req, err := gateway.DecodeInput[protocol.MediaJobRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.UnderstandingStart(ctx, req.Id))
	case protocol.EndpointMediaSpeechCreate:
		req, err := gateway.DecodeInput[protocol.MediaSpeechRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.SpeechCreate(ctx, req))
	case protocol.EndpointMediaSpeechResume:
		req, err := gateway.DecodeInput[protocol.MediaJobRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.SpeechResume(ctx, req.Id))
	case protocol.EndpointMediaUnderstandingCleanup:
		req, err := gateway.DecodeInput[protocol.MediaJobRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.UnderstandingCleanup(ctx, req.Id))
	case protocol.EndpointMediaJobGet:
		req, err := gateway.DecodeInput[protocol.MediaJobRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.JobGet(ctx, req.Id))
	case protocol.EndpointMediaJobCancel:
		req, err := gateway.DecodeInput[protocol.MediaJobRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.JobCancel(ctx, req.Id))
	case protocol.EndpointMediaJobPreviewRelease:
		req, err := gateway.DecodeInput[protocol.MediaJobRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.JobPreviewRelease(ctx, req.Id))
	case protocol.EndpointMediaJobRelease:
		req, err := gateway.DecodeInput[protocol.MediaJobRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.JobRelease(ctx, req.Id))
	case protocol.EndpointMediaJobDownload:
		req, err := gateway.DecodeInput[protocol.MediaJobRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.JobDownload(ctx, req.Id))
	case protocol.EndpointMediaJobList:
		return gateway.EncodeResult(r.d.media.JobList(ctx))
	case protocol.EndpointLibraryItemList:
		req, err := gateway.DecodeInput[protocol.LibraryListRequest](payload)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(protocol.LibraryItems(r.d.media.LibraryList(ctx, req)))
	case protocol.EndpointLibraryItemAdd:
		req, err := gateway.DecodeInput[protocol.LibraryAddRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.LibraryAdd(ctx, req))
	case protocol.EndpointLibraryItemDelete:
		req, err := gateway.DecodeInput[protocol.LibraryItemDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.media.LibraryDelete(ctx, req.Id)
	case protocol.EndpointLibraryItemPreviewDelete:
		req, err := gateway.DecodeInput[protocol.LibraryItemDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.LibraryPreviewDelete(ctx, req.Id))
	case protocol.EndpointAttachmentCreate:
		req, err := gateway.DecodeInput[protocol.AttachmentUpload](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.AttachmentCreate(ctx, req))
	case protocol.EndpointAttachmentImportPath:
		req, err := gateway.DecodeInput[protocol.AttachmentImportPathInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.media.AttachmentImportPath(ctx, req))
	case protocol.EndpointVoiceMossVerify:
		return encodePair(r.d.voice.VerifyMoss(ctx))

	// ── Notes & Entity Links ─────────────────────────────────────────────────
	case protocol.EndpointNoteList:
		req, err := gateway.DecodeInput[protocol.NoteListRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.List(ctx, req))
	case protocol.EndpointNoteGet:
		req, err := gateway.DecodeInput[protocol.NoteGetInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.Get(ctx, req.ID))
	case protocol.EndpointNoteContentGet:
		req, err := gateway.DecodeInput[protocol.NoteReadRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.ContentGet(ctx, req))
	case protocol.EndpointNoteCreate:
		req, err := gateway.DecodeInput[protocol.NoteRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.Create(ctx, req))
	case protocol.EndpointNoteVersionCreate:
		req, err := gateway.DecodeInput[protocol.NoteVersionRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.VersionCreate(ctx, req))
	case protocol.EndpointNoteUpdate:
		req, err := gateway.DecodeInput[protocol.NoteUpdateRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.Update(ctx, req))
	case protocol.EndpointNoteDelete:
		req, err := gateway.DecodeInput[protocol.NoteDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.note.Delete(ctx, req.ID)
	case protocol.EndpointNotePreviewDelete:
		req, err := gateway.DecodeInput[protocol.NoteDeleteInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.PreviewDelete(ctx, req.ID))
	case protocol.EndpointNoteTreeMove:
		req, err := gateway.DecodeInput[protocol.NoteTreeMoveRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.TreeMove(ctx, req))
	case protocol.EndpointNoteLinkList:
		req, err := gateway.DecodeInput[protocol.EntityLinkListRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.LinkList(ctx, req))
	case protocol.EndpointEntityLinkList:
		req, err := gateway.DecodeInput[protocol.EntityLinkListRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.EntityLinkList(ctx, req))
	case protocol.EndpointEntityLinkUpsert:
		req, err := gateway.DecodeInput[protocol.EntityLinkUpsertRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.EntityLinkUpsert(ctx, req))
	case protocol.EndpointEntityLinkDelete:
		req, err := gateway.DecodeInput[protocol.EntityLinkDeleteRequest](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.note.EntityLinkDelete(ctx, req)
	case protocol.EndpointNoteDocView:
		req, err := gateway.DecodeInput[protocol.NoteDocViewRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.DocView(ctx, req))
	case protocol.EndpointNoteDocAppendBlock:
		req, err := gateway.DecodeInput[protocol.NoteDocAppendBlockRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.DocAppendBlock(ctx, req))
	case protocol.EndpointNoteDocApplyOps:
		req, err := gateway.DecodeInput[protocol.NoteDocApplyOpsRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.DocApplyOps(ctx, req))
	case protocol.EndpointNoteCanvasAllocateFrame:
		req, err := gateway.DecodeInput[protocol.NoteCanvasAllocateFrameRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.CanvasAllocateFrame(ctx, req))
	case protocol.EndpointNoteCanvasDrawFlowchart:
		req, err := gateway.DecodeInput[protocol.NoteCanvasDrawFlowchartRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.CanvasDrawFlowchart(ctx, req))
	case protocol.EndpointNoteCanvasAddSticky:
		req, err := gateway.DecodeInput[protocol.NoteCanvasAddStickyRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.CanvasAddSticky(ctx, req))
	case protocol.EndpointNoteCanvasPinImage:
		req, err := gateway.DecodeInput[protocol.NoteCanvasPinImageRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.CanvasPinImage(ctx, req))
	case protocol.EndpointNoteCanvasApplyTemplate:
		req, err := gateway.DecodeInput[protocol.NoteCanvasApplyTemplateRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.CanvasApplyTemplate(ctx, req))
	case protocol.EndpointNoteCanvasMeetingWrapUp:
		req, err := gateway.DecodeInput[protocol.NoteCanvasMeetingWrapUpRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.CanvasMeetingWrapUp(ctx, req))
	case protocol.EndpointNoteCanvasPatch:
		req, err := gateway.DecodeInput[protocol.NoteCanvasPatchRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.CanvasPatch(ctx, req))
	case protocol.EndpointNoteBaseView:
		req, err := gateway.DecodeInput[protocol.BaseViewRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.BaseView(ctx, req))
	case protocol.EndpointNoteBaseUpsertRow:
		req, err := gateway.DecodeInput[protocol.BaseUpsertRowRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.BaseUpsertRow(ctx, req))
	case protocol.EndpointNoteBaseCreate:
		req, err := gateway.DecodeInput[protocol.BaseCreateRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.BaseCreate(ctx, req))
	case protocol.EndpointNoteBaseColumnMutate:
		req, err := gateway.DecodeInput[protocol.BaseColumnMutateRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.BaseColumnMutate(ctx, req))
	case protocol.EndpointNoteBaseViewMutate:
		req, err := gateway.DecodeInput[protocol.BaseViewMutateRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.BaseViewMutate(ctx, req))
	case protocol.EndpointNoteBaseRowMutate:
		req, err := gateway.DecodeInput[protocol.BaseRowMutateRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.BaseRowMutate(ctx, req))
	case protocol.EndpointNoteBaseRunAgentColumn:
		req, err := gateway.DecodeInput[protocol.BaseRunAgentColumnRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.BaseRunAgentColumn(ctx, req))
	case protocol.EndpointNoteAnnotationUpsert:
		req, err := gateway.DecodeInput[protocol.NoteAnnotationUpsertRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.AnnotationUpsert(ctx, req))
	case protocol.EndpointNoteAnnotationDelete:
		req, err := gateway.DecodeInput[protocol.NoteAnnotationDeleteRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.AnnotationDelete(ctx, req))
	case protocol.EndpointNoteBaseSyncReview:
		req, err := gateway.DecodeInput[protocol.NoteReviewSyncRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.BaseSyncReview(ctx, req))
	case protocol.EndpointNoteTypeList:
		return gateway.EncodeResult(r.d.note.TypeList(ctx))
	case protocol.EndpointNoteTypeRead:
		req, err := gateway.DecodeInput[protocol.NoteTypeReadRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.TypeRead(ctx, req))
	case protocol.EndpointNoteFileList:
		req, err := gateway.DecodeInput[protocol.NoteFileListRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.FileList(ctx, req))
	case protocol.EndpointNoteFileGet:
		req, err := gateway.DecodeInput[protocol.NoteFileGetRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.FileGet(ctx, req))
	case protocol.EndpointNoteFileWrite:
		req, err := gateway.DecodeInput[protocol.NoteFileWriteRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.FileWrite(ctx, req))
	case protocol.EndpointNoteFileDelete:
		req, err := gateway.DecodeInput[protocol.NoteFileDeleteRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.FileDelete(ctx, req))
	case protocol.EndpointNoteSuggestionList:
		req, err := gateway.DecodeInput[protocol.NoteSuggestionListInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.SuggestionList(ctx, req.ID))
	case protocol.EndpointNoteSuggestionCreate:
		req, err := gateway.DecodeInput[protocol.NoteSuggestionCreateInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.SuggestionCreate(ctx, req))
	case protocol.EndpointNoteSuggestionAccept:
		req, err := gateway.DecodeInput[protocol.NoteSuggestionAcceptInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.SuggestionAccept(ctx, req))
	case protocol.EndpointNoteSuggestionReject:
		req, err := gateway.DecodeInput[protocol.NoteSuggestionAcceptInput](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.SuggestionReject(ctx, req))
	case protocol.EndpointNotePresenceUpdate:
		req, err := gateway.DecodeInput[protocol.NotePresenceUpdateRequest](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.note.PresenceUpdate(ctx, req)
	case protocol.EndpointNoteHistoryList:
		req, err := gateway.DecodeInput[protocol.NoteHistoryListRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.HistoryList(ctx, req))
	case protocol.EndpointNoteHistoryPreview:
		req, err := gateway.DecodeInput[protocol.NoteHistoryPreviewRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.HistoryPreview(ctx, req))
	case protocol.EndpointNoteHistoryRestore:
		req, err := gateway.DecodeInput[protocol.NoteHistoryRestoreRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.HistoryRestore(ctx, req))
	case protocol.EndpointNoteHistoryFork:
		req, err := gateway.DecodeInput[protocol.NoteHistoryForkRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.HistoryFork(ctx, req))
	case protocol.EndpointNoteHistoryUndoOrigin:
		req, err := gateway.DecodeInput[protocol.NoteHistoryUndoOriginRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.HistoryUndoOrigin(ctx, req))
	case protocol.EndpointNoteHistoryCompact:
		req, err := gateway.DecodeInput[protocol.NoteHistoryCompactRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.HistoryCompact(ctx, req))
	case protocol.EndpointNoteCollabExport:
		req, err := gateway.DecodeInput[protocol.NoteCollabExportRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.CollabExport(ctx, req))
	case protocol.EndpointNoteCollabImport:
		req, err := gateway.DecodeInput[protocol.NoteCollabImportRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.CollabImport(ctx, req))
	case protocol.EndpointNoteCoverSet:
		req, err := gateway.DecodeInput[protocol.NoteCoverSetRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.CoverSet(ctx, req))
	case protocol.EndpointNoteAssetImport:
		req, err := gateway.DecodeInput[protocol.NoteAssetImportRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.AssetImport(ctx, req))
	case protocol.EndpointNoteExportHtml:
		req, err := gateway.DecodeInput[protocol.NoteExportHtmlRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.ExportHtml(ctx, req))
	case protocol.EndpointNoteEmbedUnfurl:
		req, err := gateway.DecodeInput[protocol.NoteEmbedUnfurlRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.note.EmbedUnfurl(ctx, req))

	// ── Provider / Setting / Health / Debug / Remote / Game ──────────────────
	case protocol.EndpointProviderGet:
		return gateway.EncodeResult(r.d.provider.Get())
	case protocol.EndpointProviderUpdate:
		req, err := gateway.DecodeInput[protocol.ProviderUpdate](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.provider.Update(req))
	case protocol.EndpointProviderVerify:
		req, err := gateway.DecodeInput[protocol.ProviderVerifyRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.provider.Verify(ctx, req))
	case protocol.EndpointProviderVoiceList:
		req, err := gateway.DecodeInput[protocol.ProviderVoiceRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.provider.ListVoices(ctx, req))
	case protocol.EndpointSettingGet:
		return gateway.EncodeResult(r.d.setting.Get())
	case protocol.EndpointSettingValidate:
		req, err := gateway.DecodeInput[protocol.SettingsUpdate](payload)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(r.d.setting.Validate(req))
	case protocol.EndpointSettingUpdate:
		req, err := gateway.DecodeInput[protocol.SettingsUpdate](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.setting.Update(req))
	case protocol.EndpointServerHealthGet:
		return gateway.EncodeResult(protocol.Health{Ok: true, Version: r.d.store.Version})
	case protocol.EndpointDebugSnapshot:
		return encodePair(r.d.debug.Snapshot(ctx))
	case protocol.EndpointDebugTimelineList:
		req, err := gateway.DecodeInput[protocol.DebugTimelineQuery](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.debug.TimelineList(req))
	case protocol.EndpointDebugTimelineClear:
		return nil, r.d.debug.TimelineClear()
	case protocol.EndpointDebugTrajectoryList:
		return encodePair(r.d.debug.TrajectoryList(ctx))
	case protocol.EndpointDebugTrajectoryGet:
		req, err := gateway.DecodeInput[protocol.DebugTrajectoryGetRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.debug.TrajectoryGet(ctx, req))
	case protocol.EndpointDebugTrajectoryExport:
		req, err := gateway.DecodeInput[protocol.DebugTrajectoryExportRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.debug.TrajectoryExport(ctx, req))
	case protocol.EndpointDebugOverrideSet:
		req, err := gateway.DecodeInput[protocol.DebugOverrideConfig](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.debug.OverrideSet(req))
	case protocol.EndpointDebugBundleExport:
		return encodePair(r.d.debug.BundleExport(ctx))
	case protocol.EndpointRemoteStatus:
		return gateway.EncodeResult(r.d.remote.Status(ctx))
	case protocol.EndpointRemoteEnable:
		req, err := gateway.DecodeInput[protocol.RemoteEnableRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.remote.Enable(ctx, caller, req))
	case protocol.EndpointRemoteDisable:
		return encodePair(r.d.remote.Disable(ctx, caller))
	case protocol.EndpointRemotePairCreate:
		return encodePair(r.d.remote.CreatePairCode(ctx, caller))
	case protocol.EndpointRemotePairExchange:
		req, err := gateway.DecodeInput[protocol.RemotePairExchangeRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.remote.ExchangePairCode(ctx, caller, req))
	case protocol.EndpointRemoteDeviceRevoke:
		req, err := gateway.DecodeInput[protocol.RemoteDeviceRevokeRequest](payload)
		if err != nil {
			return nil, err
		}
		return nil, r.d.remote.RevokeDevice(ctx, caller, req)
	case protocol.EndpointRemoteDeviceRotate:
		return encodePair(r.d.remote.RotateDeviceToken(ctx, caller))
	case protocol.EndpointRemoteMediaSign:
		req, err := gateway.DecodeInput[protocol.RemoteMediaSignRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.remote.SignMedia(ctx, caller, req))
	case protocol.EndpointRemoteWhoami:
		return encodePair(r.d.remote.Whoami(ctx, caller))
	case protocol.EndpointGameShopList:
		return gateway.EncodeResult(r.d.game.ShopList())
	case protocol.EndpointGameShopBuy:
		req, err := gateway.DecodeInput[protocol.ShopPurchaseRequest](payload)
		if err != nil {
			return nil, err
		}
		return encodePair(r.d.game.ShopBuy(ctx, req))
	default:
		return nil, protocol.NewApiError(protocol.BizCodeRouteNotFound, "unhandled endpoint")
	}
}

func encodePair[T any](v T, apiErr *protocol.ApiError) (json.RawMessage, *protocol.ApiError) {
	if apiErr != nil {
		return nil, apiErr
	}
	return gateway.EncodeResult(v)
}
