package server

import (
	"context"
	"fmt"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/agent"
	"vibevalley.dev/vibevalley/internal/protocol"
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
	sb.WriteString(" VibeValley MCP tools are mounted via vv_list_tools and vv_call_tool (namespaces: issue [issue_get accepts #number or id, issue_list, issue_create, issue_update, issue_status, issue_comment, ...], note, channel [channel_send, ...], cron, memory, crew, browser, computer).")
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
	ag        protocol.Agent
	agPtr     *protocol.Agent
	hasAg     bool
	disp      *channelAgentDispatcher
	sendKey   string
	repoName  string
	machineID string
	cwd       string
}

func buildChannelBotCmdCtx(ctx context.Context, o *Orchestration, chRow *store.ChannelRow, msg protocol.ChatMessage, text string) *channelBotCmdCtx {
	ag, hasAg := o.resolveChannelCommandBot(ctx, chRow, text)
	var agPtr *protocol.Agent
	sendKeyTarget := "system"
	if hasAg {
		cp := ag
		agPtr = &cp
		sendKeyTarget = ag.Id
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
		channelID: chRow.ID,
		ag:        ag,
		agPtr:     agPtr,
		hasAg:     hasAg,
		disp:      o.ensureChannelDispatcher(),
		sendKey:   fmt.Sprintf("ch-cmd:%s:%s:%s", chRow.ID, sendKeyTarget, msg.Id),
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
		handleChannelBotPermCmd(ctx, o, cc, cmd, fields[1:], text)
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
	laneKey := botLaneKey(cc.ag.Id, store.InboxSubjectChannel, cc.channelID)
	existingSessID := o.agent.FindChannelSession(ctx, cc.channelID, cc.ag.Id, cc.repoName, cc.machineID)
	mode := o.agent.ChannelSessionPermissionMode(ctx, existingSessID, cc.repoName, cc.cwd)
	state := "idle"
	cc.disp.mu.Lock()
	if cc.disp.running[laneKey] {
		state = "working"
	}
	activeID := cc.disp.activeSess[laneKey]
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
	reply := fmt.Sprintf("Bot 状态：%s（runtime: %s · 机器：%s）· 状态：%s · 权限：%s · 仓库：%s · 会话：%s",
		cc.ag.Name, cc.ag.Runtime, cc.machineID, state, mode, repoLabel, sessLabel)
	o.sendChannelAgentMessage(ctx, cc.channelID, cc.ag, reply, nil, cc.sendKey)
}

func handleChannelBotStopCmd(ctx context.Context, o *Orchestration, cc *channelBotCmdCtx) {
	if o.store != nil && o.store.SQL != nil && o.store.SQL.Inbox != nil {
		_ = o.store.SQL.Inbox.CancelByChannel(ctx, cc.channelID, "", o.store.NowMS())
	}
	suffix := "|" + string(store.InboxSubjectChannel) + "|" + cc.channelID
	var activeIDs []string
	cc.disp.mu.Lock()
	for k, sid := range cc.disp.activeSess {
		if strings.HasSuffix(k, suffix) && sid != "" {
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
	filterAgent := ""
	if mentioned := o.agent.ExtractExplicitAgentMentions(ctx, text); len(mentioned) == 1 {
		filterAgent = mentioned[0].Id
	}
	if o.store != nil && o.store.SQL != nil && o.store.SQL.Inbox != nil {
		_ = o.store.SQL.Inbox.CancelByChannel(ctx, cc.channelID, filterAgent, o.store.NowMS())
	}
	cc.disp.mu.Lock()
	cc.disp.handoffHops[cc.channelID] = 0
	cc.disp.mu.Unlock()
	o.agent.ResetChannelSessionsForChannel(ctx, cc.channelID, filterAgent)
	o.sendChannelCommandReply(ctx, cc.channelID, cc.agPtr, "已重置当前频道会话上下文，下一条消息将开启全新会话。", cc.sendKey)
}

func handleChannelBotModeCmd(ctx context.Context, o *Orchestration, cc *channelBotCmdCtx, args []string) {
	if !cc.hasAg {
		o.sendChannelCommandReply(ctx, cc.channelID, nil, "当前频道暂无 AI 队友成员，请先添加队友或通过 `/mode <mode> @队友` 指定目标。", cc.sendKey)
		return
	}
	existingSessID := o.agent.FindChannelSession(ctx, cc.channelID, cc.ag.Id, cc.repoName, cc.machineID)
	if len(args) == 0 {
		cur := o.agent.ChannelSessionPermissionMode(ctx, existingSessID, cc.repoName, cc.cwd)
		o.sendChannelAgentMessage(ctx, cc.channelID, cc.ag, fmt.Sprintf("当前权限模式：%s。用法：`/mode plan|edits|ask|bypass`", cur), nil, cc.sendKey)
		return
	}
	mode, ok := parseChannelPermissionMode(args[0])
	if !ok {
		o.sendChannelAgentMessage(ctx, cc.channelID, cc.ag, "无效权限模式，支持：`plan`、`edits`（`acceptEdits`）、`ask`、`bypass`。", nil, cc.sendKey)
		return
	}
	if o.store != nil && o.store.SQL != nil && o.store.SQL.Channel != nil {
		_ = o.store.SQL.Channel.SetPermissionMode(ctx, cc.channelID, &mode)
	}
	chTitle := o.channel.ChannelTitle(ctx, cc.channelID)
	title := cc.ag.Name
	if strings.TrimSpace(chTitle) != "" {
		title = cc.ag.Name + " · #" + strings.TrimSpace(chTitle)
	}
	sessID, apiErr := o.agent.EnsureBotSession(ctx, agent.BotSessionSpec{
		ExistingSessionID: existingSessID,
		Subject:           protocol.SessionSubjectChannel(cc.channelID),
		Title:             title,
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

func (o *Orchestration) pendingApprovalSessions(ctx context.Context, channelID, filterBotID string) []protocol.Session {
	if o.store == nil || o.store.SQL == nil || o.store.SQL.Session == nil {
		return nil
	}
	sessions, err := o.store.SQL.Session.ListByOwner(ctx, "channel", channelID)
	if err != nil {
		return nil
	}
	var waiting []protocol.Session
	for _, s := range sessions {
		if s.Phase.Tag == protocol.PhaseKindClosed {
			continue
		}
		if s.PendingAction == nil || *s.PendingAction != protocol.SessionPendingActionApproval || s.PendingRequestId == nil || *s.PendingRequestId == "" {
			continue
		}
		if filterBotID != "" && (s.Profile == nil || !strings.EqualFold(*s.Profile, filterBotID)) {
			continue
		}
		waiting = append(waiting, s)
	}
	return waiting
}

func handleChannelBotPermCmd(ctx context.Context, o *Orchestration, cc *channelBotCmdCtx, cmd string, args []string, rawText string) {
	filterBotID := ""
	if mentioned := o.agent.ExtractExplicitAgentMentions(ctx, rawText); len(mentioned) == 1 {
		filterBotID = mentioned[0].Id
	}
	waiting := o.pendingApprovalSessions(ctx, cc.channelID, filterBotID)
	if len(waiting) == 0 {
		o.sendChannelCommandReply(ctx, cc.channelID, cc.agPtr, "当前没有待审批的工具权限请求。", cc.sendKey)
		return
	}
	if len(waiting) > 1 {
		var handles []string
		for _, s := range waiting {
			if s.Profile != nil && *s.Profile != "" {
				handles = append(handles, "@"+*s.Profile)
			}
		}
		o.sendChannelCommandReply(ctx, cc.channelID, nil, fmt.Sprintf("当前有多个 Bot 等待审批（%s），请使用 `%s @bot` 指定目标。", strings.Join(handles, ", "), cmd), cc.sendKey)
		return
	}
	target := waiting[0]
	agPtr := cc.agPtr
	if target.Profile != nil && *target.Profile != "" {
		if resolved, ok := o.agent.ResolveChannelAgent(ctx, *target.Profile); ok {
			cp := resolved
			agPtr = &cp
		}
	}
	decision, reason := parseChannelPermDecision(cmd, args)
	if apiErr := o.agent.SessionRespondPermission(ctx, protocol.SessionRespondPermissionInput{
		Id:        target.Id,
		RequestId: *target.PendingRequestId,
		Decision:  decision,
		Message:   reason,
	}); apiErr != nil {
		o.sendChannelCommandReply(ctx, cc.channelID, agPtr, "提交审批结果失败："+apiErr.Message, cc.sendKey)
		return
	}
	if cmd == "/deny" {
		o.sendChannelCommandReply(ctx, cc.channelID, agPtr, "已拒绝该工具权限请求。", cc.sendKey)
		return
	}
	o.sendChannelCommandReply(ctx, cc.channelID, agPtr, fmt.Sprintf("已批准该工具权限请求（%s）。", decision), cc.sendKey)
}

func parseChannelPermDecision(cmd string, args []string) (protocol.SessionPermissionDecision, *string) {
	if cmd == "/deny" {
		var filtered []string
		for _, a := range args {
			if !strings.HasPrefix(a, "@") {
				filtered = append(filtered, a)
			}
		}
		var reason *string
		if len(filtered) > 0 {
			r := strings.Join(filtered, " ")
			reason = &r
		}
		return protocol.SessionPermissionDecisionDeny, reason
	}
	for _, a := range args {
		if strings.EqualFold(a, "always") {
			return protocol.SessionPermissionDecisionAllowAlways, nil
		}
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
	if waiting := o.pendingApprovalSessions(ctx, chRow.ID, ""); len(waiting) > 0 && waiting[0].Profile != nil {
		if ag, ok := o.agent.ResolveChannelAgent(ctx, *waiting[0].Profile); ok {
			return ag, true
		}
	}
	disp := o.ensureChannelDispatcher()
	suffix := "|" + string(store.InboxSubjectChannel) + "|" + chRow.ID
	var runningAg string
	disp.mu.Lock()
	for k, r := range disp.running {
		if r && strings.HasSuffix(k, suffix) {
			runningAg = strings.TrimSuffix(k, suffix)
			break
		}
	}
	disp.mu.Unlock()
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
