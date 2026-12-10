package store

import (
	"context"

	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
)

// KVService provides namespaced JSON key-value persistence backed by the domain_kv table.
type KVService struct {
	db *Database
}

func newKVService(d *Database) *KVService {
	return &KVService{db: d}
}

// Get returns the stored valueJSON for (namespace, key) and whether a row existed.
func (s *KVService) Get(ctx context.Context, namespace, key string) (string, bool, error) {
	exec := s.db.reader()
	var (
		val string
		err error
	)
	if isPostgres(exec) {
		val, err = pgKVGet(ctx, exec, namespace, key)
	} else {
		val, err = sqliteQ(exec).GetDomainKV(ctx, sqlitegen.GetDomainKVParams{
			Namespace: namespace,
			Key:       key,
		})
	}
	if db.IsNotFound(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, wrapErr("kv.get", err)
	}
	return val, true, nil
}

// Put upserts (namespace, key) with valueJSON and updatedAt.
func (s *KVService) Put(ctx context.Context, namespace, key, valueJSON string, updatedAt int64) error {
	exec := s.db.writer()
	var err error
	if isPostgres(exec) {
		err = pgKVPut(ctx, exec, namespace, key, valueJSON, updatedAt)
	} else {
		err = sqliteQ(exec).UpsertDomainKV(ctx, sqlitegen.UpsertDomainKVParams{
			Namespace: namespace,
			Key:       key,
			ValueJson: valueJSON,
			UpdatedAt: updatedAt,
		})
	}
	return wrapErr("kv.put", err)
}

// Delete removes (namespace, key) if present.
func (s *KVService) Delete(ctx context.Context, namespace, key string) error {
	exec := s.db.writer()
	var err error
	if isPostgres(exec) {
		err = pgKVDelete(ctx, exec, namespace, key)
	} else {
		err = sqliteQ(exec).DeleteDomainKV(ctx, sqlitegen.DeleteDomainKVParams{
			Namespace: namespace,
			Key:       key,
		})
	}
	return wrapErr("kv.delete", err)
}

// ListNamespace returns all key -> valueJSON entries in namespace.
func (s *KVService) ListNamespace(ctx context.Context, namespace string) (map[string]string, error) {
	exec := s.db.reader()
	out := make(map[string]string)
	if isPostgres(exec) {
		return pgKVListNamespace(ctx, exec, namespace)
	}
	rows, err := sqliteQ(exec).ListDomainKVNamespace(ctx, namespace)
	if err != nil {
		return nil, wrapErr("kv.list_namespace", err)
	}
	for _, r := range rows {
		out[r.Key] = r.ValueJson
	}
	return out, nil
}
