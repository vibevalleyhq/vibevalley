package env

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ResolveLocalMCPToken reads the active local Bearer token from $VIBEVALLEY_TOKEN
// or, when unset, from <homeDir>/server.json while that server process is alive.
func resolveLocalMCPToken(homeDir string) (string, bool) {
	if tok := strings.TrimSpace(os.Getenv("VIBEVALLEY_TOKEN")); tok != "" {
		return tok, true
	}
	if strings.TrimSpace(homeDir) == "" {
		homeDir = Home()
	}
	info, ok := AnnouncedInfo(homeDir)
	if !ok || info == nil || info.Token == nil {
		return "", false
	}
	tok := strings.TrimSpace(info.Token.Expose())
	if tok == "" {
		return "", false
	}
	return tok, true
}

// MCPAuthHeaderCommand returns a Pi-compatible `!command` header expression that
// resolves the local VibeValley Bearer token dynamically from $VIBEVALLEY_TOKEN
// or <homeDir>/server.json without writing plaintext secrets into mcp.json.
func mCPAuthHeaderCommandImpl(homeDir string) string {
	if strings.TrimSpace(homeDir) == "" {
		homeDir = Home()
	}
	serverPath := compactHomePath(filepath.Join(homeDir, serverFile))
	escaped := strings.ReplaceAll(serverPath, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	escaped = strings.ReplaceAll(escaped, `'`, `'\''`)
	return fmt.Sprintf(
		`!python3 -c 'import json,os; p=os.path.expanduser("%s"); t=os.environ.get("VIBEVALLEY_TOKEN") or (json.load(open(p)).get("token","") if os.path.exists(p) else ""); print("Bearer "+t if t else "")'`,
		escaped,
	)
}

func compactHomePath(path string) string {
	clean := filepath.Clean(path)
	if userHome, err := os.UserHomeDir(); err == nil && userHome != "" {
		cleanHome := filepath.Clean(userHome)
		if clean == cleanHome {
			return "~"
		}
		prefix := cleanHome + string(os.PathSeparator)
		if rel, ok := strings.CutPrefix(clean, prefix); ok {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(clean)
}
