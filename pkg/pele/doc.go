// Package pele implements VibeValley's pure-Go Mermaid diagram parser, layout engine,
// SVG exporter, and direct MyGo GPU painter covering 30+ diagram families.
//
// Concurrency: Detect and Render are stateless and safe for concurrent callers.
// Returned RenderResult instances are immutable snapshots safe for shared painting.
package pele
