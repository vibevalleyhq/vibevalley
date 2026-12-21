package server

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/game"
	domainmedia "vibevalley.dev/vibevalley/internal/media"
	"vibevalley.dev/vibevalley/internal/protocol"
	debugproto "vibevalley.dev/vibevalley/internal/protocol/debug"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/server/storage"
	svcconnector "vibevalley.dev/vibevalley/internal/server/svc/connector"
	svccron "vibevalley.dev/vibevalley/internal/server/svc/cron"
	"vibevalley.dev/vibevalley/pkg/computer"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

const (
	mediaAnnouncementOutboxTopic       = "media.announcement"
	mediaAnnouncementRetryBackoffMS    = 5_000
	mediaAnnouncementMaxOutboxAttempts = 5
)

const (
	maintenanceIntervalMS     int64 = int64(time.Hour / time.Millisecond)
	outboxDoneRetentionMS     int64 = 7 * 24 * int64(time.Hour/time.Millisecond)
	departedEventRetentionMS  int64 = 30 * 24 * int64(time.Hour/time.Millisecond)
	settledInboxRetentionMS   int64 = 30 * 24 * int64(time.Hour/time.Millisecond)
	activeEventsKeepPerSess   int64 = 2000
	noteChangesKeepPerNote    int64 = 500
	maintenanceBatchLimit           = 500
	orphanMediaMaxAge               = 7 * 24 * time.Hour
	turnAttachmentMaxAge            = 7 * 24 * time.Hour
	feedFlushDebounceInterval       = 75 * time.Millisecond
)

// MaintenanceReport summarizes rows and files removed by one RunMaintenance pass.
type MaintenanceReport struct {
	OutboxPruned          int64
	DepartedEventsPruned  int64
	ExcessEventsPruned    int64
	SettledInboxPruned    int64
	NoteChangesPruned     int64
	MediaInputsSwept      int
	OrphanMediaBlobsSwept int
	TurnAttachmentsSwept  int
}

// Orchestration is the L4 cross-domain workflow coordinator.
// L3 services under internal/server/svc/* never import each other; cross-domain reactions
// (voice fast tools -> issue/channel/note/session, connector <-> channel bridge, retention) live here.
type Orchestration struct {
	*serverServices
	store             *serverEnv
	projector         *Projector
	lastPruneAtMS     atomic.Int64
	lastHeartbeatAtMS atomic.Int64
	heartbeatMu       sync.Mutex
	heartbeatSeen     map[string]int64
	dispOnce          sync.Once
	chanDisp          *channelAgentDispatcher
}

// StartOrchestration wires cross-domain workflow hooks and starts background maintenance tasks.
func StartOrchestration(
	store *serverEnv,
	svcs *serverServices,
	projector *Projector,
	tickCrons bool,
) *Orchestration {
	o := &Orchestration{
		serverServices: svcs,
		store:          store,
		projector:      projector,
	}

	// Cross-domain workflow wiring:
	// 1. Bidirectional channel <-> connector bridge + channel teammate routing.
	if o.channel != nil && o.agent != nil {
		o.channel.SeedDefaultChannelAgents(context.Background(), o.agent.List(context.Background()))
		o.channel.SetOnChannelEnvChanged(func(envCtx context.Context, chID string) {
			o.agent.ResetChannelSessionsForChannel(envCtx, chID, "")
		})
	}
	o.connector.SetHost(o)
	o.channel.SetOnNewMessage(func(msgCtx context.Context, msg protocol.ChatMessage) {
		o.connector.OfferChannelMessage(msgCtx, msg, o.channel.DefaultChannelID(msgCtx))
		o.maybeDispatchChannelAgent(msgCtx, msg)
	})
	o.connector.Start(context.Background())

	// 2. Voice fast-tool delegation runner across all 7 canonical fast tools.
	o.voice.SetRunner(o)

	// 3. Transactional media.announcement outbox relay into collaboration channels.
	if store != nil && store.SQL != nil && store.SQL.Outbox != nil && o.media != nil && o.channel != nil {
		_, _ = store.SQL.Outbox.RecoverProcessingByTopic(context.Background(), mediaAnnouncementOutboxTopic, store.NowMS())
		o.drainMediaOutbox(context.Background())
		if store.Tasks != nil {
			annCh, unsubAnn := o.media.SubscribeAnnouncements()
			store.Tasks.Go("orchestration.media-announcements", func(ctx context.Context) {
				defer unsubAnn()
				o.drainMediaOutbox(ctx)
				for {
					select {
					case <-ctx.Done():
						return
					case _, open := <-annCh:
						if !open {
							return
						}
						o.drainMediaOutbox(ctx)
					}
				}
			})
		}
	}

	// 4. Debounced StateFeed projection flusher (coalesces MarkDirty bursts within 75ms).
	if store != nil && store.Feed != nil && store.Tasks != nil {
		store.Tasks.Go("orchestration.feed-flusher", func(ctx context.Context) {
			o.runFeedFlusher(ctx)
		})
	}

	// 6. Periodic outbox/cron/retention maintenance on kit/core.TaskGroup (no bare goroutines).
	if tickCrons {
		store.Tasks.Go("orchestration.cron-tick", func(ctx context.Context) {
			ticker := time.NewTicker(20 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					o.tickOnce(ctx)
				}
			}
		})
	}

	return o
}

