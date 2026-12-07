//go:build windows

package pty

import (
	"os"
	"os/exec"
	"strings"
)

// GetShell returns a usable Windows shell (pwsh, powershell, COMSPEC, or cmd.exe).
func (c *CommandBuilder) GetShell() string {
	if shell, ok := c.GetEnv("SHELL"); ok && shell != "" {
		if p, err := exec.LookPath(shell); err == nil {
			return p
		}
	}
	for _, candidate := range []string{"pwsh.exe", "powershell.exe"} {
		if p, err := exec.LookPath(candidate); err == nil {
			return p
		}
	}
	if comspec, ok := c.GetEnv("COMSPEC"); ok && comspec != "" {
		return comspec
	}
	return "cmd.exe"
}

func (c *CommandBuilder) commandLine() (string, string) {
	shell := c.GetShell()
	var argv []string
	if len(c.argv) == 0 {
		argv = []string{shell}
	} else {
		argv = c.argv
	}
	parts := make([]string, len(argv))
	for i, arg := range argv {
		parts[i] = quoteWindowsArg(arg)
	}
	return strings.Join(parts, " "), shell
}

func (c *CommandBuilder) resolveCwd() string {
	if c.cwd != "" {
		if st, err := os.Stat(c.cwd); err == nil && st.IsDir() {
			return c.cwd
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return "."
}

func quoteWindowsArg(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t\n\v\"") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	backslashes := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			backslashes++
		case '"':
			for range backslashes*2 + 1 {
				b.WriteByte('\\')
			}
			b.WriteByte('"')
			backslashes = 0
		default:
			for range backslashes {
				b.WriteByte('\\')
			}
			backslashes = 0
			b.WriteByte(s[i])
		}
	}
	for range backslashes * 2 {
		b.WriteByte('\\')
	}
	b.WriteByte('"')
	return b.String()
}
