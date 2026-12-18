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
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	defaultInstallTimeout     = 5 * time.Minute
	defaultUpdateCheckTimeout = 20 * time.Second
	defaultUpgradeTimeout     = 10 * time.Minute
)

// InstallUnsupportedReason explains why OAR cannot execute a vendor installer on this machine.
type InstallUnsupportedReason string

const (
	InstallUnsupportedPlatform      InstallUnsupportedReason = "platform"
	InstallUnsupportedPrivileges    InstallUnsupportedReason = "requires_privileges"
	InstallUnsupportedRequiresGUI   InstallUnsupportedReason = "requires_gui"
	InstallUnsupportedMissingTool   InstallUnsupportedReason = "missing_tool"
	InstallUnsupportedConfiguration InstallUnsupportedReason = "configuration"
	InstallUnsupportedBundled       InstallUnsupportedReason = "bundled"
)

// InstallFailureReason categorizes a failed InstallRuntime attempt.
type InstallFailureReason string

const (
	InstallFailedDownload      InstallFailureReason = "download_failed"
	InstallFailedNonScript     InstallFailureReason = "non_script_response"
	InstallFailedTimedOut      InstallFailureReason = "timed_out"
	InstallFailedInstaller     InstallFailureReason = "installer_failed"
	InstallFailedNotFoundAfter InstallFailureReason = "not_found_after_install"
	InstallFailedUnusableAfter InstallFailureReason = "unusable_after_install"
)

// InstallStep describes one non-interactive command in an InstallPlan.
type InstallStep struct {
	Command []string `json:"command"`
	Display string   `json:"display"`
}

// InstallPlan previews what InstallRuntime would execute without mutating the machine.
type InstallPlan struct {
	Kind       string                   `json:"kind"` // "plan" or "unsupported"
	Steps      []InstallStep            `json:"steps,omitempty"`
	Source     string                   `json:"source,omitempty"`
	Network    bool                     `json:"network,omitempty"`
	Privileges bool                     `json:"privileges,omitempty"`
	Reason     InstallUnsupportedReason `json:"reason,omitempty"`
	Detail     string                   `json:"detail,omitempty"`
}

// InstallOptions configures PlanRuntimeInstall and InstallRuntime.
type InstallOptions struct {
	Timeout time.Duration
	// LookPath overrides exec.LookPath in unit tests.
	LookPath func(string) (string, error)
}

// InstallResult reports the outcome of InstallRuntime, judged by post-install Installation probing.
type InstallResult struct {
	Kind         string                   `json:"kind"` // "installed", "already_installed", "failed", or "unsupported"
	Installation *core.Installation       `json:"installation,omitempty"`
	Output       string                   `json:"output,omitempty"`
	ExitCode     *int                     `json:"exitCode,omitempty"`
	FailReason   InstallFailureReason     `json:"failReason,omitempty"`
	Reason       InstallUnsupportedReason `json:"reason,omitempty"`
	Detail       string                   `json:"detail,omitempty"`
}

type vendorInstallSpec struct {
	kind          string // "script", "npm", "bundled"
	source        string
	scriptURL     string
	shell         string
	shellArgs     []string
	shellEnv      []string
	display       string
	tools         []string
	writeDirs     func(home string) []string
	npmPackage    string
	ignoreScripts bool
	windowsDetail string
}

func lookupVendorInstallSpec(runtimeID string) (*vendorInstallSpec, bool) {
	desc, ok := LookupRuntimeDescriptor(runtimeID)
	if !ok || desc.Install == nil {
		return nil, false
	}
	return desc.Install, true
}

func resolveLeafInstallSpec(runtimeID string) (*vendorInstallSpec, *InstallPlan) {
	sp, ok := lookupVendorInstallSpec(runtimeID)
	if !ok {
		return nil, &InstallPlan{
			Kind:   "unsupported",
			Reason: InstallUnsupportedConfiguration,
			Detail: "no official vendor installer registered for " + runtimeID,
		}
	}
	if sp.kind == "bundled" {
		return nil, &InstallPlan{
			Kind:   "unsupported",
			Reason: InstallUnsupportedBundled,
			Detail: runtimeID + " is bundled in-process",
		}
	}
	return sp, nil
}