func (o *Orchestration) runFeedFlusher(ctx context.Context) {
	notify := o.store.Feed.DirtyNotify()
	for {
		select {
		case <-ctx.Done():
			return
		case <-notify:
		}
		timer := time.NewTimer(feedFlushDebounceInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		o.flushDirtySlices(ctx, o.store.Feed.TakeDirty())
	}
}

func (o *Orchestration) flushDirtySlices(ctx context.Context, mask protocol.SliceMask) {
	if o.projector != nil {
		o.projector.Flush(ctx, mask)
	}
}

func (o *Orchestration) tickOnce(ctx context.Context) {
	now := o.store.NowMS()
	if o.store.SQL != nil && o.store.SQL.Outbox != nil {
		_, _ = o.store.SQL.Outbox.ReclaimExpiredLeases(ctx, now)
	}
	o.drainMediaOutbox(ctx)
	o.RunDueCrons(ctx)
	o.maybeRunHeartbeat(ctx, now)
	last := o.lastPruneAtMS.Load()
	if last == 0 || now-last >= maintenanceIntervalMS {
		if o.lastPruneAtMS.CompareAndSwap(last, now) {
			_ = o.RunMaintenance(ctx)
		}
	}
}

func (o *Orchestration) drainMediaOutbox(ctx context.Context) {
	if o == nil || o.store == nil || o.store.SQL == nil || o.store.SQL.Outbox == nil || o.channel == nil {
		return
	}
	for {
		now := o.store.NowMS()
		items, err := o.store.SQL.Outbox.ClaimPendingByTopic(ctx, mediaAnnouncementOutboxTopic, now, 32)
		if err != nil || len(items) == 0 {
			return
		}
		for _, item := range items {
			var ann domainmedia.MediaAnnouncement
			if uerr := json.Unmarshal([]byte(item.PayloadJSON), &ann); uerr != nil {
				_ = o.store.SQL.Outbox.Fail(ctx, item.ID, "invalid media.announcement payload: "+uerr.Error())
				continue
			}
			targetCh := strings.TrimSpace(ann.Channel)
			if targetCh == "" {
				targetCh = o.channel.DefaultChannelID(ctx)
			}
			sendKey := strings.TrimSpace(ann.SendKey)
			if sendKey == "" {
				sendKey = fmt.Sprintf("media-outbox:%d", item.ID)
			}
			attachments := ann.Attachments
			sayReq := protocol.SayRequest{
				Id:          targetCh,
				Text:        ann.Text,
				Attachments: &attachments,
				SendKey:     &sendKey,
			}
			if agentID := strings.TrimSpace(ann.From); agentID != "" {
				fromPID := protocol.ParticipantAgent(agentID)
				sayReq.From = &fromPID
				sayReq.Agent = &agentID
			}
			_, apiErr := o.channel.Send(ctx, sayReq)
			if apiErr != nil && apiErr.BizCode == protocol.BizCodeChannelNotFound {
				fallback := o.channel.DefaultChannelID(ctx)
				if fallback != "" && fallback != targetCh {
					sayReq.Id = fallback
					_, apiErr = o.channel.Send(ctx, sayReq)
				}
			}
			if apiErr != nil {
				if item.Attempts >= mediaAnnouncementMaxOutboxAttempts {
					_ = o.store.SQL.Outbox.Fail(ctx, item.ID, apiErr.Message)
				} else {
					_ = o.store.SQL.Outbox.Reschedule(ctx, item.ID, now+mediaAnnouncementRetryBackoffMS, apiErr.Message)
				}
				continue
			}
			_ = o.store.SQL.Outbox.Complete(ctx, item.ID)
		}
	}
}

// RunMaintenance executes one bounded retention pass across connector history, SQL tables,
// expired media inputs/blobs, and stale turn-attachment files.
func (o *Orchestration) RunMaintenance(ctx context.Context) MaintenanceReport {
	var rep MaintenanceReport
	now := o.store.NowMS()

	if o.connector != nil {
		o.connector.PruneHistory(ctx)
	}

	if o.store.SQL != nil {
		if o.store.SQL.Outbox != nil {
			if n, err := o.store.SQL.Outbox.PruneDoneBatch(ctx, now-outboxDoneRetentionMS, maintenanceBatchLimit); err == nil {
				rep.OutboxPruned = n
			}
		}
		if o.store.SQL.Session != nil {
			if n, err := o.store.SQL.Session.PruneDepartedEventsBatch(ctx, now-departedEventRetentionMS, maintenanceBatchLimit); err == nil {
				rep.DepartedEventsPruned = n
			}
			if n, err := o.store.SQL.Session.PruneExcessActiveEventsBatch(ctx, activeEventsKeepPerSess, maintenanceBatchLimit); err == nil {
				rep.ExcessEventsPruned = n
			}
			if n, err := o.store.SQL.Session.PruneSettledInboxBatch(ctx, now-settledInboxRetentionMS, maintenanceBatchLimit); err == nil {
				rep.SettledInboxPruned = n
			}
		}
		if o.store.SQL.Note != nil {
			if n, err := o.store.SQL.Note.PruneExcessNoteChangesBatch(ctx, noteChangesKeepPerNote, maintenanceBatchLimit); err == nil {
				rep.NoteChangesPruned = n
			}
		}
		if o.store.SQL.Storage != nil {
			if ids, err := o.store.SQL.Storage.ListSweepableMediaInputIDs(ctx, now); err == nil {
				for _, id := range ids {
					marked, markErr := o.store.SQL.Storage.MarkMediaInputDeletingIfUnpinned(ctx, id)
					if markErr != nil || !marked {
						continue
					}
					if o.store.Storage != nil {
						_, _ = o.store.Storage.Delete(ctx, "media_inputs/"+id)
					}
					if delErr := o.store.SQL.Storage.DeleteMediaInput(ctx, id); delErr == nil {
						rep.MediaInputsSwept++
					}
				}
			}
		}
	}

	if o.store.Storage != nil {
		if n, err := storage.SweepOlderThan(ctx, o.store.Storage, "media_inputs/", orphanMediaMaxAge, o.store.Clock); err == nil {
			rep.OrphanMediaBlobsSwept = n
		}
	}

	if strings.TrimSpace(o.store.Home) != "" {
		rep.TurnAttachmentsSwept = sweepOldTurnAttachments(filepath.Join(o.store.Home, "turn-attachments"), time.UnixMilli(now).Add(-turnAttachmentMaxAge))
	}

	return rep
}

func sweepOldTurnAttachments(dir string, cutoff time.Time) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.ModTime().Before(cutoff) {
			if err := os.Remove(filepath.Join(dir, entry.Name())); err == nil {
				removed++
			}
		}
	}
	return removed
}

