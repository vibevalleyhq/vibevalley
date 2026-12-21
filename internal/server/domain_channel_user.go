package server

import (
	"context"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
)

func (c *channelService) resolveParticipantInput(ctx context.Context, raw string) (participantID string, kind protocol.ActorKind, displayName string, apiErr *protocol.ApiError) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", "", protocol.NewApiError(protocol.BizCodeInvalidInput, "participant is required")
	}
	if strings.HasPrefix(s, "@") {
		if c.resolveHandle != nil {
			if row, err := c.resolveHandle(ctx, s); err == nil && row != nil {
				return protocol.ParticipantUser(row.ID).String(), protocol.ActorKindUser, row.DisplayName, nil
			}
		}
		return "", "", "", protocol.NewApiError(protocol.BizCodeNotFound, fmt.Sprintf("user %q not found", s))
	}
	if pid, ok := protocol.ParseParticipantId(s); ok {
		switch pid.Kind {
		case protocol.ParticipantKindUser:
			name := pid.ID
			if row, err := c.userRepo.GetUser(ctx, pid.ID); err == nil && row != nil {
				name = row.DisplayName
			}
			return pid.String(), protocol.ActorKindUser, name, nil
		case protocol.ParticipantKindAgent, protocol.ParticipantKindSession:
			return pid.String(), protocol.ActorKindAgent, pid.ID, nil
		}
	}
	// Bare string: check active user handle first, otherwise treat as agent ID.
	if c.resolveHandle != nil {
		if row, err := c.resolveHandle(ctx, s); err == nil && row != nil {
			return protocol.ParticipantUser(row.ID).String(), protocol.ActorKindUser, row.DisplayName, nil
		}
	}
	return protocol.ParticipantAgent(s).String(), protocol.ActorKindAgent, s, nil
}

// CanAccessChannel reports whether caller is permitted to view/interact with ch.
func (c *channelService) CanAccessChannel(ctx context.Context, caller ActorContext, ch *store.ChannelRow) (bool, error) {
	if ch == nil {
		return false, nil
	}
	// Threads inherit visibility from their parent channel.
	if ch.Type == protocol.ChannelTypeThread && ch.ParentID != nil && *ch.ParentID != "" {
		parent, err := c.findChannel(ctx, *ch.ParentID)
		if err != nil || parent == nil {
			return false, err
		}
		return c.CanAccessChannel(ctx, caller, parent)
	}
	if ch.Type == protocol.ChannelTypeDirect {
		if !caller.IsTeam && caller.UserID == "self" && !strings.HasPrefix(ch.ID, "dm_u_") {
			return true, nil
		}
		return c.userRepo.IsChannelMember(ctx, ch.ID, caller.ParticipantString())
	}
	vis, err := c.userRepo.GetChannelVisibility(ctx, ch.ID)
	if err != nil {
		return false, err
	}
	if vis == protocol.ChannelVisibilityPrivate {
		return c.userRepo.IsChannelMember(ctx, ch.ID, caller.ParticipantString())
	}
	return true, nil
}

