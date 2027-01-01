package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/agent"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
)

const (
	defaultChannelDebounce  = 600 * time.Millisecond
	maxAgentHandoffHops     = 2
	maxBotInboxAttempts     = 3
	botInboxLeaseMS         = int64(5 * time.Minute / time.Millisecond)
	botInboxRetryBackoffMS  = int64(5 * time.Second / time.Millisecond)
	recentChannelContextMax = 10
	recentChannelMsgMaxRune = 360
)

type channelTurnItem struct {
	channelID      string
	msg            protocol.ChatMessage
	targetAgent    protocol.Agent
	skipDebounce   bool
	cron           *protocol.Cron
	cronMissed     bool
	proactiveKey   string
	proactiveText  string
	proactiveTitle string
}

type botInboxPayload struct {
	ChannelID      string                `json:"channelId,omitempty"`
	Msg            *protocol.ChatMessage `json:"msg,omitempty"`
	SkipDebounce   bool                  `json:"skipDebounce,omitempty"`
	Cron           *protocol.Cron        `json:"cron,omitempty"`
	CronMissed     bool                  `json:"cronMissed,omitempty"`
	ProactiveKey   string                `json:"proactiveKey,omitempty"`
	ProactiveText  string                `json:"proactiveText,omitempty"`
	ProactiveTitle string                `json:"proactiveTitle,omitempty"`
	IssueID        string                `json:"issueId,omitempty"`
	CommentText    string                `json:"commentText,omitempty"`
}

type issueAssignedPayload struct {
	IssueID string `json:"issueId"`
	BotID   string `json:"botId"`
	Status  string `json:"status"`
}

// channelAgentDispatcher coordinates active in-process bot lane goroutines on top of
// the durable SQLite `inbox` table (which enforces one working row per bot+subject lane).
type channelAgentDispatcher struct {
	mu          sync.Mutex
	debounce    time.Duration
	running     map[string]bool
	activeSess  map[string]string
	handoffHops map[string]int // channelID -> consecutive bot-to-bot handoff hops
}

func newChannelAgentDispatcher(debounce time.Duration) *channelAgentDispatcher {
	return &channelAgentDispatcher{
		debounce:    debounce,
		running:     make(map[string]bool),
		activeSess:  make(map[string]string),
		handoffHops: make(map[string]int),
	}
}

// SetChannelDebounce overrides the burst-coalescing debounce window on the channel dispatcher.
func (o *Orchestration) SetChannelDebounce(d time.Duration) {
	if o == nil {
		return
	}
	disp := o.ensureChannelDispatcher()
	disp.mu.Lock()
	disp.debounce = max(d, 0)
	disp.mu.Unlock()
}

func (o *Orchestration) ensureChannelDispatcher() *channelAgentDispatcher {
	o.dispOnce.Do(func() {
		debounce := defaultChannelDebounce
		if o.agent != nil && o.agent.IsFakeRuntime() {
			debounce = 0
		}
		o.chanDisp = newChannelAgentDispatcher(debounce)
	})
	return o.chanDisp
}

func (o *Orchestration) activeEnabledChannelAgents(ctx context.Context, channelID string) []protocol.Agent {
	if o == nil || o.channel == nil || o.agent == nil {
		return nil
	}
	ids := o.channel.ActiveAgentMemberIDs(ctx, channelID)
	if len(ids) == 0 {
		return nil
	}
	var out []protocol.Agent
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if ag, ok := o.agent.ResolveChannelAgent(ctx, id); ok && !seen[ag.Id] {
			seen[ag.Id] = true
			out = append(out, ag)
		}
	}
	return out
}

func (o *Orchestration) resolveDirectChannelAgent(ctx context.Context, channelID string) (protocol.Agent, bool) {
	if o == nil || o.agent == nil {
		return protocol.Agent{}, false
	}
	if members := o.activeEnabledChannelAgents(ctx, channelID); len(members) > 0 {
		return members[0], true
	}
	if rest, ok := strings.CutPrefix(channelID, "dm_u_"); ok {
		if _, agID, ok := strings.Cut(rest, "__a_"); ok && strings.TrimSpace(agID) != "" {
			return o.agent.ResolveChannelAgent(ctx, strings.TrimSpace(agID))
		}
		return protocol.Agent{}, false
	}
	if agID, ok := strings.CutPrefix(channelID, "dm_"); ok && strings.TrimSpace(agID) != "" {
		return o.agent.ResolveChannelAgent(ctx, strings.TrimSpace(agID))
	}
	return protocol.Agent{}, false
}

func (o *Orchestration) resolveThreadFollowedAgents(ctx context.Context, chRow *store.ChannelRow, excludeMsgID protocol.MessageId) []protocol.Agent {
	if o == nil || o.channel == nil || o.agent == nil || chRow == nil {
		return nil
	}
	if msgs, err := o.channel.MessageList(ctx, protocol.ChannelMessageListInput{Id: chRow.ID}); err == nil {
		for _, m := range slices.Backward(msgs) {
			if excludeMsgID != "" && m.Id == excludeMsgID {
				continue
			}
			if agents := o.agentsFromChannelMessage(ctx, m); len(agents) > 0 {
				return agents
			}
		}
	}
	if chRow.ParentID == nil || *chRow.ParentID == "" {
		return nil
	}
	parentID := *chRow.ParentID
	if chRow.RootNumber != nil && *chRow.RootNumber > 0 {
		if agents := o.agentsFromParentRootMessage(ctx, parentID, *chRow.RootNumber); len(agents) > 0 {
			return agents
		}
	}
	return o.autoPolicyBots(ctx, parentID)
}

