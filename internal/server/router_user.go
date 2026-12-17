package server

import (
	"context"
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	svcuser "vibevalley.dev/vibevalley/internal/server/svc/user"
)

func encodePair[T any](v T, apiErr *protocol.ApiError) (json.RawMessage, *protocol.ApiError) {
	if apiErr != nil {
		return nil, apiErr
	}
	return gateway.EncodeResult(v)
}

type subFilterPayload struct {
	ID        string `json:"id"`
	NoteID    string `json:"noteId"`
	ChannelID string `json:"channelId"`
	SessionID string `json:"sessionId"`
	IssueID   string `json:"issueId"`
}

func (f subFilterPayload) entityID() string {
	for _, v := range []string{f.ID, f.NoteID, f.ChannelID, f.SessionID, f.IssueID} {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func (r *Router) checkSubscribeAccess(ctx context.Context, id protocol.SubscriptionId, targetID string) *protocol.ApiError {
	if (id == protocol.SubscriptionChannelFollow || id == protocol.SubscriptionChannelReports) && targetID != "" && r.d.channel != nil {
		ch, err := r.d.store.SQL.Channel.GetChannel(ctx, targetID)
		if err != nil {
			return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		if ch != nil {
			ok, err := r.d.channel.CanAccessChannel(ctx, actor.From(ctx), ch)
			if err != nil {
				return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
			}
			if !ok {
				return protocol.NewApiError(protocol.BizCodeForbidden, "channel access denied")
			}
		}
	}
	return nil
}

// The shared feed is the local owner's view. For a team subscriber only its
// sequence is public; project current membership and read cursors on every wake.
func (r *Router) channelSubscriptionPayload(ctx context.Context, caller gateway.CallerContext, targetID string) (int64, json.RawMessage, bool) {
	base := r.d.store.Feed.Collab().Load()
	if base == nil {
		return 0, nil, false
	}
	slice := base.Data
	if caller.Principal.Kind == gateway.PrincipalTeamUser {
		if r.d.projector == nil {
			return 0, nil, false
		}
		slice = r.d.projector.BuildCollabSliceForActor(ctx, r.actorFromCaller(caller), base.Seq)
		if targetID == "" {
			raw, err := json.Marshal(slice)
			return base.Seq, raw, err == nil
		}
	} else if targetID == "" {
		return base.Seq, json.RawMessage(base.RawJSON()), true
	}
	if slice.Chat != nil {
		for _, item := range slice.Chat.Channels {
			if item.Id == targetID {
				raw, err := json.Marshal(item)
				return base.Seq, raw, err == nil
			}
		}
	}
	return base.Seq, nil, false
}

type userAuthAdapter struct {
	svc *svcuser.Service
}

func (a userAuthAdapter) AuthenticateUserToken(ctx context.Context, token string) (gateway.UserTokenIdentity, bool) {
	if a.svc == nil {
		return gateway.UserTokenIdentity{}, false
	}
	v, ok := a.svc.AuthenticateBearerToken(ctx, token)
	if !ok {
		return gateway.UserTokenIdentity{}, false
	}
	return gateway.UserTokenIdentity{
		TokenID:     v.TokenID,
		UserID:      v.UserID,
		Handle:      v.Handle,
		DisplayName: v.DisplayName,
		Role:        v.Role,
		Scope:       v.Scope,
		Name:        v.Name,
	}, true
}

func (r *Router) actorFromCaller(caller gateway.CallerContext) actor.Context {
	isTeam := r.d.user != nil && r.d.user.IsTeamMode()
	uid := caller.UserID()
	handle := caller.Principal.UserHandle
	if handle == "" {
		handle = uid
	}
	name := caller.Principal.DisplayName
	if name == "" {
		name = "You"
	}
	return actor.Context{
		UserID:      uid,
		Handle:      handle,
		DisplayName: name,
		Role:        caller.EffectiveRole(),
		TokenID:     caller.Principal.TokenID,
		IsTeam:      isTeam,
	}
}

// UserSliceSnapshot implements gateway.UserSliceServer to project per-user CollabSlice
// and InboxSlice for authenticated team users while preserving zero-copy global reads in solo mode.
func (r *Router) UserSliceSnapshot(ctx context.Context, caller gateway.CallerContext, kind protocol.SliceKind) (feed.RawSliceSnapshot, bool) {
	if r.d.projector == nil || r.d.store == nil || r.d.store.Feed == nil {
		return feed.RawSliceSnapshot{}, false
	}
	actor := r.actorFromCaller(caller)
	switch kind {
	case protocol.SliceKindCollab:
		base := r.d.store.Feed.Collab().Load()
		var seq int64
		if base != nil {
			seq = base.Seq
		}
		slice := r.d.projector.BuildCollabSliceForActor(ctx, actor, seq)
		raw, err := json.Marshal(slice)
		if err != nil {
			return feed.RawSliceSnapshot{}, false
		}
		return feed.RawSliceSnapshot{Kind: kind, Seq: seq, JSON: string(raw)}, true
	case protocol.SliceKindInbox:
		base := r.d.store.Feed.Inbox().Load()
		var seq int64
		if base != nil {
			seq = base.Seq
		}
		slice := r.d.projector.BuildInboxSliceForActor(ctx, actor, seq)
		raw, err := json.Marshal(slice)
		if err != nil {
			return feed.RawSliceSnapshot{}, false
		}
		return feed.RawSliceSnapshot{Kind: kind, Seq: seq, JSON: string(raw)}, true
	default:
		return r.d.store.Feed.SnapshotRaw(kind)
	}
}

func (r *Router) remoteWhoamiWithUser(ctx context.Context, caller gateway.CallerContext) (protocol.RemoteWhoami, *protocol.ApiError) {
	out, apiErr := r.d.remote.Whoami(ctx, caller)
	if apiErr != nil {
		return protocol.RemoteWhoami{}, apiErr
	}
	if r.d.user != nil {
		out.TeamMode = r.d.user.IsTeamMode()
		if caller.Principal.Kind == gateway.PrincipalTeamUser || caller.Principal.Kind == gateway.PrincipalLocalOwner {
			if me, err := r.d.user.Me(ctx); err == nil {
				out.User = &me
			}
		}
	}
	return out, nil
}

func (r *Router) mediaSourceFromCaller(ctx context.Context, caller gateway.CallerContext) protocol.MediaSource {
	switch caller.Caller {
	case protocol.CallerOrchestrator, protocol.CallerSession:
		ch := "general"
		if r.d.channel != nil {
			if def := strings.TrimSpace(r.d.channel.DefaultChannelID(ctx)); def != "" {
				ch = def
			}
		}
		agent := protocol.DefaultOrchestrator
		if r.d.channel != nil {
			for _, id := range r.d.channel.ActiveAgentMemberIDs(ctx, ch) {
				if r.d.agent == nil {
					agent = id
					break
				}
				if ag, ok := r.d.agent.ResolveChannelAgent(ctx, id); ok {
					agent = ag.Id
					break
				}
			}
		}
		if agent == protocol.DefaultOrchestrator && r.d.agent != nil {
			if ag, ok := r.d.agent.FirstEnabledAgent(ctx); ok {
				agent = ag.Id
			}
		}
		return protocol.MediaSourceOrchestrator(agent, ch)
	default:
		return protocol.MediaSourceUser()
	}
}