// ChannelName implements svcconnector.ConnectorHost, resolving a bound channel id to its display title.
func (o *Orchestration) ChannelName(ctx context.Context, channelID *string) string {
	target := ""
	if channelID != nil {
		target = strings.TrimSpace(*channelID)
	}
	if target == "" {
		target = o.channel.DefaultChannelID(ctx)
	}
	return o.channel.ChannelTitle(ctx, target)
}

// HandleInbound implements svcconnector.ConnectorHost, posting inbound IM text idempotently to the bound channel.
func (o *Orchestration) HandleInbound(ctx context.Context, req svcconnector.ConnectorInboundDispatch) (string, string, error) {
	targetCh := o.channel.DefaultChannelID(ctx)
	if req.BoundChannelID != nil && strings.TrimSpace(*req.BoundChannelID) != "" {
		targetCh = strings.TrimSpace(*req.BoundChannelID)
	}
	sendKey := req.SendKey
	msg, apiErr := o.channel.Send(ctx, protocol.SayRequest{
		Id:      targetCh,
		Text:    req.Text,
		SendKey: &sendKey,
	})
	if apiErr != nil && apiErr.BizCode == protocol.BizCodeChannelNotFound && req.BoundChannelID != nil {
		fallback := o.channel.DefaultChannelID(ctx)
		if fallback != "" && fallback != targetCh {
			msg, apiErr = o.channel.Send(ctx, protocol.SayRequest{
				Id:      fallback,
				Text:    req.Text,
				SendKey: &sendKey,
			})
		}
	}
	if apiErr != nil {
		return "", "", apiErr
	}
	return msg.Id, "", nil
}

// ExecuteTool implements svcvoice.VoiceDelegationRunner for the 7 live voice fast tools.
func (o *Orchestration) ExecuteTool(ctx context.Context, toolName string, args json.RawMessage) (string, error) {
	switch toolName {
	case "status_summary":
		openIssues := o.issue.List(ctx, protocol.IssueFilter{})
		unread := o.channel.UnreadList(ctx)
		return fmt.Sprintf("open_issues=%d unread_channels=%d", len(openIssues), len(unread)), nil
	case "list_issues":
		list := o.issue.List(ctx, protocol.IssueFilter{})
		raw, err := json.Marshal(list)
		return string(raw), err
	case "create_issue":
		var req protocol.IssueRequest
		if err := json.Unmarshal(args, &req); err != nil {
			return "", err
		}
		res, apiErr := o.issue.Create(ctx, req)
		if apiErr != nil {
			return "", apiErr
		}
		raw, err := json.Marshal(res)
		return string(raw), err
	case "send_message":
		var req protocol.SayRequest
		if err := json.Unmarshal(args, &req); err != nil {
			return "", err
		}
		if strings.TrimSpace(req.Id) == "" {
			req.Id = "general"
		}
		msg, apiErr := o.channel.Send(ctx, req)
		if apiErr != nil {
			return "", apiErr
		}
		raw, err := json.Marshal(msg)
		return string(raw), err
	case "list_notes":
		if o.note == nil {
			return "[]", nil
		}
		list, apiErr := o.note.List(ctx, protocol.NoteListRequest{})
		if apiErr != nil {
			return "", apiErr
		}
		raw, err := json.Marshal(list)
		return string(raw), err
	case "read_note":
		if o.note == nil {
			return "", errors.New("note service unavailable")
		}
		var req protocol.NoteReadRequest
		if err := json.Unmarshal(args, &req); err != nil {
			return "", err
		}
		content, apiErr := o.note.ContentGet(ctx, req)
		if apiErr != nil {
			return "", apiErr
		}
		raw, err := json.Marshal(content)
		return string(raw), err
	case "stop_session":
		if o.agent == nil {
			return "", errors.New("agent service unavailable")
		}
		var req protocol.SessionStopInput
		if err := json.Unmarshal(args, &req); err != nil {
			return "", err
		}
		if apiErr := o.agent.SessionStop(ctx, req.Id); apiErr != nil {
			return "", apiErr
		}
		return `{"ok":true}`, nil
	default:
		return "", fmt.Errorf("unknown voice fast tool %q", toolName)
	}
}

// domainCoordinator is the explicit L4 cross-domain coordinator owning multi-service workflows
// between isolated L3 services (Issue <-> Note, Provider/Setting -> Agent/Connector, Media -> Channel,
// Issue -> Game). Holding *serverServices eliminates post-construction mutable setters and inline
// multi-service closures scattered across app.go and router_endpoints.go.
type domainCoordinator struct {
	svcs *serverServices
}

func newDomainCoordinator(svcs *serverServices) *domainCoordinator {
	return &domainCoordinator{svcs: svcs}
}

func (c *domainCoordinator) OnIssueDone(ctx context.Context, _ string) {
	if c.svcs.game != nil {
		c.svcs.game.AwardCoins(ctx, 25, 30, "issues_done")
	}
}

func (c *domainCoordinator) SyncIssueBodyNote(ctx context.Context, issueID, title, existingBodyNoteID, markdown string) (string, error) {
	if c.svcs.note == nil {
		return existingBodyNoteID, nil
	}
	return c.svcs.note.SyncIssueBodyNote(ctx, issueID, title, existingBodyNoteID, markdown)
}

func (c *domainCoordinator) IssueBodyNoteID(ctx context.Context, issueRef string) (string, string, bool) {
	if c.svcs.issue == nil {
		return "", "", false
	}
	iss, apiErr := c.svcs.issue.Get(ctx, issueRef)
	if apiErr != nil {
		return "", "", false
	}
	return iss.Id, iss.BodyNoteId, true
}

