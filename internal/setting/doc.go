// Package setting implements the isolated settings.json and provider configuration service.
// It depends solely on filesystem persistence under Home and pkg/core.Clock — zero SQL tables.
//
// Concurrency: Service synchronizes reads/writes with an internal RWMutex and is goroutine-safe.
package setting
