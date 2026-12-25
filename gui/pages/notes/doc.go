// Package notes implements the desktop Notes workbench page (PageTree, block doc editor,
// CRDT collaborative suggestions, Base 4-views, embedded Whiteboard, Chart/Motion previews,
// Notes Library gallery, Media-Note records, backlinks, and file/history drawers).
// All UI state lives on the MyGo main thread using Solid-2 Stores and Signals with zero mutexes.
package notes
