// Package platform is Layer 1 of VibeValley's native desktop client (platform <- bridge <- shell <- views).
// It wraps github.com/egoist/mygo for native windows, menus, system tray, global shortcuts,
// clipboard, native dialogs, Dynamic Island flyout, light-applet WebView host, and pure-Go
// HTTP Range + SHA-512 + Ed25519 atomic self-updates. Zero CGo, zero business imports.
package platform
