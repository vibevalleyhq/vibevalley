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
			return pid.String(), protocol.ActorKindBot, pid.ID, nil
		}
	}
	// Bare string: check active user handle first, otherwise treat as agent ID.
	if c.resolveHandle != nil {
		if row, err := c.resolveHandle(ctx, s); err == nil && row != nil {
			return protocol.ParticipantUser(row.ID).String(), protocol.ActorKindUser, row.DisplayName, nil
		}
	}
	return protocol.ParticipantAgent(s).String(), protocol.ActorKindBot, s, nil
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
	if ch.Visibility == protocol.ChannelVisibilityPrivate {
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

// ListForActor projects all non-thread channels visible to caller with caller's own read/unread cursors.
func (c *channelService) ListForActor(ctx context.Context, caller ActorContext) []protocol.Channel {
	channels, _ := c.listVisibleForActor(ctx, caller)
	return channels
}

func (c *channelService) listVisibleForActor(ctx context.Context, caller ActorContext) ([]protocol.Channel, map[string]bool) {
	participant := caller.ParticipantString()
	rows, err := c.chRepo.AllChannelsWithReadCursor(ctx, participant)
	if err != nil {
		return []protocol.Channel{}, nil
	}
	memberOf, err := c.userRepo.ActiveChannelsForParticipant(ctx, participant)
	if err != nil {
		return []protocol.Channel{}, nil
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
		if ch.Visibility == protocol.ChannelVisibilityPrivate {
			_, isMem := memberOf[ch.ID]
			return isMem
		}
		return true
	}

	visibleAll := make(map[string]bool, len(rows))
	out := make([]protocol.Channel, 0, len(rows))
	for _, r := range rows {
		if !isVisible(r.ChannelRow) {
			continue
		}
		visibleAll[r.ID] = r.ArchivedAt == nil
		if r.Type == protocol.ChannelTypeThread {
			continue
		}
		ch := rowToChannelWithRead(r.ChannelRow, r.ReadNumber)
		ch.Last = r.Last
		out = append(out, ch)
	}
	c.populateChannelParticipants(ctx, participant, out)
	core.SortChannelsForSidebar(out)
	return out, visibleAll
}

func groupActiveChannelParticipants(parts []store.ParticipantRow) (
	membersByCh map[string][]string,
	botPoliciesByCh map[string]map[string]protocol.ChannelReplyPolicy,
	nameByPID map[string]string,
) {
	membersByCh = make(map[string][]string)
	botPoliciesByCh = make(map[string]map[string]protocol.ChannelReplyPolicy)
	seenByCh := make(map[string]map[string]bool)
	nameByPID = make(map[string]string)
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
		if pt.Kind != protocol.ActorKindBot {
			continue
		}
		botID := bareActorID(pid)
		if pt.BotID != nil && strings.TrimSpace(*pt.BotID) != "" {
			botID = strings.TrimSpace(*pt.BotID)
		}
		if botPoliciesByCh[pt.ChannelID] == nil {
			botPoliciesByCh[pt.ChannelID] = make(map[string]protocol.ChannelReplyPolicy)
		}
		botPoliciesByCh[pt.ChannelID][botID] = pt.ReplyPolicy
	}
	return membersByCh, botPoliciesByCh, nameByPID
}

func applyDirectChannelPeerTitle(ch *protocol.Channel, members []string, nameByPID map[string]string, selfParticipant string) {
	peerPID := ""
	for _, pid := range members {
		if pid != selfParticipant {
			peerPID = pid
			break
		}
	}
	if peerPID == "" {
		peerPID = inferDirectPeerFromID(ch.Id, selfParticipant)
	}
	if peerPID == "" {
		return
	}
	pCopy := peerPID
	ch.Peer = &pCopy
	if (ch.Name != nil && *ch.Name != "") || ch.Title != ch.Id {
		return
	}
	if disp := strings.TrimSpace(nameByPID[peerPID]); disp != "" {
		ch.Title = disp
	} else if after, ok := strings.CutPrefix(peerPID, "agent:"); ok && after != "" {
		ch.Title = after
	}
}

