package cli

import (
	"context"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
)

func dispatchRemoteCommand(ctx context.Context, client *Client, cmdPath string, root *RootCLI) (*Failure, bool) {
	switch cmdPath {
	case "auth login":
		return runAuthLogin(ctx, client, root.Auth.Login), true
	case "auth whoami":
		return runAuthStatus(ctx, client, true), true
	case "auth status":
		return runAuthStatus(ctx, client, false), true
	case "auth logout":
		return runAuthLogout(ctx, client, root.Auth.Logout), true
	case "remote status":
		return runRemoteStatus(ctx, client), true
	case "remote enable":
		return runRemoteEnable(ctx, client, root.Remote.Enable), true
	case "remote disable":
		return runRemoteDisable(ctx, client), true
	case "remote code":
		return runRemoteCode(ctx, client, root.Remote.Code), true
	case "remote revoke":
		return runRemoteRevoke(ctx, client, root.Remote.Revoke), true
	case "machine list":
		return callRawPrint(ctx, client, protocol.OpMachineList.Op(), nil), true
	case "machine up":
		return runMachineUp(ctx, client, root.Machine.Up), true
	case "machine exec":
		return runMachineExec(ctx, client, root.Machine.Exec), true
	default:
		return nil, false
	}
}

// ── Auth wire types ──────────────────────────────────────────────────────────

type remoteDeviceSummary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Platform  string `json:"platform"`
	Scope     string `json:"scope"`
	RevokedAt *int64 `json:"revokedAt,omitempty"`
}

type remotePairExchangeReq struct {
	Code       string `json:"code"`
	DeviceName string `json:"deviceName"`
	Platform   string `json:"platform"`
	Scope      string `json:"scope,omitempty"`
}

type remotePairExchangeResp struct {
	Token      string              `json:"token"`
	ServerName string              `json:"serverName,omitempty"`
	Device     remoteDeviceSummary `json:"device"`
}

type remoteWhoamiResp struct {
	Caller     string               `json:"caller,omitempty"`
	ServerName string               `json:"serverName,omitempty"`
	Version    string               `json:"version,omitempty"`
	Device     *remoteDeviceSummary `json:"device,omitempty"`
}

type remoteDeviceRevokeReq struct {
	ID string `json:"id"`
}

type authLoginOutput struct {
	Server     string `json:"server"`
	ServerName string `json:"serverName,omitempty"`
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
	Scope      string `json:"scope,omitempty"`
	AuthFile   string `json:"authFile"`
	TokenHint  string `json:"tokenHint"`
}

type authStatusReport struct {
	Server        string `json:"server"`
	ServerSource  string `json:"serverSource"`
	AuthMode      string `json:"authMode"`
	TokenSource   string `json:"tokenSource"`
	DeviceID      string `json:"deviceId,omitempty"`
	DeviceName    string `json:"deviceName,omitempty"`
	ServerName    string `json:"serverName,omitempty"`
	Scope         string `json:"scope,omitempty"`
	Caller        string `json:"caller,omitempty"`
	Connected     bool   `json:"connected"`
	Authenticated *bool  `json:"authenticated,omitempty"`
	Version       string `json:"version,omitempty"`
	Error         string `json:"error,omitempty"`
}

type authLogoutOutput struct {
	Removed     bool   `json:"removed"`
	Revoked     bool   `json:"revoked"`
	DeviceID    string `json:"deviceId,omitempty"`
	RevokeError string `json:"revokeError,omitempty"`
}