func (c *domainCoordinator) CreateWrapUpIssue(ctx context.Context, title string, repo *string) (string, int64, bool) {
	if c.svcs.issue == nil {
		return "", 0, false
	}
	applied, apiErr := c.svcs.issue.Create(ctx, protocol.IssueRequest{Title: title, Repo: repo})
	if apiErr != nil {
		return "", 0, false
	}
	return applied.Id, applied.Number, true
}

func (c *domainCoordinator) SetIssueBodyNote(ctx context.Context, issueID, noteID string) {
	if c.svcs.issue != nil {
		_, _ = c.svcs.issue.SetBodyNote(ctx, issueID, noteID)
	}
}

func (c *domainCoordinator) ResolveChannelAgent(ctx context.Context, channelID string) string {
	if c.svcs.channel != nil {
		for _, id := range c.svcs.channel.ActiveAgentMemberIDs(ctx, channelID) {
			if c.svcs.agent == nil {
				return id
			}
			if ag, ok := c.svcs.agent.ResolveChannelAgent(ctx, id); ok {
				return ag.Id
			}
		}
	}
	if c.svcs.agent != nil {
		if ag, ok := c.svcs.agent.FirstEnabledAgent(ctx); ok {
			return ag.Id
		}
	}
	return protocol.DefaultOrchestrator
}

func (c *domainCoordinator) UpdateProvider(_ context.Context, req protocol.ProviderUpdate) (protocol.ProviderStatus, *protocol.ApiError) {
	res, apiErr := c.svcs.provider.Update(req)
	if apiErr == nil && c.svcs.agent != nil {
		c.svcs.agent.RefreshVivianStatus(c.svcs.setting.HasChatKey())
	}
	return res, apiErr
}

func (c *domainCoordinator) VerifyProvider(ctx context.Context, req protocol.ProviderVerifyRequest) (protocol.ProviderStatus, *protocol.ApiError) {
	res, apiErr := c.svcs.provider.Verify(ctx, req)
	if apiErr == nil && c.svcs.agent != nil {
		c.svcs.agent.RefreshVivianStatus(c.svcs.setting.HasChatKey())
	}
	return res, apiErr
}

func (c *domainCoordinator) UpdateSettings(ctx context.Context, req protocol.SettingsUpdate) (protocol.SettingsStatus, *protocol.ApiError) {
	res, apiErr := c.svcs.setting.Update(req)
	if apiErr == nil {
		if req.DeepseekApiKey != nil && c.svcs.agent != nil {
			c.svcs.agent.RefreshVivianStatus(c.svcs.setting.HasChatKey())
		}
		if req.ConnectorOutbox != nil && req.ConnectorOutbox.AutoDropExcess && c.svcs.connector != nil {
			c.svcs.connector.EnforceOutboxPolicyAll(ctx)
		}
	}
	return res, apiErr
}

// Projector is the L4 single-source-of-truth read-model projector for all 6 StateFeed slices.
// All 13 L3 services remain horizontally isolated and invoke SyncSlices(ctx, mask), which
// dispatches synchronously into Projector.Flush.
type Projector struct {
	env    *serverEnv
	svcs   *serverServices
	farmMu sync.Mutex
}

func newProjector(env *serverEnv, svcs *serverServices) *Projector {
	return &Projector{env: env, svcs: svcs}
}

// Flush publishes the requested slices and derives the farm from the latest
// board and sessions whenever either changes.
func (p *Projector) Flush(ctx context.Context, mask protocol.SliceMask) {
	if p == nil || p.env == nil || p.env.SQL == nil || p.env.Feed == nil || p.svcs == nil || mask.IsEmpty() {
		return
	}

	wantBoard := mask&protocol.SliceMaskBoard != 0 && p.svcs.issue != nil
	wantSessions := mask&protocol.SliceMaskSessions != 0 && p.svcs.agent != nil
	if wantBoard || wantSessions {
		p.publishBoardAndSessions(ctx, wantBoard, wantSessions)
	}

	if mask&(protocol.SliceMaskCollab|protocol.SliceMaskInbox) != 0 && p.svcs.channel != nil {
		// Reserve sequence numbers before reading either slice. A slower
		// projection must not publish old messages over a newer flush.
		var collabSeq, inboxSeq int64
		if mask&protocol.SliceMaskCollab != 0 {
			collabSeq = p.env.NextSliceSeq()
		}
		if mask&protocol.SliceMaskInbox != 0 {
			inboxSeq = p.env.NextSliceSeq()
		}
		chat := p.svcs.channel.ChatForActor(ctx, actor.SoloOwner())
		if mask&protocol.SliceMaskCollab != 0 {
			p.env.Feed.PublishCollab(p.collabSlice(ctx, chat, collabSeq))
		}
		if mask&protocol.SliceMaskInbox != 0 {
			p.env.Feed.PublishInbox(p.inboxSlice(chat, inboxSeq))
		}
	}

	if mask&protocol.SliceMaskOps != 0 && (p.svcs.cron != nil || p.svcs.media != nil) {
		p.publishOps(ctx)
	}

	ledgerChanged := mask&protocol.SliceMaskFarm != 0
	if p.svcs.game != nil && (wantBoard || wantSessions || ledgerChanged) {
		p.publishFarm(ledgerChanged)
	}
}

