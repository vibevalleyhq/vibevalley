// Package connector implements the isolated external IM bridge service (Weixin iLink + outbox).
// It depends solely on store.ConnectorRepo, pkg/core.Clock, TaskGroup, and host callbacks.
//
// Concurrency: Service synchronizes internal state with mutexes and atomic lifecycle flags.
// Callers own Close() at shutdown.
package connector