func runAuthLogin(ctx context.Context, client *Client, cmd AuthLoginCmd) *Failure {
	if client.DryRun {
		return NoDryRun("auth login")
	}
	if cmd.User != nil {
		return runAuthPasswordLogin(ctx, client, cmd)
	}
	if cmd.PairURL != nil && cmd.Code != nil {
		return UsageFailure("ConflictingOption", "use either --pair-url or --code, not both")
	}
	if client.hasFlagToken && (cmd.Code != nil || cmd.PairURL != nil) {
		return UsageFailure("ConflictingOption", "use either --token or --code/--pair-url, not both")
	}

	reqName, hasName, fail := NonEmptyOpt(cmd.Name, "--name")
	if fail != nil {
		return fail
	}
	reqScope, hasScope, fail := NonEmptyOpt(cmd.Scope, "--scope")
	if fail != nil {
		return fail
	}

	var saved AuthConfig
	switch {
	case cmd.PairURL != nil:
		parsed, err := ParsePairURL(*cmd.PairURL)
		if err != nil {
			return err
		}
		if pos := strings.TrimSpace(cmd.ServerURL); pos != "" {
			norm, err := NormalizeServerURL(pos)
			if err != nil {
				return err
			}
			if !SameServer(norm, parsed.Server) {
				return UsageFailure("ConflictingOption", fmt.Sprintf("SERVER_URL (%s) conflicts with url inside --pair-url (%s)", norm, parsed.Server))
			}
		}
		devName := reqName
		if !hasName {
			devName = DefaultDeviceName()
		}
		scope := reqScope
		if !hasScope {
			scope = parsed.Scope
		}
		if scope == "" {
			scope = ScopeDefault
		}
		cfg, err := exchangePairCode(ctx, client, parsed.Server, parsed.Code, devName, scope)
		if err != nil {
			return err
		}
		saved = cfg

	case cmd.Code != nil:
		code, _, err := NonEmptyOpt(cmd.Code, "--code")
		if err != nil {
			return err
		}
		server, err := resolveTargetServerForLogin(client, cmd.ServerURL, "provide SERVER_URL (or --server / --pair-url) when using --code")
		if err != nil {
			return err
		}
		devName := reqName
		if !hasName {
			devName = DefaultDeviceName()
		}
		scope := reqScope
		if !hasScope {
			scope = ScopeDefault
		}
		cfg, err := exchangePairCode(ctx, client, server, code, devName, scope)
		if err != nil {
			return err
		}
		saved = cfg

	case client.hasFlagToken || client.hasEnvToken:
		tok := client.flagToken
		if !client.hasFlagToken {
			tok = client.envToken
		}
		server, err := resolveTargetServerForLogin(client, cmd.ServerURL, "provide SERVER_URL (or --server) when logging in with --token")
		if err != nil {
			return err
		}
		cfg, err := loginWithToken(ctx, client, server, tok, reqName, reqScope)
		if err != nil {
			return err
		}
		saved = cfg

	default:
		return UsageFailure("MissingArgument", "provide --code <CODE>, --pair-url <vibevalley://pair?...>, or --token <TOKEN>")
	}

	savedPath, fail := SaveAuth(client.Home, saved)
	if fail != nil {
		return fail
	}
	out := authLoginOutput{
		Server:     saved.Server,
		ServerName: saved.ServerName,
		DeviceID:   saved.DeviceID,
		DeviceName: saved.DeviceName,
		Scope:      saved.Scope,
		AuthFile:   savedPath,
		TokenHint:  saved.Token.Hint(),
	}
	client.Output.Show(out, func() string {
		lines := []string{
			Line("server", out.Server, out.ServerName),
			Line("device", out.DeviceID, out.DeviceName),
		}
		if out.Scope != "" {
			lines = append(lines, Line("scope", out.Scope))
		}
		lines = append(lines, Line("token", out.TokenHint), Line("saved", out.AuthFile))
		return strings.Join(lines, "\n")
	})
	return nil
}

func exchangePairCode(ctx context.Context, client *Client, server, code, deviceName, scope string) (AuthConfig, *Failure) {
	var resp remotePairExchangeResp
	if fail := client.ForTarget(server, nil).Ask(ctx, protocol.OpRemotePairExchange.Op(), remotePairExchangeReq{
		Code:       code,
		DeviceName: deviceName,
		Platform:   "cli",
		Scope:      scope,
	}, &resp); fail != nil {
		return AuthConfig{}, fail
	}
	return AuthConfig{
		Server:     server,
		Token:      core.NewSecret(resp.Token),
		DeviceID:   resp.Device.ID,
		DeviceName: resp.Device.Name,
		ServerName: strings.TrimSpace(resp.ServerName),
		Scope:      strings.TrimSpace(resp.Device.Scope),
	}, nil
}

func loginWithToken(ctx context.Context, client *Client, server string, token core.Secret[string], reqName, reqScope string) (AuthConfig, *Failure) {
	var whoami remoteWhoamiResp
	if fail := client.ForTarget(server, &token).Ask(ctx, protocol.OpRemoteWhoami.Op(), nil, &whoami); fail != nil {
		return AuthConfig{}, fail
	}
	devID := ""
	devName := reqName
	scope := reqScope
	if whoami.Device != nil {
		devID = whoami.Device.ID
		if devName == "" {
			devName = strings.TrimSpace(whoami.Device.Name)
		}
		if s := strings.TrimSpace(whoami.Device.Scope); s != "" {
			scope = s
		}
	}
	if devName == "" {
		devName = DefaultDeviceName()
	}
	return AuthConfig{
		Server:     server,
		Token:      token,
		DeviceID:   devID,
		DeviceName: devName,
		ServerName: strings.TrimSpace(whoami.ServerName),
		Scope:      scope,
	}, nil
}

