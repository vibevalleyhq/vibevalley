package store

import (
	"context"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// KVRepo provides namespaced JSON key-value persistence backed by the domain_kv table.
type KVRepo struct {
	db *Database
}

func newKVRepo(d *Database) *KVRepo {
	return &KVRepo{db: d}
}

// Get returns the stored valueJSON for (namespace, key) and whether a row existed.
func (s *KVRepo) Get(ctx context.Context, namespace, key string) (string, bool, error) {
	exec := s.db.reader()
	var (
		val string
		err error
	)
	val, err = sqliteQ(exec).GetDomainKV(ctx, sqlitegen.GetDomainKVParams{
		Namespace: namespace,
		Key:       key,
	})
	if db.IsNotFound(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, wrapErr("kv.get", err)
	}
	return val, true, nil
}

// Put upserts (namespace, key) with valueJSON and updatedAt without emitting dirty signals.
func (s *KVRepo) Put(ctx context.Context, namespace, key, valueJSON string, updatedAt int64) error {
	return s.PutDirty(ctx, namespace, key, valueJSON, updatedAt, 0)
}

// PutDirty upserts (namespace, key) and emits mask/stamps via OnDomainDirty after commit.
func (s *KVRepo) PutDirty(ctx context.Context, namespace, key, valueJSON string, updatedAt int64, mask protocol.SliceMask, stamps ...protocol.DomainStampKind) error {
	return s.db.WriteTx(ctx, mask, stamps, func(tx *Tx) error {
		err := sqliteQ(tx.raw).UpsertDomainKV(ctx, sqlitegen.UpsertDomainKVParams{
			Namespace: namespace,
			Key:       key,
			ValueJson: valueJSON,
			UpdatedAt: updatedAt,
		})
		return wrapErr("kv.put", err)
	})
}

// Delete removes (namespace, key) if present without emitting dirty signals.
func (s *KVRepo) Delete(ctx context.Context, namespace, key string) error {
	return s.DeleteDirty(ctx, namespace, key, 0)
}

// DeleteDirty removes (namespace, key) and emits mask/stamps via OnDomainDirty after commit.
func (s *KVRepo) DeleteDirty(ctx context.Context, namespace, key string, mask protocol.SliceMask, stamps ...protocol.DomainStampKind) error {
	return s.db.WriteTx(ctx, mask, stamps, func(tx *Tx) error {
		err := sqliteQ(tx.raw).DeleteDomainKV(ctx, sqlitegen.DeleteDomainKVParams{
			Namespace: namespace,
			Key:       key,
		})
		return wrapErr("kv.delete", err)
	})
}

// ListNamespace returns all key -> valueJSON entries in namespace.
func (s *KVRepo) ListNamespace(ctx context.Context, namespace string) (map[string]string, error) {
	exec := s.db.reader()
	out := make(map[string]string)
	rows, err := sqliteQ(exec).ListDomainKVNamespace(ctx, namespace)
	if err != nil {
		return nil, wrapErr("kv.list_namespace", err)
	}
	for _, r := range rows {
		out[r.Key] = r.ValueJson
	}
	return out, nil
}
