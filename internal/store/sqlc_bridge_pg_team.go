//go:build team

package store

import (
	"vibevalley.dev/vibevalley/kit/db"
	postgresgen "vibevalley.dev/vibevalley/pkg/db/postgres/generated"
)

func postgresQ(exec db.Executor) *postgresgen.Queries {
	return postgresgen.New(exec)
}
