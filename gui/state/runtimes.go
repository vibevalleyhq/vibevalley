package state

import "vibevalley.dev/vibevalley/internal/protocol"

// RuntimesHaveLiveModels reports whether any runtime in the slice has probed model entries.
func RuntimesHaveLiveModels(runtimes []protocol.RuntimeInfo) bool {
	for _, rt := range runtimes {
		if rt.Models != nil && len(*rt.Models) > 0 {
			return true
		}
	}
	return false
}

// DefaultLocalRuntimes returns the built-in fallback runtime catalog used before the first live probe completes.
func DefaultLocalRuntimes() []protocol.RuntimeInfo {
	claudeModels := []protocol.ModelEntry{
		{Id: "default", Name: "default"},
		{Id: "opus", Name: "claude-opus-4-6"},
		{Id: "sonnet", Name: "claude-sonnet-4-6"},
		{Id: "haiku", Name: "claude-haiku-4-5"},
		{Id: "claude-opus-4-6", Name: "Claude Opus 4.6"},
		{Id: "claude-sonnet-4-6", Name: "Claude Sonnet 4.6"},
		{Id: "claude-sonnet-4-5", Name: "Claude Sonnet 4.5"},
		{Id: "claude-haiku-4-5", Name: "Claude Haiku 4.5"},
		{Id: "claude-3-7-sonnet", Name: "Claude 3.7 Sonnet"},
		{Id: "claude-3-5-sonnet", Name: "Claude 3.5 Sonnet"},
		{Id: "claude-3-5-haiku", Name: "Claude 3.5 Haiku"},
		{Id: "claude-opus-4-1", Name: "Claude Opus 4.1"},
		{Id: "claude-sonnet-4-0", Name: "Claude Sonnet 4.0"},
		{Id: "claude-opus-4-0", Name: "Claude Opus 4.0"},
	}
	codexModels := []protocol.ModelEntry{
		{Id: "gpt-6.3-astra", Name: "GPT-6.3 Astra", EffortLevels: []string{"low", "medium", "high", "xhigh"}, IsDefault: true},
		{Id: "gpt-6.2-sol", Name: "GPT-6.2 Sol", EffortLevels: []string{"low", "medium", "high", "xhigh"}},
	}
	openModels := []protocol.ModelEntry{{Id: "opencode/default", Name: "opencode default", IsDefault: true}}
	dshModels := []protocol.ModelEntry{{Id: `["deepseek-official","deepseek-chat"]`, Name: "deepseek-chat", IsDefault: true}}
	vivianModels := []protocol.ModelEntry{{Id: "deepseek/deepseek-chat", Name: "DeepSeek · DeepSeek Chat", IsDefault: true}}
	grokModels := []protocol.ModelEntry{{Id: "grok-3", Name: "Grok 3", IsDefault: true}}
	kimiModels := []protocol.ModelEntry{{Id: "kimi-k2.5", Name: "Kimi K2.5", IsDefault: true}}
	agyModels := []protocol.ModelEntry{{Id: "gemini-2.5-pro", Name: "Gemini 2.5 Pro", IsDefault: true}}
	piModels := []protocol.ModelEntry{{Id: "anthropic/claude-sonnet-4-6", Name: "Claude Sonnet 4.6 (anthropic)", IsDefault: true}}

	codexLeft := protocol.JsNumber(92)
	return []protocol.RuntimeInfo{
		{
			Id:     "claude",
			Preset: protocol.RuntimePreset{Id: "claude", Label: "Claude Code", Blurb: "Anthropic 的命令行编码 agent。"},
			Support: protocol.RuntimeSupport{
				Steer:        true,
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels, protocol.RuntimeCapabilityAccountUsage, protocol.RuntimeCapabilitySkills, protocol.RuntimeCapabilityMcpServers},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaExecutable,
				Command: "claude",
				Version: new("2.1.322"),
			}),
			Models:   &claudeModels,
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
		{
			Id:     "codex",
			Preset: protocol.RuntimePreset{Id: "codex", Label: "Codex", Blurb: "OpenAI 的编码 agent，走 app-server。"},
			Support: protocol.RuntimeSupport{
				Steer:        true,
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels, protocol.RuntimeCapabilityAccountUsage, protocol.RuntimeCapabilityMcpServers},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaExecutable,
				Command: "/usr/local/bin/codex",
				Version: new("0.172.0"),
			}),
			Models:   &codexModels,
			Quota:    &protocol.RuntimeQuota{Left: &codexLeft, Text: "92%"},
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
		{
			Id:     "dsh",
			Preset: protocol.RuntimePreset{Id: "dsh", Label: "DeepSeek Harness", Blurb: "DeepSeek 的命令行编码 agent（dsh），走 ACP。"},
			Support: protocol.RuntimeSupport{
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels, protocol.RuntimeCapabilityMcpServers},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaExecutable,
				Command: "dsh",
				Version: new("0.2.0"),
			}),
			Models:   &dshModels,
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
		{
			Id:     "opencode",
			Preset: protocol.RuntimePreset{Id: "opencode", Label: "opencode", Blurb: "开源的终端编码 agent，走 ACP。"},
			Support: protocol.RuntimeSupport{
				Steer:        true,
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels, protocol.RuntimeCapabilityTools},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaExecutable,
				Command: "/usr/local/bin/opencode",
				Version: new("2.3.0"),
			}),
			Models:   &openModels,
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
		{
			Id:     "vivian",
			Preset: protocol.RuntimePreset{Id: "vivian", Label: "Vivian", Blurb: "Vivian 是 VibeValley 内置编码队友，默认使用「主力对话（Primary Chat）」配置的模型商与模型。"},
			Support: protocol.RuntimeSupport{
				Steer:        true,
				InProcess:    true,
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels, protocol.RuntimeCapabilitySkills, protocol.RuntimeCapabilityTools},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaBundled,
				Command: "in-process",
				Version: new("0.1.0"),
			}),
			Models:   &vivianModels,
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
		{
			Id:     "grok",
			Preset: protocol.RuntimePreset{Id: "grok", Label: "Grok", Blurb: "xAI 的 grok CLI，走 ACP。"},
			Support: protocol.RuntimeSupport{
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaExecutable,
				Command: "/usr/local/bin/grok",
				Version: new("1.0.100"),
			}),
			Models:   &grokModels,
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
		{
			Id:     "kimi",
			Preset: protocol.RuntimePreset{Id: "kimi", Label: "Kimi", Blurb: "Moonshot 的 kimi CLI，走 KAP WebSocket。"},
			Support: protocol.RuntimeSupport{
				Steer:        true,
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels, protocol.RuntimeCapabilitySkills},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaExecutable,
				Command: "kimi",
				Version: new("2.10.0"),
			}),
			Models:   &kimiModels,
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
		{
			Id:     "antigravity",
			Preset: protocol.RuntimePreset{Id: "antigravity", Label: "Antigravity", Blurb: "Google 的 Antigravity agent (agy)，走 ACP。"},
			Support: protocol.RuntimeSupport{
				Steer:        true,
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels, protocol.RuntimeCapabilityAccountUsage, protocol.RuntimeCapabilitySkills},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaExecutable,
				Command: "agy",
				Version: new("1.5.25"),
			}),
			Models:   &agyModels,
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
		{
			Id:     "pi",
			Preset: protocol.RuntimePreset{Id: "pi", Label: "Pi", Blurb: "Pi 命令行编码 agent，走 JSONL RPC。"},
			Support: protocol.RuntimeSupport{
				Steer:        true,
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels, protocol.RuntimeCapabilitySkills, protocol.RuntimeCapabilityMcpServers, protocol.RuntimeCapabilityTools},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaExecutable,
				Command: "pi",
				Version: new("1.9.0"),
			}),
			Models:   &piModels,
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
	}
}