func runAuthStatus(ctx context.Context, client *Client, failOnError bool) *Failure {
	mode := "local-loopback"
	if client.HasToken() {
		mode = "remote-bearer"
	}
	report := authStatusReport{
		Server:       client.Server,
		ServerSource: string(client.ServerSource),
		AuthMode:     mode,
		TokenSource:  string(client.TokenSource),
	}
	if client.TokenSource == TokenSourceAuthFile && client.StoredAuth() != nil {
		st := client.StoredAuth()
		report.DeviceID = strings.TrimSpace(st.DeviceID)
		report.DeviceName = strings.TrimSpace(st.DeviceName)
		report.ServerName = strings.TrimSpace(st.ServerName)
		report.Scope = strings.TrimSpace(st.Scope)
	}

	var probeFail *Failure
	recordErr := func(f *Failure) {
		report.Error = f.Message
		probeFail = f
	}

	health, fail := client.ProbeHealth(ctx)
	if fail != nil {
		if fail.Status != nil && (*fail.Status == 401 || *fail.Status == 403) {
			report.Connected = true
			authOK := false
			report.Authenticated = &authOK
		}
		recordErr(fail)
	} else {
		report.Connected = health.Ok
		report.Version = strings.TrimSpace(health.Version)
		if !health.Ok {
			recordErr(NewFailure(ExitOther, "Server", "server reported unhealthy"))
		} else {
			var whoami remoteWhoamiResp
			wFail := client.Ask(ctx, protocol.OpRemoteWhoami.Op(), nil, &whoami)
			if mode == "remote-bearer" {
				if wFail != nil {
					authOK := false
					report.Authenticated = &authOK
					recordErr(wFail)
				} else {
					authOK := true
					report.Authenticated = &authOK
					applyWhoami(&report, whoami, true)
				}
			} else if wFail == nil {
				applyWhoami(&report, whoami, false)
			}
		}
	}

	client.Output.Show(report, func() string {
		tokSrc := report.TokenSource
		if tokSrc == "none" {
			tokSrc = ""
		}
		lines := []string{
			Line("server", report.Server, report.ServerSource),
			Line("mode", report.AuthMode, tokSrc),
		}
		if report.DeviceID != "" || report.DeviceName != "" {
			lines = append(lines, Line("device", report.DeviceID, report.DeviceName))
		}
		if report.Scope != "" {
			lines = append(lines, Line("scope", report.Scope))
		}
		if report.ServerName != "" {
			lines = append(lines, Line("server-name", report.ServerName))
		}
		if report.Connected {
			lines = append(lines, Line("connectivity", "ok", report.Version))
		} else {
			lines = append(lines, Line("connectivity", "unreachable", report.Error))
		}
		if report.Authenticated != nil {
			if *report.Authenticated {
				lines = append(lines, Line("auth", "ok", report.Caller))
			} else {
				lines = append(lines, Line("auth", "failed", report.Error))
			}
		} else if report.Caller != "" {
			lines = append(lines, Line("caller", report.Caller))
		}
		return strings.Join(lines, "\n")
	})

	if failOnError && probeFail != nil {
		return probeFail
	}
	return nil
}

func runAuthLogout(ctx context.Context, client *Client, cmd AuthLogoutCmd) *Failure {
	if client.DryRun {
		return NoDryRun("auth logout")
	}
	stored, fail := LoadAuth(client.Home)
	if fail != nil {
		return fail
	}
	var devID string
	if stored != nil {
		devID = strings.TrimSpace(stored.DeviceID)
	}
	revoked := false
	revokeErr := ""
	if cmd.Revoke && stored != nil && devID != "" {
		revokeClient := client
		if client.ExplicitServer() == "" {
			tok := stored.Token
			revokeClient = client.ForTarget(stored.Server, &tok)
		}
		rawTok := stored.Token.Expose()
		var f *Failure
		if strings.HasPrefix(rawTok, "vv_ses_") || strings.HasPrefix(rawTok, "vv_pat_") {
			f = revokeClient.Ask(ctx, protocol.OpAuthLogout.Op(), nil, nil)
		} else {
			f = revokeClient.Ask(ctx, protocol.OpRemoteDeviceRevoke.Op(), remoteDeviceRevokeReq{ID: devID}, nil)
		}
		if f != nil {
			revokeErr = f.Message
		} else {
			revoked = true
		}
	}
	removed, fail := RemoveAuth(client.Home)
	if fail != nil {
		return fail
	}
	out := authLogoutOutput{
		Removed:     removed,
		Revoked:     revoked,
		DeviceID:    devID,
		RevokeError: revokeErr,
	}
	client.Output.Show(out, func() string {
		if !out.Removed {
			return "already logged out"
		}
		if out.Revoked {
			name := out.DeviceID
			if name == "" {
				name = "device"
			}
			return fmt.Sprintf("logged out (revoked %s)", name)
		}
		if out.RevokeError != "" {
			return fmt.Sprintf("logged out (revoke skipped: %s)", out.RevokeError)
		}
		return "logged out"
	})
	return nil
}

