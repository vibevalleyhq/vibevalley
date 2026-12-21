package main

import (
	"strings"
	"testing"
)

func TestGuardArchV2NoPageMutex(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/archv2\n\ngo 1.24\n")
	writeTestFile(t, dir, "gui/pages/board/bad.go", `package board
import "sync"

var pkgMu sync.Mutex
var pkgRWMu = &sync.RWMutex{}

type BadState struct {
	mu   sync.Mutex
	rw   *sync.RWMutex
	once sync.Once
	seen sync.Map
}

type EmbeddedBad struct {
	sync.RWMutex
}

func BadLocal() {
	mu := sync.Mutex{}
	_ = &mu
}
`)
	writeTestFile(t, dir, "gui/mobile/bad_mobile.go", `package mobile
import s "sync"

type MobileBad struct {
	lock s.Mutex
}
`)
	writeTestFile(t, dir, "gui/pages/board/good.go", `package board
import (
	"sync"
	"sync/atomic"
)

var initOnce sync.Once
var cache sync.Map

type GoodState struct {
	once  sync.Once
	cache sync.Map
	ready atomic.Bool
}
`)
	writeTestFile(t, dir, "gui/pages/board/board_test.go", `package board
import "sync"
type testHelper struct { mu sync.Mutex }
`)
	writeTestFile(t, dir, "gui/desktop/ok.go", `package desktop
import "sync"
type Shell struct { mu sync.RWMutex }
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/archv2"
	report, err := RunGuard(dir, []string{"./gui/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}

	var pageMutexViolations []Violation
	for _, v := range report.Violations {
		if v.Rule == "no-page-mutex" {
			pageMutexViolations = append(pageMutexViolations, v)
		} else {
			t.Errorf("unexpected violation: %+v", v)
		}
	}
	// Expected 7 violations:
	// board/bad.go: pkgMu, pkgRWMu, BadState.mu, BadState.rw, EmbeddedBad.RWMutex, BadLocal mu (6)
	// mobile/bad_mobile.go: MobileBad.lock (1)
	if len(pageMutexViolations) != 7 {
		t.Fatalf("expected 7 no-page-mutex violations, got %d: %+v", len(pageMutexViolations), pageMutexViolations)
	}
	for _, v := range pageMutexViolations {
		if strings.HasSuffix(v.File, "good.go") || strings.HasSuffix(v.File, "_test.go") || strings.HasPrefix(v.File, "gui/desktop/") {
			t.Errorf("unexpected no-page-mutex violation in clean file %s: %+v", v.File, v)
		}
	}
}

func TestGuardArchV2NoUntypedBridgeCall(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/archv2\n\ngo 1.24\n")
	writeTestFile(t, dir, "gui/state/bridge.go", `package state
import "context"

type Bridge struct{}
func (*Bridge) CallRaw(context.Context, string, any) (any, error) { return nil, nil }
func (*Bridge) Call(context.Context, string, any) (any, error)    { return nil, nil }
func (*Bridge) CallVoid(context.Context, string, any) error       { return nil }

type App struct{ Bridge *Bridge }
func (*App) RunRPCAsync(string, any) {}
func CallRPC[T any](context.Context, *App, string, any) (T, error) { var z T; return z, nil }
func CallRPCAsync[T any](*App, string, any)                        {}

func BadInState(a *App) {
	_, _ = a.Bridge.CallRaw(context.Background(), "setting.get", nil)
	a.RunRPCAsync("op", nil)
	_, _ = CallRPC[string](context.Background(), a, "op", nil)
	CallRPCAsync[string](a, "op", nil)
}

func GoodInState(a *App) {
	_, _ = a.Bridge.Call(context.Background(), "setting.get", nil)
	_ = a.Bridge.CallVoid(context.Background(), "setting.set", nil)
}
`)
	writeTestFile(t, dir, "gui/desktop/bad.go", `package desktop
import (
	"context"
	"example.com/archv2/gui/state"
)

func BadInDesktop(a *state.App) {
	_, _ = a.Bridge.CallRaw(context.Background(), "setting.get", nil)
	_, _ = state.CallRPC[string](context.Background(), a, "setting.get", nil)
	state.CallRPCAsync[string](a, "setting.get", nil)
	a.RunRPCAsync("setting.get", nil)
}
`)
	writeTestFile(t, dir, "gui/desktop/desktop_test.go", `package desktop
import (
	"context"
	"example.com/archv2/gui/state"
)
func testHelper(a *state.App) {
	_, _ = a.Bridge.CallRaw(context.Background(), "setting.get", nil)
}
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/archv2"
	report, err := RunGuard(dir, []string{"./gui/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}

	var bridgeViolations []Violation
	for _, v := range report.Violations {
		if v.Rule == "no-untyped-bridge-call" {
			bridgeViolations = append(bridgeViolations, v)
		} else {
			t.Errorf("unexpected violation: %+v", v)
		}
	}
	if len(bridgeViolations) != 8 {
		t.Fatalf("expected 8 no-untyped-bridge-call violations (4 in state, 4 in desktop), got %d: %+v", len(bridgeViolations), bridgeViolations)
	}
}

func TestGuardArchV2NoShellSignalMirror(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/archv2\n\ngo 1.24\n")
	writeTestFile(t, dir, "gui/desktop/shell_bad.go", `package desktop

type Shell struct {
	BoardSeq    any
	SessionsSeq any
	SessionSeq  any
	CollabSeq   any
	InboxSeq    any
	OpsSeq      any
	FarmSeq     any
	ConnSig     any
	OtherField  int
}
`)
	writeTestFile(t, dir, "gui/desktop/other.go", `package desktop
type Helper struct {
	BoardSeq any
	ConnSig  any
}
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/archv2"
	report, err := RunGuard(dir, []string{"./gui/desktop/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}

	var mirrorViolations []Violation
	for _, v := range report.Violations {
		switch v.Rule {
		case "no-shell-signal-mirror":
			mirrorViolations = append(mirrorViolations, v)
		case "no-legacy-slice-seq":
			// Also caught by no-legacy-slice-seq on the legacy *Seq field names.
		default:
			t.Errorf("unexpected violation: %+v", v)
		}
	}
	if len(mirrorViolations) != 8 {
		t.Fatalf("expected 8 no-shell-signal-mirror violations, got %d: %+v", len(mirrorViolations), mirrorViolations)
	}

	// Verify clean Shell passes with 0 violations.
	cleanDir := t.TempDir()
	writeTestFile(t, cleanDir, "go.mod", "module example.com/archv2\n\ngo 1.24\n")
	writeTestFile(t, cleanDir, "gui/desktop/shell.go", `package desktop
type Shell struct {
	SplitPercentSig any
	ShortcutsOpen   any
}
`)
	cleanReport, err := RunGuard(cleanDir, []string{"./gui/desktop/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard clean failed: %v", err)
	}
	if len(cleanReport.Violations) != 0 {
		t.Fatalf("expected 0 violations on clean Shell, got %+v", cleanReport.Violations)
	}
}

func TestGuardArchV2NoSvcMemoryShadow(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/archv2\n\ngo 1.24\n")
	writeTestFile(t, dir, "internal/protocol/project.go", `package protocol
type ProjectId string
type Project struct{ Name string }
`)
	writeTestFile(t, dir, "internal/server/svc/project/service.go", `package project
func Alive() {}
`)
	writeTestFile(t, dir, "internal/server/domain_project.go", `package server
import "example.com/archv2/internal/protocol"

var pkgShadow map[protocol.ProjectId]protocol.Project
var pkgShadowInit = map[protocol.ProjectId]protocol.Project{}
var pkgShadowMake = make(map[protocol.ProjectId]*protocol.Project)

type projectService struct {
	cache    map[protocol.ProjectId]protocol.Project
	ptrCache map[protocol.ProjectId]*protocol.Project
	names    map[protocol.ProjectId]string
}

func ephemeralLookup() {
	tmp := make(map[protocol.ProjectId]protocol.Project)
	_ = tmp
}
`)
	writeTestFile(t, dir, "internal/server/server_test.go", `package server
import "example.com/archv2/internal/protocol"
var testCache map[protocol.ProjectId]protocol.Project
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/archv2"
	report, err := RunGuard(dir, []string{"./internal/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}

	var shadowViolations []Violation
	for _, v := range report.Violations {
		if v.Rule == "no-svc-memory-shadow" {
			shadowViolations = append(shadowViolations, v)
		} else {
			t.Errorf("unexpected violation: %+v", v)
		}
	}
	// Expected 6 violations:
	// 1. package internal/server/svc/project
	// 2-4. pkgShadow, pkgShadowInit, pkgShadowMake
	// 5-6. projectService.cache, projectService.ptrCache
	// (projectService.names, ephemeralLookup, and server_test.go are clean)
	if len(shadowViolations) != 6 {
		t.Fatalf("expected 6 no-svc-memory-shadow violations, got %d: %+v", len(shadowViolations), shadowViolations)
	}
}

func TestGuardArchV2NoLegacySliceSeq(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/archv2\n\ngo 1.24\n")
	writeTestFile(t, dir, "gui/state/bad_seq.go", `package state

type Store struct {
	BoardSeq    int64
	SessionSeq  int64
	SessionsSeq int64
	CollabSeq   int64
	InboxSeq    int64
	OpsSeq      int64
	FarmSeq     int64
}

func TrackSeqSig(int64) {}
`)
	writeTestFile(t, dir, "gui/pages/board/use_seq.go", `package board
import "example.com/archv2/gui/state"

func Read(st *state.Store) {
	state.TrackSeqSig(st.BoardSeq)
}
`)
	writeTestFile(t, dir, "gui/pages/dashboard/clean.go", `package dashboard

type Page struct {
	digestBoardSeq  int64
	lastSessionsSeq int64
}
`)
	writeTestFile(t, dir, "gui/state/seq_test.go", `package state
var _ = TrackSeqSig
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/archv2"
	report, err := RunGuard(dir, []string{"./gui/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}

	var seqViolations []Violation
	for _, v := range report.Violations {
		if v.Rule == "no-legacy-slice-seq" {
			seqViolations = append(seqViolations, v)
		} else {
			t.Errorf("unexpected violation: %+v", v)
		}
	}
	// Expected 10 violations:
	// gui/state/bad_seq.go: 7 struct fields + TrackSeqSig func = 8
	// gui/pages/board/use_seq.go: TrackSeqSig + BoardSeq = 2
	// (clean.go and seq_test.go must have 0 violations)
	if len(seqViolations) != 10 {
		t.Fatalf("expected 10 no-legacy-slice-seq violations, got %d: %+v", len(seqViolations), seqViolations)
	}
	for _, v := range seqViolations {
		if strings.HasSuffix(v.File, "clean.go") || strings.HasSuffix(v.File, "_test.go") {
			t.Errorf("unexpected no-legacy-slice-seq violation in clean file %s: %+v", v.File, v)
		}
	}
}

func TestGuardArchV2NoDirectBridgeSliceReadAndNoLegacyRouterBranch(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "go.mod", "module example.com/archv2\n\ngo 1.27\n")
	writeTestFile(t, dir, "internal/client/bridge/bridge.go", `package bridge

type Bridge struct{}

func (b *Bridge) Board() int    { return 0 }
func (b *Bridge) Sessions() int { return 0 }
`)
	writeTestFile(t, dir, "gui/state/store.go", `package state

import "example.com/archv2/internal/client/bridge"

type Store struct {
	Bridge *bridge.Bridge
}

func (s *Store) Sync() int {
	return s.Bridge.Board() + s.Bridge.Sessions()
}
`)
	writeTestFile(t, dir, "gui/pages/board/bad.go", `package board

import "example.com/archv2/internal/client/bridge"

type App struct{ Bridge *bridge.Bridge }

func bad(a *App) int {
	return a.Bridge.Board()
}
`)
	writeTestFile(t, dir, "gui/desktop/bad_router.go", `package desktop

type Shell struct {
	ReactiveMainView bool
	RouteSig         int
}

func (s *Shell) RenderRoute() {}
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/archv2"
	report, err := RunGuard(dir, []string{"./gui/..."}, cfg)
	if err != nil {
		t.Fatalf("RunGuard failed: %v", err)
	}

	var directCount, routerCount int
	for _, v := range report.Violations {
		switch v.Rule {
		case "no-direct-bridge-slice-read":
			if v.File == "gui/state/store.go" {
				t.Errorf("gui/state/store.go must be allowed to read Bridge slices: %+v", v)
			}
			directCount++
		case "no-legacy-router-branch":
			routerCount++
		default:
			t.Errorf("unexpected violation: %+v", v)
		}
	}
	if directCount != 1 {
		t.Fatalf("expected 1 no-direct-bridge-slice-read violation, got %d: %+v", directCount, report.Violations)
	}
	if routerCount != 3 {
		t.Fatalf("expected 3 no-legacy-router-branch violations, got %d: %+v", routerCount, report.Violations)
	}
}
