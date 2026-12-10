package oar

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/kit/oar/mcp"
)

type mountedRepoEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type namedRepo struct {
	name string
	path string
}

func canonicalDir(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		if abs, err := filepath.Abs(resolved); err == nil {
			return abs
		}
		return resolved
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

func registeredReposIn(reposDir string) []namedRepo {
	var out []namedRepo
	entries, err := os.ReadDir(reposDir)
	if err == nil {
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			full := filepath.Join(reposDir, name)
			info, sErr := os.Stat(full)
			if sErr == nil && info.IsDir() {
				out = append(out, namedRepo{name: name, path: canonicalDir(full)})
			}
		}
	}
	if raw, err := os.ReadFile(filepath.Join(reposDir, ".mounts.json")); err == nil {
		var mounts []mountedRepoEntry
		if json.Unmarshal(raw, &mounts) == nil {
			for _, m := range mounts {
				canon := canonicalDir(m.Path)
				info, sErr := os.Stat(canon)
				if sErr != nil || !info.IsDir() {
					continue
				}
				dup := false
				for _, existing := range out {
					if existing.name == m.Name || existing.path == canon {
						dup = true
						break
					}
				}
				if !dup {
					out = append(out, namedRepo{name: m.Name, path: canon})
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b namedRepo) int { return strings.Compare(a.name, b.name) })
	return out
}

// ResolveProjectRepoRoot resolves an optional repo name or path against reposDir.
func ResolveProjectRepoRoot(reposDir *string, requested *string) (*string, error) {
	if requested != nil {
		target := strings.TrimSpace(*requested)
		if target != "" {
			if reposDir != nil {
				for _, r := range registeredReposIn(*reposDir) {
					if r.name == target {
						p := r.path
						return &p, nil
					}
				}
			}
			if info, err := os.Stat(target); err == nil && info.IsDir() {
				p := canonicalDir(target)
				return &p, nil
			}
			return nil, &McpInstallError{
				Kind:    McpErrIo,
				Path:    target,
				Message: "repository path does not exist: " + target,
			}
		}
	}
	if reposDir != nil {
		repos := registeredReposIn(*reposDir)
		if len(repos) > 0 {
			p := repos[0].path
			return &p, nil
		}
	}
	return nil, nil
}

func optHomeDir() *string {
	if h, ok := currentHomeDir(); ok {
		return &h
	}
	return nil
}

func ListProjectMcpHosts(repoRoot *string, desired *mcp.McpServerConfig) []McpHostReport {
	return ListProjectMcpHostsIn(optHomeDir(), repoRoot, desired, true)
}

func ProjectMcpStatus(repoRoot *string, host McpHostId, desired *mcp.McpServerConfig) McpHostReport {
	hc := HostMcpConfigFromServerConfig(desired)
	return projectMcpStore(optHomeDir(), repoRoot, true).probeReport(host, &hc)
}

func ListProjectMcpHostsIn(homeDir *string, repoRoot *string, desired *mcp.McpServerConfig, probeSystem bool) []McpHostReport {
	return projectMcpStore(homeDir, repoRoot, probeSystem).listReports(desired)
}

func InstallProjectMcpHost(repoRoot string, host McpHostId, cfg *mcp.McpServerConfig, gitExclude bool) (McpHostReport, error) {
	return InstallProjectMcpHostIn(optHomeDir(), repoRoot, host, cfg, gitExclude, true)
}

func InstallProjectMcpHostIn(homeDir *string, repoRoot string, host McpHostId, cfg *mcp.McpServerConfig, gitExclude, probeSystem bool) (McpHostReport, error) {
	r := repoRoot
	return projectMcpStore(homeDir, &r, probeSystem).install(host, cfg, gitExclude)
}

func UninstallProjectMcpHost(repoRoot string, host McpHostId, serverName string) (McpHostReport, error) {
	return UninstallProjectMcpHostIn(optHomeDir(), repoRoot, host, serverName, true)
}

func UninstallProjectMcpHostIn(homeDir *string, repoRoot string, host McpHostId, serverName string, probeSystem bool) (McpHostReport, error) {
	r := repoRoot
	return projectMcpStore(homeDir, &r, probeSystem).uninstall(host, serverName)
}

func DetectLegacyGlobalMcpHosts(serverName string) []McpHostId {
	h, ok := currentHomeDir()
	if !ok {
		return nil
	}
	return DetectLegacyGlobalMcpHostsIn(h, serverName)
}

func DetectLegacyGlobalMcpHostsIn(homeDir string, serverName string) []McpHostId {
	name, err := validateMcpServerName(serverName)
	if err != nil {
		return nil
	}
	var out []McpHostId
	for _, host := range AllMcpHostIds {
		if _, found, err := hostDocGet(host, host.ConfigPath(homeDir), name); err == nil && found {
			out = append(out, host)
		}
	}
	return out
}

func CleanupLegacyGlobalMcpHost(host McpHostId, serverName string) error {
	return RemoveHostMcpServer(host, serverName)
}

func CleanupLegacyGlobalMcpHostIn(homeDir string, host McpHostId, serverName string) error {
	return RemoveHostMcpServerIn(homeDir, host, serverName)
}

func resolveGitDir(repoRoot string) (string, bool) {
	dotGit := filepath.Join(repoRoot, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		return "", false
	}
	if info.IsDir() {
		return dotGit, true
	}
	data, err := os.ReadFile(dotGit)
	if err != nil {
		return "", false
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(trimmed, "gitdir:"); ok {
			target := strings.TrimSpace(after)
			if !filepath.IsAbs(target) {
				target = filepath.Join(repoRoot, target)
			}
			if st, sErr := os.Stat(target); sErr == nil && st.IsDir() {
				return target, true
			}
		}
	}
	return "", false
}

// EnsureGitExclude idempotently appends relPath to <repo>/.git/info/exclude.
func EnsureGitExclude(repoRoot, relPath string) (bool, error) {
	gitDir, ok := resolveGitDir(repoRoot)
	if !ok {
		return false, nil
	}
	normalized := strings.TrimPrefix(strings.TrimSpace(relPath), "./")
	if normalized == "" {
		return false, nil
	}
	excludePath := filepath.Join(gitDir, "info", "exclude")
	existing, _, err := readOptionalFile(excludePath)
	if err != nil {
		return false, err
	}
	for line := range strings.SplitSeq(existing, "\n") {
		trimmed := strings.TrimPrefix(strings.TrimSpace(line), "./")
		if trimmed == normalized || strings.TrimPrefix(trimmed, "/") == normalized {
			return false, nil
		}
	}
	updated := existing
	if updated != "" && !strings.HasSuffix(updated, "\n") {
		updated += "\n"
	}
	updated += normalized + "\n"
	if err := writePrivateAtomic(excludePath, []byte(updated)); err != nil {
		return false, err
	}
	return true, nil
}
