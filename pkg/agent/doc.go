// Package agent implements the Vivian durable agent runtime, multi-phase execution engine,
// code-mode VM sandbox, subagent/grader extensions, and MCP hub integration.
//
// Concurrency: VibeValleyRuntime and SharedExecution are safe for concurrent session runs;
// callers own Close lifecycle at process shutdown.
package agent
