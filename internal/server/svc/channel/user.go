package channel

import (
	"context"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/store"
)

func (c *Service) resolveParticipantInput(ctx context.Context, raw string) (participantID string, kind protocol.ActorKind, displayName string, apiErr *protocol.ApiError) {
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
func (c *Service) CanAccessChannel(ctx context.Context, caller actor.Context, ch *store.ChannelRow) (bool, error) {
	if ch == nil {
		return false, nil
	}
	// Threads inherit visibility from their parent channel.
	if ch.Type == protocol.ChannelTypeThread && ch.ParentID != nil && *ch.ParentID != "" {
		parent, err := c.chRepo.GetChannel(ctx, *ch.ParentID)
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

func (c *Service) requireChannelAccess(ctx context.Context, channelID string) (*store.ChannelRow, *protocol.ApiError) {
	ch, err := c.chRepo.GetChannel(ctx, channelID)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if ch == nil {
		return nil, protocol.NewApiError(protocol.BizCodeChannelNotFound, "channel not found")
	}
	ok, err := c.CanAccessChannel(ctx, actor.From(ctx), ch)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !ok {
		return nil, protocol.NewApiError(protocol.BizCodeForbidden, "channel access denied")
	}
	return ch, nil
}

// List returns channels visible to the calling actor with their own read/unread cursors.
func (c *Service) List(ctx context.Context) []protocol.Channel {
	return c.ListForActor(ctx, actor.From(ctx))
}

// ListForActor projects all channels visible to caller with caller's own read/unread cursors.
func (c *Service) ListForActor(ctx context.Context, caller actor.Context) []protocol.Channel {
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
	c.populateChannelParticipants(ctx, participant, out)
	core.SortChannelsForSidebar(out)
	return out
}

func (c *Service) populateChannelParticipants(ctx context.Context, selfParticipant string, channels []protocol.Channel) {
	if len(channels) == 0 || c == nil || c.chRepo == nil {
		return
	}
	parts, err := c.chRepo.Participants(ctx)
	if err != nil {
		return
	}
	membersByCh := make(map[string][]string)
	seenByCh := make(map[string]map[string]bool)
	nameByPID := make(map[string]string)
	for _, pt := range parts {
		pid := strings.TrimSpace(pt.ID)
		if pid == "" || strings.EqualFold(pid, "orchestrator") || strings.EqualFold(pid, "agent:orchestrator") {
			continue
		}
		if n := strings.TrimSpace(pt.Name); n != "" {
			nameByPID[pid] = n
		}
		if pt.ChannelID == "" || pt.LeftAt != nil {
			continue
		}
		if seenByCh[pt.ChannelID] == nil {
			seenByCh[pt.ChannelID] = make(map[string]bool)
		}
		if seenByCh[pt.ChannelID][pid] {
			continue
		}
		seenByCh[pt.ChannelID][pid] = true
		membersByCh[pt.ChannelID] = append(membersByCh[pt.ChannelID], pid)
	}

	for i := range channels {
		ch := &channels[i]
		if mems := membersByCh[ch.Id]; len(mems) > 0 {
			cp := append([]string(nil), mems...)
			ch.Members = &cp
		}
		if ch.Type == protocol.ChannelTypeDirect {
			peerPID := ""
			for _, pid := range membersByCh[ch.Id] {
				if pid != selfParticipant {
					peerPID = pid
					break
				}
			}
			if peerPID == "" {
				peerPID = inferDirectPeerFromID(ch.Id, selfParticipant)
			}
			if peerPID != "" {
				pCopy := peerPID
				ch.Peer = &pCopy
				if (ch.Name == nil || *ch.Name == "") && ch.Title == ch.Id {
					if disp := strings.TrimSpace(nameByPID[peerPID]); disp != "" {
						ch.Title = disp
					} else if after, ok := strings.CutPrefix(peerPID, "agent:"); ok && after != "" {
						ch.Title = after
					}
				}
			}
		}
	}
}

func inferDirectPeerFromID(channelID, selfParticipant string) string {
	if rest, ok := strings.CutPrefix(channelID, "dm_u_"); ok {
		if _, agentID, ok := strings.Cut(rest, "__a_"); ok && strings.TrimSpace(agentID) != "" {
			return "agent:" + strings.TrimSpace(agentID)
		}
		if a, b, ok := strings.Cut(rest, "__u_"); ok {
			selfUID := strings.TrimPrefix(selfParticipant, "user:")
			if a == selfUID && b != "" {
				return "user:" + b
			}
			if b == selfUID && a != "" {
				return "user:" + a
			}
		}
		return ""
	}
	if agentID, ok := strings.CutPrefix(channelID, "dm_"); ok && strings.TrimSpace(agentID) != "" {
		return "agent:" + strings.TrimSpace(agentID)
	}
	return ""
}

// SeedDefaultChannelAgents ensures enabled real agent profiles are seeded into the default channel
// without overriding any prior explicit MemberRemove (left_at IS NOT NULL).
func (c *Service) SeedDefaultChannelAgents(ctx context.Context, agents []protocol.Agent) {
	if c == nil || c.chRepo == nil || len(agents) == 0 {
		return
	}
	defID := c.DefaultChannelID(ctx)
	if defID == "" {
		return
	}
	now := c.nowMS()
	changed := false
	for _, ag := range agents {
		id := strings.TrimSpace(ag.Id)
		if !ag.Enabled || id == "" || strings.EqualFold(id, "orchestrator") {
			continue
		}
		name := strings.TrimSpace(ag.Name)
		if name == "" {
			name = id
		}
		pid := protocol.ParticipantAgent(id).String()
		if err := c.chRepo.SeedRoomParticipantIfAbsent(ctx, defID, pid, protocol.ActorKindAgent, name, &id, now); err == nil {
			changed = true
		}
	}
	if changed {
		c.notifySlices(ctx, protocol.SliceMaskCollab)
	}
}

// EnsureAgentMember ensures an agent profile is an active participant of channelID (clearing any prior left_at).
func (c *Service) EnsureAgentMember(ctx context.Context, channelID string, ag protocol.Agent) {
	if c == nil || c.chRepo == nil || strings.TrimSpace(channelID) == "" {
		return
	}
	id := strings.TrimSpace(ag.Id)
	if id == "" || strings.EqualFold(id, "orchestrator") {
		return
	}
	ch, err := c.chRepo.GetChannel(ctx, channelID)
	if err != nil || ch == nil || ch.Type != protocol.ChannelTypeChannel {
		return
	}
	pid := protocol.ParticipantAgent(id).String()
	name := strings.TrimSpace(ag.Name)
	if name == "" {
		name = id
	}
	if parts, pErr := c.chRepo.Participants(ctx); pErr == nil {
		for _, pt := range parts {
			if pt.ChannelID == channelID && pt.ID == pid && pt.LeftAt == nil {
				return
			}
		}
	}
	tx, err := c.beginTx(ctx)
	if err != nil {
		return
	}
	defer func() { _ = tx.Rollback() }()
	_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
		ChannelID: channelID, ID: pid, Kind: protocol.ActorKindAgent, Name: name, AgentID: &id, JoinedAt: c.nowMS(),
	})
	if _, err := tx.Commit(); err == nil {
		c.notifySlices(ctx, protocol.SliceMaskCollab)
	}
}

// RemoveDeletedAgent marks a deleted agent profile as having left all channels.
func (c *Service) RemoveDeletedAgent(ctx context.Context, agentID string) {
	if c == nil || c.chRepo == nil {
		return
	}
	id := strings.TrimSpace(strings.TrimPrefix(agentID, "agent:"))
	if id == "" {
		return
	}
	tx, err := c.beginTx(ctx)
	if err != nil {
		return
	}
	defer func() { _ = tx.Rollback() }()
	_ = c.chRepo.ParticipantLeftInTx(ctx, tx, protocol.ParticipantAgent(id).String(), c.nowMS())
	if _, err := tx.Commit(); err == nil {
		c.notifySlices(ctx, protocol.SliceMaskCollab)
	}
}

// ActiveAgentMemberIDs returns distinct active (left_at IS NULL) agent profile IDs in channelID in join order.
func (c *Service) ActiveAgentMemberIDs(ctx context.Context, channelID string) []string {
	if c == nil || c.chRepo == nil || strings.TrimSpace(channelID) == "" {
		return nil
	}
	parts, err := c.chRepo.Participants(ctx)
	if err != nil {
		return nil
	}
	var out []string
	seen := make(map[string]bool)
	for _, pt := range parts {
		if pt.ChannelID != channelID || pt.LeftAt != nil {
			continue
		}
		if pt.Kind != protocol.ActorKindAgent && !strings.HasPrefix(pt.ID, "agent:") {
			continue
		}
		agID := strings.TrimSpace(strings.TrimPrefix(pt.ID, "agent:"))
		if agID == "" && pt.AgentID != nil {
			agID = strings.TrimSpace(*pt.AgentID)
		}
		if agID == "" || strings.EqualFold(agID, "orchestrator") || seen[agID] {
			continue
		}
		seen[agID] = true
		out = append(out, agID)
	}
	return out
}

// ChatForActor applies the same access policy to mentions and the channel list.
// A stored mention can outlive private channel membership.
func (c *Service) ChatForActor(ctx context.Context, caller actor.Context) *protocol.Chat {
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
func (c *Service) DirectCreate(ctx context.Context, req protocol.ChannelDirectCreateInput) (string, *protocol.ApiError) {
	caller := actor.From(ctx)
	rawPeer := strings.TrimSpace(req.Agent)
	if req.Peer != nil && strings.TrimSpace(*req.Peer) != "" {
		rawPeer = strings.TrimSpace(*req.Peer)
	}
	if rawPeer == "" {
		return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "agent or peer is required")
	}
	cleanAgentPeer := strings.TrimSpace(strings.TrimPrefix(rawPeer, "agent:"))
	if strings.EqualFold(cleanAgentPeer, "orchestrator") {
		return "", protocol.NewApiError(protocol.BizCodeAgentNotFound, "agent not found")
	}

	// Solo fast path for agent DMs ("dm_<agent>").
	isUserPeer := strings.HasPrefix(rawPeer, "@") || strings.HasPrefix(rawPeer, "user:")
	if !isUserPeer && !caller.IsTeam {
		id := "dm_" + cleanAgentPeer
		peerPID := protocol.ParticipantAgent(cleanAgentPeer).String()
		selfPID := caller.ParticipantString()
		now := c.nowMS()
		tx, err := c.beginTx(ctx)
		if err != nil {
			return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		defer func() { _ = tx.Rollback() }()
		if existing, _ := c.chRepo.GetChannel(ctx, id); existing == nil {
			if err := c.chRepo.CreateDirectInTx(ctx, tx, id, now); err != nil {
				return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
			}
		}
		_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
			ChannelID: id, ID: selfPID, Kind: protocol.ActorKindUser, Name: caller.DisplayName, JoinedAt: now,
		})
		_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
			ChannelID: id, ID: peerPID, Kind: protocol.ActorKindAgent, Name: cleanAgentPeer, AgentID: &cleanAgentPeer, JoinedAt: now,
		})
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
	var peerAgentPtr *string
	if peerKind == protocol.ActorKindUser {
		peerUID := strings.TrimPrefix(peerPID, "user:")
		a, b := caller.UserID, peerUID
		if a > b {
			a, b = b, a
		}
		dmID = "dm_u_" + a + "__u_" + b
	} else {
		agentID := strings.TrimPrefix(peerPID, "agent:")
		peerAgentPtr = &agentID
		dmID = "dm_u_" + caller.UserID + "__a_" + agentID
	}

	now := c.nowMS()
	tx, err := c.beginTx(ctx)
	if err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if existing, _ := c.chRepo.GetChannel(ctx, dmID); existing == nil {
		if err := c.chRepo.CreateDirectInTx(ctx, tx, dmID, now); err != nil {
			return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
		ChannelID: dmID, ID: selfPID, Kind: protocol.ActorKindUser, Name: caller.DisplayName, JoinedAt: now,
	})
	_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
		ChannelID: dmID, ID: peerPID, Kind: peerKind, Name: peerName, AgentID: peerAgentPtr, JoinedAt: now,
	})
	if _, err := tx.Commit(); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.notifySlices(ctx, protocol.SliceMaskCollab)
	return dmID, nil
}

