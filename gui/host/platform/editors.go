package platform

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// EditorKind identifies an external editor, IDE, terminal, or file manager.
type editorKind string

const (
	editorKindIDE      editorKind = "ide"
	editorKindTerminal editorKind = "terminal"
	editorKindFiles    editorKind = "files"
)

// ExternalEditor describes one detected local external application capable of
// opening project directories or files at a specific line number.
type externalEditor struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Kind       editorKind `json:"kind"`
	Command    string     `json:"command,omitempty"`
	AppPath    string     `json:"appPath,omitempty"`
	BundleID   string     `json:"bundleId,omitempty"`
	Installed  bool       `json:"installed"`
	SupportsLn bool       `json:"supportsLine"`
}

type editorCandidate struct {
	id         string
	name       string
	kind       editorKind
	cliNames   []string
	macApp     string
	bundleID   string
	supportsLn bool
}

var knownEditors = []editorCandidate{
	{id: "cursor", name: "Cursor", kind: editorKindIDE, cliNames: []string{"cursor"}, macApp: "Cursor.app", bundleID: "com.todesktop.230313mzl4w4u92", supportsLn: true},
	{id: "vscode", name: "Visual Studio Code", kind: editorKindIDE, cliNames: []string{"code"}, macApp: "Visual Studio Code.app", bundleID: "com.microsoft.VSCode", supportsLn: true},
	{id: "zed", name: "Zed", kind: editorKindIDE, cliNames: []string{"zed"}, macApp: "Zed.app", bundleID: "dev.zed.Zed", supportsLn: true},
	{id: "antigravity", name: "Antigravity", kind: editorKindIDE, cliNames: []string{"agy", "antigravity"}, macApp: "Antigravity.app", bundleID: "com.google.antigravity", supportsLn: true},
	{id: "windsurf", name: "Windsurf", kind: editorKindIDE, cliNames: []string{"windsurf"}, macApp: "Windsurf.app", bundleID: "com.exafunction.windsurf", supportsLn: true},
	{id: "goland", name: "GoLand", kind: editorKindIDE, cliNames: []string{"goland"}, macApp: "GoLand.app", bundleID: "com.jetbrains.goland", supportsLn: true},
	{id: "intellij", name: "IntelliJ IDEA", kind: editorKindIDE, cliNames: []string{"idea"}, macApp: "IntelliJ IDEA.app", bundleID: "com.jetbrains.intellij", supportsLn: true},
	{id: "sublime", name: "Sublime Text", kind: editorKindIDE, cliNames: []string{"subl"}, macApp: "Sublime Text.app", bundleID: "com.sublimetext.4", supportsLn: true},
	{id: "ghostty", name: "Ghostty", kind: editorKindTerminal, cliNames: []string{"ghostty"}, macApp: "Ghostty.app", bundleID: "com.mitchellh.ghostty"},
	{id: "iterm", name: "iTerm2", kind: editorKindTerminal, cliNames: nil, macApp: "iTerm.app", bundleID: "com.googlecode.iterm2"},
	{id: "warp", name: "Warp", kind: editorKindTerminal, cliNames: nil, macApp: "Warp.app", bundleID: "dev.warp.Warp-Stable"},
	{id: "terminal", name: "Terminal", kind: editorKindTerminal, cliNames: nil, macApp: "Utilities/Terminal.app", bundleID: "com.apple.Terminal"},
	{id: "finder", name: "Finder", kind: editorKindFiles, cliNames: nil, macApp: "", bundleID: "com.apple.finder"},
}

// DetectEditors discovers installed external editors, terminals, and file managers
// on the current OS without executing any child processes.
func detectEditors() []externalEditor {
	home, _ := os.UserHomeDir()
	out := make([]externalEditor, 0, len(knownEditors))
	for _, cand := range knownEditors {
		ed := externalEditor{
			ID:         cand.id,
			Name:       cand.name,
			Kind:       cand.kind,
			BundleID:   cand.bundleID,
			SupportsLn: cand.supportsLn,
		}
		for _, cli := range cand.cliNames {
			if p, err := exec.LookPath(cli); err == nil && p != "" {
				ed.Command = p
				ed.Installed = true
				break
			}
		}
		if runtime.GOOS == "darwin" {
			if cand.id == "finder" {
				ed.Installed = true
			} else if cand.macApp != "" {
				if appPath := findMacAppBundle(cand.macApp, home); appPath != "" {
					ed.AppPath = appPath
					ed.Installed = true
				}
			}
		} else if cand.id == "finder" {
			ed.Name = "File Manager"
			ed.Installed = true
		}
		if ed.Installed {
			out = append(out, ed)
		}
	}
	return out
}

