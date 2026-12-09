package domains

import (
	"context"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// ActorContext carries the authenticated human caller's identity inside request contexts.
// When absent (solo embedded calls or direct unit tests), ActorFrom defaults to the solo
// local owner ("self" / "You" / owner) so solo mode has zero setup friction.
type ActorContext struct {
	UserID      string
	Handle      string
	DisplayName string
	Role        protocol.UserRole
	TokenID     string
	IsTeam      bool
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

// WithActor attaches actor to ctx.
func WithActor(ctx context.Context, actor ActorContext) context.Context {
	if actor.UserID == "" {
		actor.UserID = "self"
	}
	if actor.Handle == "" {
		actor.Handle = actor.UserID
	}
	if actor.DisplayName == "" {
		actor.DisplayName = "You"
	}
	if actor.Role == "" {
		actor.Role = protocol.UserRoleOwner
	}
	return context.WithValue(ctx, actorContextKey{}, actor)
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

// ActorRef returns the protocol.ActorRef for issue comments and activity attribution.
func (a ActorContext) ActorRef() protocol.ActorRef {
	uid := a.UserID
	if uid == "" {
		uid = "self"
	}
	return protocol.ActorRef{Kind: protocol.ActorRefKindUser, Id: uid}
}