func (c *channelService) populateChannelParticipants(ctx context.Context, selfParticipant string, channels []protocol.Channel) {
	if len(channels) == 0 || c == nil || c.chRepo == nil {
		return
	}
	parts, err := c.chRepo.Participants(ctx)
	if err != nil {
		return
	}
	membersByCh, botPoliciesByCh, nameByPID := groupActiveChannelParticipants(parts)
	for i := range channels {
		ch := &channels[i]
		if mems := membersByCh[ch.Id]; len(mems) > 0 {
			cp := append([]string(nil), mems...)
			ch.Members = &cp
		}
		if bp := botPoliciesByCh[ch.Id]; len(bp) > 0 {
			ch.BotPolicies = bp
		}
		if ch.Type == protocol.ChannelTypeDirect {
			applyDirectChannelPeerTitle(ch, membersByCh[ch.Id], nameByPID, selfParticipant)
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

// SeedDefaultChannelAgents ensures enabled real bots are seeded into the default channel
// without overriding any prior explicit MemberRemove (left_at IS NOT NULL).
// At most 1 bot is seeded with reply_policy=auto; additional bots default to mention.
func (c *channelService) SeedDefaultChannelAgents(ctx context.Context, agents []protocol.Agent) {
	if c == nil || c.chRepo == nil || len(agents) == 0 {
		return
	}
	defID := c.DefaultChannelID(ctx)
	if defID == "" {
		return
	}
	hasAuto := false
	if parts, err := c.chRepo.Participants(ctx); err == nil {
		for _, pt := range parts {
			if pt.ChannelID == defID && pt.LeftAt == nil && pt.Kind == protocol.ActorKindBot && pt.ReplyPolicy == protocol.ChannelReplyPolicyAuto {
				hasAuto = true
				break
			}
		}
	}
	now := c.nowMS()
	for _, ag := range agents {
		id := strings.TrimSpace(ag.Id)
		if !ag.Enabled || id == "" || strings.EqualFold(id, "orchestrator") {
			continue
		}
		name := strings.TrimSpace(ag.Name)
		if name == "" {
			name = id
		}
		policy := protocol.ChannelReplyPolicyMention
		if !hasAuto {
			policy = protocol.ChannelReplyPolicyAuto
			hasAuto = true
		}
		pid := protocol.ParticipantAgent(id).String()
		_ = c.chRepo.SeedRoomParticipantIfAbsent(ctx, defID, pid, protocol.ActorKindBot, name, &id, policy, now)
	}
}

// EnsureAgentMember ensures a bot is an active participant of channelID (defaulting to mention policy).
func (c *channelService) EnsureAgentMember(ctx context.Context, channelID string, ag protocol.Agent) {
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
	_ = c.chRepo.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *store.Tx) error {
		return c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
			ChannelID: channelID, ID: pid, Kind: protocol.ActorKindBot, Name: name, BotID: &id, ReplyPolicy: protocol.ChannelReplyPolicyMention, JoinedAt: c.nowMS(),
		})
	})
}

// ActiveBotPolicies returns reply policies for all active bots in channelID keyed by bare bot ID.
func (c *channelService) ActiveBotPolicies(ctx context.Context, channelID string) map[string]protocol.ChannelReplyPolicy {
	out := make(map[string]protocol.ChannelReplyPolicy)
	if c == nil || c.chRepo == nil || strings.TrimSpace(channelID) == "" {
		return out
	}
	parts, err := c.chRepo.Participants(ctx)
	if err != nil {
		return out
	}
	for _, pt := range parts {
		if pt.ChannelID != channelID || pt.LeftAt != nil || pt.Kind != protocol.ActorKindBot {
			continue
		}
		botID := bareActorID(pt.ID)
		if pt.BotID != nil && strings.TrimSpace(*pt.BotID) != "" {
			botID = strings.TrimSpace(*pt.BotID)
		}
		if botID != "" && !strings.EqualFold(botID, "orchestrator") {
			out[botID] = pt.ReplyPolicy
		}
	}
	return out
}

// RemoveDeletedAgent marks a deleted agent profile as having left all channels.
func (c *channelService) RemoveDeletedAgent(ctx context.Context, agentID string) {
	if c == nil || c.chRepo == nil {
		return
	}
	id := strings.TrimSpace(strings.TrimPrefix(agentID, "agent:"))
	if id == "" {
		return
	}
	_ = c.chRepo.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *store.Tx) error {
		return c.chRepo.ParticipantLeftInTx(ctx, tx, protocol.ParticipantAgent(id).String(), c.nowMS())
	})
}

