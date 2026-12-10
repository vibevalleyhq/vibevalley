// Package channel implements the isolated collaboration channel, thread, message, reaction, and pin service.
// It explicitly depends only on store.ChannelService, store.UserService, TxBeginner, Clock, and callbacks.
package channel

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/db"
)

const localUserParticipant = "user:self"

// Deps declares the explicit, immutable dependencies of the Channel service.
type Deps struct {
	ChannelRepo   *store.ChannelService
	UserRepo      *store.UserService
	BeginTx       func(ctx context.Context) (*db.Tx, error)
	Clock         kitcore.Clock
	ResolveHandle func(ctx context.Context, raw string) (*store.UserRow, error)
	SyncSlices    func(ctx context.Context, mask protocol.SliceMask)
}

// Service owns collaboration channels, threads, messages, reactions, pins,
// and unread tracking backed by store.ChannelService.
type Service struct {
	mu            sync.Mutex
	chRepo        *store.ChannelService
	userRepo      *store.UserService
	beginTx       func(ctx context.Context) (*db.Tx, error)
	clock         kitcore.Clock
	resolveHandle func(ctx context.Context, raw string) (*store.UserRow, error)
	syncSlices    func(ctx context.Context, mask protocol.SliceMask)
	onNewMessage  func(ctx context.Context, msg protocol.ChatMessage)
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
		beginTx:       deps.BeginTx,
		clock:         clk,
		resolveHandle: deps.ResolveHandle,
		syncSlices:    deps.SyncSlices,
	}
	now := svc.nowMS()
	_ = svc.chRepo.AddParticipant(ctx, localUserParticipant, protocol.ActorKindUser, "You", now)
	defID, _ := svc.chRepo.DefaultID(ctx)
	if defID == nil {
		_ = svc.chRepo.CreateChannel(ctx, store.NewChannel{
			ID:        "general",
			IsDefault: true,
			Name:      "general",
			At:        now,
		})
	}
	return svc
}

func (c *Service) nowMS() int64 {
	return c.clock.Now().UnixMilli()
}

func (c *Service) notifySlices(ctx context.Context, mask protocol.SliceMask) {
	if c.syncSlices != nil {
		c.syncSlices(ctx, mask)
	}
}

// SetOnNewMessage registers an orchestration hook fired after a message is persisted.
func (c *Service) SetOnNewMessage(fn func(ctx context.Context, msg protocol.ChatMessage)) {
	c.mu.Lock()
	c.onNewMessage = fn
	c.mu.Unlock()
}

func (c *Service) rowToChannel(ctx context.Context, r store.ChannelRow) protocol.Channel {
	read, _ := c.chRepo.ReadCursor(ctx, localUserParticipant, r.ID)
	return rowToChannelWithRead(r, read)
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
		Description: derefStr(r.Description),
		Repo:        r.Repo,
		LastNumber:  r.LastNumber,
		Replies:     r.ReplyCount,
		Read:        read,
		Unread:      unread,
		Title:       title,
		At:          r.CreatedAt,
	}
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
	return protocol.ChatMessage{
		Id:        r.ID,
		Number:    r.Number,
		Channel:   r.ChannelID,
		From:      r.SenderID,
		Actor:     actor,
		Name:      name,
		Agent:     r.SenderAgent,
		Kind:      r.Kind,
		Text:      r.Body,
		SendKey:   r.SendKey,
		At:        r.CreatedAt,
		Revision:  r.Revision,
		ReplyTo:   r.ReplyNumber,
		Edited:    r.EditedAt,
		Deleted:   r.DeletedAt,
		Pinned:    r.PinnedAt,
		Reactions: reactions,
	}
}

func (c *Service) findChannel(ctx context.Context, id string) (*store.ChannelRow, error) {
	return c.chRepo.GetChannel(ctx, id)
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
	id := newID("ch")
	if err := c.chRepo.CreateChannel(ctx, store.NewChannel{
		ID:          id,
		IsDefault:   false,
		Name:        name,
		Description: req.Description,
		Repo:        req.Repo,
		At:          now,
	}); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if req.Visibility != nil && *req.Visibility == protocol.ChannelVisibilityPrivate {
		if err := c.userRepo.SetChannelVisibility(ctx, id, protocol.ChannelVisibilityPrivate, caller.ParticipantString(), now); err != nil {
			return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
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
				_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
					ChannelID: id, ID: pid, Kind: kind, Name: mName, JoinedAt: now,
				})
			}
		}
		if _, err := tx.Commit(); err != nil {
			return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	c.notifySlices(ctx, protocol.SliceMaskCollab)
	return id, nil
}

