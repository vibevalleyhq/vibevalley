package domains

import (
	"context"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
)

// SetUserService wires UserService into ChannelService for handle resolution,
// private channel membership, and CollabSlice.Users directory projection.
func (c *ChannelService) SetUserService(u *UserService) {
	c.mu.Lock()
	c.users = u
	c.mu.Unlock()
}

func (c *ChannelService) userService() *UserService {
	c.mu.Lock()
	u := c.users
	c.mu.Unlock()
	return u
}

func (c *ChannelService) resolveParticipantInput(ctx context.Context, raw string) (participantID string, kind protocol.ActorKind, displayName string, apiErr *protocol.ApiError) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", "", protocol.NewApiError(protocol.BizCodeInvalidInput, "participant is required")
	}
	if strings.HasPrefix(s, "@") {
		if uSvc := c.userService(); uSvc != nil {
			if row, err := uSvc.ResolveHandle(ctx, s); err == nil && row != nil {
				return protocol.ParticipantUser(row.ID).String(), protocol.ActorKindUser, row.DisplayName, nil
			}
		}
		return "", "", "", protocol.NewApiError(protocol.BizCodeNotFound, fmt.Sprintf("user %q not found", s))
	}
	if pid, ok := protocol.ParseParticipantId(s); ok {
		switch pid.Kind {
		case protocol.ParticipantKindUser:
			name := pid.ID
			if uSvc := c.userService(); uSvc != nil {
				if row, err := uSvc.store.SQL.User.GetUser(ctx, pid.ID); err == nil && row != nil {
					name = row.DisplayName
				}
			}
			return pid.String(), protocol.ActorKindUser, name, nil
		case protocol.ParticipantKindAgent, protocol.ParticipantKindSession:
			return pid.String(), protocol.ActorKindAgent, pid.ID, nil
		}
	}
	// Bare string: check active user handle first, otherwise treat as agent ID.
	if uSvc := c.userService(); uSvc != nil {
		if row, err := uSvc.ResolveHandle(ctx, s); err == nil && row != nil {
			return protocol.ParticipantUser(row.ID).String(), protocol.ActorKindUser, row.DisplayName, nil
		}
	}
	return protocol.ParticipantAgent(s).String(), protocol.ActorKindAgent, s, nil
}

// CanAccessChannel reports whether actor is permitted to view/interact with ch.
func (c *ChannelService) CanAccessChannel(ctx context.Context, actor ActorContext, ch *store.ChannelRow) (bool, error) {
	if ch == nil {
		return false, nil
	}
	// Threads inherit visibility from their parent channel.
	if ch.Type == protocol.ChannelTypeThread && ch.ParentID != nil && *ch.ParentID != "" {
		parent, err := c.findChannel(ctx, *ch.ParentID)
		if err != nil || parent == nil {
			return false, err
		}
		return c.CanAccessChannel(ctx, actor, parent)
	}
	if ch.Type == protocol.ChannelTypeDirect {
		if !actor.IsTeam && actor.UserID == "self" && !strings.HasPrefix(ch.ID, "dm_u_") {
			return true, nil
		}
		return c.store.SQL.User.IsChannelMember(ctx, ch.ID, actor.ParticipantString())
	}
	vis, err := c.store.SQL.User.GetChannelVisibility(ctx, ch.ID)
	if err != nil {
		return false, err
	}
	if vis == protocol.ChannelVisibilityPrivate {
		return c.store.SQL.User.IsChannelMember(ctx, ch.ID, actor.ParticipantString())
	}
	return true, nil
}

