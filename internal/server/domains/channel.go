package domains

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/storesql"
)

const localUserParticipant = "user:self"

// ChannelService owns collaboration channels, threads, messages, reactions, pins,
// unread tracking, and CollabSlice / InboxSlice projections backed by storesql.ChannelService.
type ChannelService struct {
	mu           sync.Mutex
	store        *Store
	connectors   func(ctx context.Context) []protocol.ConnectorStatus
	callState    func() (protocol.CallState, string)
	onNewMessage func(ctx context.Context, msg protocol.ChatMessage)
}

// OpenChannel ensures the default "general" channel exists in storesql.ChannelService and publishes Collab & Inbox slices.
func OpenChannel(ctx context.Context, store *Store) *ChannelService {
	svc := &ChannelService{store: store}
	_ = store.SQL.Channel.AddParticipant(ctx, localUserParticipant, protocol.ActorKindUser, "You", store.NowMS())
	defID, _ := store.SQL.Channel.DefaultID(ctx)
	if defID == nil {
		_ = store.SQL.Channel.CreateChannel(ctx, storesql.NewChannel{
			ID:        "general",
			IsDefault: true,
			Name:      "general",
			At:        store.NowMS(),
		})
	}
	svc.PublishCollab(ctx)
	svc.PublishInbox(ctx)
	return svc
}

// SetProviders wires connector statuses and voice call state into CollabSlice & InboxSlice.
func (c *ChannelService) SetProviders(connectors func(ctx context.Context) []protocol.ConnectorStatus, callState func() (protocol.CallState, string)) {
	c.mu.Lock()
	c.connectors = connectors
	c.callState = callState
	c.mu.Unlock()
}

// SetOnNewMessage registers an orchestration hook fired after a message is persisted.
func (c *ChannelService) SetOnNewMessage(fn func(ctx context.Context, msg protocol.ChatMessage)) {
	c.mu.Lock()
	c.onNewMessage = fn
	c.mu.Unlock()
}

func (c *ChannelService) rowToChannel(ctx context.Context, r storesql.ChannelRow) protocol.Channel {
	read, _ := c.store.SQL.Channel.ReadCursor(ctx, localUserParticipant, r.ID)
	return rowToChannelWithRead(r, read)
}

func rowToChannelWithRead(r storesql.ChannelRow, read *int64) protocol.Channel {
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

func msgRowToChatMessage(r storesql.MsgRow) protocol.ChatMessage {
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

func (c *ChannelService) findChannel(ctx context.Context, id string) (*storesql.ChannelRow, error) {
	return c.store.SQL.Channel.GetChannel(ctx, id)
}

// ChannelTitle resolves a channel id to its display title via a single PK lookup.
func (c *ChannelService) ChannelTitle(ctx context.Context, id string) string {
	row, err := c.store.SQL.Channel.GetChannel(ctx, id)
	if err == nil && row != nil && row.Name != nil && *row.Name != "" {
		return *row.Name
	}
	return id
}

// DefaultChannelID returns the canonical default channel id ("general" fallback).
func (c *ChannelService) DefaultChannelID(ctx context.Context) string {
	if id, err := c.store.SQL.Channel.DefaultID(ctx); err == nil && id != nil && *id != "" {
		return *id
	}
	return "general"
}

// List returns all channels with the default channel first in a single SQL query.
func (c *ChannelService) List(ctx context.Context) []protocol.Channel {
	rows, err := c.store.SQL.Channel.AllChannelsWithReadCursor(ctx, localUserParticipant)
	if err != nil {
		return []protocol.Channel{}
	}
	out := make([]protocol.Channel, 0, len(rows))
	for _, r := range rows {
		ch := rowToChannelWithRead(r.ChannelRow, r.ReadNumber)
		if ch.Default {
			out = append([]protocol.Channel{ch}, out...)
		} else {
			out = append(out, ch)
		}
	}
	return out
}

// Create makes a new collaboration channel in storesql.ChannelService and returns its id.
func (c *ChannelService) Create(ctx context.Context, req protocol.ChannelRequest) (string, *protocol.ApiError) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "channel name is required")
	}
	id := NewID("ch")
	if err := c.store.SQL.Channel.CreateChannel(ctx, storesql.NewChannel{
		ID:          id,
		IsDefault:   false,
		Name:        name,
		Description: req.Description,
		Repo:        req.Repo,
		At:          c.store.NowMS(),
	}); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.PublishCollab(ctx)
	return id, nil
}

