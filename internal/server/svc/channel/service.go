// Package channel implements the isolated collaboration channel, thread, message, reaction, and pin service.
package channel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/storage"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/db"
)

const localUserParticipant = "user:self"

// Deps declares the explicit, immutable dependencies of the Channel service.
type Deps struct {
	ChannelRepo   *store.ChannelService
	UserRepo      *store.UserService
	StorageRepo   *store.StorageService
	KV            *store.KVService
	Storage       storage.Backend
	BeginTx       func(ctx context.Context) (*db.Tx, error)
	Clock         kitcore.Clock
	ResolveHandle func(ctx context.Context, raw string) (*store.UserRow, error)
	SyncSlices    feed.SyncFunc
}

// Service owns collaboration channels, threads, messages, reactions, pins,
// and unread tracking backed by store.ChannelService.
type Service struct {
	mu              sync.Mutex
	chRepo          *store.ChannelService
	userRepo        *store.UserService
	storageRepo     *store.StorageService
	kv              *store.KVService
	machineBindings map[string]string
	storage         storage.Backend
	beginTx       func(ctx context.Context) (*db.Tx, error)
	clock         kitcore.Clock
	resolveHandle        func(ctx context.Context, raw string) (*store.UserRow, error)
	syncSlices           feed.SyncFunc
	onNewMessage         func(ctx context.Context, msg protocol.ChatMessage)
	onChannelEnvChanged  func(ctx context.Context, channelID string)
}

// Open ensures the default "general" channel exists in store.ChannelService.
func Open(ctx context.Context, deps Deps) *Service {
	clk := deps.Clock
	if clk == nil {
		clk = kitcore.SystemClock{}
	}
	svc := &Service{
		chRepo:        deps.ChannelRepo,
		userRepo:      deps.UserRepo,
		storageRepo:   deps.StorageRepo,
		kv:            deps.KV,
		storage:       deps.Storage,
		beginTx:       deps.BeginTx,
		clock:         clk,
		resolveHandle: deps.ResolveHandle,
		syncSlices:    deps.SyncSlices,
	}
	now := svc.nowMS()
	_ = svc.chRepo.AddParticipant(ctx, localUserParticipant, protocol.ActorKindUser, "You", now)
	defID, _ := svc.chRepo.DefaultID(ctx)
	if defID == nil {
		id := "general"
		_ = svc.chRepo.CreateChannel(ctx, store.NewChannel{
			ID:        id,
			IsDefault: true,
			Name:      "general",
			At:        now,
		})
		defID = &id
	}
	if defID != nil && *defID != "" {
		_ = svc.chRepo.SeedRoomParticipantIfAbsent(ctx, *defID, localUserParticipant, protocol.ActorKindUser, "You", nil, now)
	}
	return svc
}

func (c *Service) nowMS() int64 {
	return c.clock.Now().UnixMilli()
}

func (c *Service) notifySlices(ctx context.Context, mask protocol.SliceMask) {
	c.syncSlices.Sync(ctx, mask)
}

// SetOnNewMessage registers an orchestration hook fired after a message is persisted.
func (c *Service) SetOnNewMessage(fn func(ctx context.Context, msg protocol.ChatMessage)) {
	c.mu.Lock()
	c.onNewMessage = fn
	c.mu.Unlock()
}

// SetOnChannelEnvChanged registers an orchestration hook fired when a channel's linked repo or machine changes.
func (c *Service) SetOnChannelEnvChanged(fn func(ctx context.Context, channelID string)) {
	c.mu.Lock()
	c.onChannelEnvChanged = fn
	c.mu.Unlock()
}

func (c *Service) fireChannelEnvChanged(ctx context.Context, channelID string) {
	c.mu.Lock()
	fn := c.onChannelEnvChanged
	c.mu.Unlock()
	if fn != nil {
		fn(ctx, channelID)
	}
}

