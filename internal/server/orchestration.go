package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/domains"
)

// Orchestration is the L4 cross-domain workflow coordinator.
// Domain packages never import each other directly; cross-domain reactions
// (issue completion -> game coins, voice fast tools -> issue/channel/note/session,
// connector changes -> collab slice, outbox recovery) live here.
type Orchestration struct {
	store     *domains.Store
	issues    *domains.IssueService
	channels  *domains.ChannelService
	connector *domains.ConnectorService
	crons     *domains.CronService
	voice     *domains.VoiceWorkflow
	game      *domains.GameService
	agents    *domains.AgentService
	notes     *domains.NoteService
	media     *domains.MediaService
}

// StartOrchestration wires all cross-domain hooks and starts background maintenance tasks.
func StartOrchestration(
	store *domains.Store,
	issues *domains.IssueService,
	channels *domains.ChannelService,
	connector *domains.ConnectorService,
	crons *domains.CronService,
	voice *domains.VoiceWorkflow,
	game *domains.GameService,
	agents *domains.AgentService,
	notes *domains.NoteService,
	media *domains.MediaService,
	tickCrons bool,
) *Orchestration {
	o := &Orchestration{
		store:     store,
		issues:    issues,
		channels:  channels,
		connector: connector,
		crons:     crons,
		voice:     voice,
		game:      game,
		agents:    agents,
		notes:     notes,
		media:     media,
	}

	// Cross-domain wiring:
	// 1. Issue Done -> award farm coins + XP.
	issues.SetOnDone(func(ctx context.Context, _ protocol.Issue) {
		game.AwardCoins(ctx, 25, 30, "issues_done")
	})

	// 2. Connector & Voice state -> CollabSlice & InboxSlice + bidirectional channel bridge.
	channels.SetProviders(connector.Statuses, voice.State)
	connector.SetHost(o)
	connector.SetOnChange(func(ctx context.Context) {
		channels.PublishCollab(ctx)
	})
	channels.SetOnNewMessage(func(msgCtx context.Context, msg protocol.ChatMessage) {
		connector.OfferChannelMessage(msgCtx, msg, channels.DefaultChannelID(msgCtx))
	})
	connector.Start(context.Background())
	channels.PublishCollab(context.Background())
	voice.SetOnChange(func(ctx context.Context, _ protocol.CallState, _ string) {
		channels.PublishInbox(ctx)
	})

	// 3. Media jobs -> OpsSlice.
	if media != nil {
		crons.SetMediaProvider(media.OpsSnapshot)
	}

	// 4. Voice fast-tool delegation runner across all 7 canonical fast tools.
	voice.SetRunner(o)

	// 5. Periodic outbox/cron maintenance on kit/core.TaskGroup (no bare goroutines).
	if tickCrons {
		store.Tasks.Go("orchestration.cron-tick", func(ctx context.Context) {
			ticker := time.NewTicker(20 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					o.tickOnce(ctx)
				}
			}
		})
	}

	return o
}

func (o *Orchestration) tickOnce(ctx context.Context) {
	if o.store.SQL != nil && o.store.SQL.Outbox != nil {
		_, _ = o.store.SQL.Outbox.ReclaimExpiredLeases(ctx, o.store.NowMS())
	}
	if o.connector != nil {
		o.connector.PruneHistory(ctx)
	}
}

// ChannelName implements domains.ConnectorHost, resolving a bound channel id to its display title.
func (o *Orchestration) ChannelName(ctx context.Context, channelID *string) string {
	target := ""
	if channelID != nil {
		target = strings.TrimSpace(*channelID)
	}
	if target == "" {
		target = o.channels.DefaultChannelID(ctx)
	}
	for _, ch := range o.channels.List(ctx) {
		if ch.Id == target {
			return ch.Title
		}
	}
	return target
}

// HandleInbound implements domains.ConnectorHost, posting inbound IM text idempotently to the bound channel.
func (o *Orchestration) HandleInbound(ctx context.Context, req domains.ConnectorInboundDispatch) (string, string, error) {
	targetCh := o.channels.DefaultChannelID(ctx)
	if req.BoundChannelID != nil && strings.TrimSpace(*req.BoundChannelID) != "" {
		targetCh = strings.TrimSpace(*req.BoundChannelID)
	}
	sendKey := req.SendKey
	msg, apiErr := o.channels.Send(ctx, protocol.SayRequest{
		Id:      targetCh,
		Text:    req.Text,
		SendKey: &sendKey,
	})
	if apiErr != nil && apiErr.BizCode == protocol.BizCodeChannelNotFound && req.BoundChannelID != nil {
		fallback := o.channels.DefaultChannelID(ctx)
		if fallback != "" && fallback != targetCh {
			msg, apiErr = o.channels.Send(ctx, protocol.SayRequest{
				Id:      fallback,
				Text:    req.Text,
				SendKey: &sendKey,
			})
		}
	}
	if apiErr != nil {
		return "", "", apiErr
	}
	return msg.Id, "", nil
}

// ExecuteTool implements domains.VoiceDelegationRunner for the 7 live voice fast tools.
func (o *Orchestration) ExecuteTool(ctx context.Context, toolName string, args json.RawMessage) (string, error) {
	switch toolName {
	case "status_summary":
		openIssues := o.issues.List(ctx, protocol.IssueFilter{})
		unread := o.channels.UnreadList(ctx)
		return fmt.Sprintf("open_issues=%d unread_channels=%d", len(openIssues), len(unread)), nil
	case "list_issues":
		list := o.issues.List(ctx, protocol.IssueFilter{})
		raw, err := json.Marshal(list)
		return string(raw), err
	case "create_issue":
		var req protocol.IssueRequest
		if err := json.Unmarshal(args, &req); err != nil {
			return "", err
		}
		res, apiErr := o.issues.Create(ctx, req)
		if apiErr != nil {
			return "", apiErr
		}
		raw, err := json.Marshal(res)
		return string(raw), err
	case "send_message":
		var req protocol.SayRequest
		if err := json.Unmarshal(args, &req); err != nil {
			return "", err
		}
		if strings.TrimSpace(req.Id) == "" {
			req.Id = "general"
		}
		msg, apiErr := o.channels.Send(ctx, req)
		if apiErr != nil {
			return "", apiErr
		}
		raw, err := json.Marshal(msg)
		return string(raw), err
	case "list_notes":
		if o.notes == nil {
			return "[]", nil
		}
		list, apiErr := o.notes.List(ctx, protocol.NoteListRequest{})
		if apiErr != nil {
			return "", apiErr
		}
		raw, err := json.Marshal(list)
		return string(raw), err
	case "read_note":
		if o.notes == nil {
			return "", fmt.Errorf("note service unavailable")
		}
		var req protocol.NoteReadRequest
		if err := json.Unmarshal(args, &req); err != nil {
			return "", err
		}
		content, apiErr := o.notes.ContentGet(ctx, req)
		if apiErr != nil {
			return "", apiErr
		}
		raw, err := json.Marshal(content)
		return string(raw), err
	case "stop_session":
		if o.agents == nil {
			return "", fmt.Errorf("agent service unavailable")
		}
		var req protocol.SessionStopInput
		if err := json.Unmarshal(args, &req); err != nil {
			return "", err
		}
		if apiErr := o.agents.SessionStop(ctx, req.Id); apiErr != nil {
			return "", apiErr
		}
		return `{"ok":true}`, nil
	default:
		return "", fmt.Errorf("unknown voice fast tool %q", toolName)
	}
}