// Reserve sequences before reading. A slower flush must never overwrite a
// newer snapshot and a failed read must not look like an empty workspace.
func (p *Projector) publishBoardAndSessions(ctx context.Context, board, sessions bool) {
	var boardSeq, sessionsSeq int64
	if board {
		boardSeq = p.env.NextSliceSeq()
	}
	if sessions {
		sessionsSeq = p.env.NextSliceSeq()
	}
	var rows []protocol.Session
	if board {
		work, err := p.env.SQL.Issue.BoardProjectionSnapshot(ctx, p.env.SQL.Session, core.BoardKeepClosedIssues)
		if err != nil {
			return
		}
		dbCounts, _, countErr := p.env.SQL.Issue.CountByEffectiveStatus(ctx)
		shared := core.PrepareSharedContextOwned(work.Issues, work.Sessions, nil)
		var channels []protocol.Channel
		if p.svcs.channel != nil {
			channels = p.svcs.channel.List(ctx)
		}
		now := p.env.NowMS()
		slice := core.ProjectBoardWithContext(&shared, channels, nil, p.repoHealthInputs(ctx), &now, boardSeq)
		if countErr == nil {
			slice.TotalByStatus, slice.TotalIssues = mergeBoardStatusTotals(slice.Issues, dbCounts)
		}
		p.env.Feed.PublishBoard(slice)
		rows = shared.OverlaidSessions
	} else {
		var err error
		rows, err = p.env.SQL.Session.All(ctx)
		if err != nil {
			return
		}
	}
	if sessions {
		var projects []protocol.Project
		if p.svcs.project != nil {
			projects = p.svcs.project.List(ctx)
		}
		p.env.Feed.PublishSessions(protocol.SessionsSlice{
			Seq:      sessionsSeq,
			Sessions: core.ProjectLiveSessionViews(rows),
			Machines: p.svcs.agent.MachineList(ctx),
			Projects: projects,
		})
	}
}

func (p *Projector) publishFarm(ledgerChanged bool) {
	// Serialize the read/compare/publish step only. Concurrent board,
	// session and shop flushes must compose the latest immutable inputs.
	p.farmMu.Lock()
	defer p.farmMu.Unlock()

	f := p.env.Feed
	var scene protocol.FarmView
	game.ProjectLiveFarm(&scene, &f.Board().Load().Data, &f.Sessions().Load().Data)
	if !ledgerChanged {
		prev := &f.Farm().Load().Data.View
		if prev.OpenIssues == scene.OpenIssues && slices.Equal(prev.Workers, scene.Workers) &&
			maps.EqualFunc(prev.Plots, scene.Plots, equalPlot) {
			return
		}
	}
	frame := p.svcs.game.SnapshotFrame()
	frame.Seq = p.env.NextSliceSeq()
	frame.View.OpenIssues = scene.OpenIssues
	frame.View.Plots, frame.View.Workers = scene.Plots, scene.Workers
	f.PublishFarm(frame)
}

func equalPlot(a, b protocol.PlotView) bool {
	if a.Badge != nil && b.Badge != nil && *a.Badge == *b.Badge {
		a.Badge = b.Badge
	}
	return a == b
}

// BuildCollabSliceForActor projects a CollabSlice tailored to caller's visible channels,
// unread cursors, live connector statuses, and active team user directory.
func (p *Projector) BuildCollabSliceForActor(ctx context.Context, caller actor.Context, seq int64) protocol.CollabSlice {
	return p.collabSlice(ctx, p.svcs.channel.ChatForActor(ctx, caller), seq)
}

func (p *Projector) collabSlice(ctx context.Context, chat *protocol.Chat, seq int64) protocol.CollabSlice {
	var conns []protocol.ConnectorStatus
	if p.svcs.connector != nil {
		conns = p.svcs.connector.Statuses(ctx)
	}
	var users []protocol.UserSummary
	if p.svcs.user != nil && p.svcs.user.IsTeamMode() {
		users = p.svcs.user.ListActiveSummaries(ctx)
	}
	return protocol.CollabSlice{
		Seq:            seq,
		Chat:           chat,
		ChannelSummary: core.ChannelSummaryOf(chat),
		Connectors:     conns,
		Users:          users,
	}
}

// BuildInboxSliceForActor projects an InboxSlice including live voice call and desktop takeover state.
func (p *Projector) BuildInboxSliceForActor(ctx context.Context, caller actor.Context, seq int64) protocol.InboxSlice {
	return p.inboxSlice(p.svcs.channel.ChatForActor(ctx, caller), seq)
}

func (p *Projector) inboxSlice(chat *protocol.Chat, seq int64) protocol.InboxSlice {
	call := protocol.CallStateIdle
	reason := ""
	var voiceCall *protocol.VoiceCallStatus
	if p.svcs.voice != nil {
		call, reason = p.svcs.voice.State()
		voiceCall = p.svcs.voice.InboxVoiceCall()
	}
	var takeover *protocol.ComputerTakeoverStatus
	if p.svcs.computer != nil {
		takeover = p.svcs.computer.Status()
	}
	return protocol.InboxSlice{
		Seq:              seq,
		Items:            core.InboxItems(nil, nil, nil, chat.UserMentions, nil),
		Call:             call,
		CallReason:       reason,
		VoiceCall:        voiceCall,
		ComputerTakeover: takeover,
	}
}

func (p *Projector) publishOps(ctx context.Context) {
	opsSeq := p.env.NextSliceSeq()
	var views []protocol.CronView
	if p.svcs.cron != nil {
		items := p.svcs.cron.List(ctx)
		views = make([]protocol.CronView, 0, len(items))
		now := p.env.NowMS()
		for _, it := range items {
			views = append(views, svccron.View(it, now))
		}
	} else {
		views = []protocol.CronView{}
	}
	var jobs *[]protocol.MediaJob
	var summary protocol.MediaSummary
	if p.svcs.media != nil {
		j := p.svcs.media.JobList(ctx)
		jobs = &j
		summary = core.ProjectOpsMediaSummary(j)
	}
	p.env.Feed.PublishOps(protocol.OpsSlice{
		Seq:          opsSeq,
		Crons:        views,
		Media:        jobs,
		MediaSummary: summary,
	})
}

func (p *Projector) repoHealthInputs(ctx context.Context) []core.RepoHealthInput {
	if p.svcs.repo == nil {
		return nil
	}
	list := p.svcs.repo.List(ctx)
	out := make([]core.RepoHealthInput, 0, len(list))
	for _, item := range list {
		out = append(out, core.RepoHealthInput{Name: item.Name, LastCommitAt: item.Last})
	}
	return out
}

