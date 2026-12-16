package oar

import (
	"path/filepath"
	"slices"
	"strings"
)

// RuntimeDescriptor is the single-source metadata table for a runtime's vendor install spec,
// non-interactive native upgrade command, and zero-turn skill/command discovery directories.
type RuntimeDescriptor struct {
	ID                 string
	Install            *vendorInstallSpec
	UpgradeSubcmd      []string // appended to binary path when non-empty; npm specs upgrade via npm @latest
	HasSkillCatalog    bool
	ProjectSkillDirs   []string
	UserSkillDirs      []string
	HasCommandCatalog  bool
	ProjectCommandDirs []string
	UserCommandDirs    []string
}

var builtinRuntimeDescriptors = []RuntimeDescriptor{
	{
		ID: "antigravity",
		Install: &vendorInstallSpec{
			kind:          "script",
			source:        "https://antigravity.google/docs/cli",
			scriptURL:     "https://antigravity.google/cli/install.sh",
			shell:         "bash",
			display:       "curl -fsSL https://antigravity.google/cli/install.sh | bash",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".cache", "antigravity")} },
			windowsDetail: "Google documents, in PowerShell: irm https://antigravity.google/cli/install.ps1 | iex",
		},
		UpgradeSubcmd:    []string{"update"},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".agents/skills", ".gemini/skills"},
		UserSkillDirs:    []string{".gemini/config/skills", ".gemini/antigravity-cli/builtin/skills"},
	},
	{
		ID: "claude",
		Install: &vendorInstallSpec{
			kind:          "script",
			source:        "https://code.claude.com/docs/en/setup",
			scriptURL:     "https://claude.ai/install.sh",
			shell:         "bash",
			display:       "curl -fsSL https://claude.ai/install.sh | bash",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".local", "share", "claude")} },
			windowsDetail: "Anthropic documents, in PowerShell: irm https://claude.ai/install.ps1 | iex",
		},
		UpgradeSubcmd:      []string{"update"},
		HasSkillCatalog:    true,
		ProjectSkillDirs:   []string{".claude/skills", ".agents/skills"},
		UserSkillDirs:      []string{".claude/skills"},
		HasCommandCatalog:  true,
		ProjectCommandDirs: []string{".claude/commands"},
		UserCommandDirs:    []string{".claude/commands"},
	},
	{
		ID: "codex",
		Install: &vendorInstallSpec{
			kind:          "script",
			source:        "https://github.com/openai/codex#installing-and-running-codex-cli",
			scriptURL:     "https://chatgpt.com/codex/install.sh",
			shell:         "sh",
			shellEnv:      []string{"CODEX_NON_INTERACTIVE=1"},
			display:       "curl -fsSL https://chatgpt.com/codex/install.sh | CODEX_NON_INTERACTIVE=1 sh",
			tools:         []string{"curl", "sh"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".codex")} },
			windowsDetail: `OpenAI documents: powershell -ExecutionPolicy ByPass -c "irm https://chatgpt.com/codex/install.ps1 | iex"`,
		},
		UpgradeSubcmd:    []string{"update"},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".codex/skills", ".agents/skills"},
		UserSkillDirs:    []string{".codex/skills"},
	},
	{
		ID: "opencode",
		Install: &vendorInstallSpec{
			kind:          "script",
			source:        "https://opencode.ai/v2/docs/",
			scriptURL:     "https://opencode.ai/v2/install",
			shell:         "bash",
			display:       "curl -fsSL https://opencode.ai/v2/install | bash",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".opencode", "bin")} },
			windowsDetail: "OpenCode 2 packages (npm install -g @opencode/cli) are documented on https://opencode.ai/v2/docs/",
		},
		UpgradeSubcmd:      []string{"upgrade"},
		HasSkillCatalog:    true,
		ProjectSkillDirs:   []string{".opencode/skills", ".agents/skills"},
		UserSkillDirs:      []string{".config/opencode/skills", ".opencode/skills"},
		HasCommandCatalog:  true,
		ProjectCommandDirs: []string{".opencode/commands"},
		UserCommandDirs:    []string{".config/opencode/commands", ".opencode/commands"},
	},
	{
		ID: "kimi",
		Install: &vendorInstallSpec{
			kind:          "script",
			source:        "https://github.com/MoonshotAI/kimi-code#install",
			scriptURL:     "https://code.kimi.com/kimi-code/install.sh",
			shell:         "bash",
			display:       "curl -fsSL https://code.kimi.com/kimi-code/install.sh | bash",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".kimi-code")} },
			windowsDetail: "Moonshot documents, in PowerShell: irm https://code.kimi.com/kimi-code/install.ps1 | iex",
		},
		UpgradeSubcmd:    []string{"upgrade", "-y"},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".kimi/skills", ".agents/skills"},
		UserSkillDirs:    []string{".kimi/skills"},
	},
	{
		ID: "grok",
		Install: &vendorInstallSpec{
			kind:          "script",
			source:        "https://docs.x.ai/build/overview",
			scriptURL:     "https://x.ai/cli/install.sh",
			shell:         "bash",
			display:       "curl -fsSL https://x.ai/cli/install.sh | bash",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".grok", "bin"), filepath.Join(h, ".grok")} },
			windowsDetail: "xAI documents, in PowerShell: irm https://x.ai/cli/install.ps1 | iex",
		},
		UpgradeSubcmd:    []string{"update"},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".grok/skills", ".agents/skills"},
		UserSkillDirs:    []string{".grok/skills"},
	},
	{
		ID: "qwen",
		Install: &vendorInstallSpec{
			kind:          "script",
			source:        "https://qwenlm.github.io/qwen-code-docs/en/users/quickstart/",
			scriptURL:     "https://qwen-code-assets.oss-cn-hangzhou.aliyuncs.com/installation/install-qwen-standalone.sh",
			shell:         "bash",
			shellArgs:     []string{"-s", "--", "--method", "standalone", "--no-modify-path"},
			display:       "curl -fsSL https://qwen-code-assets.oss-cn-hangzhou.aliyuncs.com/installation/install-qwen-standalone.sh | bash -s -- --method standalone --no-modify-path",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".qwen")} },
			windowsDetail: "Follow the official PowerShell installer at https://qwenlm.github.io/qwen-code-docs/en/users/quickstart/",
		},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".qwen/skills", ".agents/skills"},
		UserSkillDirs:    []string{".qwen/skills"},
	},
	{
		ID: "qoder",
		Install: &vendorInstallSpec{
			kind:          "script",
			source:        "https://docs.qoder.com/cli/troubleshoot-install",
			scriptURL:     "https://qoder.com/install",
			shell:         "bash",
			shellArgs:     []string{"-s", "--", "--skip-path"},
			display:       "curl -fsSL https://qoder.com/install | bash -s -- --skip-path",
			tools:         []string{"curl", "bash"},
			writeDirs:     func(h string) []string { return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".qoder")} },
			windowsDetail: "Follow Qoder's official Windows installation instructions at https://docs.qoder.com/cli/troubleshoot-install",
		},
	},
	{
		ID: "pi",
		Install: &vendorInstallSpec{
			kind:          "npm",
			source:        "https://github.com/earendil-works/pi#getting-started",
			npmPackage:    "@earendil-works/pi-coding-agent",
			ignoreScripts: true,
		},
		HasSkillCatalog:    true,
		ProjectSkillDirs:   []string{".pi/skills", ".agents/skills"},
		UserSkillDirs:      []string{".pi/agent/skills", ".pi/skills"},
		HasCommandCatalog:  true,
		ProjectCommandDirs: []string{".pi/prompts"},
		UserCommandDirs:    []string{".pi/agent/prompts", ".pi/prompts"},
	},
	{
		ID: "dsh",
		Install: &vendorInstallSpec{
			kind:       "npm",
			source:     "https://www.npmjs.com/package/@deepseek-ai/dsh",
			npmPackage: "@deepseek-ai/dsh",
		},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".dsh/skills", ".agents/skills"},
		UserSkillDirs:    []string{".dsh/skills"},
	},
	{
		ID: "codebuddy",
		Install: &vendorInstallSpec{
			kind:       "npm",
			source:     "https://www.codebuddy.ai/docs/cli/installation",
			npmPackage: "@tencent-ai/codebuddy-code",
		},
	},
	{
		ID: "minimax-code",
		Install: &vendorInstallSpec{
			kind:       "npm",
			source:     "https://agent.minimax.io/docs/cli/quick-start",
			npmPackage: "@minimax-ai/code",
		},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".minimax/skills", ".agents/skills"},
		UserSkillDirs:    []string{".minimax/skills"},
	},
	{
		ID:               "vivian",
		Install:          &vendorInstallSpec{kind: "bundled"},
		HasSkillCatalog:  true,
		ProjectSkillDirs: []string{".agents/skills"},
	},
	{
		ID:      "scripted",
		Install: &vendorInstallSpec{kind: "bundled"},
	},
}

// LookupRuntimeDescriptor looks up static lifecycle and inventory metadata for runtimeID (stripping an optional "acp:" prefix).
func LookupRuntimeDescriptor(runtimeID string) (*RuntimeDescriptor, bool) {
	bare := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(runtimeID)), "acp:")
	for i := range builtinRuntimeDescriptors {
		if builtinRuntimeDescriptors[i].ID == bare {
			return &builtinRuntimeDescriptors[i], true
		}
	}
	return nil, false
}

// AllRuntimeDescriptors returns a copy of all registered RuntimeDescriptors.
func AllRuntimeDescriptors() []RuntimeDescriptor {
	return slices.Clone(builtinRuntimeDescriptors)
}
