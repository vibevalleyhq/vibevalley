package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

// LoadWardPackages loads the Go package graph once using the superset packages.LoadMode
// required by both guard and modernize analyzers, eliminating duplicate type-checking
// when running `ward all`.
func LoadWardPackages(root string, patterns []string) (absRoot string, resolvedPatterns []string, pkgs []*packages.Package, err error) {
	if len(patterns) == 0 {
		patterns = []string{"./pkg/...", "./gui/...", "./internal/...", "./cmd/..."}
	}
	absRoot, err = filepath.Abs(root)
	if err != nil {
		return "", nil, nil, err
	}
	resolvedPatterns = filterExistingPatterns(absRoot, patterns)
	if len(resolvedPatterns) == 0 {
		return absRoot, resolvedPatterns, nil, nil
	}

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
		Env: goPackagesEnv(absRoot),
	}
	pkgs, err = packages.Load(loadCfg, resolvedPatterns...)
	if err != nil {
		return absRoot, resolvedPatterns, nil, fmt.Errorf("packages.Load failed: %w", err)
	}
	return absRoot, resolvedPatterns, pkgs, nil
}

// resolveGoToolchainRoot runs `go env GOROOT` in absRoot with stale inherited
// GOROOT/GOTOOLDIR/go-env entries cleared so go.mod's toolchain is resolved cleanly.
func resolveGoToolchainRoot(absRoot string, cleanEnv []string) string {
	probeEnv := append(slices.Clone(cleanEnv), "GOENV=off")
	cmd := exec.Command("go", "env", "GOROOT")
	cmd.Dir = absRoot
	cmd.Env = probeEnv
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	goroot := strings.TrimSpace(string(out))
	if goroot == "" {
		return ""
	}
	binDir := filepath.Join(goroot, "bin")
	if st, serr := os.Stat(binDir); serr != nil || !st.IsDir() {
		return ""
	}
	return goroot
}

// normalizeGoToolchainEnv updates the CLI process environment so x/tools/go/packages
// invokes the exact toolchain resolved for root's go.mod.
func normalizeGoToolchainEnv(root string) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return
	}
	cleanEnv := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GOROOT=") ||
			strings.HasPrefix(kv, "GOTOOLDIR=") ||
			strings.HasPrefix(kv, "CGO_ENABLED=") {
			continue
		}
		cleanEnv = append(cleanEnv, kv)
	}
	cleanEnv = append(cleanEnv, "CGO_ENABLED=0")

	goroot := resolveGoToolchainRoot(absRoot, cleanEnv)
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

// goPackagesEnv constructs a clean environment for x/tools/go/packages.Load.
func goPackagesEnv(absRoot string) []string {
	base := make([]string, 0, len(os.Environ())+3)
	pathIdx := -1
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GOROOT=") ||
			strings.HasPrefix(kv, "GOTOOLDIR=") ||
			strings.HasPrefix(kv, "CGO_ENABLED=") {
			continue
		}
		if strings.HasPrefix(kv, "PATH=") {
			pathIdx = len(base)
		}
		base = append(base, kv)
	}
	base = append(base, "CGO_ENABLED=0")

	if goroot := resolveGoToolchainRoot(absRoot, base); goroot != "" {
		binDir := filepath.Join(goroot, "bin")
		if pathIdx >= 0 {
			oldPath := strings.TrimPrefix(base[pathIdx], "PATH=")
			base[pathIdx] = "PATH=" + binDir + string(os.PathListSeparator) + oldPath
		} else {
			base = append(base, "PATH="+binDir)
		}
		base = append(base, "GOROOT="+goroot)
	}
	return base
}
