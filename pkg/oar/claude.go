package oar

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"uuid"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	claudeID          = "claude"
	claudeOpenTimeout = 60 * time.Second
	claudeExitPlan    = "ExitPlanMode"
)

var claudeParentSessionMarkers = []string{
	"CLAUDECODE",
	"CLAUDE_CODE_SESSION_ID",
	"CLAUDE_CODE_CHILD_SESSION",
	"CLAUDE_CODE_SESSION_ATTENDED",
	"CLAUDE_CODE_CHROME_MCP_ORG_DENIED",
	"CLAUDE_CODE_EVAL_INTERVIEW_SESSION",
	"CLAUDE_CODE_BRIDGE_SESSION_ID",
	"CLAUDE_CODE_HOST_WORKTREE",
	"CLAUDE_CODE_HOST_WORKTREE_FENCE",
	"CLAUDE_CODE_ENTRYPOINT",
	"CLAUDE_CODE_MESSAGING_SOCKET",
	"CLAUDE_CODE_MESSAGING_TOKEN",
}

var claudeFileTools = []string{"Write", "Edit", "MultiEdit", "NotebookEdit"}

// ClaudeRuntime drives Claude Code via `claude -p --input-format stream-json --output-format stream-json`.
type claudeRuntime struct{}

func newClaudeRuntime() *claudeRuntime { return &claudeRuntime{} }

func (r *claudeRuntime) ID() string          { return claudeID }
func (r *claudeRuntime) DisplayName() string { return "Claude Code" }
func (r *claudeRuntime) RefusedOptions() []core.RefusableOption {
	return core.RuntimeRefusedOptions(claudeID)
}
func (r *claudeRuntime) ProbesStartAgent() bool { return false }

func (r *claudeRuntime) Capabilities() core.Capabilities {
	spec, _ := core.LookupRuntimeSpec(claudeID)
	return spec.Capabilities
}

func claudePermissionModeFlag(mode core.PermissionMode) string {
	switch mode.Effective() {
	case core.PermissionAcceptEdits:
		return "acceptEdits"
	case core.PermissionBypass:
		return "bypassPermissions"
	case core.PermissionPlan:
		return "plan"
	default:
		return "default"
	}
}

func claudePermissionModeOf(flag string) (core.PermissionMode, bool) {
	switch flag {
	case "default", "manual":
		return core.PermissionAsk, true
	case "acceptEdits":
		return core.PermissionAcceptEdits, true
	case "bypassPermissions":
		return core.PermissionBypass, true
	case "plan":
		return core.PermissionPlan, true
	default:
		return "", false
	}
}

// ClaudeLoginStatus interprets `claude auth status` output.
func claudeLoginStatus(ok bool, text string) core.LoginStatus {
	start := max(strings.IndexByte(text, '{'), 0)
	var status struct {
		LoggedIn *bool `json:"loggedIn"`
	}
	if json.Unmarshal([]byte(text[start:]), &status) == nil && status.LoggedIn != nil {
		if *status.LoggedIn {
			return core.LoginSignedIn
		}
		return core.LoginSignedOut
	}
	if ok {
		return core.LoginSignedIn
	}
	return core.LoginUnknown
}

var claudeLoginCheck = &core.LoginCheck{
	Args:   []string{"auth", "status"},
	Status: claudeLoginStatus,
}