// mergeBoardStatusTotals combines exact live-derived open issue counts (all open issues are in sliceIssues)
// with full-DB closed counts (done/canceled) so status totals stay accurate even when closed issues exceed
// core.BoardKeepClosedIssues.
func mergeBoardStatusTotals(sliceIssues []protocol.Issue, dbCounts map[protocol.IssueStatus]int64) (map[protocol.IssueStatus]int64, int64) {
	totals := make(map[protocol.IssueStatus]int64, len(protocol.AllIssueStatuses))
	for _, iss := range sliceIssues {
		totals[iss.Status]++
	}
	for _, closedSt := range []protocol.IssueStatus{protocol.IssueStatusDone, protocol.IssueStatusCanceled} {
		if dbCounts[closedSt] > totals[closedSt] {
			totals[closedSt] = dbCounts[closedSt]
		}
	}
	var sum int64
	for _, n := range totals {
		sum += n
	}
	return totals, sum
}

const computerTakeoverActiveTTL = 15 * time.Second

type computerTakeoverTracker struct {
	eng        *computer.Engine
	clock      kitcore.Clock
	syncSlices func(ctx context.Context, mask protocol.SliceMask)

	changed   chan struct{}
	mu        sync.Mutex
	active    bool
	summary   string
	updatedAt time.Time
}

func newComputerTakeoverTracker(
	eng *computer.Engine,
	clock kitcore.Clock,
	syncSlices func(ctx context.Context, mask protocol.SliceMask),
) *computerTakeoverTracker {
	if clock == nil {
		clock = kitcore.SystemClock{}
	}
	t := &computerTakeoverTracker{
		eng:        eng,
		changed:    make(chan struct{}, 1),
		clock:      clock,
		syncSlices: syncSlices,
	}
	if eng != nil {
		pol := eng.Policy()
		prev := pol.OnTakeover
		pol.OnTakeover = func(active bool, summary string) {
			if prev != nil {
				prev(active, summary)
			}
			t.record(active, summary)
		}
		eng.SetPolicy(pol)
	}
	return t
}

func (t *computerTakeoverTracker) record(active bool, summary string) {
	now := t.clock.Now()
	t.mu.Lock()
	t.active = active
	t.summary = strings.TrimSpace(summary)
	t.updatedAt = now
	t.mu.Unlock()
	select {
	case t.changed <- struct{}{}:
	default:
	}
	if t.syncSlices != nil {
		t.syncSlices(context.Background(), protocol.SliceMaskInbox)
	}
}

// runExpiry publishes the end of recent activity even when the inbox is idle.
// Re-read the deadline under lock so a late timer cannot expire a newer action.
func (t *computerTakeoverTracker) runExpiry(ctx context.Context) {
	timer := time.NewTimer(computerTakeoverActiveTTL)
	defer timer.Stop()
	var deadline <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.changed:
		case <-deadline:
		}
		t.mu.Lock()
		left := t.updatedAt.Add(computerTakeoverActiveTTL).Sub(t.clock.Now())
		expired := t.active && left <= 0
		if expired {
			t.active = false
		}
		if t.active {
			timer.Reset(left)
			deadline = timer.C
		} else {
			timer.Stop()
			deadline = nil
		}
		t.mu.Unlock()
		if expired && t.syncSlices != nil {
			t.syncSlices(ctx, protocol.SliceMaskInbox)
		}
	}
}

func (t *computerTakeoverTracker) Status() *protocol.ComputerTakeoverStatus {
	if t == nil || t.eng == nil {
		return nil
	}
	tripped, reason := t.eng.KillSwitchStatus()
	now := t.clock.Now()

	t.mu.Lock()
	active := t.active && !tripped && !t.updatedAt.IsZero() && now.Sub(t.updatedAt) < computerTakeoverActiveTTL
	summary := t.summary
	updatedMS := t.updatedAt.UnixMilli()
	t.mu.Unlock()

	if !tripped && !active {
		return nil
	}
	if updatedMS <= 0 {
		updatedMS = now.UnixMilli()
	}
	return &protocol.ComputerTakeoverStatus{
		Active:    active,
		Summary:   summary,
		Tripped:   tripped,
		Reason:    reason,
		UpdatedAt: updatedMS,
	}
}

func (t *computerTakeoverTracker) KillSwitch(ctx context.Context, req protocol.ComputerKillSwitchInput) (protocol.ComputerTakeoverStatus, *protocol.ApiError) {
	if t == nil || t.eng == nil {
		return protocol.ComputerTakeoverStatus{}, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "computer engine unavailable")
	}
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "", "trip", "stop":
		t.eng.TripKillSwitch(req.Reason)
	case "reset", "resume":
		t.eng.ResetKillSwitch()
		t.mu.Lock()
		t.active = false
		t.summary = ""
		t.updatedAt = t.clock.Now()
		t.mu.Unlock()
	case "status":
	default:
		return protocol.ComputerTakeoverStatus{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "action must be 'trip', 'reset', or 'status'")
	}
	if t.syncSlices != nil {
		t.syncSlices(ctx, protocol.SliceMaskInbox)
	}
	if st := t.Status(); st != nil {
		return *st, nil
	}
	return protocol.ComputerTakeoverStatus{UpdatedAt: t.clock.Now().UnixMilli()}, nil
}

const maxTimelineEvents = 512

var secretRedactRe = regexp.MustCompile(`(?i)(sk-[A-Za-z0-9_-]{8,}|vv_(?:loc|dev)_[A-Za-z0-9_-]{8,}|ghp_[A-Za-z0-9]{16,}|Bearer\s+[A-Za-z0-9._-]{10,})`)

// DebugSources supplies live server counts & runtime summaries for debug snapshots.
type DebugSources struct {
	Counts   func(ctx context.Context) debugproto.DebugStateCounts
	Runtimes func() []debugproto.DebugRuntimeSummary
	Sessions func() []debugproto.DebugGraphSession
}

