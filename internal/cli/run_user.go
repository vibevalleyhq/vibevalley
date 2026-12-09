package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/core"
)

func emitOut(c *Client, v any, render func() string) *Failure {
	c.Output.Show(v, render)
	return nil
}

func mutateRawPrint(ctx context.Context, client *Client, command, op, dryRunOp string, input any) *Failure {
	return client.Mutate(ctx, command, op, dryRunOp, input, nil, nil)
}

func resolveTargetServerForLogin(client *Client, posServer string, msg string) (string, *Failure) {
	raw := strings.TrimSpace(posServer)
	if raw == "" {
		raw = client.ExplicitServer()
	}
	if raw == "" {
		return "", UsageFailure("MissingArgument", msg)
	}
	return NormalizeServerURL(raw)
}

func applyWhoami(r *authStatusReport, w remoteWhoamiResp, includeDevice bool) {
	if s := strings.TrimSpace(w.Caller); s != "" {
		r.Caller = s
	}
	if s := strings.TrimSpace(w.ServerName); s != "" {
		r.ServerName = s
	}
	if s := strings.TrimSpace(w.Version); s != "" {
		r.Version = s
	}
	if includeDevice && w.Device != nil {
		if s := strings.TrimSpace(w.Device.ID); s != "" {
			r.DeviceID = s
		}
		if s := strings.TrimSpace(w.Device.Name); s != "" {
			r.DeviceName = s
		}
		if s := strings.TrimSpace(w.Device.Scope); s != "" {
			r.Scope = s
		}
	}
}

func resolvePasswordArg(pw, pwEnv *string, required bool) (string, *Failure) {
	if pw != nil && pwEnv != nil {
		return "", UsageFailure("ConflictingOption", "use either --password or --password-env, not both")
	}
	if pw != nil {
		if *pw == "" {
			return "", UsageFailure("InvalidValue", "--password cannot be empty")
		}
		return *pw, nil
	}
	if pwEnv != nil {
		name := strings.TrimSpace(*pwEnv)
		if name == "" {
			return "", UsageFailure("InvalidValue", "--password-env cannot be empty")
		}
		val := os.Getenv(name)
		if val == "" {
			return "", UsageFailure("MissingArgument", fmt.Sprintf("environment variable %s is empty or unset", name))
		}
		return val, nil
	}
	if required {
		return "", UsageFailure("MissingArgument", "pass --password or --password-env")
	}
	return "", nil
}

func saveTeamLoginAuth(client *Client, server string, res protocol.AuthLoginResult) *Failure {
	saved := AuthConfig{
		Server:     server,
		Token:      core.NewSecret(res.Token),
		DeviceID:   res.TokenId,
		DeviceName: "@" + res.User.Handle,
		ServerName: strings.TrimSpace(res.ServerName),
		Scope:      ScopeDefault,
	}
	authPath, fail := SaveAuth(client.Home, saved)
	if fail != nil {
		return fail
	}
	out := struct {
		Server     string               `json:"server"`
		ServerName string               `json:"serverName,omitempty"`
		User       protocol.UserSummary `json:"user"`
		TokenID    string               `json:"tokenId"`
		AuthFile   string               `json:"authFile"`
		TokenHint  string               `json:"tokenHint"`
	}{
		Server:     saved.Server,
		ServerName: saved.ServerName,
		User:       res.User,
		TokenID:    res.TokenId,
		AuthFile:   authPath,
		TokenHint:  saved.Token.Hint(),
	}
	return emitOut(client, out, func() string {
		return strings.Join([]string{
			Line("logged-in", saved.Server, "@"+res.User.Handle, string(res.User.Role)),
			Line("auth-file", authPath),
			Line("token", out.TokenHint),
		}, "\n")
	})
}

