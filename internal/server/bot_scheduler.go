package server

import (
	"context"
	"fmt"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
)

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
			isDefault:   true,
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
		if chRow.Orchestrator != nil && strings.TrimSpace(*chRow.Orchestrator) != "" {
			if ag, ok := o.agent.ResolveChannelAgent(ctx, *chRow.Orchestrator); ok {
				return ag, true
			}
		}
		if chRow.Type == protocol.ChannelTypeDirect && o.store != nil && o.store.SQL != nil && o.store.SQL.Channel != nil {
			if parts, pErr := o.store.SQL.Channel.Participants(ctx); pErr == nil {
				for _, pt := range parts {
					if pt.ChannelID != channelID {
						continue
					}
					if pt.Kind == protocol.ActorKindAgent || strings.HasPrefix(pt.ID, "agent:") {
						peerID := strings.TrimPrefix(strings.TrimSpace(pt.ID), "agent:")
						if ag, ok := o.agent.ResolveChannelAgent(ctx, peerID); ok {
							return ag, true
						}
					}
				}
			}
		}
	}
	if ag, ok := o.agent.ResolveChannelAgent(ctx, "orchestrator"); ok {
		return ag, true
	}
	return protocol.Agent{}, false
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
		isDefault:      true,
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