func findMacAppBundle(appName, userHome string) string {
	roots := []string{"/Applications", "/System/Applications"}
	if userHome != "" {
		roots = append(roots, filepath.Join(userHome, "Applications"))
	}
	for _, root := range roots {
		candidate := filepath.Join(root, appName)
		if st, err := os.Stat(candidate); err == nil && st.IsDir() {
			return candidate
		}
	}
	return ""
}

// BuildEditorCommand computes the OS command and arguments to open targetPath
// (optionally at 1-based line) in editorID.
func buildEditorCommand(editorID, targetPath string, line int) (string, []string, error) {
	target := strings.TrimSpace(targetPath)
	if target == "" {
		return "", nil, errors.New("editor: target path is required")
	}
	id := strings.ToLower(strings.TrimSpace(editorID))
	if id == "" {
		id = "finder"
	}

	if id == "finder" || id == "files" {
		return buildRevealCommand(target)
	}

	for _, ed := range detectEditors() {
		if ed.ID != id {
			continue
		}
		if ed.Command != "" {
			args := buildCLIOpenArgs(ed.ID, target, line)
			return ed.Command, args, nil
		}
		if runtime.GOOS == "darwin" && ed.AppPath != "" {
			return "open", []string{"-a", ed.AppPath, target}, nil
		}
	}

	// Fallback to system opener when requested editor isn't explicitly detected.
	if runtime.GOOS == "darwin" {
		return "open", []string{target}, nil
	}
	if runtime.GOOS == "windows" {
		return "cmd", []string{"/c", "start", "", target}, nil
	}
	return "xdg-open", []string{target}, nil
}

func buildCLIOpenArgs(editorID, target string, line int) []string {
	switch editorID {
	case "vscode", "cursor", "windsurf", "antigravity":
		if line > 0 {
			return []string{"-g", fmt.Sprintf("%s:%d", target, line)}
		}
		return []string{target}
	case "zed", "sublime":
		if line > 0 {
			return []string{fmt.Sprintf("%s:%d", target, line)}
		}
		return []string{target}
	case "goland", "intellij":
		if line > 0 {
			return []string{"--line", fmt.Sprintf("%d", line), target}
		}
		return []string{target}
	default:
		return []string{target}
	}
}

func buildRevealCommand(target string) (string, []string, error) {
	switch runtime.GOOS {
	case "darwin":
		if st, err := os.Stat(target); err == nil && !st.IsDir() {
			return "open", []string{"-R", target}, nil
		}
		return "open", []string{target}, nil
	case "windows":
		return "explorer", []string{"/select," + filepath.Clean(target)}, nil
	default:
		dir := target
		if st, err := os.Stat(target); err == nil && !st.IsDir() {
			dir = filepath.Dir(target)
		}
		return "xdg-open", []string{dir}, nil
	}
}

// OpenInEditor launches the requested external editor for targetPath at optional line.
func openInEditorImpl(editorID, targetPath string, line int) error {
	prog, args, err := buildEditorCommand(editorID, targetPath, line)
	if err != nil {
		return err
	}
	return exec.Command(prog, args...).Start()
}

// RevealInFileManager opens Finder / Explorer / file manager highlighting targetPath.
func revealInFileManagerImpl(targetPath string) error {
	prog, args, err := buildRevealCommand(targetPath)
	if err != nil {
		return err
	}
	return exec.Command(prog, args...).Start()
}

// OpenExternalURL opens an http/https/mailto URL in the OS default browser.
func openExternalURLImpl(rawURL string) error {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return errors.New("open url: empty url")
	}
	lower := strings.ToLower(u)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "mailto:") {
		return fmt.Errorf("open url: unsupported scheme in %q", rawURL)
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", u).Start()
	case "windows":
		return exec.Command("cmd", "/c", "start", "", u).Start()
	default:
		return exec.Command("xdg-open", u).Start()
	}
}
