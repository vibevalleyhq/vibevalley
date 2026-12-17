package server

import (
	"context"
	"fmt"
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
	isDefault      bool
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
	adhoc           map[string]string // (channelID + "|" + agentID) -> ad-hoc @mention sessionID
	pendingPerm     map[string]string // channelID -> pending permission requestID
	pendingPermSess map[string]string // channelID -> sessionID owning pendingPerm
	handoffHops     map[string]int    // channelID -> consecutive agent-to-agent handoff hops
	seenMsg         map[string]int64  // (laneKey + "|" + msgID) -> seen timestamp ms
}

func newChannelAgentDispatcher(debounce time.Duration) *channelAgentDispatcher {
	return &channelAgentDispatcher{
		debounce:        debounce,
		pending:         make(map[string][]channelTurnItem),
		running:         make(map[string]bool),
		activeSess:      make(map[string]string),
		adhoc:           make(map[string]string),
		pendingPerm:     make(map[string]string),
		pendingPermSess: make(map[string]string),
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
	effectiveOrch := chRow.Orchestrator
	if chRow.Type == protocol.ChannelTypeThread && chRow.ParentID != nil && *chRow.ParentID != "" {
		if parentRow, pErr := o.channel.GetChannelRow(ctx, *chRow.ParentID); pErr == nil && parentRow != nil {
			if effectiveOrch == nil {
				effectiveOrch = parentRow.Orchestrator
			}
		}
	}

	disp := o.ensureChannelDispatcher()
	type dispatchTarget struct {
		agent     protocol.Agent
		isDefault bool
	}
	var targets []dispatchTarget
	skipDebounce := false

	switch msg.Actor.Kind {
	case protocol.ActorKindUser:
		disp.mu.Lock()
		disp.handoffHops[msg.Channel] = 0
		disp.mu.Unlock()

		if o.tryHandleChannelBotCommand(ctx, chRow, effectiveOrch, msg) {
			return
		}

		// 1. Explicit @<agent> mention(s) take priority so users can pull one or more specialists into the channel.
		if mentioned := o.agent.ExtractExplicitAgentMentions(ctx, text); len(mentioned) > 0 {
			for _, ag := range mentioned {
				isDef := effectiveOrch != nil && strings.EqualFold(strings.TrimSpace(*effectiveOrch), ag.Id)
				targets = append(targets, dispatchTarget{agent: ag, isDefault: isDef})
			}
		} else if chRow.Type == protocol.ChannelTypeDirect {
			// 2. 1-on-1 Direct channels always route directly to the peer agent without requiring @mention.
			if ag, ok := o.resolveBotForChannel(ctx, msg.Channel, nil); ok {
				targets = append(targets, dispatchTarget{agent: ag, isDefault: true})
			}
		} else if effectiveOrch != nil && strings.TrimSpace(*effectiveOrch) != "" {
			// 3. Group channels fall back to the bound resident agent when configured.
			if bound, ok := o.agent.ResolveChannelAgent(ctx, *effectiveOrch); ok {
				targets = append(targets, dispatchTarget{agent: bound, isDefault: true})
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
		var peers []dispatchTarget
		for _, ag := range mentioned {
			if senderAgentID != "" && strings.EqualFold(ag.Id, senderAgentID) {
				continue
			}
			isDef := effectiveOrch != nil && strings.EqualFold(strings.TrimSpace(*effectiveOrch), ag.Id)
			peers = append(peers, dispatchTarget{agent: ag, isDefault: isDef})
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
		targets = peers
		skipDebounce = true
	}

	if len(targets) == 0 {
		return
	}

	for _, t := range targets {
		laneKey := msg.Channel + "|" + t.agent.Id
		if msg.Id != "" && !disp.markSeen(laneKey+"|"+string(msg.Id), o.store.NowMS()) {
			continue
		}
		// Acknowledge receipt immediately with an 👀 reaction on the triggering message.
		agentPID := protocol.ParticipantAgent(t.agent.Id)
		_, _ = o.channel.ReactionSet(ctx, protocol.ReactionSet{
			Id:    msg.Id,
			Emoji: "👀",
			On:    true,
			From:  &agentPID,
		})
		o.enqueueChannelTurn(msg.Channel, t.agent, channelTurnItem{
			channelID:    msg.Channel,
			msg:          msg,
			targetAgent:  t.agent,
			isDefault:    t.isDefault,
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
	bindingChannelID, repoName, existingSessID := o.resolveChannelBindingState(ctx, chRow, laneKey, last.isDefault)
	effectiveMachine := o.resolveChannelMachine(ctx, chRow, ag)

	cwd := ""
	if effectiveMachine == protocol.LocalMachineId && repoName != "" && o.repo != nil {
		if resolved, ok := o.repo.ResolvePath(repoName); ok {
			cwd = resolved
		}
	}

	chTitle := o.channel.ChannelTitle(ctx, bindingChannelID)
	sessID, apiErr := o.agent.EnsureChannelResidentSession(ctx, svcagent.ChannelResidentSessionSpec{
		ExistingSessionID: existingSessID,
		ChannelID:         bindingChannelID,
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
	if last.isDefault {
		if existingSessID != sessID {
			_ = o.channel.UpsertResidentSession(ctx, bindingChannelID, ag.Id, sessID)
		}
	} else {
		disp.mu.Lock()
		disp.adhoc[laneKey] = sessID
		disp.mu.Unlock()
	}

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

	reply, runErr := o.agent.RunChannelTurnSync(ctx, sessID, ag, promptBuilder.String(), sysCtx, attachmentIDs, callbacks)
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

func (o *Orchestration) resolveChannelBindingState(
	ctx context.Context,
	chRow *store.ChannelRow,
	laneKey string,
	isDefault bool,
) (bindingChannelID, repoName, existingSessID string) {
	bindingChannelID = chRow.ID
	if chRow.Repo != nil {
		repoName = strings.TrimSpace(*chRow.Repo)
	}
	if chRow.ResidentSessionID != nil {
		existingSessID = strings.TrimSpace(*chRow.ResidentSessionID)
	}
	if chRow.Type == protocol.ChannelTypeThread && chRow.ParentID != nil && *chRow.ParentID != "" {
		if parentRow, pErr := o.channel.GetChannelRow(ctx, *chRow.ParentID); pErr == nil && parentRow != nil {
			if repoName == "" && parentRow.Repo != nil {
				repoName = strings.TrimSpace(*parentRow.Repo)
			}
		}
	}
	if !isDefault {
		disp := o.ensureChannelDispatcher()
		disp.mu.Lock()
		existingSessID = disp.adhoc[laneKey]
		disp.mu.Unlock()
	}
	return bindingChannelID, repoName, existingSessID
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
