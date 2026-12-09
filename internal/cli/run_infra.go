package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/core"
)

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

func runAuthLogin(ctx context.Context, client *Client, cmd AuthLoginCmd) *Failure {
	if client.DryRun {
		return NoDryRun("auth login")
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
	if fail := client.ForTarget(server, nil).Ask(ctx, "remote.pair.exchange", remotePairExchangeReq{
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
	if fail := client.ForTarget(server, &token).Ask(ctx, "remote.whoami", nil, &whoami); fail != nil {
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
		report.Connected = health.OK
		report.Version = strings.TrimSpace(health.Version)
		if !health.OK {
			recordErr(NewFailure(ExitOther, "Server", "server reported unhealthy"))
		} else {
			var whoami remoteWhoamiResp
			wFail := client.Ask(ctx, "remote.whoami", nil, &whoami)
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
		if f := revokeClient.Ask(ctx, "remote.device.revoke", remoteDeviceRevokeReq{ID: devID}, nil); f != nil {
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
	if fail := client.Ask(ctx, "remote.status", nil, &st); fail != nil {
		return fail
	}
	client.Output.Show(st, func() string { return formatRemoteStatus(st) })
	return nil
}

func runRemoteEnable(ctx context.Context, client *Client, cmd RemoteEnableCmd) *Failure {
	var st remoteStatusResp
	return client.Mutate(ctx, "remote enable", "remote.enable", "", remoteEnableReq{
		BindAddr: cmd.Bind,
		Port:     cmd.Port,
	}, &st, func() string { return formatRemoteStatus(st) })
}

func runRemoteDisable(ctx context.Context, client *Client) *Failure {
	var st remoteStatusResp
	return client.Mutate(ctx, "remote disable", "remote.disable", "", nil, &st, func() string { return formatRemoteStatus(st) })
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
	if fail := client.Ask(ctx, "remote.pair.create", payload, &resp); fail != nil {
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
	return client.Mutate(ctx, "remote revoke", "remote.device.revoke", "", remoteDeviceRevokeReq{ID: id}, nil, func() string {
		return "revoked " + id
	})
}

// ── State command ────────────────────────────────────────────────────────────

type sliceSeqHeader struct {
	Seq int64 `json:"seq"`
}

func runState(ctx context.Context, client *Client, cmd StateCmd) *Failure {
	if cmd.Watch {
		if cmd.Slice == "" {
			return UsageFailure("MissingOption", "--watch requires --slice <board|sessions|collab|inbox|ops|farm>")
		}
		var timeout time.Duration
		if cmd.Timeout > 0 {
			timeout = time.Duration(cmd.Timeout) * time.Second
		}
		return client.SSE(ctx, "/api/v1/slice/"+cmd.Slice, timeout, func(data string) (bool, *Failure) {
			return true, showSliceJSON(client, cmd.Slice, data)
		})
	}

	if cmd.Slice != "" {
		text, fail := client.GetText(ctx, "/api/v1/slice/"+cmd.Slice+"?once=1")
		if fail != nil {
			return fail
		}
		return showSliceJSON(client, cmd.Slice, text)
	}

	// Assemble full SliceBundle across all 6 slices.
	slicesList := []string{"board", "sessions", "collab", "inbox", "ops", "farm"}
	rawSlices := make(map[string]json.RawMessage, len(slicesList))
	var maxSeq int64
	for _, kind := range slicesList {
		text, fail := client.GetText(ctx, "/api/v1/slice/"+kind+"?once=1")
		if fail != nil {
			return fail
		}
		raw := json.RawMessage(strings.TrimSpace(text))
		var hdr sliceSeqHeader
		if err := json.Unmarshal(raw, &hdr); err == nil && hdr.Seq > maxSeq {
			maxSeq = hdr.Seq
		}
		rawSlices[kind] = raw
	}
	bundle := struct {
		Seq      int64           `json:"seq"`
		Board    json.RawMessage `json:"board"`
		Sessions json.RawMessage `json:"sessions"`
		Collab   json.RawMessage `json:"collab"`
		Inbox    json.RawMessage `json:"inbox"`
		Ops      json.RawMessage `json:"ops"`
		Farm     json.RawMessage `json:"farm"`
	}{
		Seq:      maxSeq,
		Board:    rawSlices["board"],
		Sessions: rawSlices["sessions"],
		Collab:   rawSlices["collab"],
		Inbox:    rawSlices["inbox"],
		Ops:      rawSlices["ops"],
		Farm:     rawSlices["farm"],
	}
	client.Output.Show(bundle, func() string {
		return Line(fmt.Sprintf("seq %d", maxSeq), "slices 6")
	})
	return nil
}

func showSliceJSON(client *Client, kind, data string) *Failure {
	raw := json.RawMessage(strings.TrimSpace(data))
	var hdr sliceSeqHeader
	if err := json.Unmarshal(raw, &hdr); err != nil {
		return NewFailure(ExitOther, "Server", fmt.Sprintf("invalid %s slice JSON: %v", kind, err))
	}
	client.Output.Show(raw, func() string {
		return Line(kind, fmt.Sprintf("seq %d", hdr.Seq))
	})
	return nil
}

// ── Doctor command ───────────────────────────────────────────────────────────

type doctorCheck struct {
	Check     string          `json:"check"`
	OK        bool            `json:"ok"`
	Channel   string          `json:"channel,omitempty"`
	Home      string          `json:"home,omitempty"`
	Server    string          `json:"server,omitempty"`
	From      string          `json:"from,omitempty"`
	Path      string          `json:"path,omitempty"`
	Count     *int            `json:"count,omitempty"`
	Latest    string          `json:"latest,omitempty"`
	Version   string          `json:"version,omitempty"`
	Seq       *int64          `json:"seq,omitempty"`
	Installed []string        `json:"installed,omitempty"`
	Metrics   json.RawMessage `json:"metrics,omitempty"`
	Why       string          `json:"why,omitempty"`
	Next      []NextHint      `json:"next,omitempty"`
}

func (d doctorCheck) textLine() string {
	status := "ok"
	if !d.OK {
		status = "fail"
	}
	switch d.Check {
	case "home":
		return Line("home", status, d.Channel, d.Server, d.From, d.Home)
	case "logs":
		return Line("logs", status, d.Path, d.Why)
	case "crashes":
		if d.Latest != "" {
			return Line("crashes", status, fmt.Sprintf("%d report(s), latest: %s", *d.Count, d.Latest))
		}
		return Line("crashes", status, "none")
	case "server":
		return Line("server", status, d.Version, d.Why)
	case "state":
		if d.Seq != nil {
			return Line("state", status, fmt.Sprintf("seq %d", *d.Seq))
		}
		return Line("state", status, d.Why)
	case "runtimes":
		if len(d.Installed) > 0 {
			return Line("runtimes", status, strings.Join(d.Installed, ", "))
		}
		return Line("runtimes", status, d.Why)
	case "metrics":
		if d.OK {
			return Line("metrics", status, "snapshot collected")
		}
		return Line("metrics", status, d.Why)
	default:
		return Line(d.Check, status, d.Why)
	}
}

func runDoctor(ctx context.Context, client *Client, cmd DoctorCmd) *Failure {
	from := string(client.ServerSource)
	if client.ServerSource == ServerSourceFlag || client.ServerSource == ServerSourceEnv {
		from = "override"
	}
	checks := []doctorCheck{
		{
			Check:   "home",
			OK:      true,
			Channel: CurrentChannel(),
			Home:    client.Home,
			Server:  client.Server,
			From:    from,
		},
		doctorLogsCheck(client.Home),
		doctorCrashesCheck(client.Home),
	}

	health, fail := client.ProbeHealth(ctx)
	if fail != nil {
		checks = append(checks, doctorCheck{
			Check: "server",
			OK:    false,
			Why:   fail.Message,
		})
		renderDoctor(client, checks)
		return NewFailure(ExitUnreachable, "Doctor", fmt.Sprintf("server unreachable at %s", client.Server))
	}
	checks = append(checks, doctorCheck{
		Check:   "server",
		OK:      health.OK,
		Version: health.Version,
	})

	timeoutSecs := cmd.Timeout
	if timeoutSecs < 1 {
		timeoutSecs = 5
	}
	var seq int64
	if sseFail := client.SSE(ctx, "/api/v1/slice/board", time.Duration(timeoutSecs)*time.Second, func(data string) (bool, *Failure) {
		var hdr sliceSeqHeader
		if err := json.Unmarshal([]byte(data), &hdr); err != nil {
			return false, NewFailure(ExitOther, "Server", err.Error())
		}
		seq = hdr.Seq
		return false, nil
	}); sseFail != nil {
		checks = append(checks, doctorCheck{Check: "state", OK: false, Why: sseFail.Message})
	} else {
		s := seq
		checks = append(checks, doctorCheck{Check: "state", OK: true, Seq: &s})
	}

	var runtimes []struct {
		ID           string          `json:"id"`
		Installation json.RawMessage `json:"installation"`
	}
	if rtFail := client.Ask(ctx, "runtime.list", nil, &runtimes); rtFail == nil {
		var installed []string
		for _, rt := range runtimes {
			if isRuntimeInstallationAvailable(rt.Installation) {
				installed = append(installed, rt.ID)
			}
		}
		if len(installed) == 0 {
			checks = append(checks, doctorCheck{Check: "runtimes", OK: false, Why: "no coding runtimes available"})
		} else {
			checks = append(checks, doctorCheck{Check: "runtimes", OK: true, Installed: installed})
		}
	}

	if cmd.Metrics {
		raw, mFail := client.AskRaw(ctx, "debug.snapshot", nil)
		if mFail != nil {
			checks = append(checks, doctorCheck{Check: "metrics", OK: false, Why: mFail.Message})
		} else {
			checks = append(checks, doctorCheck{Check: "metrics", OK: true, Metrics: raw})
		}
	}

	renderDoctor(client, checks)
	var failedNames []string
	for _, c := range checks {
		if !c.OK {
			failedNames = append(failedNames, c.Check)
		}
	}
	if len(failedNames) > 0 {
		return NewFailure(ExitOther, "Doctor", "checks failed: "+strings.Join(failedNames, ", "))
	}
	return nil
}

func renderDoctor(client *Client, checks []doctorCheck) {
	client.Output.Show(checks, func() string {
		return FormatList(checks, "", func(c doctorCheck) string { return c.textLine() })
	})
}

func isRuntimeInstallationAvailable(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var inst protocol.Installation
	if err := json.Unmarshal(raw, &inst); err == nil {
		return inst.Status == protocol.InstallationStatusAvailable
	}
	var statusObj struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &statusObj); err == nil && statusObj.Status != "" {
		return statusObj.Status == string(protocol.InstallationStatusAvailable)
	}
	var statusStr string
	if err := json.Unmarshal(raw, &statusStr); err == nil {
		return statusStr == string(protocol.InstallationStatusAvailable)
	}
	return false
}

func doctorLogsCheck(home string) doctorCheck {
	dir := filepath.Join(home, "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return doctorCheck{Check: "logs", OK: false, Why: fmt.Sprintf("cannot create %s: %v", dir, err)}
	}
	probe := filepath.Join(dir, ".doctor-write-probe")
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return doctorCheck{Check: "logs", OK: false, Why: fmt.Sprintf("%s is not writable: %v", dir, err)}
	}
	_ = os.Remove(probe)
	return doctorCheck{Check: "logs", OK: true, Path: dir}
}

func doctorCrashesCheck(home string) doctorCheck {
	dir := filepath.Join(home, "crash")
	entries, _ := os.ReadDir(dir)
	var reports []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".txt") {
			reports = append(reports, filepath.Join(dir, e.Name()))
		}
	}
	slices.Sort(reports)
	n := len(reports)
	latest := ""
	if n > 0 {
		latest = reports[n-1]
	}
	return doctorCheck{Check: "crashes", OK: true, Count: &n, Latest: latest}
}

// ── Setting & Machine commands ───────────────────────────────────────────────

type settingUpdateReq struct {
	Locale         *string `json:"locale,omitempty"`
	DeepseekAPIKey *string `json:"deepseekApiKey,omitempty"`
	GithubToken    *string `json:"githubToken,omitempty"`
}

func runSetting(ctx context.Context, client *Client, action string, fields SettingFields) *Failure {
	switch action {
	case "setting get":
		return callRawPrint(ctx, client, "setting.get", nil)
	case "setting update":
		req := settingUpdateReq{Locale: fields.Locale, DeepseekAPIKey: fields.DeepSeekKey, GithubToken: fields.GitHubToken}
		return client.Mutate(ctx, "setting update", "setting.update", "", req, nil, nil)
	case "setting validate":
		req := settingUpdateReq{Locale: fields.Locale, DeepseekAPIKey: fields.DeepSeekKey, GithubToken: fields.GitHubToken}
		return callRawPrint(ctx, client, "setting.validate", req)
	default:
		return UsageFailure("UnknownSubcommand", action)
	}
}
