// Package inbox implements the desktop Inbox triage page (filters, keyboard navigation,
// inline reply, voice call status bar, and local archive with undo).
// All UI state lives on the MyGo main thread using Solid-2 Stores, Signals, and Memos
// with zero mutexes.
package inbox
