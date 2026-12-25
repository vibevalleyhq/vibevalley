package cse

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// DefaultPatterns lists the standard repository package roots scanned when none are specified.
var DefaultPatterns = []string{"./pkg/...", "./gui/...", "./internal/...", "./cmd/..."}

// ParsedDiskFile represents a Go file parsed directly from disk (e.g. OS build-tagged or *_test.go).
type ParsedDiskFile struct {
	AbsPath string
	RelPath string
	PkgDir  string
	Fset    *token.FileSet
	File    *ast.File
}

// FileMetric records line and raw token counts for a single non-test, non-generated Go file.
type FileMetric struct {
	RelPath  string `json:"path"`
	PkgDir   string `json:"package"`
	Lines    int    `json:"lines"`
	RawFonts int    `json:"rawFonts,omitempty"`
}

// Snapshot holds the immutable single-pass workspace facts shared across all self-examination engines.
type Snapshot struct {
	AbsRoot          string
	ModulePrefix     string
	ResolvedPatterns []string
	Packages         []*packages.Package
	LoadedFiles      map[string]bool
	UnloadedGoFiles  []ParsedDiskFile
	TestGoFiles      []ParsedDiskFile
	FileMetrics      []FileMetric
}

// LoadOptions controls which workspace artifacts Snapshot loads.
type LoadOptions struct {
	NeedPackages bool
	NeedDiskGo   bool
	NeedTests    bool
}

// LoadSnapshot builds an immutable workspace Snapshot in one pass.
func LoadSnapshot(root string, patterns []string, cfg Config, opts LoadOptions) (*Snapshot, error) {
	if len(patterns) == 0 {
		patterns = DefaultPatterns
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	resolved := FilterExistingPatterns(absRoot, patterns)
	snap := &Snapshot{
		AbsRoot:          absRoot,
		ModulePrefix:     cfg.ModulePrefix,
		ResolvedPatterns: resolved,
		LoadedFiles:      make(map[string]bool),
	}

	if opts.NeedPackages && len(resolved) > 0 {
		pkgs, err := loadGoPackages(absRoot, resolved)
		if err != nil {
			return nil, err
		}
		snap.Packages = pkgs
		for _, pkg := range pkgs {
			if pkg.Module != nil && pkg.Module.Path != "" {
				snap.ModulePrefix = pkg.Module.Path
			}
			for _, f := range pkg.CompiledGoFiles {
				snap.LoadedFiles[f] = true
			}
		}
	}

	if opts.NeedDiskGo || opts.NeedTests {
		if err := walkWorkspaceDiskGo(snap, patterns, opts); err != nil {
			return nil, err
		}
	}
	return snap, nil
}

func loadGoPackages(absRoot string, resolvedPatterns []string) ([]*packages.Package, error) {
	loadCfg := &packages.Config{
		Mode: packages.NeedName |
			packages.NeedFiles |
			packages.NeedCompiledGoFiles |
			packages.NeedImports |
			packages.NeedDeps |
			packages.NeedTypes |
			packages.NeedSyntax |
			packages.NeedTypesInfo |
			packages.NeedTypesSizes |
			packages.NeedModule,
		Dir: absRoot,
		Env: GoPackagesEnv(absRoot),
	}
	pkgs, err := packages.Load(loadCfg, resolvedPatterns...)
	if err != nil {
		return nil, fmt.Errorf("packages.Load failed: %w", err)
	}
	return pkgs, nil
}

func walkWorkspaceDiskGo(snap *Snapshot, rawPatterns []string, opts LoadOptions) error {
	dirs := CollectScanDirs(snap.AbsRoot, snap.ResolvedPatterns)
	if opts.NeedTests {
		dirs = appendTestDirs(snap.AbsRoot, rawPatterns, dirs)
	}
	seen := make(map[string]bool)
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if shouldSkipWalkDir(d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || seen[path] {
				return nil
			}
			seen[path] = true
			return inspectDiskGoFile(snap, path, opts)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func inspectDiskGoFile(snap *Snapshot, path string, opts LoadOptions) error {
	rel := RelPath(snap.AbsRoot, path)
	pkgDir := filepath.ToSlash(filepath.Dir(rel))
	if strings.HasSuffix(path, "_test.go") {
		if opts.NeedTests {
			if pf, ok := parseDiskAST(path, rel, pkgDir); ok {
				snap.TestGoFiles = append(snap.TestGoFiles, pf)
			}
		}
		return nil
	}
	if !opts.NeedDiskGo {
		return nil
	}
	generated, lines, rawFonts, err := scanGoFileText(path, isUIRawFontScope(rel))
	if err != nil || generated {
		return err
	}
	snap.FileMetrics = append(snap.FileMetrics, FileMetric{
		RelPath:  rel,
		PkgDir:   pkgDir,
		Lines:    lines,
		RawFonts: rawFonts,
	})
	if !snap.LoadedFiles[path] {
		if pf, ok := parseDiskAST(path, rel, pkgDir); ok {
			snap.UnloadedGoFiles = append(snap.UnloadedGoFiles, pf)
		}
	}
	return nil
}

func parseDiskAST(absPath, rel, pkgDir string) (ParsedDiskFile, bool) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, absPath, nil, parser.ParseComments)
	if err != nil {
		return ParsedDiskFile{}, false
	}
	return ParsedDiskFile{
		AbsPath: absPath,
		RelPath: rel,
		PkgDir:  pkgDir,
		Fset:    fset,
		File:    file,
	}, true
}

func scanGoFileText(path string, countRawFonts bool) (generated bool, lines int, rawFonts int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return false, 0, 0, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		lines++
		raw := sc.Text()
		if lines <= 5 {
			trimmed := strings.TrimSpace(raw)
			if strings.HasPrefix(trimmed, "// Code generated") && strings.Contains(trimmed, "DO NOT EDIT.") {
				return true, 0, 0, nil
			}
		}
		if countRawFonts {
			code, _, _ := strings.Cut(raw, "//")
			rawFonts += strings.Count(code, "style.Font(")
		}
	}
	return false, lines, rawFonts, sc.Err()
}

