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
)

type channelTurnItem struct {
	channelID      string
	msg            protocol.ChatMessage
	targetAgent    protocol.Agent
	isDefault      bool
	cron           *protocol.Cron
	cronMissed     bool
	proactiveKey   string
	proactiveText  string
	proactiveTitle string
}

// channelAgentDispatcher serializes inbound user messages per (channelID, agentID) lane,
// coalescing rapid bursts (e.g. multiple consecutive WeChat messages) into sequential turns
// on the channel's persistent resident session without concurrent turn collisions or echo loops.
type channelAgentDispatcher struct {
	mu      sync.Mutex
	pending map[string][]channelTurnItem
	running map[string]bool
	adhoc   map[string]string // (channelID + "|" + agentID) -> ad-hoc @mention sessionID
}

func newChannelAgentDispatcher() *channelAgentDispatcher {
	return &channelAgentDispatcher{
		pending: make(map[string][]channelTurnItem),
		running: make(map[string]bool),
		adhoc:   make(map[string]string),
	}
}

func (o *Orchestration) maybeDispatchChannelAgent(ctx context.Context, msg protocol.ChatMessage) {
	if o == nil || o.channel == nil || o.agent == nil || o.store == nil || o.store.Tasks == nil {
		return
	}
	// Hard loop guard: ONLY human user messages (desktop/CLI/mobile or WeChat inbound) wake channel agents.
	// Agent replies and system notices never trigger another agent turn.
	if msg.Actor.Kind != protocol.ActorKindUser {
		return
	}
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return
	}

	chRow, err := o.channel.GetChannelRow(ctx, msg.Channel)
	if err != nil || chRow == nil {
		return
	}
	effectiveOrch := chRow.Orchestrator
	effectiveRepo := chRow.Repo
	if chRow.Type == protocol.ChannelTypeThread && chRow.ParentID != nil && *chRow.ParentID != "" {
		if parentRow, pErr := o.channel.GetChannelRow(ctx, *chRow.ParentID); pErr == nil && parentRow != nil {
			if effectiveOrch == nil {
				effectiveOrch = parentRow.Orchestrator
			}
			if effectiveRepo == nil {
				effectiveRepo = parentRow.Repo
			}
		}
	}

	type dispatchTarget struct {
		agent     protocol.Agent
		isDefault bool
	}
	var targets []dispatchTarget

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
	if len(targets) == 0 {
		return
	}

	for _, t := range targets {
		// Acknowledge receipt immediately with an 👀 reaction on the user's message.
		agentPID := protocol.ParticipantAgent(t.agent.Id)
		_, _ = o.channel.ReactionSet(ctx, protocol.ReactionSet{
			Id:    msg.Id,
			Emoji: "👀",
			On:    true,
			From:  &agentPID,
		})
		o.enqueueChannelTurn(msg.Channel, t.agent, channelTurnItem{
			channelID:   msg.Channel,
			msg:         msg,
			targetAgent: t.agent,
			isDefault:   t.isDefault,
		})
	}
}

