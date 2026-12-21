package server

import (
	"context"
	"encoding/json"
	"slices"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
)

// ReactionSet toggles a reaction emoji on a message.
func (c *channelService) ReactionSet(ctx context.Context, req protocol.ReactionSet) (protocol.ChatMessage, *protocol.ApiError) {
	row, err := c.chRepo.MessageByID(ctx, req.Id)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	if _, apiErr := c.requireChannelAccess(ctx, row.ChannelID); apiErr != nil {
		return protocol.ChatMessage{}, apiErr
	}
	msg := msgRowToChatMessage(*row)
	who := ActorFrom(ctx).ParticipantString()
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
	c.notifySlices(ctx, protocol.SliceMaskCollab)
	return msg, nil
}

// PinSet pins or unpins a message.
func (c *channelService) PinSet(ctx context.Context, req protocol.ChannelPinSetInput) (protocol.ChatMessage, *protocol.ApiError) {
	row, err := c.chRepo.MessageByID(ctx, req.Id)
	if err != nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.ChatMessage{}, protocol.NewApiError(protocol.BizCodeNotFound, "message not found")
	}
	if _, apiErr := c.requireChannelAccess(ctx, row.ChannelID); apiErr != nil {
		return protocol.ChatMessage{}, apiErr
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
	c.notifySlices(ctx, protocol.SliceMaskCollab)
	return msgRowToChatMessage(*updated), nil
}

// PinList lists pinned messages in a channel.
func (c *channelService) PinList(ctx context.Context, channelID string) ([]protocol.ChatMessage, *protocol.ApiError) {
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
func (c *channelService) ThreadCreate(ctx context.Context, req protocol.ChannelThreadCreateInput) (string, *protocol.ApiError) {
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
func (c *channelService) ArchiveSet(ctx context.Context, req protocol.OnSet) *protocol.ApiError {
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
	c.notifySlices(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox)
	return nil
}

// NotifySet updates a channel's notification preference.
func (c *channelService) NotifySet(ctx context.Context, req protocol.NotifyRequest) *protocol.ApiError {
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
func (c *channelService) MarkRead(ctx context.Context, req protocol.ChannelMarkReadInput) *protocol.ApiError {
	if _, apiErr := c.requireChannelAccess(ctx, req.Id); apiErr != nil {
		return apiErr
	}
	who := ActorFrom(ctx).ParticipantString()
	if req.From != nil {
		who = req.From.String()
	}
	if err := c.chRepo.SetReadCursor(ctx, who, req.Id, req.Number, c.nowMS()); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.bumpDomain.Bump(protocol.StampChannels)
	c.notifySlices(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox)
	return nil
}

// MarkUnread rewinds a channel's read cursor before a message number.
func (c *channelService) MarkUnread(ctx context.Context, req protocol.ChannelMarkUnreadInput) *protocol.ApiError {
	if _, apiErr := c.requireChannelAccess(ctx, req.Id); apiErr != nil {
		return apiErr
	}
	who := ActorFrom(ctx).ParticipantString()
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
	c.bumpDomain.Bump(protocol.StampChannels)
	c.notifySlices(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox)
	return nil
}

// UnreadList returns channels with unread messages.
func (c *channelService) UnreadList(ctx context.Context) []protocol.ChannelUnread {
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
