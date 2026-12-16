package store_test

import (
	"context"
	"errors"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
)

func TestUserCryptoPBKDF2AndTokens(t *testing.T) {
	t.Parallel()
	if _, err := store.HashPassword("short"); err == nil {
		t.Fatalf("expected error for short password")
	}
	hash, err := store.HashPassword("correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !store.VerifyPassword("correct-horse-battery-staple", hash) {
		t.Fatalf("expected VerifyPassword to succeed")
	}
	if store.VerifyPassword("wrong-password", hash) {
		t.Fatalf("expected VerifyPassword to reject wrong password")
	}

	raw, tokHash, prefix, err := store.GeneratePrefixedSecretToken(store.SessionTokenPrefix, 32)
	if err != nil {
		t.Fatalf("GeneratePrefixedSecretToken: %v", err)
	}
	if store.HashBearerToken(raw) != tokHash {
		t.Fatalf("HashBearerToken mismatch")
	}
	if len(prefix) == 0 || raw[:len(prefix)] != prefix {
		t.Fatalf("unexpected token prefix %q for %q", prefix, raw)
	}
}

func TestUserServiceBootstrapInvitesTokensAndChannelPolicy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, err := store.OpenService(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("OpenService: %v", err)
	}
	defer func() { _ = svc.Close() }()

	if err := svc.User.EnsureSelfOwner(ctx, 1000); err != nil {
		t.Fatalf("EnsureSelfOwner: %v", err)
	}
	cnt, err := svc.User.CountActiveTeamOwners(ctx)
	if err != nil || cnt != 0 {
		t.Fatalf("expected 0 team owners initially, got %d err=%v", cnt, err)
	}

	pwHash, err := store.HashPassword("alice-secret-123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	_, tokHash, tokPref, err := store.GeneratePrefixedSecretToken(store.SessionTokenPrefix, 32)
	if err != nil {
		t.Fatalf("gen token: %v", err)
	}
	alice := store.UserRow{
		ID:           "usr_alice",
		Handle:       "alice",
		DisplayName:  "Alice",
		PasswordHash: &pwHash,
		Role:         protocol.UserRoleOwner,
		Status:       protocol.UserStatusActive,
		CreatedAt:    2000,
		UpdatedAt:    2000,
	}
	aliceTok := store.UserTokenRow{
		ID:          "tok_alice",
		UserID:      alice.ID,
		Kind:        protocol.UserTokenKindSession,
		Name:        "MacBook",
		Platform:    "cli",
		TokenHash:   tokHash,
		TokenPrefix: tokPref,
		Scope:       protocol.ScopeRemoteClient,
		CreatedAt:   2000,
	}
	if err := svc.User.BootstrapOwner(ctx, alice, aliceTok); err != nil {
		t.Fatalf("BootstrapOwner: %v", err)
	}
	// Second bootstrap must fail with ErrAlreadyBootstrapped.
	if err := svc.User.BootstrapOwner(ctx, alice, aliceTok); !errors.Is(err, store.ErrAlreadyBootstrapped) {
		t.Fatalf("expected ErrAlreadyBootstrapped, got %v", err)
	}

	// Verify token auth.
	authed, err := svc.User.AuthenticateTokenHash(ctx, tokHash, 2500)
	if err != nil || authed == nil || authed.UserID != "usr_alice" || authed.Role != protocol.UserRoleOwner {
		t.Fatalf("AuthenticateTokenHash: %+v err=%v", authed, err)
	}

	// Cannot demote or disable the last active team owner.
	if _, err := svc.User.UpdateRoleStatus(ctx, "usr_alice", protocol.UserRoleMember, protocol.UserStatusActive, "Alice", nil, 3000); !errors.Is(err, store.ErrLastOwner) {
		t.Fatalf("expected ErrLastOwner on demote, got %v", err)
	}

	// Invite creation and atomic redemption (max_uses=1).
	exp := int64(9000)
	if err := svc.User.CreateInvite(ctx, store.UserInviteRow{
		Code:      "vv_inv_test1",
		Role:      protocol.UserRoleMember,
		CreatedBy: "usr_alice",
		MaxUses:   1,
		ExpiresAt: &exp,
		CreatedAt: 3000,
	}); err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	_, bobHash, bobPref, _ := store.GeneratePrefixedSecretToken(store.SessionTokenPrefix, 32)
	bobUser, err := svc.User.RedeemInviteAndCreateUser(ctx, "vv_inv_test1", store.UserRow{
		ID:           "usr_bob",
		Handle:       "bob",
		DisplayName:  "Bob",
		PasswordHash: &pwHash,
		Role:         protocol.UserRoleOwner, // must be overridden by invite's bound role (member)
		Status:       protocol.UserStatusActive,
		CreatedAt:    4000,
		UpdatedAt:    4000,
	}, store.UserTokenRow{
		ID:          "tok_bob",
		UserID:      "usr_bob",
		Kind:        protocol.UserTokenKindSession,
		Name:        "iPhone",
		Platform:    "ios",
		TokenHash:   bobHash,
		TokenPrefix: bobPref,
		Scope:       protocol.ScopeRemoteClient,
		CreatedAt:   4000,
	}, 4000)
	if err != nil {
		t.Fatalf("RedeemInviteAndCreateUser: %v", err)
	}
	if bobUser.Role != protocol.UserRoleMember {
		t.Fatalf("expected invite role member, got %s", bobUser.Role)
	}
	// Reusing exhausted invite must fail with ErrInviteInvalid.
	if _, err := svc.User.RedeemInviteAndCreateUser(ctx, "vv_inv_test1", store.UserRow{
		ID: "usr_charlie", Handle: "charlie", DisplayName: "Charlie", Role: protocol.UserRoleMember, Status: protocol.UserStatusActive, CreatedAt: 4100, UpdatedAt: 4100,
	}, store.UserTokenRow{
		ID: "tok_c", UserID: "usr_charlie", Kind: protocol.UserTokenKindSession, Name: "c", Platform: "cli", TokenHash: "h3", TokenPrefix: "vv_ses_", Scope: protocol.ScopeRemoteClient, CreatedAt: 4100,
	}, 4100); !errors.Is(err, store.ErrInviteInvalid) {
		t.Fatalf("expected ErrInviteInvalid on exhausted invite, got %v", err)
	}

	// Disabling bob revokes bob's tokens immediately.
	ok, err := svc.User.UpdateRoleStatus(ctx, "usr_bob", protocol.UserRoleMember, protocol.UserStatusDisabled, "Bob", nil, 5000)
	if err != nil || !ok {
		t.Fatalf("disable bob: ok=%v err=%v", ok, err)
	}
	authedBob, err := svc.User.AuthenticateTokenHash(ctx, bobHash, 5100)
	if err != nil || authedBob != nil {
		t.Fatalf("expected disabled bob token to be rejected, got %+v err=%v", authedBob, err)
	}

	// Channel policy & membership.
	if err := svc.Channel.CreateChannel(ctx, store.NewChannel{ID: "ch_priv", Name: "secret", At: 6000}); err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	if err := svc.User.SetChannelVisibility(ctx, "ch_priv", protocol.ChannelVisibilityPrivate, "user:usr_alice", 6000); err != nil {
		t.Fatalf("SetChannelVisibility: %v", err)
	}
	vis, err := svc.User.GetChannelVisibility(ctx, "ch_priv")
	if err != nil || vis != protocol.ChannelVisibilityPrivate {
		t.Fatalf("GetChannelVisibility: %s err=%v", vis, err)
	}
}