// ClaudeLaunchArgs builds CLI arguments for launching Claude Code.
func claudeLaunchArgs(sessionID string, opts *core.SessionOptions) []string {
	args := []string{
		"-p",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--verbose",
		"--include-partial-messages",
		"--permission-prompt-tool", "stdio",
	}
	if opts.InheritsNativePermissions() {
		args = append(args, "--permission-mode", "default")
	} else {
		args = append(args,
			"--permission-mode", claudePermissionModeFlag(opts.PermissionMode),
			"--allow-dangerously-skip-permissions",
		)
	}
	args = append(args, "--include-hook-events")
	if opts.Fork != nil && strings.TrimSpace(opts.Fork.SessionID) != "" {
		args = append(args, "--resume", strings.TrimSpace(opts.Fork.SessionID), "--fork-session")
	} else if opts.Resume != nil {
		args = append(args, "--resume", sessionID)
	} else if !opts.Ephemeral {
		args = append(args, "--session-id", sessionID)
	}
	if opts.Ephemeral {
		args = append(args, "--no-session-persistence")
	}
	if opts.UserConfiguration == core.UserConfigExclude {
		args = append(args, "--setting-sources", "project,local")
	}
	if opts.Model != nil {
		args = append(args, "--model", *opts.Model)
	}
	if opts.SystemPrompt != nil {
		args = append(args, "--system-prompt", *opts.SystemPrompt)
	}
	if opts.AppendSystemPrompt != nil {
		args = append(args, "--append-system-prompt", *opts.AppendSystemPrompt)
	}
	if opts.Effort != nil {
		args = append(args, "--effort", *opts.Effort)
	}
	if len(opts.AllowedTools) > 0 {
		args = append(args, "--allowed-tools", strings.Join(opts.AllowedTools, ","))
	}
	for _, dir := range opts.AdditionalDirectories {
		args = append(args, "--add-dir", dir)
	}
	if len(bytes.TrimSpace(opts.OutputSchema)) > 0 && !bytes.Equal(bytes.TrimSpace(opts.OutputSchema), []byte("null")) {
		args = append(args, "--json-schema", string(opts.OutputSchema))
	}
	if len(opts.DisallowedTools) > 0 {
		args = append(args, "--disallowed-tools")
		args = append(args, opts.DisallowedTools...)
	}
	return args
}

// ClaudeControlResult is the outcome of a Claude CLI control_response reply.
type streamLaunch struct {
	runtime    string
	args       []string
	initialize json.RawMessage
	secretsDir string
}

type claudeStarted struct {
	shared *claudeShared
	init   json.RawMessage
}

func buildClaudeLaunch(sessionID string, opts *core.SessionOptions) (streamLaunch, error) {
	args := claudeLaunchArgs(sessionID, opts)
	var secretsDir string
	if len(opts.McpServers) > 0 {
		dir, err := core.PrivateDir("oar-claude-")
		if err != nil {
			return streamLaunch{}, err
		}
		mcpPath, err := core.WriteSecretFile(dir, "mcp.json", core.McpConfig(opts.McpServers))
		if err != nil {
			_ = os.RemoveAll(dir)
			return streamLaunch{}, err
		}
		args = append(args, "--mcp-config", mcpPath)
		secretsDir = dir
	}
	return streamLaunch{
		runtime:    claudeID,
		args:       args,
		initialize: json.RawMessage(`{"subtype":"initialize","hooks":null}`),
		secretsDir: secretsDir,
	}, nil
}