func (o *Orchestration) autoPolicyBots(ctx context.Context, channelID string) []protocol.Agent {
	policies := o.channel.ActiveBotPolicies(ctx, channelID)
	var out []protocol.Agent
	for _, ag := range o.activeEnabledChannelAgents(ctx, channelID) {
		if policies[ag.Id] == protocol.ChannelReplyPolicyAuto {
			out = append(out, ag)
		}
	}
	return out
}

func (o *Orchestration) agentsFromChannelMessage(ctx context.Context, m protocol.ChatMessage) []protocol.Agent {
	if m.Actor.Kind == protocol.ActorKindBot {
		if ag, ok := o.agent.ResolveChannelAgent(ctx, channelMessageAgentID(m)); ok {
			return []protocol.Agent{ag}
		}
	}
	return o.agent.ExtractExplicitAgentMentions(ctx, m.Text)
}

func (o *Orchestration) agentsFromParentRootMessage(ctx context.Context, parentID string, rootNumber int64) []protocol.Agent {
	parentMsgs, err := o.channel.MessageList(ctx, protocol.ChannelMessageListInput{Id: parentID})
	if err != nil {
		return nil
	}
	for _, pm := range parentMsgs {
		if pm.Number == rootNumber {
			return o.agentsFromChannelMessage(ctx, pm)
		}
	}
	return nil
}

func filterOutMutedBots(agents []protocol.Agent, policies map[string]protocol.ChannelReplyPolicy) []protocol.Agent {
	var out []protocol.Agent
	for _, ag := range agents {
		if policies[ag.Id] == protocol.ChannelReplyPolicyMute {
			continue
		}
		out = append(out, ag)
	}
	return out
}

func (o *Orchestration) roomIDForChannel(chRow *store.ChannelRow) string {
	if chRow.Type == protocol.ChannelTypeThread && chRow.ParentID != nil && *chRow.ParentID != "" {
		return *chRow.ParentID
	}
	return chRow.ID
}

func (o *Orchestration) resolveHumanTargets(ctx context.Context, chRow *store.ChannelRow, msg protocol.ChatMessage, policies map[string]protocol.ChannelReplyPolicy) []protocol.Agent {
	roomID := o.roomIDForChannel(chRow)
	if mentioned := o.agent.ExtractExplicitAgentMentions(ctx, msg.Text); len(mentioned) > 0 {
		allowed := filterOutMutedBots(mentioned, policies)
		for _, ag := range allowed {
			if _, exists := policies[ag.Id]; !exists {
				o.channel.EnsureAgentMember(ctx, roomID, ag)
			}
		}
		return allowed
	}
	switch chRow.Type {
	case protocol.ChannelTypeDirect:
		if ag, ok := o.resolveDirectChannelAgent(ctx, msg.Channel); ok && policies[ag.Id] != protocol.ChannelReplyPolicyMute {
			return []protocol.Agent{ag}
		}
	case protocol.ChannelTypeThread:
		return filterOutMutedBots(o.resolveThreadFollowedAgents(ctx, chRow, msg.Id), policies)
	case protocol.ChannelTypeChannel:
		return o.autoPolicyBots(ctx, chRow.ID)
	}
	return nil
}

func (o *Orchestration) resolvePeerBotTargets(ctx context.Context, chRow *store.ChannelRow, msg protocol.ChatMessage, policies map[string]protocol.ChannelReplyPolicy) ([]protocol.Agent, bool) {
	senderAgentID := channelMessageAgentID(msg)
	mentioned := o.agent.ExtractExplicitAgentMentions(ctx, msg.Text)
	if len(mentioned) == 0 {
		return nil, false
	}
	var peers []protocol.Agent
	for _, ag := range filterOutMutedBots(mentioned, policies) {
		if senderAgentID != "" && strings.EqualFold(ag.Id, senderAgentID) {
			continue
		}
		peers = append(peers, ag)
	}
	if len(peers) == 0 {
		return nil, false
	}
	disp := o.ensureChannelDispatcher()
	disp.mu.Lock()
	if disp.handoffHops[msg.Channel] >= maxAgentHandoffHops {
		disp.mu.Unlock()
		return nil, false
	}
	disp.handoffHops[msg.Channel]++
	disp.mu.Unlock()
	roomID := o.roomIDForChannel(chRow)
	for _, ag := range peers {
		if _, exists := policies[ag.Id]; !exists {
			o.channel.EnsureAgentMember(ctx, roomID, ag)
		}
	}
	return peers, true
}