func isParentWritable(dir string) bool {
	cur := filepath.Clean(dir)
	for {
		info, err := os.Stat(cur)
		if err == nil {
			if !info.IsDir() {
				return false
			}
			f, createErr := os.CreateTemp(cur, ".oar-write-probe-*")
			if createErr != nil {
				// Read-only probe without creating files if temp fails: check owner write bit on POSIX.
				return info.Mode().Perm()&0o200 != 0
			}
			name := f.Name()
			_ = f.Close()
			_ = os.Remove(name)
			return true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return false
		}
		cur = parent
	}
}

// PlanRuntimeInstall computes the non-interactive official install plan for runtimeID without changing machine state.
func PlanRuntimeInstall(runtimeID string, opts InstallOptions) InstallPlan {
	leaf, unsupported := resolveLeafInstallSpec(runtimeID)
	if unsupported != nil {
		return *unsupported
	}
	lookPath := opts.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}

	if leaf.kind == "npm" {
		cmd := []string{"npm", "install", "-g"}
		if leaf.ignoreScripts {
			cmd = append(cmd, "--ignore-scripts")
		}
		cmd = append(cmd, leaf.npmPackage)
		step := InstallStep{
			Command: cmd,
			Display: strings.Join(cmd, " "),
		}
		if _, err := lookPath("npm"); err != nil {
			return InstallPlan{
				Kind:   "unsupported",
				Reason: InstallUnsupportedMissingTool,
				Detail: "npm is not on PATH",
				Steps:  []InstallStep{step},
				Source: leaf.source,
			}
		}
		return InstallPlan{
			Kind:       "plan",
			Steps:      []InstallStep{step},
			Source:     leaf.source,
			Network:    true,
			Privileges: false,
		}
	}

	if runtime.GOOS == "windows" {
		return InstallPlan{
			Kind:   "unsupported",
			Reason: InstallUnsupportedPlatform,
			Detail: leaf.windowsDetail,
		}
	}
	shellCmd := append([]string{leaf.shell}, leaf.shellArgs...)
	step := InstallStep{
		Command: shellCmd,
		Display: leaf.display,
	}
	for _, tool := range leaf.tools {
		if _, err := lookPath(tool); err != nil {
			return InstallPlan{
				Kind:   "unsupported",
				Reason: InstallUnsupportedMissingTool,
				Detail: tool + " is not on PATH",
				Steps:  []InstallStep{step},
				Source: leaf.source,
			}
		}
	}
	home, _ := os.UserHomeDir()
	if home != "" && leaf.writeDirs != nil {
		for _, dir := range leaf.writeDirs(home) {
			if !isParentWritable(dir) {
				return InstallPlan{
					Kind:   "unsupported",
					Reason: InstallUnsupportedPrivileges,
					Detail: "destination directory is not writable without elevated privileges: " + dir,
					Steps:  []InstallStep{step},
					Source: leaf.source,
				}
			}
		}
	}
	return InstallPlan{
		Kind:       "plan",
		Steps:      []InstallStep{step},
		Source:     leaf.source,
		Network:    true,
		Privileges: false,
	}
}

