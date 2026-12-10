//go:build team

package store

import (
	"context"

	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
)

func pgKVGet(ctx context.Context, exec db.Executor, namespace, key string) (string, error) {
	return postgresQ(exec).GetDomainKV(ctx, postgresgen.GetDomainKVParams{
		Namespace: namespace,
		Key:       key,
	})
}

func pgKVPut(ctx context.Context, exec db.Executor, namespace, key, valueJSON string, updatedAt int64) error {
	return postgresQ(exec).UpsertDomainKV(ctx, postgresgen.UpsertDomainKVParams{
		Namespace: namespace,
		Key:       key,
		ValueJson: valueJSON,
		UpdatedAt: updatedAt,
	})
}

func pgKVDelete(ctx context.Context, exec db.Executor, namespace, key string) error {
	return postgresQ(exec).DeleteDomainKV(ctx, postgresgen.DeleteDomainKVParams{
		Namespace: namespace,
		Key:       key,
	})
}

func pgKVListNamespace(ctx context.Context, exec db.Executor, namespace string) (map[string]string, error) {
	rows, err := postgresQ(exec).ListDomainKVNamespace(ctx, namespace)
	if err != nil {
		return nil, wrapErr("kv.list_namespace", err)
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.Key] = r.ValueJson
	}
	return out, nil
}