// DebugService implements VIBEVALLEY_DEBUG=1 gated diagnostics, fault injection,
// invoke observation, trajectory inspection, and redacted debug-bundle-*.zip export.
type DebugService struct {
	mu          sync.RWMutex
	store       *serverEnv
	enabled     bool
	channel     string
	dbPath      string
	bootMS      int64
	overrides   debugproto.DebugOverrideConfig
	events      []debugproto.DebugTimelineEvent
	dropped     int64
	nextEventID atomic.Int64
	sources     DebugSources
}

// NewDebugService creates a DebugService gated by enabled with immutable live collectors.
func NewDebugService(store *serverEnv, enabled bool, channel, dbPath string, bootMS int64, sources DebugSources) *DebugService {
	return &DebugService{
		store:   store,
		enabled: enabled,
		channel: channel,
		dbPath:  dbPath,
		bootMS:  bootMS,
		events:  make([]debugproto.DebugTimelineEvent, 0, 64),
		sources: sources,
	}
}

// Enabled reports whether DevTools diagnostics are enabled.
func (d *DebugService) Enabled() bool {
	return d.enabled
}

func (d *DebugService) requireEnabled() *protocol.ApiError {
	if !d.enabled {
		return protocol.NewApiError(protocol.BizCodeForbidden, "debug endpoints require VIBEVALLEY_DEBUG=1")
	}
	return nil
}

// DelayMS implements gateway.FaultGate for non-debug RPC latency injection.
func (d *DebugService) DelayMS(op string) int64 {
	if !d.enabled {
		return 0
	}
	d.mu.RLock()
	cfg := d.overrides
	d.mu.RUnlock()
	if cfg.RpcDelayMs == 0 {
		return 0
	}
	if cfg.TargetFilter != nil && strings.TrimSpace(*cfg.TargetFilter) != "" {
		if !strings.Contains(op, strings.TrimSpace(*cfg.TargetFilter)) {
			return 0
		}
	}
	return int64(cfg.RpcDelayMs)
}

// OnCallStart implements gateway.InvokeObserver.
func (d *DebugService) OnCallStart(_ gateway.CallerContext, _ string, _ json.RawMessage) {}

// OnCallEnd implements gateway.InvokeObserver, appending a ring-buffered timeline event.
func (d *DebugService) OnCallEnd(caller gateway.CallerContext, op string, bizCode uint32, durationUS uint64) {
	if !d.enabled {
		return
	}
	dur := int64(durationUS)
	slow := durationUS > 100_000
	status := "ok"
	if bizCode != 0 {
		status = "error"
	}
	codeCopy := bizCode
	ev := debugproto.DebugTimelineEvent{
		Id:         d.nextEventID.Add(1),
		Time:       d.store.NowMS(),
		Lane:       debugproto.DebugTimelineLaneBridgeRpc,
		Kind:       op,
		TraceId:    optionalStr(caller.TraceID),
		DurationUs: &dur,
		Summary:    fmt.Sprintf("%s -> bizCode=%d (%dus)", op, bizCode, durationUS),
		Detail:     &debugproto.DebugTimelineDetail{Status: status, BizCode: &codeCopy},
		Slow:       &slow,
	}
	d.mu.Lock()
	if len(d.events) >= maxTimelineEvents {
		d.events = append(d.events[1:], ev)
		d.dropped++
	} else {
		d.events = append(d.events, ev)
	}
	d.mu.Unlock()
}

// Snapshot returns a full DebugSnapshot (debug.snapshot).
func (d *DebugService) Snapshot(ctx context.Context) (debugproto.DebugSnapshot, *protocol.ApiError) {
	if err := d.requireEnabled(); err != nil {
		return debugproto.DebugSnapshot{}, err
	}
	d.mu.RLock()
	overrides := d.overrides
	src := d.sources
	recent := make([]debugproto.DebugTimelineEvent, len(d.events))
	copy(recent, d.events)
	d.mu.RUnlock()

	var counts debugproto.DebugStateCounts
	if src.Counts != nil {
		counts = src.Counts(ctx)
	}
	var runtimes []debugproto.DebugRuntimeSummary
	if src.Runtimes != nil {
		runtimes = src.Runtimes()
	}
	var sessions []debugproto.DebugGraphSession
	if src.Sessions != nil {
		sessions = src.Sessions()
	}
	bundle := d.store.Feed.Bundle()
	sliceSeqs := map[string]int64{
		string(protocol.SliceKindBoard):    bundle.Board.Seq,
		string(protocol.SliceKindSessions): bundle.Sessions.Seq,
		string(protocol.SliceKindCollab):   bundle.Collab.Seq,
		string(protocol.SliceKindInbox):    bundle.Inbox.Seq,
		string(protocol.SliceKindOps):      bundle.Ops.Seq,
		string(protocol.SliceKindFarm):     bundle.Farm.Seq,
	}
	boot := d.bootMS
	return debugproto.DebugSnapshot{
		Overview: debugproto.DebugOverview{
			Channel:        d.channel,
			Version:        d.store.Version,
			HomePath:       d.store.Home,
			WorkRoot:       d.store.WorkRoot,
			DbPath:         d.dbPath,
			BootMs:         &boot,
			ActiveSessions: counts.Sessions,
			LatestSeq:      d.store.CurrentSeq(),
			Runtimes:       runtimes,
		},
		Overrides: overrides,
		Graph: debugproto.DebugGraph{
			Sessions: sessions,
		},
		StateCache: debugproto.DebugStateCache{
			Seq:       d.store.CurrentSeq(),
			SliceSeqs: sliceSeqs,
			Counts:    counts,
		},
		RecentTimeline: recent,
		Responsiveness: &debugproto.DebugResponsiveness{
			Status: debugproto.DebugResponsivenessStatusHealthy,
		},
	}, nil
}