func startClaudeStream(ctx context.Context, binary string, opts *core.SessionOptions, sc *core.SessionCore, launch streamLaunch) (*claudeStarted, error) {
	timeout := claudeOpenTimeout
	if opts.RequestTimeout != nil {
		timeout = *opts.RequestTimeout
	}
	shared := &claudeShared{
		core:               sc,
		proc:               core.NewChildProcess(),
		projector:          newClaudeProjector(),
		pending:            core.NewPendingTable[claudePendingPermission](),
		asks:               make(map[string]*claudePendingAsk),
		modes:              newClaudeModes(opts.PermissionMode),
		inheritPermissions: opts.InheritsNativePermissions(),
		hostQuestions:      opts.HostsUserQuestions(),
		control:            core.NewPendingRPCCalls[string, claudeControlResult](),
		cwd:                opts.Cwd,
		timeout:            timeout,
		secretsDir:         launch.secretsDir,
	}
	var envRemove []string
	if launch.runtime == claudeID {
		envRemove = claudeParentSessionMarkers
	}
	child, err := core.SpawnLineChild(core.SpawnSpec{
		Label:     launch.runtime,
		Binary:    binary,
		Args:      launch.args,
		Cwd:       opts.Cwd,
		Env:       opts.Env,
		Options:   opts,
		EnvRemove: envRemove,
	}, shared.onLine, shared.onExit)
	if err != nil {
		shared.cleanupSecrets()
		return nil, err
	}
	shared.proc.Attach(child)
	if len(launch.initialize) == 0 {
		return &claudeStarted{shared: shared, init: json.RawMessage("null")}, nil
	}
	ch, cleanup, err := shared.sendControlRequest(launch.initialize)
	if err != nil {
		child.Kill(ctx)
		shared.cleanupSecrets()
		return nil, err
	}
	defer cleanup()
	timer := time.NewTimer(shared.timeout)
	defer timer.Stop()
	var initVal json.RawMessage
	select {
	case res := <-ch:
		if !res.OK {
			child.Kill(ctx)
			shared.cleanupSecrets()
			return nil, claudeOpenFailure(opts, res.Err)
		}
		initVal = res.Value
	case <-timer.C:
		child.Kill(ctx)
		shared.cleanupSecrets()
		return nil, core.ProtocolError(fmt.Sprintf("%s did not answer `initialize` in time", launch.runtime))
	case <-ctx.Done():
		child.Kill(context.Background())
		shared.cleanupSecrets()
		return nil, core.ProtocolError(ctx.Err().Error())
	}

	if opts.Resume != nil && launch.runtime == claudeID {
		baseTimeout := 5 * time.Second
		if opts.BaselineTimeout != nil {
			baseTimeout = *opts.BaselineTimeout
		}
		var baseline json.RawMessage
		if bCh, bClean, bErr := shared.sendControlRequest(struct {
			Subtype string `json:"subtype"`
		}{Subtype: "get_usage"}); bErr == nil {
			bt := time.NewTimer(baseTimeout)
			select {
			case res := <-bCh:
				if res.OK {
					baseline = res.Value
				}
			case <-bt.C:
			case <-ctx.Done():
			}
			bt.Stop()
			bClean()
		}
		if len(baseline) == 0 {
			baseline = json.RawMessage("null")
		}
		shared.core.ResumeMeter(baseline, "missing_resume_usage_fields")
	}
	return &claudeStarted{shared: shared, init: initVal}, nil
}

func claudeOpenFailure(opts *core.SessionOptions, message string) error {
	lowered := strings.ToLower(message)
	if opts.Resume != nil && (strings.Contains(lowered, "no conversation found") || strings.Contains(lowered, "session")) {
		return core.RejectedError("session_not_found: " + message)
	}
	if strings.Contains(lowered, "login") || strings.Contains(lowered, "api key") || strings.Contains(lowered, "authenticat") {
		return core.NotAvailableError(message)
	}
	return core.ProtocolError(message)
}

type wireClaudeInit struct {
	Commands []struct {
		Name         string `json:"name"`
		Description  string `json:"description"`
		ArgumentHint string `json:"argumentHint"`
	} `json:"commands"`
	Models []struct {
		Value         string  `json:"value"`
		DisplayName   string  `json:"displayName"`
		ResolvedModel *string `json:"resolvedModel"`
	} `json:"models"`
	Account json.RawMessage `json:"account"`
}

// ClaudeCommandsOf extracts SlashCommands from Claude's initialize reply.
func claudeCommandsOf(init json.RawMessage) []core.SlashCommand {
	var parsed wireClaudeInit
	if json.Unmarshal(init, &parsed) != nil {
		return nil
	}
	var out []core.SlashCommand
	for _, c := range parsed.Commands {
		if strings.TrimSpace(c.Name) == "" {
			continue
		}
		out = append(out, core.SlashCommand{
			Name:         c.Name,
			Description:  c.Description,
			ArgumentHint: c.ArgumentHint,
		})
	}
	return out
}