func runAuthPasswordLogin(ctx context.Context, client *Client, cmd AuthLoginCmd) *Failure {
	server, fail := resolveTargetServerForLogin(client, cmd.ServerURL, "pass SERVER_URL (or --server) with --user")
	if fail != nil {
		return fail
	}
	pw, fail := resolvePasswordArg(cmd.Password, cmd.PasswordEnv, true)
	if fail != nil {
		return fail
	}
	devName := DefaultDeviceName()
	if cmd.Name != nil && strings.TrimSpace(*cmd.Name) != "" {
		devName = strings.TrimSpace(*cmd.Name)
	}
	plat := protocol.RemotePlatformCli
	var res protocol.AuthLoginResult
	if f := client.ForTarget(server, nil).Ask(ctx, protocol.EndpointAuthLogin.Op(), protocol.AuthLoginRequest{
		User:       strings.TrimSpace(*cmd.User),
		Password:   pw,
		DeviceName: &devName,
		Platform:   &plat,
	}, &res); f != nil {
		return f
	}
	return saveTeamLoginAuth(client, server, res)
}

func runAuthBootstrap(ctx context.Context, client *Client, cmd AuthBootstrapCmd) *Failure {
	if client.DryRun {
		return NoDryRun("auth bootstrap")
	}
	server, fail := resolveTargetServerForLogin(client, cmd.ServerURL, "pass SERVER_URL (or --server) to bootstrap a team server")
	if fail != nil {
		return fail
	}
	pw, fail := resolvePasswordArg(cmd.Password, cmd.PasswordEnv, true)
	if fail != nil {
		return fail
	}
	display := cmd.Handle
	if cmd.Name != nil && strings.TrimSpace(*cmd.Name) != "" {
		display = strings.TrimSpace(*cmd.Name)
	}
	devName := DefaultDeviceName()
	if cmd.DeviceName != nil && strings.TrimSpace(*cmd.DeviceName) != "" {
		devName = strings.TrimSpace(*cmd.DeviceName)
	}
	plat := protocol.RemotePlatformCli
	var res protocol.AuthLoginResult
	if f := client.ForTarget(server, nil).Ask(ctx, protocol.EndpointAuthBootstrap.Op(), protocol.AuthBootstrapRequest{
		Handle:      cmd.Handle,
		DisplayName: display,
		Email:       cmd.Email,
		Password:    pw,
		DeviceName:  &devName,
		Platform:    &plat,
	}, &res); f != nil {
		return f
	}
	return saveTeamLoginAuth(client, server, res)
}

func runAuthRegister(ctx context.Context, client *Client, cmd AuthRegisterCmd) *Failure {
	if client.DryRun {
		return NoDryRun("auth register")
	}
	server, fail := resolveTargetServerForLogin(client, cmd.ServerURL, "pass SERVER_URL (or --server) to register on a team server")
	if fail != nil {
		return fail
	}
	pw, fail := resolvePasswordArg(cmd.Password, cmd.PasswordEnv, true)
	if fail != nil {
		return fail
	}
	display := cmd.Handle
	if cmd.Name != nil && strings.TrimSpace(*cmd.Name) != "" {
		display = strings.TrimSpace(*cmd.Name)
	}
	devName := DefaultDeviceName()
	if cmd.DeviceName != nil && strings.TrimSpace(*cmd.DeviceName) != "" {
		devName = strings.TrimSpace(*cmd.DeviceName)
	}
	plat := protocol.RemotePlatformCli
	var res protocol.AuthLoginResult
	if f := client.ForTarget(server, nil).Ask(ctx, protocol.EndpointAuthRegister.Op(), protocol.AuthRegisterRequest{
		InviteCode:  cmd.Invite,
		Handle:      cmd.Handle,
		DisplayName: display,
		Email:       cmd.Email,
		Password:    pw,
		DeviceName:  &devName,
		Platform:    &plat,
	}, &res); f != nil {
		return f
	}
	return saveTeamLoginAuth(client, server, res)
}

func runAuthTokenList(ctx context.Context, client *Client) *Failure {
	var rows []protocol.UserTokenSummary
	if f := client.Ask(ctx, protocol.EndpointAuthTokenList.Op(), nil, &rows); f != nil {
		return f
	}
	return emitOut(client, rows, func() string {
		if len(rows) == 0 {
			return "no tokens"
		}
		lines := make([]string, 0, len(rows))
		for _, t := range rows {
			status := "active"
			if t.RevokedAt != nil {
				status = "revoked"
			}
			lines = append(lines, Line(t.Id, string(t.Kind), t.Name, t.TokenPrefix, status))
		}
		return strings.Join(lines, "\n")
	})
}

