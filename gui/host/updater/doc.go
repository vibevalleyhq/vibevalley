// Package updater implements the desktop self-update engine: checking release.json feeds,
// resumable HTTP downloads, SHA-512 / zip / Info.plist / codesign verification, staging,
// atomic bundle swap with rollback, and login-shell PATH discovery.
package updater