// InstallRuntime runs the official vendor installer for rt when rt.Installation(ctx) is not yet available,
// downloading script installers to a private temp file and verifying a leading `#!` shebang before execution.
func InstallRuntime(ctx context.Context, rt core.Runtime, opts InstallOptions) InstallResult {
	if rt == nil {
		return InstallResult{Kind: "unsupported", Reason: InstallUnsupportedConfiguration, Detail: "runtime is nil"}
	}
	existing := rt.Installation(ctx)
	if existing.Kind == core.InstallAvailable {
		return InstallResult{
			Kind:         "already_installed",
			Installation: &existing,
		}
	}

	plan := PlanRuntimeInstall(rt.ID(), opts)
	if plan.Kind == "unsupported" {
		return InstallResult{
			Kind:   "unsupported",
			Reason: plan.Reason,
			Detail: plan.Detail,
		}
	}
	leaf, _ := resolveLeafInstallSpec(rt.ID())

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultInstallTimeout
	}
	iCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var cmd *exec.Cmd
	if leaf.kind == "npm" {
		stepCmd := plan.Steps[0].Command
		cmd = exec.CommandContext(iCtx, stepCmd[0], stepCmd[1:]...)
	} else {
		tmpDir, err := core.PrivateDir("oar-install-")
		if err != nil {
			return InstallResult{Kind: "failed", FailReason: InstallFailedDownload, Output: err.Error()}
		}
		defer func() { _ = os.RemoveAll(tmpDir) }()
		scriptPath := filepath.Join(tmpDir, "install.sh")
		dlCmd := exec.CommandContext(iCtx, "curl", "-fsSL", "-o", scriptPath, leaf.scriptURL)
		dlOut, dlErr := dlCmd.CombinedOutput()
		if dlErr != nil {
			if iCtx.Err() == context.DeadlineExceeded {
				return InstallResult{Kind: "failed", FailReason: InstallFailedTimedOut, Output: string(dlOut)}
			}
			var code *int
			if ee, ok := dlErr.(*exec.ExitError); ok {
				c := ee.ExitCode()
				code = &c
			}
			return InstallResult{Kind: "failed", FailReason: InstallFailedDownload, ExitCode: code, Output: string(dlOut)}
		}
		scriptBytes, rErr := os.ReadFile(scriptPath)
		if rErr != nil || !strings.HasPrefix(strings.TrimLeft(string(scriptBytes), "\xef\xbb\xbf"), "#!") {
			return InstallResult{
				Kind:       "failed",
				FailReason: InstallFailedNonScript,
				Output:     "downloaded installer did not begin with a #! shebang",
			}
		}
		f, oErr := os.Open(scriptPath)
		if oErr != nil {
			return InstallResult{Kind: "failed", FailReason: InstallFailedInstaller, Output: oErr.Error()}
		}
		defer func() { _ = f.Close() }()
		cmd = exec.CommandContext(iCtx, leaf.shell, leaf.shellArgs...)
		cmd.Stdin = f
		if len(leaf.shellEnv) > 0 {
			cmd.Env = append(os.Environ(), leaf.shellEnv...)
		}
	}

	outBytes, runErr := cmd.CombinedOutput()
	output := string(outBytes)
	var exitCode *int
	if runErr != nil {
		if iCtx.Err() == context.DeadlineExceeded {
			return InstallResult{Kind: "failed", FailReason: InstallFailedTimedOut, Output: output}
		}
		if ee, ok := runErr.(*exec.ExitError); ok {
			c := ee.ExitCode()
			exitCode = &c
		}
		return InstallResult{
			Kind:       "failed",
			FailReason: InstallFailedInstaller,
			ExitCode:   exitCode,
			Output:     output,
		}
	}
	zero := 0
	exitCode = &zero

	after := rt.Installation(ctx)
	if after.Kind == core.InstallAvailable {
		return InstallResult{
			Kind:         "installed",
			Installation: &after,
			Output:       output,
		}
	}
	failReason := InstallFailedNotFoundAfter
	if after.Kind == core.InstallUnusable {
		failReason = InstallFailedUnusableAfter
	}
	return InstallResult{
		Kind:       "failed",
		FailReason: failReason,
		ExitCode:   exitCode,
		Output:     output,
	}
}

// UpdateCheck describes whether a newer version is available from the runtime's own update channel.
type UpdateCheck struct {
	Kind            string `json:"kind"` // "ok" or "unavailable"
	Installed       string `json:"installed,omitempty"`
	Latest          string `json:"latest,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable,omitempty"`
	Source          string `json:"source,omitempty"`
	Reason          string `json:"reason,omitempty"`
	Detail          string `json:"detail,omitempty"`
}

// UpgradeOptions bounds a CheckRuntimeUpdate or UpgradeRuntime call.
type UpgradeOptions struct {
	Timeout time.Duration
}

// UpgradeResult reports the outcome of UpgradeRuntime, judged by before/after executable versions.
type UpgradeResult struct {
	Kind     string       `json:"kind"` // "upgraded", "current", "unchanged", "failed", or "unsupported"
	From     string       `json:"from,omitempty"`
	To       string       `json:"to,omitempty"`
	Version  string       `json:"version,omitempty"`
	Output   string       `json:"output,omitempty"`
	ExitCode *int         `json:"exitCode,omitempty"`
	Reason   string       `json:"reason,omitempty"`
	Detail   string       `json:"detail,omitempty"`
	Check    *UpdateCheck `json:"check,omitempty"`
}