func runAuthTokenCreate(ctx context.Context, client *Client, cmd AuthTokenCreateCmd) *Failure {
	if client.DryRun {
		return NoDryRun("auth token create")
	}
	var res protocol.UserTokenCreateResult
	if f := client.Ask(ctx, protocol.EndpointAuthTokenCreate.Op(), protocol.UserTokenCreateRequest{
		Name:          cmd.Name,
		ExpiresInDays: cmd.Days,
		Scope:         cmd.Scope,
	}, &res); f != nil {
		return f
	}
	return emitOut(client, res, func() string {
		return strings.Join([]string{
			Line("token-id", res.TokenSummary.Id, res.TokenSummary.Name),
			Line("token", res.Token),
		}, "\n")
	})
}

func runAuthTokenRevoke(ctx context.Context, client *Client, id string) *Failure {
	return mutateRawPrint(ctx, client, "auth token revoke", protocol.EndpointAuthTokenRevoke.Op(), "", protocol.UserTokenRevokeRequest{Id: id})
}

func runUserMe(ctx context.Context, client *Client) *Failure {
	var me protocol.UserSummary
	if f := client.Ask(ctx, protocol.EndpointUserMe.Op(), nil, &me); f != nil {
		return f
	}
	return emitOut(client, me, func() string {
		return Line(me.Id, "@"+me.Handle, me.DisplayName, string(me.Role), string(me.Status))
	})
}

func runUserList(ctx context.Context, client *Client) *Failure {
	var users []protocol.UserSummary
	if f := client.Ask(ctx, protocol.EndpointUserList.Op(), nil, &users); f != nil {
		return f
	}
	return emitOut(client, users, func() string {
		if len(users) == 0 {
			return "no users"
		}
		lines := make([]string, 0, len(users))
		for _, u := range users {
			lines = append(lines, Line(u.Id, "@"+u.Handle, u.DisplayName, string(u.Role), string(u.Status)))
		}
		return strings.Join(lines, "\n")
	})
}

func runUserCreate(ctx context.Context, client *Client, cmd UserCreateCmd) *Failure {
	if client.DryRun {
		return NoDryRun("user create")
	}
	pw, fail := resolvePasswordArg(cmd.Password, cmd.PasswordEnv, false)
	if fail != nil {
		return fail
	}
	var pwPtr *string
	if pw != "" {
		pwPtr = &pw
	}
	display := cmd.Handle
	if cmd.Name != nil && strings.TrimSpace(*cmd.Name) != "" {
		display = strings.TrimSpace(*cmd.Name)
	}
	var rolePtr *protocol.UserRole
	if cmd.Role != nil && *cmd.Role != "" {
		r := protocol.UserRole(*cmd.Role)
		rolePtr = &r
	}
	var created protocol.UserSummary
	if f := client.Ask(ctx, protocol.EndpointUserCreate.Op(), protocol.UserCreateRequest{
		Handle:      cmd.Handle,
		DisplayName: display,
		Email:       cmd.Email,
		Password:    pwPtr,
		Role:        rolePtr,
	}, &created); f != nil {
		return f
	}
	return emitOut(client, created, func() string {
		return Line("created", created.Id, "@"+created.Handle, string(created.Role))
	})
}

func runUserUpdate(ctx context.Context, client *Client, cmd UserUpdateCmd) *Failure {
	if client.DryRun {
		return NoDryRun("user update")
	}
	req := protocol.UserUpdateRequest{
		Id:          cmd.ID,
		DisplayName: cmd.Name,
		Email:       cmd.Email,
	}
	if cmd.Role != nil && *cmd.Role != "" {
		r := protocol.UserRole(*cmd.Role)
		req.Role = &r
	}
	if cmd.Status != nil && *cmd.Status != "" {
		st := protocol.UserStatus(*cmd.Status)
		req.Status = &st
	}
	var updated protocol.UserSummary
	if f := client.Ask(ctx, protocol.EndpointUserUpdate.Op(), req, &updated); f != nil {
		return f
	}
	return emitOut(client, updated, func() string {
		return Line("updated", updated.Id, "@"+updated.Handle, string(updated.Role), string(updated.Status))
	})
}

