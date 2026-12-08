//go:build !team

package server

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/internal/storesql"
)

// TeamBuildEnabled reports whether optional PostgreSQL team mode was compiled in (`-tags team`).
const TeamBuildEnabled = false

func openSQLService(ctx context.Context, cfg Config) (*storesql.Service, string, error) {
	rawURL := strings.TrimSpace(cfg.DatabaseURL)
	if rawURL != "" {
		lower := strings.ToLower(rawURL)
		if strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") {
			return nil, rawURL, fmt.Errorf("PostgreSQL database URL requires building with -tags team")
		}
		svc, err := storesql.OpenServiceURL(ctx, rawURL)
		return svc, rawURL, err
	}
	dbPath := filepath.Join(cfg.Home, "server.db")
	svc, err := storesql.OpenService(ctx, cfg.Home)
	return svc, dbPath, err
}
