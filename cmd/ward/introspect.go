package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
)

// RuleSpec describes one enforced ward rule for agent introspection (`ward rules --json`).
type RuleSpec struct {
	ID          string `json:"id"`
	Scope       string `json:"scope"`
	Description string `json:"description"`
}

// RulesReport is emitted by `ward rules --json`.
type RulesReport struct {
	Config GuardConfig `json:"config"`
	Rules  []RuleSpec  `json:"rules"`
}

// BuildRulesReport constructs the declarative rules catalog from cfg.
func BuildRulesReport(cfg GuardConfig) RulesReport {
	return RulesReport{
		Config: cfg,
		Rules: []RuleSpec{
			{ID: "zero-cgo", Scope: "all packages + transitive deps", Description: `Forbids import "C" and CgoFiles across direct and transitive dependencies.`},
			{ID: "banned-dep", Scope: "all packages", Description: "Forbids banned third-party dependencies listed in ward.toml."},
			{ID: "layer-dag", Scope: "pkg/, internal/", Description: "Enforces acyclic layer boundaries across pkg, L0 pure, L1 domains/support (env/rich/workspace), L2 store/store/client, and L3 server/clients."},
			{ID: "core-purity", Scope: "internal/protocol, internal/core", Description: "Forbids network/SQL/exec/file I/O, goroutines, and time.Now() in pure deterministic L0 packages."},
			{ID: "no-map-any", Scope: "internal/, pkg/", Description: "Forbids map[string]any / map[string]interface{} unless explicitly justified with //ward:allow map-any."},
			{ID: "no-bare-go", Scope: "internal/, pkg/", Description: "Requires pkg/core.TaskGroup.Go instead of bare go statements."},
			{ID: "no-bare-print", Scope: "internal/, pkg/ (non-CLI)", Description: "Requires structured slog via pkg/telemetry instead of fmt.Print*/log.Print*."},
			{ID: "no-unguarded-purego-register", Scope: "all packages (except pkg/nativeabi)", Description: "Forbids panicking purego.RegisterLibFunc calls outside pkg/nativeabi safe symbol probing."},
			{ID: "no-raw-myui-control", Scope: "gui/pages/*, gui/components/*", Description: "Routes form/input controls through gui/design to buffer UI code from mygo widget API changes."},
			{ID: "no-page-mutex", Scope: "gui/pages/*, gui/mobile/*", Description: "Forbids sync.Mutex / sync.RWMutex fields or vars in UI page and mobile packages (sync.Once and sync.Map allowed)."},
			{ID: "no-untyped-bridge-call", Scope: "gui/*", Description: "Forbids CallRaw, CallRPC, CallRPCAsync, and RunRPCAsync calls under gui/... in favor of typed Bridge.Call[Req, Resp]."},
			{ID: "no-shell-signal-mirror", Scope: "gui/desktop", Description: "Forbids gui/desktop.Shell from re-declaring mirrored Store slice/connection signals."},
			{ID: "no-legacy-slice-seq", Scope: "gui/*", Description: "Forbids re-introducing legacy per-slice *Seq signals (BoardSeq, SessionSeq, SessionsSeq, CollabSeq, InboxSeq, OpsSeq, FarmSeq) or TrackSeqSig anywhere under gui/..."},
			{ID: "no-direct-bridge-slice-read", Scope: "gui/* (except gui/state/store.go)", Description: "Forbids direct Bridge.{Board,Sessions,Collab,Inbox,Ops,Farm}() reads in gui/... outside gui/state/store.go."},
			{ID: "no-legacy-router-branch", Scope: "gui/*", Description: "Forbids re-introducing legacy dual-track router fields/methods (ReactiveMainView, RouteSig, RenderRoute) under gui/..."},
			{ID: "no-svc-memory-shadow", Scope: "internal/server/*", Description: "Forbids internal/server/svc/... packages and package/struct map[protocol.ProjectId]protocol.Project memory shadow caches."},
			{ID: "unknown-allow-tag", Scope: "all packages", Description: "Rejects unrecognized //ward:allow <tag> directives."},
			{ID: "doctor-ratchet", Scope: "ward doctor --strict", Description: "Enforces ward.lock high-water marks: existing hotspots cannot grow and new files cannot exceed max_file_lines."},
			{ID: "docs", Scope: "ward docs", Description: "Checks local Markdown links, #anchors, AGENTS.md directory accuracy, skill byte budgets, and legacy stack tokens."},
		},
	}
}

// GraphEdge represents a directed local package dependency.
type GraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// GraphReport is emitted by `ward graph --json`.
type GraphReport struct {
	Module string      `json:"module"`
	Nodes  []string    `json:"nodes"`
	Edges  []GraphEdge `json:"edges"`
}

// BuildGraphReport builds the local Go package import graph under root using `go list -json`.
func BuildGraphReport(root string, patterns []string, cfg GuardConfig) (GraphReport, error) {
	if len(patterns) == 0 {
		patterns = []string{"./pkg/...", "./gui/...", "./internal/...", "./cmd/..."}
	}
	args := append([]string{"list", "-json"}, patterns...)
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return GraphReport{}, fmt.Errorf("go list -json: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}

	type goListPkg struct {
		ImportPath string   `json:"ImportPath"`
		Imports    []string `json:"Imports"`
	}
	prefix := cfg.ModulePrefix
	nodeSet := make(map[string]struct{})
	var edges []GraphEdge

	dec := json.NewDecoder(&stdout)
	for {
		var p goListPkg
		if err := dec.Decode(&p); err != nil {
			if err == io.EOF {
				break
			}
			return GraphReport{}, fmt.Errorf("decode go list output: %w", err)
		}
		from := relPkg(p.ImportPath, prefix)
		if from == "" {
			continue
		}
		nodeSet[from] = struct{}{}
		for _, imp := range p.Imports {
			if prefix != "" && strings.HasPrefix(imp, prefix+"/") {
				to := relPkg(imp, prefix)
				nodeSet[to] = struct{}{}
				edges = append(edges, GraphEdge{From: from, To: to})
			}
		}
	}

	nodes := make([]string, 0, len(nodeSet))
	for n := range nodeSet {
		nodes = append(nodes, n)
	}
	slices.Sort(nodes)
	slices.SortFunc(edges, func(a, b GraphEdge) int {
		if a.From != b.From {
			return strings.Compare(a.From, b.From)
		}
		return strings.Compare(a.To, b.To)
	})
	return GraphReport{
		Module: prefix,
		Nodes:  nodes,
		Edges:  edges,
	}, nil
}