func (c *Service) rowToChannel(ctx context.Context, r store.ChannelRow) protocol.Channel {
	read, _ := c.chRepo.ReadCursor(ctx, localUserParticipant, r.ID)
	ch := rowToChannelWithRead(r, read)
	c.applyChannelMachine(ctx, &ch)
	c.populateChannelParticipants(ctx, localUserParticipant, []protocol.Channel{ch})
	return ch
}

func rowToChannelWithRead(r store.ChannelRow, read *int64) protocol.Channel {
	title := r.ID
	if r.Name != nil && *r.Name != "" {
		title = *r.Name
	}
	cat := "channels"
	if r.Category != nil && *r.Category != "" {
		cat = *r.Category
	}
	notify := r.Notify
	if notify == "" {
		notify = protocol.NotifyAll
	}
	var unread *int64
	if r.LastNumber != nil {
		var rVal int64
		if read != nil {
			rVal = *read
		}
		u := max(*r.LastNumber-rVal, 0)
		unread = &u
	}
	return protocol.Channel{
		Id:          r.ID,
		Type:        r.Type,
		Default:     r.IsDefault,
		Parent:      r.ParentID,
		Category:    cat,
		Position:    r.Position,
		Archived:    r.ArchivedAt,
		Notify:      notify,
		Root:        r.RootID,
		RootNumber:  r.RootNumber,
		Name:        r.Name,
		Description: kitcore.DerefString(r.Description),
		Repo:        r.Repo,
		LastNumber:  r.LastNumber,
		Replies:     r.ReplyCount,
		Read:        read,
		Unread:      unread,
		Title:       title,
		At:          r.CreatedAt,
	}
}

type messageMeta struct {
	Attachments []protocol.Attachment     `json:"attachments,omitempty"`
	ViewContext *protocol.NoteViewContext `json:"viewContext,omitempty"`
}

func msgRowToChatMessage(r store.MsgRow) protocol.ChatMessage {
	name := r.SenderName
	if name == "" {
		name = r.SenderID
	}
	var actor protocol.Actor
	switch r.SenderKind {
	case protocol.ActorKindAgent:
		actor = protocol.ActorAgent(r.SenderID, protocol.AgentRoleWorker, &name, nil)
	case protocol.ActorKindSystem:
		actor = protocol.ActorSystem(r.SenderID, &name)
	default:
		actor = protocol.ActorUser(r.SenderID, &name)
	}
	var reactions []protocol.Reaction
	if r.Reactions != nil && *r.Reactions != "" {
		_ = json.Unmarshal([]byte(*r.Reactions), &reactions)
	}
	var meta messageMeta
	if r.Meta != nil && json.Unmarshal([]byte(*r.Meta), &meta) != nil {
		meta = messageMeta{}
	}
	return protocol.ChatMessage{
		Id:          r.ID,
		Number:      r.Number,
		Channel:     r.ChannelID,
		From:        r.SenderID,
		Actor:       actor,
		Name:        name,
		Agent:       r.SenderAgent,
		Kind:        r.Kind,
		Text:        r.Body,
		SendKey:     r.SendKey,
		At:          r.CreatedAt,
		Revision:    r.Revision,
		ReplyTo:     r.ReplyNumber,
		Edited:      r.EditedAt,
		Deleted:     r.DeletedAt,
		Pinned:      r.PinnedAt,
		Reactions:   reactions,
		Attachments: meta.Attachments,
		ViewContext: meta.ViewContext,
	}
}

func (c *Service) findChannel(ctx context.Context, id string) (*store.ChannelRow, error) {
	return c.chRepo.GetChannel(ctx, id)
}

// GetChannelRow returns the raw persisted ChannelRow for L4 orchestration routing.
func (c *Service) GetChannelRow(ctx context.Context, id string) (*store.ChannelRow, error) {
	return c.chRepo.GetChannel(ctx, id)
}

func normalizeOptionalTrimmed(p *string) *string {
	if p == nil {
		return nil
	}
	t := strings.TrimSpace(*p)
	if t == "" {
		return nil
	}
	return &t
}

