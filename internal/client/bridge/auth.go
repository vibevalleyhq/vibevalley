package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// FetchAuthStatus probes POST /api/v1/auth/status on serverURL without credentials
// to discover solo vs team mode and whether initial owner bootstrap is required.
func FetchAuthStatus(ctx context.Context, serverURL string) (protocol.AuthStatus, error) {
	rt, err := NewRemoteTransport(serverURL, "")
	if err != nil {
		return protocol.AuthStatus{}, err
	}
	rep, err := rt.Call(ctx, protocol.EndpointAuthStatus.Op(), nil)
	if err != nil {
		return protocol.AuthStatus{}, err
	}
	var out protocol.AuthStatus
	if err := json.Unmarshal(rep.Payload, &out); err != nil {
		return protocol.AuthStatus{}, fmt.Errorf("bridge: decode auth status: %w", err)
	}
	return out, nil
}

// BootstrapTeamOwner claims the initial team owner account on an uninitialized team server
// and returns the minted session bearer token (`vv_ses_*`).
func BootstrapTeamOwner(ctx context.Context, serverURL string, req protocol.AuthBootstrapRequest) (protocol.AuthLoginResult, error) {
	return callAuthLoginOp(ctx, serverURL, protocol.EndpointAuthBootstrap.Op(), req)
}

// LoginWithPassword authenticates a team user by handle/email + password and returns a `vv_ses_*` token.
func LoginWithPassword(ctx context.Context, serverURL string, req protocol.AuthLoginRequest) (protocol.AuthLoginResult, error) {
	return callAuthLoginOp(ctx, serverURL, protocol.EndpointAuthLogin.Op(), req)
}

// RegisterWithInvite redeems a team invite code to create a user account and returns a `vv_ses_*` token.
func RegisterWithInvite(ctx context.Context, serverURL string, req protocol.AuthRegisterRequest) (protocol.AuthLoginResult, error) {
	return callAuthLoginOp(ctx, serverURL, protocol.EndpointAuthRegister.Op(), req)
}

// CreateUserToken mints a Personal Access Token (`vv_pat_*`) for an authenticated user.
func CreateUserToken(ctx context.Context, serverURL, bearerToken string, req protocol.UserTokenCreateRequest) (protocol.UserTokenCreateResult, error) {
	rt, err := NewRemoteTransport(serverURL, bearerToken)
	if err != nil {
		return protocol.UserTokenCreateResult{}, err
	}
	body, err := json.Marshal(req)
	if err != nil {
		return protocol.UserTokenCreateResult{}, err
	}
	rep, err := rt.Call(ctx, protocol.EndpointAuthTokenCreate.Op(), body)
	if err != nil {
		return protocol.UserTokenCreateResult{}, err
	}
	var out protocol.UserTokenCreateResult
	if err := json.Unmarshal(rep.Payload, &out); err != nil {
		return protocol.UserTokenCreateResult{}, fmt.Errorf("bridge: decode token create result: %w", err)
	}
	return out, nil
}

func callAuthLoginOp(ctx context.Context, serverURL, op string, req any) (protocol.AuthLoginResult, error) {
	rt, err := NewRemoteTransport(serverURL, "")
	if err != nil {
		return protocol.AuthLoginResult{}, err
	}
	body, err := json.Marshal(req)
	if err != nil {
		return protocol.AuthLoginResult{}, err
	}
	rep, err := rt.Call(ctx, op, body)
	if err != nil {
		return protocol.AuthLoginResult{}, err
	}
	var out protocol.AuthLoginResult
	if err := json.Unmarshal(rep.Payload, &out); err != nil {
		return protocol.AuthLoginResult{}, fmt.Errorf("bridge: decode %s result: %w", op, err)
	}
	if strings.TrimSpace(out.Token) == "" {
		return protocol.AuthLoginResult{}, errors.New("bridge: auth returned empty token")
	}
	return out, nil
}