func isPackageManagerPath(binPath string) bool {
	check := func(p string) bool {
		lower := strings.ToLower(filepath.ToSlash(p))
		return strings.Contains(lower, "/cellar/") ||
			strings.Contains(lower, "/caskroom/") ||
			strings.Contains(lower, "/homebrew/") ||
			strings.Contains(lower, "linuxbrew") ||
			strings.Contains(lower, "/nix/store/") ||
			strings.Contains(lower, "winget")
	}
	if check(binPath) {
		return true
	}
	if resolved, err := filepath.EvalSymlinks(binPath); err == nil && resolved != "" {
		return check(resolved)
	}
	return false
}

// UpgradeDisplayCommand returns the official human-readable upgrade command for runtimeID,
// or an empty string if the runtime has no non-interactive native/npm updater.
func UpgradeDisplayCommand(runtimeID, binPath string) string {
	bin := strings.TrimSpace(binPath)
	if bin == "" {
		if spec, ok := core.LookupRuntimeSpec(runtimeID); ok && spec.Binary != "" {
			bin = spec.Binary
		} else {
			bin = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(runtimeID)), "acp:")
		}
	}
	cmdArgs, _ := nativeUpgradeCommand(runtimeID, core.Installation{Kind: core.InstallAvailable, Path: bin})
	if len(cmdArgs) == 0 {
		return ""
	}
	return strings.Join(cmdArgs, " ")
}

func lastMeaningfulOutputLine(output string) string {
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	for _, rawLine := range slices.Backward(lines) {
		if line := strings.TrimSpace(rawLine); line != "" {
			return line
		}
	}
	return ""
}

// CheckRuntimeUpdate inspects the installed runtime and reports whether it is managed by a package manager
// or queries its npm / native version source when non-mutating check commands exist.
func CheckRuntimeUpdate(ctx context.Context, rt core.Runtime, opts UpgradeOptions) UpdateCheck {
	if rt == nil {
		return UpdateCheck{Kind: "unavailable", Reason: "unsupported_installation", Detail: "runtime is nil"}
	}
	inst := rt.Installation(ctx)
	if inst.Kind != core.InstallAvailable || inst.Path == "" || inst.Path == "(built in)" {
		return UpdateCheck{Kind: "unavailable", Reason: "unsupported_installation", Detail: rt.ID() + " is not an installed executable"}
	}
	if inst.Version == nil || strings.TrimSpace(*inst.Version) == "" {
		return UpdateCheck{Kind: "unavailable", Reason: "version_unreadable", Detail: "installed executable reported no version"}
	}
	installed := strings.TrimSpace(*inst.Version)
	if isPackageManagerPath(inst.Path) {
		return UpdateCheck{
			Kind:      "unavailable",
			Reason:    "package_manager",
			Detail:    "installation is owned by a system package manager: " + inst.Path,
			Installed: installed,
		}
	}

	leaf, _ := resolveLeafInstallSpec(rt.ID())
	if leaf != nil && leaf.kind == "npm" {
		timeout := opts.Timeout
		if timeout <= 0 {
			timeout = defaultUpdateCheckTimeout
		}
		cCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		out, err := exec.CommandContext(cCtx, "npm", "view", leaf.npmPackage, "version").Output()
		if err != nil {
			return UpdateCheck{Kind: "unavailable", Reason: "lookup_failed", Detail: err.Error(), Source: "npm view " + leaf.npmPackage}
		}
		latest := strings.TrimSpace(string(out))
		if latest == "" {
			return UpdateCheck{Kind: "unavailable", Reason: "version_unreadable", Source: "npm view " + leaf.npmPackage}
		}
		return UpdateCheck{
			Kind:            "ok",
			Installed:       installed,
			Latest:          latest,
			UpdateAvailable: latest != installed,
			Source:          "npm view " + leaf.npmPackage,
		}
	}
	return UpdateCheck{
		Kind:   "unavailable",
		Reason: "lookup_failed",
		Detail: "use UpgradeRuntime to invoke " + rt.ID() + "'s native updater directly",
	}
}