// Update modifies channel metadata in store.ChannelService.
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
	if req.Description != nil || req.Repo != nil {
		desc := existing.Description
		if req.Description != nil {
			desc = req.Description
		}
		repo := existing.Repo
		if req.Repo != nil {
			repo = req.Repo
		}
		if err := c.chRepo.UpdateChannelInTx(ctx, tx, req.Id, desc, repo); err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	if req.Category != nil {
		if err := c.chRepo.SetCategoryInTx(ctx, tx, req.Id, req.Category); err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	if _, err := tx.Commit(); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.notifySlices(ctx, protocol.SliceMaskCollab)
	return nil
}

// Send appends a new message into a channel via store.ChannelService.
func (c *Service) Send(ctx context.Context, req protocol.SayRequest) (protocol.ChatMessage, *protocol.ApiError) {
	if _, apiErr := c.requireChannelAccess(ctx, req.Id); apiErr != nil {
		return protocol.ChatMessage{}, apiErr
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "message text is required")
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
	msgID := newID("msg")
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

// MessageUpdate edits a message's text in store.ChannelService.
func (c *Service) MessageUpdate(ctx context.Context, req protocol.MessageEdit) (protocol.ChatMessage, *protocol.ApiError) {
	row, err := c.chRepo.MessageByID(ctx, req.Id)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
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
	if _, err := tx.Commit(); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	updated, _ := c.chRepo.MessageByID(ctx, req.Id)
	if updated == nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	return msgRowToChatMessage(*updated), nil
}

// MessageDelete soft-deletes a message preserving its sequence number.
func (c *Service) MessageDelete(ctx context.Context, id string) *protocol.ApiError {
	row, err := c.chRepo.MessageByID(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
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
	return nil
}

// MessagePreviewDelete returns a dry-run preview for deleting a message.
func (c *Service) MessagePreviewDelete(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	row, err := c.chRepo.MessageByID(ctx, id)
	if err != nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	return protocol.Preview{Does: []string{fmt.Sprintf("Clear message #%d in %s", row.Number, row.ChannelID)}}, nil
}

// MessageSearch searches messages via store.ChannelService (FTS5/SQL).
func (c *Service) MessageSearch(ctx context.Context, req protocol.MessageSearch) []protocol.MessageHit {
	q := strings.TrimSpace(req.Text)
	if q == "" {
		return []protocol.MessageHit{}
	}
	rows, err := c.chRepo.SearchMessages(ctx, store.SearchParams{
		Text:    q,
		Channel: derefStr(req.Channel),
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

// ReactionSet toggles a reaction emoji on a message.
func (c *Service) ReactionSet(ctx context.Context, req protocol.ReactionSet) (protocol.ChatMessage, *protocol.ApiError) {
	row, err := c.chRepo.MessageByID(ctx, req.Id)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	msg := msgRowToChatMessage(*row)
	who := actor.From(ctx).ParticipantString()
	if req.From != nil {
		who = req.From.String()
	}
	found := false
	nextReactions := make([]protocol.Reaction, 0, len(msg.Reactions))
	for _, r := range msg.Reactions {
		if r.Emoji == req.Emoji {
			found = true
			if req.On {
				if !slices.Contains(r.By, who) {
					r.By = append(r.By, who)
				}
				nextReactions = append(nextReactions, r)
			} else {
				filtered := make([]string, 0, len(r.By))
				for _, u := range r.By {
					if u != who {
						filtered = append(filtered, u)
					}
				}
				if len(filtered) > 0 {
					r.By = filtered
					nextReactions = append(nextReactions, r)
				}
			}
		} else {
			nextReactions = append(nextReactions, r)
		}
	}
	if !found && req.On {
		nextReactions = append(nextReactions, protocol.Reaction{Emoji: req.Emoji, By: []string{who}})
	}
	msg.Reactions = nextReactions
	raw, _ := json.Marshal(msg.Reactions)
	s := string(raw)
	tx, err := c.beginTx(ctx)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	rev, _ := c.chRepo.BumpRevisionInTx(ctx, tx, row.ChannelID)
	if err := c.chRepo.SetReactionsInTx(ctx, tx, req.Id, &s, rev); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if _, err := tx.Commit(); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return msg, nil
}

// PinSet pins or unpins a message.
func (c *Service) PinSet(ctx context.Context, req protocol.ChannelPinSetInput) (protocol.ChatMessage, *protocol.ApiError) {
	row, err := c.chRepo.MessageByID(ctx, req.Id)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	var pinAt *int64
	if req.On {
		now := c.nowMS()
		pinAt = &now
	}
	tx, err := c.beginTx(ctx)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	rev, _ := c.chRepo.BumpRevisionInTx(ctx, tx, row.ChannelID)
	if err := c.chRepo.SetPinnedInTx(ctx, tx, req.Id, pinAt, rev); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if _, err := tx.Commit(); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	updated, _ := c.chRepo.MessageByID(ctx, req.Id)
	if updated == nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	return msgRowToChatMessage(*updated), nil
}

// PinList lists pinned messages in a channel.
func (c *Service) PinList(ctx context.Context, channelID string) ([]protocol.ChatMessage, *protocol.ApiError) {
	if _, apiErr := c.requireChannelAccess(ctx, channelID); apiErr != nil {
		return nil, apiErr
	}
	rows, err := c.chRepo.PinnedIn(ctx, channelID)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	out := make([]protocol.ChatMessage, 0, len(rows))
	for _, r := range rows {
		out = append(out, msgRowToChatMessage(r))
	}
	return out, nil
}

// ThreadCreate creates or returns a thread channel under a message.
func (c *Service) ThreadCreate(ctx context.Context, req protocol.ChannelThreadCreateInput) (string, *protocol.ApiError) {
	row, err := c.chRepo.MessageByID(ctx, req.Id)
	if err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return "", protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	id := "th_" + row.ID
	if existing, _ := c.findChannel(ctx, id); existing != nil {
		return id, nil
	}
	tx, err := c.beginTx(ctx)
	if err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if err := c.chRepo.CreateThreadInTx(ctx, tx, store.NewThread{
		ID: id, RootID: row.ID, RootNumber: row.Number, ParentID: row.ChannelID, At: c.nowMS(),
	}); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if _, err := tx.Commit(); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.notifySlices(ctx, protocol.SliceMaskCollab)
	return id, nil
}

// ArchiveSet archives or restores a channel.
func (c *Service) ArchiveSet(ctx context.Context, req protocol.OnSet) *protocol.ApiError {
	existing, _ := c.findChannel(ctx, req.Id)
	if existing == nil {
		return protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	if existing.IsDefault && req.On {
		return protocol.NewApiError(protocol.BizCodeChannelRefused, "cannot archive default channel")
	}
	var at *int64
	if req.On {
		now := c.nowMS()
		at = &now
	}
	tx, err := c.beginTx(ctx)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if err := c.chRepo.SetArchivedInTx(ctx, tx, req.Id, at); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	_, _ = tx.Commit()
	c.notifySlices(ctx, protocol.SliceMaskCollab)
	return nil
}

// NotifySet updates a channel's notification preference.
func (c *Service) NotifySet(ctx context.Context, req protocol.NotifyRequest) *protocol.ApiError {
	if existing, _ := c.findChannel(ctx, req.Id); existing == nil {
		return protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	tx, err := c.beginTx(ctx)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if err := c.chRepo.SetNotifyInTx(ctx, tx, req.Id, req.Notify); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	_, _ = tx.Commit()
	c.notifySlices(ctx, protocol.SliceMaskCollab)
	return nil
}

// MarkRead advances a channel's read cursor.
func (c *Service) MarkRead(ctx context.Context, req protocol.ChannelMarkReadInput) *protocol.ApiError {
	if _, apiErr := c.requireChannelAccess(ctx, req.Id); apiErr != nil {
		return apiErr
	}
	who := actor.From(ctx).ParticipantString()
	if req.From != nil {
		who = req.From.String()
	}
	if err := c.chRepo.SetReadCursor(ctx, who, req.Id, req.Number, c.nowMS()); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.notifySlices(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox)
	return nil
}

// MarkUnread rewinds a channel's read cursor before a message number.
func (c *Service) MarkUnread(ctx context.Context, req protocol.ChannelMarkUnreadInput) *protocol.ApiError {
	if _, apiErr := c.requireChannelAccess(ctx, req.Id); apiErr != nil {
		return apiErr
	}
	who := actor.From(ctx).ParticipantString()
	if req.From != nil {
		who = req.From.String()
	}
	before := max(req.Number-1, 0)
	tx, err := c.beginTx(ctx)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if err := c.chRepo.MarkUnreadInTx(ctx, tx, who, req.Id, before, c.nowMS()); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	_, _ = tx.Commit()
	c.notifySlices(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox)
	return nil
}

// UnreadList returns channels with unread messages.
func (c *Service) UnreadList(ctx context.Context) []protocol.ChannelUnread {
	channels := c.List(ctx)
	out := make([]protocol.ChannelUnread, 0)
	for _, ch := range channels {
		if ch.Unread != nil && *ch.Unread > 0 {
			out = append(out, protocol.ChannelUnread{
				Channel: ch.Id,
				Unread:  *ch.Unread,
			})
		}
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
	c.notifySlices(ctx, protocol.SliceMaskCollab)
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

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func newID(prefix string) string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	return prefix + "_" + hex.EncodeToString(buf[:])
}