func claudeModelsOf(init json.RawMessage) []core.ModelInfo {
	var parsed wireClaudeInit
	if json.Unmarshal(init, &parsed) != nil {
		return nil
	}
	out := make([]core.ModelInfo, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		name := m.DisplayName
		if name == "" {
			name = m.Value
		}
		out = append(out, core.NewModelInfo(m.Value, name))
	}
	return out
}

func claudeResolvedModel(init json.RawMessage, requested *string) *string {
	wanted := "default"
	if requested != nil {
		wanted = *requested
	}
	var parsed wireClaudeInit
	if json.Unmarshal(init, &parsed) == nil {
		for _, m := range parsed.Models {
			if m.Value == wanted && m.ResolvedModel != nil {
				v := *m.ResolvedModel
				return &v
			}
		}
	}
	if requested != nil {
		v := *requested
		return &v
	}
	return nil
}

func openSDKStream(ctx context.Context, binary string, opts *core.SessionOptions, caps core.Capabilities, launch streamLaunch) (core.Session, error) {
	id := launch.runtime + "-pending"
	if opts.Resume != nil {
		id = *opts.Resume
	}
	sc, err := core.OpenSessionCore(launch.runtime, id, opts, opts.Model)
	if err != nil {
		if launch.secretsDir != "" {
			_ = os.RemoveAll(launch.secretsDir)
		}
		return nil, err
	}
	started, err := startClaudeStream(ctx, binary, opts, sc, launch)
	if err != nil {
		return nil, err
	}
	return finishClaudeOpen(started, opts, caps), nil
}

func finishClaudeOpen(started *claudeStarted, opts *core.SessionOptions, caps core.Capabilities) core.Session {
	shared := started.shared
	shared.core.EmitRoot(core.EventKind{
		Type:      core.EventSessionStarted,
		SessionID: shared.core.SessionID(),
		Model:     claudeResolvedModel(started.init, opts.Model),
	})
	if cmds := claudeCommandsOf(started.init); len(cmds) > 0 {
		shared.core.EmitRoot(core.EventKind{Type: core.EventCommandsAvailable, Commands: cmds})
	}
	shared.opened.Store(true)
	if msg, ok := shared.proc.ExitMessage(); ok {
		shared.proc.FinishExit(shared.core, msg)
	}
	cs := core.NewCoreSession(shared.core, &claudeDriver{shared: shared}, caps)
	cs.ApplySessionOptions(opts)
	return cs
}

func (r *claudeRuntime) Installation(ctx context.Context) core.Installation {
	return core.ProbeInstallationWith(ctx, claudeID, claudeLoginCheck)
}

func validateClaudeServiceTier(tier *string) (string, error) {
	if tier == nil || strings.TrimSpace(*tier) == "" {
		return "", nil
	}
	v := strings.ToLower(strings.TrimSpace(*tier))
	switch v {
	case "fast", "default":
		return v, nil
	default:
		return "", core.UnsupportedError("service_tier", fmt.Sprintf("claude supports service_tier `fast` or `default`, got %q", *tier))
	}
}

