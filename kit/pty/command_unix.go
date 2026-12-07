//go:build darwin || linux

package pty

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// GetShell returns $SHELL when executable, else the passwd shell, else /bin/sh.
func (c *CommandBuilder) GetShell() string {
	if shell, ok := c.GetEnv("SHELL"); ok && isExecutable(shell) {
		return shell
	}
	if shell := passwdShell(os.Getuid()); shell != "" && isExecutable(shell) {
		return shell
	}
	return "/bin/sh"
}

func (c *CommandBuilder) buildExecCmd(slave *os.File) (*exec.Cmd, error) {
	shell := c.GetShell()
	var cmd *exec.Cmd
	if len(c.argv) == 0 {
		cmd = exec.Command(shell)
		base := filepath.Base(shell)
		cmd.Args = []string{"-" + base}
	} else {
		cmd = exec.Command(c.argv[0], c.argv[1:]...)
	}

	dir := c.cwd
	if dir != "" {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			dir = ""
		}
	}
	if dir == "" {
		if home, ok := os.LookupEnv("HOME"); ok && home != "" {
			dir = home
		} else {
			dir = "/"
		}
	}
	cmd.Dir = dir
	cmd.Env = c.EnvList(shell)
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
		Ctty:    0,
	}
	return cmd, nil
}

func isExecutable(path string) bool {
	if path == "" {
		return false
	}
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return false
	}
	return unix.Access(path, unix.X_OK) == nil
}

func passwdShell(uid int) string {
	f, err := os.Open("/etc/passwd")
	if err != nil {
		return ""
	}
	defer f.Close()
	uidStr := strconv.Itoa(uid)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) >= 7 && fields[2] == uidStr {
			return strings.TrimSpace(fields[6])
		}
	}
	return ""
}
