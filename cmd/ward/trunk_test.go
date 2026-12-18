package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrunkAnalysisGraphDistinguishesTrunkCallbackAsyncBranchAndNames(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("go.mod", "module example.com/trunkmod\n\ngo 1.26\n")
	mustWrite("internal/protocol/endpoints.go", `package protocol

type EndpointId int

const (
	EndpointChannelMessageSend EndpointId = iota
)
`)
	mustWrite("internal/runtime/bridge.go", `package runtime

type Bridge struct{}

func (b *Bridge) DispatchTurn(id string) error {
	if id == "" {
		return nil
	}
	return nil
}
`)
	mustWrite("internal/svc/channel.go", `package svc

import "errors"

type TurnPort interface {
	DispatchTurn(id string) error
}

type ChannelService struct {
	Port TurnPort
}

func (s *ChannelService) SendMessageSync(id string) error {
	s.getExtra()
	err := s.Port.DispatchTurn(id)
	if err != nil {
		s.recoverFailure()
		return err
	}
	s.registerHook(func() {
		s.notifySubscribers()
	})
	go s.indexSearchAsync()
	return nil
}

func (s *ChannelService) getExtra() error { return errors.New("x") }
func (s *ChannelService) recoverFailure() {}
func (s *ChannelService) registerHook(fn func()) { fn() }
func (s *ChannelService) notifySubscribers() {}
func (s *ChannelService) indexSearchAsync() {}
`)
	mustWrite("internal/server/router.go", `package server

import (
	"example.com/trunkmod/internal/protocol"
	"example.com/trunkmod/internal/runtime"
	"example.com/trunkmod/internal/svc"
)

type Router struct {
	ch *svc.ChannelService
}

func bindIn(r *Router, ep protocol.EndpointId, fn func(string) error) {}

func (r *Router) registerEndpoints() {
	_ = &runtime.Bridge{}
	bindIn(r, protocol.EndpointChannelMessageSend, r.ch.SendMessageSync)
}
`)

	cfg := DefaultGuardConfig()
	cfg.ModulePrefix = "example.com/trunkmod"
	report, err := RunTrunk(dir, []string{"./internal/..."}, cfg, 4)
	if err != nil {
		t.Fatalf("RunTrunk: %v", err)
	}
	if report.Summary.APIEntries != 1 {
		t.Fatalf("expected 1 API entry, got %+v", report.Summary)
	}
	entry := report.Entries[0]
	if entry.ID != "API:ChannelMessageSend" || entry.Domain != "channel" {
		t.Fatalf("unexpected entry: %+v", entry)
	}
	if len(entry.Nodes) != 1 {
		t.Fatalf("expected 1 root node, got %+v", entry.Nodes)
	}
	root := entry.Nodes[0]
	if root.Name != "ChannelService.SendMessageSync" || root.NameGrade != NameGradeTechLeak {
		t.Fatalf("expected TECH_LEAK on SendMessageSync, got %+v", root)
	}

	edgeByName := make(map[string]TrunkEdgeKind)
	gradeByName := make(map[string]TrunkNameGrade)
	for _, ch := range root.Children {
		edgeByName[ch.Name] = ch.Edge
		gradeByName[ch.Name] = ch.NameGrade
	}
	if edgeByName["Bridge.DispatchTurn"] != EdgeIface {
		t.Fatalf("expected IFACE edge to Bridge.DispatchTurn, got %+v", edgeByName)
	}
	if edgeByName["ChannelService.recoverFailure"] != EdgeBranch {
		t.Fatalf("expected BRANCH edge to recoverFailure, got %+v", edgeByName)
	}
	if edgeByName["ChannelService.notifySubscribers"] != EdgeCallback {
		t.Fatalf("expected CALLBACK edge to notifySubscribers, got %+v", edgeByName)
	}
	if edgeByName["ChannelService.indexSearchAsync"] != EdgeAsync {
		t.Fatalf("expected ASYNC edge to indexSearchAsync, got %+v", edgeByName)
	}
	if gradeByName["ChannelService.getExtra"] != NameGradeVague {
		t.Fatalf("expected VAGUE grade on getExtra, got %+v", gradeByName)
	}
}
