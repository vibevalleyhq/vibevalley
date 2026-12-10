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
	if id == protocol.SubscriptionChannelFollow && targetID != "" && r.d.channel != nil {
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

func (r *Router) dispatchUserEndpoint(ctx context.Context, id protocol.EndpointId, payload json.RawMessage) (json.RawMessage, *protocol.ApiError, bool) {
	switch id {
	case protocol.EndpointAuthStatus:
		res, err := r.d.user.AuthStatus(ctx)
		raw, encErr := encodePair(res, err)
		return raw, encErr, true
	case protocol.EndpointAuthBootstrap:
		req, err := gateway.DecodeInput[protocol.AuthBootstrapRequest](payload)
		if err != nil {
			return nil, err, true
		}
		raw, encErr := encodePair(r.d.user.Bootstrap(ctx, req))
		return raw, encErr, true
	case protocol.EndpointAuthLogin:
		req, err := gateway.DecodeInput[protocol.AuthLoginRequest](payload)
		if err != nil {
			return nil, err, true
		}
		raw, encErr := encodePair(r.d.user.Login(ctx, req))
		return raw, encErr, true
	case protocol.EndpointAuthRegister:
		req, err := gateway.DecodeInput[protocol.AuthRegisterRequest](payload)
		if err != nil {
			return nil, err, true
		}
		raw, encErr := encodePair(r.d.user.Register(ctx, req))
		return raw, encErr, true
	case protocol.EndpointAuthLogout:
		return nil, r.d.user.Logout(ctx), true
	case protocol.EndpointAuthPasswordChange:
		req, err := gateway.DecodeInput[protocol.AuthPasswordChangeRequest](payload)
		if err != nil {
			return nil, err, true
		}
		return nil, r.d.user.ChangePassword(ctx, req), true
	case protocol.EndpointAuthTokenList:
		raw, encErr := encodePair(r.d.user.TokenList(ctx))
		return raw, encErr, true
	case protocol.EndpointAuthTokenCreate:
		req, err := gateway.DecodeInput[protocol.UserTokenCreateRequest](payload)
		if err != nil {
			return nil, err, true
		}
		raw, encErr := encodePair(r.d.user.TokenCreate(ctx, req))
		return raw, encErr, true
	case protocol.EndpointAuthTokenRevoke:
		req, err := gateway.DecodeInput[protocol.UserTokenRevokeRequest](payload)
		if err != nil {
			return nil, err, true
		}
		return nil, r.d.user.TokenRevoke(ctx, req.Id), true
	case protocol.EndpointUserMe:
		raw, encErr := encodePair(r.d.user.Me(ctx))
		return raw, encErr, true
	case protocol.EndpointUserList:
		raw, encErr := encodePair(r.d.user.List(ctx))
		return raw, encErr, true
	case protocol.EndpointUserCreate:
		req, err := gateway.DecodeInput[protocol.UserCreateRequest](payload)
		if err != nil {
			return nil, err, true
		}
		raw, encErr := encodePair(r.d.user.Create(ctx, req))
		return raw, encErr, true
	case protocol.EndpointUserUpdate:
		req, err := gateway.DecodeInput[protocol.UserUpdateRequest](payload)
		if err != nil {
			return nil, err, true
		}
		raw, encErr := encodePair(r.d.user.Update(ctx, req))
		return raw, encErr, true
	case protocol.EndpointUserProfileUpdate:
		req, err := gateway.DecodeInput[protocol.UserProfileUpdateRequest](payload)
		if err != nil {
			return nil, err, true
		}
		raw, encErr := encodePair(r.d.user.UpdateProfile(ctx, req))
		return raw, encErr, true
	case protocol.EndpointUserInviteCreate:
		req, err := gateway.DecodeInput[protocol.UserInviteCreateRequest](payload)
		if err != nil {
			return nil, err, true
		}
		raw, encErr := encodePair(r.d.user.InviteCreate(ctx, req))
		return raw, encErr, true
	case protocol.EndpointUserInviteList:
		raw, encErr := encodePair(r.d.user.InviteList(ctx))
		return raw, encErr, true
	case protocol.EndpointUserInviteRevoke:
		req, err := gateway.DecodeInput[protocol.UserInviteRevokeRequest](payload)
		if err != nil {
			return nil, err, true
		}
		return nil, r.d.user.InviteRevoke(ctx, req.Code), true
	case protocol.EndpointChannelMemberAdd:
		req, err := gateway.DecodeInput[protocol.ChannelMemberRequest](payload)
		if err != nil {
			return nil, err, true
		}
		return nil, r.d.channel.MemberAdd(ctx, req), true
	case protocol.EndpointChannelMemberRemove:
		req, err := gateway.DecodeInput[protocol.ChannelMemberRequest](payload)
		if err != nil {
			return nil, err, true
		}
		return nil, r.d.channel.MemberRemove(ctx, req), true
	default:
		return nil, nil, false
	}
}
