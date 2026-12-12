package server

import (
	"context"
	"sort"

	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/agent/extensions/vivianplugin"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

const pluginKVNamespacePrefix = "vivian.plugin."

type sqlPluginKVStore struct {
	kv    *store.KVService
	clock kitcore.Clock
}

func newSQLPluginKVStore(kv *store.KVService, clock kitcore.Clock) vivianplugin.KVStore {
	if kv == nil {
		return vivianplugin.NewMemoryKVStore()
	}
	if clock == nil {
		clock = kitcore.SystemClock{}
	}
	return &sqlPluginKVStore{kv: kv, clock: clock}
}

func (s *sqlPluginKVStore) namespace(plugin string) string {
	return pluginKVNamespacePrefix + plugin
}

func (s *sqlPluginKVStore) Get(plugin, key string) (string, bool) {
	val, ok, err := s.kv.Get(context.Background(), s.namespace(plugin), key)
	if err != nil || !ok {
		return "", false
	}
	return val, true
}

func (s *sqlPluginKVStore) Set(plugin, key, value string) error {
	return s.kv.Put(context.Background(), s.namespace(plugin), key, value, s.clock.Now().UnixMilli())
}

func (s *sqlPluginKVStore) Delete(plugin, key string) error {
	return s.kv.Delete(context.Background(), s.namespace(plugin), key)
}

func (s *sqlPluginKVStore) Keys(plugin string) []string {
	entries, err := s.kv.ListNamespace(context.Background(), s.namespace(plugin))
	if err != nil || len(entries) == 0 {
		return []string{}
	}
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
