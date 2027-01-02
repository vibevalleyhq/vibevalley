package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/connector"
	domainmedia "vibevalley.dev/vibevalley/internal/media"
	"vibevalley.dev/vibevalley/internal/media/storage"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
)

const (
	mediaAnnouncementOutboxTopic       = "media.announcement"
	issueAssignedOutboxTopic           = "issue.assigned"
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

// Orchestration is the single L4 cross-domain coordinator owning multi-service workflows
// between isolated L3 services (Issue <-> Note, Issue -> Game, Provider/Setting -> Agent/Connector,
// Media -> Channel, Issue -> Bot Inbox, voice fast tools, connector <-> channel bridge, retention).
type Orchestration struct {
	*serverServices
	store         *serverEnv
	lastPruneAtMS atomic.Int64
	issueWakeCh   chan struct{}
	dispOnce      sync.Once
	chanDisp      *channelAgentDispatcher
}

// newOrchestration creates the single L4 coordinator bound to store and svcs before
// L3 services open, so cross-domain callbacks can be injected directly without a second coordinator.
func newOrchestration(store *serverEnv, svcs *serverServices) *Orchestration {
	return &Orchestration{
		serverServices: svcs,
		store:          store,
		issueWakeCh:    make(chan struct{}, 1),
	}
}

// WakeIssueOutbox signals the issue.assigned outbox worker immediately.
func (o *Orchestration) WakeIssueOutbox() {
	if o == nil || o.issueWakeCh == nil {
		return
	}
	select {
	case o.issueWakeCh <- struct{}{}:
	default:
	}
}

// Start wires runtime cross-domain hooks (connector <-> channel, media outbox, issue outbox, bot inbox recovery)
// and launches background maintenance tasks once all L3 services are constructed.
func (o *Orchestration) Start(tickCrons bool) {
	// 1. Bidirectional channel <-> connector bridge + channel teammate routing.
	if o.channel != nil && o.agent != nil {
		if !o.agent.IsFakeRuntime() {
			o.agent.EnsureDefaultRuntimeBots(context.Background())
		}
		o.channel.SeedDefaultChannelAgents(context.Background(), o.agent.List(context.Background()))
		o.channel.SetOnChannelEnvChanged(func(envCtx context.Context, chID string) {
			o.agent.ResetChannelSessionsForChannel(envCtx, chID, "")
		})
		o.channel.SetOnChannelPermChanged(func(permCtx context.Context, chID string, mode protocol.SessionPermissionMode) {
			if o.store == nil || o.store.SQL == nil || o.store.SQL.Session == nil {
				return
			}
			sessions, err := o.store.SQL.Session.ListByOwner(permCtx, "channel", chID)
			if err != nil {
				return
			}
			for _, sess := range sessions {
				if sess.Phase.Tag == protocol.PhaseKindClosed {
					continue
				}
				_ = o.agent.SetChannelSessionPermissionMode(permCtx, sess.Id, mode)
			}
		})
	}
	o.connector.SetHost(o)
	o.channel.SetOnNewMessage(func(msgCtx context.Context, msg protocol.ChatMessage) {
		o.connector.OfferChannelMessage(msgCtx, msg, o.channel.DefaultChannelID(msgCtx))
		o.maybeDispatchChannelAgent(msgCtx, msg)
	})
	o.connector.Start(context.Background())

	// 2. Recover durable bot inbox lanes & seed opt-in patrol cron when background ticking is active.
	if tickCrons {
		o.EnsurePatrolCron(context.Background())
	}
	o.recoverPendingBotInboxes(context.Background())

	// 3. Transactional media.announcement and issue.assigned outbox relays.
	o.startOutboxRelays()

	// 4. Debounced StateFeed projection flusher (coalesces MarkDirty bursts within 75ms).
	if o.store != nil && o.store.Feed != nil && o.store.Tasks != nil {
		o.store.Tasks.Go("orchestration.feed-flusher", func(ctx context.Context) {
			o.runFeedFlusher(ctx)
		})
	}

	// 5. Periodic outbox/inbox/cron/retention maintenance on pkg/core.TaskGroup.
	if tickCrons {
		o.store.Tasks.Go("orchestration.cron-tick", func(ctx context.Context) {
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
}

func (o *Orchestration) startOutboxRelays() {
	if o.store == nil || o.store.SQL == nil || o.store.SQL.Outbox == nil {
		return
	}
	_, _ = o.store.SQL.Outbox.RecoverProcessingByTopic(context.Background(), mediaAnnouncementOutboxTopic)
	_, _ = o.store.SQL.Outbox.RecoverProcessingByTopic(context.Background(), issueAssignedOutboxTopic)
	o.drainMediaOutbox(context.Background())
	o.drainIssueOutbox(context.Background())
	if o.store.Tasks != nil && o.media != nil && o.channel != nil {
		annCh, unsubAnn := o.media.SubscribeAnnouncements()
		o.store.Tasks.Go("orchestration.media-announcements", func(ctx context.Context) {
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
	if o.store.Tasks != nil {
		o.store.Tasks.Go("orchestration.issue-assignments", func(ctx context.Context) {
			for {
				select {
				case <-ctx.Done():
					return
				case <-o.issueWakeCh:
					o.drainIssueOutbox(ctx)
				}
			}
		})
	}
}

// --- L4 Cross-Domain Service Coordination ---

func (o *Orchestration) OnIssueDone(ctx context.Context, _ string) {
	if o.game != nil {
		o.game.AwardCoins(ctx, 25, 30, "issues_done")
	}
}

func (o *Orchestration) CreateIssueBodyNote(ctx context.Context, title, markdown string) (string, error) {
	if o.note == nil {
		return "", errors.New("note service unavailable")
	}
	return o.note.CreateIssueBodyNote(ctx, title, markdown)
}

func (o *Orchestration) AttachIssueBodyNote(ctx context.Context, noteID, issueID string) error {
	if o.note == nil {
		return errors.New("note service unavailable")
	}
	return o.note.AttachNoteToIssue(ctx, noteID, issueID)
}

func (o *Orchestration) DeleteIssueBodyNote(ctx context.Context, noteID string) error {
	if o.note == nil {
		return errors.New("note service unavailable")
	}
	if apiErr := o.note.Delete(ctx, protocol.NoteId(noteID)); apiErr != nil {
		return errors.New(apiErr.Message)
	}
	return nil
}

func (o *Orchestration) SyncIssueBodyNote(ctx context.Context, issueID, title, existingBodyNoteID, markdown string) (string, error) {
	if o.note == nil {
		return "", errors.New("note service unavailable")
	}
	return o.note.SyncIssueBodyNote(ctx, issueID, title, existingBodyNoteID, markdown)
}

func (o *Orchestration) IssueBodyNoteID(ctx context.Context, issueRef string) (string, string, bool) {
	if o.issue == nil {
		return "", "", false
	}
	iss, apiErr := o.issue.Get(ctx, issueRef)
	if apiErr != nil {
		return "", "", false
	}
	return iss.Id, iss.BodyNoteId, true
}

func (o *Orchestration) CreateWrapUpIssue(ctx context.Context, title string, repo *string) (string, int64, bool) {
	if o.issue == nil {
		return "", 0, false
	}
	applied, apiErr := o.issue.Create(ctx, protocol.IssueRequest{Title: title, Repo: repo})
	if apiErr != nil {
		return "", 0, false
	}
	return applied.Issue.Id, applied.Issue.Number, true
}

func (o *Orchestration) SetIssueBodyNote(ctx context.Context, issueID, noteID string) error {
	if o.issue == nil {
		return errors.New("issue service unavailable")
	}
	if _, apiErr := o.issue.SetBodyNote(ctx, issueID, noteID); apiErr != nil {
		return errors.New(apiErr.Message)
	}
	return nil
}

// RecordIssueAcceptance mutates an issue's linked Acceptance Base table (creating one lazily when absent).
func (o *Orchestration) RecordIssueAcceptance(ctx context.Context, req protocol.IssueAcceptanceRecordInput) (protocol.IssueAcceptanceRecordResult, *protocol.ApiError) {
	if o == nil || o.issue == nil || o.note == nil {
		return protocol.IssueAcceptanceRecordResult{}, protocol.NewApiError(protocol.BizCodeInternalError, "issue or note service unavailable")
	}
	iss, apiErr := o.issue.Get(ctx, req.Id)
	if apiErr != nil {
		return protocol.IssueAcceptanceRecordResult{}, apiErr
	}
	now := o.store.NowMS()
	accID := ""
	if iss.AcceptanceNoteId != nil {
		accID = strings.TrimSpace(*iss.AcceptanceNoteId)
	}
	if accID == "" {
		seedDoc := note.AcceptanceBaseDocument(protocol.AcceptancePresetGeneral, nil, iss.Repo, now)
		rawSeed, err := note.SerializeBaseDocument(&seedDoc)
		if err != nil {
			return protocol.IssueAcceptanceRecordResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		inTree := false
		mime := "application/json"
		items := []protocol.NoteFileWriteItem{{
			Path:    note.BaseFilePath,
			Content: rawSeed,
			Mime:    &mime,
		}}
		created, cErr := o.note.Create(ctx, protocol.NoteRequest{
			Title:    fmt.Sprintf("Acceptance · #%d %s", iss.Number, iss.Title),
			NoteType: protocol.NoteTypeBase,
			InTree:   &inTree,
			Files:    &items,
		})
		if cErr != nil {
			return protocol.IssueAcceptanceRecordResult{}, cErr
		}
		accID = string(created.ID)
		prog := note.AcceptanceProgress(&seedDoc)
		if _, sErr := o.issue.SetAcceptanceNote(ctx, iss.Id, accID, &prog); sErr != nil {
			return protocol.IssueAcceptanceRecordResult{}, sErr
		}
	}

	file, fErr := o.note.FileGet(ctx, protocol.NoteFileGetRequest{
		ID:   protocol.NoteId(accID),
		Path: note.BaseFilePath,
	})
	if fErr != nil {
		return protocol.IssueAcceptanceRecordResult{}, fErr
	}
	doc, pErr := note.ParseBaseDocument(file.Content)
	if pErr != nil {
		return protocol.IssueAcceptanceRecordResult{}, protocol.NewApiError(protocol.BizCodeInternalError, pErr.Error())
	}
	rowID, mErr := note.ApplyAcceptanceMutation(&doc, req, now)
	if mErr != nil {
		return protocol.IssueAcceptanceRecordResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, mErr.Error())
	}
	encoded, sErr := note.SerializeBaseDocument(&doc)
	if sErr != nil {
		return protocol.IssueAcceptanceRecordResult{}, protocol.NewApiError(protocol.BizCodeInternalError, sErr.Error())
	}
	mime := "application/json"
	origin := "issue.acceptance.record"
	if _, wErr := o.note.FileWrite(ctx, protocol.NoteFileWriteRequest{
		ID:     protocol.NoteId(accID),
		Origin: &origin,
		Files: []protocol.NoteFileWriteItem{{
			Path:    note.BaseFilePath,
			Content: encoded,
			Mime:    &mime,
		}},
	}); wErr != nil {
		return protocol.IssueAcceptanceRecordResult{}, wErr
	}
	prog := note.AcceptanceProgress(&doc)
	if _, uErr := o.issue.SetAcceptanceNote(ctx, iss.Id, accID, &prog); uErr != nil {
		return protocol.IssueAcceptanceRecordResult{}, uErr
	}
	return protocol.IssueAcceptanceRecordResult{
		IssueId:          iss.Id,
		AcceptanceNoteId: accID,
		RowId:            rowID,
		Progress:         prog,
	}, nil
}

// HandleIssueComment wakes explicitly @mentioned Bots when a human comments on an issue.
// Bot-authored comments never trigger another Bot to prevent self-excitation loops.
func (o *Orchestration) HandleIssueComment(ctx context.Context, iss protocol.Issue, author protocol.ActorRef, commentID, body string) {
	if o == nil || o.agent == nil || o.store == nil || o.store.SQL == nil || o.store.SQL.Inbox == nil {
		return
	}
	if author.Kind != protocol.ActorRefKindUser {
		return
	}
	if iss.Status.IsClosed() {
		return
	}
	targets := o.agent.ExtractExplicitAgentMentions(ctx, body)
	if len(targets) == 0 {
		return
	}
	now := o.store.NowMS()
	for _, ag := range targets {
		raw, _ := json.Marshal(botInboxPayload{
			IssueID:      iss.Id,
			CommentText:  body,
			SkipDebounce: true,
		})
		trig := commentID
		_, inserted, err := o.store.SQL.Inbox.Enqueue(ctx, store.NewInboxItem{
			IdempotencyKey: fmt.Sprintf("issue.comment:%s:%s", commentID, ag.Id),
			RecipientKind:  store.InboxRecipientBot,
			RecipientID:    ag.Id,
			Kind:           store.InboxEntryMention,
			SubjectKind:    store.InboxSubjectIssue,
			SubjectID:      iss.Id,
			TriggerID:      &trig,
			SenderKind:     protocol.ActorKindUser,
			SenderID:       author.Id,
			SenderName:     author.Id,
			Body:           body,
			PayloadJSON:    string(raw),
			AvailableAt:    now,
			CreatedAt:      now,
		})
		if err == nil && inserted {
			o.wakeBotLane(ag.Id, store.InboxSubjectIssue, iss.Id, true)
		}
	}
}

func (o *Orchestration) ResolveChannelAgent(ctx context.Context, channelID string) string {
	if o.channel != nil {
		for _, id := range o.channel.ActiveAgentMemberIDs(ctx, channelID) {
			if o.agent == nil {
				return id
			}
			if ag, ok := o.agent.ResolveChannelAgent(ctx, id); ok {
				return ag.Id
			}
		}
	}
	return ""
}

func (o *Orchestration) UpdateProvider(_ context.Context, req protocol.ProviderUpdate) (protocol.ProviderStatus, *protocol.ApiError) {
	res, apiErr := o.provider.Update(req)
	if apiErr == nil && o.agent != nil {
		o.agent.RefreshVivianStatus(o.setting.HasChatKey())
	}
	return res, apiErr
}

func (o *Orchestration) VerifyProvider(ctx context.Context, req protocol.ProviderVerifyRequest) (protocol.ProviderStatus, *protocol.ApiError) {
	res, apiErr := o.provider.Verify(ctx, req)
	if apiErr == nil && o.agent != nil {
		o.agent.RefreshVivianStatus(o.setting.HasChatKey())
	}
	return res, apiErr
}

func (o *Orchestration) UpdateSettings(ctx context.Context, req protocol.SettingsUpdate) (protocol.SettingsStatus, *protocol.ApiError) {
	res, apiErr := o.setting.Update(req)
	if apiErr == nil {
		if req.DeepseekApiKey != nil && o.agent != nil {
			o.agent.RefreshVivianStatus(o.setting.HasChatKey())
		}
		if req.ConnectorOutbox != nil && req.ConnectorOutbox.AutoDropExcess && o.connector != nil {
			o.connector.EnforceOutboxPolicyAll(ctx)
		}
	}
	return res, apiErr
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
		o.store.Feed.FlushPendingSync(ctx)
	}
}

func (o *Orchestration) tickOnce(ctx context.Context) {
	now := o.store.NowMS()
	if o.store.SQL != nil && o.store.SQL.Outbox != nil {
		_, _ = o.store.SQL.Outbox.ReclaimExpiredLeases(ctx, now)
	}
	o.drainMediaOutbox(ctx)
	o.drainIssueOutbox(ctx)
	o.RunDueCrons(ctx)
	o.recoverPendingBotInboxes(ctx)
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
			var ann domainmedia.Announcement
			if uerr := json.Unmarshal([]byte(item.PayloadJSON), &ann); uerr != nil {
				_ = o.store.SQL.Outbox.Fail(ctx, item.ID, "invalid media.announcement payload: "+uerr.Error(), now)
				continue
			}
			targetCh := strings.TrimSpace(ann.Channel)
			if targetCh == "" {
				targetCh = o.channel.DefaultChannelID(ctx)
			}
			sendKey := strings.TrimSpace(ann.SendKey)
			if sendKey == "" {
				sendKey = "media-outbox:" + item.ID
			}
			attachments := ann.Attachments
			sayReq := protocol.SayRequest{
				Id:          targetCh,
				Text:        ann.Text,
				Attachments: &attachments,
				SendKey:     &sendKey,
			}
			apiErr := o.postMediaAnnouncement(ctx, sayReq, ann.From)
			if apiErr != nil && apiErr.BizCode == protocol.BizCodeChannelNotFound {
				if fallback := o.channel.DefaultChannelID(ctx); fallback != "" && fallback != targetCh {
					sayReq.Id = fallback
					apiErr = o.postMediaAnnouncement(ctx, sayReq, ann.From)
				}
			}
			if apiErr != nil {
				if item.Attempts >= mediaAnnouncementMaxOutboxAttempts {
					_ = o.store.SQL.Outbox.Fail(ctx, item.ID, apiErr.Message, now)
				} else {
					_ = o.store.SQL.Outbox.Reschedule(ctx, item.ID, now+mediaAnnouncementRetryBackoffMS, apiErr.Message)
				}
				continue
			}
			_ = o.store.SQL.Outbox.Complete(ctx, item.ID, now)
		}
	}
}

func (o *Orchestration) postMediaAnnouncement(ctx context.Context, sayReq protocol.SayRequest, from string) *protocol.ApiError {
	if agentID := strings.TrimSpace(from); agentID != "" {
		_, err := o.channel.sendAs(ctx, sayReq, protocol.ParticipantAgent(agentID).String(), protocol.ActorKindBot, agentID, &agentID)
		return err
	}
	_, err := o.channel.sendAs(ctx, sayReq, protocol.ParticipantSystem("system").String(), protocol.ActorKindSystem, "VibeValley", nil)
	return err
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
			if n, err := o.store.SQL.Outbox.PruneSettledBatch(ctx, now-outboxDoneRetentionMS, maintenanceBatchLimit); err == nil {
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
		}
		if o.store.SQL.Inbox != nil {
			if n, err := o.store.SQL.Inbox.PruneSettledBatch(ctx, now-settledInboxRetentionMS, maintenanceBatchLimit); err == nil {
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

// ChannelName implements connector.Host, resolving a bound channel id to its display title.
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

// ChannelExists implements connector.Host, verifying that channelID refers to a real channel.
func (o *Orchestration) ChannelExists(ctx context.Context, channelID string) bool {
	if o == nil || o.channel == nil {
		return false
	}
	ch, err := o.channel.GetChannelRow(ctx, strings.TrimSpace(channelID))
	return err == nil && ch != nil
}

// HandleInbound implements connector.Host, posting inbound IM text idempotently to the bound channel.
func (o *Orchestration) HandleInbound(ctx context.Context, req connector.InboundDispatch) (string, string, error) {
	targetCh := o.channel.DefaultChannelID(ctx)
	if req.BoundChannelID != nil && strings.TrimSpace(*req.BoundChannelID) != "" {
		targetCh = strings.TrimSpace(*req.BoundChannelID)
	}
	text := req.Text
	if req.QuotedMessageID != nil && strings.TrimSpace(*req.QuotedMessageID) != "" {
		qid := strings.TrimSpace(*req.QuotedMessageID)
		if !strings.Contains(text, qid) {
			text = "> [quoted:" + qid + "]\n" + text
		}
	}
	sendKey := req.SendKey
	msg, apiErr := o.channel.Send(ctx, protocol.SayRequest{
		Id:      targetCh,
		Text:    text,
		SendKey: &sendKey,
	})
	if apiErr != nil && apiErr.BizCode == protocol.BizCodeChannelNotFound && req.BoundChannelID != nil {
		fallback := o.channel.DefaultChannelID(ctx)
		if fallback != "" && fallback != targetCh {
			msg, apiErr = o.channel.Send(ctx, protocol.SayRequest{
				Id:      fallback,
				Text:    text,
				SendKey: &sendKey,
			})
		}
	}
	if apiErr != nil {
		return "", "", apiErr
	}
	return msg.Id, "", nil
}

// ExecuteTool implements media.VoiceDelegationRunner for the 7 live voice fast tools.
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
