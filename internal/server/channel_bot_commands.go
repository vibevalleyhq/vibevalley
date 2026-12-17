package server

import (
	"context"
	"fmt"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
	"vibevalley.dev/vibevalley/internal/store"
)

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

func (o *Orchestration) tryHandleChannelBotCommand(
	ctx context.Context,
	chRow *store.ChannelRow,
	effectiveOrch *string,
	msg protocol.ChatMessage,
) bool {
	text := strings.TrimSpace(msg.Text)
	if rest, ok := strings.CutPrefix(text, "!"); ok {
		bashCmd := strings.TrimSpace(rest)
		if bashCmd == "" {
			return false
		}
		return o.handleChannelMachineBashCommand(ctx, chRow, effectiveOrch, msg, bashCmd)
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
		return o.handleChannelMachineCommand(ctx, chRow, effectiveOrch, msg, fields[1:])
	case "/bash":
		bashCmd := strings.TrimSpace(text[len(fields[0]):])
		if bashCmd == "" {
			return false
		}
		return o.handleChannelMachineBashCommand(ctx, chRow, effectiveOrch, msg, bashCmd)
	case "/status", "/stop", "/reset", "/new", "/mode", "/approve", "/deny":
	default:
		return false
	}

	ag, ok := o.resolveChannelCommandBot(ctx, chRow, effectiveOrch)
	if !ok {
		return false
	}
	channelID := chRow.ID
	laneKey := channelID + "|" + ag.Id
	disp := o.ensureChannelDispatcher()
	sendKey := fmt.Sprintf("ch-cmd:%s:%s:%s", channelID, ag.Id, msg.Id)
	bindingChannelID, repoName, existingSessID := o.resolveChannelBindingState(ctx, chRow, laneKey, true)
	cwd := ""
	if repoName != "" && o.repo != nil {
		if resolved, ok := o.repo.ResolvePath(repoName); ok {
			cwd = resolved
		}
	}

	switch cmd {
	case "/status":
		mode := o.agent.ChannelSessionPermissionMode(ctx, existingSessID, cwd)
		state := "idle"
		disp.mu.Lock()
		if disp.running[laneKey] {
			state = "working"
		}
		activeID := disp.activeSess[laneKey]
		pendingCount := len(disp.pending[laneKey])
		disp.mu.Unlock()
		if activeID == "" {
			activeID = existingSessID
		}
		if o.agent.ChannelSessionActive(activeID) {
			state = "working"
		}
		repoLabel := repoName
		if repoLabel == "" {
			repoLabel = "未绑定"
		}
		sessLabel := activeID
		if sessLabel == "" {
			sessLabel = "未启动"
		}
		machineID := o.resolveChannelMachine(ctx, chRow, ag)
		reply := fmt.Sprintf("Bot 状态：%s（runtime: %s · 机器：%s）· 状态：%s · 权限：%s · 仓库：%s · 排队：%d · 会话：%s",
			ag.Name, ag.Runtime, machineID, state, mode, repoLabel, pendingCount, sessLabel)
		o.sendChannelAgentMessage(ctx, channelID, ag, reply, nil, sendKey)
		return true

	case "/stop":
		prefix := channelID + "|"
		var activeIDs []string
		disp.mu.Lock()
		for k := range disp.pending {
			if strings.HasPrefix(k, prefix) {
				delete(disp.pending, k)
			}
		}
		for k, sid := range disp.activeSess {
			if strings.HasPrefix(k, prefix) && sid != "" {
				activeIDs = append(activeIDs, sid)
			}
		}
		delete(disp.pendingPerm, channelID)
		delete(disp.pendingPermSess, channelID)
		disp.mu.Unlock()
		for _, sid := range activeIDs {
			_ = o.agent.StopChannelSession(ctx, sid)
		}
		o.sendChannelAgentMessage(ctx, channelID, ag, "已中断当前执行并清空等待队列。", nil, sendKey)
		return true

	case "/reset", "/new":
		prefix := channelID + "|"
		var toClose []string
		if existingSessID != "" {
			toClose = append(toClose, existingSessID)
		}
		disp.mu.Lock()
		for k := range disp.pending {
			if strings.HasPrefix(k, prefix) {
				delete(disp.pending, k)
			}
		}
		for k, sid := range disp.adhoc {
			if strings.HasPrefix(k, prefix) {
				if sid != "" {
					toClose = append(toClose, sid)
				}
				delete(disp.adhoc, k)
			}
		}
		disp.handoffHops[channelID] = 0
		delete(disp.pendingPerm, channelID)
		delete(disp.pendingPermSess, channelID)
		disp.mu.Unlock()
		for _, sid := range toClose {
			_ = o.agent.ResetChannelSession(ctx, sid)
		}
		_ = o.channel.SetResidentSession(ctx, bindingChannelID, nil)
		o.sendChannelAgentMessage(ctx, channelID, ag, "已重置当前频道会话上下文，下一条消息将开启全新会话。", nil, sendKey)
		return true

	case "/mode":
		if len(fields) < 2 {
			cur := o.agent.ChannelSessionPermissionMode(ctx, existingSessID, cwd)
			o.sendChannelAgentMessage(ctx, channelID, ag, fmt.Sprintf("当前权限模式：%s。用法：`/mode plan|edits|ask|bypass`", cur), nil, sendKey)
			return true
		}
		mode, ok := parseChannelPermissionMode(fields[1])
		if !ok {
			o.sendChannelAgentMessage(ctx, channelID, ag, "无效权限模式，支持：`plan`、`edits`（`acceptEdits`）、`ask`、`bypass`。", nil, sendKey)
			return true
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
			o.sendChannelAgentMessage(ctx, channelID, ag, "切换权限模式失败：无法初始化频道会话。", nil, sendKey)
			return true
		}
		if existingSessID != sessID {
			_ = o.channel.UpsertResidentSession(ctx, bindingChannelID, ag.Id, sessID)
		}
		if setErr := o.agent.SetChannelSessionPermissionMode(ctx, sessID, mode); setErr != nil {
			o.sendChannelAgentMessage(ctx, channelID, ag, "切换权限模式失败："+setErr.Message, nil, sendKey)
			return true
		}
		o.sendChannelAgentMessage(ctx, channelID, ag, fmt.Sprintf("已将当前频道权限模式切换为 `%s`。", mode), nil, sendKey)
		return true

	case "/approve", "/deny":
		disp.mu.Lock()
		reqID := disp.pendingPerm[channelID]
		sessID := disp.pendingPermSess[channelID]
		disp.mu.Unlock()
		if reqID == "" || sessID == "" {
			o.sendChannelAgentMessage(ctx, channelID, ag, "当前没有待审批的工具权限请求。", nil, sendKey)
			return true
		}
		decision := protocol.SessionPermissionDecisionAllowOnce
		var reason *string
		if cmd == "/approve" && len(fields) > 1 && strings.EqualFold(fields[1], "always") {
			decision = protocol.SessionPermissionDecisionAllowAlways
		} else if cmd == "/deny" {
			decision = protocol.SessionPermissionDecisionDeny
			if len(fields) > 1 {
				r := strings.Join(fields[1:], " ")
				reason = &r
			}
		}
		if apiErr := o.agent.SessionRespondPermission(ctx, protocol.SessionRespondPermissionInput{
			Id:        sessID,
			RequestId: reqID,
			Decision:  decision,
			Message:   reason,
		}); apiErr != nil {
			o.sendChannelAgentMessage(ctx, channelID, ag, "提交审批结果失败："+apiErr.Message, nil, sendKey)
			return true
		}
		disp.mu.Lock()
		if disp.pendingPerm[channelID] == reqID {
			delete(disp.pendingPerm, channelID)
			delete(disp.pendingPermSess, channelID)
		}
		disp.mu.Unlock()
		if cmd == "/deny" {
			o.sendChannelAgentMessage(ctx, channelID, ag, "已拒绝该工具权限请求。", nil, sendKey)
		} else {
			o.sendChannelAgentMessage(ctx, channelID, ag, fmt.Sprintf("已批准该工具权限请求（%s）。", decision), nil, sendKey)
		}
		return true
	}
	return false
}

func (o *Orchestration) resolveChannelCommandBot(
	ctx context.Context,
	chRow *store.ChannelRow,
	effectiveOrch *string,
) (protocol.Agent, bool) {
	if effectiveOrch != nil && strings.TrimSpace(*effectiveOrch) != "" {
		if ag, ok := o.agent.ResolveChannelAgent(ctx, *effectiveOrch); ok {
			return ag, true
		}
	}
	if chRow.Type == protocol.ChannelTypeDirect {
		return o.resolveBotForChannel(ctx, chRow.ID, nil)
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
