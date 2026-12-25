// Package nativeabi provides a zero-CGO, zero-panic isolation bulkhead around
// dynamic native library loading and symbol binding via purego.
//
// Concurrency: global probe registration is mutex-protected; Library instances
// are configured during initialization before shared read access.
package nativeabi
