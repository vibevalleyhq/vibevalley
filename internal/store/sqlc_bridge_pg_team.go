//go:build team

package store

import (
	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
)

func postgresQ(exec db.Executor) *postgresgen.Queries {
	return postgresgen.New(exec)
}
