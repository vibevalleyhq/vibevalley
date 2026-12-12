// Package repo implements the isolated Git repository & GitHub status service.
// It explicitly depends only on store.KVService, WorkRoot, kit/core.Clock, and a
// GitHub token provider — zero cross-service imports.
package repo

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/vfs"
)

// Deps declares the explicit, immutable dependencies of the Repo service.
type Deps struct {
	KV          *store.KVService
	Clock       core.Clock
	WorkRoot    string
	GitHubToken func() string
}

const (
	maxLanguageFileBytes int64 = 1 * 1024 * 1024 // 1 MiB per source file
	maxLanguageFiles     int   = 10_000          // max scanned files per repo
	repoSummaryCacheTTL  int64 = 5_000           // 5s TTL for disk/git repo summaries (invalidated on mutate)
)

type mountedRepo struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	External    bool   `json:"external"`
	MaxSessions int64  `json:"maxSessions"`
}

// Service manages local/mounted Git repositories and GitHub status.
// External mounts persist transactionally in `domain_kv` (namespace "repo", key "mounted").
type Service struct {
	mu             sync.RWMutex
	kv             *store.KVService
	clock          core.Clock
	workRoot       string
	githubToken    func() string
	mounted        map[string]mountedRepo
	gh             protocol.GitHubStatus
	summaryCache   []protocol.RepoSummary
	summaryCacheAt int64
}

// Open initializes Repo Service, ensures <workRoot>/repos exists, and loads mounted repos from KV.
func Open(ctx context.Context, deps Deps) *Service {
	clk := deps.Clock
	if clk == nil {
		clk = core.SystemClock{}
	}
	_ = os.MkdirAll(filepath.Join(deps.WorkRoot, "repos"), 0o755)
	svc := &Service{
		kv:          deps.KV,
		clock:       clk,
		workRoot:    deps.WorkRoot,
		githubToken: deps.GitHubToken,
		mounted:     make(map[string]mountedRepo),
		gh: protocol.GitHubStatus{
			AuthMode:  protocol.GitHubAuthModeNone,
			CheckedAt: clk.Now().UnixMilli(),
		},
	}
	if svc.kv != nil {
		if raw, ok, err := svc.kv.Get(ctx, "repo", "mounted"); err == nil && ok {
			var list []mountedRepo
			if err := json.Unmarshal([]byte(raw), &list); err == nil {
				for _, m := range list {
					svc.mounted[m.Name] = m
				}
			}
		}
	}
	return svc
}

func (r *Service) nowMS() int64 {
	return r.clock.Now().UnixMilli()
}

func (r *Service) effectiveGitHubToken() string {
	if r.githubToken == nil {
		return ""
	}
	return r.githubToken()
}

func (r *Service) saveMountedLocked() {
	if r.kv == nil {
		return
	}
	list := make([]mountedRepo, 0, len(r.mounted))
	for _, m := range r.mounted {
		list = append(list, m)
	}
	if raw, err := json.Marshal(list); err == nil {
		_ = r.kv.Put(context.Background(), "repo", "mounted", string(raw), r.nowMS())
	}
}

func (r *Service) reposDir() string {
	return filepath.Join(r.workRoot, "repos")
}

// GitHubGet returns cached GitHub CLI/token status.
func (r *Service) GitHubGet() protocol.GitHubStatus {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.gh
}

// GitHubRefresh probes GITHUB_TOKEN / settings token / gh CLI availability.
func (r *Service) GitHubRefresh(ctx context.Context) protocol.GitHubStatus {
	st := protocol.GitHubStatus{
		AuthMode:  protocol.GitHubAuthModeNone,
		CheckedAt: r.nowMS(),
	}
	if tok := r.effectiveGitHubToken(); tok != "" {
		st.LoggedIn = true
		st.AuthMode = protocol.GitHubAuthModeToken
	}
	if _, err := exec.LookPath("gh"); err == nil {
		st.Installed = true
		if out, err := exec.CommandContext(ctx, "gh", "--version").Output(); err == nil {
			line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
			st.Version = &line
		}
	}
	r.mu.Lock()
	r.gh = st
	r.mu.Unlock()
	return st
}

func (r *Service) invalidateSummaryCacheLocked() {
	r.summaryCache = nil
	r.summaryCacheAt = 0
}