func (r *claudeRuntime) Open(ctx context.Context, opts core.SessionOptions) (core.Session, error) {
	if err := opts.Prepare(claudeID); err != nil {
		return nil, err
	}
	serviceTier, err := validateClaudeServiceTier(opts.ServiceTier)
	if err != nil {
		return nil, err
	}
	if opts.Resume != nil && strings.TrimSpace(*opts.Resume) == "" {
		return nil, core.UnsupportedError("resume", fmt.Sprintf("invalid empty Claude session id: %q", *opts.Resume))
	}
	if opts.Fork != nil && strings.TrimSpace(opts.Fork.SessionID) == "" {
		return nil, core.UnsupportedError("fork", "invalid empty Claude fork session id")
	}
	binary, err := opts.ResolveBinary(claudeID)
	if err != nil {
		return nil, err
	}
	sessionID := uuid.New().String()
	if opts.Resume != nil {
		sessionID = *opts.Resume
	}
	sc, err := core.OpenSessionCore(claudeID, sessionID, &opts, opts.Model)
	if err != nil {
		return nil, err
	}
	if opts.Ephemeral {
		sc.MarkUnresumable()
	}
	launch, err := buildClaudeLaunch(sessionID, &opts)
	if err != nil {
		return nil, err
	}
	started, err := startClaudeStream(ctx, binary, &opts, sc, launch)
	if err != nil {
		return nil, err
	}
	if serviceTier != "" {
		fastOn := serviceTier == "fast"
		_, _ = started.shared.call(ctx, "set_service_tier_failed", struct {
			Subtype  string `json:"subtype"`
			Settings struct {
				FastMode bool `json:"fastMode"`
			} `json:"settings"`
		}{
			Subtype: "apply_flag_settings",
			Settings: struct {
				FastMode bool `json:"fastMode"`
			}{FastMode: fastOn},
		})
	}
	return finishClaudeOpen(started, &opts, r.Capabilities()), nil
}

type wireClaudeRateWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    *string  `json:"resets_at"`
}

type wireClaudeUsageReply struct {
	RateLimitsAvailable *bool   `json:"rate_limits_available"`
	SubscriptionType    *string `json:"subscription_type"`
	RateLimits          *struct {
		FiveHour          *wireClaudeRateWindow `json:"five_hour"`
		SevenDay          *wireClaudeRateWindow `json:"seven_day"`
		SevenDayOAuthApps *wireClaudeRateWindow `json:"seven_day_oauth_apps"`
		SevenDayOpus      *wireClaudeRateWindow `json:"seven_day_opus"`
		SevenDaySonnet    *wireClaudeRateWindow `json:"seven_day_sonnet"`
		ExtraUsage        *struct {
			IsEnabled   *bool    `json:"is_enabled"`
			Utilization *float64 `json:"utilization"`
		} `json:"extra_usage"`
	} `json:"rate_limits"`
}

// ClaudeUsageOf projects Claude's `get_usage` reply into AccountUsage.
func claudeUsageOf(reply json.RawMessage, email *string) (*core.AccountUsage, bool) {
	var parsed wireClaudeUsageReply
	if json.Unmarshal(reply, &parsed) != nil {
		return nil, false
	}
	return claudeUsageFromReply(&parsed, email)
}

func claudeUsageFromReply(parsed *wireClaudeUsageReply, email *string) (*core.AccountUsage, bool) {
	if parsed.RateLimits == nil {
		return nil, false
	}
	const hourMs uint64 = 3_600_000
	const weekMs uint64 = 7 * 24 * hourMs
	var windows []core.UsageWindow
	add := func(label, key string, entry *wireClaudeRateWindow, durMs *uint64) {
		if entry == nil || entry.Utilization == nil {
			return
		}
		pct := *entry.Utilization
		if pct < 0.0 || pct > 100.0 {
			return
		}
		id := key
		windows = append(windows, core.UsageWindow{
			Label:      label,
			UsedRatio:  core.RatioFromPercent(pct),
			ResetsAt:   entry.ResetsAt,
			ID:         &id,
			DurationMs: durMs,
		})
	}
	fiveH := 5 * hourMs
	wk := weekMs
	add("Current session", "five_hour", parsed.RateLimits.FiveHour, &fiveH)
	add("Current week (all models)", "seven_day", parsed.RateLimits.SevenDay, &wk)
	add("Current week (OAuth apps)", "seven_day_oauth_apps", parsed.RateLimits.SevenDayOAuthApps, &wk)
	add("Current week (Opus)", "seven_day_opus", parsed.RateLimits.SevenDayOpus, &wk)
	add("Current week (Sonnet)", "seven_day_sonnet", parsed.RateLimits.SevenDaySonnet, &wk)

	includedExhausted := false
	for _, w := range windows {
		if w.UsedRatio >= 1.0 {
			includedExhausted = true
			break
		}
	}
	extraOpen := false
	if ex := parsed.RateLimits.ExtraUsage; ex != nil && ex.IsEnabled != nil && *ex.IsEnabled && ex.Utilization != nil {
		extraOpen = *ex.Utilization < 100.0
		id := "extra_usage"
		windows = append(windows, core.UsageWindow{
			Label:     "Extra usage",
			UsedRatio: *ex.Utilization / 100.0,
			ID:        &id,
		})
	}
	if len(windows) == 0 {
		return nil, false
	}
	var plan *string
	if parsed.SubscriptionType != nil {
		if trimmed := strings.TrimSpace(*parsed.SubscriptionType); trimmed != "" {
			plan = &trimmed
		}
	}
	return &core.AccountUsage{
		Kind:        core.AccountUsageAvailable,
		Plan:        plan,
		Email:       email,
		RateLimited: includedExhausted && !extraOpen,
		Windows:     windows,
	}, true
}

