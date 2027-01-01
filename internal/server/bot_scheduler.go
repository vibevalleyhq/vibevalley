package server

import (
	"context"
	"strings"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
)

const builtInPatrolCronID = "cron_patrol"

// EnsurePatrolCron seeds the built-in toggleable workspace patrol cron (disabled by default)
// so users can opt in to periodic silent HEARTBEAT_OK patrols without a special heartbeat subsystem.
func (o *Orchestration) EnsurePatrolCron(ctx context.Context) {
	if o == nil || o.store == nil || o.store.SQL == nil || o.store.SQL.Cron == nil || o.channel == nil {
		return
	}
	existing, _, err := o.store.SQL.Cron.GetWithRevision(ctx, builtInPatrolCronID)
	if err != nil || existing != nil {
		return
	}
	patrol := protocol.Cron{
		Id:      builtInPatrolCronID,
		Name:    "Workspace Patrol",
		Text:    "Inspect open issues, failed runs, and pending questions. If nothing requires human attention, reply with exact token HEARTBEAT_OK. Otherwise summarize actionable findings concisely.",
		Channel: o.channel.DefaultChannelID(ctx),
		When:    protocol.CronWhen{Kind: protocol.CronWhenKindEvery, Every: &protocol.CronWhenEvery{Minutes: 30}},
		Tz:      "Local",
		Enabled: false,
		Created: o.store.NowMS(),
		By:      protocol.ActorKindSystem,
	}
	_ = o.store.SQL.Cron.Upsert(ctx, &patrol, nil)
}

// RunDueCrons evaluates all enabled cron schedules against the server clock,
// atomically claims each due cron, enqueues a durable bot inbox item, and wakes
// the target bot's serialized lane. Returns the number of crons dispatched.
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
		targetChannel := strings.TrimSpace(c.Channel)
		if targetChannel == "" {
			targetChannel = o.channel.DefaultChannelID(ctx)
		}
		ag, ok := o.resolveBotForChannel(ctx, targetChannel, c.Agent)
		if !ok {
			continue
		}
		missed := core.IsCronMissed(c, now)
		updated, ran, err := o.cron.MarkRan(ctx, c.Id, now)
		if err != nil || !ran {
			continue
		}
		cronCopy := updated
		o.enqueueChannelTurn(ctx, targetChannel, ag, channelTurnItem{
			channelID:    targetChannel,
			targetAgent:  ag,
			skipDebounce: true,
			cron:         &cronCopy,
			cronMissed:   missed,
		})
		dispatched++
	}
	return dispatched
}

func (o *Orchestration) resolveBotForChannel(ctx context.Context, channelID string, explicitAgent *string) (protocol.Agent, bool) {
	if explicitAgent != nil && strings.TrimSpace(*explicitAgent) != "" {
		return o.agent.ResolveChannelAgent(ctx, strings.TrimSpace(*explicitAgent))
	}
	chRow, err := o.channel.GetChannelRow(ctx, channelID)
	if err == nil && chRow != nil {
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
			if auto := o.autoPolicyBots(ctx, channelID); len(auto) > 0 {
				return auto[0], true
			}
			if members := o.activeEnabledChannelAgents(ctx, channelID); len(members) > 0 {
				return members[0], true
			}
		}
		if !chRow.IsDefault {
			return protocol.Agent{}, false
		}
	}
	return o.agent.FirstEnabledAgent(ctx)
}
