package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	domainmedia "vibevalley.dev/vibevalley/internal/media"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/storage"
	svcconnector "vibevalley.dev/vibevalley/internal/server/svc/connector"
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
			return "", fmt.Errorf("note service unavailable")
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
			return "", fmt.Errorf("agent service unavailable")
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
