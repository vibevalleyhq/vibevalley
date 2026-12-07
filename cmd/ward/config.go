package main

import (
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// GuardConfig holds configurable governance rules loaded from ward.toml (optional) merged with defaults.
type GuardConfig struct {
	ModulePrefix    string
	BannedImports   []string
	TeamAllowedDirs []string
	MaxFileLines    int
}

type wardTomlFile struct {
	GoGuard *struct {
		ModulePrefix    string   `toml:"module_prefix"`
		BannedImports   []string `toml:"banned_imports"`
		TeamAllowedDirs []string `toml:"team_allowed_dirs"`
		MaxFileLines    int      `toml:"max_file_lines"`
	} `toml:"go_guard"`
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
	}
}

// LoadGuardConfig merges optional [go_guard] overrides from <root>/ward.toml with DefaultGuardConfig.
func LoadGuardConfig(root string) GuardConfig {
	cfg := DefaultGuardConfig()
	path := filepath.Join(root, "ward.toml")
	raw, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	var parsed wardTomlFile
	if _, err := toml.Decode(string(raw), &parsed); err != nil || parsed.GoGuard == nil {
		return cfg
	}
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
	return cfg
}
