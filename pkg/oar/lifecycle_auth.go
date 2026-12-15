package oar

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	defaultAuthStatusTimeout = 10 * time.Second
	defaultLoginTimeout      = 10 * time.Minute
	defaultLogoutTimeout     = 20 * time.Second
)

var (
	authURLRE       = regexp.MustCompile(`https://\S+`)
	mcodeOpenLineRE = regexp.MustCompile(`^Open:\s*(https://\S+)\s*$`)
	mcodeCodeLineRE = regexp.MustCompile(`^Code:\s*(\S+)\s*$`)
	tokenRedactRE   = regexp.MustCompile(`(?i)(?:sk-[A-Za-z0-9_-]{12,}|Bearer\s+\S+|eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})`)
)

// LoginAccount summarizes non-secret account metadata reported by a runtime's auth status.
type LoginAccount struct {
	Credential string `json:"credential,omitempty"` // "account" or "api_key"
	Metering   string `json:"metering,omitempty"`   // "plan" or "usage"
	Email      string `json:"email,omitempty"`
	AccountID  string `json:"accountId,omitempty"`
	Plan       string `json:"plan,omitempty"`
	Method     string `json:"method,omitempty"`
	ExpiresAt  string `json:"expiresAt,omitempty"`
}

// AuthStatus describes whether a runtime is signed in without returning any credential secret.
type AuthStatus struct {
	Kind       string        `json:"kind"` // "logged_in", "logged_out", or "unknown"
	Account    *LoginAccount `json:"account,omitempty"`
	Source     string        `json:"source,omitempty"`
	Detail     string        `json:"detail,omitempty"`
	Configured []string      `json:"configured,omitempty"`
}

// AuthStatusOptions configures ReadAuthStatus.
type AuthStatusOptions struct {
	Env     []core.EnvVar
	Timeout time.Duration
	HomeDir string
}

// LoginEvent is emitted during a headless native login flow (`auth_url`, `device_code`, or `info`).
type LoginEvent struct {
	Kind            string `json:"kind"` // "auth_url", "device_code", or "info"
	URL             string `json:"url,omitempty"`
	VerificationURI string `json:"verificationUri,omitempty"`
	UserCode        string `json:"userCode,omitempty"`
	Message         string `json:"message,omitempty"`
}

// LoginInteraction bridges headless runtime login challenges and paste-code prompts to the host UI.
type LoginInteraction struct {
	OnEvent          func(LoginEvent) error
	PromptManualCode func(ctx context.Context) (string, error)
}

// LoginOptions configures LoginRuntime.
type LoginOptions struct {
	Env         []core.EnvVar
	OpenBrowser *bool
	Timeout     time.Duration
	Region      string // optional "cn" | "global" for MiniMax Code
}

// LoginResult reports how a LoginRuntime flow settled.
type LoginResult struct {
	Kind    string        `json:"kind"` // "logged_in", "failed", "cancelled", or "unsupported"
	Account *LoginAccount `json:"account,omitempty"`
	Reason  string        `json:"reason,omitempty"`
	Detail  string        `json:"detail,omitempty"`
}

// LogoutOptions configures LogoutRuntime.
type LogoutOptions struct {
	Env     []core.EnvVar
	Timeout time.Duration
}

// LogoutResult reports how a LogoutRuntime flow settled.
type LogoutResult struct {
	Kind   string `json:"kind"` // "logged_out", "failed", or "unsupported"
	Reason string `json:"reason,omitempty"`
	Detail string `json:"detail,omitempty"`
}

func redactSecrets(text string) string {
	return tokenRedactRE.ReplaceAllString(strings.TrimSpace(text), "[REDACTED]")
}

func mergeAuthEnv(overlay []core.EnvVar) ([]string, func(string) string) {
	base := os.Environ()
	envMap := make(map[string]string, len(base)+len(overlay))
	for _, kv := range base {
		if k, v, ok := strings.Cut(kv, "="); ok {
			envMap[k] = v
		}
	}
	for _, kv := range overlay {
		envMap[kv.Key] = kv.Value
	}
	out := make([]string, 0, len(envMap))
	for k, v := range envMap {
		out = append(out, k+"="+v)
	}
	return out, func(k string) string { return envMap[k] }
}