// ChannelTitle resolves a channel id to its display title via a single PK lookup.
func (c *Service) ChannelTitle(ctx context.Context, id string) string {
	row, err := c.chRepo.GetChannel(ctx, id)
	if err == nil && row != nil && row.Name != nil && *row.Name != "" {
		return *row.Name
	}
	return id
}

// DefaultChannelID returns the canonical default channel id ("general" fallback).
func (c *Service) DefaultChannelID(ctx context.Context) string {
	if id, err := c.chRepo.DefaultID(ctx); err == nil && id != nil && *id != "" {
		return *id
	}
	return "general"
}

// Create makes a new collaboration channel in store.ChannelService and returns its id.
func (c *Service) Create(ctx context.Context, req protocol.ChannelRequest) (string, *protocol.ApiError) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "channel name is required")
	}
	caller := actor.From(ctx)
	now := c.nowMS()
	id := kitcore.PrefixedID("ch")
	if err := c.chRepo.CreateChannel(ctx, store.NewChannel{
		ID:          id,
		IsDefault:   false,
		Name:        name,
		Description: req.Description,
		Repo:        normalizeOptionalTrimmed(req.Repo),
		At:          now,
	}); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	isPrivate := req.Visibility != nil && *req.Visibility == protocol.ChannelVisibilityPrivate
	if isPrivate {
		if err := c.userRepo.SetChannelVisibility(ctx, id, protocol.ChannelVisibilityPrivate, caller.ParticipantString(), now); err != nil {
			return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	tx, err := c.beginTx(ctx)
	if err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
		ChannelID: id, ID: caller.ParticipantString(), Kind: protocol.ActorKindUser, Name: caller.DisplayName, JoinedAt: now,
	})
	for _, m := range req.Members {
		if pid, kind, mName, apiErr := c.resolveParticipantInput(ctx, m); apiErr == nil {
			var agPtr *string
			if kind == protocol.ActorKindAgent {
				agID := strings.TrimPrefix(pid, "agent:")
				if strings.EqualFold(agID, "orchestrator") || agID == "" {
					continue
				}
				agPtr = &agID
			}
			_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
				ChannelID: id, ID: pid, Kind: kind, Name: mName, AgentID: agPtr, JoinedAt: now,
			})
		}
	}
	if _, err := tx.Commit(); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.notifySlices(ctx, protocol.SliceMaskCollab)
	return id, nil
}