func (r *claudeRuntime) AccountUsage(ctx context.Context) (core.AccountUsage, error) {
	binary, err := core.RequireBinary(claudeID)
	if err != nil {
		return core.AccountUsage{}, err
	}
	help, _ := core.RunCapture(ctx, binary, []string{"--help"}, 10*time.Second)
	if !strings.Contains(help, "--safe-mode") {
		return core.AccountUsage{Kind: core.AccountUsageUnsupported, Reason: "unsupported_installation"}, nil
	}
	return readClaudeAccountUsage(ctx, binary)
}

func (r *claudeRuntime) ListModels(ctx context.Context) ([]core.ModelInfo, error) {
	binary, err := core.RequireBinary(claudeID)
	if err != nil {
		return nil, err
	}
	help, _ := core.RunCapture(ctx, binary, []string{"--help"}, 10*time.Second)
	if !strings.Contains(help, "--safe-mode") {
		return []core.ModelInfo{}, nil
	}
	return readClaudeModels(ctx, binary)
}

type wireClaudeCtrlResp struct {
	RequestID string          `json:"request_id"`
	Subtype   string          `json:"subtype"`
	Response  json.RawMessage `json:"response"`
	Error     string          `json:"error"`
}

func spawnClaudeSafeModeProbe(label, binary string) (*core.LineChild, <-chan wireClaudeCtrlResp, error) {
	ch := make(chan wireClaudeCtrlResp, 64)
	child, err := core.SpawnLineChild(core.SpawnSpec{
		Label:  label,
		Binary: binary,
		Args: []string{
			"-p",
			"--input-format", "stream-json",
			"--output-format", "stream-json",
			"--verbose",
			"--no-session-persistence",
			"--safe-mode",
		},
		Cwd:       os.TempDir(),
		EnvRemove: claudeParentSessionMarkers,
	}, func(line string) {
		var env struct {
			Type     string              `json:"type"`
			Response *wireClaudeCtrlResp `json:"response"`
		}
		if json.Unmarshal([]byte(line), &env) == nil && env.Type == "control_response" && env.Response != nil {
			select {
			case ch <- *env.Response:
			default:
			}
		}
	}, func(_ *int, _ string) {
		close(ch)
	})
	if err != nil {
		return nil, nil, err
	}
	return child, ch, nil
}

