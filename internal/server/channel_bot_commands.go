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

	channelID := chRow.ID
	disp := o.ensureChannelDispatcher()
	ag, hasAg := o.resolveChannelCommandBot(ctx, chRow, text)
	var agPtr *protocol.Agent
	if hasAg {
		cp := ag
		agPtr = &cp
	}
	sendKey := fmt.Sprintf("ch-cmd:%s:%s", channelID, msg.Id)
	if hasAg {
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

	switch cmd {
	case "/status":
		if !hasAg {
			o.sendChannelCommandReply(ctx, channelID, nil, "当前频道暂无 AI 队友成员，请先在频道中添加队友或输入 `@队友` 点名。", sendKey)
			return true
		}
		laneKey := channelID + "|" + ag.Id
		existingSessID := o.agent.FindChannelSession(ctx, channelID, ag.Id, repoName, machineID)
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
		delete(disp.pendingPermAg, channelID)
		disp.mu.Unlock()
		for _, sid := range activeIDs {
			_ = o.agent.StopChannelSession(ctx, sid)
		}
		o.sendChannelCommandReply(ctx, channelID, agPtr, "已中断当前执行并清空等待队列。", sendKey)
		return true

	case "/reset", "/new":
		prefix := channelID + "|"
		var explicitAg string
		if mentioned := o.agent.ExtractExplicitAgentMentions(ctx, text); len(mentioned) == 1 {
			explicitAg = mentioned[0].Id
		}
		disp.mu.Lock()
		for k := range disp.pending {
			if strings.HasPrefix(k, prefix) {
				delete(disp.pending, k)
			}
		}
		disp.handoffHops[channelID] = 0
		delete(disp.pendingPerm, channelID)
		delete(disp.pendingPermSess, channelID)
		delete(disp.pendingPermAg, channelID)
		disp.mu.Unlock()
		o.agent.ResetChannelSessionsForChannel(ctx, channelID, explicitAg)
		o.sendChannelCommandReply(ctx, channelID, agPtr, "已重置当前频道会话上下文，下一条消息将开启全新会话。", sendKey)
		return true

	case "/mode":
		if !hasAg {
			o.sendChannelCommandReply(ctx, channelID, nil, "当前频道暂无 AI 队友成员，请先在频道中添加队友或使用 `/mode <plan|edits|ask|bypass> @队友`。", sendKey)
			return true
		}
		existingSessID := o.agent.FindChannelSession(ctx, channelID, ag.Id, repoName, machineID)
		var modeArg string
		for _, f := range fields[1:] {
			if !strings.HasPrefix(f, "@") {
				modeArg = f
				break
			}
		}
		if modeArg == "" {
			cur := o.agent.ChannelSessionPermissionMode(ctx, existingSessID, cwd)
			o.sendChannelAgentMessage(ctx, channelID, ag, fmt.Sprintf("当前权限模式：%s。用法：`/mode plan|edits|ask|bypass`", cur), nil, sendKey)
			return true
		}
		mode, ok := parseChannelPermissionMode(modeArg)
		if !ok {
			o.sendChannelAgentMessage(ctx, channelID, ag, "无效权限模式，支持：`plan`、`edits`（`acceptEdits`）、`ask`、`bypass`。", nil, sendKey)
			return true
		}
		chTitle := o.channel.ChannelTitle(ctx, channelID)
		sessID, apiErr := o.agent.EnsureChannelResidentSession(ctx, svcagent.ChannelResidentSessionSpec{
			ExistingSessionID: existingSessID,
			ChannelID:         channelID,
			ChannelTitle:      chTitle,
			RepoName:          repoName,
			Cwd:               cwd,
			MachineID:         machineID,
			Agent:             ag,
		})
		if apiErr != nil || sessID == "" {
			o.sendChannelAgentMessage(ctx, channelID, ag, "切换权限模式失败：无法初始化频道会话。", nil, sendKey)
			return true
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
		permAgID := disp.pendingPermAg[channelID]
		disp.mu.Unlock()
		if permAgID != "" {
			if resolved, ok := o.agent.ResolveChannelAgent(ctx, permAgID); ok {
				cp := resolved
				agPtr = &cp
			}
		}
		if reqID == "" || sessID == "" {
			o.sendChannelCommandReply(ctx, channelID, agPtr, "当前没有待审批的工具权限请求。", sendKey)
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
			o.sendChannelCommandReply(ctx, channelID, agPtr, "提交审批结果失败："+apiErr.Message, sendKey)
			return true
		}
		disp.mu.Lock()
		if disp.pendingPerm[channelID] == reqID {
			delete(disp.pendingPerm, channelID)
			delete(disp.pendingPermSess, channelID)
			delete(disp.pendingPermAg, channelID)
		}
		disp.mu.Unlock()
		if cmd == "/deny" {
			o.sendChannelCommandReply(ctx, channelID, agPtr, "已拒绝该工具权限请求。", sendKey)
		} else {
			o.sendChannelCommandReply(ctx, channelID, agPtr, fmt.Sprintf("已批准该工具权限请求（%s）。", decision), sendKey)
		}
		return true
	}
	return false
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