// ReadAuthStatus queries the runtime's native authentication status without exposing secrets.
func ReadAuthStatus(ctx context.Context, rt core.Runtime, opts AuthStatusOptions) AuthStatus {
	if rt == nil {
		return AuthStatus{Kind: "unknown", Detail: "runtime is nil"}
	}
	bare := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(rt.ID())), "acp:")
	envList, getenv := mergeAuthEnv(opts.Env)
	home := strings.TrimSpace(opts.HomeDir)
	if home == "" {
		home = getenv("HOME")
		if home == "" {
			home, _ = os.UserHomeDir()
		}
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultAuthStatusTimeout
	}
	sCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Check well-known provider API keys in environment first where applicable.
	switch bare {
	case "claude":
		if strings.TrimSpace(getenv("ANTHROPIC_API_KEY")) != "" {
			return AuthStatus{
				Kind:    "logged_in",
				Source:  "env:ANTHROPIC_API_KEY",
				Account: &LoginAccount{Credential: "api_key", Method: "apiKey"},
			}
		}
	case "codex":
		if strings.TrimSpace(getenv("OPENAI_API_KEY")) != "" {
			return AuthStatus{
				Kind:    "logged_in",
				Source:  "env:OPENAI_API_KEY",
				Account: &LoginAccount{Credential: "api_key", Method: "apiKey"},
			}
		}
	case "antigravity":
		if strings.TrimSpace(getenv("GEMINI_API_KEY")) != "" {
			return AuthStatus{
				Kind:    "logged_in",
				Source:  "env:GEMINI_API_KEY",
				Account: &LoginAccount{Credential: "api_key", Method: "apiKey"},
			}
		}
	case "dsh":
		if strings.TrimSpace(getenv("DEEPSEEK_API_KEY")) != "" {
			return AuthStatus{
				Kind:    "logged_in",
				Source:  "env:DEEPSEEK_API_KEY",
				Account: &LoginAccount{Credential: "api_key", Method: "apiKey"},
			}
		}
	case "grok":
		if strings.TrimSpace(getenv("XAI_API_KEY")) != "" {
			return AuthStatus{
				Kind:    "logged_in",
				Source:  "env:XAI_API_KEY",
				Account: &LoginAccount{Credential: "api_key", Method: "apiKey"},
			}
		}
	case "minimax-code":
		_, _, snap := readMiniMaxCredential(getenv, home, time.Now().UnixMilli())
		if snap == nil {
			return AuthStatus{
				Kind:    "logged_in",
				Source:  "mcode:auth.json",
				Account: &LoginAccount{Credential: "account", Method: "oauth"},
			}
		}
		if snap.Kind == core.AccountUsageReauthRequired {
			return AuthStatus{Kind: "logged_out", Source: "mcode:auth-state.json", Detail: snap.Reason}
		}
		return AuthStatus{Kind: "unknown", Source: "mcode:auth-state.json", Detail: snap.Reason}
	}

	inst := rt.Installation(sCtx)
	if inst.Kind != core.InstallAvailable || inst.Path == "" || inst.Path == "(built in)" {
		return AuthStatus{Kind: "unknown", Detail: rt.ID() + " is not installed"}
	}

	switch bare {
	case "claude":
		cmd := exec.CommandContext(sCtx, inst.Path, "auth", "status", "--json")
		cmd.Env = envList
		out, err := cmd.Output()
		if err == nil {
			var parsed struct {
				LoggedIn         *bool  `json:"loggedIn"`
				AuthMethod       string `json:"authMethod"`
				Email            string `json:"email"`
				SubscriptionType string `json:"subscriptionType"`
			}
			if json.Unmarshal(out, &parsed) == nil && parsed.LoggedIn != nil {
				if *parsed.LoggedIn {
					return AuthStatus{
						Kind:   "logged_in",
						Source: "claude auth status --json",
						Account: &LoginAccount{
							Credential: "account",
							Email:      parsed.Email,
							Plan:       parsed.SubscriptionType,
							Method:     parsed.AuthMethod,
						},
					}
				}
				return AuthStatus{Kind: "logged_out", Source: "claude auth status --json"}
			}
		}
	case "codex":
		cmd := exec.CommandContext(sCtx, inst.Path, "login", "status")
		cmd.Env = envList
		out, err := cmd.CombinedOutput()
		text := redactSecrets(string(out))
		lower := strings.ToLower(text)
		if strings.Contains(lower, "logged in") && !strings.Contains(lower, "not logged in") {
			return AuthStatus{
				Kind:    "logged_in",
				Source:  "codex login status",
				Account: &LoginAccount{Credential: "account"},
			}
		}
		if err != nil || strings.Contains(lower, "not logged in") || strings.Contains(lower, "logged out") {
			return AuthStatus{Kind: "logged_out", Source: "codex login status", Detail: text}
		}
	case "kimi":
		kimiShare := filepath.Join(home, ".kimi", "credentials")
		if entries, err := os.ReadDir(kimiShare); err == nil && len(entries) > 0 {
			return AuthStatus{Kind: "logged_in", Source: "~/.kimi/credentials", Account: &LoginAccount{Credential: "account"}}
		}
		return AuthStatus{Kind: "logged_out", Source: "~/.kimi/credentials"}
	}

	return AuthStatus{Kind: "unknown", Source: rt.ID(), Detail: "runtime does not expose a non-interactive auth status check"}
}

