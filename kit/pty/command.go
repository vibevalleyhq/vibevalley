package pty

import (
	"os"
	"slices"
	"strings"
)

type envChange struct {
	set   bool
	value string
}

// CommandBuilder specifies the program, arguments, working directory, and
// layered environment variables for a PTY child process.
type CommandBuilder struct {
	// Empty argv runs the user's default login shell.
	argv []string
	cwd  string
	env  map[string]envChange
}

// NewCommand creates a CommandBuilder targeting a specific program.
func NewCommand(program string) *CommandBuilder {
	return &CommandBuilder{
		argv: []string{program},
		env:  make(map[string]envChange),
	}
}

// NewDefaultProg creates a CommandBuilder targeting the user's login shell.
func NewDefaultProg() *CommandBuilder {
	return &CommandBuilder{
		env: make(map[string]envChange),
	}
}

// Args appends command arguments. Must not be called on a login-shell builder.
func (c *CommandBuilder) Args(args ...string) *CommandBuilder {
	if len(c.argv) == 0 {
		panic("kit/pty: the login shell takes no arguments")
	}
	c.argv = append(c.argv, args...)
	return c
}

// Cwd sets the working directory for the child process.
func (c *CommandBuilder) Cwd(dir string) *CommandBuilder {
	c.cwd = dir
	return c
}

// Env sets an environment variable override.
func (c *CommandBuilder) Env(key, value string) *CommandBuilder {
	if c.env == nil {
		c.env = make(map[string]envChange)
	}
	c.env[key] = envChange{set: true, value: value}
	return c
}

// SetEnv implements hooks.EnvTarget.
func (c *CommandBuilder) SetEnv(key, value string) {
	c.Env(key, value)
}

// EnvRemove removes an inherited environment variable.
func (c *CommandBuilder) EnvRemove(key string) *CommandBuilder {
	if c.env == nil {
		c.env = make(map[string]envChange)
	}
	c.env[key] = envChange{set: false}
	return c
}

// UnsetEnv implements hooks.EnvTarget.
func (c *CommandBuilder) UnsetEnv(key string) {
	c.EnvRemove(key)
}

// GetEnv returns the effective environment value the child process will observe.
func (c *CommandBuilder) GetEnv(key string) (string, bool) {
	if change, ok := c.env[key]; ok {
		if !change.set {
			return "", false
		}
		return change.value, true
	}
	return os.LookupEnv(key)
}

// EnvList produces the final sorted KEY=VALUE environment slice for exec.
func (c *CommandBuilder) EnvList(shell string) []string {
	merged := make(map[string]string)
	for _, entry := range os.Environ() {
		if k, v, ok := strings.Cut(entry, "="); ok {
			merged[k] = v
		}
	}
	if shell != "" {
		merged["SHELL"] = shell
	}
	for k, change := range c.env {
		if change.set {
			merged[k] = change.value
		} else {
			delete(merged, k)
		}
	}
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+merged[k])
	}
	return out
}

func buildCommand(opts SpawnOptions, resolved ResolvedTerminalHooks) (*CommandBuilder, *HookRuntime, error) {
	var cmd *CommandBuilder
	switch {
	case opts.Program != "":
		cmd = NewCommand(opts.Program)
		cmd.Args(opts.Args...)
	case len(opts.Args) == 0:
		cmd = NewDefaultProg()
	default:
		shell := NewDefaultProg().GetShell()
		cmd = NewCommand(shell)
		cmd.Args(opts.Args...)
	}
	if opts.Cwd != "" {
		cmd.Cwd(opts.Cwd)
	}
	cmd.Env("TERM", "xterm-256color")
	cmd.Env("COLORTERM", "truecolor")
	cmd.Env("TERM_PROGRAM", "VibeValley")
	historyActive := applyPtyHistoryEnv(cmd, opts.Env)
	rt, err := ApplyPtyHooks(cmd, opts.Env, resolved, historyActive)
	if err != nil {
		return nil, nil, spawnErr(err)
	}
	return cmd, rt, nil
}