func nativeUpgradeCommand(runtimeID string, inst core.Installation) ([]string, string) {
	if desc, ok := LookupRuntimeDescriptor(runtimeID); ok {
		if len(desc.UpgradeSubcmd) > 0 {
			return append([]string{inst.Path}, desc.UpgradeSubcmd...), ""
		}
		if desc.Install != nil && desc.Install.kind == "npm" {
			cmd := []string{"npm", "install", "-g"}
			if desc.Install.ignoreScripts {
				cmd = append(cmd, "--ignore-scripts")
			}
			cmd = append(cmd, desc.Install.npmPackage+"@latest")
			return cmd, ""
		}
	}
	return nil, runtimeID + " does not expose a non-interactive native updater"
}

// UpgradeRuntime runs rt's official non-interactive updater and judges the outcome strictly by
// comparing rt.Installation(ctx).Version before and after the updater runs.
func UpgradeRuntime(ctx context.Context, rt core.Runtime, opts UpgradeOptions) UpgradeResult {
	if rt == nil {
		return UpgradeResult{Kind: "unsupported", Reason: "unsupported_installation", Detail: "runtime is nil"}
	}
	before := rt.Installation(ctx)
	if before.Kind != core.InstallAvailable || before.Path == "" || before.Path == "(built in)" {
		return UpgradeResult{Kind: "unsupported", Reason: "unsupported_installation", Detail: rt.ID() + " is not an installed executable"}
	}
	fromVer := ""
	if before.Version != nil {
		fromVer = strings.TrimSpace(*before.Version)
	}
	cmdArgs, unsupportedDetail := nativeUpgradeCommand(rt.ID(), before)
	if len(cmdArgs) == 0 {
		return UpgradeResult{Kind: "unsupported", Reason: "unsupported_installation", Detail: unsupportedDetail}
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultUpgradeTimeout
	}
	uCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	outBytes, err := exec.CommandContext(uCtx, cmdArgs[0], cmdArgs[1:]...).CombinedOutput()
	output := string(outBytes)
	if err != nil {
		if uCtx.Err() == context.DeadlineExceeded {
			return UpgradeResult{Kind: "failed", Reason: "timed_out", Detail: "upgrade command timed out", Output: output}
		}
		var code *int
		if ee, ok := err.(*exec.ExitError); ok {
			c := ee.ExitCode()
			code = &c
		}
		detail := lastMeaningfulOutputLine(output)
		if detail == "" {
			detail = err.Error()
		}
		return UpgradeResult{Kind: "failed", Reason: "unknown", ExitCode: code, Detail: detail, Output: output}
	}

	after := rt.Installation(ctx)
	toVer := ""
	if after.Version != nil {
		toVer = strings.TrimSpace(*after.Version)
	}
	if after.Kind != core.InstallAvailable || toVer == "" {
		zero := 0
		return UpgradeResult{Kind: "failed", Reason: "unknown", ExitCode: &zero, Output: output}
	}
	if fromVer != "" && toVer != fromVer {
		return UpgradeResult{Kind: "upgraded", From: fromVer, To: toVer, Output: output}
	}
	return UpgradeResult{Kind: "unchanged", Version: toVer, Output: output}
}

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
		if strings.TrimSpace(getenv("KIMI_API_KEY")) != "" || strings.TrimSpace(getenv("MOONSHOT_API_KEY")) != "" {
			return AuthStatus{
				Kind:    "logged_in",
				Source:  "env:KIMI_API_KEY",
				Account: &LoginAccount{Credential: "api_key", Method: "apiKey"},
			}
		}
		for _, candidate := range []struct {
			rel    string
			source string
			method string
		}{
			{filepath.Join(".kimi-code", "oauth"), "~/.kimi-code/oauth", "oauth"},
			{filepath.Join(".kimi-code", "credentials"), "~/.kimi-code/credentials", "account"},
			{filepath.Join(".kimi", "credentials"), "~/.kimi/credentials", "account"},
		} {
			if entries, err := os.ReadDir(filepath.Join(home, candidate.rel)); err == nil && len(entries) > 0 {
				return AuthStatus{
					Kind:    "logged_in",
					Source:  candidate.source,
					Account: &LoginAccount{Credential: "account", Method: candidate.method},
				}
			}
		}
		return AuthStatus{Kind: "logged_out", Source: "~/.kimi-code/oauth"}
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
