package server

import (
	"context"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
	"vibevalley.dev/vibevalley/internal/store"
)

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
