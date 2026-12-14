// Package actor carries the authenticated human caller's identity through request contexts.
// It depends solely on standard library context and internal/protocol so L3 services and
// L4 server adapters share caller identity without cross-service coupling.
package actor

import (
	"context"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// Context carries the authenticated human caller's identity (and optional
// session/agent provenance for MCP or runtime-driven calls) inside request contexts.
// When absent (solo embedded calls or direct unit tests), From defaults to the solo
// local owner ("self" / "You" / owner) so solo mode has zero setup friction.
type Context struct {
	UserID      string
	Handle      string
	DisplayName string
	Role        protocol.UserRole
	TokenID     string
	IsTeam      bool
	SessionID   string
	AgentID     string
}

type contextKey struct{}

// SoloOwner returns the default solo local owner actor ("user:self").
func SoloOwner() Context {
	return Context{
		UserID:      "self",
		Handle:      "self",
		DisplayName: "You",
		Role:        protocol.UserRoleOwner,
		IsTeam:      false,
	}
}

// With attaches a to ctx.
func With(ctx context.Context, a Context) context.Context {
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
	return context.WithValue(ctx, contextKey{}, a)
}

// From extracts actor.Context from ctx, defaulting cleanly to SoloOwner().
func From(ctx context.Context) Context {
	if ctx != nil {
		if a, ok := ctx.Value(contextKey{}).(Context); ok && a.UserID != "" {
			return a
		}
	}
	return SoloOwner()
}

// ParticipantID returns the canonical "user:<id>" ParticipantId for this actor.
func (a Context) ParticipantID() protocol.ParticipantId {
	uid := a.UserID
	if uid == "" {
		uid = "self"
	}
	return protocol.ParticipantUser(uid)
}

// ParticipantString returns the canonical wire string "user:<id>".
func (a Context) ParticipantString() string {
	return a.ParticipantID().String()
}

// ActorRef returns the protocol.ActorRef for issue comments and activity attribution.
// When AgentID is set (e.g. an agent session acting over MCP), attribution points to
// that agent rather than the human owner.
func (a Context) ActorRef() protocol.ActorRef {
	if aid := strings.TrimSpace(a.AgentID); aid != "" {
		return protocol.ActorRef{Kind: protocol.ActorRefKindAgent, Id: aid}
	}
	uid := a.UserID
	if uid == "" {
		uid = "self"
	}
	return protocol.ActorRef{Kind: protocol.ActorRefKindUser, Id: uid}
}

// SessionIDPtr returns the originating session ID when present, or nil.
func (a Context) SessionIDPtr() *string {
	if sid := strings.TrimSpace(a.SessionID); sid != "" {
		return &sid
	}
	return nil
}