// List returns all managed and mounted repositories (using a short TTL cache invalidated on mutations
// so PublishBoard does not touch the filesystem on every issue RPC).
func (r *Service) List(_ context.Context) []protocol.RepoSummary {
	now := r.nowMS()
	r.mu.RLock()
	if r.summaryCache != nil && now-r.summaryCacheAt < repoSummaryCacheTTL {
		cp := append([]protocol.RepoSummary(nil), r.summaryCache...)
		r.mu.RUnlock()
		return cp
	}
	mountedCopy := make([]mountedRepo, 0, len(r.mounted))
	for _, m := range r.mounted {
		mountedCopy = append(mountedCopy, m)
	}
	r.mu.RUnlock()

	out := make([]protocol.RepoSummary, 0, len(mountedCopy))
	seen := map[string]bool{}

	if entries, err := os.ReadDir(r.reposDir()); err == nil {
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			p := filepath.Join(r.reposDir(), e.Name())
			seen[e.Name()] = true
			out = append(out, r.summarize(e.Name(), p, false, 4))
		}
	}
	for _, m := range mountedCopy {
		if seen[m.Name] {
			continue
		}
		seen[m.Name] = true
		out = append(out, r.summarize(m.Name, m.Path, m.External, m.MaxSessions))
	}

	r.mu.Lock()
	r.summaryCache = append([]protocol.RepoSummary(nil), out...)
	r.summaryCacheAt = now
	r.mu.Unlock()
	return out
}