func (c *channelService) requireChannelAccess(ctx context.Context, channelID string) (*store.ChannelRow, *protocol.ApiError) {
	ch, err := c.findChannel(ctx, channelID)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if ch == nil {
		return nil, protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	ok, err := c.CanAccessChannel(ctx, ActorFrom(ctx), ch)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !ok {
		return nil, protocol.NewApiError(protocol.BizCodeForbidden, "channel access denied")
	}
	return ch, nil
}

// List returns channels visible to the calling actor with their own read/unread cursors.
func (c *channelService) List(ctx context.Context) []protocol.Channel {
	return c.ListForActor(ctx, ActorFrom(ctx))
}

// ListForActor projects all channels visible to caller with caller's own read/unread cursors.
func (c *channelService) ListForActor(ctx context.Context, caller ActorContext) []protocol.Channel {
	participant := caller.ParticipantString()
	rows, err := c.chRepo.AllChannelsWithReadCursor(ctx, participant)
	if err != nil {
		return []protocol.Channel{}
	}
	policies, err := c.userRepo.ChannelPolicies(ctx)
	if err != nil {
		return []protocol.Channel{}
	}
	memberOf, err := c.userRepo.ActiveChannelsForParticipant(ctx, participant)
	if err != nil {
		return []protocol.Channel{}
	}

	rowByID := make(map[string]store.ChannelRow, len(rows))
	for _, r := range rows {
		rowByID[r.ID] = r.ChannelRow
	}
	isVisible := func(ch store.ChannelRow) bool {
		for depth := 0; ch.Type == protocol.ChannelTypeThread; depth++ {
			if ch.ParentID == nil || depth >= len(rows) {
				return false
			}
			parent, ok := rowByID[*ch.ParentID]
			if !ok {
				return false
			}
			ch = parent
		}
		if ch.Type == protocol.ChannelTypeDirect {
			if !caller.IsTeam && caller.UserID == "self" && !strings.HasPrefix(ch.ID, "dm_u_") {
				return true
			}
			_, ok := memberOf[ch.ID]
			return ok
		}
		if pol, ok := policies[ch.ID]; ok && pol.Visibility == protocol.ChannelVisibilityPrivate {
			_, isMem := memberOf[ch.ID]
			return isMem
		}
		return true
	}

	out := make([]protocol.Channel, 0, len(rows))
	for _, r := range rows {
		if !isVisible(r.ChannelRow) {
			continue
		}
		ch := rowToChannelWithRead(r.ChannelRow, r.ReadNumber)
		c.applyChannelMachine(ctx, &ch)
		ch.Last = r.Last
		if pol, ok := policies[r.ID]; ok {
			v := pol.Visibility
			ch.Visibility = &v
		}
		out = append(out, ch)
	}
	core.SortChannelsForSidebar(out)
	return out
}

// ChatForActor applies the same access policy to mentions and the channel list.
// A stored mention can outlive private channel membership.
func (c *channelService) ChatForActor(ctx context.Context, caller ActorContext) *protocol.Chat {
	if c == nil {
		return &protocol.Chat{}
	}
	// Check access after reading the messages, so membership revoked
	// between the two reads cannot expose newly posted private content.
	rows, err := c.chRepo.UserMentions(ctx, caller.ParticipantString())
	chat := &protocol.Chat{Channels: c.ListForActor(ctx, caller)}
	if err != nil || len(rows) == 0 {
		return chat
	}
	visible := make(map[string]bool, len(chat.Channels))
	for _, ch := range chat.Channels {
		visible[ch.Id] = ch.Archived == nil
	}
	for _, placed := range rows {
		if !visible[placed.Row.ChannelID] || !visible[placed.TopID] {
			continue
		}
		msg := msgRowToChatMessage(placed.Row)
		chat.UserMentions = append(chat.UserMentions, protocol.UserMention{
			Message: msg,
			Channel: msg.Channel,
			Address: fmt.Sprintf("#%s/%d", msg.Channel, msg.Number),
		})
	}
	return chat
}

// DirectCreate creates or returns a direct message channel with an agent or another team user.
func (c *channelService) DirectCreate(ctx context.Context, req protocol.ChannelDirectCreateInput) (string, *protocol.ApiError) {
	caller := ActorFrom(ctx)
	rawPeer := strings.TrimSpace(req.Agent)
	if req.Peer != nil && strings.TrimSpace(*req.Peer) != "" {
		rawPeer = strings.TrimSpace(*req.Peer)
	}
	if rawPeer == "" {
		return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "agent or peer is required")
	}

	// Solo fast path for legacy agent DMs ("dm_<agent>").
	isUserPeer := strings.HasPrefix(rawPeer, "@") || strings.HasPrefix(rawPeer, "user:")
	if !isUserPeer && !caller.IsTeam {
		id := "dm_" + rawPeer
		if existing, _ := c.findChannel(ctx, id); existing != nil {
			return id, nil
		}
		tx, err := c.beginTx(ctx)
		if err != nil {
			return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		defer func() { _ = tx.Rollback() }()
		now := c.nowMS()
		if err := c.chRepo.CreateDirectInTx(ctx, tx, id, now); err != nil {
			return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		agentCopy := strings.TrimPrefix(rawPeer, "agent:")
		_ = c.chRepo.UpdateChannelInTx(ctx, tx, id, nil, nil, &agentCopy, now)
		if _, err := tx.Commit(); err != nil {
			return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		c.notifySlices(ctx, protocol.SliceMaskCollab)
		return id, nil
	}

	peerPID, peerKind, peerName, apiErr := c.resolveParticipantInput(ctx, rawPeer)
	if apiErr != nil {
		return "", apiErr
	}
	selfPID := caller.ParticipantString()
	var dmID string
	if peerKind == protocol.ActorKindUser {
		peerUID := strings.TrimPrefix(peerPID, "user:")
		a, b := caller.UserID, peerUID
		if a > b {
			a, b = b, a
		}
		dmID = "dm_u_" + a + "__u_" + b
	} else {
		agentID := strings.TrimPrefix(peerPID, "agent:")
		dmID = "dm_u_" + caller.UserID + "__a_" + agentID
	}

	now := c.nowMS()
	tx, err := c.beginTx(ctx)
	if err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	created := false
	if existing, _ := c.findChannel(ctx, dmID); existing == nil {
		if err := c.chRepo.CreateDirectInTx(ctx, tx, dmID, now); err != nil {
			return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		created = true
		if peerKind == protocol.ActorKindAgent {
			agentCopy := strings.TrimPrefix(peerPID, "agent:")
			_ = c.chRepo.UpdateChannelInTx(ctx, tx, dmID, nil, nil, &agentCopy, now)
		}
	}
	_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
		ChannelID: dmID, ID: selfPID, Kind: protocol.ActorKindUser, Name: caller.DisplayName, JoinedAt: now,
	})
	_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
		ChannelID: dmID, ID: peerPID, Kind: peerKind, Name: peerName, JoinedAt: now,
	})
	if _, err := tx.Commit(); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !created {
		c.bumpDomain.Bump(protocol.StampChannels)
	}
	c.notifySlices(ctx, protocol.SliceMaskCollab)
	return dmID, nil
}

