// Package browser implements VibeValley's pure-Go Chrome DevTools Protocol (CDP)
// browser automation engine, SSRF/loopback policy guard, and AX tree distillation.
//
// Concurrency: Engine synchronizes tab/session state internally; callers own Close().
package browser
