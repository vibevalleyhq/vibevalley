package main

import (
	"fmt"
	"path/filepath"

	"golang.org/x/tools/go/packages"
)

// LoadWardPackages loads the Go package graph once using the superset packages.LoadMode
// required by both guard and modernize analyzers, eliminating duplicate type-checking
// when running `ward all`.
func LoadWardPackages(root string, patterns []string) (absRoot string, resolvedPatterns []string, pkgs []*packages.Package, err error) {
	if len(patterns) == 0 {
		patterns = []string{"./pkg/...", "./kit/...", "./gui/...", "./internal/...", "./cmd/..."}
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
