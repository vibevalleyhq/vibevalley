package server

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
	"vibevalley.dev/vibevalley/internal/store"
)

const (
	defaultChannelDebounce  = 600 * time.Millisecond
	maxAgentHandoffHops     = 2
	maxSeenChannelMessages  = 512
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

// channelAgentDispatcher serializes inbound messages per (channelID, agentID) lane,
// coalescing rapid bursts via a configurable debounce window, steering active OAR
// turns live when supported, and enforcing bounded agent-to-agent handoff hops.
type channelAgentDispatcher struct {
	mu              sync.Mutex
	debounce        time.Duration
	pending         map[string][]channelTurnItem
	running         map[string]bool
	activeSess      map[string]string
	pendingPerm     map[string]string // channelID -> pending permission requestID
	pendingPermSess map[string]string // channelID -> sessionID owning pendingPerm
	pendingPermAg   map[string]string // channelID -> agentID owning pendingPerm
	handoffHops     map[string]int    // channelID -> consecutive agent-to-agent handoff hops
	seenMsg         map[string]int64  // (laneKey + "|" + msgID) -> seen timestamp ms
}

func newChannelAgentDispatcher(debounce time.Duration) *channelAgentDispatcher {
	return &channelAgentDispatcher{
		debounce:        debounce,
		pending:         make(map[string][]channelTurnItem),
		running:         make(map[string]bool),
		activeSess:      make(map[string]string),
		pendingPerm:     make(map[string]string),
		pendingPermSess: make(map[string]string),
		pendingPermAg:   make(map[string]string),
		handoffHops:     make(map[string]int),
		seenMsg:         make(map[string]int64),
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

// resolveThreadFollowedAgents implements Raft-style thread following:
// 1. Most recent participating agent (or @mentioned agents) already in the thread;
// 2. Otherwise, the agent who authored or was @mentioned in the thread's root message;
// 3. Otherwise, the parent channel's sole active agent member (when parent has exactly 1 AI teammate).
func (o *Orchestration) resolveThreadFollowedAgents(ctx context.Context, chRow *store.ChannelRow, excludeMsgID protocol.MessageId) []protocol.Agent {
	if o == nil || o.channel == nil || o.agent == nil || chRow == nil {
		return nil
	}
	if msgs, err := o.channel.MessageList(ctx, protocol.ChannelMessageListInput{Id: chRow.ID}); err == nil {
		for _, m := range slices.Backward(msgs) {
			if excludeMsgID != "" && m.Id == excludeMsgID {
				continue
			}
			if m.Actor.Kind == protocol.ActorKindAgent {
				if ag, ok := o.agent.ResolveChannelAgent(ctx, channelMessageAgentID(m)); ok {
					return []protocol.Agent{ag}
				}
			}
			if mentioned := o.agent.ExtractExplicitAgentMentions(ctx, m.Text); len(mentioned) > 0 {
				return mentioned
			}
		}
	}
	if chRow.ParentID != nil && *chRow.ParentID != "" {
		parentID := *chRow.ParentID
		if chRow.RootNumber != nil && *chRow.RootNumber > 0 {
			if parentMsgs, pErr := o.channel.MessageList(ctx, protocol.ChannelMessageListInput{Id: parentID}); pErr == nil {
				for _, pm := range parentMsgs {
					if pm.Number == *chRow.RootNumber {
						if pm.Actor.Kind == protocol.ActorKindAgent {
							if ag, ok := o.agent.ResolveChannelAgent(ctx, channelMessageAgentID(pm)); ok {
								return []protocol.Agent{ag}
							}
						}
						if mentioned := o.agent.ExtractExplicitAgentMentions(ctx, pm.Text); len(mentioned) > 0 {
							return mentioned
						}
						break
					}
				}
			}
		}
		if parentMembers := o.activeEnabledChannelAgents(ctx, parentID); len(parentMembers) == 1 {
			return parentMembers
		}
	}
	return nil
}

func (o *Orchestration) maybeDispatchChannelAgent(ctx context.Context, msg protocol.ChatMessage) {
	if o == nil || o.channel == nil || o.agent == nil || o.store == nil || o.store.Tasks == nil {
		return
	}
	text := strings.TrimSpace(msg.Text)
	if text == "" && len(msg.Attachments) == 0 {
		return
	}
	if msg.Actor.Kind != protocol.ActorKindUser && msg.Actor.Kind != protocol.ActorKindAgent {
		return
	}

	chRow, err := o.channel.GetChannelRow(ctx, msg.Channel)
	if err != nil || chRow == nil {
		return
	}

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

		// 1. Explicit @<agent> mention(s) take priority and automatically pull mentioned teammates into the room.
		if mentioned := o.agent.ExtractExplicitAgentMentions(ctx, text); len(mentioned) > 0 {
			targets = mentioned
			roomID := chRow.ID
			if chRow.Type == protocol.ChannelTypeThread && chRow.ParentID != nil && *chRow.ParentID != "" {
				roomID = *chRow.ParentID
			}
			for _, ag := range mentioned {
				o.channel.EnsureAgentMember(ctx, roomID, ag)
			}
		} else {
			switch chRow.Type {
			case protocol.ChannelTypeDirect:
				// 2. 1-on-1 Direct channels always route directly to the peer teammate.
				if ag, ok := o.resolveDirectChannelAgent(ctx, msg.Channel); ok {
					targets = []protocol.Agent{ag}
				}
			case protocol.ChannelTypeThread:
				// 3. Threads auto-wake followed participating teammates without repeating @mentions.
				targets = o.resolveThreadFollowedAgents(ctx, chRow, msg.Id)
			case protocol.ChannelTypeChannel:
				// 4. Group channels auto-wake when exactly 1 AI teammate is in the room; 0 or >=2 require @mention.
				if members := o.activeEnabledChannelAgents(ctx, chRow.ID); len(members) == 1 {
					targets = members
				}
			}
		}

	case protocol.ActorKindAgent:
		// Controlled peer handoff: agent messages NEVER trigger default/DM fallback and NEVER self-trigger.
		// Only explicit @mentions of distinct sibling agents within maxAgentHandoffHops wake a peer.
		senderAgentID := channelMessageAgentID(msg)
		mentioned := o.agent.ExtractExplicitAgentMentions(ctx, text)
		if len(mentioned) == 0 {
			return
		}
		var peers []protocol.Agent
		for _, ag := range mentioned {
			if senderAgentID != "" && strings.EqualFold(ag.Id, senderAgentID) {
				continue
			}
			peers = append(peers, ag)
		}
		if len(peers) == 0 {
			return
		}
		disp.mu.Lock()
		if disp.handoffHops[msg.Channel] >= maxAgentHandoffHops {
			disp.mu.Unlock()
			return
		}
		disp.handoffHops[msg.Channel]++
		disp.mu.Unlock()
		roomID := chRow.ID
		if chRow.Type == protocol.ChannelTypeThread && chRow.ParentID != nil && *chRow.ParentID != "" {
			roomID = *chRow.ParentID
		}
		for _, ag := range peers {
			o.channel.EnsureAgentMember(ctx, roomID, ag)
		}
		targets = peers
		skipDebounce = true
	}

	if len(targets) == 0 {
		return
	}

	for _, ag := range targets {
		laneKey := msg.Channel + "|" + ag.Id
		if msg.Id != "" && !disp.markSeen(laneKey+"|"+string(msg.Id), o.store.NowMS()) {
			continue
		}
		// Acknowledge receipt immediately with an 👀 reaction on the triggering message.
		agentPID := protocol.ParticipantAgent(ag.Id)
		_, _ = o.channel.ReactionSet(ctx, protocol.ReactionSet{
			Id:    msg.Id,
			Emoji: "👀",
			On:    true,
			From:  &agentPID,
		})
		o.enqueueChannelTurn(msg.Channel, ag, channelTurnItem{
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
	if rest, ok := strings.CutPrefix(msg.From, "agent:"); ok {
		return strings.TrimSpace(rest)
	}
	return ""
}

func (d *channelAgentDispatcher) markSeen(key string, nowMS int64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, exists := d.seenMsg[key]; exists {
		return false
	}
	if len(d.seenMsg) >= maxSeenChannelMessages {
		clear(d.seenMsg)
	}
	d.seenMsg[key] = nowMS
	return true
}

func (o *Orchestration) enqueueChannelTurn(channelID string, targetAgent protocol.Agent, item channelTurnItem) {
	if o == nil || o.store == nil || o.store.Tasks == nil {
		return
	}
	if item.channelID == "" {
		item.channelID = channelID
	}
	if item.cron != nil || item.proactiveText != "" {
		item.skipDebounce = true
	}
	laneKey := channelID + "|" + targetAgent.Id
	disp := o.ensureChannelDispatcher()

	disp.mu.Lock()
	isRunning := disp.running[laneKey]
	activeSessID := disp.activeSess[laneKey]
	disp.mu.Unlock()

	// If an OAR turn is already active on this lane, try live mid-turn steering first
	// for inbound human follow-ups so the running coding agent adapts immediately.
	if isRunning && activeSessID != "" && item.cron == nil && item.proactiveText == "" && item.msg.Actor.Kind == protocol.ActorKindUser {
		steerText := strings.TrimSpace(item.msg.Text)
		if steerText != "" {
			if steered, err := o.agent.SteerChannelSession(context.Background(), activeSessID, steerText); err == nil && steered {
				return
			}
		}
	}

	disp.mu.Lock()
	disp.pending[laneKey] = append(disp.pending[laneKey], item)
	if disp.running[laneKey] {
		disp.mu.Unlock()
		return
	}
	disp.running[laneKey] = true
	disp.mu.Unlock()

	o.store.Tasks.Go("orchestration.channel-agent."+laneKey, func(workerCtx context.Context) {
		o.runChannelAgentLane(workerCtx, laneKey)
	})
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

func (o *Orchestration) runChannelAgentLane(ctx context.Context, laneKey string) {
	disp := o.ensureChannelDispatcher()
	for {
		if ctx.Err() != nil {
			disp.mu.Lock()
			disp.running[laneKey] = false
			disp.mu.Unlock()
			return
		}
		disp.mu.Lock()
		pending := disp.pending[laneKey]
		if len(pending) == 0 {
			disp.running[laneKey] = false
			disp.mu.Unlock()
			return
		}
		waitFor := disp.debounce
		if pending[0].skipDebounce {
			waitFor = 0
		}
		disp.mu.Unlock()

		if waitFor > 0 {
			timer := time.NewTimer(waitFor)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				disp.mu.Lock()
				disp.running[laneKey] = false
				disp.mu.Unlock()
				return
			}
		}

		disp.mu.Lock()
		batch := disp.pending[laneKey]
		if len(batch) == 0 {
			disp.running[laneKey] = false
			disp.mu.Unlock()
			return
		}
		disp.pending[laneKey] = nil
		disp.mu.Unlock()

		o.executeChannelAgentBatch(ctx, laneKey, batch)
	}
}

func (o *Orchestration) executeChannelAgentBatch(ctx context.Context, laneKey string, batch []channelTurnItem) {
	if len(batch) == 0 {
		return
	}
	last := batch[len(batch)-1]
	channelID := last.channelID
	if channelID == "" {
		channelID = last.msg.Channel
	}
	ag := last.targetAgent

	chRow, err := o.channel.GetChannelRow(ctx, channelID)
	if err != nil || chRow == nil {
		return
	}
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
	sessID, apiErr := o.agent.EnsureChannelResidentSession(ctx, svcagent.ChannelResidentSessionSpec{
		ExistingSessionID: existingSessID,
		ChannelID:         channelID,
		ChannelTitle:      chTitle,
		RepoName:          repoName,
		Cwd:               cwd,
		MachineID:         effectiveMachine,
		Agent:             ag,
	})
	if apiErr != nil || sessID == "" {
		return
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
		if disp.pendingPermSess[channelID] == sessID {
			delete(disp.pendingPerm, channelID)
			delete(disp.pendingPermSess, channelID)
			delete(disp.pendingPermAg, channelID)
		}
		disp.mu.Unlock()
	}()

	// Build clean, factual prompt covering human messages, attachments, peer handoffs, scheduled crons, and proactive heartbeats.
	var promptBuilder strings.Builder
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
		if i > 0 && promptBuilder.Len() > 0 {
			promptBuilder.WriteString("\n\n")
		}
		switch {
		case item.cron != nil:
			dueLabel := core.CronDueText(*item.cron, item.cronMissed)
			fmt.Fprintf(&promptBuilder, "[Scheduled Task %q (%s)]:\n%s", item.cron.Name, dueLabel, strings.TrimSpace(item.cron.Text))
		case item.proactiveText != "":
			fmt.Fprintf(&promptBuilder, "[%s]:\n%s", item.proactiveTitle, strings.TrimSpace(item.proactiveText))
		default:
			body := strings.TrimSpace(item.msg.Text)
			if body == "" {
				continue
			}
			sender := strings.TrimSpace(item.msg.Name)
			if sender != "" && (len(batch) > 1 || item.msg.Actor.Kind == protocol.ActorKindAgent) {
				fmt.Fprintf(&promptBuilder, "[%s]: %s", sender, body)
			} else {
				promptBuilder.WriteString(body)
			}
		}
	}
	if len(attachmentLabels) > 0 {
		if promptBuilder.Len() > 0 {
			promptBuilder.WriteString("\n\n")
		}
		fmt.Fprintf(&promptBuilder, "[Attached files: %s]", strings.Join(attachmentLabels, ", "))
	}

	permMode := o.agent.ChannelSessionPermissionMode(ctx, sessID, cwd)
	sysCtx := o.buildChannelTurnSystemContext(ctx, chRow, chTitle, repoName, ag, permMode, firstBatchNum)

	// Snapshot latest message number before running turn so we don't double-post if the agent called MCP channel_send itself.
	var beforeMaxNum int64
	if beforeRow, _ := o.channel.GetChannelRow(ctx, channelID); beforeRow != nil && beforeRow.LastNumber != nil {
		beforeMaxNum = *beforeRow.LastNumber
	}

	callbacks := &svcagent.ChannelTurnCallbacks{
		OnPermissionRequest: func(req protocol.SessionPermissionRequest) {
			disp.mu.Lock()
			disp.pendingPerm[channelID] = req.RequestId
			disp.pendingPermSess[channelID] = sessID
			disp.pendingPermAg[channelID] = ag.Id
			disp.mu.Unlock()
			summary := strings.TrimSpace(req.Summary)
			if summary == "" {
				summary = req.Tool
			}
			notice := fmt.Sprintf("🔐 需要审批工具 `%s`：%s\n回复 `/approve` 允许本次、`/approve always` 始终允许，或 `/deny` 拒绝。", req.Tool, summary)
			sendKey := fmt.Sprintf("ch-perm:%s:%s:%s", channelID, ag.Id, req.RequestId)
			o.sendChannelAgentMessage(context.Background(), channelID, ag, notice, nil, sendKey)
		},
	}

	reply, runErr := o.agent.RunChannelTurn(ctx, svcagent.ChannelTurnRequest{
		SessionID:     sessID,
		Agent:         ag,
		Prompt:        promptBuilder.String(),
		SystemContext: sysCtx,
		AttachmentIDs: attachmentIDs,
		Callbacks:     callbacks,
	})
	if runErr != nil || strings.TrimSpace(reply) == "" {
		return
	}

	// Check if this agent already posted directly into channelID via MCP channel_send during the turn.
	// Ignore server-generated permission prompts (ch-perm:*) and slash command acks (ch-cmd:*).
	if afterMsgs, mErr := o.channel.MessageList(ctx, protocol.ChannelMessageListInput{Id: channelID}); mErr == nil {
		for _, m := range afterMsgs {
			if m.Number > beforeMaxNum && m.Actor.Kind == protocol.ActorKindAgent && (m.From == "agent:"+ag.Id || (m.Agent != nil && *m.Agent == ag.Id)) {
				if m.SendKey != nil && (strings.HasPrefix(*m.SendKey, "ch-perm:") || strings.HasPrefix(*m.SendKey, "ch-cmd:")) {
					continue
				}
				return
			}
		}
	}

	var sendKey string
	var replyTo *int64
	switch {
	case last.cron != nil:
		sendKey = fmt.Sprintf("ch-cron-reply:%s:%s:%d", last.cron.Id, ag.Id, o.store.NowMS())
	case last.proactiveKey != "":
		sendKey = fmt.Sprintf("ch-proactive:%s:%s", ag.Id, last.proactiveKey)
	default:
		sendKey = fmt.Sprintf("ch-agent-reply:%s:%s:%s", channelID, ag.Id, last.msg.Id)
		if chRow.Type != protocol.ChannelTypeDirect && len(batch) == 1 && last.msg.Number > 0 {
			n := last.msg.Number
			replyTo = &n
		}
	}
	o.sendChannelAgentMessage(ctx, channelID, ag, strings.TrimSpace(reply), replyTo, sendKey)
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
	_, _ = o.channel.Send(ctx, protocol.SayRequest{
		Id:       channelID,
		Text:     text,
		From:     &agentFrom,
		FromName: &agentName,
		Agent:    &agentIDCopy,
		ReplyTo:  replyTo,
		SendKey:  &sendKey,
	})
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
	sysFrom := protocol.ParticipantId{Kind: protocol.ParticipantKindAgent, ID: "system"}
	sysName := "VibeValley"
	_, _ = o.channel.Send(ctx, protocol.SayRequest{
		Id:       channelID,
		Text:     text,
		From:     &sysFrom,
		FromName: &sysName,
		SendKey:  &sendKey,
	})
}

func (o *Orchestration) buildChannelTurnSystemContext(
	ctx context.Context,
	chRow *store.ChannelRow,
	chTitle, repoName string,
	ag protocol.Agent,
	permMode protocol.SessionPermissionMode,
	beforeMsgNum int64,
) string {
	channelID := ""
	if chRow != nil {
		channelID = chRow.ID
	}
	nowLocal := time.UnixMilli(o.store.NowMS()).Local().Format("2006-01-02 15:04 -0700")
	var sb strings.Builder
	fmt.Fprintf(&sb, "Channel context: #%s (channel_id=%s). Current local time: %s. Active permission mode: %s.", chTitle, channelID, nowLocal, permMode)
	if repoName != "" {
		fmt.Fprintf(&sb, " Linked repository: %s.", repoName)
	}
	sb.WriteString(" VibeValley MCP tools (issue_*, note_*, channel_*, cron_list, cron_create, cron_update, cron_delete, memory_list, memory_save, memory_delete) are available.")
	sb.WriteString(" For long tasks you may call channel_send mid-turn for brief progress updates; otherwise your final reply is posted automatically.")

	if chRow != nil && chRow.Type == protocol.ChannelTypeThread && chRow.ParentID != nil && *chRow.ParentID != "" && chRow.RootNumber != nil && *chRow.RootNumber > 0 {
		if parentMsgs, pErr := o.channel.MessageList(ctx, protocol.ChannelMessageListInput{Id: *chRow.ParentID}); pErr == nil {
			for _, pm := range parentMsgs {
				if pm.Number == *chRow.RootNumber {
					who := strings.TrimSpace(pm.Name)
					if who == "" {
						who = pm.From
					}
					if rootText := strings.TrimSpace(pm.Text); rootText != "" {
						fmt.Fprintf(&sb, "\nThread root message (#%d by %s): %s", pm.Number, who, truncateRunes(rootText, recentChannelMsgMaxRune))
					}
					break
				}
			}
		}
	}

	// Surface available sibling teammates so the bot can @mention peers for transparent in-channel handoffs.
	var peers []string
	for _, other := range o.agent.List(ctx) {
		if !other.Enabled || strings.EqualFold(other.Id, ag.Id) {
			continue
		}
		handle := strings.TrimSpace(other.Code)
		if handle == "" {
			handle = other.Id
		}
		if name := strings.TrimSpace(other.Name); name != "" && !strings.EqualFold(name, handle) {
			peers = append(peers, fmt.Sprintf("@%s (%s)", handle, name))
		} else {
			peers = append(peers, "@"+handle)
		}
		if len(peers) >= 12 {
			break
		}
	}
	if len(peers) > 0 {
		sb.WriteString("\nWorkspace teammates (you may @mention a peer to hand off work in this channel): ")
		sb.WriteString(strings.Join(peers, ", "))
	}

	var repoPtr *string
	if repoName != "" {
		repoPtr = &repoName
	}
	if recall, rErr := o.agent.MemoryRecall(ctx, protocol.MemoryRecallInput{Agent: ag.Id, Repo: repoPtr}); rErr == nil && len(recall.Lines) > 0 {
		maxLines := min(len(recall.Lines), 12)
		sb.WriteString("\nLong-term memories:\n")
		sb.WriteString(strings.Join(recall.Lines[:maxLines], "\n"))
	}

	// Include recent channel transcript prior to this batch so newly woken or @mentioned agents have context.
	if msgs, mErr := o.channel.MessageList(ctx, protocol.ChannelMessageListInput{Id: channelID}); mErr == nil && len(msgs) > 0 {
		var prior []protocol.ChatMessage
		for _, m := range msgs {
			if beforeMsgNum > 0 && m.Number >= beforeMsgNum {
				continue
			}
			if strings.TrimSpace(m.Text) == "" {
				continue
			}
			prior = append(prior, m)
		}
		if len(prior) > recentChannelContextMax {
			prior = prior[len(prior)-recentChannelContextMax:]
		}
		if len(prior) > 0 {
			sb.WriteString("\nRecent channel transcript:\n")
			for _, m := range prior {
				who := strings.TrimSpace(m.Name)
				if who == "" {
					who = m.From
				}
				fmt.Fprintf(&sb, "- [%s]: %s\n", who, truncateRunes(strings.TrimSpace(m.Text), recentChannelMsgMaxRune))
			}
		}
	}
	return sb.String()
}

func truncateRunes(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

type channelBotCmdCtx struct {
	channelID string
	disp      *channelAgentDispatcher
	ag        protocol.Agent
	hasAg     bool
	agPtr     *protocol.Agent
	sendKey   string
	repoName  string
	machineID string
	cwd       string
}

func buildChannelBotCmdCtx(ctx context.Context, o *Orchestration, chRow *store.ChannelRow, msg protocol.ChatMessage, text string) *channelBotCmdCtx {
	channelID := chRow.ID
	ag, hasAg := o.resolveChannelCommandBot(ctx, chRow, text)
	var agPtr *protocol.Agent
	sendKey := fmt.Sprintf("ch-cmd:%s:%s", channelID, msg.Id)
	if hasAg {
		cp := ag
		agPtr = &cp
		sendKey = fmt.Sprintf("ch-cmd:%s:%s:%s", channelID, ag.Id, msg.Id)
	}
	repoName := o.resolveChannelRepo(ctx, chRow)
	machineID := o.resolveChannelMachine(ctx, chRow, ag)
	cwd := ""
	if machineID == protocol.LocalMachineId && repoName != "" && o.repo != nil {
		if resolved, ok := o.repo.ResolvePath(repoName); ok {
			cwd = resolved
		}
	}
	return &channelBotCmdCtx{
		channelID: channelID,
		disp:      o.ensureChannelDispatcher(),
		ag:        ag,
		hasAg:     hasAg,
		agPtr:     agPtr,
		sendKey:   sendKey,
		repoName:  repoName,
		machineID: machineID,
		cwd:       cwd,
	}
}

func (o *Orchestration) tryHandleChannelBotCommand(
	ctx context.Context,
	chRow *store.ChannelRow,
	msg protocol.ChatMessage,
) bool {
	text := strings.TrimSpace(msg.Text)
	if rest, ok := strings.CutPrefix(text, "!"); ok {
		bashCmd := strings.TrimSpace(rest)
		if bashCmd == "" {
			return false
		}
		return o.handleChannelMachineBashCommand(ctx, chRow, msg, bashCmd)
	}
	if !strings.HasPrefix(text, "/") {
		return false
	}
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return false
	}
	cmd := strings.ToLower(fields[0])
	switch cmd {
	case "/machine":
		return o.handleChannelMachineCommand(ctx, chRow, msg, fields[1:])
	case "/bash":
		bashCmd := strings.TrimSpace(text[len(fields[0]):])
		if bashCmd == "" {
			return false
		}
		return o.handleChannelMachineBashCommand(ctx, chRow, msg, bashCmd)
	case "/status", "/stop", "/reset", "/new", "/mode", "/approve", "/deny":
	default:
		return false
	}

	cc := buildChannelBotCmdCtx(ctx, o, chRow, msg, text)
	switch cmd {
	case "/status":
		handleChannelBotStatusCmd(ctx, o, cc)
	case "/stop":
		handleChannelBotStopCmd(ctx, o, cc)
	case "/reset", "/new":
		handleChannelBotResetCmd(ctx, o, cc, text)
	case "/mode":
		handleChannelBotModeCmd(ctx, o, cc, fields[1:])
	case "/approve", "/deny":
		handleChannelBotPermCmd(ctx, o, cc, cmd, fields[1:])
	default:
		return false
	}
	return true
}

func handleChannelBotStatusCmd(ctx context.Context, o *Orchestration, cc *channelBotCmdCtx) {
	if !cc.hasAg {
		o.sendChannelCommandReply(ctx, cc.channelID, nil, "当前频道暂无 AI 队友成员，请先在频道中添加队友或输入 `@队友` 点名。", cc.sendKey)
		return
	}
	laneKey := cc.channelID + "|" + cc.ag.Id
	existingSessID := o.agent.FindChannelSession(ctx, cc.channelID, cc.ag.Id, cc.repoName, cc.machineID)
	mode := o.agent.ChannelSessionPermissionMode(ctx, existingSessID, cc.cwd)
	state := "idle"
	cc.disp.mu.Lock()
	if cc.disp.running[laneKey] {
		state = "working"
	}
	activeID := cc.disp.activeSess[laneKey]
	pendingCount := len(cc.disp.pending[laneKey])
	cc.disp.mu.Unlock()
	if activeID == "" {
		activeID = existingSessID
	}
	if o.agent.ChannelSessionActive(activeID) {
		state = "working"
	}
	repoLabel := cc.repoName
	if repoLabel == "" {
		repoLabel = "未绑定"
	}
	sessLabel := activeID
	if sessLabel == "" {
		sessLabel = "未启动"
	}
	reply := fmt.Sprintf("Bot 状态：%s（runtime: %s · 机器：%s）· 状态：%s · 权限：%s · 仓库：%s · 排队：%d · 会话：%s",
		cc.ag.Name, cc.ag.Runtime, cc.machineID, state, mode, repoLabel, pendingCount, sessLabel)
	o.sendChannelAgentMessage(ctx, cc.channelID, cc.ag, reply, nil, cc.sendKey)
}

func clearChannelPendingLocked(disp *channelAgentDispatcher, channelID string) {
	prefix := channelID + "|"
	for k := range disp.pending {
		if strings.HasPrefix(k, prefix) {
			delete(disp.pending, k)
		}
	}
	delete(disp.pendingPerm, channelID)
	delete(disp.pendingPermSess, channelID)
	delete(disp.pendingPermAg, channelID)
}

func handleChannelBotStopCmd(ctx context.Context, o *Orchestration, cc *channelBotCmdCtx) {
	prefix := cc.channelID + "|"
	var activeIDs []string
	cc.disp.mu.Lock()
	clearChannelPendingLocked(cc.disp, cc.channelID)
	for k, sid := range cc.disp.activeSess {
		if strings.HasPrefix(k, prefix) && sid != "" {
			activeIDs = append(activeIDs, sid)
		}
	}
	cc.disp.mu.Unlock()
	for _, sid := range activeIDs {
		_ = o.agent.StopChannelSession(ctx, sid)
	}
	o.sendChannelCommandReply(ctx, cc.channelID, cc.agPtr, "已中断当前执行并清空等待队列。", cc.sendKey)
}

func handleChannelBotResetCmd(ctx context.Context, o *Orchestration, cc *channelBotCmdCtx, text string) {
	var explicitAg string
	if mentioned := o.agent.ExtractExplicitAgentMentions(ctx, text); len(mentioned) == 1 {
		explicitAg = mentioned[0].Id
	}
	cc.disp.mu.Lock()
	clearChannelPendingLocked(cc.disp, cc.channelID)
	cc.disp.handoffHops[cc.channelID] = 0
	cc.disp.mu.Unlock()
	o.agent.ResetChannelSessionsForChannel(ctx, cc.channelID, explicitAg)
	o.sendChannelCommandReply(ctx, cc.channelID, cc.agPtr, "已重置当前频道会话上下文，下一条消息将开启全新会话。", cc.sendKey)
}

func handleChannelBotModeCmd(ctx context.Context, o *Orchestration, cc *channelBotCmdCtx, args []string) {
	if !cc.hasAg {
		o.sendChannelCommandReply(ctx, cc.channelID, nil, "当前频道暂无 AI 队友成员，请先在频道中添加队友或使用 `/mode <plan|edits|ask|bypass> @队友`。", cc.sendKey)
		return
	}
	existingSessID := o.agent.FindChannelSession(ctx, cc.channelID, cc.ag.Id, cc.repoName, cc.machineID)
	var modeArg string
	for _, f := range args {
		if !strings.HasPrefix(f, "@") {
			modeArg = f
			break
		}
	}
	if modeArg == "" {
		cur := o.agent.ChannelSessionPermissionMode(ctx, existingSessID, cc.cwd)
		o.sendChannelAgentMessage(ctx, cc.channelID, cc.ag, fmt.Sprintf("当前权限模式：%s。用法：`/mode plan|edits|ask|bypass`", cur), nil, cc.sendKey)
		return
	}
	mode, ok := parseChannelPermissionMode(modeArg)
	if !ok {
		o.sendChannelAgentMessage(ctx, cc.channelID, cc.ag, "无效权限模式，支持：`plan`、`edits`（`acceptEdits`）、`ask`、`bypass`。", nil, cc.sendKey)
		return
	}
	chTitle := o.channel.ChannelTitle(ctx, cc.channelID)
	sessID, apiErr := o.agent.EnsureChannelResidentSession(ctx, svcagent.ChannelResidentSessionSpec{
		ExistingSessionID: existingSessID,
		ChannelID:         cc.channelID,
		ChannelTitle:      chTitle,
		RepoName:          cc.repoName,
		Cwd:               cc.cwd,
		MachineID:         cc.machineID,
		Agent:             cc.ag,
	})
	if apiErr != nil || sessID == "" {
		o.sendChannelAgentMessage(ctx, cc.channelID, cc.ag, "切换权限模式失败：无法初始化频道会话。", nil, cc.sendKey)
		return
	}
	if setErr := o.agent.SetChannelSessionPermissionMode(ctx, sessID, mode); setErr != nil {
		o.sendChannelAgentMessage(ctx, cc.channelID, cc.ag, "切换权限模式失败："+setErr.Message, nil, cc.sendKey)
		return
	}
	o.sendChannelAgentMessage(ctx, cc.channelID, cc.ag, fmt.Sprintf("已将当前频道权限模式切换为 `%s`。", mode), nil, cc.sendKey)
}

func handleChannelBotPermCmd(ctx context.Context, o *Orchestration, cc *channelBotCmdCtx, cmd string, args []string) {
	cc.disp.mu.Lock()
	reqID := cc.disp.pendingPerm[cc.channelID]
	sessID := cc.disp.pendingPermSess[cc.channelID]
	permAgID := cc.disp.pendingPermAg[cc.channelID]
	cc.disp.mu.Unlock()
	agPtr := cc.agPtr
	if permAgID != "" {
		if resolved, ok := o.agent.ResolveChannelAgent(ctx, permAgID); ok {
			cp := resolved
			agPtr = &cp
		}
	}
	if reqID == "" || sessID == "" {
		o.sendChannelCommandReply(ctx, cc.channelID, agPtr, "当前没有待审批的工具权限请求。", cc.sendKey)
		return
	}
	decision, reason := parseChannelPermDecision(cmd, args)
	if apiErr := o.agent.SessionRespondPermission(ctx, protocol.SessionRespondPermissionInput{
		Id:        sessID,
		RequestId: reqID,
		Decision:  decision,
		Message:   reason,
	}); apiErr != nil {
		o.sendChannelCommandReply(ctx, cc.channelID, agPtr, "提交审批结果失败："+apiErr.Message, cc.sendKey)
		return
	}
	cc.disp.mu.Lock()
	if cc.disp.pendingPerm[cc.channelID] == reqID {
		delete(cc.disp.pendingPerm, cc.channelID)
		delete(cc.disp.pendingPermSess, cc.channelID)
		delete(cc.disp.pendingPermAg, cc.channelID)
	}
	cc.disp.mu.Unlock()
	if cmd == "/deny" {
		o.sendChannelCommandReply(ctx, cc.channelID, agPtr, "已拒绝该工具权限请求。", cc.sendKey)
		return
	}
	o.sendChannelCommandReply(ctx, cc.channelID, agPtr, fmt.Sprintf("已批准该工具权限请求（%s）。", decision), cc.sendKey)
}

func parseChannelPermDecision(cmd string, args []string) (protocol.SessionPermissionDecision, *string) {
	if cmd == "/deny" {
		var reason *string
		if len(args) > 0 {
			r := strings.Join(args, " ")
			reason = &r
		}
		return protocol.SessionPermissionDecisionDeny, reason
	}
	if len(args) > 0 && strings.EqualFold(args[0], "always") {
		return protocol.SessionPermissionDecisionAllowAlways, nil
	}
	return protocol.SessionPermissionDecisionAllowOnce, nil
}

func (o *Orchestration) resolveChannelCommandBot(
	ctx context.Context,
	chRow *store.ChannelRow,
	text string,
) (protocol.Agent, bool) {
	if o == nil || o.agent == nil || chRow == nil {
		return protocol.Agent{}, false
	}
	if mentioned := o.agent.ExtractExplicitAgentMentions(ctx, text); len(mentioned) > 0 {
		return mentioned[0], true
	}
	disp := o.ensureChannelDispatcher()
	disp.mu.Lock()
	permAg := disp.pendingPermAg[chRow.ID]
	var runningAg string
	prefix := chRow.ID + "|"
	for k, r := range disp.running {
		if r && strings.HasPrefix(k, prefix) {
			runningAg = strings.TrimPrefix(k, prefix)
			break
		}
	}
	disp.mu.Unlock()
	if permAg != "" {
		if ag, ok := o.agent.ResolveChannelAgent(ctx, permAg); ok {
			return ag, true
		}
	}
	if runningAg != "" {
		if ag, ok := o.agent.ResolveChannelAgent(ctx, runningAg); ok {
			return ag, true
		}
	}
	switch chRow.Type {
	case protocol.ChannelTypeDirect:
		return o.resolveDirectChannelAgent(ctx, chRow.ID)
	case protocol.ChannelTypeThread:
		if followed := o.resolveThreadFollowedAgents(ctx, chRow, ""); len(followed) > 0 {
			return followed[0], true
		}
		if chRow.ParentID != nil && *chRow.ParentID != "" {
			if parentMembers := o.activeEnabledChannelAgents(ctx, *chRow.ParentID); len(parentMembers) > 0 {
				return parentMembers[0], true
			}
		}
	case protocol.ChannelTypeChannel:
		if members := o.activeEnabledChannelAgents(ctx, chRow.ID); len(members) > 0 {
			return members[0], true
		}
	}
	return protocol.Agent{}, false
}

func parseChannelPermissionMode(raw string) (protocol.SessionPermissionMode, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "plan":
		return protocol.SessionPermissionModePlan, true
	case "edits", "acceptedits", "accept_edits":
		return protocol.SessionPermissionModeAcceptEdits, true
	case "ask":
		return protocol.SessionPermissionModeAsk, true
	case "bypass":
		return protocol.SessionPermissionModeBypass, true
	default:
		return "", false
	}
}

func (o *Orchestration) resolveChannelMachine(ctx context.Context, chRow *store.ChannelRow, ag protocol.Agent) string {
	if o != nil && o.channel != nil && chRow != nil {
		if mid := o.channel.ChannelMachine(ctx, chRow.ID); mid != "" {
			return mid
		}
		if chRow.Type == protocol.ChannelTypeThread && chRow.ParentID != nil && *chRow.ParentID != "" {
			if mid := o.channel.ChannelMachine(ctx, *chRow.ParentID); mid != "" {
				return mid
			}
		}
	}
	if ag.MachineId != nil && strings.TrimSpace(*ag.MachineId) != "" {
		return strings.TrimSpace(*ag.MachineId)
	}
	return protocol.LocalMachineId
}

func (o *Orchestration) resolveMachineCommandResponder(ctx context.Context, chRow *store.ChannelRow, text string) *protocol.Agent {
	if ag, ok := o.resolveChannelCommandBot(ctx, chRow, text); ok {
		return &ag
	}
	if o != nil && o.agent != nil {
		if ag, ok := o.agent.FirstEnabledAgent(ctx); ok {
			return &ag
		}
	}
	return nil
}

func (o *Orchestration) handleChannelMachineCommand(
	ctx context.Context,
	chRow *store.ChannelRow,
	msg protocol.ChatMessage,
	args []string,
) bool {
	if o == nil || o.channel == nil || o.agent == nil || chRow == nil {
		return false
	}
	agPtr := o.resolveMachineCommandResponder(ctx, chRow, msg.Text)
	var agVal protocol.Agent
	if agPtr != nil {
		agVal = *agPtr
	}
	channelID := chRow.ID
	sendKey := fmt.Sprintf("ch-machine:%s:%s", channelID, msg.Id)
	machines := o.agent.MachineList(ctx)
	curMachine := o.resolveChannelMachine(ctx, chRow, agVal)

	if len(args) == 0 {
		var lines []string
		lines = append(lines, fmt.Sprintf("当前频道执行机：`%s`", curMachine))
		for _, m := range machines {
			marker := " "
			if m.Id == curMachine {
				marker = "*"
			}
			plat := string(protocol.MachinePlatformOther)
			if m.Platform != nil {
				plat = string(*m.Platform)
			}
			status := string(protocol.MachineStatusOffline)
			if m.Status != nil {
				status = string(*m.Status)
			} else if m.Online {
				status = string(protocol.MachineStatusOnline)
			}
			lines = append(lines, fmt.Sprintf("- [%s] `%s` (%s · %s · %s · %d runtimes)",
				marker, m.Id, m.Name, plat, status, len(m.Runtimes)))
		}
		lines = append(lines, "切换机器：`/machine <id|name>` · 直跑命令：`!<cmd>` 或 `/bash <cmd>`")
		o.sendChannelCommandReply(ctx, channelID, agPtr, strings.Join(lines, "\n"), sendKey)
		return true
	}

	target := strings.TrimSpace(strings.Join(args, " "))
	var matched *protocol.Machine
	for i := range machines {
		m := machines[i]
		if strings.EqualFold(m.Id, target) || strings.EqualFold(m.Name, target) {
			cp := m
			matched = &cp
			break
		}
	}
	if matched == nil {
		o.sendChannelCommandReply(ctx, channelID, agPtr,
			fmt.Sprintf("未找到机器 `%s`。发送 `/machine` 查看当前已注册机器列表。", target), sendKey)
		return true
	}
	if err := o.channel.SetChannelMachine(ctx, channelID, matched.Id); err != nil {
		o.sendChannelCommandReply(ctx, channelID, agPtr, "切换机器失败："+err.Error(), sendKey)
		return true
	}
	// Reset channel sessions so subsequent prompts open on the newly selected machine.
	o.agent.ResetChannelSessionsForChannel(ctx, channelID, "")
	status := string(protocol.MachineStatusOffline)
	if matched.Status != nil {
		status = string(*matched.Status)
	} else if matched.Online {
		status = string(protocol.MachineStatusOnline)
	}
	o.sendChannelCommandReply(ctx, channelID, agPtr,
		fmt.Sprintf("已切换当前频道执行机为 `%s`（%s · %s）。后续提示词与 `!<cmd>` 将在该机器执行。", matched.Id, matched.Name, status),
		sendKey)
	return true
}

func (o *Orchestration) handleChannelMachineBashCommand(
	ctx context.Context,
	chRow *store.ChannelRow,
	msg protocol.ChatMessage,
	bashCmd string,
) bool {
	if o == nil || o.channel == nil || o.agent == nil || o.store == nil || o.store.Tasks == nil || chRow == nil {
		return false
	}
	agPtr := o.resolveMachineCommandResponder(ctx, chRow, msg.Text)
	var agVal protocol.Agent
	if agPtr != nil {
		agVal = *agPtr
	}
	channelID := chRow.ID
	machineID := o.resolveChannelMachine(ctx, chRow, agVal)
	sendKey := fmt.Sprintf("ch-bash:%s:%s", channelID, msg.Id)

	var cwdPtr *string
	if machineID == protocol.LocalMachineId {
		repoName := o.resolveChannelRepo(ctx, chRow)
		if repoName != "" && o.repo != nil {
			if resolved, ok := o.repo.ResolvePath(repoName); ok && resolved != "" {
				cwdPtr = &resolved
			}
		}
	}

	reactID := "system"
	if agPtr != nil && strings.TrimSpace(agPtr.Id) != "" {
		reactID = agPtr.Id
	}
	agentPID := protocol.ParticipantAgent(reactID)
	_, _ = o.channel.ReactionSet(ctx, protocol.ReactionSet{
		Id:    msg.Id,
		Emoji: "👀",
		On:    true,
		From:  &agentPID,
	})

	o.store.Tasks.Go("orchestration.channel-bash."+channelID, func(runCtx context.Context) {
		res, apiErr := o.agent.MachineExec(runCtx, protocol.MachineExecInput{
			MachineId: machineID,
			Command:   bashCmd,
			Cwd:       cwdPtr,
		})
		if apiErr != nil {
			o.sendChannelCommandReply(runCtx, channelID, agPtr,
				fmt.Sprintf("在机器 `%s` 执行失败：%s", machineID, apiErr.Message), sendKey)
			return
		}
		out := svcagent.FormatMachineExecOutput(res)
		statusText := fmt.Sprintf("exit %d", res.ExitCode)
		if res.TimedOut {
			statusText = "timeout"
		}
		reply := fmt.Sprintf("`%s` $ `%s` (%s · %dms)\n```text\n%s\n```",
			res.MachineId, res.Command, statusText, res.DurationMs, out)
		o.sendChannelCommandReply(runCtx, channelID, agPtr, reply, sendKey)
	})
	return true
}

const (
	heartbeatIntervalMS   int64 = int64(30 * time.Minute / time.Millisecond)
	heartbeatQuietStartHr       = 23
	heartbeatQuietEndHr         = 8
)

// RunDueCrons evaluates all enabled cron schedules against the server clock,
// atomically claims each due cron, and dispatches a proactive bot turn on the
// target channel's serialized agent lane. Returns the number of crons dispatched.
func (o *Orchestration) RunDueCrons(ctx context.Context) int {
	if o == nil || o.cron == nil || o.channel == nil || o.agent == nil || o.store == nil || o.store.Tasks == nil {
		return 0
	}
	now := o.store.NowMS()
	all := o.cron.List(ctx)
	due := core.DueCrons(all, now)
	if len(due) == 0 {
		return 0
	}
	dispatched := 0
	for _, c := range due {
		missed := core.IsCronMissed(c, now)
		updated, ran, err := o.cron.MarkRan(ctx, c.Id, now)
		if err != nil || !ran {
			continue
		}
		targetChannel := strings.TrimSpace(updated.Channel)
		if targetChannel == "" {
			targetChannel = o.channel.DefaultChannelID(ctx)
		}
		ag, ok := o.resolveBotForChannel(ctx, targetChannel, updated.Agent)
		if !ok {
			continue
		}
		cronCopy := updated
		o.enqueueChannelTurn(targetChannel, ag, channelTurnItem{
			channelID:   targetChannel,
			targetAgent: ag,
			cron:        &cronCopy,
			cronMissed:  missed,
		})
		dispatched++
	}
	return dispatched
}

func (o *Orchestration) resolveBotForChannel(ctx context.Context, channelID string, explicitAgent *string) (protocol.Agent, bool) {
	if explicitAgent != nil && strings.TrimSpace(*explicitAgent) != "" {
		if ag, ok := o.agent.ResolveChannelAgent(ctx, strings.TrimSpace(*explicitAgent)); ok {
			return ag, true
		}
	}
	if chRow, err := o.channel.GetChannelRow(ctx, channelID); err == nil && chRow != nil {
		switch chRow.Type {
		case protocol.ChannelTypeDirect:
			if ag, ok := o.resolveDirectChannelAgent(ctx, channelID); ok {
				return ag, true
			}
		case protocol.ChannelTypeThread:
			if followed := o.resolveThreadFollowedAgents(ctx, chRow, ""); len(followed) > 0 {
				return followed[0], true
			}
		default:
			if members := o.activeEnabledChannelAgents(ctx, channelID); len(members) > 0 {
				return members[0], true
			}
		}
	}
	return o.agent.FirstEnabledAgent(ctx)
}

// maybeRunHeartbeat performs a zero-token local pre-check every heartbeatIntervalMS
// (skipping local quiet hours). Only when actionable board items exist (e.g. an issue
// newly asking a question or with a failed run) does it wake Vivian to post a concise update.
func (o *Orchestration) maybeRunHeartbeat(ctx context.Context, now int64) {
	if o == nil || o.issue == nil || o.channel == nil || o.agent == nil || o.store == nil || o.store.Tasks == nil {
		return
	}
	last := o.lastHeartbeatAtMS.Load()
	if last != 0 && now-last < heartbeatIntervalMS {
		return
	}
	localHr := time.UnixMilli(now).Local().Hour()
	if localHr >= heartbeatQuietStartHr || localHr < heartbeatQuietEndHr {
		return
	}
	if !o.lastHeartbeatAtMS.CompareAndSwap(last, now) {
		return
	}
	items := o.collectHeartbeatAlerts(ctx, now)
	if len(items) == 0 {
		return
	}
	targetChannel := o.channel.DefaultChannelID(ctx)
	ag, ok := o.resolveBotForChannel(ctx, targetChannel, nil)
	if !ok {
		return
	}
	prompt := "Heartbeat check-in found items that may need the user's attention:\n" +
		strings.Join(items, "\n") +
		"\nSend a brief, helpful status heads-up to the user in this channel."
	o.enqueueChannelTurn(targetChannel, ag, channelTurnItem{
		channelID:      targetChannel,
		targetAgent:    ag,
		proactiveKey:   fmt.Sprintf("heartbeat:%d", now),
		proactiveText:  prompt,
		proactiveTitle: "Heartbeat",
	})
}

func (o *Orchestration) collectHeartbeatAlerts(ctx context.Context, now int64) []string {
	issues := o.issue.List(ctx, protocol.IssueFilter{})
	o.heartbeatMu.Lock()
	defer o.heartbeatMu.Unlock()
	if o.heartbeatSeen == nil {
		o.heartbeatSeen = make(map[string]int64)
	}
	var alerts []string
	for _, iss := range issues {
		if iss.Status.IsClosed() {
			continue
		}
		if len(iss.Questions) > 0 {
			key := fmt.Sprintf("ask:%s:%d", iss.Id, len(iss.Questions))
			if _, seen := o.heartbeatSeen[key]; !seen {
				o.heartbeatSeen[key] = now
				alerts = append(alerts, fmt.Sprintf("- Issue #%d (%s) is waiting on %d question(s).", iss.Number, iss.Title, len(iss.Questions)))
			}
		}
		if iss.LastRun != nil && iss.LastRun.Outcome != nil && *iss.LastRun.Outcome == protocol.OutcomeFailed {
			key := fmt.Sprintf("fail:%s:%d", iss.Id, iss.LastRun.StartedAt)
			if _, seen := o.heartbeatSeen[key]; !seen {
				o.heartbeatSeen[key] = now
				alerts = append(alerts, fmt.Sprintf("- Issue #%d (%s) failed its latest run.", iss.Number, iss.Title))
			}
		}
	}
	return alerts
}