func runtimeLoginArgs(bare string, opts LoginOptions) ([]string, bool) {
	noBrowser := opts.OpenBrowser != nil && !*opts.OpenBrowser
	switch bare {
	case "claude":
		return []string{"auth", "login"}, true
	case "codex":
		if noBrowser {
			return []string{"login", "--device-auth"}, true
		}
		return []string{"login"}, true
	case "antigravity":
		return []string{"acp", "--login"}, true
	case "kimi":
		return []string{"login"}, true
	case "minimax-code":
		args := []string{"login"}
		if noBrowser {
			args = append(args, "--no-browser")
		}
		if r := strings.TrimSpace(opts.Region); r == "cn" || r == "global" {
			args = append(args, "--region", r)
		}
		return args, true
	case "opencode":
		return []string{"auth", "login"}, true
	default:
		return nil, false
	}
}

func runtimeLogoutArgs(bare string) ([]string, bool) {
	switch bare {
	case "claude":
		return []string{"auth", "logout"}, true
	case "codex":
		return []string{"logout"}, true
	case "kimi":
		return []string{"logout"}, true
	case "opencode":
		return []string{"auth", "logout"}, true
	default:
		return nil, false
	}
}

// LoginRuntime drives a runtime's native headless login process without a pseudo-terminal,
// streaming `auth_url` and `device_code` events to interaction.OnEvent and never logging secrets.
func LoginRuntime(ctx context.Context, rt core.Runtime, interaction LoginInteraction, opts LoginOptions) LoginResult {
	if rt == nil {
		return LoginResult{Kind: "unsupported", Reason: "unsupported_installation", Detail: "runtime is nil"}
	}
	if ctx.Err() != nil {
		return LoginResult{Kind: "cancelled"}
	}
	bare := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(rt.ID())), "acp:")
	args, ok := runtimeLoginArgs(bare, opts)
	if !ok {
		return LoginResult{Kind: "unsupported", Reason: "unsupported_installation", Detail: rt.ID() + " does not expose a headless CLI login driver"}
	}
	inst := rt.Installation(ctx)
	if inst.Kind != core.InstallAvailable || inst.Path == "" || inst.Path == "(built in)" {
		return LoginResult{Kind: "unsupported", Reason: "unsupported_installation", Detail: rt.ID() + " is not installed"}
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultLoginTimeout
	}
	lCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	envList, _ := mergeAuthEnv(opts.Env)
	if opts.OpenBrowser != nil && !*opts.OpenBrowser {
		envList = append(envList, "BROWSER=false")
	}

	cmd := exec.CommandContext(lCtx, inst.Path, args...)
	cmd.Env = envList
	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		return LoginResult{Kind: "failed", Reason: "process_failed", Detail: "failed to open login stdin"}
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return LoginResult{Kind: "failed", Reason: "process_failed", Detail: "failed to open login stdout"}
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return LoginResult{Kind: "failed", Reason: "process_failed", Detail: "failed to open login stderr"}
	}
	if err := cmd.Start(); err != nil {
		return LoginResult{Kind: "failed", Reason: "process_failed", Detail: redactSecrets(err.Error())}
	}

	var (
		mu             sync.Mutex
		pendingURL     string
		emittedURLs    = map[string]bool{}
		interactionErr bool
		reportedOK     bool
	)

	handleLine := func(line string) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			return
		}
		lower := strings.ToLower(trimmed)
		if strings.Contains(lower, "signed in") || strings.Contains(lower, "logged in") || strings.Contains(lower, "login successful") {
			mu.Lock()
			reportedOK = true
			mu.Unlock()
		}
		if m := mcodeOpenLineRE.FindStringSubmatch(trimmed); len(m) == 2 {
			mu.Lock()
			pendingURL = m[1]
			mu.Unlock()
			return
		}
		if m := mcodeCodeLineRE.FindStringSubmatch(trimmed); len(m) == 2 {
			mu.Lock()
			uri := pendingURL
			pendingURL = ""
			mu.Unlock()
			if uri != "" && interaction.OnEvent != nil {
				if err := interaction.OnEvent(LoginEvent{
					Kind:            "device_code",
					VerificationURI: uri,
					UserCode:        m[1],
				}); err != nil {
					mu.Lock()
					interactionErr = true
					mu.Unlock()
					cancel()
				}
			}
			return
		}
		if u := authURLRE.FindString(trimmed); u != "" {
			mu.Lock()
			seen := emittedURLs[u]
			emittedURLs[u] = true
			mu.Unlock()
			if !seen && interaction.OnEvent != nil {
				if err := interaction.OnEvent(LoginEvent{Kind: "auth_url", URL: u}); err != nil {
					mu.Lock()
					interactionErr = true
					mu.Unlock()
					cancel()
					return
				}
			}
			if strings.Contains(lower, "paste") && interaction.PromptManualCode != nil {
				code, pErr := interaction.PromptManualCode(lCtx)
				if pErr != nil {
					mu.Lock()
					interactionErr = true
					mu.Unlock()
					cancel()
					return
				}
				_, _ = io.WriteString(stdinPipe, strings.TrimSpace(code)+"\n")
			}
		}
	}

	tg := kitcore.NewTaskGroup(lCtx)
	scanPipe := func(r io.Reader) {
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			handleLine(sc.Text())
		}
	}
	tg.Go("oar.login_stdout", func(context.Context) { scanPipe(stdoutPipe) })
	tg.Go("oar.login_stderr", func(context.Context) { scanPipe(stderrPipe) })

	waitErr := cmd.Wait()
	_ = stdinPipe.Close()
	_ = tg.Shutdown(2 * time.Second)

	mu.Lock()
	iErr := interactionErr
	okFlag := reportedOK
	mu.Unlock()

	if iErr {
		return LoginResult{Kind: "failed", Reason: "interaction_failed", Detail: "login interaction callback failed"}
	}
	if !okFlag && ctx.Err() != nil {
		return LoginResult{Kind: "cancelled"}
	}
	if !okFlag && lCtx.Err() == context.DeadlineExceeded {
		return LoginResult{Kind: "failed", Reason: "timed_out", Detail: "login timed out"}
	}

	status := ReadAuthStatus(context.Background(), rt, AuthStatusOptions{Env: opts.Env})
	if status.Kind == "logged_in" {
		return LoginResult{Kind: "logged_in", Account: status.Account}
	}
	if status.Kind == "logged_out" {
		return LoginResult{Kind: "failed", Reason: "not_logged_in", Detail: status.Detail}
	}
	if waitErr == nil || okFlag {
		return LoginResult{Kind: "logged_in"}
	}
	return LoginResult{Kind: "failed", Reason: "process_failed", Detail: "login process exited without confirming sign-in"}
}