func (o *Orchestration) maybeDispatchChannelAgent(ctx context.Context, msg protocol.ChatMessage) {
	if o == nil || o.channel == nil || o.agent == nil || o.store == nil || o.store.Tasks == nil {
		return
	}
	if strings.TrimSpace(msg.Text) == "" && len(msg.Attachments) == 0 {
		return
	}
	if msg.Actor.Kind != protocol.ActorKindUser && msg.Actor.Kind != protocol.ActorKindBot {
		return
	}
	chRow, err := o.channel.GetChannelRow(ctx, msg.Channel)
	if err != nil || chRow == nil {
		return
	}
	roomID := o.roomIDForChannel(chRow)
	policies := o.channel.ActiveBotPolicies(ctx, roomID)

	disp := o.ensureChannelDispatcher()
	var targets []protocol.Agent
	skipDebounce := false
	switch msg.Actor.Kind {
	case protocol.ActorKindUser:
		disp.mu.Lock()
		disp.handoffHops[msg.Channel] = 0
		disp.mu.Unlock()
		if o.tryHandleChannelBotCommand(ctx, chRow, msg) {
			return
		}
		targets = o.resolveHumanTargets(ctx, chRow, msg, policies)
	case protocol.ActorKindBot:
		targets, skipDebounce = o.resolvePeerBotTargets(ctx, chRow, msg, policies)
	}
	for _, ag := range targets {
		_, _ = o.channel.reactionSetAs(ctx, protocol.ReactionSet{
			Id:    msg.Id,
			Emoji: "👀",
			On:    true,
		}, protocol.ParticipantAgent(ag.Id).String())
		o.enqueueChannelTurn(ctx, msg.Channel, ag, channelTurnItem{
			channelID:    msg.Channel,
			msg:          msg,
			targetAgent:  ag,
			skipDebounce: skipDebounce,
		})
	}
}

