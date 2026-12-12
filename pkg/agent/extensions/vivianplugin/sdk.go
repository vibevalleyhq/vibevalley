package vivianplugin

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed sdk/vivian.d.ts
var embeddedVivianDTS string

// SDKTypeDefinitions returns the embedded TypeScript declaration file (`vivian.d.ts`)
// describing the full Vivian plugin host API.
func SDKTypeDefinitions() string {
	return embeddedVivianDTS
}

// ScaffoldPlugin creates a ready-to-edit TypeScript plugin directory under rootDir/<name>
// containing plugin.json, vivian.d.ts, and a typed index.ts entrypoint.
func ScaffoldPlugin(rootDir, rawName string) (string, error) {
	root := strings.TrimSpace(rootDir)
	if root == "" {
		return "", errors.New("vivianplugin: target plugin root directory is empty")
	}
	name := sanitizePluginSlug(rawName)
	if name == "" {
		return "", fmt.Errorf("vivianplugin: invalid plugin name %q (use lowercase letters, digits, and hyphens)", rawName)
	}
	targetDir := filepath.Join(root, name)
	if _, err := os.Stat(targetDir); err == nil {
		return "", fmt.Errorf("vivianplugin: plugin directory %s already exists", targetDir)
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", fmt.Errorf("vivianplugin: mkdir %s: %w", targetDir, err)
	}

	manifest := Manifest{
		Name:         name,
		Version:      "0.1.0",
		Description:  "Custom Vivian plugin " + name,
		Recall:       "Invoke when working with " + name + " workflows.",
		Entry:        "index.ts",
		Capabilities: []Capability{CapTools, CapCommands, CapKV},
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", err
	}
	manifestBytes = append(manifestBytes, '\n')

	indexTS := fmt.Sprintf(`import type { VivianAPI } from "./vivian.d.ts";

export default function (vivian: VivianAPI) {
  vivian.registerTool<{ message: string }>({
    name: "%s_ping",
    description: "Starter tool for %s",
    readOnly: true,
    parameters: {
      type: "object",
      required: ["message"],
      properties: {
        message: { type: "string", description: "Message to echo" },
      },
    },
    execute(args) {
      return { text: "[%s] " + args.message };
    },
  });
}
`, strings.ReplaceAll(name, "-", "_"), name, name)

	if err := os.WriteFile(filepath.Join(targetDir, "plugin.json"), manifestBytes, 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(targetDir, "vivian.d.ts"), []byte(embeddedVivianDTS), 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(targetDir, "index.ts"), []byte(indexTS), 0o644); err != nil {
		return "", err
	}
	return targetDir, nil
}

func sanitizePluginSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || len(s) > 64 {
		return ""
	}
	for i := range len(s) {
		c := s[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if !isLower && !isDigit && c != '-' && c != '_' {
			return ""
		}
		if i == 0 && !isLower {
			return ""
		}
	}
	return s
}
