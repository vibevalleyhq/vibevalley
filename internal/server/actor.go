package server

import (
	"context"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// ActorContext carries the authenticated human caller's identity (and optional
// session/agent provenance for MCP or runtime-driven calls) inside request contexts.
// When absent (solo embedded calls or direct unit tests), ActorFrom defaults to the solo
// local owner ("self" / "You" / owner) so solo mode has zero setup friction.
type ActorContext struct {
	UserID      string
	Handle      string
	DisplayName string
	Role        protocol.UserRole
	TokenID     string
	IsTeam      bool
	SessionID   string
	AgentID     string
}

type actorContextKey struct{}

// SoloOwnerActor returns the default solo local owner actor ("user:self").
func SoloOwnerActor() ActorContext {
	return ActorContext{
		UserID:      "self",
		Handle:      "self",
		DisplayName: "You",
		Role:        protocol.UserRoleOwner,
		IsTeam:      false,
	}
}

// WithActor attaches a to ctx.
func WithActor(ctx context.Context, a ActorContext) context.Context {
	if a.UserID == "" {
		a.UserID = "self"
	}
	if a.Handle == "" {
		a.Handle = a.UserID
	}
	if a.DisplayName == "" {
		a.DisplayName = "You"
	}
	if a.Role == "" {
		a.Role = protocol.UserRoleOwner
	}
	return context.WithValue(ctx, actorContextKey{}, a)
}

// ActorFrom extracts ActorContext from ctx, defaulting cleanly to SoloOwnerActor().
func ActorFrom(ctx context.Context) ActorContext {
	if ctx != nil {
		if a, ok := ctx.Value(actorContextKey{}).(ActorContext); ok && a.UserID != "" {
			return a
		}
	}
	return SoloOwnerActor()
}

// ParticipantID returns the canonical "user:<id>" ParticipantId for this actor.
func (a ActorContext) ParticipantID() protocol.ParticipantId {
	uid := a.UserID
	if uid == "" {
		uid = "self"
	}
	return protocol.ParticipantUser(uid)
}

// ParticipantString returns the canonical wire string "user:<id>".
func (a ActorContext) ParticipantString() string {
	return a.ParticipantID().String()
}

// ActorKind returns ActorKindBot when AgentID is set (a bot session acting over MCP),
// otherwise ActorKindUser.
func (a ActorContext) ActorKind() protocol.ActorKind {
	if strings.TrimSpace(a.AgentID) != "" {
		return protocol.ActorKindBot
	}
	return protocol.ActorKindUser
}

// ActorRef returns the protocol.ActorRef for issue comments and activity attribution.
// When AgentID is set (e.g. a bot session acting over MCP), attribution points to
// that bot rather than the human owner.
func (a ActorContext) ActorRef() protocol.ActorRef {
	if aid := strings.TrimSpace(a.AgentID); aid != "" {
		return protocol.ActorRef{Kind: protocol.ActorRefKindBot, Id: aid}
	}
	uid := a.UserID
	if uid == "" {
		uid = "self"
	}
	return protocol.ActorRef{Kind: protocol.ActorRefKindUser, Id: uid}
}

// SessionIDPtr returns the originating session ID when present, or nil.
func (a ActorContext) SessionIDPtr() *string {
	if sid := strings.TrimSpace(a.SessionID); sid != "" {
		return &sid
	}
	return nil
}