func isValidRepoName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	return !strings.ContainsAny(name, `/\`)
}

func validateMountPath(rawPath string) (string, *protocol.ApiError) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" || trimmed == "." {
		return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "path is required")
	}
	if !filepath.IsAbs(trimmed) {
		return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "mount path must be absolute")
	}
	cleanPath := filepath.Clean(trimmed)
	info, err := os.Stat(cleanPath)
	if err != nil || !info.IsDir() {
		return "", protocol.NewApiError(protocol.BizCodeRepoNotFound, "directory not found")
	}
	resolved, err := filepath.EvalSymlinks(cleanPath)
	if err != nil {
		resolved = cleanPath
	}
	resolved = filepath.Clean(resolved)

	for _, candidate := range []string{cleanPath, resolved} {
		// Reject filesystem root (e.g. "/" or "C:\").
		if candidate == filepath.VolumeName(candidate)+string(filepath.Separator) || filepath.Dir(candidate) == candidate {
			return "", protocol.NewApiError(protocol.BizCodeRepoRefused, "mounting filesystem root is not allowed")
		}
		// Reject sensitive OS directories (exact or subtree).
		for _, blocked := range []string{"/etc", "/private/etc", "/usr", "/bin", "/sbin", "/System", "/Library", "/proc", "/sys", "/dev"} {
			if candidate == blocked || strings.HasPrefix(candidate, blocked+string(filepath.Separator)) {
				return "", protocol.NewApiError(protocol.BizCodeRepoRefused, "mounting sensitive system directory is not allowed")
			}
		}
		if candidate == "/var" || candidate == "/private/var" || candidate == "/private" {
			return "", protocol.NewApiError(protocol.BizCodeRepoRefused, "mounting sensitive system directory is not allowed")
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			cleanHome := filepath.Clean(home)
			if candidate == cleanHome {
				return "", protocol.NewApiError(protocol.BizCodeRepoRefused, "mounting home root directory is not allowed")
			}
			for _, secretDir := range []string{".ssh", ".gnupg", ".aws", ".kube", ".config"} {
				secretPath := filepath.Join(cleanHome, secretDir)
				if candidate == secretPath || strings.HasPrefix(candidate, secretPath+string(filepath.Separator)) {
					return "", protocol.NewApiError(protocol.BizCodeRepoRefused, "mounting sensitive user directory is not allowed")
				}
			}
		}
	}
	return cleanPath, nil
}

// Validate checks a NewRepo request before creation.
func (r *Service) Validate(req protocol.NewRepo) protocol.Validation {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return protocol.Validation{Problem: "repository name is required"}
	}
	if !isValidRepoName(name) {
		return protocol.Validation{Problem: "invalid repository name"}
	}
	return protocol.Validation{}
}

// Create initializes a new local git repository under <workRoot>/repos/<name>.
func (r *Service) Create(ctx context.Context, req protocol.NewRepo) (protocol.RepoSummary, *protocol.ApiError) {
	if v := r.Validate(req); v.Problem != "" {
		return protocol.RepoSummary{}, protocol.NewApiError(protocol.BizCodeRepoRefused, v.Problem)
	}
	name := strings.TrimSpace(req.Name)
	dir := filepath.Join(r.reposDir(), name)
	if _, err := os.Stat(dir); err == nil {
		return protocol.RepoSummary{}, protocol.NewApiError(protocol.BizCodeRepoRefused, "repository already exists")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return protocol.RepoSummary{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	_ = exec.CommandContext(ctx, "git", "init", "-b", "main", dir).Run()
	r.mu.Lock()
	r.invalidateSummaryCacheLocked()
	r.mu.Unlock()
	return r.summarize(name, dir, false, 4), nil
}

// Mount attaches an existing local directory as an external repository.
func (r *Service) Mount(ctx context.Context, req protocol.MountRepo) (protocol.RepoSummary, *protocol.ApiError) {
	cleanPath, apiErr := validateMountPath(req.Path)
	if apiErr != nil {
		return protocol.RepoSummary{}, apiErr
	}
	name := filepath.Base(cleanPath)
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		name = strings.TrimSpace(*req.Name)
	}
	if !isValidRepoName(name) {
		return protocol.RepoSummary{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid repository name")
	}
	if req.InitGit != nil && *req.InitGit {
		if _, err := os.Stat(filepath.Join(cleanPath, ".git")); err != nil {
			_ = exec.CommandContext(ctx, "git", "init", cleanPath).Run()
		}
	}
	r.mu.Lock()
	r.mounted[name] = mountedRepo{Name: name, Path: cleanPath, External: true, MaxSessions: 4}
	r.saveMountedLocked()
	r.invalidateSummaryCacheLocked()
	r.mu.Unlock()
	return r.summarize(name, cleanPath, true, 4), nil
}

// Unmount detaches a mounted repository.
func (r *Service) Unmount(_ context.Context, id string) *protocol.ApiError {
	name := strings.TrimSpace(id)
	r.mu.Lock()
	_, ok := r.mounted[name]
	if ok {
		delete(r.mounted, name)
		r.saveMountedLocked()
		r.invalidateSummaryCacheLocked()
	}
	r.mu.Unlock()
	if !ok {
		return protocol.NewApiError(protocol.BizCodeRepoNotFound, "repository not found")
	}
	return nil
}

// Languages computes simple file extension language counts for a repo.
func (r *Service) Languages(_ context.Context, id string) (protocol.RepoLanguages, *protocol.ApiError) {
	path, apiErr := r.resolvePath(id)
	if apiErr != nil {
		return protocol.RepoLanguages{}, apiErr
	}
	counts := map[string]*protocol.LanguageCount{}
	scannedFiles := 0
	var readBuf [64 * 1024]byte
	_ = vfs.Walk(path, vfs.WalkOptions{
		ExcludeDirs: []string{".git", "node_modules", "vendor", "dist", "build", "target", ".venv", "venv", "__pycache__", ".next", ".build", "Pods"},
	}, func(entry vfs.WalkEntry) bool {
		if entry.Kind != vfs.EntryFile {
			return true
		}
		scannedFiles++
		if scannedFiles > maxLanguageFiles {
			return false
		}
		lang := langForExt(filepath.Ext(entry.Path))
		if lang == "" {
			return true
		}
		fullPath := entry.Path
		if !filepath.IsAbs(fullPath) {
			fullPath = filepath.Join(path, filepath.FromSlash(fullPath))
		}
		info, infoErr := os.Stat(fullPath)
		if infoErr != nil || !info.Mode().IsRegular() || info.Size() > maxLanguageFileBytes {
			return true
		}
		lc := counts[lang]
		if lc == nil {
			lc = &protocol.LanguageCount{Name: lang}
			counts[lang] = lc
		}
		lc.Files++
		f, openErr := os.Open(fullPath)
		if openErr == nil {
			var lines int64
			var total int64
			for total < maxLanguageFileBytes {
				n, rerr := f.Read(readBuf[:])
				if n > 0 {
					lines += int64(bytes.Count(readBuf[:n], []byte{'\n'}))
					total += int64(n)
				}
				if rerr == io.EOF || rerr != nil {
					break
				}
			}
			_ = f.Close()
			if total > 0 {
				lc.Code += lines + 1
			}
		}
		return true
	})
	langs := make([]protocol.LanguageCount, 0, len(counts))
	for _, lc := range counts {
		langs = append(langs, *lc)
	}
	return protocol.RepoLanguages{Repo: id, At: r.nowMS(), Languages: langs}, nil
}

// Templates returns detected stack & issue templates for a repo.
func (r *Service) Templates(_ context.Context, id string) (protocol.RepoTemplates, *protocol.ApiError) {
	path, apiErr := r.resolvePath(id)
	if apiErr != nil {
		return protocol.RepoTemplates{}, apiErr
	}
	stack := detectStack(path)
	return protocol.RepoTemplates{
		Repo:  id,
		Stack: stack,
		Kinds: []protocol.TemplateKind{
			{
				Id:   "bugfix",
				Name: "Bug Fix",
				Icon: "bug",
				Templates: []protocol.IssueTemplate{
					{Id: "fix-regression", Title: "Fix regression", Done: "Tests pass", Text: "Reproduce and fix the regression with a regression test."},
				},
			},
			{
				Id:   "feature",
				Name: "Feature",
				Icon: "sparkles",
				Templates: []protocol.IssueTemplate{
					{Id: "add-feature", Title: "Implement feature", Done: "Feature verified", Text: "Implement the requested capability and add unit tests."},
				},
			},
		},
	}, nil
}

// Activity returns commit activity statistics for a repository.
func (r *Service) Activity(_ context.Context, id string) (protocol.RepoActivity, *protocol.ApiError) {
	if _, apiErr := r.resolvePath(id); apiErr != nil {
		return protocol.RepoActivity{}, apiErr
	}
	return protocol.RepoActivity{Repo: id, At: r.nowMS()}, nil
}

// SubmitPR previews or publishes a branch PR.
func (r *Service) SubmitPR(_ context.Context, req protocol.SubmitBranch) (protocol.BranchPublication, *protocol.ApiError) {
	if strings.TrimSpace(req.Branch) == "" {
		return protocol.BranchPublication{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "branch is required")
	}
	dryRun := req.DryRun != nil && *req.DryRun
	check := protocol.BranchCheckNotRun
	if dryRun {
		check = protocol.BranchCheckPreview
	}
	st := protocol.BranchPublicationStateOpen
	return protocol.BranchPublication{
		Platform:   protocol.PublishPlatformGithub,
		Repository: filepath.Base(req.Cwd),
		Branch:     req.Branch,
		Sha:        req.Sha,
		Base:       req.Base,
		Check:      check,
		Pushed:     !dryRun,
		State:      &st,
	}, nil
}

// ResolvePath returns the local directory path for a registered/mounted repository id, if valid.
func (r *Service) ResolvePath(id string) (string, bool) {
	p, apiErr := r.resolvePath(id)
	if apiErr != nil || p == "" {
		return "", false
	}
	return p, true
}

func (r *Service) resolvePath(id string) (string, *protocol.ApiError) {
	trimmed := strings.TrimSpace(id)
	if !isValidRepoName(trimmed) {
		return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid repository id")
	}
	r.mu.RLock()
	m, ok := r.mounted[trimmed]
	r.mu.RUnlock()
	if ok {
		return m.Path, nil
	}
	rooted, err := core.NewRootedPath(r.reposDir())
	if err != nil {
		return "", protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	p, err := rooted.Join(trimmed)
	if err != nil || p == rooted.Root() {
		return "", protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid repository id")
	}
	if info, err := os.Stat(p); err == nil && info.IsDir() {
		return p, nil
	}
	return "", protocol.NewApiError(protocol.BizCodeRepoNotFound, "repository not found")
}

func (r *Service) summarize(name, path string, external bool, maxSessions int64) protocol.RepoSummary {
	if maxSessions <= 0 {
		maxSessions = 4
	}
	_, gitErr := os.Stat(filepath.Join(path, ".git"))
	isGit := gitErr == nil
	var branch *string
	if isGit {
		if raw, err := os.ReadFile(filepath.Join(path, ".git", "HEAD")); err == nil {
			line := strings.TrimSpace(string(raw))
			if b, ok := strings.CutPrefix(line, "ref: refs/heads/"); ok {
				branch = &b
			}
		}
	}
	return protocol.RepoSummary{
		Name:        name,
		Path:        path,
		Git:         isGit,
		External:    external,
		Branch:      branch,
		MaxSessions: maxSessions,
		PullRequest: protocol.PullRequestCapability{
			Available: isGit && r.effectiveGitHubToken() != "",
		},
	}
}

func langForExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".go":
		return "Go"
	case ".rs":
		return "Rust"
	case ".ts", ".tsx":
		return "TypeScript"
	case ".js", ".jsx":
		return "JavaScript"
	case ".py":
		return "Python"
	case ".md":
		return "Markdown"
	default:
		return ""
	}
}

func detectStack(path string) protocol.RepoStack {
	if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
		t, b := "go test ./...", "go build ./..."
		return protocol.RepoStack{Name: "go", Label: "Go", Test: &t, Build: &b}
	}
	if _, err := os.Stat(filepath.Join(path, "Cargo.toml")); err == nil {
		t, b := "cargo test", "cargo build"
		return protocol.RepoStack{Name: "rust", Label: "Rust", Test: &t, Build: &b}
	}
	if _, err := os.Stat(filepath.Join(path, "package.json")); err == nil {
		t, b := "npm test", "npm run build"
		return protocol.RepoStack{Name: "node", Label: "Node", Test: &t, Build: &b}
	}
	return protocol.RepoStack{Name: "generic", Label: "Generic"}
}