// Update modifies channel metadata and optional member list in store.ChannelService.
func (c *Service) Update(ctx context.Context, req protocol.ChannelUpdateInput) *protocol.ApiError {
	existing, err := c.findChannel(ctx, req.Id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if existing == nil {
		return protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	tx, err := c.beginTx(ctx)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		n := strings.TrimSpace(*req.Name)
		if err := c.chRepo.RenameChannelInTx(ctx, tx, req.Id, &n); err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	repoChanged := false
	if req.Description != nil || req.Repo != nil {
		desc := existing.Description
		if req.Description != nil {
			desc = req.Description
		}
		repo := existing.Repo
		if req.Repo != nil {
			repo = normalizeOptionalTrimmed(req.Repo)
		}
		repoChanged = req.Repo != nil && kitcore.DerefString(repo) != kitcore.DerefString(existing.Repo)
		if err := c.chRepo.UpdateChannelInTx(ctx, tx, req.Id, desc, repo); err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	if req.Members != nil && existing.Type == protocol.ChannelTypeChannel {
		now := c.nowMS()
		desired := make(map[string]bool, len(*req.Members))
		for _, m := range *req.Members {
			if pid, kind, mName, apiErr := c.resolveParticipantInput(ctx, m); apiErr == nil {
				var agPtr *string
				if kind == protocol.ActorKindAgent {
					agID := strings.TrimPrefix(pid, "agent:")
					if strings.EqualFold(agID, "orchestrator") || agID == "" {
						continue
					}
					agPtr = &agID
				}
				desired[pid] = true
				_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
					ChannelID: req.Id, ID: pid, Kind: kind, Name: mName, AgentID: agPtr, JoinedAt: now,
				})
			}
		}
		if parts, pErr := c.chRepo.Participants(ctx); pErr == nil {
			for _, pt := range parts {
				if pt.ChannelID != req.Id || pt.LeftAt != nil || pt.Kind != protocol.ActorKindAgent {
					continue
				}
				if !desired[pt.ID] {
					left := now
					pt.LeftAt = &left
					_ = c.chRepo.UpsertParticipantInTx(ctx, tx, pt)
				}
			}
		}
	}
	machineChanged := false
	if req.MachineId != nil {
		prevMachine := c.ChannelMachine(ctx, req.Id)
		nextMachine := strings.TrimSpace(*req.MachineId)
		if nextMachine == protocol.LocalMachineId {
			nextMachine = ""
		}
		machineChanged = prevMachine != nextMachine
	}
	if req.Category != nil {
		if err := c.chRepo.SetCategoryInTx(ctx, tx, req.Id, req.Category); err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	if _, err := tx.Commit(); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if req.MachineId != nil {
		if err := c.SetChannelMachine(ctx, req.Id, *req.MachineId); err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		if repoChanged || machineChanged {
			c.fireChannelEnvChanged(ctx, req.Id)
		}
		return nil
	}
	if repoChanged {
		c.fireChannelEnvChanged(ctx, req.Id)
	}
	c.notifySlices(ctx, protocol.SliceMaskCollab)
	return nil
}

// Resolve only uploaded objects, in request order. Keep storage I/O outside
// the SQLite write transaction, including when the backend is remote.
func (c *Service) messageMeta(ctx context.Context, req protocol.SayRequest) (*string, *protocol.ApiError) {
	meta := messageMeta{ViewContext: req.ViewContext}
	if req.Attachments != nil && len(*req.Attachments) > 0 {
		ids := *req.Attachments
		for _, id := range ids {
			if len(id) != sha256.Size*2 {
				return nil, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid attachment ID")
			}
			if _, err := hex.DecodeString(id); err != nil {
				return nil, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid attachment ID")
			}
		}
		if c.storageRepo == nil || c.storage == nil {
			return nil, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "attachment storage unavailable")
		}
		uploaded, err := c.storageRepo.FindAttachmentsMap(ctx, ids)
		if err != nil {
			return nil, protocol.NewApiError(protocol.BizCodeInternalError, "could not resolve attachments")
		}
		for _, id := range ids {
			a, ok := uploaded[id]
			if !ok {
				return nil, protocol.NewApiError(protocol.BizCodeNotFound, "attachment not found")
			}
			obj, found, err := c.storage.Head(ctx, storage.AttachmentKey(a.Id))
			if err != nil {
				return nil, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "could not check attachment")
			}
			if !found || obj.Size != a.Size {
				return nil, protocol.NewApiError(protocol.BizCodeNotFound, "attachment content unavailable")
			}
			meta.Attachments = append(meta.Attachments, a)
		}
	}
	if len(meta.Attachments) == 0 && meta.ViewContext == nil {
		return nil, nil
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid message metadata")
	}
	return new(string(raw)), nil
}