// MemberAdd adds a user or agent participant to a private channel.
func (c *channelService) MemberAdd(ctx context.Context, req protocol.ChannelMemberRequest) *protocol.ApiError {
	caller := ActorFrom(ctx)
	ch, apiErr := c.requireChannelAccess(ctx, req.Id)
	if apiErr != nil && !caller.Role.IsAdmin() {
		return apiErr
	}
	if ch == nil {
		found, err := c.findChannel(ctx, req.Id)
		if err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		if found == nil {
			return protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
		}
		ch = found
	}
	if ch.Type != protocol.ChannelTypeChannel {
		return protocol.NewApiError(protocol.BizCodeChannelRefused, "members can only be managed on channels")
	}
	pid, kind, name, apiErr := c.resolveParticipantInput(ctx, req.Participant)
	if apiErr != nil {
		return apiErr
	}
	tx, err := c.beginTx(ctx)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if err := c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
		ChannelID: ch.ID, ID: pid, Kind: kind, Name: name, JoinedAt: c.nowMS(),
	}); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if _, err := tx.Commit(); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.bumpDomain.Bump(protocol.StampChannels)
	c.notifySlices(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox)
	return nil
}

// MemberRemove removes a participant from a private channel.
func (c *channelService) MemberRemove(ctx context.Context, req protocol.ChannelMemberRequest) *protocol.ApiError {
	caller := ActorFrom(ctx)
	ch, apiErr := c.requireChannelAccess(ctx, req.Id)
	if apiErr != nil && !caller.Role.IsAdmin() {
		return apiErr
	}
	if ch == nil {
		found, err := c.findChannel(ctx, req.Id)
		if err != nil || found == nil {
			return protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
		}
		ch = found
	}
	pid, _, _, apiErr := c.resolveParticipantInput(ctx, req.Participant)
	if apiErr != nil {
		return apiErr
	}
	if _, err := c.userRepo.RemoveChannelMember(ctx, ch.ID, pid, c.nowMS()); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.bumpDomain.Bump(protocol.StampChannels)
	c.notifySlices(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox)
	return nil
}
