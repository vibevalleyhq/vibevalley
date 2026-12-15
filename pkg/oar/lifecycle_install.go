package oar

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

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
	InstallFailedDownload        InstallFailureReason = "download_failed"
	InstallFailedNonScript       InstallFailureReason = "non_script_response"
	InstallFailedTimedOut        InstallFailureReason = "timed_out"
	InstallFailedInstaller       InstallFailureReason = "installer_failed"
	InstallFailedNotFoundAfter   InstallFailureReason = "not_found_after_install"
	InstallFailedUnusableAfter   InstallFailureReason = "unusable_after_install"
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
	bare := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(runtimeID)), "acp:")
	switch bare {
	case "antigravity":
		return &vendorInstallSpec{
			kind:          "script",
			source:        "https://antigravity.google/docs/cli",
			scriptURL:     "https://antigravity.google/cli/install.sh",
			shell:         "bash",
			display:       "curl -fsSL https://antigravity.google/cli/install.sh | bash",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".cache", "antigravity")} },
			windowsDetail: "Google documents, in PowerShell: irm https://antigravity.google/cli/install.ps1 | iex",
		}, true
	case "claude":
		return &vendorInstallSpec{
			kind:          "script",
			source:        "https://code.claude.com/docs/en/setup",
			scriptURL:     "https://claude.ai/install.sh",
			shell:         "bash",
			display:       "curl -fsSL https://claude.ai/install.sh | bash",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".local", "share", "claude")} },
			windowsDetail: "Anthropic documents, in PowerShell: irm https://claude.ai/install.ps1 | iex",
		}, true
	case "codex":
		return &vendorInstallSpec{
			kind:          "script",
			source:        "https://github.com/openai/codex#installing-and-running-codex-cli",
			scriptURL:     "https://chatgpt.com/codex/install.sh",
			shell:         "sh",
			shellEnv:      []string{"CODEX_NON_INTERACTIVE=1"},
			display:       "curl -fsSL https://chatgpt.com/codex/install.sh | CODEX_NON_INTERACTIVE=1 sh",
			tools:         []string{"curl", "sh"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".codex")} },
			windowsDetail: `OpenAI documents: powershell -ExecutionPolicy ByPass -c "irm https://chatgpt.com/codex/install.ps1 | iex"`,
		}, true
	case "opencode":
		return &vendorInstallSpec{
			kind:          "script",
			source:        "https://opencode.ai/v2/docs/",
			scriptURL:     "https://opencode.ai/v2/install",
			shell:         "bash",
			display:       "curl -fsSL https://opencode.ai/v2/install | bash",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".opencode", "bin")} },
			windowsDetail: "OpenCode 2 packages (npm install -g @opencode/cli) are documented on https://opencode.ai/v2/docs/",
		}, true
	case "kimi":
		return &vendorInstallSpec{
			kind:          "script",
			source:        "https://github.com/MoonshotAI/kimi-code#install",
			scriptURL:     "https://code.kimi.com/kimi-code/install.sh",
			shell:         "bash",
			display:       "curl -fsSL https://code.kimi.com/kimi-code/install.sh | bash",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".kimi-code")} },
			windowsDetail: "Moonshot documents, in PowerShell: irm https://code.kimi.com/kimi-code/install.ps1 | iex",
		}, true
	case "grok":
		return &vendorInstallSpec{
			kind:          "script",
			source:        "https://docs.x.ai/build/overview",
			scriptURL:     "https://x.ai/cli/install.sh",
			shell:         "bash",
			display:       "curl -fsSL https://x.ai/cli/install.sh | bash",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".grok", "bin"), filepath.Join(h, ".grok")} },
			windowsDetail: "xAI documents, in PowerShell: irm https://x.ai/cli/install.ps1 | iex",
		}, true
	case "qwen":
		return &vendorInstallSpec{
			kind:          "script",
			source:        "https://qwenlm.github.io/qwen-code-docs/en/users/quickstart/",
			scriptURL:     "https://qwen-code-assets.oss-cn-hangzhou.aliyuncs.com/installation/install-qwen-standalone.sh",
			shell:         "bash",
			shellArgs:     []string{"-s", "--", "--method", "standalone", "--no-modify-path"},
			display:       "curl -fsSL https://qwen-code-assets.oss-cn-hangzhou.aliyuncs.com/installation/install-qwen-standalone.sh | bash -s -- --method standalone --no-modify-path",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".qwen")} },
			windowsDetail: "Follow the official PowerShell installer at https://qwenlm.github.io/qwen-code-docs/en/users/quickstart/",
		}, true
	case "qoder":
		return &vendorInstallSpec{
			kind:          "script",
			source:        "https://docs.qoder.com/cli/troubleshoot-install",
			scriptURL:     "https://qoder.com/install",
			shell:         "bash",
			shellArgs:     []string{"-s", "--", "--skip-path"},
			display:       "curl -fsSL https://qoder.com/install | bash -s -- --skip-path",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".qoder")} },
			windowsDetail: "Follow Qoder's official Windows installation instructions at https://docs.qoder.com/cli/troubleshoot-install",
		}, true
	case "pi":
		return &vendorInstallSpec{
			kind:          "npm",
			source:        "https://github.com/earendil-works/pi#getting-started",
			npmPackage:    "@earendil-works/pi-coding-agent",
			ignoreScripts: true,
		}, true
	case "dsh":
		return &vendorInstallSpec{
			kind:       "npm",
			source:     "https://www.npmjs.com/package/@deepseek-ai/dsh",
			npmPackage: "@deepseek-ai/dsh",
		}, true
	case "codebuddy":
		return &vendorInstallSpec{
			kind:       "npm",
			source:     "https://www.codebuddy.ai/docs/cli/installation",
			npmPackage: "@tencent-ai/codebuddy-code",
		}, true
	case "minimax-code":
		return &vendorInstallSpec{
			kind:       "npm",
			source:     "https://agent.minimax.io/docs/cli/quick-start",
			npmPackage: "@minimax-ai/code",
		}, true
	case "vivian", "scripted":
		return &vendorInstallSpec{kind: "bundled"}, true
	default:
		return nil, false
	}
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
	lower := strings.ToLower(filepath.ToSlash(binPath))
	return strings.Contains(lower, "/cellar/") ||
		strings.Contains(lower, "/homebrew/") ||
		strings.Contains(lower, "linuxbrew") ||
		strings.Contains(lower, "/nix/store/") ||
		strings.Contains(lower, "winget")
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
	bare := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(runtimeID)), "acp:")
	switch bare {
	case "claude", "codex", "antigravity", "grok":
		return []string{inst.Path, "update"}, ""
	case "kimi":
		return []string{inst.Path, "upgrade", "-y"}, ""
	case "opencode":
		return []string{inst.Path, "upgrade"}, ""
	case "pi", "dsh", "codebuddy", "minimax-code":
		leaf, _ := resolveLeafInstallSpec(bare)
		if leaf != nil && leaf.kind == "npm" {
			cmd := []string{"npm", "install", "-g"}
			if leaf.ignoreScripts {
				cmd = append(cmd, "--ignore-scripts")
			}
			cmd = append(cmd, leaf.npmPackage+"@latest")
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
			return UpgradeResult{Kind: "failed", Reason: "timed_out", Output: output}
		}
		var code *int
		if ee, ok := err.(*exec.ExitError); ok {
			c := ee.ExitCode()
			code = &c
		}
		return UpgradeResult{Kind: "failed", Reason: "unknown", ExitCode: code, Output: output}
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