// MemberAdd adds a user or agent participant to a private channel.
func (c *Service) MemberAdd(ctx context.Context, req protocol.ChannelMemberRequest) *protocol.ApiError {
	caller := actor.From(ctx)
	ch, apiErr := c.requireChannelAccess(ctx, req.Id)
	if apiErr != nil && !caller.Role.IsAdmin() {
		return apiErr
	}
	if ch == nil {
		found, err := c.chRepo.GetChannel(ctx, req.Id)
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
	var agPtr *string
	if kind == protocol.ActorKindAgent {
		agID := strings.TrimPrefix(pid, "agent:")
		if strings.EqualFold(agID, "orchestrator") || agID == "" {
			return protocol.NewApiError(protocol.BizCodeAgentNotFound, "agent not found")
		}
		agPtr = &agID
	}
	tx, err := c.beginTx(ctx)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	defer func() { _ = tx.Rollback() }()
	if err := c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
		ChannelID: ch.ID, ID: pid, Kind: kind, Name: name, AgentID: agPtr, JoinedAt: c.nowMS(),
	}); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if _, err := tx.Commit(); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	c.notifySlices(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox)
	return nil
}

// MemberRemove removes a participant from a private channel.
func (c *Service) MemberRemove(ctx context.Context, req protocol.ChannelMemberRequest) *protocol.ApiError {
	caller := actor.From(ctx)
	ch, apiErr := c.requireChannelAccess(ctx, req.Id)
	if apiErr != nil && !caller.Role.IsAdmin() {
		return apiErr
	}
	if ch == nil {
		found, err := c.chRepo.GetChannel(ctx, req.Id)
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
	c.notifySlices(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox)
	return nil
}