// ── Remote commands ──────────────────────────────────────────────────────────

type remoteStatusResp struct {
	Enabled         bool                  `json:"enabled"`
	Listening       bool                  `json:"listening"`
	URL             string                `json:"url,omitempty"`
	BindAddr        string                `json:"bindAddr,omitempty"`
	Port            uint16                `json:"port,omitempty"`
	LanIP           string                `json:"lanIp,omitempty"`
	TailscaleOnline bool                  `json:"tailscaleOnline"`
	TailscaleIP     string                `json:"tailscaleIp,omitempty"`
	TailscaleHost   string                `json:"tailscaleHost,omitempty"`
	Devices         []remoteDeviceSummary `json:"devices,omitempty"`
}

type remoteEnableReq struct {
	BindAddr *string `json:"bindAddr,omitempty"`
	Port     *uint16 `json:"port,omitempty"`
}

type remotePairCodeResp struct {
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expiresAt"`
	URL       string `json:"url"`
	PairURL   string `json:"pairUrl"`
	Scope     string `json:"scope,omitempty"`
}

func formatRemoteStatus(st remoteStatusResp) string {
	enabledStr := "disabled"
	if st.Enabled {
		enabledStr = "enabled"
	}
	listenStr := "stopped"
	if st.Listening {
		listenStr = "listening"
	}
	lines := []string{Line("remote", enabledStr, listenStr, st.URL)}
	if st.BindAddr != "" {
		lines = append(lines, Line("bind", fmt.Sprintf("%s:%d", st.BindAddr, st.Port)))
	}
	if st.LanIP != "" {
		lines = append(lines, Line("lan", st.LanIP))
	}
	if st.TailscaleOnline {
		lines = append(lines, Line("tailscale", "online", st.TailscaleIP, st.TailscaleHost))
	} else {
		lines = append(lines, Line("tailscale", "offline"))
	}
	for _, d := range st.Devices {
		state := "active"
		if d.RevokedAt != nil {
			state = "revoked"
		}
		lines = append(lines, "  "+Line(d.ID, d.Name, d.Platform, d.Scope, state))
	}
	return strings.Join(lines, "\n")
}

func runRemoteStatus(ctx context.Context, client *Client) *Failure {
	var st remoteStatusResp
	if fail := client.Ask(ctx, protocol.OpRemoteStatus.Op(), nil, &st); fail != nil {
		return fail
	}
	client.Output.Show(st, func() string { return formatRemoteStatus(st) })
	return nil
}

func runRemoteEnable(ctx context.Context, client *Client, cmd RemoteEnableCmd) *Failure {
	var st remoteStatusResp
	return client.Mutate(ctx, "remote enable", protocol.OpRemoteEnable.Op(), "", remoteEnableReq{
		BindAddr: cmd.Bind,
		Port:     cmd.Port,
	}, &st, func() string { return formatRemoteStatus(st) })
}

func runRemoteDisable(ctx context.Context, client *Client) *Failure {
	var st remoteStatusResp
	return client.Mutate(ctx, "remote disable", protocol.OpRemoteDisable.Op(), "", nil, &st, func() string { return formatRemoteStatus(st) })
}

func runRemoteCode(ctx context.Context, client *Client, cmd RemoteCodeCmd) *Failure {
	if client.DryRun {
		return NoDryRun("remote code")
	}
	scope, hasScope, fail := NonEmptyOpt(cmd.Scope, "--scope")
	if fail != nil {
		return fail
	}
	var payload any
	if hasScope {
		payload = struct {
			Scope string `json:"scope"`
		}{Scope: scope}
	}
	var resp remotePairCodeResp
	if fail := client.Ask(ctx, protocol.OpRemotePairCreate.Op(), payload, &resp); fail != nil {
		return fail
	}
	client.Output.Show(resp, func() string {
		return KVLines(
			KVRow{"code", resp.Code},
			KVRow{"expires", MinuteOf(resp.ExpiresAt)},
			KVRow{"url", resp.URL},
			KVRow{"pair-url", resp.PairURL},
			KVRow{"scope", resp.Scope},
		)
	})
	return nil
}

func runRemoteRevoke(ctx context.Context, client *Client, cmd RemoteRevokeCmd) *Failure {
	id := strings.TrimSpace(cmd.DeviceID)
	if id == "" {
		return UsageFailure("InvalidValue", "DEVICE_ID must not be empty")
	}
	return client.Mutate(ctx, "remote revoke", protocol.OpRemoteDeviceRevoke.Op(), "", remoteDeviceRevokeReq{ID: id}, nil, func() string {
		return "revoked " + id
	})
}