func runUserProfile(ctx context.Context, client *Client, cmd UserProfileCmd) *Failure {
	if client.DryRun {
		return NoDryRun("user profile")
	}
	var updated protocol.UserSummary
	if f := client.Ask(ctx, protocol.EndpointUserProfileUpdate.Op(), protocol.UserProfileUpdateRequest{
		DisplayName: cmd.Name,
		Email:       cmd.Email,
		AvatarUrl:   cmd.Avatar,
	}, &updated); f != nil {
		return f
	}
	return emitOut(client, updated, func() string {
		return Line("updated", updated.Id, "@"+updated.Handle, updated.DisplayName)
	})
}

func runUserInviteCreate(ctx context.Context, client *Client, cmd UserInviteCreateCmd) *Failure {
	if client.DryRun {
		return NoDryRun("user invite create")
	}
	req := protocol.UserInviteCreateRequest{
		MaxUses:        cmd.MaxUses,
		ExpiresInHours: cmd.Hours,
	}
	if cmd.Role != nil && *cmd.Role != "" {
		r := protocol.UserRole(*cmd.Role)
		req.Role = &r
	}
	var inv protocol.UserInviteSummary
	if f := client.Ask(ctx, protocol.EndpointUserInviteCreate.Op(), req, &inv); f != nil {
		return f
	}
	return emitOut(client, inv, func() string {
		return Line("invite", inv.Code, string(inv.Role), fmt.Sprintf("max=%d", inv.MaxUses))
	})
}

func runUserInviteList(ctx context.Context, client *Client) *Failure {
	var rows []protocol.UserInviteSummary
	if f := client.Ask(ctx, protocol.EndpointUserInviteList.Op(), nil, &rows); f != nil {
		return f
	}
	return emitOut(client, rows, func() string {
		if len(rows) == 0 {
			return "no invites"
		}
		lines := make([]string, 0, len(rows))
		for _, inv := range rows {
			lines = append(lines, Line(inv.Code, string(inv.Role), fmt.Sprintf("%d/%d", inv.UsedCount, inv.MaxUses)))
		}
		return strings.Join(lines, "\n")
	})
}

func runUserInviteRevoke(ctx context.Context, client *Client, code string) *Failure {
	return mutateRawPrint(ctx, client, "user invite revoke", protocol.EndpointUserInviteRevoke.Op(), "", protocol.UserInviteRevokeRequest{Code: code})
}

func dispatchUserCommand(ctx context.Context, client *Client, cmdPath string, root *RootCLI) (*Failure, bool) {
	switch cmdPath {
	case "auth bootstrap":
		return runAuthBootstrap(ctx, client, root.Auth.Bootstrap), true
	case "auth register":
		return runAuthRegister(ctx, client, root.Auth.Register), true
	case "auth token list":
		return runAuthTokenList(ctx, client), true
	case "auth token create":
		return runAuthTokenCreate(ctx, client, root.Auth.Token.Create), true
	case "auth token revoke":
		return runAuthTokenRevoke(ctx, client, root.Auth.Token.Revoke.ID), true
	case "user me":
		return runUserMe(ctx, client), true
	case "user list":
		return runUserList(ctx, client), true
	case "user create":
		return runUserCreate(ctx, client, root.User.Create), true
	case "user update":
		return runUserUpdate(ctx, client, root.User.Update), true
	case "user profile":
		return runUserProfile(ctx, client, root.User.Profile), true
	case "user invite create":
		return runUserInviteCreate(ctx, client, root.User.Invite.Create), true
	case "user invite list":
		return runUserInviteList(ctx, client), true
	case "user invite revoke":
		return runUserInviteRevoke(ctx, client, root.User.Invite.Revoke.Code), true
	default:
		return nil, false
	}
}