// OverrideSet updates fault injection settings (debug.override.set).
func (d *DebugService) OverrideSet(cfg debugproto.DebugOverrideConfig) (debugproto.DebugOverrideConfig, *protocol.ApiError) {
	if err := d.requireEnabled(); err != nil {
		return debugproto.DebugOverrideConfig{}, err
	}
	d.mu.Lock()
	d.overrides = cfg
	d.mu.Unlock()
	return cfg, nil
}

// TrajectoryList lists recorded trajectories (debug.trajectory.list).
func (d *DebugService) TrajectoryList(ctx context.Context) ([]debugproto.DebugTrajectorySummary, *protocol.ApiError) {
	if err := d.requireEnabled(); err != nil {
		return nil, err
	}
	sessions, _ := d.store.SQL.Session.All(ctx)
	out := make([]debugproto.DebugTrajectorySummary, 0, len(sessions))
	for _, s := range sessions {
		out = append(out, debugproto.DebugTrajectorySummary{
			Id:        s.Id,
			Kind:      debugproto.DebugTrajectoryKindIssueSession,
			Title:     s.Name,
			Runtime:   s.Runtime,
			Status:    string(s.Phase.Tag),
			UpdatedAt: s.HiredAt,
		})
	}
	return out, nil
}

// TrajectoryGet fetches a trajectory detail (debug.trajectory.get).
func (d *DebugService) TrajectoryGet(ctx context.Context, req debugproto.DebugTrajectoryGetRequest) (debugproto.DebugTrajectoryDetail, *protocol.ApiError) {
	if err := d.requireEnabled(); err != nil {
		return debugproto.DebugTrajectoryDetail{}, err
	}
	s, err := d.store.SQL.Session.Get(ctx, req.Id)
	if err != nil || s == nil {
		return debugproto.DebugTrajectoryDetail{}, protocol.NewApiError(protocol.BizCodeNotFound, "trajectory not found")
	}
	return debugproto.DebugTrajectoryDetail{
		Summary: debugproto.DebugTrajectorySummary{
			Id:        s.Id,
			Kind:      debugproto.DebugTrajectoryKindIssueSession,
			Title:     s.Name,
			Runtime:   s.Runtime,
			Status:    string(s.Phase.Tag),
			UpdatedAt: s.HiredAt,
		},
	}, nil
}

// TrajectoryExport writes a trajectory replay directory (debug.trajectory.export).
func (d *DebugService) TrajectoryExport(ctx context.Context, req debugproto.DebugTrajectoryExportRequest) (debugproto.DebugTrajectoryExportResult, *protocol.ApiError) {
	if err := d.requireEnabled(); err != nil {
		return debugproto.DebugTrajectoryExportResult{}, err
	}
	detail, apiErr := d.TrajectoryGet(ctx, debugproto.DebugTrajectoryGetRequest{Id: req.Id, Kind: req.Kind})
	if apiErr != nil {
		return debugproto.DebugTrajectoryExportResult{}, apiErr
	}
	outDir := filepath.Join(env.DebugBundlesPath(d.store.Home), "trajectory-"+req.Id)
	if req.OutDir != nil && strings.TrimSpace(*req.OutDir) != "" {
		outDir = strings.TrimSpace(*req.OutDir)
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return debugproto.DebugTrajectoryExportResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	specPath := filepath.Join(outDir, "replay.json")
	raw, _ := json.MarshalIndent(detail, "", "  ")
	if err := os.WriteFile(specPath, raw, 0o600); err != nil {
		return debugproto.DebugTrajectoryExportResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return debugproto.DebugTrajectoryExportResult{
		Dir:                   outDir,
		ReplaySpecPath:        specPath,
		ConversationId:        req.Id,
		SourceKind:            string(detail.Summary.Kind),
		ConversationsExported: 1,
		InspectCmd:            "vibevalley debug trajectory get " + req.Id,
		ReplayCmd:             "vibevalley debug replay " + specPath,
	}, nil
}

// BundleExport writes a redacted debug-bundle-<ts>.zip archive (debug.bundle.export).
func (d *DebugService) BundleExport(ctx context.Context) (debugproto.DebugBundleResult, *protocol.ApiError) {
	if err := d.requireEnabled(); err != nil {
		return debugproto.DebugBundleResult{}, err
	}
	snap, apiErr := d.Snapshot(ctx)
	if apiErr != nil {
		return debugproto.DebugBundleResult{}, apiErr
	}
	dir := env.DebugBundlesPath(d.store.Home)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return debugproto.DebugBundleResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	name := fmt.Sprintf("debug-bundle-%d.zip", d.store.NowMS())
	zipPath := filepath.Join(dir, name)
	f, err := os.OpenFile(zipPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return debugproto.DebugBundleResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	zw := zip.NewWriter(f)
	var files []string
	var redacted uint32

	addJSON := func(entryName string, v any) error {
		raw, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		clean, n := RedactText(string(raw))
		redacted += n
		w, err := zw.Create(entryName)
		if err != nil {
			return err
		}
		if _, err := w.Write([]byte(clean)); err != nil {
			return err
		}
		files = append(files, entryName)
		return nil
	}

	_ = addJSON("snapshot.json", snap)
	_ = addJSON("slices.json", d.store.Feed.Bundle())

	if err := zw.Close(); err != nil {
		_ = f.Close()
		return debugproto.DebugBundleResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := f.Close(); err != nil {
		return debugproto.DebugBundleResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	info, err := os.Stat(zipPath)
	if err != nil {
		return debugproto.DebugBundleResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return debugproto.DebugBundleResult{
		Path:          zipPath,
		SizeBytes:     info.Size(),
		Files:         files,
		RedactedCount: redacted,
	}, nil
}

// RedactText scrubs secrets from diagnostic strings and returns the count of replacements.
func RedactText(in string) (string, uint32) {
	var count uint32
	out := secretRedactRe.ReplaceAllStringFunc(in, func(_ string) string {
		count++
		return "[REDACTED]"
	})
	return out, count
}

func optionalStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