func channelMessageAgentID(msg protocol.ChatMessage) string {
	if msg.Agent != nil && strings.TrimSpace(*msg.Agent) != "" {
		return strings.TrimSpace(*msg.Agent)
	}
	for _, pfx := range []string{"agent:", "bot:"} {
		if rest, ok := strings.CutPrefix(msg.From, pfx); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

func botLaneKey(botID string, subjectKind store.InboxSubjectKind, subjectID string) string {
	return botID + "|" + string(subjectKind) + "|" + subjectID
}

func (o *Orchestration) enqueueChannelTurn(ctx context.Context, channelID string, targetAgent protocol.Agent, item channelTurnItem) {
	if o == nil || o.store == nil || o.store.Tasks == nil || o.store.SQL == nil || o.store.SQL.Inbox == nil {
		return
	}
	if item.channelID == "" {
		item.channelID = channelID
	}
	if item.cron != nil || item.proactiveText != "" {
		item.skipDebounce = true
	}
	laneKey := botLaneKey(targetAgent.Id, store.InboxSubjectChannel, channelID)
	disp := o.ensureChannelDispatcher()

	// Try mid-turn live steering only for plain-text human follow-ups (never drop attachments).
	disp.mu.Lock()
	isRunning := disp.running[laneKey]
	activeSessID := disp.activeSess[laneKey]
	disp.mu.Unlock()
	if isRunning && activeSessID != "" && item.cron == nil && item.proactiveText == "" &&
		item.msg.Actor.Kind == protocol.ActorKindUser && len(item.msg.Attachments) == 0 {
		if steerText := strings.TrimSpace(item.msg.Text); steerText != "" {
			if steered, err := o.agent.SteerChannelSession(context.Background(), activeSessID, steerText); err == nil && steered {
				return
			}
		}
	}

	now := o.store.NowMS()
	kind, idemKey, triggerPtr, senderKind, senderID, senderName, body := buildChannelInboxMeta(item, channelID, targetAgent.Id, now)
	payload := botInboxPayload{
		ChannelID:      channelID,
		SkipDebounce:   item.skipDebounce,
		Cron:           item.cron,
		CronMissed:     item.cronMissed,
		ProactiveKey:   item.proactiveKey,
		ProactiveText:  item.proactiveText,
		ProactiveTitle: item.proactiveTitle,
	}
	if item.cron == nil && item.proactiveText == "" {
		msgCopy := item.msg
		payload.Msg = &msgCopy
	}
	rawPayload, _ := json.Marshal(payload)
	_, inserted, err := o.store.SQL.Inbox.Enqueue(ctx, store.NewInboxItem{
		IdempotencyKey: idemKey,
		RecipientKind:  store.InboxRecipientBot,
		RecipientID:    targetAgent.Id,
		Kind:           kind,
		SubjectKind:    store.InboxSubjectChannel,
		SubjectID:      channelID,
		TriggerID:      triggerPtr,
		SenderKind:     senderKind,
		SenderID:       senderID,
		SenderName:     senderName,
		Body:           body,
		PayloadJSON:    string(rawPayload),
		AvailableAt:    now,
		CreatedAt:      now,
	})
	if err != nil || !inserted {
		return
	}
	o.wakeBotLane(targetAgent.Id, store.InboxSubjectChannel, channelID, item.skipDebounce)
}

func buildChannelInboxMeta(item channelTurnItem, channelID, botID string, now int64) (
	kind store.InboxEntryKind,
	idemKey string,
	triggerPtr *string,
	senderKind protocol.ActorKind,
	senderID, senderName, body string,
) {
	switch {
	case item.cron != nil:
		kind = store.InboxEntryCron
		idemKey = fmt.Sprintf("bot:cron:%s:%s:%d", item.cron.Id, botID, now)
		senderKind = protocol.ActorKindSystem
		senderID = "cron"
		senderName = item.cron.Name
		body = item.cron.Text
	case item.proactiveText != "":
		kind = store.InboxEntryAlert
		idemKey = fmt.Sprintf("bot:proactive:%s:%s", botID, item.proactiveKey)
		senderKind = protocol.ActorKindSystem
		senderID = "system"
		senderName = item.proactiveTitle
		body = item.proactiveText
	default:
		kind = store.InboxEntryMessage
		if item.msg.Actor.Kind == protocol.ActorKindBot {
			kind = store.InboxEntryHandoff
		}
		mid := item.msg.Id
		if mid != "" {
			triggerPtr = &mid
			idemKey = fmt.Sprintf("bot:msg:%s:%s:%s", channelID, botID, mid)
		} else {
			idemKey = fmt.Sprintf("bot:msg:%s:%s:%d", channelID, botID, now)
		}
		senderKind = item.msg.Actor.Kind
		senderID = item.msg.Actor.ID
		senderName = item.msg.Name
		body = item.msg.Text
	}
	return
}

func (o *Orchestration) wakeBotLane(botID string, subjectKind store.InboxSubjectKind, subjectID string, skipDebounce bool) {
	if o == nil || o.store == nil || o.store.Tasks == nil {
		return
	}
	laneKey := botLaneKey(botID, subjectKind, subjectID)
	disp := o.ensureChannelDispatcher()
	disp.mu.Lock()
	if disp.running[laneKey] {
		disp.mu.Unlock()
		return
	}
	disp.running[laneKey] = true
	disp.mu.Unlock()

	o.store.Tasks.Go("orchestration.bot-lane."+laneKey, func(workerCtx context.Context) {
		o.runBotLane(workerCtx, botID, subjectKind, subjectID, skipDebounce)
	})
}

func (o *Orchestration) recoverPendingBotInboxes(ctx context.Context) {
	if o == nil || o.store == nil || o.store.SQL == nil || o.store.SQL.Inbox == nil || o.store.Tasks == nil {
		return
	}
	now := o.store.NowMS()
	_, _, _ = o.store.SQL.Inbox.RecoverExpiredBotLeases(ctx, now, maxBotInboxAttempts, botInboxRetryBackoffMS)
	lanes, err := o.store.SQL.Inbox.ListPendingBotLanes(ctx, now)
	if err != nil {
		return
	}
	for _, lane := range lanes {
		o.wakeBotLane(lane.BotID, lane.SubjectKind, lane.SubjectID, true)
	}
}

func (o *Orchestration) runBotLane(ctx context.Context, botID string, subjectKind store.InboxSubjectKind, subjectID string, firstSkipDebounce bool) {
	laneKey := botLaneKey(botID, subjectKind, subjectID)
	disp := o.ensureChannelDispatcher()
	defer func() {
		disp.mu.Lock()
		disp.running[laneKey] = false
		disp.mu.Unlock()
	}()

	skipDebounce := firstSkipDebounce
	for ctx.Err() == nil {
		disp.mu.Lock()
		waitFor := disp.debounce
		disp.mu.Unlock()
		if skipDebounce || subjectKind != store.InboxSubjectChannel {
			waitFor = 0
		}
		skipDebounce = false
		if waitFor > 0 {
			timer := time.NewTimer(waitFor)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return
			}
		}
		rows, err := o.store.SQL.Inbox.ClaimBotLaneBatch(ctx, botID, string(subjectKind), subjectID, o.store.NowMS(), botInboxLeaseMS, 16)
		if err != nil || len(rows) == 0 {
			return
		}
		switch subjectKind {
		case store.InboxSubjectIssue:
			o.executeIssueBotBatch(ctx, laneKey, botID, subjectID, rows)
		default:
			o.executeChannelBotBatch(ctx, laneKey, botID, subjectID, rows)
		}
	}
}

func (o *Orchestration) executeChannelBotBatch(ctx context.Context, laneKey, botID, channelID string, rows []store.InboxRow) {
	now := o.store.NowMS()
	allIDs := inboxRowIDs(rows)
	ag, ok := o.agent.ResolveChannelAgent(ctx, botID)
	if !ok {
		msg := "bot disabled or not found"
		_ = o.store.SQL.Inbox.SettleBatch(ctx, allIDs, store.InboxStatusCancelled, &msg, now)
		return
	}
	chRow, err := o.channel.GetChannelRow(ctx, channelID)
	if err != nil || chRow == nil {
		msg := "channel not found"
		_ = o.store.SQL.Inbox.SettleBatch(ctx, allIDs, store.InboxStatusCancelled, &msg, now)
		return
	}

	var (
		batch        []channelTurnItem
		activeIDs    []string
		cancelledIDs []string
	)
	for _, r := range rows {
		var p botInboxPayload
		if json.Unmarshal([]byte(r.PayloadJSON), &p) != nil {
			cancelledIDs = append(cancelledIDs, r.ID)
			continue
		}
		if r.TriggerID != nil && *r.TriggerID != "" && o.store.SQL.Channel != nil {
			if msgRow, mErr := o.store.SQL.Channel.MessageByID(ctx, *r.TriggerID); mErr == nil && (msgRow == nil || msgRow.DeletedAt != nil) {
				cancelledIDs = append(cancelledIDs, r.ID)
				continue
			}
		}
		item := channelTurnItem{
			channelID:      channelID,
			targetAgent:    ag,
			skipDebounce:   p.SkipDebounce,
			cron:           p.Cron,
			cronMissed:     p.CronMissed,
			proactiveKey:   p.ProactiveKey,
			proactiveText:  p.ProactiveText,
			proactiveTitle: p.ProactiveTitle,
		}
		if p.Msg != nil {
			item.msg = *p.Msg
		}
		batch = append(batch, item)
		activeIDs = append(activeIDs, r.ID)
	}
	if len(cancelledIDs) > 0 {
		msg := "trigger deleted"
		_ = o.store.SQL.Inbox.SettleBatch(ctx, cancelledIDs, store.InboxStatusCancelled, &msg, now)
	}
	if len(batch) == 0 {
		return
	}

	reply, runErr := o.runChannelBatchTurn(ctx, laneKey, chRow, ag, batch)
	if runErr != nil {
		o.settleOrRetryBotBatch(ctx, activeIDs, rows[0].Attempts, runErr.Message)
		return
	}

	last := batch[len(batch)-1]
	trimmed := strings.TrimSpace(reply)
	if last.cron != nil && isSilentHeartbeatReply(trimmed) {
		okTok := "HEARTBEAT_OK"
		_ = o.store.SQL.Inbox.SettleBatch(ctx, activeIDs, store.InboxStatusDone, &okTok, o.store.NowMS())
		return
	}
	if trimmed != "" && !o.alreadyPostedSameMidTurn(ctx, channelID, ag.Id, trimmed, last.msg.Number) {
		o.postChannelBatchReply(ctx, chRow, ag, batch, trimmed)
		if last.cron != nil && last.cron.Id == builtInPatrolCronID && o.store.SQL.Inbox != nil {
			_, _, _ = o.store.SQL.Inbox.Enqueue(ctx, store.NewInboxItem{
				IdempotencyKey: fmt.Sprintf("patrol:finding:%s:%d", channelID, o.store.NowMS()),
				RecipientKind:  store.InboxRecipientUser,
				RecipientID:    "self",
				Kind:           store.InboxEntrySuggestion,
				SubjectKind:    store.InboxSubjectChannel,
				SubjectID:      channelID,
				SenderKind:     protocol.ActorKindBot,
				SenderID:       ag.Id,
				SenderName:     ag.Name,
				Title:          "Workspace Patrol",
				Body:           core.Cut(trimmed, 120),
				CreatedAt:      o.store.NowMS(),
			})
		}
	}
	_ = o.store.SQL.Inbox.SettleBatch(ctx, activeIDs, store.InboxStatusDone, nil, o.store.NowMS())
}

func (o *Orchestration) settleOrRetryBotBatch(ctx context.Context, ids []string, attempts int64, errMsg string) {
	now := o.store.NowMS()
	if attempts < maxBotInboxAttempts {
		backoff := botInboxRetryBackoffMS * (int64(1) << max(attempts-1, 0))
		_ = o.store.SQL.Inbox.RescheduleBotBatch(ctx, ids, now+backoff, errMsg)
		return
	}
	_ = o.store.SQL.Inbox.SettleBatch(ctx, ids, store.InboxStatusFailed, &errMsg, now)
}

func isSilentHeartbeatReply(reply string) bool {
	cleaned := strings.TrimSpace(strings.Trim(reply, ".!`*"))
	return strings.EqualFold(cleaned, "HEARTBEAT_OK")
}

func normalizeReplyDedup(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

func (o *Orchestration) alreadyPostedSameMidTurn(ctx context.Context, channelID, botID, reply string, beforeMaxNum int64) bool {
	want := normalizeReplyDedup(reply)
	if want == "" {
		return false
	}
	afterMsgs, err := o.channel.MessageList(ctx, protocol.ChannelMessageListInput{Id: channelID})
	if err != nil {
		return false
	}
	var lastMidTurn string
	for _, m := range afterMsgs {
		if m.Number <= beforeMaxNum || m.Actor.Kind != protocol.ActorKindBot {
			continue
		}
		if channelMessageAgentID(m) != botID {
			continue
		}
		if m.SendKey != nil && (strings.HasPrefix(*m.SendKey, "ch-perm:") || strings.HasPrefix(*m.SendKey, "ch-cmd:")) {
			continue
		}
		lastMidTurn = m.Text
	}
	return lastMidTurn != "" && normalizeReplyDedup(lastMidTurn) == want
}

func (o *Orchestration) postChannelBatchReply(ctx context.Context, chRow *store.ChannelRow, ag protocol.Agent, batch []channelTurnItem, reply string) {
	last := batch[len(batch)-1]
	var sendKey string
	var replyTo *int64
	switch {
	case last.cron != nil:
		sendKey = fmt.Sprintf("ch-cron-reply:%s:%s:%d", last.cron.Id, ag.Id, o.store.NowMS())
	case last.proactiveKey != "":
		sendKey = fmt.Sprintf("ch-proactive:%s:%s", ag.Id, last.proactiveKey)
	default:
		sendKey = fmt.Sprintf("ch-agent-reply:%s:%s:%s", chRow.ID, ag.Id, last.msg.Id)
		if chRow.Type != protocol.ChannelTypeDirect && len(batch) == 1 && last.msg.Number > 0 {
			n := last.msg.Number
			replyTo = &n
		}
	}
	o.sendChannelAgentMessage(ctx, chRow.ID, ag, reply, replyTo, sendKey)
}

func (o *Orchestration) runChannelBatchTurn(ctx context.Context, laneKey string, chRow *store.ChannelRow, ag protocol.Agent, batch []channelTurnItem) (string, *protocol.ApiError) {
	channelID := chRow.ID
	repoName := o.resolveChannelRepo(ctx, chRow)
	effectiveMachine := o.resolveChannelMachine(ctx, chRow, ag)
	existingSessID := o.agent.FindChannelSession(ctx, channelID, ag.Id, repoName, effectiveMachine)
	cwd := ""
	if effectiveMachine == protocol.LocalMachineId && repoName != "" && o.repo != nil {
		if resolved, ok := o.repo.ResolvePath(repoName); ok {
			cwd = resolved
		}
	}
	chTitle := o.channel.ChannelTitle(ctx, channelID)
	sessID, apiErr := o.agent.EnsureChannelResidentSession(ctx, agent.ChannelResidentSessionSpec{
		ExistingSessionID: existingSessID,
		ChannelID:         channelID,
		ChannelTitle:      chTitle,
		RepoName:          repoName,
		Cwd:               cwd,
		MachineID:         effectiveMachine,
		Agent:             ag,
	})
	if apiErr != nil || sessID == "" {
		return "", apiErr
	}
	disp := o.ensureChannelDispatcher()
	disp.mu.Lock()
	disp.activeSess[laneKey] = sessID
	disp.mu.Unlock()
	defer func() {
		disp.mu.Lock()
		if disp.activeSess[laneKey] == sessID {
			delete(disp.activeSess, laneKey)
		}
		disp.mu.Unlock()
	}()

	prompt, firstBatchNum, attachmentIDs := buildChannelBatchPrompt(batch)
	permMode := o.agent.ChannelSessionPermissionMode(ctx, sessID, repoName, cwd)
	if chRow.PermissionMode != nil && *chRow.PermissionMode != "" {
		permMode = *chRow.PermissionMode
	}
	sysCtx := o.buildChannelTurnSystemContext(ctx, chRow, chTitle, repoName, ag, permMode, firstBatchNum)

	callbacks := &agent.ChannelTurnCallbacks{
		OnPermissionRequest: func(req protocol.SessionPermissionRequest) {
			summary := strings.TrimSpace(req.Summary)
			if summary == "" {
				summary = req.Tool
			}
			notice := fmt.Sprintf("🔐 需要审批工具 `%s`：%s\n回复 `/approve` 允许本次、`/approve always` 始终允许，或 `/deny` 拒绝。", req.Tool, summary)
			sendKey := fmt.Sprintf("ch-perm:%s:%s:%s", channelID, ag.Id, req.RequestId)
			o.sendChannelAgentMessage(context.Background(), channelID, ag, notice, nil, sendKey)
		},
	}
	return o.agent.RunChannelTurnSync(ctx, sessID, ag, prompt, sysCtx, attachmentIDs, callbacks)
}

func buildChannelBatchPrompt(batch []channelTurnItem) (string, int64, []string) {
	var pb strings.Builder
	var firstBatchNum int64
	var attachmentIDs []string
	var attachmentLabels []string
	seenAtt := make(map[string]bool)
	for i, item := range batch {
		if item.msg.Number > 0 && (firstBatchNum == 0 || item.msg.Number < firstBatchNum) {
			firstBatchNum = item.msg.Number
		}
		for _, att := range item.msg.Attachments {
			aid := strings.TrimSpace(att.Id)
			if aid == "" || seenAtt[aid] {
				continue
			}
			seenAtt[aid] = true
			attachmentIDs = append(attachmentIDs, aid)
			label := strings.TrimSpace(att.Name)
			if label == "" {
				label = aid
			}
			if mime := strings.TrimSpace(att.Type); mime != "" {
				label = fmt.Sprintf("%s (%s)", label, mime)
			}
			attachmentLabels = append(attachmentLabels, label)
		}
		if i > 0 && pb.Len() > 0 {
			pb.WriteString("\n\n")
		}
		switch {
		case item.cron != nil:
			dueLabel := core.CronDueText(*item.cron, item.cronMissed)
			fmt.Fprintf(&pb, "[Scheduled Task %q (%s)]:\n%s", item.cron.Name, dueLabel, strings.TrimSpace(item.cron.Text))
		case item.proactiveText != "":
			fmt.Fprintf(&pb, "[%s]:\n%s", item.proactiveTitle, strings.TrimSpace(item.proactiveText))
		default:
			body := strings.TrimSpace(item.msg.Text)
			if body == "" {
				continue
			}
			sender := strings.TrimSpace(item.msg.Name)
			if sender != "" && (len(batch) > 1 || item.msg.Actor.Kind == protocol.ActorKindBot) {
				fmt.Fprintf(&pb, "[%s]: %s", sender, body)
			} else {
				pb.WriteString(body)
			}
		}
	}
	if len(attachmentLabels) > 0 {
		if pb.Len() > 0 {
			pb.WriteString("\n\n")
		}
		fmt.Fprintf(&pb, "[Attached files: %s]", strings.Join(attachmentLabels, ", "))
	}
	return pb.String(), firstBatchNum, attachmentIDs
}

// --- #259: issue.assigned outbox -> bot inbox -> issue session ---

func (o *Orchestration) drainIssueOutbox(ctx context.Context) {
	if o == nil || o.store == nil || o.store.SQL == nil || o.store.SQL.Outbox == nil || o.store.SQL.Inbox == nil {
		return
	}
	for {
		now := o.store.NowMS()
		items, err := o.store.SQL.Outbox.ClaimPendingByTopic(ctx, issueAssignedOutboxTopic, now, 16)
		if err != nil || len(items) == 0 {
			return
		}
		for _, item := range items {
			var p issueAssignedPayload
			if uerr := json.Unmarshal([]byte(item.PayloadJSON), &p); uerr != nil || p.IssueID == "" || p.BotID == "" {
				_ = o.store.SQL.Outbox.Fail(ctx, item.ID, "invalid issue.assigned payload", now)
				continue
			}
			raw, _ := json.Marshal(botInboxPayload{IssueID: p.IssueID, SkipDebounce: true})
			_, inserted, enqErr := o.store.SQL.Inbox.Enqueue(ctx, store.NewInboxItem{
				IdempotencyKey: "issue.inbox:" + item.IdempotencyKey,
				RecipientKind:  store.InboxRecipientBot,
				RecipientID:    p.BotID,
				Kind:           store.InboxEntryIssue,
				SubjectKind:    store.InboxSubjectIssue,
				SubjectID:      p.IssueID,
				SenderKind:     protocol.ActorKindSystem,
				SenderID:       "board",
				SenderName:     "Board",
				Body:           "Assigned issue " + p.IssueID,
				PayloadJSON:    string(raw),
				AvailableAt:    now,
				CreatedAt:      now,
			})
			if enqErr != nil {
				_ = o.store.SQL.Outbox.Reschedule(ctx, item.ID, now+mediaAnnouncementRetryBackoffMS, enqErr.Error())
				continue
			}
			_ = o.store.SQL.Outbox.Complete(ctx, item.ID, now)
			if inserted {
				o.wakeBotLane(p.BotID, store.InboxSubjectIssue, p.IssueID, true)
			}
		}
	}
}

func (o *Orchestration) executeIssueBotBatch(ctx context.Context, laneKey, botID, issueID string, rows []store.InboxRow) {
	ids := inboxRowIDs(rows)
	now := o.store.NowMS()
	ag, ok := o.agent.ResolveChannelAgent(ctx, botID)
	if !ok {
		msg := "bot disabled or not found"
		_ = o.store.SQL.Inbox.SettleBatch(ctx, ids, store.InboxStatusCancelled, &msg, now)
		return
	}
	iss, apiErr := o.issue.Get(ctx, issueID)
	if apiErr != nil || iss.Status.IsClosed() {
		msg := "issue missing or closed"
		_ = o.store.SQL.Inbox.SettleBatch(ctx, ids, store.InboxStatusCancelled, &msg, now)
		return
	}
	sessID := o.ensureIssueBotSession(ctx, iss, ag)
	if sessID == "" {
		o.settleOrRetryBotBatch(ctx, ids, rows[0].Attempts, "failed to create issue session")
		return
	}
	if iss.Status == protocol.IssueStatusTodo {
		_, _ = o.issue.UpdateStatus(ctx, protocol.IssueStatusUpdateInput{Id: iss.Id, Status: protocol.IssueStatusInProgress})
	}
	disp := o.ensureChannelDispatcher()
	disp.mu.Lock()
	disp.activeSess[laneKey] = sessID
	disp.mu.Unlock()
	defer func() {
		disp.mu.Lock()
		if disp.activeSess[laneKey] == sessID {
			delete(disp.activeSess, laneKey)
		}
		disp.mu.Unlock()
	}()
	prompt := o.buildIssueBotPrompt(iss, rows)
	sysCtx := o.buildIssueBotSystemContext(ctx, iss)
	_, runErr := o.agent.RunChannelTurnSync(ctx, sessID, ag, prompt, sysCtx, nil, nil)
	if runErr != nil {
		o.settleOrRetryBotBatch(ctx, ids, rows[0].Attempts, runErr.Message)
		return
	}
	_ = o.store.SQL.Inbox.SettleBatch(ctx, ids, store.InboxStatusDone, nil, o.store.NowMS())
}

func (o *Orchestration) buildIssueBotPrompt(iss protocol.Issue, rows []store.InboxRow) string {
	var comments []string
	for _, r := range rows {
		var p botInboxPayload
		if json.Unmarshal([]byte(r.PayloadJSON), &p) == nil && strings.TrimSpace(p.CommentText) != "" {
			comments = append(comments, strings.TrimSpace(p.CommentText))
		}
	}
	if len(comments) > 0 {
		return fmt.Sprintf("New comment instruction(s) on Issue #%d (%s):\n\n%s", iss.Number, iss.Title, strings.Join(comments, "\n\n"))
	}
	return fmt.Sprintf("You have been assigned Issue #%d: %s\n\n%s", iss.Number, iss.Title, strings.TrimSpace(iss.Description))
}

func (o *Orchestration) buildIssueBotSystemContext(ctx context.Context, iss protocol.Issue) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Issue context: id=%s number=%d title=%q status=%s.", iss.Id, iss.Number, iss.Title, iss.Status)
	if iss.Repo != nil && strings.TrimSpace(*iss.Repo) != "" {
		fmt.Fprintf(&sb, " Repo: %s.", strings.TrimSpace(*iss.Repo))
	}
	if iss.BodyNoteId != "" {
		fmt.Fprintf(&sb, " BodyNoteId: %s.", iss.BodyNoteId)
	}
	if iss.AcceptanceNoteId != nil && *iss.AcceptanceNoteId != "" {
		fmt.Fprintf(&sb, " AcceptanceNoteId: %s.", *iss.AcceptanceNoteId)
	}
	sb.WriteString(" Collaborate via `issue_acceptance_record` (`add_finding`/`check_row`/`attach_compare`), `issue_comment`, and `crew/bots` + `crew/spawn` (permissionMode `bypass` or `plan`; `crew/send` reuses the specialist session).")
	if comments, err := o.issue.CommentList(ctx, iss.Id); err == nil && len(comments) > 0 {
		start := max(0, len(comments)-6)
		sb.WriteString("\nRecent issue comments:\n")
		for _, c := range comments[start:] {
			fmt.Fprintf(&sb, "- [%s:%s]: %s\n", c.Author.Kind, c.Author.Id, truncateRunes(strings.TrimSpace(c.Body), recentChannelMsgMaxRune))
		}
	}
	return sb.String()
}

func (o *Orchestration) ensureIssueBotSession(ctx context.Context, iss protocol.Issue, ag protocol.Agent) string {
	if o.store == nil || o.store.SQL == nil || o.store.SQL.Session == nil {
		return ""
	}
	existing, err := o.store.SQL.Session.ListByOwner(ctx, "issue", iss.Id)
	if err == nil {
		for _, s := range existing {
			if s.Phase.Tag != protocol.PhaseKindClosed && s.Profile != nil && strings.EqualFold(*s.Profile, ag.Id) {
				return s.Id
			}
		}
	}
	machineID := protocol.LocalMachineId
	if iss.MachineId != nil && strings.TrimSpace(*iss.MachineId) != "" {
		machineID = strings.TrimSpace(*iss.MachineId)
	} else if ag.MachineId != nil && strings.TrimSpace(*ag.MachineId) != "" {
		machineID = strings.TrimSpace(*ag.MachineId)
	}
	var cwdPtr *string
	if machineID == protocol.LocalMachineId && iss.Repo != nil && *iss.Repo != "" && o.repo != nil {
		if p, ok := o.repo.ResolvePath(*iss.Repo); ok {
			cwdPtr = &p
		}
	}
	role := protocol.AgentRoleWorker
	mode := protocol.SessionModeExecute
	subj := protocol.SessionSubjectIssue(iss.Id)
	profileID := ag.Id
	sess := protocol.Session{
		Id:         fmt.Sprintf("sess_iss_%s_%s", iss.Id, ag.Id),
		Controller: protocol.SessionControllerIssueBoard,
		Role:       &role,
		Subject:    &subj,
		Mode:       &mode,
		Name:       fmt.Sprintf("%s · #%d %s", ag.Name, iss.Number, core.Cut(iss.Title, 40)),
		Profile:    &profileID,
		Runtime:    agent.NormalizeRuntimeAlias(ag.Runtime),
		Cwd:        cwdPtr,
		Policy:     protocol.ExecutionPolicyDirectCwd(iss.Repo, protocol.SessionPermissionModeAcceptEdits),
		Bindings:   []protocol.ContextRef{},
		HiredAt:    o.store.NowMS(),
		Machine:    &machineID,
		Phase:      protocol.NewPhaseResting(),
	}
	if err := o.store.SQL.Session.Put(ctx, &sess, false); err != nil {
		return ""
	}
	return sess.Id
}

func inboxRowIDs(rows []store.InboxRow) []string {
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids
}

func (o *Orchestration) resolveChannelRepo(ctx context.Context, chRow *store.ChannelRow) string {
	if chRow == nil {
		return ""
	}
	if chRow.Repo != nil && strings.TrimSpace(*chRow.Repo) != "" {
		return strings.TrimSpace(*chRow.Repo)
	}
	if chRow.Type == protocol.ChannelTypeThread && chRow.ParentID != nil && *chRow.ParentID != "" {
		if parentRow, pErr := o.channel.GetChannelRow(ctx, *chRow.ParentID); pErr == nil && parentRow != nil && parentRow.Repo != nil {
			return strings.TrimSpace(*parentRow.Repo)
		}
	}
	return ""
}

func (o *Orchestration) sendChannelAgentMessage(
	ctx context.Context,
	channelID string,
	ag protocol.Agent,
	text string,
	replyTo *int64,
	sendKey string,
) {
	if strings.TrimSpace(text) == "" {
		return
	}
	agentFrom := protocol.ParticipantAgent(ag.Id)
	agentName := strings.TrimSpace(ag.Name)
	if agentName == "" {
		agentName = ag.Id
	}
	agentIDCopy := ag.Id
	_, _ = o.channel.sendAs(ctx, protocol.SayRequest{
		Id:      channelID,
		Text:    text,
		ReplyTo: replyTo,
		SendKey: &sendKey,
	}, agentFrom.String(), protocol.ActorKindBot, agentName, &agentIDCopy)
}

func (o *Orchestration) sendChannelCommandReply(
	ctx context.Context,
	channelID string,
	ag *protocol.Agent,
	text string,
	sendKey string,
) {
	if ag != nil && strings.TrimSpace(ag.Id) != "" {
		o.sendChannelAgentMessage(ctx, channelID, *ag, text, nil, sendKey)
		return
	}
	if strings.TrimSpace(text) == "" || o == nil || o.channel == nil {
		return
	}
	sysFrom := protocol.ParticipantSystem("system")
	_, _ = o.channel.sendAs(ctx, protocol.SayRequest{
		Id:      channelID,
		Text:    text,
		SendKey: &sendKey,
	}, sysFrom.String(), protocol.ActorKindSystem, "VibeValley", nil)
}