// ActiveAgentMemberIDs returns distinct active (left_at IS NULL) agent profile IDs in channelID in join order.
func (c *channelService) ActiveAgentMemberIDs(ctx context.Context, channelID string) []string {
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
		if pt.Kind != protocol.ActorKindBot && !strings.HasPrefix(pt.ID, "agent:") {
			continue
		}
		botID := strings.TrimSpace(bareActorID(pt.ID))
		if botID == "" && pt.BotID != nil {
			botID = strings.TrimSpace(*pt.BotID)
		}
		if botID == "" || strings.EqualFold(botID, "orchestrator") || seen[botID] {
			continue
		}
		seen[botID] = true
		out = append(out, botID)
	}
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
	channels, visible := c.listVisibleForActor(ctx, caller)
	chat := &protocol.Chat{Channels: channels}
	if err != nil || len(rows) == 0 {
		return chat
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
		if err := c.chRepo.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *store.Tx) error {
			if existing, _ := c.findChannel(ctx, id); existing == nil {
				if err := c.chRepo.CreateDirectInTx(ctx, tx, id, now); err != nil {
					return err
				}
			}
			_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
				ChannelID: id, ID: selfPID, Kind: protocol.ActorKindUser, Name: caller.DisplayName, ReplyPolicy: protocol.ChannelReplyPolicyMention, JoinedAt: now,
			})
			_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
				ChannelID: id, ID: peerPID, Kind: protocol.ActorKindBot, Name: cleanAgentPeer, BotID: &cleanAgentPeer, ReplyPolicy: protocol.ChannelReplyPolicyAuto, JoinedAt: now,
			})
			return nil
		}); err != nil {
			return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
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
	if err := c.chRepo.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *store.Tx) error {
		if existing, _ := c.findChannel(ctx, dmID); existing == nil {
			if err := c.chRepo.CreateDirectInTx(ctx, tx, dmID, now); err != nil {
				return err
			}
		}
		_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
			ChannelID: dmID, ID: selfPID, Kind: protocol.ActorKindUser, Name: caller.DisplayName, ReplyPolicy: protocol.ChannelReplyPolicyMention, JoinedAt: now,
		})
		_ = c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
			ChannelID: dmID, ID: peerPID, Kind: peerKind, Name: peerName, BotID: peerAgentPtr, ReplyPolicy: protocol.ChannelReplyPolicyAuto, JoinedAt: now,
		})
		return nil
	}); err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return dmID, nil
}

// MemberAdd adds a user or agent participant to a channel.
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
	var botPtr *string
	policy := protocol.ChannelReplyPolicyMention
	if kind == protocol.ActorKindBot {
		botID := bareActorID(pid)
		if strings.EqualFold(botID, "orchestrator") || botID == "" {
			return protocol.NewApiError(protocol.BizCodeAgentNotFound, "agent not found")
		}
		botPtr = &botID
		if req.ReplyPolicy != nil {
			policy = *req.ReplyPolicy
		} else {
			existing := c.ActiveBotPolicies(ctx, ch.ID)
			if prev, ok := existing[botID]; ok {
				policy = prev
			} else {
				hasAuto := false
				for _, ep := range existing {
					if ep == protocol.ChannelReplyPolicyAuto {
						hasAuto = true
						break
					}
				}
				if !hasAuto {
					policy = protocol.ChannelReplyPolicyAuto
				}
			}
		}
	}
	if err := c.chRepo.WriteTx(ctx, protocol.SliceMaskCollab|protocol.SliceMaskInbox, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *store.Tx) error {
		return c.chRepo.UpsertParticipantInTx(ctx, tx, store.ParticipantRow{
			ChannelID: ch.ID, ID: pid, Kind: kind, Name: name, BotID: botPtr, ReplyPolicy: policy, JoinedAt: c.nowMS(),
		})
	}); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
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
	if ch.Type != protocol.ChannelTypeChannel {
		return protocol.NewApiError(protocol.BizCodeChannelRefused, "members can only be managed on channels")
	}
	pid, kind, _, apiErr := c.resolveParticipantInput(ctx, req.Participant)
	if apiErr != nil {
		return apiErr
	}
	now := c.nowMS()
	if _, err := c.userRepo.RemoveChannelMember(ctx, ch.ID, pid, now); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if c.inboxRepo != nil {
		if kind == protocol.ActorKindUser {
			_ = c.inboxRepo.SettleBySubjectAndKinds(ctx, store.InboxRecipientUser, bareActorID(pid), store.InboxSubjectChannel, ch.ID, []store.InboxEntryKind{store.InboxEntryMention}, store.InboxStatusCancelled, now)
		} else if kind == protocol.ActorKindBot {
			_ = c.inboxRepo.CancelByChannel(ctx, ch.ID, bareActorID(pid), now)
		}
	}
	return nil
}
