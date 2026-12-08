// Package shiki provides pure-Go multi-language syntax highlighting backed by
// github.com/alecthomas/chroma/v2, matching VibeValley's warm light/dark theme tokens
// and supporting incremental line-cached highlighting for streaming code blocks.
//
// Zero CGO, zero internal/* dependencies, and graceful plain-text fallback with zero
// panics on unknown languages.
package shiki
