package cse

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// FindDeepModule returns the exact DeepModuleSpec for relPkg when declared.
func (c Config) FindDeepModule(relPkg string) (DeepModuleSpec, bool) {
	for _, dm := range c.DeepModules {
		if dm.Path == relPkg {
			return dm, true
		}
	}
	return DeepModuleSpec{}, false
}

// DefaultConfig returns baseline self-examination defaults before merging cse.toml.
func defaultConfigCore() Config {
	return Config{
		Thresholds: ThresholdConfig{
			MaxFileLines:     1500,
			MaxPkgLines:      15000,
			MaxPkgFiles:      30,
			MaxReceiverFiles: 10,
			MaxFuncCC:        25,
			MaxFuncNesting:   5,
			MaxPkgFanOut:     14,
			HighBlastRatio:   0.30,
		},
		Budgets: BudgetConfig{
			AgentsMDMaxBytes:     5120,
			DocsAgentsMDMaxBytes: 3072,
			SkillMDMaxBytes:      5120,
			SkillsTotalMaxBytes:  25600,
			SubsystemDocMaxBytes: 8192,
			DocMaxBytes:          15360,
		},
		Docs: DocsConfig{
			IndexFile:     "docs/README.md",
			SkipDirs:      []string{"docs/reports"},
			ExemptOrphans: []string{"docs/README.md", "docs/AGENTS.md", "docs/subsystems/README.md"},
		},
	}
}

// LoadConfigStrict reads and validates <root>/cse.toml when present, merging onto base.
func loadConfigStrictCore(root string, base Config) (Config, error) {
	cfg := base
	applyMissingDefaults(&cfg)
	path := filepath.Join(root, "cse.toml")
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("read %s: %w", path, err)
	}
	if _, err := toml.Decode(string(raw), &cfg); err != nil {
		return cfg, fmt.Errorf("parse %s: %w", path, err)
	}
	applyMissingDefaults(&cfg)
	return cfg, nil
}

func applyMissingDefaults(cfg *Config) {
	def := DefaultConfig()
	if cfg.Thresholds.MaxFileLines <= 0 {
		cfg.Thresholds.MaxFileLines = def.Thresholds.MaxFileLines
	}
	if cfg.Thresholds.MaxPkgLines <= 0 {
		cfg.Thresholds.MaxPkgLines = def.Thresholds.MaxPkgLines
	}
	if cfg.Thresholds.MaxPkgFiles <= 0 {
		cfg.Thresholds.MaxPkgFiles = def.Thresholds.MaxPkgFiles
	}
	if cfg.Thresholds.MaxReceiverFiles <= 0 {
		cfg.Thresholds.MaxReceiverFiles = def.Thresholds.MaxReceiverFiles
	}
	if cfg.Thresholds.MaxFuncCC <= 0 {
		cfg.Thresholds.MaxFuncCC = def.Thresholds.MaxFuncCC
	}
	if cfg.Thresholds.MaxFuncNesting <= 0 {
		cfg.Thresholds.MaxFuncNesting = def.Thresholds.MaxFuncNesting
	}
	if cfg.Thresholds.MaxPkgFanOut <= 0 {
		cfg.Thresholds.MaxPkgFanOut = def.Thresholds.MaxPkgFanOut
	}
	if cfg.Thresholds.HighBlastRatio <= 0 {
		cfg.Thresholds.HighBlastRatio = def.Thresholds.HighBlastRatio
	}
	applyBudgetDefaults(&cfg.Budgets, def.Budgets)
	if cfg.Docs.IndexFile == "" {
		cfg.Docs.IndexFile = def.Docs.IndexFile
	}
	if len(cfg.Docs.SkipDirs) == 0 {
		cfg.Docs.SkipDirs = def.Docs.SkipDirs
	}
	if len(cfg.Docs.ExemptOrphans) == 0 {
		cfg.Docs.ExemptOrphans = def.Docs.ExemptOrphans
	}
}

func applyBudgetDefaults(b *BudgetConfig, def BudgetConfig) {
	if b.AgentsMDMaxBytes <= 0 {
		b.AgentsMDMaxBytes = def.AgentsMDMaxBytes
	}
	if b.DocsAgentsMDMaxBytes <= 0 {
		b.DocsAgentsMDMaxBytes = def.DocsAgentsMDMaxBytes
	}
	if b.SkillMDMaxBytes <= 0 {
		b.SkillMDMaxBytes = def.SkillMDMaxBytes
	}
	if b.SkillsTotalMaxBytes <= 0 {
		b.SkillsTotalMaxBytes = def.SkillsTotalMaxBytes
	}
	if b.SubsystemDocMaxBytes <= 0 {
		b.SubsystemDocMaxBytes = def.SubsystemDocMaxBytes
	}
	if b.DocMaxBytes <= 0 {
		b.DocMaxBytes = def.DocMaxBytes
	}
}