// Send appends a new message into a channel via store.ChannelService.
func (c *Service) Send(ctx context.Context, req protocol.SayRequest) (protocol.ChatMessage, *protocol.ApiError) {
	if _, apiErr := c.requireChannelAccess(ctx, req.Id); apiErr != nil {
		return protocol.ChatMessage{}, apiErr
	}
	text := strings.TrimSpace(req.Text)
	hasAttachments := req.Attachments != nil && len(*req.Attachments) > 0
	if text == "" && !hasAttachments {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "message text is required")
	}
	meta, apiErr := c.messageMeta(ctx, req)
	if apiErr != nil {
		return protocol.ChatMessage{}, apiErr
	}
	caller := actor.From(ctx)
	now := c.nowMS()
	sender := caller.ParticipantString()
	senderKind := protocol.ActorKindUser
	senderName := caller.DisplayName
	if req.From != nil {
		sender = req.From.String()
		if req.From.IsAgent() {
			senderKind = protocol.ActorKindAgent
		}
	}
	if req.FromName != nil && strings.TrimSpace(*req.FromName) != "" {
		senderName = strings.TrimSpace(*req.FromName)
	}
	msgID := kitcore.PrefixedID("msg")
	targets, apiErr := c.mentionTargets(ctx, text)
	if apiErr != nil {
		return protocol.ChatMessage{}, apiErr
	}
	// A human send advances that user's read cursor even without a mention.
	// Internal workers can still post agent replies outside team RPCs.
	if caller.IsTeam && (senderKind == protocol.ActorKindUser || len(targets) > 0) &&
		(sender != caller.ParticipantString() || senderName != caller.DisplayName) {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeForbidden, "cannot send as another user")
	}
	tx, err := c.beginTx(ctx)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	var sendKeyPtr *string
	if req.SendKey != nil {
		if sk := strings.TrimSpace(*req.SendKey); sk != "" {
			sendKeyPtr = &sk
			if existingMsg, err := c.chRepo.MessageBySendKeyInTx(ctx, tx, sender, sk); err == nil && existingMsg != nil {
				return msgRowToChatMessage(*existingMsg), nil
			}
		}
	}
	_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
		ID: sender, Kind: senderKind, Name: senderName, JoinedAt: now,
	})
	rev, err := c.chRepo.BumpRevisionInTx(ctx, tx, req.Id)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	num, err := c.chRepo.InsertMessageInTx(ctx, tx, store.NewMessage{
		ID:          msgID,
		ChannelID:   req.Id,
		Sender:      sender,
		SenderKind:  senderKind,
		SenderName:  senderName,
		SenderAgent: req.Agent,
		Kind:        protocol.MessageKindChat,
		Body:        text,
		Meta:        meta,
		SendKey:     sendKeyPtr,
		At:          now,
		Revision:    rev,
		ReplyNumber: req.ReplyTo,
	})
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := c.chRepo.TouchChannelInTx(ctx, tx, req.Id, num); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := c.writeMentions(ctx, tx, msgID, targets); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if senderKind == protocol.ActorKindUser {
		_ = c.chRepo.SetReadCursorInTx(ctx, tx, sender, req.Id, num, now)
	}
	if _, err := tx.Commit(); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	row, _ := c.chRepo.MessageByID(ctx, msgID)
	var msg protocol.ChatMessage
	if row != nil {
		msg = msgRowToChatMessage(*row)
	}
	c.notifySlices(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox)
	c.mu.Lock()
	cb := c.onNewMessage
	c.mu.Unlock()
	if cb != nil {
		cb(ctx, msg)
	}
	return msg, nil
}

// MessageList lists messages in a channel, oldest first.
func (c *Service) MessageList(ctx context.Context, req protocol.ChannelMessageListInput) ([]protocol.ChatMessage, *protocol.ApiError) {
	if _, apiErr := c.requireChannelAccess(ctx, req.Id); apiErr != nil {
		return nil, apiErr
	}
	var err error
	limit := 200
	if req.Limit != nil && *req.Limit > 0 {
		limit = int(*req.Limit)
	}
	var rows []store.MsgRow
	if req.Before != nil {
		rows, err = c.chRepo.MessagesBefore(ctx, req.Id, *req.Before, limit)
	} else {
		rows, err = c.chRepo.MessagesAfter(ctx, req.Id, 0, limit)
	}
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	out := make([]protocol.ChatMessage, 0, len(rows))
	for _, r := range rows {
		out = append(out, msgRowToChatMessage(r))
	}
	return out, nil
}

func (c *Service) requireMessageAccess(ctx context.Context, id string) (*store.MsgRow, *protocol.ApiError) {
	row, err := c.chRepo.MessageByID(ctx, id)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return nil, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	if _, apiErr := c.requireChannelAccess(ctx, row.ChannelID); apiErr != nil {
		return nil, apiErr
	}
	return row, nil
}

