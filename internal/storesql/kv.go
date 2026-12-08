package storesql

import (
	"context"

	"vibevalley.dev/vibevalley/kit/db"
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
	rows, err := db.From(tblDomainKV).
		WhereEq("namespace", db.TextVal(namespace)).
		WhereEq("key", db.TextVal(key)).
		Limit(1).
		QueryRows(ctx, s.db.reader(), "value_json")
	if err != nil {
		return "", false, wrapErr("kv.get", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return "", false, wrapErr("kv.get.rows", rows.Err())
	}
	var val string
	if err := rows.Scan(&val); err != nil {
		return "", false, wrapErr("kv.get.scan", err)
	}
	return val, true, nil
}

// Put upserts (namespace, key) with valueJSON and updatedAt.
func (s *KVService) Put(ctx context.Context, namespace, key, valueJSON string, updatedAt int64) error {
	setter := db.NewSetter().
		Set("namespace", db.TextVal(namespace)).
		Set("key", db.TextVal(key)).
		Set("value_json", db.TextVal(valueJSON)).
		Set("updated_at", db.IntVal(updatedAt))
	_, err := db.ExecUpsert(
		ctx, s.db.writer(), tblDomainKV,
		[]string{"namespace", "key"},
		setter,
		db.NewUpsertSpec().UpdateCols("value_json", "updated_at"),
	)
	return wrapErr("kv.put", err)
}

// Delete removes (namespace, key) if present.
func (s *KVService) Delete(ctx context.Context, namespace, key string) error {
	_, err := db.From(tblDomainKV).
		WhereEq("namespace", db.TextVal(namespace)).
		WhereEq("key", db.TextVal(key)).
		Delete(ctx, s.db.writer())
	return wrapErr("kv.delete", err)
}

// ListNamespace returns all key -> valueJSON entries in namespace.
func (s *KVService) ListNamespace(ctx context.Context, namespace string) (map[string]string, error) {
	rows, err := db.From(tblDomainKV).
		WhereEq("namespace", db.TextVal(namespace)).
		OrderAsc("key").
		QueryRows(ctx, s.db.reader(), "key", "value_json")
	if err != nil {
		return nil, wrapErr("kv.list_namespace", err)
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, wrapErr("kv.list_namespace.scan", err)
		}
		out[k] = v
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr("kv.list_namespace.rows", err)
	}
	return out, nil
}
