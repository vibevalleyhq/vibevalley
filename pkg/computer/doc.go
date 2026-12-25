// Package computer implements VibeValley's pure-Go desktop automation engine
// (normalized multi-display coordinates, AX snapshot formatting, kill-switch takeover guard,
// and platform purego native drivers).
//
// Concurrency: Engine and KillSwitch synchronize internal state with mutexes/atomics.
package computer