func (c *ChannelService) requireChannelAccess(ctx context.Context, channelID string) (*store.ChannelRow, *protocol.ApiError) {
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
func (c *ChannelService) List(ctx context.Context) []protocol.Channel {
	return c.ListForActor(ctx, ActorFrom(ctx))
}

// ListForActor projects all channels visible to actor with actor's own read/unread cursors.
func (c *ChannelService) ListForActor(ctx context.Context, actor ActorContext) []protocol.Channel {
	participant := actor.ParticipantString()
	rows, err := c.store.SQL.Channel.AllChannelsWithReadCursor(ctx, participant)
	if err != nil {
		return []protocol.Channel{}
	}
	policies, _ := c.store.SQL.User.ChannelPolicies(ctx)
	memberOf, _ := c.store.SQL.User.ActiveChannelsForParticipant(ctx, participant)

	rowByID := make(map[string]store.ChannelRow, len(rows))
	for _, r := range rows {
		rowByID[r.ID] = r.ChannelRow
	}
	isVisible := func(ch store.ChannelRow) bool {
		if ch.Type == protocol.ChannelTypeThread && ch.ParentID != nil {
			if p, ok := rowByID[*ch.ParentID]; ok {
				ch = p
			}
		}
		if ch.Type == protocol.ChannelTypeDirect {
			if !actor.IsTeam && actor.UserID == "self" && !strings.HasPrefix(ch.ID, "dm_u_") {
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
		if pol, ok := policies[r.ID]; ok {
			v := pol.Visibility
			ch.Visibility = &v
		}
		if ch.Default {
			out = append([]protocol.Channel{ch}, out...)
		} else {
			out = append(out, ch)
		}
	}
	return out
}

// DirectCreate creates or returns a direct message channel with an agent or another team user.
func (c *ChannelService) DirectCreate(ctx context.Context, req protocol.ChannelDirectCreateInput) (string, *protocol.ApiError) {
	actor := ActorFrom(ctx)
	rawPeer := strings.TrimSpace(req.Agent)
	if req.Peer != nil && strings.TrimSpace(*req.Peer) != "" {
		rawPeer = strings.TrimSpace(*req.Peer)
	}
	if rawPeer == "" {
		return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "agent or peer is required")
	}

	// Solo fast path for legacy agent DMs ("dm_<agent>").
	isUserPeer := strings.HasPrefix(rawPeer, "@") || strings.HasPrefix(rawPeer, "user:")
	if !isUserPeer && !actor.IsTeam {
		id := "dm_" + rawPeer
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

	peerPID, peerKind, peerName, apiErr := c.resolveParticipantInput(ctx, rawPeer)
	if apiErr != nil {
		return "", apiErr
	}
	selfPID := actor.ParticipantString()
	var dmID string
	if peerKind == protocol.ActorKindUser {
		peerUID := strings.TrimPrefix(peerPID, "user:")
		a, b := actor.UserID, peerUID
		if a > b {
			a, b = b, a
		}
		dmID = "dm_u_" + a + "__u_" + b
	} else {
		agentID := strings.TrimPrefix(peerPID, "agent:")
		dmID = "dm_u_" + actor.UserID + "__a_" + agentID
	}

	now := c.store.NowMS()
	tx, err := c.store.SQL.BeginTx(ctx)
	if err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if existing, _ := c.findChannel(ctx, dmID); existing == nil {
		if err := c.store.SQL.Channel.CreateDirectInTx(ctx, tx, dmID, now); err != nil {
			return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	_ = c.store.SQL.Channel.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
		ChannelID: dmID, ID: selfPID, Kind: protocol.ActorKindUser, Name: actor.DisplayName, JoinedAt: now,
	})
	_ = c.store.SQL.Channel.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
		ChannelID: dmID, ID: peerPID, Kind: peerKind, Name: peerName, JoinedAt: now,
	})
	if _, err := tx.Commit(); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.PublishCollab(ctx)
	return dmID, nil
}

// MemberAdd adds a user or agent participant to a private channel.
func (c *ChannelService) MemberAdd(ctx context.Context, req protocol.ChannelMemberRequest) *protocol.ApiError {
	actor := ActorFrom(ctx)
	ch, apiErr := c.requireChannelAccess(ctx, req.Id)
	if apiErr != nil && !actor.Role.IsAdmin() {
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
	tx, err := c.store.SQL.BeginTx(ctx)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if err := c.store.SQL.Channel.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
		ChannelID: ch.ID, ID: pid, Kind: kind, Name: name, JoinedAt: c.store.NowMS(),
	}); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if _, err := tx.Commit(); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.PublishCollab(ctx)
	return nil
}

// MemberRemove removes a participant from a private channel.
func (c *ChannelService) MemberRemove(ctx context.Context, req protocol.ChannelMemberRequest) *protocol.ApiError {
	actor := ActorFrom(ctx)
	ch, apiErr := c.requireChannelAccess(ctx, req.Id)
	if apiErr != nil && !actor.Role.IsAdmin() {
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
	if _, err := c.store.SQL.User.RemoveChannelMember(ctx, ch.ID, pid, c.store.NowMS()); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.PublishCollab(ctx)
	return nil
}

// BuildCollabSliceForActor projects a CollabSlice tailored to actor's visible channels and unread cursors.
func (c *ChannelService) BuildCollabSliceForActor(ctx context.Context, actor ActorContext, seq int64) protocol.CollabSlice {
	channels := c.ListForActor(ctx, actor)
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
	uSvc := c.users
	c.mu.Unlock()
	var conns []protocol.ConnectorStatus
	if connFn != nil {
		conns = connFn(ctx)
	}
	var users []protocol.UserSummary
	if uSvc != nil && uSvc.IsTeamMode() {
		users = uSvc.ListActiveSummaries(ctx)
	}
	return protocol.CollabSlice{
		Seq:  seq,
		Chat: &protocol.Chat{Channels: channels},
		ChannelSummary: protocol.ChannelSummary{
			UnreadTotal: unreadTotal,
			UnreadUnder: unreadUnder,
		},
		Connectors: conns,
		Users:      users,
	}
}

// BuildInboxSliceForActor projects an InboxSlice tailored to actor.
func (c *ChannelService) BuildInboxSliceForActor(ctx context.Context, _ ActorContext, seq int64) protocol.InboxSlice {
	c.mu.Lock()
	callFn := c.callState
	c.mu.Unlock()
	call := protocol.CallStateIdle
	reason := ""
	if callFn != nil {
		call, reason = callFn()
	}
	return protocol.InboxSlice{
		Seq:        seq,
		Items:      []protocol.InboxItem{},
		Call:       call,
		CallReason: reason,
	}
}

// PublishCollab publishes CollabSlice to StateFeed (solo owner view for zero-copy desktop reads + team wake signal).
func (c *ChannelService) PublishCollab(ctx context.Context) {
	slice := c.BuildCollabSliceForActor(ctx, SoloOwnerActor(), c.store.NextSliceSeq())
	c.store.Feed.PublishCollab(slice)
}

// PublishInbox publishes InboxSlice (including call state) to StateFeed.
func (c *ChannelService) PublishInbox(ctx context.Context) {
	slice := c.BuildInboxSliceForActor(ctx, SoloOwnerActor(), c.store.NextSliceSeq())
	c.store.Feed.PublishInbox(slice)
}
