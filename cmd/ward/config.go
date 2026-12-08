package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// GuardConfig holds configurable governance rules loaded from ward.toml (optional) merged with defaults.
type GuardConfig struct {
	ModulePrefix    string            `json:"modulePrefix"`
	BannedImports   []string          `json:"bannedImports"`
	TeamAllowedDirs []string          `json:"teamAllowedDirs"`
	MaxFileLines    int               `json:"maxFileLines"`
	Budgets         BudgetConfig      `json:"budgets"`
	Layers          LayerConfig       `json:"layers"`
	PackageDocs     map[string]string `json:"packageDocs,omitempty"`
}

// BudgetConfig defines context-size budgets enforced by ward docs.
type BudgetConfig struct {
	AgentsMDMaxBytes    int `toml:"agents_md_max_bytes" json:"agentsMdMaxBytes"`
	SkillMDMaxBytes     int `toml:"skill_md_max_bytes" json:"skillMdMaxBytes"`
	SkillsTotalMaxBytes int `toml:"skills_total_max_bytes" json:"skillsTotalMaxBytes"`
}

// LayerConfig declares the repository's layer topology for introspection.
type LayerConfig struct {
	Ring0Kit  []string `toml:"ring0_kit" json:"ring0Kit,omitempty"`
	L0Pure    []string `toml:"l0_pure" json:"l0Pure,omitempty"`
	L1Domains []string `toml:"l1_domains" json:"l1Domains,omitempty"`
	L1Support []string `toml:"l1_support" json:"l1Support,omitempty"`
	L2Storage []string `toml:"l2_storage" json:"l2Storage,omitempty"`
	L3Server  []string `toml:"l3_server" json:"l3Server,omitempty"`
	L3Clients []string `toml:"l3_clients" json:"l3Clients,omitempty"`
}

type wardTomlFile struct {
	GoGuard *struct {
		ModulePrefix    string   `toml:"module_prefix"`
		BannedImports   []string `toml:"banned_imports"`
		TeamAllowedDirs []string `toml:"team_allowed_dirs"`
		MaxFileLines    int      `toml:"max_file_lines"`
	} `toml:"go_guard"`
	Budgets     *BudgetConfig     `toml:"budgets"`
	Layers      *LayerConfig      `toml:"layers"`
	PackageDocs map[string]string `toml:"package_docs"`
}

// DefaultGuardConfig returns the VibeValley Go static governance defaults.
func DefaultGuardConfig() GuardConfig {
	return GuardConfig{
		ModulePrefix: "vibevalley.dev/vibevalley",
		BannedImports: []string{
			"gorm.io/gorm",
			"entgo.io/ent",
			"github.com/mattn/go-sqlite3",
			"github.com/gin-gonic/gin",
			"github.com/gofiber/fiber",
			"github.com/spf13/cobra",
			"github.com/spf13/viper",
			"go.uber.org/zap",
			"github.com/rs/zerolog",
			"github.com/aws/aws-sdk-go-v2",
		},
		TeamAllowedDirs: []string{
			"kit/db",
			"internal/storesql",
			"internal/server",
			"cmd/vibevalley-server",
		},
		MaxFileLines: 800,
		Budgets: BudgetConfig{
			AgentsMDMaxBytes:    5120,
			SkillMDMaxBytes:     5120,
			SkillsTotalMaxBytes: 25600,
		},
	}
}

// LoadGuardConfigStrict loads and validates <root>/ward.toml when present, returning an error if malformed.
func LoadGuardConfigStrict(root string) (GuardConfig, error) {
	cfg := DefaultGuardConfig()
	path := filepath.Join(root, "ward.toml")
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("read %s: %w", path, err)
	}
	var parsed wardTomlFile
	if _, err := toml.Decode(string(raw), &parsed); err != nil {
		return cfg, fmt.Errorf("parse %s: %w", path, err)
	}
	if parsed.GoGuard != nil {
		g := parsed.GoGuard
		if g.ModulePrefix != "" {
			cfg.ModulePrefix = g.ModulePrefix
		}
		if len(g.BannedImports) > 0 {
			cfg.BannedImports = g.BannedImports
		}
		if len(g.TeamAllowedDirs) > 0 {
			cfg.TeamAllowedDirs = g.TeamAllowedDirs
		}
		if g.MaxFileLines > 0 {
			cfg.MaxFileLines = g.MaxFileLines
		}
	}
	if parsed.Budgets != nil {
		if parsed.Budgets.AgentsMDMaxBytes > 0 {
			cfg.Budgets.AgentsMDMaxBytes = parsed.Budgets.AgentsMDMaxBytes
		}
		if parsed.Budgets.SkillMDMaxBytes > 0 {
			cfg.Budgets.SkillMDMaxBytes = parsed.Budgets.SkillMDMaxBytes
		}
		if parsed.Budgets.SkillsTotalMaxBytes > 0 {
			cfg.Budgets.SkillsTotalMaxBytes = parsed.Budgets.SkillsTotalMaxBytes
		}
	}
	if parsed.Layers != nil {
		cfg.Layers = *parsed.Layers
	}
	if len(parsed.PackageDocs) > 0 {
		cfg.PackageDocs = parsed.PackageDocs
	}
	return cfg, nil
}

// LoadGuardConfig merges optional [go_guard] overrides from <root>/ward.toml with DefaultGuardConfig.
func LoadGuardConfig(root string) GuardConfig {
	cfg, err := LoadGuardConfigStrict(root)
	if err != nil {
		return DefaultGuardConfig()
	}
	return cfg
}