// MessageUpdate edits a message's text in store.ChannelService.
func (c *Service) MessageUpdate(ctx context.Context, req protocol.MessageEdit) (protocol.ChatMessage, *protocol.ApiError) {
	row, apiErr := c.requireMessageAccess(ctx, req.Id)
	if apiErr != nil {
		return protocol.ChatMessage{}, apiErr
	}
	if caller := actor.From(ctx); caller.IsTeam && row.SenderID != caller.ParticipantString() {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeForbidden, "cannot edit another sender's message")
	}
	targets, apiErr := c.mentionTargets(ctx, req.Text)
	if apiErr != nil {
		return protocol.ChatMessage{}, apiErr
	}
	tx, err := c.beginTx(ctx)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	rev, _ := c.chRepo.BumpRevisionInTx(ctx, tx, row.ChannelID)
	if err := c.chRepo.EditMessageInTx(ctx, tx, req.Id, req.Text, c.nowMS(), rev); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := c.chRepo.DeleteMentionsForMessageInTx(ctx, tx, req.Id); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := c.writeMentions(ctx, tx, req.Id, targets); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if _, err := tx.Commit(); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.notifySlices(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox)
	updated, _ := c.chRepo.MessageByID(ctx, req.Id)
	if updated == nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	return msgRowToChatMessage(*updated), nil
}

// MessageDelete soft-deletes a message preserving its sequence number.
func (c *Service) MessageDelete(ctx context.Context, id string) *protocol.ApiError {
	row, apiErr := c.requireMessageAccess(ctx, id)
	if apiErr != nil {
		return apiErr
	}
	tx, err := c.beginTx(ctx)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	rev, _ := c.chRepo.BumpRevisionInTx(ctx, tx, row.ChannelID)
	if err := c.chRepo.DeleteMessageInTx(ctx, tx, id, c.nowMS(), rev); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	_, err = tx.Commit()
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.notifySlices(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox)
	return nil
}

// MessageSearch searches messages via store.ChannelService (FTS5/SQL).
func (c *Service) MessageSearch(ctx context.Context, req protocol.MessageSearch) []protocol.MessageHit {
	q := strings.TrimSpace(req.Text)
	if q == "" {
		return []protocol.MessageHit{}
	}
	rows, err := c.chRepo.SearchMessages(ctx, store.SearchParams{
		Text:    q,
		Channel: kitcore.DerefString(req.Channel),
		Before:  math.MaxInt64,
		N:       50,
	})
	if err != nil {
		return []protocol.MessageHit{}
	}
	visible := make(map[string]struct{})
	for _, ch := range c.List(ctx) {
		visible[ch.Id] = struct{}{}
	}
	out := make([]protocol.MessageHit, 0, len(rows))
	for _, pr := range rows {
		if _, ok := visible[pr.Row.ChannelID]; !ok {
			continue
		}
		msg := msgRowToChatMessage(pr.Row)
		out = append(out, protocol.MessageHit{
			Message: msg,
			Channel: msg.Channel,
			Address: fmt.Sprintf("#%s/%d", msg.Channel, msg.Number),
		})
	}
	return out
}

// Delete removes a non-default channel.
func (c *Service) Delete(ctx context.Context, id string) *protocol.ApiError {
	existing, _ := c.findChannel(ctx, id)
	if existing == nil {
		return protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	if existing.IsDefault {
		return protocol.NewApiError(protocol.BizCodeChannelRefused, "cannot delete default channel")
	}
	tx, err := c.beginTx(ctx)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if err := c.chRepo.DeleteChannelInTx(ctx, tx, id); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	_, _ = tx.Commit()
	c.notifySlices(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox)
	return nil
}

// PreviewDelete previews channel deletion.
func (c *Service) PreviewDelete(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	existing, _ := c.findChannel(ctx, id)
	if existing == nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	if existing.IsDefault {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeChannelRefused, "cannot delete default channel")
	}
	return protocol.Preview{Does: []string{fmt.Sprintf("Delete channel %q", id)}}, nil
}