// LogoutRuntime invokes the runtime's native logout command (never deleting credential files directly)
// and verifies logged-out state with ReadAuthStatus.
func LogoutRuntime(ctx context.Context, rt core.Runtime, opts LogoutOptions) LogoutResult {
	if rt == nil {
		return LogoutResult{Kind: "unsupported", Reason: "unsupported_installation", Detail: "runtime is nil"}
	}
	bare := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(rt.ID())), "acp:")
	args, ok := runtimeLogoutArgs(bare)
	if !ok {
		return LogoutResult{Kind: "unsupported", Reason: "unsupported_installation", Detail: rt.ID() + " does not expose a native CLI logout command"}
	}
	inst := rt.Installation(ctx)
	if inst.Kind != core.InstallAvailable || inst.Path == "" || inst.Path == "(built in)" {
		return LogoutResult{Kind: "unsupported", Reason: "unsupported_installation", Detail: rt.ID() + " is not installed"}
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultLogoutTimeout
	}
	lCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	envList, _ := mergeAuthEnv(opts.Env)
	cmd := exec.CommandContext(lCtx, inst.Path, args...)
	cmd.Env = envList
	err := cmd.Run()
	if err != nil && lCtx.Err() == context.DeadlineExceeded {
		return LogoutResult{Kind: "failed", Reason: "timed_out", Detail: "logout timed out"}
	}

	status := ReadAuthStatus(context.Background(), rt, AuthStatusOptions{Env: opts.Env})
	if status.Kind == "logged_out" {
		return LogoutResult{Kind: "logged_out"}
	}
	if status.Kind == "logged_in" {
		return LogoutResult{
			Kind:   "failed",
			Reason: "still_logged_in",
			Detail: "runtime still reads logged in (" + status.Source + ")",
		}
	}
	if err != nil {
		return LogoutResult{Kind: "failed", Reason: "process_failed", Detail: "logout command failed"}
	}
	return LogoutResult{Kind: "logged_out"}
}
