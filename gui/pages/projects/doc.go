// Package projects implements the desktop Projects & Agent ChatUI route
// (workspace sidebar, virtualized message feed, prompt dock, swarm/crew panels,
// and right-hand Files/Changes/Branches/Commits/Terminal/Trajectory hub).
// All UI state lives on the MyGo main thread using Solid-2 Signals; background
// poller synchronization is encapsulated behind an unexported async bridge.
package projects