func askClaudeProbe(ctx context.Context, child *core.LineChild, rx <-chan wireClaudeCtrlResp, deadline time.Time, id, subtype, errMsg string) (wireClaudeCtrlResp, error) {
	err := child.WriteJSON(struct {
		Type      string `json:"type"`
		RequestID string `json:"request_id"`
		Request   struct {
			Subtype string `json:"subtype"`
		} `json:"request"`
	}{
		Type:      "control_request",
		RequestID: id,
		Request: struct {
			Subtype string `json:"subtype"`
		}{Subtype: subtype},
	})
	if err != nil {
		return wireClaudeCtrlResp{}, err
	}
	for {
		rem := time.Until(deadline)
		if rem <= 0 {
			return wireClaudeCtrlResp{}, core.IoError(errMsg)
		}
		timer := time.NewTimer(rem)
		select {
		case resp, ok := <-rx:
			timer.Stop()
			if !ok {
				return wireClaudeCtrlResp{}, core.IoError(errMsg)
			}
			if resp.RequestID == id {
				return resp, nil
			}
		case <-timer.C:
			return wireClaudeCtrlResp{}, core.IoError(errMsg)
		case <-ctx.Done():
			timer.Stop()
			return wireClaudeCtrlResp{}, core.IoError(ctx.Err().Error())
		}
	}
}

func readClaudeAccountUsage(ctx context.Context, binary string) (core.AccountUsage, error) {
	child, rx, err := spawnClaudeSafeModeProbe("claude-usage", binary)
	if err != nil {
		return core.AccountUsage{}, err
	}
	defer child.Kill(context.Background())
	deadline := time.Now().Add(30 * time.Second)
	initResp, err := askClaudeProbe(ctx, child, rx, deadline, "usage-init", "initialize", "claude did not answer the usage query in time")
	if err != nil {
		return core.AccountUsage{}, err
	}
	var email *string
	var initParsed wireClaudeInit
	if json.Unmarshal(initResp.Response, &initParsed) == nil && len(initParsed.Account) > 0 {
		var acct struct {
			Email *string `json:"email"`
		}
		if json.Unmarshal(initParsed.Account, &acct) == nil {
			email = acct.Email
		}
	}
	reply, err := askClaudeProbe(ctx, child, rx, deadline, "usage-read", "get_usage", "claude did not answer the usage query in time")
	if err != nil {
		return core.AccountUsage{}, err
	}
	if reply.Subtype != "success" {
		detail := strings.ToLower(reply.Error)
		if detail == "" {
			detail = "malformed control response"
		}
		if strings.Contains(detail, "not logged in") || strings.Contains(detail, "authentication required") || strings.Contains(detail, "/login") {
			return core.AccountUsage{Kind: core.AccountUsageReauthRequired, Reason: "not_authenticated"}, nil
		}
		if strings.Contains(detail, "unsupported") || strings.Contains(detail, "unknown control request") || strings.Contains(detail, "not supported") {
			return core.AccountUsage{Kind: core.AccountUsageUnsupported, Reason: "endpoint_unavailable"}, nil
		}
		return core.AccountUsage{}, core.ProtocolError("claude usage query failed: " + detail)
	}
	var parsed wireClaudeUsageReply
	_ = json.Unmarshal(reply.Response, &parsed)
	if parsed.RateLimitsAvailable != nil && !*parsed.RateLimitsAvailable {
		return core.AccountUsage{Kind: core.AccountUsageUnsupported, Reason: "quota_unavailable"}, nil
	}
	usage, ok := claudeUsageFromReply(&parsed, email)
	if !ok {
		return core.AccountUsage{}, core.ProtocolError("claude get_usage returned no usable windows")
	}
	return *usage, nil
}

func readClaudeModels(ctx context.Context, binary string) ([]core.ModelInfo, error) {
	child, rx, err := spawnClaudeSafeModeProbe("claude-models", binary)
	if err != nil {
		return nil, err
	}
	defer child.Kill(context.Background())
	deadline := time.Now().Add(30 * time.Second)
	resp, err := askClaudeProbe(ctx, child, rx, deadline, "models-init", "initialize", "claude did not answer the model query in time")
	if err != nil {
		return nil, err
	}
	return claudeModelsOf(resp.Response), nil
}