func (o *Orchestration) enqueueChannelTurn(channelID string, targetAgent protocol.Agent, item channelTurnItem) {
	if o == nil || o.store == nil || o.store.Tasks == nil {
		return
	}
	if item.channelID == "" {
		item.channelID = channelID
	}
	laneKey := channelID + "|" + targetAgent.Id
	disp := o.ensureChannelDispatcher()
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
		o.chanDisp = newChannelAgentDispatcher()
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
	bindingChannelID := channelID
	repoName := ""
	if chRow.Repo != nil {
		repoName = strings.TrimSpace(*chRow.Repo)
	}
	existingSessID := ""
	if chRow.ResidentSessionID != nil {
		existingSessID = strings.TrimSpace(*chRow.ResidentSessionID)
	}
	if chRow.Type == protocol.ChannelTypeThread && chRow.ParentID != nil && *chRow.ParentID != "" {
		if parentRow, pErr := o.channel.GetChannelRow(ctx, *chRow.ParentID); pErr == nil && parentRow != nil {
			if repoName == "" && parentRow.Repo != nil {
				repoName = strings.TrimSpace(*parentRow.Repo)
			}
			if existingSessID == "" && last.isDefault && parentRow.ResidentSessionID != nil {
				existingSessID = strings.TrimSpace(*parentRow.ResidentSessionID)
				bindingChannelID = parentRow.ID
			}
		}
	}
	disp := o.ensureChannelDispatcher()
	if !last.isDefault {
		disp.mu.Lock()
		existingSessID = disp.adhoc[laneKey]
		disp.mu.Unlock()
	}

	cwd := ""
	if repoName != "" && o.repo != nil {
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
		Agent:             ag,
	})
	if apiErr != nil || sessID == "" {
		return
	}
	if last.isDefault {
		if existingSessID != sessID {
			_ = o.channel.SetResidentSession(ctx, bindingChannelID, &sessID)
		}
	} else {
		disp.mu.Lock()
		disp.adhoc[laneKey] = sessID
		disp.mu.Unlock()
	}

	// Build clean, factual prompt covering human messages, scheduled crons, and proactive heartbeat checks.
	var promptBuilder strings.Builder
	for i, item := range batch {
		if i > 0 {
			promptBuilder.WriteString("\n\n")
		}
		switch {
		case item.cron != nil:
			dueLabel := core.CronDueText(*item.cron, item.cronMissed)
			fmt.Fprintf(&promptBuilder, "[Scheduled Task %q (%s)]:\n%s", item.cron.Name, dueLabel, strings.TrimSpace(item.cron.Text))
		case item.proactiveText != "":
			fmt.Fprintf(&promptBuilder, "[%s]:\n%s", item.proactiveTitle, strings.TrimSpace(item.proactiveText))
		default:
			sender := strings.TrimSpace(item.msg.Name)
			if sender != "" && len(batch) > 1 {
				fmt.Fprintf(&promptBuilder, "[%s]: %s", sender, strings.TrimSpace(item.msg.Text))
			} else {
				promptBuilder.WriteString(strings.TrimSpace(item.msg.Text))
			}
		}
	}

	nowLocal := time.UnixMilli(o.store.NowMS()).Local().Format("2006-01-02 15:04 -0700")
	sysCtx := fmt.Sprintf("Channel context: #%s (channel_id=%s). Current local time: %s.", chTitle, channelID, nowLocal)
	if repoName != "" {
		sysCtx += fmt.Sprintf(" Linked repository: %s.", repoName)
	}
	sysCtx += " VibeValley MCP tools (issue_*, note_*, channel_*, cron_list, cron_create, cron_update, cron_delete, memory_list, memory_save, memory_delete) are available."
	var repoPtr *string
	if repoName != "" {
		repoPtr = &repoName
	}
	if recall, rErr := o.agent.MemoryRecall(ctx, protocol.MemoryRecallInput{Agent: ag.Id, Repo: repoPtr}); rErr == nil && len(recall.Lines) > 0 {
		maxLines := min(len(recall.Lines), 12)
		sysCtx += "\nLong-term memories:\n" + strings.Join(recall.Lines[:maxLines], "\n")
	}

	// Snapshot latest message number before running turn so we don't double-post if the agent called MCP channel_send itself.
	var beforeMaxNum int64
	if beforeRow, _ := o.channel.GetChannelRow(ctx, channelID); beforeRow != nil && beforeRow.LastNumber != nil {
		beforeMaxNum = *beforeRow.LastNumber
	}

	reply, runErr := o.agent.RunChannelTurnSync(ctx, sessID, ag, promptBuilder.String(), sysCtx)
	if runErr != nil || strings.TrimSpace(reply) == "" {
		return
	}

	// Check if this agent already posted directly into channelID via MCP channel_send during the turn.
	if afterMsgs, mErr := o.channel.MessageList(ctx, protocol.ChannelMessageListInput{Id: channelID}); mErr == nil {
		for _, m := range afterMsgs {
			if m.Number > beforeMaxNum && m.Actor.Kind == protocol.ActorKindAgent && (m.From == "agent:"+ag.Id || (m.Agent != nil && *m.Agent == ag.Id)) {
				return
			}
		}
	}

	agentFrom := protocol.ParticipantAgent(ag.Id)
	agentName := ag.Name
	if strings.TrimSpace(agentName) == "" {
		agentName = ag.Id
	}
	agentIDCopy := ag.Id
	var sendKey string
	var replyTo *int64
	switch {
	case last.cron != nil:
		sendKey = fmt.Sprintf("ch-cron-reply:%s:%s:%d", last.cron.Id, ag.Id, o.store.NowMS())
	case last.proactiveKey != "":
		sendKey = fmt.Sprintf("ch-proactive:%s:%s", ag.Id, last.proactiveKey)
	default:
		sendKey = fmt.Sprintf("ch-agent-reply:%s:%s:%s", channelID, ag.Id, last.msg.Id)
		if chRow.Type != protocol.ChannelTypeDirect && len(batch) == 1 {
			n := last.msg.Number
			replyTo = &n
		}
	}
	_, _ = o.channel.Send(ctx, protocol.SayRequest{
		Id:       channelID,
		Text:     strings.TrimSpace(reply),
		From:     &agentFrom,
		FromName: &agentName,
		Agent:    &agentIDCopy,
		ReplyTo:  replyTo,
		SendKey:  &sendKey,
	})
}
