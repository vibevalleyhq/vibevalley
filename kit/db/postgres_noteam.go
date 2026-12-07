//go:build !team

package db

import (
	"context"
	"fmt"
)

// OpenPostgres returns ErrTeamNotEnabled in non-team builds so desktop, CLI, and solo
// binaries contain zero PostgreSQL driver code.
func OpenPostgres(_ context.Context, cfg PostgresConfig) (*SqlPool, error) {
	return nil, fmt.Errorf("%w: %s", ErrTeamNotEnabled, RedactDBURL(cfg.URL))
}