// Update modifies channel metadata in storesql.ChannelService.
func (c *ChannelService) Update(ctx context.Context, req protocol.ChannelUpdateInput) *protocol.ApiError {
	existing, err := c.findChannel(ctx, req.Id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if existing == nil {
		return protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	tx, err := c.store.SQL.BeginTx(ctx)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		n := strings.TrimSpace(*req.Name)
		if err := c.store.SQL.Channel.RenameChannelInTx(ctx, tx, req.Id, &n); err != nil {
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
		if err := c.store.SQL.Channel.UpdateChannelInTx(ctx, tx, req.Id, desc, repo); err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	if req.Category != nil {
		if err := c.store.SQL.Channel.SetCategoryInTx(ctx, tx, req.Id, req.Category); err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	if _, err := tx.Commit(); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.PublishCollab(ctx)
	return nil
}

// Send appends a new message into a channel via storesql.ChannelService.
func (c *ChannelService) Send(ctx context.Context, req protocol.SayRequest) (protocol.ChatMessage, *protocol.ApiError) {
	existing, err := c.findChannel(ctx, req.Id)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if existing == nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "message text is required")
	}
	now := c.store.NowMS()
	sender := localUserParticipant
	senderKind := protocol.ActorKindUser
	senderName := "You"
	if req.From != nil {
		sender = req.From.String()
		if req.From.IsAgent() {
			senderKind = protocol.ActorKindAgent
		}
	}
	if req.FromName != nil && strings.TrimSpace(*req.FromName) != "" {
		senderName = strings.TrimSpace(*req.FromName)
	}
	msgID := NewID("msg")
	tx, err := c.store.SQL.BeginTx(ctx)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	var sendKeyPtr *string
	if req.SendKey != nil {
		if sk := strings.TrimSpace(*req.SendKey); sk != "" {
			sendKeyPtr = &sk
			if existingMsg, err := c.store.SQL.Channel.MessageBySendKeyInTx(ctx, tx, sender, sk); err == nil && existingMsg != nil {
				return msgRowToChatMessage(*existingMsg), nil
			}
		}
	}
	_ = c.store.SQL.Channel.UpsertParticipantInTx(ctx, tx, storesql.ParticipantRow{
		ID: sender, Kind: senderKind, Name: senderName, JoinedAt: now,
	})
	rev, err := c.store.SQL.Channel.BumpRevisionInTx(ctx, tx, req.Id)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	num, err := c.store.SQL.Channel.InsertMessageInTx(ctx, tx, storesql.NewMessage{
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
	if err := c.store.SQL.Channel.TouchChannelInTx(ctx, tx, req.Id, num); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if sender == localUserParticipant {
		_ = c.store.SQL.Channel.SetReadCursorInTx(ctx, tx, localUserParticipant, req.Id, num, now)
	}
	if _, err := tx.Commit(); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	row, _ := c.store.SQL.Channel.MessageByID(ctx, msgID)
	var msg protocol.ChatMessage
	if row != nil {
		msg = msgRowToChatMessage(*row)
	}
	c.PublishCollab(ctx)
	c.PublishInbox(ctx)
	c.mu.Lock()
	cb := c.onNewMessage
	c.mu.Unlock()
	if cb != nil {
		cb(ctx, msg)
	}
	return msg, nil
}

// MessageList lists messages in a channel, oldest first.
func (c *ChannelService) MessageList(ctx context.Context, req protocol.ChannelMessageListInput) ([]protocol.ChatMessage, *protocol.ApiError) {
	existing, err := c.findChannel(ctx, req.Id)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if existing == nil {
		return nil, protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	limit := 200
	if req.Limit != nil && *req.Limit > 0 {
		limit = int(*req.Limit)
	}
	var rows []storesql.MsgRow
	if req.Before != nil {
		rows, err = c.store.SQL.Channel.MessagesBefore(ctx, req.Id, *req.Before, limit)
	} else {
		rows, err = c.store.SQL.Channel.MessagesAfter(ctx, req.Id, 0, limit)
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

// MessageUpdate edits a message's text in storesql.ChannelService.
func (c *ChannelService) MessageUpdate(ctx context.Context, req protocol.MessageEdit) (protocol.ChatMessage, *protocol.ApiError) {
	row, err := c.store.SQL.Channel.MessageByID(ctx, req.Id)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	tx, err := c.store.SQL.BeginTx(ctx)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	rev, _ := c.store.SQL.Channel.BumpRevisionInTx(ctx, tx, row.ChannelID)
	if err := c.store.SQL.Channel.EditMessageInTx(ctx, tx, req.Id, req.Text, c.store.NowMS(), rev); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if _, err := tx.Commit(); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	updated, _ := c.store.SQL.Channel.MessageByID(ctx, req.Id)
	if updated == nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	return msgRowToChatMessage(*updated), nil
}

// MessageDelete soft-deletes a message preserving its sequence number.
func (c *ChannelService) MessageDelete(ctx context.Context, id string) *protocol.ApiError {
	row, err := c.store.SQL.Channel.MessageByID(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	tx, err := c.store.SQL.BeginTx(ctx)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	rev, _ := c.store.SQL.Channel.BumpRevisionInTx(ctx, tx, row.ChannelID)
	if err := c.store.SQL.Channel.DeleteMessageInTx(ctx, tx, id, c.store.NowMS(), rev); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	_, err = tx.Commit()
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// MessagePreviewDelete returns a dry-run preview for deleting a message.
func (c *ChannelService) MessagePreviewDelete(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	row, err := c.store.SQL.Channel.MessageByID(ctx, id)
	if err != nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	return protocol.Preview{Does: []string{fmt.Sprintf("Clear message #%d in %s", row.Number, row.ChannelID)}}, nil
}

// MessageSearch searches messages via storesql.ChannelService (FTS5/SQL).
func (c *ChannelService) MessageSearch(ctx context.Context, req protocol.MessageSearch) []protocol.MessageHit {
	q := strings.TrimSpace(req.Text)
	if q == "" {
		return []protocol.MessageHit{}
	}
	rows, err := c.store.SQL.Channel.SearchMessages(ctx, storesql.SearchParams{
		Text:    q,
		Channel: derefStr(req.Channel),
		Before:  math.MaxInt64,
		N:       50,
	})
	if err != nil {
		return []protocol.MessageHit{}
	}
	out := make([]protocol.MessageHit, 0, len(rows))
	for _, pr := range rows {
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
func (c *ChannelService) ReactionSet(ctx context.Context, req protocol.ReactionSet) (protocol.ChatMessage, *protocol.ApiError) {
	row, err := c.store.SQL.Channel.MessageByID(ctx, req.Id)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	msg := msgRowToChatMessage(*row)
	who := localUserParticipant
	if req.From != nil {
		who = req.From.String()
	}
	found := false
	nextReactions := make([]protocol.Reaction, 0, len(msg.Reactions))
	for _, r := range msg.Reactions {
		if r.Emoji == req.Emoji {
			found = true
			if req.On {
				if !containsString(r.By, who) {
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
	tx, err := c.store.SQL.BeginTx(ctx)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	rev, _ := c.store.SQL.Channel.BumpRevisionInTx(ctx, tx, row.ChannelID)
	if err := c.store.SQL.Channel.SetReactionsInTx(ctx, tx, req.Id, &s, rev); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if _, err := tx.Commit(); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return msg, nil
}

// PinSet pins or unpins a message.
func (c *ChannelService) PinSet(ctx context.Context, req protocol.ChannelPinSetInput) (protocol.ChatMessage, *protocol.ApiError) {
	row, err := c.store.SQL.Channel.MessageByID(ctx, req.Id)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	var pinAt *int64
	if req.On {
		now := c.store.NowMS()
		pinAt = &now
	}
	tx, err := c.store.SQL.BeginTx(ctx)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	rev, _ := c.store.SQL.Channel.BumpRevisionInTx(ctx, tx, row.ChannelID)
	if err := c.store.SQL.Channel.SetPinnedInTx(ctx, tx, req.Id, pinAt, rev); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if _, err := tx.Commit(); err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	updated, _ := c.store.SQL.Channel.MessageByID(ctx, req.Id)
	if updated == nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	return msgRowToChatMessage(*updated), nil
}

// PinList lists pinned messages in a channel.
func (c *ChannelService) PinList(ctx context.Context, channelID string) ([]protocol.ChatMessage, *protocol.ApiError) {
	rows, err := c.store.SQL.Channel.PinnedIn(ctx, channelID)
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
func (c *ChannelService) ThreadCreate(ctx context.Context, req protocol.ChannelThreadCreateInput) (string, *protocol.ApiError) {
	row, err := c.store.SQL.Channel.MessageByID(ctx, req.Id)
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
	tx, err := c.store.SQL.BeginTx(ctx)
	if err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if err := c.store.SQL.Channel.CreateThreadInTx(ctx, tx, storesql.NewThread{
		ID: id, RootID: row.ID, RootNumber: row.Number, ParentID: row.ChannelID, At: c.store.NowMS(),
	}); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if _, err := tx.Commit(); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.PublishCollab(ctx)
	return id, nil
}

// DirectCreate creates or returns a direct message channel with a participant.
func (c *ChannelService) DirectCreate(ctx context.Context, req protocol.ChannelDirectCreateInput) (string, *protocol.ApiError) {
	peer := strings.TrimSpace(req.Agent)
	if peer == "" {
		return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "agent id required")
	}
	id := "dm_" + peer
	if existing, _ := c.findChannel(ctx, id); existing != nil {
		return id, nil
	}
	tx, err := c.store.SQL.BeginTx(ctx)
	if err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if err := c.store.SQL.Channel.CreateDirectInTx(ctx, tx, id, c.store.NowMS()); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if _, err := tx.Commit(); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.PublishCollab(ctx)
	return id, nil
}

// ArchiveSet archives or restores a channel.
func (c *ChannelService) ArchiveSet(ctx context.Context, req protocol.OnSet) *protocol.ApiError {
	existing, _ := c.findChannel(ctx, req.Id)
	if existing == nil {
		return protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	if existing.IsDefault && req.On {
		return protocol.NewApiError(protocol.BizCodeChannelRefused, "cannot archive default channel")
	}
	var at *int64
	if req.On {
		now := c.store.NowMS()
		at = &now
	}
	tx, err := c.store.SQL.BeginTx(ctx)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if err := c.store.SQL.Channel.SetArchivedInTx(ctx, tx, req.Id, at); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	_, _ = tx.Commit()
	c.PublishCollab(ctx)
	return nil
}

// NotifySet updates a channel's notification preference.
func (c *ChannelService) NotifySet(ctx context.Context, req protocol.NotifyRequest) *protocol.ApiError {
	if existing, _ := c.findChannel(ctx, req.Id); existing == nil {
		return protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	tx, err := c.store.SQL.BeginTx(ctx)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if err := c.store.SQL.Channel.SetNotifyInTx(ctx, tx, req.Id, req.Notify); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	_, _ = tx.Commit()
	c.PublishCollab(ctx)
	return nil
}

// MarkRead advances a channel's read cursor.
func (c *ChannelService) MarkRead(ctx context.Context, req protocol.ChannelMarkReadInput) *protocol.ApiError {
	if existing, _ := c.findChannel(ctx, req.Id); existing == nil {
		return protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	who := localUserParticipant
	if req.From != nil {
		who = req.From.String()
	}
	if err := c.store.SQL.Channel.SetReadCursor(ctx, who, req.Id, req.Number, c.store.NowMS()); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.PublishCollab(ctx)
	c.PublishInbox(ctx)
	return nil
}

// MarkUnread rewinds a channel's read cursor before a message number.
func (c *ChannelService) MarkUnread(ctx context.Context, req protocol.ChannelMarkUnreadInput) *protocol.ApiError {
	if existing, _ := c.findChannel(ctx, req.Id); existing == nil {
		return protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	who := localUserParticipant
	if req.From != nil {
		who = req.From.String()
	}
	before := max(req.Number-1, 0)
	tx, err := c.store.SQL.BeginTx(ctx)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if err := c.store.SQL.Channel.MarkUnreadInTx(ctx, tx, who, req.Id, before, c.store.NowMS()); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	_, _ = tx.Commit()
	c.PublishCollab(ctx)
	c.PublishInbox(ctx)
	return nil
}

// UnreadList returns channels with unread messages.
func (c *ChannelService) UnreadList(ctx context.Context) []protocol.ChannelUnread {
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
func (c *ChannelService) Delete(ctx context.Context, id string) *protocol.ApiError {
	existing, _ := c.findChannel(ctx, id)
	if existing == nil {
		return protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	if existing.IsDefault {
		return protocol.NewApiError(protocol.BizCodeChannelRefused, "cannot delete default channel")
	}
	tx, err := c.store.SQL.BeginTx(ctx)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if err := c.store.SQL.Channel.DeleteChannelInTx(ctx, tx, id); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	_, _ = tx.Commit()
	c.PublishCollab(ctx)
	return nil
}

// PreviewDelete previews channel deletion.
func (c *ChannelService) PreviewDelete(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	existing, _ := c.findChannel(ctx, id)
	if existing == nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	if existing.IsDefault {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeChannelRefused, "cannot delete default channel")
	}
	return protocol.Preview{Does: []string{fmt.Sprintf("Delete channel %q", id)}}, nil
}

// PublishCollab publishes CollabSlice to StateFeed.
func (c *ChannelService) PublishCollab(ctx context.Context) {
	channels := c.List(ctx)
	var unreadTotal int64
	unreadUnder := map[string]int64{}
	for _, ch := range channels {
		if ch.Unread != nil && *ch.Unread > 0 {
			unreadTotal += *ch.Unread
			unreadUnder[ch.Id] = *ch.Unread
		}
	}
	c.mu.Lock()
	connFn := c.connectors
	c.mu.Unlock()
	var conns []protocol.ConnectorStatus
	if connFn != nil {
		conns = connFn(ctx)
	}
	c.store.Feed.PublishCollab(protocol.CollabSlice{
		Seq:  c.store.NextSliceSeq(),
		Chat: &protocol.Chat{Channels: channels},
		ChannelSummary: protocol.ChannelSummary{
			UnreadTotal: unreadTotal,
			UnreadUnder: unreadUnder,
		},
		Connectors: conns,
	})
}

// PublishInbox publishes InboxSlice (including call state) to StateFeed.
func (c *ChannelService) PublishInbox(ctx context.Context) {
	c.mu.Lock()
	callFn := c.callState
	c.mu.Unlock()
	call := protocol.CallStateIdle
	reason := ""
	if callFn != nil {
		call, reason = callFn()
	}
	c.store.Feed.PublishInbox(protocol.InboxSlice{
		Seq:        c.store.NextSliceSeq(),
		Items:      []protocol.InboxItem{},
		Call:       call,
		CallReason: reason,
	})
}
