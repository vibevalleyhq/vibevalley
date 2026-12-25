// Package note implements VibeValley's headless Note domain primitives: rich-text Doc blocks,
// structured Base tables/formulas/queries, Canvas flowcharts, Markdown/HTML export, and link unfurling.
//
// Concurrency: pure parsing, validation, and export functions are stateless and goroutine-safe;
// server-side persistence and collaboration live in internal/note/engine.
package note