func isUIRawFontScope(rel string) bool {
	return strings.HasPrefix(rel, "gui/pages/") || strings.HasPrefix(rel, "gui/components/")
}

func shouldSkipWalkDir(name string) bool {
	if strings.HasPrefix(name, ".") && name != "." {
		return true
	}
	switch name {
	case "build", "target", "node_modules", "vendor", "testdata":
		return true
	default:
		return false
	}
}

func appendTestDirs(absRoot string, rawPatterns []string, dirs []string) []string {
	wantTests := len(rawPatterns) == 0
	for _, p := range rawPatterns {
		clean := cleanPatternPrefix(p)
		if clean == "" || clean == "." || clean == "tests" || strings.HasPrefix(clean, "tests/") {
			wantTests = true
		}
	}
	if !wantTests {
		return dirs
	}
	testsDir := filepath.Join(absRoot, "tests")
	if info, err := os.Stat(testsDir); err == nil && info.IsDir() && !slices.Contains(dirs, testsDir) {
		dirs = append(dirs, testsDir)
	}
	return dirs
}

// FilterExistingPatterns retains only package patterns whose root directory exists under absRoot.
func FilterExistingPatterns(absRoot string, patterns []string) []string {
	var out []string
	for _, p := range patterns {
		if p == "./..." || p == "." {
			out = append(out, p)
			continue
		}
		clean := cleanPatternPrefix(p)
		if clean == "" {
			out = append(out, p)
			continue
		}
		if info, err := os.Stat(filepath.Join(absRoot, clean)); err == nil && info.IsDir() {
			out = append(out, p)
		}
	}
	return out
}

// CollectScanDirs resolves package patterns to existing root directories on disk.
func CollectScanDirs(absRoot string, patterns []string) []string {
	var dirs []string
	for _, p := range patterns {
		clean := cleanPatternPrefix(p)
		target := absRoot
		if clean != "" && clean != "." {
			target = filepath.Join(absRoot, clean)
		}
		if info, err := os.Stat(target); err == nil && info.IsDir() && !slices.Contains(dirs, target) {
			dirs = append(dirs, target)
		}
	}
	return dirs
}

func cleanPatternPrefix(p string) string {
	clean := strings.TrimPrefix(p, "./")
	clean = strings.TrimSuffix(clean, "/...")
	clean = strings.TrimSuffix(clean, "...")
	return strings.TrimSuffix(clean, "/")
}

// NormalizeGoToolchainEnv aligns the process PATH/GOROOT with the module toolchain in root.
func NormalizeGoToolchainEnv(root string) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return
	}
	cleanEnv, _ := cleanGoEnv()
	goroot := resolveToolchainRoot(absRoot, cleanEnv)
	if goroot == "" {
		return
	}
	binDir := filepath.Join(goroot, "bin")
	curPath := os.Getenv("PATH")
	prefix := binDir + string(os.PathListSeparator)
	if !strings.HasPrefix(curPath, prefix) && curPath != binDir {
		_ = os.Setenv("PATH", prefix+curPath)
	}
	_ = os.Setenv("GOROOT", goroot)
	_ = os.Unsetenv("GOTOOLDIR")
}

// GoPackagesEnv constructs a clean CGO_ENABLED=0 environment for x/tools/go/packages.
func GoPackagesEnv(absRoot string) []string {
	base, pathIdx := cleanGoEnv()
	goroot := resolveToolchainRoot(absRoot, base)
	if goroot == "" {
		return base
	}
	binDir := filepath.Join(goroot, "bin")
	if pathIdx >= 0 {
		oldPath := strings.TrimPrefix(base[pathIdx], "PATH=")
		base[pathIdx] = "PATH=" + binDir + string(os.PathListSeparator) + oldPath
	} else {
		base = append(base, "PATH="+binDir)
	}
	return append(base, "GOROOT="+goroot)
}

func cleanGoEnv() (env []string, pathIdx int) {
	env = make([]string, 0, len(os.Environ())+3)
	pathIdx = -1
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GOROOT=") || strings.HasPrefix(kv, "GOTOOLDIR=") || strings.HasPrefix(kv, "CGO_ENABLED=") {
			continue
		}
		if strings.HasPrefix(kv, "PATH=") {
			pathIdx = len(env)
		}
		env = append(env, kv)
	}
	env = append(env, "CGO_ENABLED=0")
	return env, pathIdx
}

func resolveToolchainRoot(absRoot string, cleanEnv []string) string {
	cmd := exec.Command("go", "env", "GOROOT")
	cmd.Dir = absRoot
	cmd.Env = append(slices.Clone(cleanEnv), "GOENV=off")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	goroot := strings.TrimSpace(string(out))
	if goroot == "" {
		return ""
	}
	if st, err := os.Stat(filepath.Join(goroot, "bin")); err != nil || !st.IsDir() {
		return ""
	}
	return goroot
}
