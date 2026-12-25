// Package crdt implements VibeValley's pure-Go collaborative CRDT document engine
// (text, rich block trees, frontiers, version vectors, snapshots, and undo history).
//
// Concurrency: Doc methods synchronize internal state via an internal mutex and are safe
// for concurrent callers. Pure value types (Frontiers, VersionVector, Snapshots) are immutable.
package crdt
