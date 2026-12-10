//go:build !team

package store

import (
	"context"

	"vibevalley.dev/vibevalley/pkg/db"
)

func pgKVGet(_ context.Context, _ db.Executor, _, _ string) (string, error) {
	return "", wrapErr("kv.get", db.ErrTeamNotEnabled)
}

func pgKVPut(_ context.Context, _ db.Executor, _, _, _ string, _ int64) error {
	return wrapErr("kv.put", db.ErrTeamNotEnabled)
}

func pgKVDelete(_ context.Context, _ db.Executor, _, _ string) error {
	return wrapErr("kv.delete", db.ErrTeamNotEnabled)
}

func pgKVListNamespace(_ context.Context, _ db.Executor, _ string) (map[string]string, error) {
	return nil, wrapErr("kv.list_namespace", db.ErrTeamNotEnabled)
}
